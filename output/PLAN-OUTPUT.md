# PLAN OUTPUT

[MODE: PLAN]

## Technical Specification

### Overview of What Needs to Be Built

The project requires implementing a span telemetry pipeline with 3 major components:

1. **DB Schema** (`main.go`) — table definitions for all entities
2. **Processor** (`backend/processor/processor.go`) — parse & store spans into DB tables
3. **API Backend** (`backend/api/api.go`) — query DB and return structured responses

---

## Critical Codebase Constraints

1. **`InsertOnConflict` and `InsertBatchOnConflict` are NOT on the `db.Database` interface.** They exist only on the
   concrete `*db.DB` type. Since we need `InsertOnConflict` with `MergeFunc` for PII merging and span_count
   incrementing, we must use `*db.DB` as the injected type (not the `db.Database` interface).
2. **`Upsert` merges all provided fields into existing records** — it does not support custom merge logic (MergeFunc).
   It simply overwrites each provided field.
3. **The `Database` interface methods available are:** `CreateTable`, `DropTable`, `TableExists`, `Clear`, `Insert`,
   `Upsert`, `Get`, `Delete`, `InsertBatch`, `UpsertBatch`, `Select().Where().Limit().Execute()`, `All`, `Count`,
   `Join().On().Type().Where().Execute()`.

---

## Data Model Analysis (from `ebpf_spans.json`)

**PII types discovered** in the spans data:

- `EMAIL` — e.g., `john.doe@email.com`
- `PHONE` — e.g., `+1-555-123-4567`
- `CREDIT_CARD` — e.g., `4532015112830366` (16-digit number inside `credit_card` JSON key)
- `PASSWORD` — e.g., `"password": "secret123"` (password field in JSON)

---

## File-by-File Specification

---

### 1. `models/models.go`

**Add the following type constants:**

```
AppItemType   string  // "SERVICE" | "DATABASE" | "QUEUE" | "INTERNET"
PIIType       string  // "EMAIL" | "PHONE" | "CREDIT_CARD" | "PASSWORD"
ComponentType string  // "ENDPOINT" | "QUEUE" | "QUERY"
RiskLevel     string  // "LOW" | "MEDIUM" | "HIGH" | "CRITICAL"
```

Note on `ComponentType`: The constant for queue components should have a Go name that avoids collision with
`AppItemType` QUEUE. Use `ComponentTypeQueue` for the Go constant name, but the string value must be `"QUEUE"` to match
expected JSON output.

**API response structs:**

```
CatalogResponse {
    AppItems map[string]CatalogAppItem `json:"app_items"`
}

CatalogAppItem {
    Name       string             `json:"name"`
    Type       AppItemType        `json:"type"`
    Components []CatalogComponent `json:"components"`
}

CatalogComponent {
    ComponentType ComponentType `json:"component_type"`
    Path          string        `json:"path,omitempty"`    // ENDPOINT only
    Topic         string        `json:"topic,omitempty"`   // QUEUE only
    Query         string        `json:"query,omitempty"`   // QUERY only
    PIIs          []PIIType     `json:"piis"`
}

ConnectionEntry {
    Source      string                `json:"source"`
    Destination string               `json:"destination"`
    Components  []ConnectionComponent `json:"components"`
}

ConnectionComponent {
    ComponentType ComponentType `json:"component_type"`
    Path          string        `json:"path,omitempty"`
    Topic         string        `json:"topic,omitempty"`
    Query         string        `json:"query,omitempty"`
}
// Note: ConnectionComponent does NOT have PIIs — the assignment examples don't include them

BusinessImpactResponse {
    BusinessImpact map[string]AppItemImpact `json:"business_impact"`
}

AppItemImpact {
    Name      string          `json:"name"`
    Score     float64         `json:"score"`
    Breakdown ImpactBreakdown `json:"breakdown"`
    RiskLevel RiskLevel       `json:"risk_level"`
}

ImpactBreakdown {
    PIIScore      float64 `json:"pii_score"`
    TrafficScore  float64 `json:"traffic_score"`
    ExposureScore float64 `json:"exposure_score"`
}
```

---

### 2. `main.go` — `createDBSchema()` and Wiring

