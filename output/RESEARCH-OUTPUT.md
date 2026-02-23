# RESEARCH OUTPUT

## 1. Project Structure Overview

- **Language:** Go 1.24.2, module `github.com/alma/assignment`
- **No external dependencies** — only stdlib.
- **Entry point:** `main.go` — calls `createDBSchema()` (currently empty), loads spans from `data/ebpf_spans.json`, then
  calls `processor.Process()`.
- **Processor:** `backend/processor/processor.go` — `SpanProcessor.Process()` is a stub (returns nil).
- **API:** `backend/api/api.go` — `APIBackend` struct with stubs for `GetCatalog`, `GetConnections` (and
  `GetBusinessImpact` needed).
- **Models:** `models/models.go` — defines `RawSpan` (id, kind, name, start_at, end_at, attributes map) and
  `RawSpansFile`.
- **DB:** `db/memory.go` — full in-memory database with CreateTable, Insert, Upsert, InsertOnConflict,
  InsertBatchOnConflict, Select/Where/Execute, Join, Count, All, etc. `db/interface.go` defines the `Database`
  interface.
- **eBPF Agent:** `ebpf_agent/ebpf.go` — reads and parses the JSON spans file.

## 2. Current State of Implementation

All TODO items are unimplemented:

- `createDBSchema()` in `main.go` is empty
- `Process()` in `processor.go` returns nil without doing anything
- `GetCatalog`, `GetConnections` in `api.go` are missing
- `GetBusinessImpact` is not even stubbed yet
- No PII types or component structs defined in `models.go`

## 3. Database Capabilities (db/memory.go)

- **TableSchema:** Name, Fields (Name, Type, Nullable), PrimaryKey, Indexes
- **Field types:** string, int, bool, time, json
- **Operations:** CreateTable, Insert, Upsert, InsertOnConflict (with ConflictDoNothing, ConflictDoUpdate, MergeFuncs),
  InsertBatch, InsertBatchOnConflict, UpsertBatch, Get, Delete, Select().Where().Limit().Execute(), All(), Count(),
  Join().On().Type().Where().Execute()
- **Join types:** InnerJoin, LeftJoin
- **Conflict handling:** ConflictError, ConflictDoNothing, ConflictDoUpdate with optional MergeFuncs for custom merge
  logic (e.g., incrementing counters, appending to lists)
- Joined records are returned with prefixed keys: `"tableName.fieldName"`
- DB is a singleton-like pattern; there is no global instance currently — `db.New()` creates a new DB. The processor and
  API will need to share the same DB instance.

## 4. RawSpan Structure

```go
type RawSpan struct {
Id         string            `json:"id"`
Kind       string            `json:"kind"` // "server", "client", "producer", "consumer"
Name       string            `json:"name"`
StartAt    time.Time         `json:"start_at"`
EndAt      time.Time         `json:"end_at"`
Attributes map[string]string `json:"attributes,omitempty"`
}
```

Key attributes used:

- `ebpf.span.type`: "NETWORK", "MESSAGE", "QUERY"
- `ebpf.source`: source app item name
- `ebpf.destination`: destination app item name
- `ebpf.http.path`: HTTP endpoint path (NETWORK spans)
- `ebpf.http.method`: HTTP method
- `ebpf.http.req_body`: request body JSON string
- `ebpf.http.resp_body`: response body JSON string
- `ebpf.queue.topic`: Kafka topic name (MESSAGE spans)
- `ebpf.action`: "queue.produce" or "queue.consume" (MESSAGE spans)
- `ebpf.queue.payload`: message payload JSON string
- `ebpf.db.query`: SQL/NoSQL query string (QUERY spans)
- `ebpf.db.query.values`: query parameter values JSON array string
- `ebpf.db.system`: "postgres", "mongodb"

## 5. Span Data Analysis (data/ebpf_spans.json)

**Total spans:** 100 (span-001 through span-100)

### Discovered App Items (from source/destination fields):

