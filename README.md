# Telemetry Data Analyzer

A Go application that analyzes eBPF-based telemetry spans from a distributed system, discovers services, detects PII
data flows, maps inter-service connections, and calculates business impact scores.

## Overview

The system ingests raw spans (captured by eBPF agents on Kubernetes clusters) and produces:

1. **App Catalog** – a map of all discovered app items (services, databases, queues, internet) with their components.
2. **PII Detection** – identification of sensitive data (emails, phone numbers, credit cards, passwords) flowing through
   each component.
3. **Connection Map** – all source → destination connections with the components accessed in each.
4. **Business Impact Scores** – a weighted score per app item based on PII sensitivity, traffic volume, and internet
   exposure.

## Project Structure

```
├── main.go                         # Entry point – schema creation, span loading, output
├── models/models.go                # Shared types, constants, and helpers
├── db/
│   ├── interface.go                # Database interface definitions
│   └── memory.go                   # In-memory database implementation
├── backend/
│   ├── processor/
│   │   ├── processor.go            # Span processing – extracts & stores app items, components, connections, metrics
│   │   ├── pii.go                  # PII detection via regex/heuristic matching
│   │   ├── processor_test.go       # Processor unit tests
│   │   └── pii_test.go             # PII detection unit tests
│   └── api/
│       ├── api.go                  # API backend – GetCatalog, GetConnections, GetBusinessImpact
│       └── api_test.go             # API unit tests
├── ebpf_agent/ebpf.go              # Loads raw spans from JSON
├── data/ebpf_spans.json            # Sample telemetry data
└── go.mod
```

## What Was Implemented

### Task 1 – App Catalog (`GetCatalog`)

- **Span Processing** (`backend/processor/processor.go`): Each span is parsed to extract source and destination app
  items. The app item type is determined by:
    - `"internet"` source → `INTERNET`
    - `QUERY` span type → destination is `DATABASE`
    - `MESSAGE` span type → destination is `QUEUE`
    - Otherwise → `SERVICE`
- **Component Extraction**: Components are derived from the destination side of each span:
    - `NETWORK` spans → `EndpointComponent` (HTTP path)
    - `MESSAGE` spans → `QueueComponent` (Kafka topic)
    - `QUERY` spans → `QueryComponent` (SQL query)
- **Database Schema** (`main.go`): Five tables are created – `app_items`, `components`, `connections`,
  `connection_components`, and `span_metrics` – with appropriate primary keys and indexes.
- **API** (`backend/api/api.go`): `GetCatalog` queries all app items and joins their components to build the catalog
  response.

### Task 1.1 – PII Detection

- **PII Scanner** (`backend/processor/pii.go`): Scans HTTP request/response bodies, queue payloads, and DB query values
  using regex patterns and keyword heuristics:
    - `EMAIL` – standard email regex
    - `PHONE` – international phone number pattern
    - `CREDIT_CARD` – 13–19 digit numbers or `"credit_card"` keyword
    - `PASSWORD` – `"password"` keyword detection
- **PII Merging**: When the same component appears in multiple spans, detected PIIs are merged (union) via a custom
  merge function on upsert, ensuring no duplicates.
- PIIs are stored as JSON arrays on each component record and returned in the catalog.

### Task 1.2 – App Item Connections (`GetConnections`)

- **Connection Tracking**: Each span creates a connection record keyed by `source:destination`. Components accessed
  through each connection are stored in a separate `connection_components` table.
- **API**: `GetConnections` returns all connections with their aggregated components.

### Task 2 – Business Impact Score (`GetBusinessImpact`)

- **Span Metrics**: As spans are processed, the processor tracks per-destination span counts and internet exposure flags
  in the `span_metrics` table.
- **Score Calculation** (weighted formula):
  ```
  Score = (PII_Score × 0.4) + (Traffic_Score × 0.3) + (Exposure_Score × 0.3)
  ```
    - **PII Score**: `min(100, unique_pii_type_count × 15)`
    - **Traffic Score**: `(service_span_count / total_span_count) × 100`
    - **Exposure Score**: `100` if internet-facing, `0` otherwise
- **Risk Levels**: `LOW` (0–24), `MEDIUM` (25–49), `HIGH` (50–69), `CRITICAL` (70–100)

## How to Run

### Prerequisites

- [Go 1.24+](https://go.dev/doc/install)

### Run the program

```bash
cd alma-backend-assignment
go run main.go
```

This will:

1. Load spans from `data/ebpf_spans.json`
2. Process all spans (extract app items, components, connections, PIIs, metrics)
3. Print the **Catalog**, **Connections**, and **Business Impact** results as JSON to stdout

### Run the tests

```bash
go test ./...
```

Run with verbose output:

```bash
go test -v ./...
```

Run with coverage:

```bash
go test -cover ./...
```

## Design Decisions

- **Upsert-based processing**: Spans are processed one at a time using upserts with conflict resolution (do-nothing or
  merge), making the pipeline idempotent and order-independent.
- **PII union merging**: A custom merge function ensures that PII lists grow monotonically across multiple spans hitting
  the same component.
- **Indexed lookups**: The `components` and `connection_components` tables are indexed on their foreign keys for
  efficient queries in the API layer.
- **Separation of concerns**: Processing logic (extraction & storage) lives in `processor`, while read/aggregation logic
  lives in `api`. Shared types and constants are centralized in `models`.
