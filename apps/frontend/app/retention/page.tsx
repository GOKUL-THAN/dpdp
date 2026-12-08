"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; display_name?: string; legal_name?: string };
type Asset = { id: string; name: string; asset_type: string; status: string };
type Purpose = {
  id: string;
  purpose_code: string;
  purpose_name: string;
  active: boolean;
};
type RetentionRule = {
  id: string;
  purpose_id: string;
  jurisdiction_code: string;
  retention_amount: number;
  retention_unit: string;
  clock_start: string;
  mandatory: boolean;
  active: boolean;
  review_status: string;
};
type Policy = {
  id: string;
  policy_code: string;
  version: number;
  name: string;
  status: string;
  active: boolean;
  rules: RetentionRule[];
};
type Lifecycle = {
  id: string;
  asset_id: string;
  asset_name: string;
  purpose_id: string;
  purpose_code: string;
  jurisdiction_code: string;
  record_reference: string;
  scheduled_expiry_at?: string;
  record_created_at?: string;
  purpose_ended_at?: string;
  last_activity_at?: string;
  status: string;
};
type Hold = {
  id: string;
  hold_code: string;
  name: string;
  scope: string;
  status: string;
  reason: string;
  asset_id?: string;
  record_reference?: string;
};
type ExceptionRecord = {
  id: string;
  lifecycle_id: string;
  requested_until: string;
  reason: string;
  status: string;
};
type Notification = {
  id: string;
  lifecycle_id: string;
  notification_type: string;
  message: string;
  expiry_date: string;
};
type Report = {
  scheduled_count: number;
  due_count: number;
  held_count: number;
  deletion_eligible_count: number;
  policy_missing_count: number;
  decision_outcomes: Record<string, number>;
};
type Decision = {
  outcome: string;
  deletion_eligible: boolean;
  required_until?: string;
  blocking_hold_ids: string[];
  pending_exception_ids: string[];
  reasons: string[];
};

const fieldClass =
  "mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2 text-slate-100";
const cardClass = "rounded-xl border border-slate-800 bg-slate-900 p-5";