| App Item                | Type     | Reason                       |
|-------------------------|----------|------------------------------|
| `internet`              | INTERNET | source is "internet"         |
| `mysupermarket-service` | SERVICE  | general service              |
| `users-service`         | SERVICE  | general service              |
| `billing-service`       | SERVICE  | general service              |
| `analytics-service`     | SERVICE  | general service              |
| `order-processor`       | SERVICE  | general service              |
| `payment-processor`     | SERVICE  | general service              |
| `inventory-service`     | SERVICE  | general service              |
| `notification-service`  | SERVICE  | general service              |
| `kafka`                 | QUEUE    | destination of MESSAGE spans |
| `postgres-db`           | DATABASE | destination of QUERY spans   |
| `orders-mongo`          | DATABASE | destination of QUERY spans   |
| `payments-mongo`        | DATABASE | destination of QUERY spans   |

**Total unique app items: 13**

### Discovered Components (belong to destination):

**mysupermarket-service (ENDPOINT components):**

- `/signup` (from internet→mysupermarket-service)
- `/signin` (from internet→mysupermarket-service)
- `/cart/add` (from internet→mysupermarket-service)
- `/cart` (from internet→mysupermarket-service)
- `/cart/remove` (from internet→mysupermarket-service)
- `/checkout` (from internet→mysupermarket-service)

**users-service (ENDPOINT components):**

- `/users` (from mysupermarket-service→users-service)
- `/users/user-789` (from mysupermarket-service→users-service)
- `/users/user-456` (from mysupermarket-service→users-service)
- `/users/user-111` (from mysupermarket-service→users-service)
- `/users/user-333` (from mysupermarket-service→users-service)

**billing-service (ENDPOINT components):**

- `/pay` (from mysupermarket-service→billing-service)
- `/checkout` (from mysupermarket-service→billing-service)
- `/cancel` (from mysupermarket-service→billing-service)

**analytics-service (ENDPOINT components):**

- `/log` (from mysupermarket-service→analytics-service)
- `/metric` (from mysupermarket-service→analytics-service)

**kafka (QUEUE components):**

- `orders-topic` (produce & consume)
- `payments-topic` (produce & consume)
- `inventory-topic` (produce & consume)
- `notifications-topic` (produce & consume)

**postgres-db (QUERY components):**

- `INSERT INTO users (username, email, phone) VALUES ($1, $2, $3) RETURNING id`
- `SELECT id, username, email, phone FROM users WHERE username = $1`
- `SELECT id, username, email, phone FROM users WHERE id = $1`

**orders-mongo (QUERY components):**

- `db.orders.insertOne({order_id: ..., user_id: ..., total: ..., status: 'processing'})`
- `db.orders.find({status: 'processing'}).limit(10)`
- `db.orders.updateOne({order_id: 'order-101'}, {$set: {status: 'shipped'}})`

**payments-mongo (QUERY components):**

- `db.transactions.insertOne({transaction_id: ..., order_id: ..., amount: ..., status: 'success'})`

### Connections (source → destination):

1. internet → mysupermarket-service
2. mysupermarket-service → users-service
3. mysupermarket-service → billing-service
4. mysupermarket-service → analytics-service
5. mysupermarket-service → kafka
6. users-service → postgres-db
7. order-processor → kafka
8. order-processor → orders-mongo
9. payment-processor → kafka
10. payment-processor → payments-mongo
11. inventory-service → kafka
12. notification-service → kafka

## 6. PII Analysis

Scanning all request bodies, response bodies, query values, and queue payloads for PII:

### PII Types Found:

| PII Type        | Pattern/Example                                                                                                  |
|-----------------|------------------------------------------------------------------------------------------------------------------|
| **EMAIL**       | `john.doe@email.com`, `jane.doe@email.com`, `mike.brown@email.com`, `sarah.lee@email.com` — regex: email pattern |
| **PHONE**       | `+1-555-123-4567`, `+1-555-987-6543`, `+1-555-222-3333`, `+1-555-444-5555` — phone number pattern                |
| **CREDIT_CARD** | `4532015112830366`, `5425233430109903`, `4916338506082832`, `4024007103939509` — 13-19 digit card numbers        |
| **PASSWORD**    | `secret123`, `pass456`, `mypass789`, `janepass` — field named "password"                                         |

### PII per Component (destination-side):

**mysupermarket-service:**

- `/signup`: EMAIL, PHONE, PASSWORD (in req_body)
- `/signin`: PASSWORD (in req_body)
- `/checkout`: CREDIT_CARD (in req_body)
- `/cart/add`: (none — just user_id, product_id, quantity)
- `/cart`: (none)
- `/cart/remove`: (none)

**users-service:**

