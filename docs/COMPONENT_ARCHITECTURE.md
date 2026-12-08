# Component Architecture

## Logical View

```mermaid
flowchart TB
  subgraph Edge
    WAF[WAF and DDoS Protection]
    GW[API Gateway]
  end

  subgraph ControlPlane[Control Plane]
    API[Go REST API]
    TEN[Tenant and Identity]
    REG[Regulatory Intelligence]
    WFM[Workflow Orchestration]
    ADM[Administration]
  end

  subgraph DataPlane[Regional Data Plane]
    OPS[Privacy Operations]
    DISC[Discovery Workers]
    RIGHTS[Rights Workers]
    DEL[Deletion Workers]
    EVT[Event Consumers]
  end

  subgraph Data
    PG[(PostgreSQL)]
    REDIS[(Redis)]
    SEARCH[(OpenSearch)]
    VECTOR[(pgvector)]
  end

  subgraph AI
    ING[Document Ingestion]
    RET[Retriever]
    GEN[Cited Generator]
  end

  WAF --> GW --> API
  API --> TEN
  API --> REG
  API --> WFM
  API --> ADM
  API --> OPS
  OPS --> PG
  OPS --> REDIS
  DISC --> SEARCH
  OPS --> EVT
  EVT --> RIGHTS
  EVT --> DEL
  ING --> VECTOR
  RET --> VECTOR
  RET --> PG
  RET --> GEN
```

## Backend Runtime

- `cmd/api`: HTTP entry point.
- `cmd/worker`: background event and job consumer.
- `cmd/migrator`: migration and tenancy bootstrap.
- `internal/<module>`: domain service, repositories and API handlers.
- `pkg`: approved shared technical primitives.

## Module Boundary Pattern

Each module contains:

- Domain entities and state transitions.
- Repository interfaces.
- Authorization policies.
- Application services.
- REST transport adapters.
- Event publishers and consumers.
- Tests and migrations.

## Control Plane

The control plane owns tenant, organization, identity, regulatory, policy and workflow metadata that must be consistently available across regions.

The control plane must not become a general repository for customer personal data. It stores only identifiers, policy metadata and minimum operational context.

## Data Plane

The regional data plane owns customer-specific privacy operations, discovery data and evidence processing. Routing is region-aware and authorized by the residency policy.

## Worker Model

Workers receive signed or authenticated jobs with:

- Tenant and organization
- Region
- Operation
- Idempotency key
- Policy version
- Correlation ID
- Required permissions

Workers must verify tenancy and authorization before every external or data operation.
