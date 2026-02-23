# INNOVATE OUTPUT

[MODE: INNOVATE]

This document explores alternative approaches, trade-offs, and design possibilities for each major dimension of the
implementation. Nothing here is a decision — all ideas are presented as possibilities to consider.

---

## 1. PII Detection Strategy

### Option A — Regex-Only

Scan all free-text payload fields with compiled regexes (EMAIL, PHONE, CREDIT_CARD, PASSWORD). Simple, fast, zero
dependencies.

- **Pro:** Pure Go, no external packages, easy to extend with new patterns
- **Pro:** Works on raw string payloads without needing to parse JSON
- **Con:** Regex for credit cards (`\b\d{13,19}\b`) could false-positive on other long-digit IDs
- **Con:** The PASSWORD pattern (key-presence `"password"`) could fire on unrelated field names if the regex is not
  precise

### Option B — JSON-Aware Key Scanning

Parse each payload as `map[string]interface{}` first, then look at key names and value shapes structurally.

- **Pro:** No false positives from substrings — only fires on actual JSON key `"password"`, not on a path like
  `/reset-password`
- **Pro:** Could recursively walk nested objects (e.g., `credit_card.number`)
- **Con:** Payloads that fail JSON parsing are silently skipped (some `ebpf.db.query.values` may be JSON arrays, not
  objects)
- **Con:** Slightly more code; must handle both array and object shapes

### Option C — Hybrid: JSON-Parse First, Regex Fallback

Attempt JSON parse; if successful walk keys/values structurally; otherwise fall back to regex on raw string.

- **Pro:** Best of both worlds — precision for JSON payloads, coverage for raw strings
- **Con:** More complex; two code paths to maintain and test

### Option D — Configurable PII Detector Interface

Define a `PIIDetector` interface with `Detect(text string) []PIIType`. Default implementation uses regex; callers can
inject alternatives.

- **Pro:** Highly testable — tests can inject a deterministic detector
- **Pro:** Future-proof: swap in an LLM-based or rules-engine detector without touching processor logic
- **Con:** Adds interface indirection that may be over-engineered for this scope

---

## 2. PIIs Storage in Components

### Option A — JSON-encoded `[]string` in `piis` field

Store the PII list as a JSON-encoded string (e.g., `"[\"EMAIL\",\"PHONE\"]"`) using `FieldTypeJSON`.

- **Pro:** Single field, directly supported by `FieldTypeJSON`
- **Pro:** Easy to decode in API layer with `json.Unmarshal`
- **Con:** The MergeFunc for union must decode two JSON strings, union, re-encode — three allocs per span

### Option B — Separate `component_piis` join table

Table: `component_piis (id PK, component_id, pii_type)`. One row per (component, PII type) pair.

- **Pro:** No JSON marshaling; each row is a simple string-string pair
- **Pro:** Easy to query "all components that have CREDIT_CARD" with a simple `Where` filter
- **Con:** More rows, more tables, more `InsertOnConflict` calls per span
- **Con:** API join logic becomes more complex

### Option C — Bitmask integer field

Encode PIIs as a bitmask (`EMAIL=1, PHONE=2, CREDIT_CARD=4, PASSWORD=8`). Store as `FieldTypeInt`.

- **Pro:** O(1) OR-merge with a single integer; no JSON at all
- **Pro:** Extremely compact
- **Con:** Harder to read in debug output; adding a new PII type is a schema migration concern
- **Con:** Not self-documenting when viewing raw DB records

---

## 3. Component Identity / PK Strategy

### Observation from Assignment

The assignment's expected catalog output shows `/users/user-789` as-is — **no path normalization is expected**. Each
unique path is a separate component.

### Option A — `appItemName:identifier` composite string

For endpoints: `"users-service:/users/user-789"`. For queries: `"postgres-db:INSERT INTO users ..."`. For queues:
`"kafka:orders-topic"`.

- **Pro:** Simple, human-readable, easy to reconstruct, guarantees uniqueness across app items
- **Con:** Query strings can be very long — the PK becomes a long string

### Option B — Hash-Based PKs

Use `fmt.Sprintf("%x", sha256(appItemName+":"+identifier))[:12]` as the component PK; store full identifier separately.

- **Pro:** Fixed-length PKs regardless of query/path length
- **Con:** PKs are opaque; harder to debug; hash collisions (negligible but non-zero)
- **Con:** Requires computing a hash on every span — added complexity for little benefit at this scale

