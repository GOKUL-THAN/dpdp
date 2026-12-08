"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; legal_name?: string; display_name?: string };
type ConnectorType = string;
type Connector = {
  id: string;
  name: string;
  connector_type: ConnectorType;
  source_system: string;
  agent_subjects: string[];
  permissions: string[];
  schedule_interval_seconds: number;
  max_attempts: number;
  enabled: boolean;
  next_run_at: string;
  last_run_at?: string;
  last_health_status: string;
  last_error_code?: string;
};
type DiscoveryRun = {
  id: string;
  connector_id: string;
  status: string;
  attempt_count: number;
  max_attempts: number;
  discovered_count: number;
  created_count: number;
  updated_count: number;
  error_code?: string;
  created_at: string;
};

const connectorLabels: Record<string, string> = {
  postgresql: "PostgreSQL",
  mysql: "MySQL",
  mongodb: "MongoDB",
  aws: "AWS",
  azure: "Azure",
  google_cloud: "Google Cloud",
  salesforce: "Salesforce",
  microsoft_365: "Microsoft 365",
  sap: "SAP",
  snowflake: "Snowflake",
  rest_api: "REST API",
  webhook: "Webhook",
};

function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : "Never";
}

export default function IntegrationsPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [connectorTypes, setConnectorTypes] = useState<string[]>([]);
  const [builtInAdapterTypes, setBuiltInAdapterTypes] = useState<string[]>([]);
  const [connectors, setConnectors] = useState<Connector[]>([]);
  const [runs, setRuns] = useState<DiscoveryRun[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  const requestHeaders = useCallback(() => {
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    return tenantHeaders(auth.getAccessToken(), tenantId || undefined);
  }, [auth]);

  const loadIntegrationData = useCallback(async () => {
    if (!organisationId) return null;
    const headers = requestHeaders();
    const [connectorResponse, runResponse] = await Promise.all([
      fetch(
        apiUrl(
          `/api/v1/integrations/connectors?organisation_id=${encodeURIComponent(organisationId)}`,
        ),
        { headers },
      ),
      fetch(
        apiUrl(
          `/api/v1/integrations/discovery/runs?organisation_id=${encodeURIComponent(organisationId)}`,
        ),
        { headers },
      ),
    ]);
    if (!connectorResponse.ok || !runResponse.ok) {
      throw new Error("Unable to load connector health and discovery history.");
    }
    const [connectorPayload, runPayload] = await Promise.all([
      connectorResponse.json(),
      runResponse.json(),
    ]);
    return {
      connectors: connectorPayload.connectors || [],
      runs: runPayload.runs || [],
    };
  }, [organisationId, requestHeaders]);

  const refresh = useCallback(async () => {
    const data = await loadIntegrationData();
    if (data) {
      setConnectors(data.connectors);
      setRuns(data.runs);
    }
  }, [loadIntegrationData]);

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    const headers = requestHeaders();
    Promise.all([
      fetch(apiUrl("/api/v1/organisations"), { headers }),
      fetch(apiUrl("/api/v1/integrations/connector-types"), { headers }),
    ])
      .then(async ([organisationResponse, typesResponse]) => {
        if (!organisationResponse.ok || !typesResponse.ok) {
          throw new Error("Unable to load organisations and connector types.");
        }
        return Promise.all([organisationResponse.json(), typesResponse.json()]);
      })
      .then(([organisationPayload, typePayload]) => {
        if (!active) return;
        const items = organisationPayload.organisations || [];
        setOrganisations(items);
        setOrganisationId((current) => current || items[0]?.id || "");
        setConnectorTypes(typePayload.connector_types || []);
        setBuiltInAdapterTypes(typePayload.built_in_adapter_types || []);
      })
      .catch((cause: unknown) => {
        if (active) {
          setError(cause instanceof Error ? cause.message : "Integration setup failed.");
        }
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, requestHeaders]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    let active = true;
    loadIntegrationData()
      .then((data) => {
        if (active && data) {
          setConnectors(data.connectors);
          setRuns(data.runs);
        }
      })
      .catch((cause: unknown) => {
        if (active) {
          setError(cause instanceof Error ? cause.message : "Integration refresh failed.");
        }
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, loadIntegrationData]);

  async function createConnector(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    setBusy(true);
    setError("");
    setNotice("");
    let configuration: Record<string, unknown>;
    try {
      configuration = JSON.parse(String(form.get("configuration") || "{}"));
      if (
        configuration === null ||
        Array.isArray(configuration) ||
        typeof configuration !== "object"
      ) {
        throw new Error("Configuration must be a JSON object.");
      }
    } catch (cause: unknown) {
      setBusy(false);
      setError(cause instanceof Error ? cause.message : "Invalid connector configuration.");
      return;
    }
    const response = await fetch(apiUrl("/api/v1/integrations/connectors"), {
      method: "POST",
      headers: requestHeaders(),
      body: JSON.stringify({
        organisation_id: organisationId,
        name: form.get("name"),
        connector_type: form.get("connector_type"),
        source_system: form.get("source_system"),
        credential_reference: form.get("credential_reference"),
        agent_subjects: String(form.get("agent_subjects") || "")
          .split(",")
          .map((subject) => subject.trim())
          .filter(Boolean),
        permissions: ["read_metadata", ...form.getAll("permissions")],
        schedule_interval_seconds: Number(form.get("schedule_minutes")) * 60,
        max_attempts: Number(form.get("max_attempts")),
        configuration,
      }),
    });
    setBusy(false);
    if (!response.ok) {
      setError("Connector registration failed. Check access scopes, secret reference, and schedule.");
      return;
    }
    formElement.reset();
    setNotice("Connector registered. Its first discovery is queued for the assigned customer-side agent.");
    await refresh();
  }

  async function updateConnector(connector: Connector) {
    setError("");
    setNotice("");
    const response = await fetch(
      apiUrl(`/api/v1/integrations/connectors/${encodeURIComponent(connector.id)}`),
      {
        method: "PATCH",
        headers: requestHeaders(),
        body: JSON.stringify({
          organisation_id: organisationId,
          enabled: !connector.enabled,
        }),
      },
    );
    if (!response.ok) {
      setError("Connector state could not be updated.");
      return;
    }
    setNotice(`${connector.name} ${connector.enabled ? "paused" : "enabled"}.`);
    await refresh();
  }

  return (
    <main className="page-shell">
      <TenantSwitcher />
      <header className="page-header">
        <div>
          <p className="eyebrow">Data inventory</p>
          <h1>Integrations & discovery</h1>
          <p>
            Schedule metadata discovery through customer-side agents. Credentials stay in
            your secret manager; raw samples are never uploaded.
          </p>
        </div>
      </header>

      {error && <p role="alert" className="error-banner">{error}</p>}
      {notice && <p role="status" className="success-banner">{notice}</p>}

      <section className="panel">
        <label htmlFor="organisation">Organisation</label>
        <select
          id="organisation"
          value={organisationId}
          onChange={(event) => setOrganisationId(event.target.value)}
        >
          {organisations.map((organisation) => (
            <option key={organisation.id} value={organisation.id}>
              {organisation.display_name || organisation.legal_name || organisation.id}
            </option>
          ))}
        </select>
      </section>

      <section className="panel">
        <h2>Register a connector</h2>
        <p>
          Store credential material in a customer-side secret manager and provide only
          its reference here. Scope access narrowly; local sample scanning is opt-in.
        </p>
        <p>
          PostgreSQL and MySQL adapters are included. Other connector types require
          their provider adapter to be installed in the assigned customer-side agent.
        </p>
        <form onSubmit={createConnector} className="form-grid">
          <label>
            Connector name
            <input name="name" required maxLength={160} />
          </label>
          <label>
            Provider
            <select name="connector_type" required defaultValue="">
              <option value="" disabled>Select provider</option>
              {connectorTypes.map((type) => (
                <option key={type} value={type}>
                  {connectorLabels[type] || type}
                  {builtInAdapterTypes.includes(type) ? "" : " (agent plugin required)"}
                </option>
              ))}
            </select>
          </label>
          <label>
            Source system label
            <input name="source_system" required maxLength={120} />
          </label>
          <label>
            Secret-manager reference
            <input
              name="credential_reference"
              required
              placeholder="vault://kv/data/team/connector"
              pattern="(secret|vault|aws-sm|azure-kv|gcp-sm)://.+"
            />
          </label>
          <label>
            Assigned agent subject IDs (comma-separated)
            <input name="agent_subjects" required placeholder="service-account-id" />
          </label>
          <label>
            Sync interval (minutes)
            <input name="schedule_minutes" type="number" min={5} max={43200} defaultValue={60} required />
          </label>
          <label>
            Maximum attempts
            <input name="max_attempts" type="number" min={1} max={10} defaultValue={3} required />
          </label>
          <fieldset>
            <legend>Permissions</legend>
            <label>
              <input type="checkbox" name="permissions" value="read_schema" defaultChecked />
              Read schema metadata
            </label>
            <label>
              <input type="checkbox" name="permissions" value="scan_locally" />
              Scan bounded samples locally (never transmit sample values)
            </label>
          </fieldset>
          <label className="full-width">
            Non-secret provider configuration (JSON)
            <textarea
              name="configuration"
              rows={5}
              defaultValue="{}"
              placeholder='SQL example: {"allowed_tables":["public.users"]}'
            />
          </label>
          <div className="full-width">
            <button type="submit" disabled={busy || !organisationId}>
              {busy ? "Registering…" : "Register connector"}
            </button>
          </div>
        </form>
      </section>

      <section className="panel">
        <h2>Connectors</h2>
        {connectors.length === 0 ? (
          <p>No connectors registered for this organisation.</p>
        ) : (
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>Name</th><th>Provider</th><th>Health</th><th>Next sync</th>
                  <th>Permissions</th><th>Assigned agents</th><th>Action</th>
                </tr>
              </thead>
              <tbody>
                {connectors.map((connector) => (
                  <tr key={connector.id}>
                    <td>{connector.name}<small>{connector.last_error_code || ""}</small></td>
                    <td>{connectorLabels[connector.connector_type] || connector.connector_type}</td>
                    <td>{connector.enabled ? connector.last_health_status : "paused"}</td>
                    <td>{formatDate(connector.next_run_at)}</td>
                    <td>{connector.permissions.join(", ")}</td>
                    <td>{connector.agent_subjects.join(", ")}</td>
                    <td>
                      <button type="button" onClick={() => updateConnector(connector)}>
                        {connector.enabled ? "Pause" : "Enable"}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section className="panel">
        <h2>Discovery runs</h2>
        {runs.length === 0 ? (
          <p>No discovery runs recorded yet. Assigned agents claim due jobs every 15 seconds.</p>
        ) : (
          <div className="table-scroll">
            <table>
              <thead>
                <tr>
                  <th>Started</th><th>Connector</th><th>Status</th><th>Attempts</th>
                  <th>Assets discovered</th><th>Created / updated</th><th>Error</th>
                </tr>
              </thead>
              <tbody>
                {runs.map((run) => (
                  <tr key={run.id}>
                    <td>{formatDate(run.created_at)}</td>
                    <td>{connectors.find((connector) => connector.id === run.connector_id)?.name || run.connector_id}</td>
                    <td>{run.status}</td>
                    <td>{run.attempt_count} / {run.max_attempts}</td>
                    <td>{run.discovered_count}</td>
                    <td>{run.created_count} / {run.updated_count}</td>
                    <td>{run.error_code || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </main>
  );
}
