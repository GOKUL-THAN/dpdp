"use client";

import { FormEvent, useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; display_name?: string; legal_name?: string };
type Asset = { id: string; name: string; asset_type: string; status: string };
type ConnectorType =
  | "postgresql"
  | "mysql"
  | "mongodb"
  | "aws_s3"
  | "azure_blob"
  | "custom";
type Connector = {
  id: string;
  asset_id: string;
  name: string;
  connector_type: ConnectorType;
  active: boolean;
};
type Lifecycle = {
  id: string;
  asset_id: string;
  asset_name: string;
  record_reference: string;
  purpose_code: string;
  jurisdiction_code: string;
  status: string;
};
type DeletionTarget = {
  id: string;
  connector_id: string;
  connector_name?: string;
  connector_type?: ConnectorType;
  lifecycle_reference: string;
  resource_reference: Record<string, unknown>;
  backup_reference?: string;
  backup_expires_at?: string;
};
type DeletionRequest = {
  id: string;
  lifecycle_id: string;
  reason: string;
  status: string;
  requested_by: string;
  reviewed_by?: string;
  targets: DeletionTarget[];
};
type Job = {
  id: string;
  request_id: string;
  target_id: string;
  status: string;
  attempt_count: number;
  max_attempts: number;
  next_attempt_at: string;
  last_error?: string;
};
type Attempt = {
  id: string;
  job_id: string;
  attempt_number: number;
  outcome: string;
  error_code?: string;
  started_at: string;
};
type BackupExpiry = {
  id: string;
  backup_reference: string;
  expires_at: string;
  status: string;
};
type DeletionEvent = {
  id: string;
  target_type: string;
  target_id: string;
  action: string;
  actor: string;
  created_at: string;
};

const fieldClass =
  "mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2 text-slate-100";
const cardClass = "rounded-xl border border-slate-800 bg-slate-900 p-5";
const buttonClass =
  "rounded-lg bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:cursor-not-allowed disabled:opacity-50";

