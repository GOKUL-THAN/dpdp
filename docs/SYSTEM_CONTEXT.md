# System Context Diagram

```mermaid
flowchart LR
  DS[Data Subject] --> UI[GLOBAL PRIVACY OS]
  USER[Privacy, Legal and Security Users] --> UI
  ADMIN[Tenant and Organization Administrators] --> UI
  AUD[Auditor] --> UI

  UI --> KC[Keycloak]
  UI --> PG[(PostgreSQL)]
  UI --> RD[(Redis)]
  UI --> OS[(OpenSearch)]
  UI --> PV[(pgvector)]
  UI --> NATS[NATS]
  UI --> OBJ[(Evidence Storage)]

  UI --> ERP[Enterprise Systems]
  UI --> CRM[CRM and Case Systems]
  UI --> IAM[Identity Providers]
  UI --> SRC[Official Regulatory Sources]
  UI --> STORE[Customer SaaS and Data Stores]
  UI --> LLM[Approved LLM Provider]
  UI --> CM[Cloud Monitoring and Secrets]

  WK[Regional Workers] --> UI
  CN[Customer-Side Connectors] --> UI
```

## External Actors

- Data subjects interact through consent, rights and notice channels.
- Privacy, legal and security users manage governance workflows.
- Auditors receive read-only evidence access.
- System administrators configure tenants, organizations and integrations.
- Automated services execute bounded jobs under service identities.

## External Systems

- Keycloak provides OIDC and identity federation.
- PostgreSQL stores transaction records.
- Redis stores operational cache and short-lived coordination state.
- OpenSearch supports discovery and investigation search.
- pgvector stores permission-aware regulatory embeddings.
- NATS distributes domain events.
- Regional object storage holds evidence and extracted documents.
- Enterprise systems provide or receive privacy operations.
- Official sources provide laws and guidance.
- LLM providers provide optional AI inference behind policy controls.