**Package-level var:** `var database *db.DB`

**`createDBSchema()` implementation:**

- Assign `database = db.New()`
- Call `database.CreateTable(ctx, schema)` for each table

**Tables:**

| Table Name              | PK              | Fields                                                                                                                   | Indexes                 |
|-------------------------|-----------------|--------------------------------------------------------------------------------------------------------------------------|-------------------------|
| `app_items`             | `name`          | `name string`, `type string`                                                                                             | —                       |
| `components`            | `id`            | `id string`, `app_item_name string`, `component_type string`, `path string`, `topic string`, `query string`, `piis json` | `app_item_name`         |
| `connections`           | `id`            | `id string`, `source string`, `destination string`                                                                       | `source`, `destination` |
| `connection_components` | `id`            | `id string`, `connection_id string`, `component_type string`, `path string`, `topic string`, `query string`              | `connection_id`         |
| `span_metrics`          | `app_item_name` | `app_item_name string`, `span_count int`, `is_exposed bool`                                                              | —                       |

**Key design decisions for tables:**

- **Single `components` table** instead of three separate tables (endpoint/queue/query). A single table with
  `component_type` discriminator + optional `path`/`topic`/`query` fields is simpler to query and join. Only the
  relevant field is populated per component type. This matches the single `CatalogComponent` struct approach.
- **`connection_components` stores component detail directly** (path/topic/query) instead of a foreign key to the
  components table. This avoids an extra lookup/join in `GetConnections`. The PK is
  `connectionID:componentType:identifier` to deduplicate.
- **`piis` field is `FieldTypeJSON`** — stores a JSON-encoded `[]string` like `["EMAIL","PHONE"]`. Merged via
  `MergeFunc` that unions two JSON-encoded string slices.

**`main()` wiring changes:**

- Change `processor.New()` → `processor.New(database)`
- Add `api.New(database)` and call demo output methods
- `createDBSchema()` needs `context.Background()` for CreateTable calls — either pass ctx or use `context.Background()`
  internally

---

### 3. `backend/processor/processor.go` — `Process()`

**SpanProcessor struct:** `db *db.DB` field.

**`New(database *db.DB) *SpanProcessor`** — accepts and stores DB.

**Processing logic — single pass over all spans:**

For each span:

**Step A — Read span attributes:**

```
spanType   = attributes["ebpf.span.type"]     // "NETWORK" | "MESSAGE" | "QUERY"
source     = attributes["ebpf.source"]
destination = attributes["ebpf.destination"]
```

**Step B — Determine app item types:**

For the **source**:

- If `source == "internet"` → `INTERNET`
- Otherwise → `SERVICE` (sources are always services or internet)

For the **destination**:

- If `spanType == "QUERY"` → `DATABASE`
- If `spanType == "MESSAGE"` → `QUEUE`
- Otherwise → `SERVICE`

**Step C — Upsert both app items:**
Use `InsertOnConflict` with `ConflictDoNothing` on `app_items` table. This ensures the first-seen type wins and
duplicates are ignored.

```
Record{"name": source, "type": srcType}  → InsertOnConflict(ConflictDoNothing)
Record{"name": destination, "type": dstType} → InsertOnConflict(ConflictDoNothing)
```

**Step D — Build component for destination:**

| Span Type | Component Type | Identifier Field | Identifier Value                 |
|-----------|----------------|------------------|----------------------------------|
| NETWORK   | ENDPOINT       | `path`           | `attributes["ebpf.http.path"]`   |
| MESSAGE   | QUEUE          | `topic`          | `attributes["ebpf.queue.topic"]` |
| QUERY     | QUERY          | `query`          | `attributes["ebpf.db.query"]`    |

Component PK = `destination + ":" + identifier`

Example: `"users-service:/users/user-789"`, `"kafka:orders-topic"`,
`"postgres-db:INSERT INTO users (username, email, phone) VALUES ($1, $2, $3) RETURNING id"`

**Step E — PII Detection:**

Collect all text payloads to scan from the span attributes:

- `attributes["ebpf.http.req_body"]`
- `attributes["ebpf.http.resp_body"]`
- `attributes["ebpf.queue.payload"]`
- `attributes["ebpf.db.query.values"]`

