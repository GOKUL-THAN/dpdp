# 25-Module Architecture

## Module Index

|   # | Module                            | Responsibility                                         |
| --: | --------------------------------- | ------------------------------------------------------ |
|   1 | Tenant and Residency Platform     | Tenants, organizations, regions and data residency     |
|   2 | Identity and Access               | OIDC, RBAC, ABAC and session security                  |
|   3 | Regulatory Intelligence           | Jurisdictions, laws, guidance and versioned provisions |
|   4 | Regulatory Applicability          | Organization applicability decisions                   |
|   5 | Policy and Configuration          | Organization-wide privacy policy settings              |
|   6 | System and Processing Inventory   | Systems, activities, purposes and lineages             |
|   7 | Data Discovery and Classification | Source ingestion and classification                    |
|   8 | Data Catalog and Lineage          | Governed data assets and source lineage                |
|   9 | Consent and Preferences           | Consent and preference event ledger                    |
|  10 | Legal Basis Management            | Purpose validity and legal-basis register              |
|  11 | Privacy Notices                   | Notice versioning and publication                      |
|  12 | Rights Request Management         | Subject rights workflow                                |
|  13 | Retention Management              | Retention schedules and holds                          |
|  14 | Deletion and Suppression          | Region-aware data deletion                             |
|  15 | Vendor and Processor Governance   | Vendor, contract and subprocessor governance           |
|  16 | Transfer Assessment               | International transfer mechanisms and risk             |
|  17 | Privacy Assessments               | PIA/DPIA and remediation                               |
|  18 | Incident and Breach               | Incident response and notification assessment          |
|  19 | Controls and Evidence             | Control catalogue and evidence                         |
|  20 | Audit and Assurance               | Formal audit, findings and reports                     |
|  21 | Workflow and Task Orchestration   | State machines and task routing                        |
|  22 | Integration and Connectors        | Enterprise system and webhook integration              |
|  23 | AI Privacy Intelligence           | Permission-aware RAG and document analysis             |
|  24 | Reporting and Analytics           | Executive, operational and audit reporting             |
|  25 | Notifications and Administration  | Notifications, configuration, jobs and support         |

## Module Dependencies

```mermaid
flowchart LR
  M1["1 Tenant/Residency"] --> M2["2 Identity/Access"]
  M1 --> M3["3 Regulatory Intelligence"]
  M1 --> M5["5 Policy"]
  M2 --> M6
  M3 --> M4["4 Applicability"]
  M4 --> M5
  M5 --> M6["6 Inventory"]
  M6 --> M7["7 Discovery"]
  M7 --> M8["8 Catalog"]
  M5 --> M9["9 Consent"]
  M6 --> M10["10 Legal Basis"]
  M4 --> M11["11 Notices"]
  M6 --> M11
  M9 --> M12["12 Rights"]
  M8 --> M12
  M6 --> M13["13 Retention"]
  M13 --> M14["14 Deletion"]
  M6 --> M15["15 Vendors"]
  M15 --> M16["16 Transfers"]
  M4 --> M17["17 Assessments"]
  M6 --> M17
  M6 --> M18["18 Incidents"]
  M5 --> M19["19 Controls"]
  M19 --> M20["20 Audits"]
  M9 --> M21["21 Workflows"]
  M12 --> M21
  M14 --> M21
  M18 --> M21
  M21 --> M22["22 Integrations"]
  M3 --> M23["23 AI"]
  M8 --> M23
  M19 --> M24["24 Reporting"]
  M20 --> M24
  M21 --> M25["25 Notifications"]
```

## Foundation Modules

Modules 1–5 establish identity, tenant boundary, regional policy and jurisdiction context. They should not depend on operational privacy modules.

## Operational Modules

Modules 6–20 implement privacy operations. Each module must publish domain events but remain operable under explicit local state transitions.

## Automation Modules

Modules 21–25 provide orchestration, integrations, AI, reporting and notifications. They consume domain contracts and must not own source-of-truth records owned by another module.

## Module API Contract

Each module owns:

- A domain package.
- Database migrations.
- REST endpoints.
- Domain events.
- Authorization policies.
- Outbound integration adapters.
- Unit, integration and isolation tests.
- Architecture and API documentation.

## Dependency Rules

- Operational modules may depend on foundation modules.
- Foundation modules must not import operational modules.
- Cross-module database access is prohibited.
- Module interactions use repositories, domain services or events.
- Cross-region operations use explicit transfer and residency policies.