export default function RetentionManagementPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [assets, setAssets] = useState<Asset[]>([]);
  const [purposes, setPurposes] = useState<Purpose[]>([]);
  const [policies, setPolicies] = useState<Policy[]>([]);
  const [schedules, setSchedules] = useState<Lifecycle[]>([]);
  const [holds, setHolds] = useState<Hold[]>([]);
  const [exceptions, setExceptions] = useState<ExceptionRecord[]>([]);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [report, setReport] = useState<Report | null>(null);
  const [decisions, setDecisions] = useState<Record<string, Decision>>({});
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
            ? `Retention request failed: ${payload.code}`
            : `Retention request failed (${response.status}).`,
        );
      }
      return (await response.json()) as T;
    },
    [headers],
  );

  const refresh = useCallback(async () => {
    if (!organisationId) return;
    const query = `organisation_id=${encodeURIComponent(organisationId)}`;
    const [
      policyData,
      scheduleData,
      holdData,
      exceptionData,
      notificationData,
      reportData,
      assetData,
      purposeData,
    ] = await Promise.all([
      request<{ policies: Policy[] }>(`/api/v1/retention/policies?${query}`),
      request<{ schedules: Lifecycle[] }>(
        `/api/v1/retention/schedules?${query}`,
      ),
      request<{ holds: Hold[] }>(`/api/v1/retention/holds?${query}`),
      request<{ exceptions: ExceptionRecord[] }>(
        `/api/v1/retention/exceptions?${query}`,
      ),
      request<{ notifications: Notification[] }>(
        `/api/v1/retention/notifications?${query}`,
      ),
      request<{ report: Report }>(`/api/v1/retention/report?${query}`),
      request<{ assets: Asset[] }>(`/api/v1/inventory/assets?${query}`),
      request<{ purposes: Purpose[] }>(`/api/v1/privacy/purposes?${query}`),
    ]);
    setPolicies(policyData.policies || []);
    setSchedules(scheduleData.schedules || []);
    setHolds(holdData.holds || []);
    setExceptions(exceptionData.exceptions || []);
    setNotifications(notificationData.notifications || []);
    setReport(reportData.report);
    setAssets(
      (assetData.assets || []).filter((asset) => asset.status === "active"),
    );
    setPurposes(
      (purposeData.purposes || []).filter((purpose) => purpose.active),
    );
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
          cause instanceof Error
            ? cause.message
            : "Unable to load organisations.",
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
            cause instanceof Error
              ? cause.message
              : "Unable to load retention data.",
          );
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, refresh]);

  async function perform(action: () => Promise<void>, successMessage: string) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await action();
      await refresh();
      setMessage(successMessage);
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Retention operation failed.",
      );
    } finally {
      setBusy(false);
    }
  }

  async function createPolicy(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    await perform(async () => {
      await request("/api/v1/retention/policies", "POST", {
        organisation_id: organisationId,
        policy_code: String(form.get("policy_code") || ""),
        version: Number(form.get("version") || 1),
        name: String(form.get("name") || ""),
        description: String(form.get("description") || ""),
        rules: [
          {
            purpose_id: String(form.get("purpose_id") || ""),
            asset_id: String(form.get("asset_id") || "") || undefined,
            asset_type: String(form.get("asset_type") || "") || undefined,
            jurisdiction_code: String(form.get("jurisdiction_code") || ""),
            retention_amount: Number(form.get("retention_amount") || 0),
            retention_unit: String(form.get("retention_unit") || ""),
            clock_start: String(form.get("clock_start") || ""),
            timezone: String(form.get("timezone") || ""),
            mandatory: form.get("mandatory") === "on",
            legal_citation: String(form.get("legal_citation") || ""),
            official_source_url: String(form.get("official_source_url") || ""),
            effective_from: new Date(
              `${String(form.get("effective_from"))}T00:00:00Z`,
            ).toISOString(),
            effective_to: form.get("effective_to")
              ? new Date(
                  `${String(form.get("effective_to"))}T00:00:00Z`,
                ).toISOString()
              : null,
          },
        ],
      });
      formElement.reset();
    }, "Draft policy created. Submit it for independent legal review.");
  }

  async function createHold(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    await perform(async () => {
      await request("/api/v1/retention/holds", "POST", {
        organisation_id: organisationId,
        hold_code: String(form.get("hold_code") || ""),
        name: String(form.get("name") || ""),
        scope: String(form.get("scope") || ""),
        asset_id: String(form.get("asset_id") || "") || undefined,
        record_reference:
          String(form.get("record_reference") || "") || undefined,
        jurisdiction_code:
          String(form.get("hold_jurisdiction") || "") || undefined,
        reason: String(form.get("reason") || ""),
        legal_citation: String(form.get("hold_citation") || ""),
        official_source_url: String(form.get("hold_source") || ""),
        effective_from: new Date(
          String(form.get("hold_effective_from") || ""),
        ).toISOString(),
      });
      formElement.reset();
    }, "Legal hold recorded. It blocks deletion while awaiting review.");
  }

  async function createSchedule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    await perform(async () => {
      await request("/api/v1/retention/schedules", "POST", {
        organisation_id: organisationId,
        asset_id: String(form.get("schedule_asset_id") || ""),
        purpose_id: String(form.get("schedule_purpose_id") || ""),
        jurisdiction_code: String(form.get("schedule_jurisdiction") || ""),
        record_reference: String(form.get("record_reference") || ""),
        record_created_at: form.get("record_created_at")
          ? new Date(String(form.get("record_created_at"))).toISOString()
          : null,
        purpose_ended_at: form.get("purpose_ended_at")
          ? new Date(String(form.get("purpose_ended_at"))).toISOString()
          : null,
        last_activity_at: form.get("last_activity_at")
          ? new Date(String(form.get("last_activity_at"))).toISOString()
          : null,
      });
      formElement.reset();
    }, "Retention lifecycle schedule created.");
  }

  async function createException(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    await perform(async () => {
      await request("/api/v1/retention/exceptions", "POST", {
        organisation_id: organisationId,
        lifecycle_id: String(form.get("lifecycle_id") || ""),
        requested_until: new Date(
          `${String(form.get("requested_until"))}T00:00:00Z`,
        ).toISOString(),
        reason: String(form.get("exception_reason") || ""),
        legal_basis: String(form.get("legal_basis") || ""),
      });
      formElement.reset();
    }, "Retention exception submitted for independent review.");
  }

  async function evaluate(lifecycleId: string) {
    await perform(async () => {
      const result = await request<{ decision: Decision }>(
        "/api/v1/retention/evaluate",
        "POST",
        { organisation_id: organisationId, lifecycle_id: lifecycleId },
      );
      setDecisions((current) => ({
        ...current,
        [lifecycleId]: result.decision,
      }));
    }, "Retention evaluation recorded. No data was deleted.");
  }

  async function recordLifecycleEvent(
    lifecycleId: string,
    action: string,
    occurredAt: string,
  ) {
    await perform(async () => {
      await request("/api/v1/retention/lifecycle/events", "POST", {
        organisation_id: organisationId,
        lifecycle_id: lifecycleId,
        action,
        occurred_at: new Date(occurredAt).toISOString(),
      });
      setDecisions((current) => {
        const next = { ...current };
        delete next[lifecycleId];
        return next;
      });
    }, "Lifecycle event recorded. Re-evaluate the schedule to calculate its current expiry.");
  }

  const activePolicies = policies.filter((policy) => policy.active);
  const pendingHolds = holds.filter((hold) => hold.status === "pending_review");
  const pendingExceptions = exceptions.filter(
    (exception) => exception.status === "pending_review",
  );

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <header className="mb-8 flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm font-semibold uppercase tracking-[0.2em] text-cyan-400">
              GLOBAL PRIVACY OS
            </p>
            <h1 className="mt-2 text-3xl font-semibold">
              Retention management
            </h1>
            <p className="mt-2 max-w-3xl text-sm text-slate-400">
              Configure reviewed, jurisdiction-specific schedules and record
              auditable deletion-eligibility decisions. This module never
              executes deletion.
            </p>
          </div>
          <div className="flex items-center gap-4">
            <TenantSwitcher />
            <a className="text-cyan-300 hover:text-cyan-200" href="/dashboard">
              Dashboard
            </a>
          </div>
        </header>

        {!auth.authenticated && (
          <p className={cardClass}>Sign in to manage retention schedules.</p>
        )}
        {auth.authenticated && (
          <>
            <label className="mb-6 block max-w-lg text-sm text-slate-300">
              Organisation
              <select
                className={fieldClass}
                value={organisationId}
                onChange={(event) => setOrganisationId(event.target.value)}
              >
                {organisations.map((organisation) => (
                  <option key={organisation.id} value={organisation.id}>
                    {organisation.display_name ||
                      organisation.legal_name ||
                      organisation.id}
                  </option>
                ))}
              </select>
            </label>

            {error && (
              <p
                role="alert"
                className="mb-4 rounded border border-red-800 bg-red-950 p-3 text-red-200"
              >
                {error}
              </p>
            )}
            {message && (
              <p
                role="status"
                className="mb-4 rounded border border-emerald-800 bg-emerald-950 p-3 text-emerald-200"
              >
                {message}
              </p>
            )}

            <section
              aria-label="Retention summary"
              className="mb-8 grid gap-3 sm:grid-cols-2 lg:grid-cols-5"
            >
              {[
                ["Scheduled", report?.scheduled_count ?? 0],
                ["Due for review", report?.due_count ?? 0],
                ["Held", report?.held_count ?? 0],
                [
                  "Latest eligible decisions",
                  report?.deletion_eligible_count ?? 0,
                ],
                ["Blocked / missing policy", report?.policy_missing_count ?? 0],
              ].map(([label, count]) => (
                <article key={label} className={cardClass}>
                  <p className="text-sm text-slate-400">{label}</p>
                  <p className="mt-2 text-2xl font-semibold text-cyan-300">
                    {count}
                  </p>
                </article>
              ))}
            </section>

            <div className="grid gap-6 lg:grid-cols-2">
              <section className={cardClass}>
                <h2 className="text-xl font-semibold">
                  Create retention policy
                </h2>
                <p className="mt-1 text-sm text-slate-400">
                  Rules are drafts until submitted, independently approved, and
                  activated. No jurisdictional period is pre-populated.
                </p>
                <form
                  className="mt-4 grid gap-3 sm:grid-cols-2"
                  onSubmit={createPolicy}
                >
                  <label className="text-sm">
                    Policy code
                    <input
                      name="policy_code"
                      required
                      pattern="[a-z][a-z0-9_.-]{0,63}"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Version
                    <input
                      name="version"
                      type="number"
                      min="1"
                      defaultValue="1"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Name
                    <input
                      name="name"
                      required
                      maxLength={160}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Description
                    <textarea
                      name="description"
                      maxLength={4000}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Processing purpose
                    <select name="purpose_id" required className={fieldClass}>
                      <option value="">Select a purpose</option>
                      {purposes.map((purpose) => (
                        <option key={purpose.id} value={purpose.id}>
                          {purpose.purpose_name} ({purpose.purpose_code})
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="text-sm">
                    Asset scope (optional)
                    <select name="asset_id" className={fieldClass}>
                      <option value="">All matching assets</option>
                      {assets.map((asset) => (
                        <option key={asset.id} value={asset.id}>
                          {asset.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="text-sm">
                    Asset type (optional)
                    <input name="asset_type" className={fieldClass} />
                  </label>
                  <label className="text-sm">
                    Jurisdiction code
                    <input
                      name="jurisdiction_code"
                      required
                      placeholder="e.g. IN or US-CA"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Retention amount
                    <input
                      name="retention_amount"
                      type="number"
                      min="1"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Unit
                    <select
                      name="retention_unit"
                      required
                      className={fieldClass}
                    >
                      <option value="days">Days</option>
                      <option value="months">Months</option>
                      <option value="years">Years</option>
                    </select>
                  </label>
                  <label className="text-sm">
                    Clock starts
                    <select name="clock_start" required className={fieldClass}>
                      <option value="record_created">Record created</option>
                      <option value="purpose_ended">Purpose ended</option>
                      <option value="last_activity">Last activity</option>
                    </select>
                  </label>
                  <label className="text-sm">
                    IANA timezone
                    <input
                      name="timezone"
                      required
                      placeholder="Asia/Kolkata"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Effective from
                    <input
                      name="effective_from"
                      type="date"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Effective to (optional)
                    <input
                      name="effective_to"
                      type="date"
                      className={fieldClass}
                    />
                  </label>
                  <label className="flex items-center gap-2 text-sm sm:col-span-2">
                    <input name="mandatory" type="checkbox" /> Mandatory minimum
                    (requires verified legal citation/source)
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Legal citation
                    <input
                      name="legal_citation"
                      maxLength={1000}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Official HTTPS source URL
                    <input
                      name="official_source_url"
                      type="url"
                      className={fieldClass}
                    />
                  </label>
                  <button
                    disabled={busy}
                    className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50 sm:col-span-2"
                  >
                    Save draft policy
                  </button>
                </form>
              </section>

              <section className={cardClass}>
                <h2 className="text-xl font-semibold">Create legal hold</h2>
                <p className="mt-1 text-sm text-slate-400">
                  Pending and release-pending holds block deletion. Release
                  requires an independent reviewer.
                </p>
                <form
                  className="mt-4 grid gap-3 sm:grid-cols-2"
                  onSubmit={createHold}
                >
                  <label className="text-sm">
                    Hold code
                    <input
                      name="hold_code"
                      required
                      pattern="[a-z][a-z0-9_.-]{0,63}"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Name
                    <input
                      name="name"
                      required
                      maxLength={160}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Scope
                    <select name="scope" required className={fieldClass}>
                      <option value="organisation">Organisation</option>
                      <option value="asset">Asset</option>
                      <option value="record">Record</option>
                    </select>
                  </label>
                  <label className="text-sm">
                    Asset ID (asset/record scope)
                    <input name="asset_id" className={fieldClass} />
                  </label>
                  <label className="text-sm">
                    Opaque record reference (record scope)
                    <input name="record_reference" className={fieldClass} />
                  </label>
                  <label className="text-sm">
                    Jurisdiction (optional)
                    <input
                      name="hold_jurisdiction"
                      placeholder="IN or US-CA"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Reason
                    <textarea
                      name="reason"
                      required
                      maxLength={4000}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Legal citation
                    <input
                      name="hold_citation"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Official HTTPS source
                    <input
                      name="hold_source"
                      type="url"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Effective from
                    <input
                      name="hold_effective_from"
                      type="datetime-local"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <button
                    disabled={busy}
                    className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50 sm:col-span-2"
                  >
                    Record legal hold
                  </button>
                </form>
              </section>

              <section className={cardClass}>
                <h2 className="text-xl font-semibold">
                  Create lifecycle schedule
                </h2>
                <p className="mt-1 text-sm text-slate-400">
                  Use opaque record references; do not enter individual names,
                  emails, or other direct identifiers.
                </p>
                <form
                  className="mt-4 grid gap-3 sm:grid-cols-2"
                  onSubmit={createSchedule}
                >
                  <label className="text-sm">
                    Inventory asset
                    <select
                      name="schedule_asset_id"
                      required
                      className={fieldClass}
                    >
                      <option value="">Select an asset</option>
                      {assets.map((asset) => (
                        <option key={asset.id} value={asset.id}>
                          {asset.name} ({asset.asset_type})
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="text-sm">
                    Processing purpose
                    <select
                      name="schedule_purpose_id"
                      required
                      className={fieldClass}
                    >
                      <option value="">Select a purpose</option>
                      {purposes.map((purpose) => (
                        <option key={purpose.id} value={purpose.id}>
                          {purpose.purpose_name} ({purpose.purpose_code})
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="text-sm">
                    Jurisdiction code
                    <input
                      name="schedule_jurisdiction"
                      required
                      placeholder="IN or US-CA"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Opaque record reference
                    <input
                      name="record_reference"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Record created
                    <input
                      name="record_created_at"
                      type="datetime-local"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Purpose ended
                    <input
                      name="purpose_ended_at"
                      type="datetime-local"
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm sm:col-span-2">
                    Last activity
                    <input
                      name="last_activity_at"
                      type="datetime-local"
                      className={fieldClass}
                    />
                  </label>
                  <button
                    disabled={busy || !activePolicies.length}
                    className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50 sm:col-span-2"
                  >
                    Create schedule
                  </button>
                  {!activePolicies.length && (
                    <p className="text-sm text-amber-300 sm:col-span-2">
                      Activate at least one approved policy before creating
                      schedules.
                    </p>
                  )}
                </form>
              </section>

              <section className={cardClass}>
                <h2 className="text-xl font-semibold">
                  Request retention exception
                </h2>
                <p className="mt-1 text-sm text-slate-400">
                  Exceptions only extend a retention window and cannot override
                  legal holds or mandatory minimums.
                </p>
                <form className="mt-4 grid gap-3" onSubmit={createException}>
                  <label className="text-sm">
                    Schedule
                    <select name="lifecycle_id" required className={fieldClass}>
                      <option value="">Select a schedule</option>
                      {schedules.map((item) => (
                        <option key={item.id} value={item.id}>
                          {item.asset_name} — {item.record_reference} ({item.id}
                          )
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="text-sm">
                    Retain until
                    <input
                      name="requested_until"
                      type="datetime-local"
                      required
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Reason
                    <textarea
                      name="exception_reason"
                      required
                      maxLength={4000}
                      className={fieldClass}
                    />
                  </label>
                  <label className="text-sm">
                    Legal basis
                    <textarea
                      name="legal_basis"
                      required
                      maxLength={2000}
                      className={fieldClass}
                    />
                  </label>
                  <button
                    disabled={busy}
                    className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50"
                  >
                    Submit exception
                  </button>
                </form>
              </section>
            </div>

            <section className={`${cardClass} mt-6`}>
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <h2 className="text-xl font-semibold">
                    Expiry notifications
                  </h2>
                  <p className="text-sm text-slate-400">
                    In-product queue only; no email or external delivery is
                    implied.
                  </p>
                </div>
                <button
                  disabled={busy}
                  onClick={() =>
                    void perform(async () => {
                      await request(
                        "/api/v1/retention/notifications/process",
                        "POST",
                        {
                          organisation_id: organisationId,
                          days: 30,
                        },
                      );
                    }, "Expiry notifications processed.")
                  }
                  className="rounded border border-cyan-700 px-3 py-2 text-sm text-cyan-200 disabled:opacity-50"
                >
                  Process next 30 days
                </button>
              </div>
              {notifications.length === 0 ? (
                <p className="mt-4 text-sm text-slate-400">
                  No notifications recorded.
                </p>
              ) : (
                <ul className="mt-4 divide-y divide-slate-800">
                  {notifications.map((item) => (
                    <li key={item.id} className="py-3">
                      <strong>{item.notification_type}</strong> ·{" "}
                      {item.expiry_date} · {item.message}
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section className={`${cardClass} mt-6`}>
              <h2 className="text-xl font-semibold">Retention policies</h2>
              {policies.length === 0 ? (
                <p className="mt-3 text-sm text-slate-400">
                  No policies configured.
                </p>
              ) : (
                <div className="mt-4 space-y-3">
                  {policies.map((policy) => (
                    <article
                      key={policy.id}
                      className="rounded-lg border border-slate-800 p-4"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div>
                          <h3 className="font-semibold">
                            {policy.name}{" "}
                            <span className="text-sm text-slate-400">
                              v{policy.version} · {policy.policy_code}
                            </span>
                          </h3>
                          <p className="text-sm text-slate-400">
                            Status: {policy.status}
                            {policy.active ? " · active" : ""}
                          </p>
                        </div>
                        <div className="flex flex-wrap gap-2">
                          {policy.status === "draft" && (
                            <button
                              disabled={busy}
                              onClick={() =>
                                void perform(async () => {
                                  await request(
                                    "/api/v1/retention/policies/review",
                                    "POST",
                                    { id: policy.id, decision: "submit" },
                                  );
                                }, "Policy submitted for independent review.")
                              }
                              className="rounded border border-slate-700 px-3 py-1 text-sm"
                            >
                              Submit review
                            </button>
                          )}
                          {policy.status === "submitted" && (
                            <>
                              <button
                                disabled={busy}
                                onClick={() =>
                                  void perform(async () => {
                                    await request(
                                      "/api/v1/retention/policies/review",
                                      "POST",
                                      { id: policy.id, decision: "approve" },
                                    );
                                  }, "Policy independently approved.")
                                }
                                className="rounded border border-emerald-800 px-3 py-1 text-sm text-emerald-300"
                              >
                                Approve
                              </button>
                              <button
                                disabled={busy}
                                onClick={() =>
                                  void perform(async () => {
                                    await request(
                                      "/api/v1/retention/policies/review",
                                      "POST",
                                      { id: policy.id, decision: "reject" },
                                    );
                                  }, "Policy rejected.")
                                }
                                className="rounded border border-red-800 px-3 py-1 text-sm text-red-300"
                              >
                                Reject
                              </button>
                            </>
                          )}
                          {policy.status === "approved" && (
                            <button
                              disabled={busy}
                              onClick={() =>
                                void perform(
                                  async () => {
                                    await request(
                                      "/api/v1/retention/policies/activate",
                                      "POST",
                                      { id: policy.id, active: !policy.active },
                                    );
                                  },
                                  policy.active
                                    ? "Policy deactivated."
                                    : "Policy activated.",
                                )
                              }
                              className="rounded border border-cyan-800 px-3 py-1 text-sm text-cyan-200"
                            >
                              {policy.active ? "Deactivate" : "Activate"}
                            </button>
                          )}
                        </div>
                      </div>
                      <ul className="mt-3 space-y-1 text-sm text-slate-300">
                        {policy.rules.map((rule) => (
                          <li key={rule.id}>
                            {rule.jurisdiction_code} · purpose {rule.purpose_id}{" "}
                            · {rule.retention_amount} {rule.retention_unit} from{" "}
                            {rule.clock_start}
                            {rule.mandatory ? " · mandatory minimum" : ""}
                          </li>
                        ))}
                      </ul>
                    </article>
                  ))}
                </div>
              )}
            </section>

            <section className="mt-6 grid gap-6 lg:grid-cols-2">
              <div className={cardClass}>
                <h2 className="text-xl font-semibold">Legal holds</h2>
                {holds.length === 0 ? (
                  <p className="mt-3 text-sm text-slate-400">No legal holds.</p>
                ) : (
                  <ul className="mt-3 space-y-3">
                    {holds.map((hold) => (
                      <li
                        key={hold.id}
                        className="rounded border border-slate-800 p-3"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div>
                            <strong>{hold.name}</strong>
                            <p className="text-sm text-slate-400">
                              {hold.scope} · {hold.status}
                            </p>
                          </div>
                          <div className="flex gap-2">
                            {hold.status === "pending_review" && (
                              <>
                                <button
                                  disabled={busy}
                                  onClick={() =>
                                    void perform(async () => {
                                      await request(
                                        "/api/v1/retention/holds/review",
                                        "POST",
                                        { id: hold.id, decision: "approve" },
                                      );
                                    }, "Legal hold approved.")
                                  }
                                  className="text-sm text-emerald-300"
                                >
                                  Approve
                                </button>
                                <button
                                  disabled={busy}
                                  onClick={() =>
                                    void perform(async () => {
                                      await request(
                                        "/api/v1/retention/holds/review",
                                        "POST",
                                        { id: hold.id, decision: "reject" },
                                      );
                                    }, "Legal hold rejected.")
                                  }
                                  className="text-sm text-red-300"
                                >
                                  Reject
                                </button>
                              </>
                            )}
                            {hold.status === "active" && (
                              <button
                                disabled={busy}
                                onClick={() =>
                                  void perform(async () => {
                                    await request(
                                      "/api/v1/retention/holds/release",
                                      "POST",
                                      {
                                        id: hold.id,
                                        organisation_id: organisationId,
                                        reason:
                                          "Release requested by authorised retention administrator; legal authority revalidated.",
                                      },
                                    );
                                  }, "Hold release submitted for independent review.")
                                }
                                className="text-sm text-amber-300"
                              >
                                Request release
                              </button>
                            )}
                            {hold.status === "release_pending" && (
                              <>
                                <button
                                  disabled={busy}
                                  onClick={() =>
                                    void perform(async () => {
                                      await request(
                                        "/api/v1/retention/holds/review",
                                        "POST",
                                        {
                                          id: hold.id,
                                          decision: "approve_release",
                                        },
                                      );
                                    }, "Hold release approved.")
                                  }
                                  className="text-sm text-emerald-300"
                                >
                                  Approve release
                                </button>
                                <button
                                  disabled={busy}
                                  onClick={() =>
                                    void perform(async () => {
                                      await request(
                                        "/api/v1/retention/holds/review",
                                        "POST",
                                        {
                                          id: hold.id,
                                          decision: "reject_release",
                                        },
                                      );
                                    }, "Hold remains active.")
                                  }
                                  className="text-sm text-red-300"
                                >
                                  Reject release
                                </button>
                              </>
                            )}
                          </div>
                        </div>
                        {hold.reason && (
                          <p className="mt-2 text-sm text-slate-400">
                            {hold.reason}
                          </p>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                {pendingHolds.length > 0 && (
                  <p className="mt-3 text-sm text-amber-300">
                    {pendingHolds.length} pending hold(s) block deletion while
                    awaiting review.
                  </p>
                )}
              </div>
              <div className={cardClass}>
                <h2 className="text-xl font-semibold">Retention exceptions</h2>
                {exceptions.length === 0 ? (
                  <p className="mt-3 text-sm text-slate-400">
                    No exceptions requested.
                  </p>
                ) : (
                  <ul className="mt-3 space-y-3">
                    {exceptions.map((item) => (
                      <li
                        key={item.id}
                        className="rounded border border-slate-800 p-3"
                      >
                        <p>
                          <strong>{item.status}</strong> · until{" "}
                          {new Date(item.requested_until).toLocaleDateString()}
                        </p>
                        <p className="text-sm text-slate-400">{item.reason}</p>
                        {item.status === "pending_review" && (
                          <div className="mt-2 flex gap-3">
                            <button
                              disabled={busy}
                              onClick={() =>
                                void perform(async () => {
                                  await request(
                                    "/api/v1/retention/exceptions/review",
                                    "POST",
                                    { id: item.id, approved: true },
                                  );
                                }, "Exception approved; mandatory minima and holds remain enforced.")
                              }
                              className="text-sm text-emerald-300"
                            >
                              Approve
                            </button>
                            <button
                              disabled={busy}
                              onClick={() =>
                                void perform(async () => {
                                  await request(
                                    "/api/v1/retention/exceptions/review",
                                    "POST",
                                    { id: item.id, approved: false },
                                  );
                                }, "Exception rejected.")
                              }
                              className="text-sm text-red-300"
                            >
                              Reject
                            </button>
                          </div>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                {pendingExceptions.length > 0 && (
                  <p className="mt-3 text-sm text-amber-300">
                    {pendingExceptions.length} pending exception(s)
                    conservatively block deletion pending review.
                  </p>
                )}
              </div>
            </section>

            <section className={`${cardClass} mt-6`}>
              <h2 className="text-xl font-semibold">
                Lifecycle schedules and evaluation
              </h2>
              <p className="mt-1 text-sm text-slate-400">
                Evaluate immediately before any separately controlled deletion
                operation. Eligibility is not a deletion command.
              </p>
              {schedules.length === 0 ? (
                <p className="mt-3 text-sm text-slate-400">
                  No schedules registered.
                </p>
              ) : (
                <div className="mt-4 space-y-3">
                  {schedules.map((item) => {
                    const decision = decisions[item.id];
                    return (
                      <article
                        key={item.id}
                        className="rounded-lg border border-slate-800 p-4"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-3">
                          <div>
                            <h3 className="font-semibold">
                              {item.asset_name || item.asset_id} ·{" "}
                              {item.record_reference}
                            </h3>
                            <p className="text-sm text-slate-400">
                              {item.purpose_code || item.purpose_id} ·{" "}
                              {item.jurisdiction_code} · expiry{" "}
                              {item.scheduled_expiry_at
                                ? new Date(
                                    item.scheduled_expiry_at,
                                  ).toLocaleString()
                                : "waiting for configured lifecycle event"}{" "}
                              · {item.status}
                            </p>
                          </div>
                          <button
                            disabled={busy}
                            onClick={() => void evaluate(item.id)}
                            className="rounded border border-cyan-700 px-3 py-2 text-sm text-cyan-200 disabled:opacity-50"
                          >
                            Evaluate
                          </button>
                        </div>
                        {(!item.record_created_at ||
                          !item.purpose_ended_at) && (
                          <form
                            className="mt-3 flex flex-wrap items-end gap-3 border-t border-slate-800 pt-3"
                            onSubmit={(event) => {
                              event.preventDefault();
                              const form = new FormData(event.currentTarget);
                              void recordLifecycleEvent(
                                item.id,
                                String(form.get("action") || ""),
                                String(form.get("occurred_at") || ""),
                              );
                            }}
                          >
                            <label className="text-sm">
                              Lifecycle event
                              <select
                                name="action"
                                required
                                className={fieldClass}
                              >
                                {!item.record_created_at && (
                                  <option value="record_created">
                                    Record created
                                  </option>
                                )}
                                {!item.purpose_ended_at && (
                                  <option value="purpose_ended">
                                    Purpose ended
                                  </option>
                                )}
                                {!item.purpose_ended_at && (
                                  <option value="last_activity">
                                    Last activity
                                  </option>
                                )}
                              </select>
                            </label>
                            <label className="text-sm">
                              Occurred at
                              <input
                                name="occurred_at"
                                type="datetime-local"
                                required
                                className={fieldClass}
                              />
                            </label>
                            <button
                              disabled={busy}
                              className="rounded border border-slate-700 px-3 py-2 text-sm disabled:opacity-50"
                            >
                              Record event
                            </button>
                          </form>
                        )}
                        {decision && (
                          <div
                            className={`mt-3 rounded p-3 text-sm ${decision.deletion_eligible ? "bg-emerald-950 text-emerald-200" : "bg-amber-950 text-amber-200"}`}
                          >
                            <strong>Decision: {decision.outcome}</strong>
                            <p>
                              Deletion eligible:{" "}
                              {decision.deletion_eligible
                                ? "Yes (decision only)"
                                : "No"}
                            </p>
                            {decision.required_until && (
                              <p>
                                Required until:{" "}
                                {new Date(
                                  decision.required_until,
                                ).toLocaleString()}
                              </p>
                            )}
                            <ul className="mt-1 list-inside list-disc">
                              {decision.reasons.map((reason) => (
                                <li key={reason}>{reason}</li>
                              ))}
                            </ul>
                          </div>
                        )}
                      </article>
                    );
                  })}
                </div>
              )}
            </section>
          </>
        )}
      </div>
    </main>
  );
}