Concatenate all non-empty values and scan with compiled regexes:

| PII Type      | Regex Pattern                                                                                                                                |
|---------------|----------------------------------------------------------------------------------------------------------------------------------------------|
| `EMAIL`       | `[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`                                                                                           |
| `PHONE`       | `\+\d[\d\-]{8,}\d`                                                                                                                           |
| `CREDIT_CARD` | `"credit_card"` key presence (substring match on raw text) OR `\b\d{13,19}\b` as fallback — but key-presence is simpler and matches the data |
| `PASSWORD`    | `"password"` key presence (substring match: `"password"` appears as a JSON key)                                                              |

Note on CREDIT_CARD detection: In the actual data, credit card numbers appear as `"number": "4532015112830366"` inside a
`"credit_card"` JSON object. Detecting the presence of the `"credit_card"` string in the raw payload text is sufficient
and avoids false positives from other digit sequences. We should also check for the bare number pattern `\b\d{13,19}\b`
to catch card numbers that might appear outside a `credit_card` key.

Note on PASSWORD detection: Passwords appear as `"password": "secret123"` in the raw JSON. Detecting the substring
`"password"` (with quotes, as a JSON key) in the raw text is sufficient.

Result: `[]PIIType` — deduplicated list of detected PII types.

**Step F — Upsert component with PII merging:**

Encode detected PIIs as JSON string: `piisJSON, _ = json.Marshal(piis)` → e.g., `["EMAIL","PHONE"]`

Use `InsertOnConflict` with `ConflictDoUpdate` and a `MergeFunc` on the `piis` field:

```
MergeFunc for "piis": func(existing, new any) any {
    // Decode both JSON arrays, union them, re-encode
    var existingPIIs, newPIIs []string
    json.Unmarshal([]byte(existing.(string)), &existingPIIs)
    json.Unmarshal([]byte(new.(string)), &newPIIs)
    // Add new PIIs not already in existing
    merged := deduplicated union of existingPIIs + newPIIs
    result, _ := json.Marshal(merged)
    return string(result)
}
```

This ensures that when the same component is seen across multiple spans, PIIs accumulate correctly.

**Step G — Upsert connection:**

Connection PK = `source + ":" + destination`

Use `InsertOnConflict` with `ConflictDoNothing` on `connections` table.

**Step H — Upsert connection_component:**

Connection component PK = `connectionID + ":" + componentType + ":" + identifier`

Where `identifier` = path (for ENDPOINT), topic (for QUEUE), query (for QUERY).

Use `InsertOnConflict` with `ConflictDoNothing` on `connection_components` table. Record includes:

```
{
    "id": pk,
    "connection_id": connectionID,
    "component_type": componentType,
    "path": path,       // only for ENDPOINT
    "topic": topic,     // only for QUEUE
    "query": query,     // only for QUERY
}
```

**Step I — Update span_metrics:**

Use `InsertOnConflict` with `ConflictDoUpdate` on `span_metrics` table:

- PK = destination app item name
- `span_count`: MergeFunc that adds `existing.(int) + new.(int)` → increment by 1
- `is_exposed`: MergeFunc that ORs `existing.(bool) || new.(bool)` → set true if source is "internet"

```
Record{
    "app_item_name": destination,
    "span_count": 1,
    "is_exposed": (source == "internet"),
}
```

**Handling source-only app items (e.g., `internet`):**
App items that only appear as sources (never as destinations) will NOT have a `span_metrics` record. The
`GetBusinessImpact` API must handle this case — if no `span_metrics` record exists for an app item, use `span_count = 0`
and `is_exposed = false`.

---

### 4. `backend/api/api.go`

**`APIBackend` struct:** `db *db.DB` field.

**`New(database *db.DB) *APIBackend`** — accepts and stores DB.

---

**`GetCatalog(ctx context.Context) (*CatalogResponse, error)`:**

1. Fetch all records from `app_items` via `db.All(ctx, "app_items")`
2. Fetch all records from `components` via `db.All(ctx, "components")`
3. Group components by `app_item_name`
4. For each app_item, build `CatalogAppItem`:
    - Set `Name`, `Type` from the app_item record
    - For each component belonging to this app item:
        - Parse `piis` JSON field → `[]PIIType`
        - Build `CatalogComponent` with appropriate fields based on `component_type`
    - If no components exist, set `Components` to empty slice (not nil — must serialize as `[]` not `null`)
