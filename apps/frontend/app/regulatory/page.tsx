"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../lib/api";

type Jurisdiction = { code: string; name: string; region: string };
type Regulation = {
  id: string;
  jurisdiction_code: string;
  name: string;
  short_name: string;
  status: string;
  review_status: string;
};
type Source = {
  id: string;
  jurisdiction_code: string;
  title: string;
  official_url: string;
  source_type: string;
};
type Obligation = {
  id: string;
  title: string;
  jurisdiction_code: string;
  status: string;
  review_status: string;
  source_url: string;
};
type Deadline = {
  id: string;
  title: string;
  jurisdiction_code: string;
  due_date?: string;
  status: string;
};

export default function RegulatoryPage() {
  const auth = useAuth();
  const [jurisdictions, setJurisdictions] = useState<Jurisdiction[]>([]);
  const [regulations, setRegulations] = useState<Regulation[]>([]);
  const [sources, setSources] = useState<Source[]>([]);
  const [obligations, setObligations] = useState<Obligation[]>([]);
  const [deadlines, setDeadlines] = useState<Deadline[]>([]);
  const [jurisdiction, setJurisdiction] = useState("IN");
  const [catalogLoading, setCatalogLoading] = useState(true);
  const [tenantDataLoading, setTenantDataLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  const headers = useCallback(
    (tenant = true) => {
      const tenantId = window.localStorage.getItem("privacyos.tenantId");
      return tenantHeaders(
        auth.getAccessToken(),
        tenant && tenantId ? tenantId : undefined,
      );
    },
    [auth],
  );
  const hasTenant =
    typeof window !== "undefined" &&
    Boolean(window.localStorage.getItem("privacyos.tenantId"));

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    async function loadCatalog() {
      setCatalogLoading(true);
      setError("");
      try {
        const responses = await Promise.all([
          fetch(apiUrl("/api/v1/regulatory/jurisdictions"), {
            headers: headers(false),
          }),
          fetch(
            apiUrl(
              `/api/v1/regulatory/regulations?jurisdiction=${jurisdiction}`,
            ),
            { headers: headers(false) },
          ),
          fetch(
            apiUrl(`/api/v1/regulatory/sources?jurisdiction=${jurisdiction}`),
            {
              headers: headers(false),
            },
          ),
        ]);
        const [jurisdictionPayload, regulationPayload, sourcePayload] =
          await Promise.all([
            requireApiSuccess(responses[0], "Loading jurisdictions").json(),
            requireApiSuccess(responses[1], "Loading regulations").json(),
            requireApiSuccess(responses[2], "Loading official sources").json(),
          ]);
        if (!active) return;
        setJurisdictions(jurisdictionPayload.jurisdictions || []);
        setRegulations(regulationPayload.regulations || []);
        setSources(sourcePayload.sources || []);
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load regulatory data.",
          );
        }
      } finally {
        if (active) setCatalogLoading(false);
      }
    }
    void loadCatalog();
    return () => {
      active = false;
    };
  }, [auth.authenticated, headers, jurisdiction]);

  useEffect(() => {
    if (!auth.authenticated) return;
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    let active = true;
    async function loadTenantData() {
      setTenantDataLoading(true);
      setError("");
      try {
        const responses = await Promise.all([
          fetch(apiUrl("/api/v1/regulatory/obligations"), {
            headers: headers(),
          }),
          fetch(apiUrl("/api/v1/regulatory/deadlines"), {
            headers: headers(),
          }),
        ]);
        const [obligationPayload, deadlinePayload] = await Promise.all([
          requireApiSuccess(responses[0], "Loading obligations").json(),
          requireApiSuccess(responses[1], "Loading deadlines").json(),
        ]);
        if (!active) return;
        setObligations(obligationPayload.obligations || []);
        setDeadlines(deadlinePayload.deadlines || []);
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load tenant regulatory data.",
          );
        }
      } finally {
        if (active) setTenantDataLoading(false);
      }
    }
    void loadTenantData();
    return () => {
      active = false;
    };
  }, [auth.authenticated, headers]);

  async function createAssessment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      requireApiSuccess(
        await fetch(apiUrl("/api/v1/regulatory/assessments"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            jurisdiction_code: jurisdiction,
            industry_code: form.get("industry_code"),
            applicable: form.get("applicable") === "yes",
            confidence: form.get("confidence"),
            evidence: { source_urls: [form.get("source_url")].filter(Boolean) },
          }),
        }),
        "Saving assessment",
      );
      setMessage("Assessment draft saved.");
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to save assessment.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function createObligation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/regulatory/obligations"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            jurisdiction_code: jurisdiction,
            title: form.get("title"),
            description: form.get("description"),
            obligation_key: form.get("obligation_key"),
            source_url: form.get("source_url"),
          }),
        }),
        "Creating obligation",
      );
      const payload = await response.json();
      setObligations((current) => [payload.obligation, ...current]);
      setMessage("Draft obligation created.");
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to create obligation.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function createDeadline(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/regulatory/deadlines"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            jurisdiction_code: jurisdiction,
            title: form.get("title"),
            due_date: form.get("due_date") || null,
            recurring_rule: form.get("recurring_rule"),
            source_url: form.get("source_url"),
          }),
        }),
        "Creating deadline",
      );
      const payload = await response.json();
      setDeadlines((current) => [payload.deadline, ...current]);
      setMessage("Regulatory deadline created.");
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to create deadline.",
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <div className="flex items-center justify-between">
          <h1 className="text-3xl font-semibold">
            Global Regulatory Intelligence
          </h1>
          <TenantSwitcher />
        </div>
        {error && (
          <p role="alert" className="mt-4 text-rose-300">
            {error}
          </p>
        )}
        {message && (
          <p role="status" className="mt-4 text-emerald-300">
            {message}
          </p>
        )}
        {!auth.authenticated && (
          <p role="status" className="mt-4 text-slate-400">
            Sign in to view regulatory data.
          </p>
        )}
        {auth.authenticated &&
          (catalogLoading || (hasTenant && tenantDataLoading)) && (
            <p role="status" className="mt-4 text-slate-400">
              Loading regulatory data...
            </p>
          )}
        {auth.authenticated && !hasTenant && (
          <p role="status" className="mt-4 text-slate-400">
            Select a tenant to view tenant-specific obligations and deadlines.
          </p>
        )}
        <label className="mt-6 flex items-center gap-3 text-sm">
          Jurisdiction
          <select
            value={jurisdiction}
            onChange={(event) => setJurisdiction(event.target.value)}
            className="rounded-md border border-slate-700 bg-slate-900 px-3 py-2"
          >
            {jurisdictions.map((item) => (
              <option value={item.code} key={item.code}>
                {item.name}
              </option>
            ))}
          </select>
        </label>

        <div className="mt-8 grid gap-6 lg:grid-cols-2">
          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Catalogued regulations</h2>
            {!catalogLoading && regulations.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No regulations are available for this jurisdiction.
              </p>
            )}
            {regulations.map((regulation) => (
              <article
                key={regulation.id}
                className="mt-3 border-l border-cyan-700 pl-4"
              >
                <p className="font-medium">{regulation.name}</p>
                <p className="text-sm text-slate-400">
                  {regulation.short_name} · {regulation.status} ·{" "}
                  {regulation.review_status}
                </p>
              </article>
            ))}
          </section>
          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Official sources</h2>
            {!catalogLoading && sources.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No official sources are available for this jurisdiction.
              </p>
            )}
            {sources.map((source) => (
              <a
                key={source.id}
                href={source.official_url}
                target="_blank"
                rel="noreferrer"
                className="mt-3 block border-l border-cyan-700 pl-4 text-cyan-300"
              >
                {source.title}
              </a>
            ))}
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Applicability assessment</h2>
            <form onSubmit={createAssessment} className="mt-4 grid gap-2">
              <input
                name="industry_code"
                placeholder="Industry code"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <select
                name="applicable"
                required
                defaultValue=""
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              >
                <option value="" disabled>
                  Select an applicability decision
                </option>
                <option value="yes">Applicable</option>
                <option value="no">Not applicable</option>
              </select>
              <select
                name="confidence"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              >
                <option value="draft">Draft</option>
                <option value="high">High evidence confidence</option>
                <option value="uncertain">Uncertain</option>
              </select>
              <input
                name="source_url"
                type="url"
                placeholder="Official source URL"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md bg-cyan-500 px-3 py-2 font-semibold text-slate-950 disabled:opacity-50"
              >
                Save assessment draft
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Jurisdiction obligations</h2>
            {!tenantDataLoading &&
              obligations.filter(
                (item) => item.jurisdiction_code === jurisdiction,
              ).length === 0 && (
                <p className="mt-3 text-sm text-slate-400">
                  No obligations are recorded for this jurisdiction.
                </p>
              )}
            {obligations
              .filter((item) => item.jurisdiction_code === jurisdiction)
              .map((obligation) => (
                <article key={obligation.id} className="mt-3 text-sm">
                  <p className="font-medium">{obligation.title}</p>
                  <p className="text-slate-400">
                    {obligation.status} · {obligation.review_status}
                  </p>
                </article>
              ))}
            <form onSubmit={createObligation} className="mt-4 grid gap-2">
              <input
                name="obligation_key"
                required
                placeholder="Obligation key"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="title"
                required
                placeholder="Approved obligation title"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="description"
                placeholder="Description"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="source_url"
                type="url"
                placeholder="Official source URL"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Create draft obligation
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5 lg:col-span-2">
            <h2 className="font-semibold">Regulatory deadlines</h2>
            {!tenantDataLoading &&
              deadlines.filter(
                (item) => item.jurisdiction_code === jurisdiction,
              ).length === 0 && (
                <p className="mt-3 text-sm text-slate-400">
                  No deadlines are recorded for this jurisdiction.
                </p>
              )}
            <div className="mt-3 grid gap-2 sm:grid-cols-3">
              {deadlines
                .filter((item) => item.jurisdiction_code === jurisdiction)
                .map((deadline) => (
                  <article
                    key={deadline.id}
                    className="rounded-lg border border-slate-800 p-3"
                  >
                    <p>{deadline.title}</p>
                    <p className="text-sm text-slate-400">
                      {deadline.due_date || "Recurring"} · {deadline.status}
                    </p>
                  </article>
                ))}
            </div>
            <form
              onSubmit={createDeadline}
              className="mt-4 grid gap-2 sm:grid-cols-4"
            >
              <input
                name="title"
                required
                placeholder="Deadline title"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="due_date"
                type="date"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="recurring_rule"
                placeholder="Recurring rule"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Add deadline
              </button>
              <input
                name="source_url"
                type="url"
                placeholder="Official source URL"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2 sm:col-span-4"
              />
            </form>
          </section>
        </div>
      </div>
    </main>
  );
}