- `/users`: EMAIL, PHONE (in req_body and resp_body)
- `/users/user-789`: EMAIL, PHONE (in resp_body)
- `/users/user-456`: EMAIL, PHONE (in resp_body)
- `/users/user-111`: EMAIL, PHONE (in resp_body)
- `/users/user-333`: EMAIL, PHONE (in resp_body)

**billing-service:**

- `/pay`: CREDIT_CARD (in req_body)
- `/checkout`: (none — just order_id, transaction_id)
- `/cancel`: (none)

**analytics-service:**

- `/log`: (none — just event data, user_id)
- `/metric`: (none — just metric data)

**kafka (queue topics):**

- `orders-topic`: (none — just order data, user_id, product data)
- `payments-topic`: (none — just transaction data)
- `inventory-topic`: (none)
- `notifications-topic`: EMAIL (in payload: `"email": "john.doe@email.com"` and `"email": "sarah.lee@email.com"`)

**postgres-db:**

- INSERT query: EMAIL, PHONE (in query.values)
- SELECT queries: EMAIL, PHONE (in query text referencing email/phone columns; actual values in query.values are just
  usernames/ids — but the returned data from the query would contain email/phone)

Note: For QUERY spans, PII can be in `ebpf.db.query.values`. The INSERT queries have email and phone in the values
array. The SELECT queries have usernames/ids in values but the query itself selects email and phone columns.

**orders-mongo:**

- insertOne: (none — just order_id, user_id, total, status)
- find: (none)
- updateOne: (none)

**payments-mongo:**

- insertOne: (none — just transaction data)

## 7. Traffic Count per App Item (as destination)

Counting spans where each app item appears as `ebpf.destination`:

| App Item              | Incoming Span Count                                                                                                                              |
|-----------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|
| mysupermarket-service | 24 spans (spans: 001,004,007,008,009,010,028,031,034,035,036,037,048,051,052,053,064,065,066,068,071,074,075,078,090,093,094) — need exact count |
| users-service         | 10 spans                                                                                                                                         |
| billing-service       | 9 spans                                                                                                                                          |
| analytics-service     | 10 spans                                                                                                                                         |
| kafka                 | 20 spans                                                                                                                                         |
| postgres-db           | 8 spans                                                                                                                                          |
| orders-mongo          | 5 spans                                                                                                                                          |
| payments-mongo        | 3 spans                                                                                                                                          |
| internet              | 0 (never a destination)                                                                                                                          |
| order-processor       | 0 (never a destination)                                                                                                                          |
| payment-processor     | 0 (never a destination)                                                                                                                          |
| inventory-service     | 0 (never a destination)                                                                                                                          |
| notification-service  | 0 (never a destination)                                                                                                                          |

(Note: exact counts need verification during implementation)

## 8. Internet Exposure

App items that receive traffic from `internet` (source = "internet"):

- **mysupermarket-service** — YES (direct internet-facing)
- All others — NO

## 9. Architectural Observations

- The processor and API both need access to the same DB instance. Currently there is no shared/global DB. This will need
  to be established — either via a global singleton or by passing the DB to both processor and API.
- `main.go` currently only calls `Process()` but doesn't call any API methods. The API methods will need to query the DB
  that was populated by `Process()`.
- The `createDBSchema()` function needs to create tables before processing.
- Component uniqueness: A component is uniquely identified by its type + identifying attribute (path for ENDPOINT, topic
  for QUEUE, query for QUERY) within a destination app item.

## 10. Questions / Observations

1. **DB sharing pattern:** How should the DB instance be shared between processor and API? Most likely a
   global/singleton or dependency injection.
2. **Query component uniqueness:** For QUERY components, each unique query string is a separate component. The same
   query executed multiple times (e.g., same SELECT) should be one component.
3. **Queue component uniqueness:** For QUEUE components, topic name + action (produce/consume) or just topic name? The
   assignment example shows just topic without action distinction. Multiple producers/consumers on the same topic would
   be one component.
4. **PII detection approach:** Need to scan all text bodies (req_body, resp_body, queue.payload, db.query.values) for
   PII patterns using regex or JSON key inspection.
5. **PASSWORD as PII:** The data contains passwords in signup/signin request bodies. The assignment examples don't
   mention PASSWORD, but the instructions say to "investigate" and "discover what types of sensitive data flow through
   the system." Passwords are clearly sensitive PII.
