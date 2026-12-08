# Personal Data Inventory and Classification

## Scope

The inventory is tenant- and organisation-scoped. It supports manually registered assets and a bounded connector-import API, plus category, purpose, legal-basis, owner, source, storage, recipient, retention, sensitivity, jurisdiction, lineage, and classification-history metadata.

The module stores descriptive information about processing; it does not determine legal basis or make legal conclusions. Jurisdiction levels are configured by each organisation and are not represented as official statutory labels.

## Persistence and isolation

Migration `000006_data_inventory` creates:

- `data_inventory_assets` for asset records.
- `personal_data_categories` for the starter category catalog.
- `tenant_classification_schemes` for organisation-defined jurisdiction levels.
- `data_asset_classification_history` for classification changes.
- `data_asset_lineage` for source-to-destination relationships.
- `data_discovery_integrations` and `data_discovery_runs` as persistence foundations for connector execution.

Tenant-owned tables use PostgreSQL RLS with `FORCE ROW LEVEL SECURITY`. API persistence sets `app.tenant_id` transaction-locally. Composite foreign keys ensure an asset, its organisation, classification history, and lineage endpoints belong to the same tenant and organisation. HTTP endpoints also require an authenticated tenant membership.

## API

All inventory endpoints require a bearer token and `X-Tenant-ID` (or the authenticated tenant claim). Organisation-scoped endpoints require an organisation identifier.

| Endpoint                                       | Methods   | Purpose                                                          |
| ---------------------------------------------- | --------- | ---------------------------------------------------------------- |
| `/api/v1/inventory/assets`                     | GET, POST | Filter/search and register assets                                |
| `/api/v1/inventory/assets/{id}`                | GET       | Read one asset                                                   |
| `/api/v1/inventory/assets/{id}/classification` | PATCH     | Update sensitivity/categories and configured jurisdiction labels |
| `/api/v1/inventory/assets/{id}/history`        | GET       | Read classification history                                      |
| `/api/v1/inventory/categories`                 | GET       | List supported category codes                                    |
| `/api/v1/inventory/classification-schemes`     | GET, POST | Read/create organisation-defined jurisdiction schemes            |
| `/api/v1/inventory/lineage`                    | GET, POST | Read/create lineage edges                                        |
| `/api/v1/inventory/summary`                    | GET       | Dashboard counts                                                 |
| `/api/v1/inventory/export.csv`                 | GET       | Export filtered inventory                                        |
| `/api/v1/inventory/discovery/import`           | POST      | Import connector-produced asset metadata                         |

Classification values for jurisdictions must reference a scheme and level configured for that organisation. Scheme configuration is metadata, not approved legal interpretation. Category and sensitivity changes create an append-only history record with actor, source, timestamp, and rationale.

CSV export applies spreadsheet-formula escaping to user-controlled cell values.

## Discovery integration boundary

The discovery import endpoint accepts records emitted by an external connector, marks their source type as `discovery`, and requires discovery timestamps. It caps imports at 1,000 records and reports per-record persistence failures. It does not execute arbitrary scanner code, connect to customer systems, store connector credentials, or schedule discovery runs. The integration/run tables are groundwork only; a separately scoped connector service, secret manager integration, scheduling, and retries are required before automated scanning is production-ready.

## Local verification

```powershell
go test ./apps/backend/...
go vet ./apps/backend/...
npm run lint
npm test
npm run build
```

PostgreSQL migration execution and live RLS checks require a running database; they are not replaced by the Go unit tests.
