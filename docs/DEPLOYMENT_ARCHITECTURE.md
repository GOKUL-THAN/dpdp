# Deployment Architecture

## Recommended Initial Deployment

Deploy the modular monolith with:

- Stateless API replicas.
- Separate worker deployments.
- PostgreSQL primary and regional replicas.
- pgvector-enabled PostgreSQL for permission-filtered assistant embeddings.
- Redis for cache and coordination.
- OpenSearch for operational and privacy-assistant legal-metadata search.
- NATS for initial event transport.
- Object storage for evidence and documents.
- Prometheus and Grafana.
- OpenTelemetry collector.
- Vault or cloud secrets manager.
- Keycloak.

## Logical Kubernetes Layout

```mermaid
flowchart TB
  subgraph GlobalControl[Global Control Plane]
    INGRESS[Ingress and WAF]
    API[Privacy OS API]
    WK[Control Workers]
  end

  subgraph RegionEU[Regional Data Plane EU]
    EUAPI[Regional API Workers]
    EUPG[(Regional PostgreSQL)]
    EUOBJ[(Regional Evidence Store)]
  end

  subgraph RegionIN[Regional Data Plane India]
    INAPI[Regional API Workers]
    INPG[(Regional PostgreSQL)]
    INOBJ[(Regional Evidence Store)]
  end

  INGRESS --> API
  API --> WK
  API --> EUAPI
  API --> INAPI
  EUAPI --> EUPG
  EUAPI --> EUOBJ
  INAPI --> INPG
  INAPI --> INOBJ
```

## Data Residency

Tenant configuration identifies:

- Primary processing region.
- Allowed regions.
- Prohibited regions.
- Cross-region transfer approval.
- Evidence storage region.
- AI processing region.
- Backup region.

Customer personal data must not be copied into a lower-control region for convenience. Replication and disaster recovery must be region authorized.

## Cloud Portability

Adapters are used for:

- Secret managers.
- Object storage.
- Identity providers.
- Managed PostgreSQL.
- Managed Redis and OpenSearch.
- NATS/Kafka.
- LLM providers.

## Availability

- API and worker deployments use multiple replicas.
- PostgreSQL uses automated failover.
- Redis uses appropriate replication or an externally managed equivalent.
- Queues use durable persistence and dead-letter handling.
- Regional services have independent scaling and failure domains.

## Disaster Recovery

Backups must be encrypted, region-aware and access restricted. Recovery tests include:

- Control-plane database restore.
- Regional database restore.
- Object storage evidence restore.
- Queue replay.
- Identity reconfiguration.
- Worker and connector reactivation.

## Security Deployment

- Private databases and internal queues.
- Network policies and workload identity.
- No static database credentials for applications.
- Secrets injected through runtime identities.
- Container image signing and admission verification.
- Regularly restricted infrastructure management.
