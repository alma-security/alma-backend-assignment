# Analyze Telemetry Data Assignment

**Please read the entire document carefully before starting.**

## Overview

Your goal is to analyze telemetry data that arrived from a customer's production environment.

A **span** represents a single operation or request in a distributed system - it captures metadata about internet-to-service communication, service-to-service communication, database queries, or message queue interactions. The system receives spans from eBPF-based observability agents that are installed on customer Kubernetes clusters.

### Provided Components

**db/memory.go** - An in-memory database with ORM-like operations. Supports table creation, CRUD operations, queries with filters, and JOIN operations. See `db/example_test.go` for usage examples. **Make sure you go over the interfaces in `db/interface.go` to understand available operations for efficient database operations.**

**main.go** - The entry point that calls `createDBSchema()` to initialize the database schema, then processes spans. Implement `createDBSchema` to create the necessary tables.

**backend/processor/processor.go** - The span processor with a `Process` method. This is the entry point where spans arrive for processing.

**backend/api/api.go** - The API backend that should expose `GetCatalog` and `GetConnections`. Implement these methods to return data from the database.

### Example Spans

The following example spans will be used throughout this assignment to illustrate expected behavior:

```json
[
  {
    "id": "span-001",
    "attributes": {
      "ebpf.span.type": "NETWORK",
      "ebpf.source": "internet",
      "ebpf.destination": "mysupermarket-service",
      "ebpf.http.path": "/checkout",
      "ebpf.http.req_body": "{\"user_id\": \"user-789\", \"cart_id\": \"cart-456\", \"credit_card\": {\"number\": \"4532015112830366\", \"expiry\": \"12/25\", \"cvv\": \"123\"}}"
    }
  },
  {
    "id": "span-005",
    "attributes": {
      "ebpf.span.type": "NETWORK",
      "ebpf.source": "mysupermarket-service",
      "ebpf.destination": "users-service",
      "ebpf.http.path": "/users/user-789",
      "ebpf.http.resp_body": "{\"id\": \"user-789\", \"username\": \"johndoe\", \"email\": \"john.doe@email.com\", \"phone\": \"+1-555-123-4567\"}"
    }
  },
  {
    "id": "span-015",
    "attributes": {
      "ebpf.span.type": "MESSAGE",
      "ebpf.source": "mysupermarket-service",
      "ebpf.destination": "kafka",
      "ebpf.queue.topic": "orders-topic",
      "ebpf.action": "queue.produce",
      "ebpf.queue.payload": "{\"order_id\": \"order-101\", \"user_id\": \"user-789\"}"
    }
  },
  {
    "id": "span-003",
    "attributes": {
      "ebpf.span.type": "QUERY",
      "ebpf.source": "users-service",
      "ebpf.destination": "postgres-db",
      "ebpf.db.system": "postgres",
      "ebpf.db.query": "INSERT INTO users (username, email, phone) VALUES ($1, $2, $3)",
      "ebpf.db.query.values": "[\"johndoe\", \"john.doe@email.com\", \"+1-555-123-4567\"]"
    }
  }
]
```

---

## Task 1: App Catalog

Implement support for `GetCatalog` (in `backend/api/api.go`) to return all discovered app items.

### What you need to do:

1. **Analyze and store spans in `Process`** (in `backend/processor/processor.go`) - Parse the incoming spans, extract app item information, and store in the database
2. **Implement `GetCatalog`** (in `backend/api/api.go`) - Retrieve and return the catalog from the database

### Expected Output

The catalog should contain all app items discovered from the spans, including:
- App item name
- App item type (`AppItemType`: SERVICE, DATABASE, QUEUE, INTERNET)
- Components belonging to each app item

### What is an App Item?

An **App Item** represents a discoverable entity in your distributed system. It is identified by its name (extracted from `ebpf.source` or `ebpf.destination` attributes) and has a type:
- **SERVICE** - A microservice (e.g., `order-processor`, `users-service`)
- **DATABASE** - A database instance (e.g., `postgres-db`, `orders-mongo`)
- **QUEUE** - A message broker (e.g., `kafka`)
- **INTERNET** - External traffic coming from outside the cluster (e.g., user browsers, mobile apps)

**How to determine the App Item type:**
- If the source is `internet`, it is INTERNET
- If the span type is `QUERY`, the **destination** is a DATABASE
- If the span type is `MESSAGE`, the **destination** is a QUEUE
- Otherwise, the app item is a SERVICE

### What is a Component?

A **Component** represents a specific interface or operation that belongs to the app item that hosts it. Components always belong to the **destination** app item in a span, as they represent the entry point being accessed on that service.

Component types:
- **EndpointComponent** - An HTTP endpoint (e.g., `GET /users/{id}`, `POST /api/orders`)
- **QueueComponent** - A Kafka topic interaction (e.g., produce to `orders-topic`, consume from `orders-topic`)
- **QueryComponent** - A database operation (e.g., `SELECT` on `users` table, `INSERT` into `orders` table)

**Component Ownership Example:** When `mysupermarket-service` calls `GET /users/user-789` on `users-service`, the `EndpointComponent` for `/users/user-789` belongs to `users-service` (the destination), not to `mysupermarket-service` (the source).