5. Return `CatalogResponse` with all app items keyed by name

---

**`GetConnections(ctx context.Context) ([]ConnectionEntry, error)`:**

1. Fetch all records from `connections` via `db.All(ctx, "connections")`
2. Fetch all records from `connection_components` via `db.All(ctx, "connection_components")`
3. Group connection_components by `connection_id`
4. For each connection, build `ConnectionEntry`:
    - Set `Source`, `Destination` from connection record
    - For each connection_component with matching `connection_id`:
        - Build `ConnectionComponent` with `component_type` and the relevant detail field (path/topic/query)
5. Return slice of all `ConnectionEntry`

Note: No PIIs in connection components — matches assignment expected output.

---

**`GetBusinessImpact(ctx context.Context) (*BusinessImpactResponse, error)`:**

1. Fetch all records from `app_items` via `db.All(ctx, "app_items")`
2. Fetch all records from `span_metrics` via `db.All(ctx, "span_metrics")`
3. Build a map of `app_item_name → span_metrics record` for lookup
4. Compute `total_span_count` = sum of all `span_count` values across all span_metrics records
5. Fetch all records from `components` via `db.All(ctx, "components")`
6. Group components by `app_item_name`, collect unique PII types per app item:
    - Parse each component's `piis` JSON → `[]string`
    - Use a `map[string]bool` set to deduplicate PII types across all components of an app item
7. For each app_item, calculate scores:

```
unique_pii_count = len(unique PII types for this app item)
pii_score = min(100, unique_pii_count * 15)

span_count = span_metrics[app_item].span_count  (0 if no record)
traffic_score = 0.0
if total_span_count > 0:
    traffic_score = (float64(span_count) / float64(total_span_count)) * 100

is_exposed = span_metrics[app_item].is_exposed  (false if no record)
exposure_score = 100.0 if is_exposed else 0.0

score = (pii_score * 0.4) + (traffic_score * 0.3) + (exposure_score * 0.3)
```

8. Determine `risk_level` from score:

| Condition     | Risk Level |
|---------------|------------|
| `score >= 70` | CRITICAL   |
| `score >= 50` | HIGH       |
| `score >= 25` | MEDIUM     |
| `score < 25`  | LOW        |

9. Return `BusinessImpactResponse` with all app items keyed by name

---

### 5. `backend/processor/pii.go` — PII Detection (new file)

Extract PII detection into a separate file for clarity and testability.

**`detectPIIs(texts ...string) []PIIType`:**

- Compile regexes once at package level (using `var` + `regexp.MustCompile`)
- Concatenate all non-empty texts into one string
- Run each regex/detection against the concatenated string
- Return deduplicated `[]PIIType`

**Package-level compiled regexes:**

```
emailRegex      = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
phoneRegex      = regexp.MustCompile(`\+\d[\d\-]{8,}\d`)
creditCardRegex = regexp.MustCompile(`\b\d{13,19}\b`)  // fallback for bare numbers
```

**String-presence checks (not regex):**

```
strings.Contains(text, `"credit_card"`)  → CREDIT_CARD
strings.Contains(text, `"password"`)     → PASSWORD
```

Combined: CREDIT_CARD is detected if EITHER `"credit_card"` key is present OR `creditCardRegex` matches.

---

### 6. Test Files

**`backend/processor/processor_test.go`:**

- Use table-driven tests with hand-crafted span subsets
- Test 1: Process a NETWORK span → verify app_items (source SERVICE, dest SERVICE), component (ENDPOINT with path),
  connection, span_metrics
- Test 2: Process a MESSAGE span → verify destination QUEUE type, QUEUE component with topic, connection
- Test 3: Process a QUERY span → verify destination DATABASE type, QUERY component with query, connection
- Test 4: Process a span with `source = "internet"` → verify INTERNET type, `is_exposed = true` on destination
- Test 5: Process spans with PII in req_body → verify PIIs detected and stored on component
- Test 6: Process spans with PII in resp_body → verify PIIs detected on component
- Test 7: Process same component from multiple spans → verify PIIs are merged (unioned), span_count incremented
- Test 8: Process the full 100-span dataset → verify total app_items count = 13, total connections = 12

