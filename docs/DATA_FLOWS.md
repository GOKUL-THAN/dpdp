# Data Flow Diagrams

## Regulatory Change Flow

```mermaid
flowchart LR
  SRC[Approved Regulatory Source] --> ING[Source Ingestion]
  ING --> RAW[Immutable Source Record]
  RAW --> CMP[Change Comparison]
  CMP --> IMP[Reviewable Impact]
  IMP --> LEG[Legal Reviewer]
  LEG -->|Approved| PUB[Published Provision]
  LEG -->|Rejected| REV[Revision Record]
  PUB --> AI[AI RAG Corpus]
  PUB --> APP[Applicability Evaluator]
```

## Discovery Flow

```mermaid
sequenceDiagram
  participant User
  participant API
  participant Worker
  participant Connector
  participant RegionDB
  participant Steward

  User->>API: Create discovery job
  API->>RegionDB: Store scoped job
  API->>Worker: Publish authorized job
  Worker->>Connector: Read approved data sources
  Connector-->>Worker: Metadata and bounded samples
  Worker->>RegionDB: Store classification candidates
  Steward->>API: Review and approve classifications
  API->>RegionDB: Promote governed inventory
```

## Consent Withdrawal Flow

```mermaid
flowchart LR
  SUB[Data Subject] --> CH[Consent Channel]
  CH --> EVT[Immutable Consent Event]
  EVT --> DEC[Purpose Eligibility Decision]
  DEC --> WF[Propagation Workflow]
  WF --> CRM[CRM Adapter]
  WF --> ANALYTICS[Analytics Adapter]
  WF --> OPS[Operational Systems]
  WF --> AUD[Audit Evidence]
```

## Rights Request Flow

```mermaid
sequenceDiagram
  participant Subject
  participant Intake
  participant API
  participant Verifier
  participant Worker
  participant Evidence

  Subject->>Intake: Submit request
  Intake->>API: Create request
  API->>Verifier: Identity verification task
  Verifier-->>API: Verification result
  API->>Worker: Scope and execute approved tasks
  Worker->>Evidence: Store signed evidence
  Worker-->>API: Completion status
  API->>Subject: Approved response
```

## Deletion Flow

```mermaid
flowchart LR
  REQ[Approved Deletion Request] --> HOLD[Check Legal Hold]
  HOLD -->|Hold Active| BLOCK[Reject or Queue]
  HOLD -->|No Hold| RET[Retention Evaluation]
  RET -->|Eligible| APPROVE[Human Approval]
  RET -->|Not Eligible| KEEP[Record Exception]
  APPROVE --> JOB[Deletion Job]
  JOB --> C1[Regional Connector 1]
  JOB --> C2[Regional Connector 2]
  C1 --> VER[Verification]
  C2 --> VER
  VER --> EV[Deletion Evidence]
```

## AI RAG Flow

```mermaid
flowchart LR
  DOC[Approved Source Documents] --> SAN[Ingestion Sanitization]
  SAN --> CH[Chunking and Metadata]
  CH --> EMB[Embedding]
  EMB --> IDX[(Tenant pgvector Namespace)]

  Q[Authorized User Query] --> POL[Permission and Tenant Filter]
  POL --> RET[Retriever]
  IDX --> RET
  RET --> GEN[LLM Generator]
  GEN --> CIT[Citation and Uncertainty Check]
  CIT --> OUT[Grounded Response]
  OUT --> REV[Human Review Where Required]
```

## Trust Boundaries

- Public network to WAF/API gateway.
- API gateway to control plane.
- Control plane to regional data plane.
- Data plane to customer systems.
- Customer documents to ingestion and AI.
- Workers to evidence storage.
- AI provider to application and retrieval pipeline.