### Example: From Spans to Catalog

Using the example spans from the Overview section:

**Expected Catalog Output:**
```json
{
  "app_items": {
    "internet": {
      "name": "internet",
      "type": "INTERNET",
      "components": []
    },
    "mysupermarket-service": {
      "name": "mysupermarket-service",
      "type": "SERVICE",
      "components": [
        {
          "component_type": "ENDPOINT",
          "path": "/checkout"
        }
      ]
    },
    "users-service": {
      "name": "users-service",
      "type": "SERVICE",
      "components": [
        {
          "component_type": "ENDPOINT",
          "path": "/users/user-789"
        }
      ]
    },
    "kafka": {
      "name": "kafka",
      "type": "QUEUE",
      "components": [
        {
          "component_type": "QUEUE",
          "topic": "orders-topic"
        }
      ]
    },
    "postgres-db": {
      "name": "postgres-db",
      "type": "DATABASE",
      "components": [
        {
          "component_type": "QUERY",
          "query": "INSERT INTO users (username, email, phone) VALUES ($1, $2, $3)"
        }
      ]
    }
  }
}
```

### Guidelines

- Look at the `ebpf.source` and `ebpf.destination` attributes to identify app items
- The `ebpf.span.type` attribute tells you if it's a NETWORK, MESSAGE, or QUERY span

---

## Task 1.1: PII Detection

PII (Personally Identifiable Information) is sensitive data that can identify individuals. You should detect PIIs flowing through the telemetry traffic and associate them with the relevant components.

### PII Ownership

PIIs are always associated with the **component** that exposes them, which belongs to the **destination** app item (the entry point of the service being called).

**PII Ownership Example:** When `mysupermarket-service` calls `GET /users/user-789` on `users-service` and the response contains an EMAIL, the PII belongs to the `/users/user-789` endpoint component, which belongs to `users-service`. The PII does not belong to `mysupermarket-service` (the caller).

### What you need to do:

1. **Investigate the spans** - Explore `data/ebpf_spans.json` to discover what types of sensitive data flow through the system
2. **Define PII types** - Based on your investigation, add a `PIIType` type and constants in `models/models.go`. Then add a `PIIs` field to the component structs
3. **Detect and associate PIIs** - Scan span data for all PII types found and link them to the relevant components
4. **Update `GetCatalog`** - Return components with their PII metadata

### Example: From Spans to PII Detection

Using the example spans from the Overview section:

**Expected Catalog Output with PIIs:**
```json
{
  "app_items": {
    "internet": {
      "name": "internet",
      "type": "INTERNET",
      "components": []
    },
    "mysupermarket-service": {
      "name": "mysupermarket-service",
      "type": "SERVICE",
      "components": [
        {
          "component_type": "ENDPOINT",
          "path": "/checkout",
          "piis": ["CREDIT_CARD"]
        }
      ]
    },
    "users-service": {
      "name": "users-service",
      "type": "SERVICE",
      "components": [
        {
          "component_type": "ENDPOINT",
          "path": "/users/user-789",
          "piis": ["EMAIL", "PHONE"]
        }
      ]
    },
    "kafka": {
      "name": "kafka",
      "type": "QUEUE",
      "components": [
        {
          "component_type": "QUEUE",
          "topic": "orders-topic",
          "piis": []
        }
      ]
    },
    "postgres-db": {
      "name": "postgres-db",
      "type": "DATABASE",
      "components": [
        {
          "component_type": "QUERY",
          "query": "INSERT INTO users (username, email, phone) VALUES ($1, $2, $3)",
          "piis": ["EMAIL", "PHONE"]
        }
      ]
    }
  }
}
```

---

## Task 1.2: App Item Connections

Implement support for `GetConnections` (in `backend/api/api.go`) to return all app-item-to-app-item connections.

### What you need to do:

1. **Extract connections in `Process`** (in `backend/processor/processor.go`) - Identify communications between app items
2. **Implement `GetConnections`** (in `backend/api/api.go`) - Retrieve and return all connections from the database

### Example: From Spans to Connections

Using the example spans from the Overview section:

**Expected Connections Output:**
```json
[
  {
    "source": "internet",
    "destination": "mysupermarket-service",
    "components": [
      {
        "component_type": "ENDPOINT",
        "path": "/checkout"
      }
    ]
  },
  {
    "source": "mysupermarket-service",
    "destination": "users-service",
    "components": [
      {
        "component_type": "ENDPOINT",
        "path": "/users/user-789"
      }
    ]
  },
  {
    "source": "mysupermarket-service",
    "destination": "kafka",
    "components": [
      {
        "component_type": "QUEUE",
        "topic": "orders-topic"
      }
    ]
  },
  {
    "source": "users-service",
    "destination": "postgres-db",
    "components": [
      {
        "component_type": "QUERY",
        "query": "INSERT INTO users (username, email, phone) VALUES ($1, $2, $3)"
      }
    ]
  }
]
```

### Guidelines