export default function DeletionManagementPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [assets, setAssets] = useState<Asset[]>([]);
  const [connectors, setConnectors] = useState<Connector[]>([]);
  const [lifecycles, setLifecycles] = useState<Lifecycle[]>([]);
  const [requests, setRequests] = useState<DeletionRequest[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [attempts, setAttempts] = useState<Attempt[]>([]);
  const [backups, setBackups] = useState<BackupExpiry[]>([]);
  const [history, setHistory] = useState<DeletionEvent[]>([]);
  const [connectorName, setConnectorName] = useState("");
  const [connectorCode, setConnectorCode] = useState("");
  const [connectorType, setConnectorType] = useState<ConnectorType>("postgresql");
  const [connectorAssetId, setConnectorAssetId] = useState("");
  const [secretReference, setSecretReference] = useState("");
  const [tenantScopeName, setTenantScopeName] = useState("tenant_id");
  const [tenantScopeValue, setTenantScopeValue] = useState("");
  const [allowedResources, setAllowedResources] = useState("");
  const [connectorBucket, setConnectorBucket] = useState("");
  const [connectorObjectPrefix, setConnectorObjectPrefix] = useState("");
  const [connectorContainer, setConnectorContainer] = useState("");
  const [connectorBlobPrefix, setConnectorBlobPrefix] = useState("");
  const [lifecycleId, setLifecycleId] = useState("");
  const [requestConnectorId, setRequestConnectorId] = useState("");
  const [connectorRecordID, setConnectorRecordID] = useState("");
  const [reason, setReason] = useState("");
  const [schema, setSchema] = useState("public");
  const [table, setTable] = useState("");
  const [primaryKey, setPrimaryKey] = useState("id");
  const [database, setDatabase] = useState("");
  const [collection, setCollection] = useState("");
  const [bucket, setBucket] = useState("");
  const [container, setContainer] = useState("");
  const [versionId, setVersionId] = useState("");
  const [backupReference, setBackupReference] = useState("");
  const [backupExpiresAt, setBackupExpiresAt] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  const headers = useCallback(() => {
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    return tenantHeaders(auth.getAccessToken(), tenantId || undefined);
  }, [auth]);

  const request = useCallback(
    async <T,>(path: string, method = "GET", body?: unknown): Promise<T> => {
      const response = await fetch(apiUrl(path), {
        method,
        headers: headers(),
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
      if (!response.ok) {
        const payload = (await response.json().catch(() => null)) as {
          code?: string;
        } | null;
        throw new Error(
          payload?.code
            ? `Deletion request failed: ${payload.code}`
            : `Deletion request failed (${response.status}).`,
        );
      }
      if (response.status === 204) return undefined as T;
      return (await response.json()) as T;
    },
    [headers],
  );

  const refresh = useCallback(async () => {
    if (!organisationId) return;
    const query = `organisation_id=${encodeURIComponent(organisationId)}`;
    const [
      connectorData,
      lifecycleData,
      requestData,
      jobData,
      attemptData,
      backupData,
      historyData,
      assetData,
    ] = await Promise.all([
      request<{ connectors: Connector[] }>(
        `/api/v1/deletion/connectors?${query}`,
      ),
      request<{ schedules: Lifecycle[] }>(
        `/api/v1/retention/schedules?${query}`,
      ),
      request<{ requests: DeletionRequest[] }>(
        `/api/v1/deletion/requests?${query}`,
      ),
      request<{ jobs: Job[] }>(`/api/v1/deletion/jobs?${query}`),
      request<{ attempts: Attempt[] }>(`/api/v1/deletion/attempts?${query}`),
      request<{ backup_expiry: BackupExpiry[] }>(
        `/api/v1/deletion/backups?${query}`,
      ),
      request<{ events: DeletionEvent[] }>(
        `/api/v1/deletion/history?${query}`,
      ),
      request<{ assets: Asset[] }>(`/api/v1/inventory/assets?${query}`),
    ]);
    setConnectors(connectorData.connectors || []);
    setLifecycles(lifecycleData.schedules || []);
    setRequests(requestData.requests || []);
    setJobs(jobData.jobs || []);
    setAttempts(attemptData.attempts || []);
    setBackups(backupData.backup_expiry || []);
    setHistory(historyData.events || []);
    setAssets((assetData.assets || []).filter((asset) => asset.status === "active"));
  }, [organisationId, request]);

  useEffect(() => {
    if (!auth.authenticated) return;
    request<{ organisations: Organisation[] }>("/api/v1/organisations")
      .then((payload) => {
        const values = payload.organisations || [];
        setOrganisations(values);
        setOrganisationId((current) => current || values[0]?.id || "");
      })
      .catch((cause: unknown) =>
        setError(
          cause instanceof Error ? cause.message : "Unable to load organisations.",
        ),
      );
  }, [auth.authenticated, request]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    let active = true;
    Promise.resolve()
      .then(refresh)
      .catch((cause: unknown) => {
        if (active)
          setError(
            cause instanceof Error ? cause.message : "Unable to load deletion data.",
          );
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, refresh]);

  const selectedLifecycle = useMemo(
    () => lifecycles.find((item) => item.id === lifecycleId),
    [lifecycleId, lifecycles],
  );
  const selectedConnectorType = useMemo(
    () => connectorTypeFor(requestConnectorId, connectors),
    [connectors, requestConnectorId],
  );
  const eligibleConnectors = useMemo(
    () =>
      connectors.filter(
        (connector) =>
          connector.active && connector.asset_id === selectedLifecycle?.asset_id,
      ),
    [connectors, selectedLifecycle],
  );

  function connectorConfiguration(): Record<string, unknown> {
    const resources = allowedResources
      .split(",")
      .map((value) => value.trim())
      .filter(Boolean);
    switch (connectorType) {
      case "postgresql":
      case "mysql":
        return {
          tenant_column: tenantScopeName,
          tenant_value: tenantScopeValue,
          allowed_tables: resources,
        };
      case "mongodb":
        return {
          tenant_field: tenantScopeName,
          tenant_value: tenantScopeValue,
          allowed_collections: resources,
        };
      case "aws_s3":
        return { bucket: connectorBucket, key_prefix: connectorObjectPrefix };
      case "azure_blob":
        return { container: connectorContainer, blob_prefix: connectorBlobPrefix };
      case "custom":
        return {};
    }
  }

  async function handleCreateConnector(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!organisationId) return;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await request("/api/v1/deletion/connectors", "POST", {
        organisation_id: organisationId,
        asset_id: connectorAssetId,
        connector_code: connectorCode,
        name: connectorName,
        connector_type: connectorType,
        secret_reference: secretReference,
        configuration: connectorConfiguration(),
      });
      setMessage("Connector registered. Provider execution remains disabled until configured by deployment.");
      setConnectorName("");
      setConnectorCode("");
      setSecretReference("");
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to register connector.");
    } finally {
      setBusy(false);
    }
  }

  function resourceReference(type: ConnectorType, recordID: string) {
    switch (type) {
      case "postgresql":
      case "mysql":
        return { schema, table, primary_key: primaryKey, record_id: recordID };
      case "mongodb":
        return { database, collection, document_id: recordID };
      case "aws_s3":
        return { bucket, key: recordID, version_id: versionId };
      case "azure_blob":
        return {
          container,
          blob_name: recordID,
          version_id: versionId,
        };
      case "custom":
        return { provider_data: { record_reference: recordID } };
    }
  }

  async function handleCreateRequest(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!organisationId || !selectedLifecycle) return;
    const connector = eligibleConnectors.find(
      (item) => item.id === requestConnectorId,
    );
    if (!connector) {
      setError("Select an active connector for the lifecycle asset.");
      return;
    }
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await request("/api/v1/deletion/requests", "POST", {
        organisation_id: organisationId,
        lifecycle_id: selectedLifecycle.id,
        reason,
        targets: [
          {
            connector_id: connector.id,
            lifecycle_reference: selectedLifecycle.record_reference,
            resource_reference: resourceReference(
              connector.connector_type,
              connectorRecordID,
            ),
            ...(backupReference ? { backup_reference: backupReference } : {}),
            ...(backupReference && backupExpiresAt
              ? { backup_expires_at: new Date(backupExpiresAt).toISOString() }
              : {}),
          },
        ],
      });
      setMessage("Deletion request submitted for independent review.");
      setReason("");
      setConnectorRecordID("");
      setBackupReference("");
      setBackupExpiresAt("");
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to submit deletion request.");
    } finally {
      setBusy(false);
    }
  }

  async function setConnectorActive(connector: Connector) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await request("/api/v1/deletion/connectors/active", "POST", {
        id: connector.id,
        active: !connector.active,
      });
      setMessage(`Connector ${connector.active ? "deactivated" : "activated"}.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to update connector status.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewRequest(item: DeletionRequest, decision: "approve" | "reject") {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await request("/api/v1/deletion/requests/review", "POST", {
        id: item.id,
        organisation_id: organisationId,
        decision,
        comments: "",
      });
      setMessage(`Request ${decision === "approve" ? "approved and scheduled" : "rejected"}.`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to review request.");
    } finally {
      setBusy(false);
    }
  }

  async function processOneJob() {
    if (
      !window.confirm(
        "Process one due job? This may permanently delete the exact approved target after a fresh retention and legal-hold check.",
      )
    )
      return;
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const result = await request<{ status?: string; job?: Job }>(
        "/api/v1/deletion/jobs/process",
        "POST",
        { organisation_id: organisationId },
      );
      setMessage(
        result.job
          ? `Job ${result.job.id} processed: ${result.job.status}.`
          : "No due jobs were available.",
      );
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to process a deletion job.");
    } finally {
      setBusy(false);
    }
  }

  async function showCertificate(requestId: string) {
    setError("");
    try {
      const result = await request<{ certificate: { content_hash: string; signature: string; certificate: Record<string, unknown> } }>(
        `/api/v1/deletion/certificates?request_id=${encodeURIComponent(requestId)}`,
      );
      window.alert(JSON.stringify(result.certificate, null, 2));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Certificate is not available.");
    }
  }

  async function checkBackupExpiries() {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const result = await request<{ updated: number; note: string }>(
        "/api/v1/deletion/backups/check",
        "POST",
        { organisation_id: organisationId },
      );
      setMessage(`${result.updated} backup expiry records updated. ${result.note}`);
      await refresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to update backup expiry records.");
    } finally {
      setBusy(false);
    }
  }

  if (!auth.authenticated)
    return (
      <main className="min-h-screen bg-slate-950 p-8 text-slate-100">
        Sign in to manage data deletion.
      </main>
    );

  return (
    <main className="min-h-screen bg-slate-950 px-4 py-8 text-slate-100 sm:px-8">
      <section className="mx-auto max-w-7xl space-y-6">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <Link className="text-sm text-cyan-300" href="/">
              GLOBAL PRIVACY OS
            </Link>
            <h1 className="mt-2 text-3xl font-semibold">Data deletion orchestration</h1>
          </div>
          <TenantSwitcher />
        </header>

        <aside className="rounded-lg border border-amber-800 bg-amber-950/50 p-4 text-sm text-amber-100">
          Deletion is permanent. Requests require independent approval, an immediate
          retention/hold recheck, and an operator action. The default API has no
          provider clients or signing key configured, so it fails closed.
        </aside>
        {error && (
          <p role="alert" className="rounded border border-red-800 bg-red-950 p-3 text-red-200">
            {error}
          </p>
        )}
        {message && (
          <p role="status" className="rounded border border-emerald-800 bg-emerald-950 p-3 text-emerald-200">
            {message}
          </p>
        )}

        <section className={cardClass}>
          <label className="block max-w-lg text-sm">
            Organisation
            <select
              className={fieldClass}
              value={organisationId}
              onChange={(event) => setOrganisationId(event.target.value)}
            >
              <option value="">Select an organisation</option>
              {organisations.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.display_name || item.legal_name || item.id}
                </option>
              ))}
            </select>
          </label>
        </section>

        <div className="grid gap-6 lg:grid-cols-2">
          <form className={`${cardClass} space-y-3`} onSubmit={handleCreateConnector}>
            <h2 className="text-xl font-semibold">Register a deletion connector</h2>
            <p className="text-sm text-slate-400">
              Credentials must remain in a secret manager; store only a secret reference here.
            </p>
            <label className="block text-sm">
              Inventory asset
              <select required className={fieldClass} value={connectorAssetId} onChange={(event) => setConnectorAssetId(event.target.value)}>
                <option value="">Select an asset</option>
                {assets.map((asset) => <option key={asset.id} value={asset.id}>{asset.name}</option>)}
              </select>
            </label>
            <label className="block text-sm">Connector name<input required maxLength={160} className={fieldClass} value={connectorName} onChange={(event) => setConnectorName(event.target.value)} /></label>
            <label className="block text-sm">Connector code<input required maxLength={64} pattern="[a-z][a-z0-9_.-]*" className={fieldClass} value={connectorCode} onChange={(event) => setConnectorCode(event.target.value)} /></label>
            <label className="block text-sm">Provider<select className={fieldClass} value={connectorType} onChange={(event) => setConnectorType(event.target.value as ConnectorType)}>
              {(["postgresql", "mysql", "mongodb", "aws_s3", "azure_blob", "custom"] as const).map((type) => <option key={type} value={type}>{type}</option>)}
            </select></label>
            <label className="block text-sm">Secret reference<input required placeholder="vault://path/to/secret" className={fieldClass} value={secretReference} onChange={(event) => setSecretReference(event.target.value)} /></label>
            {(connectorType === "postgresql" || connectorType === "mysql" || connectorType === "mongodb") && <>
              <p className="text-sm text-slate-400">Configure a tenant partition and explicit resource allowlist. No connector credentials belong here.</p>
              <label className="block text-sm">{connectorType === "mongodb" ? "Tenant field" : "Tenant column"}<input required maxLength={63} pattern="[A-Za-z_][A-Za-z0-9_]*" className={fieldClass} value={tenantScopeName} onChange={(event) => setTenantScopeName(event.target.value)} /></label>
              <label className="block text-sm">External tenant value<input required maxLength={255} className={fieldClass} value={tenantScopeValue} onChange={(event) => setTenantScopeValue(event.target.value)} /></label>
              <label className="block text-sm">Allowed {connectorType === "mongodb" ? "database.collection" : "schema.table"} entries (comma-separated)<input required placeholder={connectorType === "mongodb" ? "app.records" : "public.records"} className={fieldClass} value={allowedResources} onChange={(event) => setAllowedResources(event.target.value)} /></label>
            </>}
            {connectorType === "aws_s3" && <>
              <label className="block text-sm">Allowed bucket<input required maxLength={255} className={fieldClass} value={connectorBucket} onChange={(event) => setConnectorBucket(event.target.value)} /></label>
              <label className="block text-sm">Allowed object prefix (optional)<input maxLength={1024} placeholder="records/" className={fieldClass} value={connectorObjectPrefix} onChange={(event) => setConnectorObjectPrefix(event.target.value)} /></label>
            </>}
            {connectorType === "azure_blob" && <>
              <label className="block text-sm">Allowed container<input required maxLength={63} className={fieldClass} value={connectorContainer} onChange={(event) => setConnectorContainer(event.target.value)} /></label>
              <label className="block text-sm">Allowed blob prefix (optional)<input maxLength={1024} placeholder="records/" className={fieldClass} value={connectorBlobPrefix} onChange={(event) => setConnectorBlobPrefix(event.target.value)} /></label>
            </>}
            <button disabled={busy || !organisationId} className={buttonClass}>Register connector</button>
          </form>

          <form className={`${cardClass} space-y-3`} onSubmit={handleCreateRequest}>
            <h2 className="text-xl font-semibold">Submit a deletion request</h2>
            <p className="text-sm text-slate-400">
              Only active connectors for the selected lifecycle asset are available.
              Enter the exact destination identifier; a reviewer must confirm its mapping to the lifecycle record.
            </p>
            <label className="block text-sm">Retention lifecycle
              <select required className={fieldClass} value={lifecycleId} onChange={(event) => { setLifecycleId(event.target.value); setRequestConnectorId(""); setConnectorRecordID(""); }}>
                <option value="">Select a lifecycle record</option>
                {lifecycles.map((item) => <option key={item.id} value={item.id}>{item.asset_name} — {item.jurisdiction_code} — {item.record_reference}</option>)}
              </select>
            </label>
            {selectedLifecycle && <p className="text-xs text-slate-400">Lifecycle correlation reference: <code>{selectedLifecycle.record_reference}</code>. Connector-specific identifiers may differ and are reviewed below.</p>}
            <label className="block text-sm">Connector
              <select required className={fieldClass} value={requestConnectorId} onChange={(event) => { setRequestConnectorId(event.target.value); setConnectorRecordID(""); }}>
                <option value="">Select an active connector</option>
                {eligibleConnectors.map((item) => <option key={item.id} value={item.id}>{item.name} ({item.connector_type})</option>)}
              </select>
            </label>
            {requestConnectorId && (
              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block text-sm sm:col-span-2">Exact connector-specific record/object identifier<input required maxLength={selectedConnectorType === "postgresql" || selectedConnectorType === "mysql" || selectedConnectorType === "mongodb" ? 255 : 1024} className={fieldClass} value={connectorRecordID} onChange={(event) => setConnectorRecordID(event.target.value)} /></label>
                {(selectedConnectorType === "postgresql" || selectedConnectorType === "mysql") && <>
                  <label className="block text-sm">Schema<input required className={fieldClass} value={schema} onChange={(event) => setSchema(event.target.value)} /></label>
                  <label className="block text-sm">Table<input required className={fieldClass} value={table} onChange={(event) => setTable(event.target.value)} /></label>
                  <label className="block text-sm">Primary key<input required className={fieldClass} value={primaryKey} onChange={(event) => setPrimaryKey(event.target.value)} /></label>
                </>}
                {selectedConnectorType === "mongodb" && <>
                  <label className="block text-sm">Database<input required className={fieldClass} value={database} onChange={(event) => setDatabase(event.target.value)} /></label>
                  <label className="block text-sm">Collection<input required className={fieldClass} value={collection} onChange={(event) => setCollection(event.target.value)} /></label>
                </>}
                {selectedConnectorType === "aws_s3" && <label className="block text-sm">Bucket<input required className={fieldClass} value={bucket} onChange={(event) => setBucket(event.target.value)} /></label>}
                {selectedConnectorType === "azure_blob" && <label className="block text-sm">Container<input required className={fieldClass} value={container} onChange={(event) => setContainer(event.target.value)} /></label>}
                {(selectedConnectorType === "aws_s3" || selectedConnectorType === "azure_blob") && <>
                  <p className="text-sm text-slate-400">Object key / blob name is fixed to the lifecycle record reference shown above.</p>
                  <label className="block text-sm">Exact version ID<input required className={fieldClass} value={versionId} onChange={(event) => setVersionId(event.target.value)} /></label>
                </>}
              </div>
            )}
            <label className="block text-sm">Reason<textarea required maxLength={4000} className={fieldClass} value={reason} onChange={(event) => setReason(event.target.value)} /></label>
            <label className="block text-sm">Backup reference (optional)<input maxLength={255} className={fieldClass} value={backupReference} onChange={(event) => setBackupReference(event.target.value)} /></label>
            {backupReference && <label className="block text-sm">Backup expiry (optional)<input type="datetime-local" className={fieldClass} value={backupExpiresAt} onChange={(event) => setBackupExpiresAt(event.target.value)} /></label>}
            <button disabled={busy || !organisationId || eligibleConnectors.length === 0} className={buttonClass}>Submit for review</button>
          </form>
        </div>

        <section className={cardClass}>
          <h2 className="text-xl font-semibold">Registered connectors</h2>
          <div className="mt-3 space-y-2">
            {connectors.map((connector) => (
              <article key={connector.id} className="flex flex-wrap items-center justify-between gap-3 rounded border border-slate-800 p-3">
                <div>
                  <p>{connector.name} · {connector.connector_type} · {connector.active ? "active" : "inactive"}</p>
                  <p className="break-all text-xs text-slate-400">Asset {connector.asset_id} · {connector.id}</p>
                </div>
                <button
                  type="button"
                  disabled={busy}
                  className="rounded-lg border border-slate-600 px-4 py-2 disabled:opacity-50"
                  onClick={() => setConnectorActive(connector)}
                >
                  {connector.active ? "Deactivate" : "Activate"}
                </button>
              </article>
            ))}
            {connectors.length === 0 && <p className="text-sm text-slate-400">No connectors registered.</p>}
          </div>
        </section>

        <section className={cardClass}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-xl font-semibold">Requests</h2>
            <button disabled={busy || !organisationId} className={buttonClass} onClick={processOneJob}>Process one due job</button>
          </div>
          <div className="mt-4 space-y-3">
            {requests.length === 0 && <p className="text-sm text-slate-400">No deletion requests.</p>}
            {requests.map((item) => (
              <article key={item.id} className="rounded-lg border border-slate-800 p-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div><p className="font-medium">{item.status}</p><p className="break-all text-xs text-slate-400">{item.id}</p><p className="mt-1 text-sm">{item.reason}</p></div>
                  <div className="flex gap-2">
                    {item.status === "pending_review" && <>
                      <button disabled={busy} className={buttonClass} onClick={() => reviewRequest(item, "approve")}>Approve</button>
                      <button disabled={busy} className="rounded-lg border border-slate-600 px-4 py-2 disabled:opacity-50" onClick={() => reviewRequest(item, "reject")}>Reject</button>
                    </>}
                    {item.status === "completed" && <button className="rounded-lg border border-cyan-700 px-4 py-2 text-cyan-200" onClick={() => showCertificate(item.id)}>View certificate</button>}
                  </div>
                </div>
                <ul className="mt-3 list-disc pl-5 text-sm text-slate-400">
                  {(item.targets || []).map((target) => (
                    <li key={target.id}>
                      {target.connector_name || target.connector_id}: {target.lifecycle_reference} — {target.connector_type}
                      <details className="my-2 rounded bg-slate-950 p-2">
                        <summary className="cursor-pointer">Review exact resource reference</summary>
                        <pre className="mt-2 overflow-auto text-xs text-slate-300">{JSON.stringify(target.resource_reference, null, 2)}</pre>
                      </details>
                    </li>
                  ))}
                </ul>
              </article>
            ))}
          </div>
        </section>

        <div className="grid gap-6 lg:grid-cols-2">
          <section className={cardClass}>
            <h2 className="text-xl font-semibold">Jobs and verification attempts</h2>
            <div className="mt-3 space-y-2">
              {jobs.map((job) => <article key={job.id} className="rounded border border-slate-800 p-3 text-sm">
                <p>{job.status} · {job.attempt_count}/{job.max_attempts} attempts</p>
                <p className="break-all text-xs text-slate-400">{job.id}</p>
                {job.last_error && <p className="text-amber-300">{job.last_error}</p>}
              </article>)}
              {jobs.length === 0 && <p className="text-sm text-slate-400">No jobs created.</p>}
            </div>
            <h3 className="mt-5 font-semibold">Attempt history</h3>
            <div className="mt-2 space-y-2">
              {attempts.slice(0, 20).map((attempt) => <p key={attempt.id} className="text-sm text-slate-400">{attempt.outcome} · {attempt.error_code || "no error"} · {attempt.started_at}</p>)}
              {attempts.length === 0 && <p className="text-sm text-slate-400">No attempts recorded.</p>}
            </div>
          </section>
          <section className={cardClass}>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h2 className="text-xl font-semibold">Backup expiry tracking</h2>
              <button disabled={busy || !organisationId} className={buttonClass} onClick={checkBackupExpiries}>Update elapsed dates</button>
            </div>
            <p className="mt-2 text-xs text-slate-400">An elapsed expiry date is not verification that backup contents have been deleted.</p>
            <div className="mt-3 space-y-2">
              {backups.map((backup) => <article key={backup.id} className="rounded border border-slate-800 p-3 text-sm">
                <p>{backup.status} · expires {backup.expires_at}</p>
                <p className="break-all text-xs text-slate-400">Reference: {backup.backup_reference}</p>
              </article>)}
              {backups.length === 0 && <p className="text-sm text-slate-400">No backup expiry records.</p>}
            </div>
          </section>
        </div>
        <section className={cardClass}>
          <h2 className="text-xl font-semibold">Append-only request audit history</h2>
          <div className="mt-3 space-y-2">
            {history.slice(0, 100).map((event) => (
              <article key={event.id} className="rounded border border-slate-800 p-3 text-sm">
                <p>{event.action} · {event.target_type} · {event.created_at}</p>
                <p className="break-all text-xs text-slate-400">Actor {event.actor} · {event.target_id}</p>
              </article>
            ))}
            {history.length === 0 && <p className="text-sm text-slate-400">No audit events recorded.</p>}
          </div>
        </section>
      </section>
    </main>
  );
}

function connectorTypeFor(id: string, connectors: Connector[]): ConnectorType | undefined {
  return connectors.find((connector) => connector.id === id)?.connector_type;
}