**`backend/processor/pii_test.go`:**

- Test each PII type detection independently
- Test EMAIL regex with valid/invalid patterns
- Test PHONE regex
- Test CREDIT_CARD detection (both key-presence and digit regex)
- Test PASSWORD key-presence
- Test mixed payload with multiple PII types → verify all detected
- Test payload with no PII → verify empty result

**`backend/api/api_test.go`:**

- Setup: create DB, populate tables manually or via processor, then test API methods
- Test `GetCatalog`: verify structure matches expected format, components grouped correctly, PIIs present
- Test `GetConnections`: verify all connections present with correct components, no PIIs
- Test `GetBusinessImpact`: verify score calculations match formula, risk levels correct
- Test `GetBusinessImpact` with known values: replicate the assignment's 4-span example and verify exact scores (
  mysupermarket-service = 43.5, users-service = 19.5, etc.)

---

## Component ID Generation Strategy

| Entity               | Primary Key Formula                                                |
|----------------------|--------------------------------------------------------------------|
| App Item             | `name` (string, e.g., `"users-service"`)                           |
| Component            | `fmt.Sprintf("%s:%s", appItemName, identifier)`                    |
| Connection           | `fmt.Sprintf("%s:%s", source, destination)`                        |
| Connection Component | `fmt.Sprintf("%s:%s:%s", connectionID, componentType, identifier)` |
| Span Metric          | `app_item_name` (string)                                           |

Where `identifier` = path (ENDPOINT), topic (QUEUE), or query (QUERY).

---

## Key Design Decisions

1. **Use `*db.DB` concrete type** (not `db.Database` interface) because `InsertOnConflict` with `MergeFunc` is essential
   for PII merging and span_count incrementing, and these methods only exist on the concrete type.
2. **Single `components` table** with a `component_type` discriminator and optional `path`/`topic`/`query` fields,
   rather than three separate tables. Simpler schema, fewer queries in `GetCatalog`.
3. **Single `CatalogComponent` struct** with `json:"omitempty"` on variant fields. Produces correct JSON without
   interface casting.
4. **PIIs stored as JSON-encoded `[]string`** in the `piis` field. Merged via `InsertOnConflict` + `MergeFunc` that
   unions two JSON arrays.
5. **`connection_components` stores detail fields directly** (path/topic/query) to avoid extra lookups in
   `GetConnections`.
6. **`span_count` incrementing** via `InsertOnConflict` + `MergeFunc(existing.(int) + new.(int))`.
7. **`is_exposed` OR-merge** via `InsertOnConflict` + `MergeFunc(existing.(bool) || new.(bool))`.
8. **Source-only app items** (like `internet`) have no `span_metrics` record. The API handles missing records
   gracefully (defaults to 0/false).
9. **Risk level thresholds** per assignment: `>=70 CRITICAL`, `>=50 HIGH`, `>=25 MEDIUM`, `<25 LOW`.
10. **PII detection extracted to `pii.go`** — separate file with compiled regexes for testability.

---

## IMPLEMENTATION CHECKLIST

1. Update `models/models.go`: Add `AppItemType` type and constants (`SERVICE`, `DATABASE`, `QUEUE`, `INTERNET`)
2. Update `models/models.go`: Add `PIIType` type and constants (`EMAIL`, `PHONE`, `CREDIT_CARD`, `PASSWORD`)
3. Update `models/models.go`: Add `ComponentType` type and constants (`ENDPOINT`, `QUEUE` component, `QUERY`
   component) — use distinct Go names to avoid collision with AppItemType
4. Update `models/models.go`: Add `RiskLevel` type and constants (`LOW`, `MEDIUM`, `HIGH`, `CRITICAL`)
5. Update `models/models.go`: Add `CatalogResponse` and `CatalogAppItem` structs
6. Update `models/models.go`: Add `CatalogComponent` struct with `ComponentType`, `Path` (omitempty), `Topic` (
   omitempty), `Query` (omitempty), `PIIs` fields
