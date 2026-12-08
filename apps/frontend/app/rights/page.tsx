"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; display_name?: string; legal_name?: string };
type Rule = {
  id: string;
  right_code: string;
  jurisdiction_code: string;
  display_name: string;
  legal_citation: string;
  official_source_url: string;
  version: number;
  deadline_amount: number;
  deadline_unit: string;
  deadline_starts: string;
  deadline_start_day: string;
  deadline_timezone: string;
  review_status: string;
  active: boolean;
  effective_from: string;
};
type RequestRecord = {
  id: string;
  request_reference: string;
  requester_name: string;
  requester_email: string;
  subject_reference: string;
  description: string;
  right_code: string;
  jurisdiction_code: string;
  jurisdiction_basis: string;
  status: string;
  identity_status: string;
  deadline_at?: string;
  deadline_starts: string;
  assigned_department: string;
  assigned_to: string;
  approval_status: string;
  resolution: string;
  received_at: string;
};
type EventRecord = {
  action: string;
  actor: string;
  details: Record<string, unknown>;
  created_at: string;
};
type EvidenceRecord = {
  id: string;
  evidence_type: string;
  description: string;
  external_reference: string;
  content_hash: string;
  created_at: string;
};

const fieldClass =
  "mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2 text-slate-100";

export default function IndividualRightsManagementPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [tenantId, setTenantId] = useState("");
  const [rules, setRules] = useState<Rule[]>([]);
  const [requests, setRequests] = useState<RequestRecord[]>([]);
  const [history, setHistory] = useState<Record<string, EventRecord[]>>({});
  const [evidence, setEvidence] = useState<Record<string, EvidenceRecord[]>>(
    {},
  );
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const headers = useCallback(() => {
    const activeTenant =
      window.localStorage.getItem("privacyos.tenantId") || "";
    return tenantHeaders(auth.getAccessToken(), activeTenant || undefined);
  }, [auth]);

  const refresh = useCallback(async () => {
    if (!organisationId) return;
    const query = new URLSearchParams({ organisation_id: organisationId });
    const [ruleResponse, requestResponse] = await Promise.all([
      fetch(apiUrl(`/api/v1/rights/rules?${query}`), { headers: headers() }),
      fetch(apiUrl(`/api/v1/rights/requests?${query}`), { headers: headers() }),
    ]);
    if (!ruleResponse.ok || !requestResponse.ok)
      throw new Error("Unable to load rights rules or case queue.");
    const [ruleData, requestData] = await Promise.all([
      ruleResponse.json(),
      requestResponse.json(),
    ]);
    setRules(ruleData.rules || []);
    setRequests(requestData.requests || []);
  }, [headers, organisationId]);

  useEffect(() => {
    if (!auth.authenticated) return;
    fetch(apiUrl("/api/v1/organisations"), { headers: headers() })
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load organisations.");
        return response.json();
      })
      .then((payload) => {
        setTenantId(window.localStorage.getItem("privacyos.tenantId") || "");
        const values = payload.organisations || [];
        setOrganisations(values);
        setOrganisationId((current) => current || values[0]?.id || "");
      })
      .catch((cause: unknown) =>
        setError(
          cause instanceof Error ? cause.message : "Rights setup failed.",
        ),
      );
  }, [auth.authenticated, headers]);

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
              : "Rights data failed to load.",
          );
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, refresh]);

  async function createRule(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const response = await fetch(apiUrl("/api/v1/rights/rules"), {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          organisation_id: organisationId,
          jurisdiction_code: String(form.get("jurisdiction_code") || ""),
          right_code: String(form.get("right_code") || ""),
          display_name: String(form.get("display_name") || ""),
          legal_citation: String(form.get("legal_citation") || ""),
          official_source_url: String(form.get("official_source_url") || ""),
          version: Number(form.get("version") || 1),
          deadline_amount: Number(form.get("deadline_amount") || 0),
          deadline_unit: String(form.get("deadline_unit") || ""),
          deadline_starts: String(form.get("deadline_starts") || ""),
          deadline_start_day: String(form.get("deadline_start_day") || ""),
          deadline_timezone: String(form.get("deadline_timezone") || ""),
          excluded_weekdays: form.getAll("excluded_weekdays").map(Number),
          holiday_dates: String(form.get("holiday_dates") || "")
            .split(",")
            .map((value) => value.trim())
            .filter(Boolean),
          applicability: String(form.get("applicability") || ""),
          exemption_codes: String(form.get("exemption_codes") || "")
            .split(",")
            .map((value) => value.trim())
            .filter(Boolean),
          effective_from: new Date(
            `${String(form.get("effective_from"))}T00:00:00Z`,
          ).toISOString(),
          effective_to: form.get("effective_to")
            ? new Date(
                `${String(form.get("effective_to"))}T00:00:00Z`,
              ).toISOString()
            : null,
        }),
      });
      if (!response.ok)
        throw new Error(
          "Rule creation failed. Check source, right code, dates, and deadline configuration.",
        );
      formElement.reset();
      setMessage(
        "Draft created. It must be independently reviewed before activation.",
      );
      await refresh();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Rule creation failed.",
      );
    } finally {
      setBusy(false);
    }
  }

  async function reviewRule(id: string, approved: boolean) {
    const response = await fetch(apiUrl("/api/v1/rights/rules/review"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({ id, approved }),
    });
    if (!response.ok) {
      setError(
        "Rule review failed. The creator cannot approve their own rule.",
      );
      return;
    }
    await refresh();
  }

  async function activateRule(id: string, active: boolean) {
    const response = await fetch(apiUrl("/api/v1/rights/rules/activate"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({ id, active }),
    });
    if (!response.ok) {
      setError(
        "Activation failed. The rule must be approved, effective now, and not conflict with another active version.",
      );
      return;
    }
    await refresh();
  }

  async function applyAction(
    event: FormEvent<HTMLFormElement>,
    request: RequestRecord,
  ) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const action = String(form.get("action") || "");
    const body = {
      organisation_id: organisationId,
      request_id: request.id,
      action,
      note: String(form.get("note") || ""),
      department: String(form.get("department") || ""),
      assignee: String(form.get("assignee") || ""),
      verification_method: String(form.get("verification_method") || ""),
      evidence_reference: String(form.get("evidence_reference") || ""),
      evidence_hash: String(form.get("evidence_hash") || ""),
      exemption_code: String(form.get("exemption_code") || ""),
      exemption_reason: String(form.get("exemption_reason") || ""),
      resolution: String(form.get("resolution") || ""),
      jurisdiction_code: String(form.get("jurisdiction_code") || ""),
      jurisdiction_basis: String(form.get("jurisdiction_basis") || ""),
    };
    const response = await fetch(apiUrl("/api/v1/rights/requests/action"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify(body),
    });
    if (!response.ok) {
      setError(
        `Action "${action}" was rejected by the workflow. Check request status and required evidence.`,
      );
      return;
    }
    setError("");
    setMessage(`Action "${action}" recorded.`);
    await refresh();
  }

  async function showHistory(requestId: string) {
    const query = new URLSearchParams({
      organisation_id: organisationId,
      request_id: requestId,
    });
    const [historyResponse, evidenceResponse] = await Promise.all([
      fetch(apiUrl(`/api/v1/rights/requests/history?${query}`), {
        headers: headers(),
      }),
      fetch(apiUrl(`/api/v1/rights/requests/evidence?${query}`), {
        headers: headers(),
      }),
    ]);
    if (!historyResponse.ok || !evidenceResponse.ok) {
      setError("Unable to load request history or evidence.");
      return;
    }
    const [historyData, evidenceData] = await Promise.all([
      historyResponse.json(),
      evidenceResponse.json(),
    ]);
    setHistory((value) => ({
      ...value,
      [requestId]: historyData.history || [],
    }));
    setEvidence((value) => ({
      ...value,
      [requestId]: evidenceData.evidence || [],
    }));
  }

  async function addEvidence(
    event: FormEvent<HTMLFormElement>,
    request: RequestRecord,
  ) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const response = await fetch(apiUrl("/api/v1/rights/requests/evidence"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({
        organisation_id: organisationId,
        request_id: request.id,
        evidence_type: String(form.get("evidence_type") || ""),
        description: String(form.get("description") || ""),
        external_reference: String(form.get("external_reference") || ""),
        content_hash: String(form.get("content_hash") || ""),
      }),
    });
    if (!response.ok) {
      setError(
        "Evidence could not be recorded. Supply a SHA-256 hash and an access-controlled evidence reference.",
      );
      return;
    }
    formElement.reset();
    await showHistory(request.id);
  }

  const publicPortalUrl =
    tenantId && organisationId
      ? `${typeof window === "undefined" ? "" : window.location.origin}/individual-rights/${tenantId}/${organisationId}`
      : "";

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm uppercase tracking-widest text-cyan-400">
              Privacy operations
            </p>
            <h1 className="mt-2 text-3xl font-semibold">
              Individual rights requests
            </h1>
          </div>
          <TenantSwitcher />
        </div>
        <p className="mt-3 max-w-4xl text-slate-300">
          Configure rights only against reviewed legal sources. Each active rule
          defines its own applicability, deadline unit and trigger; no right or
          deadline is assumed globally.
        </p>
        {error && (
          <p
            role="alert"
            className="mt-5 rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}
        {message && (
          <p
            role="status"
            className="mt-5 rounded border border-emerald-800 bg-emerald-950 p-3 text-emerald-200"
          >
            {message}
          </p>
        )}

        <label className="mt-6 block max-w-lg">
          <span className="text-sm text-slate-300">Organisation</span>
          <select
            value={organisationId}
            onChange={(event) => setOrganisationId(event.target.value)}
            className={fieldClass}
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

        {publicPortalUrl && (
          <div className="mt-5 rounded border border-slate-800 bg-slate-900 p-4">
            <p className="font-semibold">Public request portal link</p>
            <a
              className="mt-1 break-all text-cyan-300 underline"
              href={publicPortalUrl}
            >
              {publicPortalUrl}
            </a>
          </div>
        )}

        <section className="mt-8 rounded-xl border border-slate-800 bg-slate-900 p-6">
          <h2 className="text-xl font-semibold">
            Jurisdiction rights and deadlines
          </h2>
          <form
            onSubmit={createRule}
            className="mt-5 grid gap-4 md:grid-cols-3"
          >
            <label>
              <span className="text-sm">
                Jurisdiction code (country or region, e.g. IN, EU, US-CA)
              </span>
              <input
                required
                name="jurisdiction_code"
                maxLength={15}
                placeholder="US-CA"
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Right code</span>
              <select required name="right_code" className={fieldClass}>
                <option value="">Select</option>
                {[
                  "access",
                  "correction",
                  "rectification",
                  "completion",
                  "erasure",
                  "portability",
                  "restriction",
                  "objection",
                  "consent_withdrawal",
                  "grievance",
                  "nomination",
                  "opt_out",
                ].map((right) => (
                  <option key={right} value={right}>
                    {right}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span className="text-sm">Display name</span>
              <input required name="display_name" className={fieldClass} />
            </label>
            <label className="md:col-span-2">
              <span className="text-sm">
                Legal citation / provision (reviewer supplied)
              </span>
              <input required name="legal_citation" className={fieldClass} />
            </label>
            <label>
              <span className="text-sm">Official source URL (HTTPS)</span>
              <input
                required
                type="url"
                name="official_source_url"
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Version</span>
              <input
                required
                type="number"
                min={1}
                name="version"
                defaultValue={1}
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Deadline amount</span>
              <input
                required
                type="number"
                min={1}
                name="deadline_amount"
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Deadline unit</span>
              <select required name="deadline_unit" className={fieldClass}>
                <option value="">Select</option>
                <option value="calendar_days">Calendar days</option>
                <option value="calendar_months">Calendar months</option>
                <option value="business_days">Business days</option>
              </select>
            </label>
            <label>
              <span className="text-sm">Deadline starts</span>
              <select required name="deadline_starts" className={fieldClass}>
                <option value="">Select</option>
                <option value="received">Request received</option>
                <option value="identity_verified">Identity verified</option>
              </select>
            </label>
            <label>
              <span className="text-sm">Count the start day?</span>
              <select required name="deadline_start_day" className={fieldClass}>
                <option value="">Select</option>
                <option value="exclude">Exclude start day</option>
                <option value="include">Include start day</option>
              </select>
            </label>
            <label>
              <span className="text-sm">IANA deadline timezone</span>
              <input
                required
                name="deadline_timezone"
                placeholder="Europe/Berlin"
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">
                Excluded weekdays (required for business-day rules)
              </span>
              <select
                multiple
                name="excluded_weekdays"
                className={`${fieldClass} min-h-28`}
              >
                {[
                  ["0", "Sunday"],
                  ["1", "Monday"],
                  ["2", "Tuesday"],
                  ["3", "Wednesday"],
                  ["4", "Thursday"],
                  ["5", "Friday"],
                  ["6", "Saturday"],
                ].map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <span className="text-sm">Effective from</span>
              <input
                required
                type="date"
                name="effective_from"
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Effective to (optional)</span>
              <input type="date" name="effective_to" className={fieldClass} />
            </label>
            <label>
              <span className="text-sm">
                Holiday dates (business days, YYYY-MM-DD, comma-separated)
              </span>
              <input name="holiday_dates" className={fieldClass} />
            </label>
            <label>
              <span className="text-sm">Applicability summary</span>
              <input
                name="applicability"
                maxLength={4000}
                className={fieldClass}
              />
            </label>
            <label>
              <span className="text-sm">Exemption codes (comma-separated)</span>
              <input
                name="exemption_codes"
                placeholder="only as legally reviewed"
                className={fieldClass}
              />
            </label>
            <button
              disabled={busy}
              className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50 md:col-span-3"
            >
              Create legal rule draft
            </button>
          </form>

          <div className="mt-6 overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-slate-400">
                <tr>
                  <th className="p-2">Jurisdiction / right</th>
                  <th className="p-2">Legal source</th>
                  <th className="p-2">Deadline</th>
                  <th className="p-2">Review / activation</th>
                  <th className="p-2">Actions</th>
                </tr>
              </thead>
              <tbody>
                {rules.map((rule) => (
                  <tr key={rule.id} className="border-t border-slate-800">
                    <td className="p-2">
                      {rule.jurisdiction_code} · {rule.display_name}
                      <br />
                      <span className="text-slate-500">
                        {rule.right_code} v{rule.version}
                      </span>
                    </td>
                    <td className="p-2">
                      <a
                        className="text-cyan-300 underline"
                        href={rule.official_source_url}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {rule.legal_citation}
                      </a>
                    </td>
                    <td className="p-2">
                      {rule.deadline_amount} {rule.deadline_unit}
                      <br />
                      <span className="text-slate-500">
                        from {rule.deadline_starts}, start day{" "}
                        {rule.deadline_start_day}, {rule.deadline_timezone}
                      </span>
                    </td>
                    <td className="p-2">
                      {rule.review_status} ·{" "}
                      {rule.active ? "active" : "inactive"}
                    </td>
                    <td className="p-2">
                      {rule.review_status === "draft" ? (
                        <>
                          <button
                            onClick={() => reviewRule(rule.id, true)}
                            className="mr-2 text-cyan-300 underline"
                          >
                            Approve
                          </button>
                          <button
                            onClick={() => reviewRule(rule.id, false)}
                            className="text-red-300 underline"
                          >
                            Reject
                          </button>
                        </>
                      ) : rule.review_status === "approved" ? (
                        <button
                          onClick={() => activateRule(rule.id, !rule.active)}
                          className="text-cyan-300 underline"
                        >
                          {rule.active ? "Deactivate" : "Activate"}
                        </button>
                      ) : (
                        "—"
                      )}
                    </td>
                  </tr>
                ))}
                {rules.length === 0 && (
                  <tr>
                    <td className="p-3 text-slate-400" colSpan={5}>
                      No rules configured for this organisation.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </section>

        <section className="mt-8 space-y-4">
          <h2 className="text-2xl font-semibold">Request queue</h2>
          {requests.map((request) => (
            <article
              key={request.id}
              className="rounded-xl border border-slate-800 bg-slate-900 p-5"
            >
              <div className="flex flex-wrap justify-between gap-3">
                <div>
                  <h3 className="text-lg font-semibold">
                    {request.right_code} · {request.jurisdiction_code}
                  </h3>
                  <p className="mt-1 text-sm text-slate-300">
                    {request.requester_name} · {request.requester_email} ·{" "}
                    {request.request_reference}
                  </p>
                  <p className="mt-1 text-sm">
                    Status: {request.status} · Identity:{" "}
                    {request.identity_status} · Approval:{" "}
                    {request.approval_status}
                  </p>
                  <p className="mt-1 text-sm text-slate-400">
                    Deadline:{" "}
                    {request.deadline_at
                      ? new Date(request.deadline_at).toLocaleString()
                      : `starts after ${request.deadline_starts}`}
                  </p>
                </div>
                <button
                  onClick={() => showHistory(request.id)}
                  className="h-fit text-cyan-300 underline"
                >
                  Load audit &amp; evidence
                </button>
              </div>
              <details className="mt-4">
                <summary className="cursor-pointer text-cyan-300">
                  Request and workflow actions
                </summary>
                <p className="mt-3 whitespace-pre-wrap text-sm text-slate-300">
                  {request.description}
                </p>
                <p className="mt-2 text-sm text-slate-400">
                  Jurisdiction basis: {request.jurisdiction_basis}
                </p>
                <form
                  onSubmit={(event) => applyAction(event, request)}
                  className="mt-4 grid gap-3 md:grid-cols-3"
                >
                  <select name="action" required className={fieldClass}>
                    <option value="">Select action</option>
                    {[
                      "verify_identity",
                      "assign",
                      "confirm_jurisdiction",
                      "request_information",
                      "await_department",
                      "resume",
                      "request_approval",
                      "approve",
                      "reject_approval",
                      "resolve",
                      "deny",
                      "escalate",
                    ].map((action) => (
                      <option key={action} value={action}>
                        {action.replaceAll("_", " ")}
                      </option>
                    ))}
                  </select>
                  <input
                    name="department"
                    placeholder="Department"
                    className={fieldClass}
                  />
                  <input
                    name="assignee"
                    placeholder="Assignee subject"
                    className={fieldClass}
                  />
                  <input
                    name="verification_method"
                    placeholder="Verification method"
                    className={fieldClass}
                  />
                  <input
                    name="evidence_reference"
                    placeholder="Verification evidence reference"
                    className={fieldClass}
                  />
                  <input
                    name="evidence_hash"
                    placeholder="Evidence SHA-256 hash"
                    className={fieldClass}
                  />
                  <input
                    name="jurisdiction_code"
                    placeholder="Confirmed jurisdiction code"
                    maxLength={15}
                    className={fieldClass}
                  />
                  <input
                    name="jurisdiction_basis"
                    placeholder="Confirmed jurisdiction basis"
                    className={fieldClass}
                  />
                  <input
                    name="exemption_code"
                    placeholder="Configured exemption code"
                    className={fieldClass}
                  />
                  <input
                    name="exemption_reason"
                    placeholder="Reason for exemption"
                    className={fieldClass}
                  />
                  <textarea
                    name="resolution"
                    placeholder="Resolution details"
                    className={fieldClass}
                  />
                  <textarea
                    name="note"
                    placeholder="Action note / notification"
                    className={fieldClass}
                  />
                  <button className="rounded border border-cyan-700 px-4 py-2 text-cyan-300 md:col-span-3">
                    Apply workflow action
                  </button>
                </form>
                <form
                  onSubmit={(event) => addEvidence(event, request)}
                  className="mt-4 grid gap-3 border-t border-slate-800 pt-4 md:grid-cols-4"
                >
                  <input
                    required
                    name="evidence_type"
                    placeholder="Evidence type"
                    className={fieldClass}
                  />
                  <input
                    required
                    name="description"
                    placeholder="Description"
                    className={fieldClass}
                  />
                  <input
                    required
                    name="external_reference"
                    placeholder="Protected document reference"
                    className={fieldClass}
                  />
                  <input
                    required
                    name="content_hash"
                    placeholder="SHA-256 hash"
                    className={fieldClass}
                  />
                  <button className="rounded border border-slate-700 px-4 py-2 md:col-span-4">
                    Add evidence metadata
                  </button>
                </form>
              </details>
              {(history[request.id] || evidence[request.id]) && (
                <div className="mt-4 grid gap-4 border-t border-slate-800 pt-4 lg:grid-cols-2">
                  <div>
                    <h4 className="font-semibold">Append-only audit history</h4>
                    {(history[request.id] || []).map((item, index) => (
                      <p
                        key={`${item.created_at}-${index}`}
                        className="mt-2 text-xs text-slate-300"
                      >
                        {new Date(item.created_at).toLocaleString()} ·{" "}
                        {item.action} · {item.actor} ·{" "}
                        {JSON.stringify(item.details)}
                      </p>
                    ))}
                  </div>
                  <div>
                    <h4 className="font-semibold">Evidence register</h4>
                    {(evidence[request.id] || []).map((item) => (
                      <p
                        key={item.id}
                        className="mt-2 break-all text-xs text-slate-300"
                      >
                        {item.evidence_type} · {item.description} ·{" "}
                        {item.external_reference} · SHA-256 {item.content_hash}
                      </p>
                    ))}
                  </div>
                </div>
              )}
            </article>
          ))}
          {requests.length === 0 && (
            <p className="rounded-xl border border-slate-800 bg-slate-900 p-5 text-slate-400">
              No individual rights requests yet.
            </p>
          )}
        </section>
      </div>
    </main>
  );
}