### Option C — `appItemName:componentType:identifier` triple

E.g., `"users-service:ENDPOINT:/users/user-789"`, `"kafka:QUEUE:orders-topic"`.

- **Pro:** Avoids collision if a service has an endpoint and queue topic with the same name (unlikely but possible)
- **Pro:** Self-documenting PK
- **Con:** Even longer PK strings

---

## 4. Connection → Component Linkage

The assignment's `GetConnections` output groups components **per (source, destination) connection pair**. Components in
connections represent which components on the destination are accessed by the source.

### Option A — `connection_components` join table

Separate table linking `connection_id → component_id`. Connection PK = `source:destination`.

- **Pro:** Fully normalized; de-duplication of components across connections
- **Pro:** Can use `InsertOnConflict(ConflictDoNothing)` to naturally deduplicate component entries per connection
- **Con:** Two-step query: fetch connections, then fetch their components; or use a Join

### Option B — Embed component IDs as JSON array in connections record

Store component references as a JSON array inside the connection record.

- **Pro:** Single-table lookup for `GetConnections`; no join needed
- **Con:** Mutation is harder — must decode, append, re-encode on every span; merging concurrent writes safely requires
  careful MergeFunc

### Option C — Denormalized flat table

One row per (source, destination, component_id) — no separate connections table.

- **Pro:** Simplest query: `Select("connection_components").Where("source", ...).Execute()`
- **Pro:** `InsertOnConflict(ConflictDoNothing)` naturally deduplicates
- **Con:** No separate "connections" entity — grouping must happen in the API layer
- **Con:** If connections need their own metadata later, there's no place for it

### Option D — Use DB Join capability

Keep the normalized two-table design but use `db.Join("connections", "connection_components").On(...)` for fetching.

- **Pro:** Utilizes the existing `JoinBuilder` which is already implemented and tested
- **Pro:** One call instead of N+1 calls per connection
- **Con:** The Join returns flattened `table.field` keys; API layer must parse those key names

---

## 5. Span Metrics / Traffic Tracking

The Business Impact formula needs `service_span_count` (spans where app item is destination) and
`total_span_count_in_system` (total spans processed).

### Option A — `span_count` field on app_items table with MergeFunc increment

Increment `span_count` on the app_items record every time the app item appears as a destination.

- **Pro:** Uses MergeFunc elegantly; counter is always up-to-date after processing
- **Pro:** No separate table needed
- **Con:** Mixes mutable metrics with static catalog data in the same record

### Option B — Separate `app_item_metrics` table

One row per app_item with `span_count` incremented via `InsertOnConflict` + MergeFunc.

- **Pro:** Clean separation of concerns — catalog data vs. metrics
- **Con:** Extra table and join needed when computing business impact

### Option C — Count on-demand in `GetBusinessImpact`

Don't store span counts at all. At query time, scan through existing data.

- **Pro:** Zero extra storage; no MergeFunc complexity in processor
- **Con:** O(n) scan over all records at query time; less efficient
- **Con:** Harder to get accurate span counts from aggregated connection records

### Option D — Track `span_count` directly on components, aggregate per app_item

Track call frequency at the component level; sum per app_item in the API layer.

- **Pro:** Fine-grained traffic info — know which endpoint gets the most traffic
- **Con:** Aggregating to app-item level requires summing across components; more complex query

---

## 6. DB Injection / Wiring Pattern

### Option A — Global var in main.go + constructor injection

`var database *db.DB` in `main.go`; passed as `db.Database` interface to `processor.New(db)` and `api.New(db)`.

- **Pro:** Simple, idiomatic Go; no hidden globals in sub-packages
- **Pro:** `db.Database` interface makes unit testing easy — can inject a mock or a fresh DB

### Option B — Context propagation

Store the DB in `context.Context` using a key; retrieve it inside processor/API via `ctx.Value(dbKey)`.

- **Pro:** No constructor changes needed; very flexible
- **Con:** Type-unsafe without careful key management; makes dependencies invisible/implicit
- **Con:** Anti-pattern in Go for non-request-scoped values like a DB

### Option C — Package-level singleton in `db` package

`db.DefaultDB = db.New()` as a package-level var in `db/memory.go`.

- **Pro:** Zero-parameter constructors for processor and API
- **Con:** Global mutable state; tests that run in parallel will interfere with each other
- **Con:** Breaks the clean architecture principle — sub-packages should not own application state