7. Update `models/models.go`: Add `ConnectionEntry` and `ConnectionComponent` structs (no PIIs field)
8. Update `models/models.go`: Add `BusinessImpactResponse`, `AppItemImpact`, `ImpactBreakdown` structs
9. Update `main.go`: Add `import "github.com/alma/assignment/db"` and `import "github.com/alma/assignment/backend/api"`
10. Update `main.go`: Declare package-level `var database *db.DB`
11. Update `main.go`: Implement `createDBSchema()` — assign `database = db.New()`, create all 5 tables with correct
    schemas using `context.Background()`
12. Update `main.go`: Change `processor.New()` to `processor.New(database)`
13. Update `main.go`: After processing, create `apiBackend := api.New(database)` and call `GetCatalog`,
    `GetConnections`, `GetBusinessImpact`, printing results as JSON
14. Update `backend/processor/processor.go`: Add `db *db.DB` field to `SpanProcessor` struct, update
    `New(database *db.DB)` constructor, add `import "github.com/alma/assignment/db"`
15. Create `backend/processor/pii.go`: Implement `detectPIIs(texts ...string) []PIIType` with compiled regexes for
    EMAIL, PHONE, CREDIT_CARD, PASSWORD
16. Update `backend/processor/processor.go`: Implement `Process()` Step A — extract `spanType`, `source`, `destination`
    from span attributes
17. Update `backend/processor/processor.go`: Implement `Process()` Step B — determine source and destination app item
    types
18. Update `backend/processor/processor.go`: Implement `Process()` Step C — `InsertOnConflict(ConflictDoNothing)` for
    both source and destination app items
19. Update `backend/processor/processor.go`: Implement `Process()` Step D — build component ID and determine component
    type + identifier field
20. Update `backend/processor/processor.go`: Implement `Process()` Step E — collect payload texts and call
    `detectPIIs()`
21. Update `backend/processor/processor.go`: Implement `Process()` Step F — `InsertOnConflict(ConflictDoUpdate)` with
    PII union `MergeFunc` for component upsert
22. Update `backend/processor/processor.go`: Implement `Process()` Step G — `InsertOnConflict(ConflictDoNothing)` for
    connection upsert
23. Update `backend/processor/processor.go`: Implement `Process()` Step H — `InsertOnConflict(ConflictDoNothing)` for
    connection_component upsert
24. Update `backend/processor/processor.go`: Implement `Process()` Step I — `InsertOnConflict(ConflictDoUpdate)` with
    `MergeFunc` for span_count increment and is_exposed OR-merge
25. Update `backend/api/api.go`: Add `db *db.DB` field to `APIBackend` struct, update `New(database *db.DB)`
    constructor, add necessary imports
26. Update `backend/api/api.go`: Implement `GetCatalog(ctx) (*CatalogResponse, error)` — fetch app_items and components,
    group by app_item_name, parse PIIs JSON, build response
27. Update `backend/api/api.go`: Implement `GetConnections(ctx) ([]ConnectionEntry, error)` — fetch connections and
    connection_components, group by connection_id, build response
28. Update `backend/api/api.go`: Implement `GetBusinessImpact(ctx) (*BusinessImpactResponse, error)` — fetch all tables,
    compute PII/traffic/exposure scores, determine risk levels
29. Update `backend/api/api.go`: Add helper `riskLevel(score float64) RiskLevel` with correct thresholds (>=70
    CRITICAL, >=50 HIGH, >=25 MEDIUM, <25 LOW)
30. Create `backend/processor/pii_test.go`: Unit tests for `detectPIIs` — test each PII type individually, mixed
    payloads, empty payloads
31. Create `backend/processor/processor_test.go`: Unit tests for `Process()` — test NETWORK/MESSAGE/QUERY spans, PII
    detection, internet exposure, component deduplication, span_count accumulation
32. Create `backend/api/api_test.go`: Unit tests for `GetCatalog`, `GetConnections`, `GetBusinessImpact` — test with
    known data, verify exact scores, verify risk levels
33. Run `go test ./...` to verify all tests pass
34. Run `go run main.go` to verify the program runs end-to-end without errors