- Every span represents a connection from `ebpf.source` to `ebpf.destination`
- Group connections by source + destination, aggregating all components into a list
- The component type depends on the span type (NETWORK → ENDPOINT, MESSAGE → QUEUE, QUERY → QUERY)

---

## Task 2: Business Impact Score

Implement support for `GetBusinessImpact` (in `backend/api/api.go`) to calculate and return a business impact score for each app item.

### Purpose

The Business Impact Score measures how significant a service is to the organization running it. This score helps security and operations teams prioritize which services need the most attention for security reviews, incident response, and resource allocation.

### What you need to do:

1. **Track impact metrics in `Process`** (in `backend/processor/processor.go`) - Collect the metrics needed for impact calculation as spans are processed
2. **Implement `GetBusinessImpact`** (in `backend/api/api.go`) - Calculate and return the business impact score for each app item

### Impact Score Formula

The Business Impact Score is calculated using the following weighted formula:

```
BusinessImpactScore = (PII_Score × 0.4) + (Traffic_Score × 0.3) + (Exposure_Score × 0.3)
```

Where each component is normalized to a 0-100 scale:

#### 1. PII Score (Weight: 40%)

Measures the sensitivity of data flowing through the service based on the count of unique PII types detected.

```
PII_Score = min(100, unique_pii_type_count × 15)
```

**Example:** A service handling 3 differnet types of pii (pii_type1, pii_type2, pii_type3) → `3 × 15 = 45`

#### 2. Traffic Score (Weight: 30%)

Measures the volume of traffic the service handles relative to total system traffic.

```
Traffic_Score = (service_span_count / total_span_count_in_system) × 100
```

Where `service_span_count` = all incoming spans (where app item is destination).

#### 3. Exposure Score (Weight: 30%)

Measures whether the service is exposed to external traffic (internet-facing).

```
Exposure_Score = 100  (if receives traffic from INTERNET source)
Exposure_Score = 0    (if only receives internal traffic)
```

### Example: Business Impact Calculation

Using the example spans from the Overview section (4 spans total):

**Service: `mysupermarket-service`**
- Handles 1 unique PII type (CREDIT_CARD) → PII_Score = `1 × 15 = 15`
- Destination in 1 span out of 4 total spans → Traffic_Score = `(1/4) × 100 = 25`
- Receives traffic from internet → Exposure_Score = `100`

**Final Score:** `(15 × 0.4) + (25 × 0.3) + (100 × 0.3) = 6 + 7.5 + 30 = 43.5`

**Service: `users-service`**
- Handles 2 unique PII types (EMAIL, PHONE) → PII_Score = `2 × 15 = 30`
- Destination in 1 span out of 4 total spans → Traffic_Score = `(1/4) × 100 = 25`
- Does not receive traffic directly from internet → Exposure_Score = `0`

**Final Score:** `(30 × 0.4) + (25 × 0.3) + (0 × 0.3) = 12 + 7.5 + 0 = 19.5`

### Expected Output

Using the example spans from the Overview section:

```json
{
  "business_impact": {
    "internet": {
      "name": "internet",
      "score": 0.0,
      "breakdown": {
        "pii_score": 0,
        "traffic_score": 0.0,
        "exposure_score": 0
      },
      "risk_level": "LOW"
    },
    "mysupermarket-service": {
      "name": "mysupermarket-service",
      "score": 43.5,
      "breakdown": {
        "pii_score": 15,
        "traffic_score": 25.0,
        "exposure_score": 100
      },
      "risk_level": "MEDIUM"
    },
    "users-service": {
      "name": "users-service",
      "score": 19.5,
      "breakdown": {
        "pii_score": 30,
        "traffic_score": 25.0,
        "exposure_score": 0
      },
      "risk_level": "LOW"
    },
    "kafka": {
      "name": "kafka",
      "score": 7.5,
      "breakdown": {
        "pii_score": 0,
        "traffic_score": 25.0,
        "exposure_score": 0
      },
      "risk_level": "LOW"
    },
    "postgres-db": {
      "name": "postgres-db",
      "score": 19.5,
      "breakdown": {
        "pii_score": 30,
        "traffic_score": 25.0,
        "exposure_score": 0
      },
      "risk_level": "LOW"
    }
  }
}
```

### Risk Level Classification

| Score Range | Risk Level |
|-------------|------------|
| 70-100 | CRITICAL |
| 50-69 | HIGH |
| 25-49 | MEDIUM |
| 0-24 | LOW |

### Guidelines

- PII Score should be calculated as the sum of unique PII types across all components within the app item
- An app item is internet-exposed if **any** span has `ebpf.source = "internet"` with that app item as the destination

---

## Getting Started

You might need to install Go if you don't have it: https://go.dev/doc/install

```bash
cd assignment
go run main.go
go test ./...
```

Run the program to see the current output, then implement the processor and API methods.

---

## Development Principles

Write production-ready code following these principles:
- **Clean Code** - Write readable, maintainable code with clear naming and logical structure,  Structure your code so new features can be added easily
- **Efficiency** - Optimize for performance db queries
- **Tested** - Write unit tests for your implementation with good coverage
- **Error Handling** - Handle errors gracefully, provide meaningful error messages