---

## 7. API Response Types — Component Representation

The assignment examples show a single `"components"` array per app item, with different shapes depending on type (`path`
for ENDPOINT, `topic` for QUEUE, `query` for QUERY). PIIs are included in catalog components but **not** in connection
components.

### Option A — `[]interface{}` components

`CatalogAppItem.Components []interface{}` holds mixed component types.

- **Pro:** Simple to assemble from heterogeneous sources
- **Con:** Callers must type-assert; not type-safe at compile time

### Option B — Typed component wrapper with `Kind` discriminator + omitempty

A single `Component` struct with all optional fields:

```
Component {
    ComponentType string   // "ENDPOINT", "QUEUE", "QUERY"
    Path          string   // ENDPOINT only (omitempty)
    Topic         string   // QUEUE only (omitempty)
    Query         string   // QUERY only (omitempty)
    PIIs          []PIIType // present in catalog output, absent in connections
}
```

- **Pro:** Single concrete type; fully type-safe; `omitempty` produces identical JSON to the assignment examples
- **Pro:** No interface casting needed anywhere
- **Con:** "Optional" fields that are only meaningful for certain types

### Option C — Separate typed structs per component type

`EndpointComponent`, `QueueComponent`, `QueryComponent` each with their own struct. Collect into `[]interface{}` for
serialization.

- **Pro:** Type-safe per-variant; clear which fields belong to which type
- **Con:** Requires interface slice for the aggregated `components` field
- **Con:** More boilerplate to assemble

---

## 8. PII Ownership — Which Payload Fields to Scan

### Observation from Assignment

The assignment explicitly shows:

- `/checkout` gets `CREDIT_CARD` from `req_body` (span-001)
- `/users/user-789` gets `EMAIL`, `PHONE` from `resp_body` (span-005)
- `INSERT INTO users...` gets `EMAIL`, `PHONE` from `db.query.values` (span-003)
- `orders-topic` has no PII from `queue.payload` (span-015)

So **both req_body and resp_body** must be scanned, as well as `queue.payload` and `db.query.values`.

### Option A — Scan all payload fields unconditionally

Scan `req_body`, `resp_body`, `queue.payload`, `db.query.values` for all span types.

- **Pro:** Simplest implementation; matches assignment expected output exactly
- **Pro:** No distinction between PII entering vs. leaving — captures everything

### Option B — Scan only direction-appropriate fields

- For `kind=server`: scan `req_body` (data arriving at destination)
- For `kind=client`: scan `resp_body` (data returned by destination)

- **Pro:** More semantically accurate about data flow direction
- **Con:** The assignment examples show scanning both `req_body` AND `resp_body` regardless of kind
- **Con:** More complex logic for unclear benefit

---

## 9. Exposure Tracking for Business Impact

The assignment says: `Exposure_Score = 100` if the app item receives traffic from INTERNET source (i.e., any span has
`ebpf.source = "internet"` with that app item as destination).

### Option A — Boolean `internet_facing` field on app_items

Set to `true` during processing if `source == "internet"` and this app_item is the destination.

- **Pro:** Simple; directly maps to the formula
- **Pro:** Can be set with `Upsert` — once true, stays true

### Option B — Derive from connections at query time

Check if a connection exists with `source = "internet"` and `destination = appItem` when computing the score.

- **Pro:** No extra field needed on app_items; computed from existing data
- **Con:** Extra query per app item during `GetBusinessImpact`

### Option C — Track on a dedicated `exposure` table

One row per (app_item, exposure_type) pair.

- **Pro:** Extensible to other exposure types in the future
- **Con:** Over-engineered for a single boolean flag

---

## 10. Total Span Count for Traffic Score

The formula needs `total_span_count_in_system` = total number of spans processed. This is a global counter.

### Option A — Store as a record in a metadata/config table

A single row: `{ key: "total_span_count", value: N }`.

- **Pro:** Persisted in DB; queryable by API layer
- **Con:** Need to create a table just for one value

### Option B — Return total_span_count from `Process()`

`Process()` stores it in the DB or the API receives it as a parameter.

- **Pro:** No extra table; clean data flow
- **Con:** Couples API to processor return value

### Option C — Sum `span_count` across all app_items

Since every span has exactly one destination, summing all per-destination span_counts equals total spans.

- **Pro:** No separate tracking; derived from existing data
- **Pro:** Mathematically correct: `total = sum of all destination counts`
- **Con:** Requires iterating all app_items and summing — but N is small (13 app items)

---

## 11. Testing Strategy

### Option A — Unit tests with hand-crafted spans

Create small, deterministic span lists in test code and assert exact DB state and API output.

- **Pro:** Fast, deterministic, no I/O
- **Pro:** Tests are self-documenting — the span fixtures describe exactly what behavior is being tested

### Option B — Golden-file tests using `ebpf_spans.json`

Process all 100 real spans and compare `GetCatalog`, `GetConnections`, `GetBusinessImpact` output against a golden JSON
file.

- **Pro:** Tests the full system behavior on real data; catches regressions across all 100 spans
- **Con:** If the golden file is wrong, all assertions are wrong; requires careful initial generation

### Option C — Table-driven tests

One test function per method; each row is a `{name, spans, expected}` triple.

- **Pro:** Standard Go testing idiom; very readable
- **Pro:** Easy to add new cases without new test functions

---

## 12. Risk Level Boundaries

The assignment specifies these thresholds — no reason to deviate:

| Range  | Level    |
|--------|----------|
| 0–24   | LOW      |
| 25–49  | MEDIUM   |
| 50–69  | HIGH     |
| 70–100 | CRITICAL |

---

## 13. `internet` App Item — Components

### Observation from Assignment

The assignment's expected catalog output shows `internet` with `"components": []` — no components are attributed to
`internet`.

### Option A — Never create components for internet

Only create components for the destination. Since `internet` is always a source (never a destination), it naturally has
no components.

- **Pro:** Correct by construction; no special-casing needed
- **Pro:** Matches the expected output exactly

### Option B — Explicitly skip component creation when source is internet

Add an explicit guard: `if dest == "internet" { skip component creation }`.

- **Pro:** Defensive programming; clearer intent
- **Con:** Redundant — internet is never a destination in the dataset, so this guard never fires

---

## 14. Processor Architecture — One Pass vs. Multi-Pass

### Option A — Single pass over spans

Process each span once: upsert app items, upsert component, detect PIIs, upsert connection, update metrics.

- **Pro:** O(n) time; minimal memory usage
- **Pro:** Simple linear flow

### Option B — Two-pass processing

Pass 1: collect all (source, destination, type) pairs to pre-populate all app items.
Pass 2: process components, PIIs, connections with app item types already resolved.

- **Pro:** Could resolve ambiguous app item types
- **Con:** In the actual dataset there are no type conflicts. Two passes solve a non-existent problem.
- **Con:** Twice the iteration

---

## 15. `GetConnections` — Component Detail in Output

The assignment shows components in connections output **without PIIs** — just `component_type` + the identifying field (
`path`/`topic`/`query`).

### Option A — Include only component_type + identifier (no PIIs)

Match the assignment example exactly.

- **Pro:** Matches expected output
- **Pro:** Simpler — just the component identity, not its full metadata

### Option B — Include PIIs in connection components too

Enrich the connection output with PII info for each component.

- **Pro:** More informative — caller sees PII exposure per connection at a glance
- **Con:** Not shown in the assignment examples; might be unexpected

---

## Summary of Most Impactful Decisions

These are the choices that most affect correctness, code quality, and efficiency — worth explicit confirmation before
moving to planning:

1. **PII detection** — Option A (regex-only) is simplest and sufficient for the given dataset. Option C (hybrid) is more
   robust but adds complexity beyond the scope.

2. **Component PK** — Option A (`appItemName:identifier`) is simple and human-readable. The assignment shows paths
   as-is (no normalization), so this is sufficient.

3. **PIIs storage** — Option A (JSON array in field) is simplest. Option B (join table) is more queryable but adds
   complexity.

4. **Component type struct** — Option B (single struct with discriminator + `omitempty`) is the cleanest: one concrete
   type, no interfaces, produces correct JSON.

5. **Traffic tracking** — Option A (span_count field on app_items with MergeFunc) is elegant. Total span count can be
   derived by summing all per-app-item counts (Section 10 Option C).

6. **DB wiring** — Option A (constructor injection) is the clear winner: idiomatic Go, testable, no global state.

7. **Payload scanning** — Option A (scan all payload fields) matches the assignment exactly. Both req_body and resp_body
   must be scanned.

8. **GetConnections components** — Option A (no PIIs) matches the assignment's expected output format.
