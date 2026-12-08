"use client";

import { useEffect, useMemo, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, tenantHeaders } from "../../lib/api";

type TenantSummary = { id: string; name: string; status: string };
type OrganisationSummary = { id: string; display_name?: string; legal_name?: string };
type Metric = {
  key: string;
  label: string;
  value: number;
  methodology: string;
  drilldown?: string;
  filter_notes?: string[];
};
type Breakdown = {
  dimension: "country" | "department" | "detail";
  category: string;
  metric: string;
  value: number;
};
type Trend = { month: string; metric: string; value: number };
type Snapshot = {
  generated_at: string;
  from: string;
  to: string;
  country?: string;
  department?: string;
  organisation: {
    id: string;
    name: string;
    country?: string;
    jurisdiction_codes: string[];
    branches: number;
    departments: number;
    employees: number;
  };
  metrics: Metric[];
  breakdowns: Breakdown[];
  trends: Trend[];
  methodology: string[];
};

const series = [
  { key: "consent_events", label: "Consent", color: "#22d3ee" },
  { key: "rights_requests", label: "Rights requests", color: "#a78bfa" },
  { key: "security_incidents", label: "Incidents", color: "#fb7185" },
  { key: "grievances", label: "Grievances", color: "#fbbf24" },
  { key: "international_transfers", label: "Transfers", color: "#34d399" },
  { key: "compliance_assessments", label: "Assessments", color: "#60a5fa" },
];

function isoDate(date: Date) {
  return date.toISOString().slice(0, 10);
}

function buildMonths(from: string, to: string) {
  const start = new Date(`${from}T00:00:00Z`);
  const end = new Date(`${to}T00:00:00Z`);
  const months: string[] = [];
  start.setUTCDate(1);
  end.setUTCDate(1);
  while (start <= end) {
    months.push(start.toISOString().slice(0, 7));
    start.setUTCMonth(start.getUTCMonth() + 1);
  }
  return months;
}

function TrendChart({ snapshot }: { snapshot: Snapshot }) {
  const months = buildMonths(snapshot.from, snapshot.to);
  const width = 760;
  const height = 250;
  const left = 38;
  const right = 18;
  const top = 18;
  const bottom = 38;
  const pointsBySeries = series.map((item) => {
    const values = months.map(
      (month) =>
        snapshot.trends.find(
          (point) => point.month === month && point.metric === item.key,
        )?.value ?? 0,
    );
    return { ...item, values };
  });
  const max = Math.max(1, ...pointsBySeries.flatMap((item) => item.values));
  const x = (index: number) =>
    left + (index * (width - left - right)) / Math.max(1, months.length - 1);
  const y = (value: number) =>
    top + (1 - value / max) * (height - top - bottom);

  return (
    <div>
      <div className="overflow-x-auto">
        <svg
          className="min-w-[620px]"
          role="img"
          aria-label="Monthly activity counts by dashboard metric"
          viewBox={`0 0 ${width} ${height}`}
        >
          {[0, 0.5, 1].map((fraction) => {
            const lineY = top + fraction * (height - top - bottom);
            return (
              <g key={fraction}>
                <line
                  x1={left}
                  x2={width - right}
                  y1={lineY}
                  y2={lineY}
                  stroke="#334155"
                  strokeDasharray="4 5"
                />
                <text x="4" y={lineY + 4} fill="#94a3b8" fontSize="11">
                  {Math.round(max * (1 - fraction))}
                </text>
              </g>
            );
          })}
          {months.map((month, index) => (
            <text
              key={month}
              x={x(index)}
              y={height - 12}
              fill="#94a3b8"
              fontSize="10"
              textAnchor="middle"
            >
              {month.slice(2)}
            </text>
          ))}
          {pointsBySeries.map((item) => (
            <polyline
              key={item.key}
              fill="none"
              stroke={item.color}
              strokeWidth="2.5"
              strokeLinejoin="round"
              strokeLinecap="round"
              points={item.values.map((value, index) => `${x(index)},${y(value)}`).join(" ")}
            />
          ))}
        </svg>
      </div>
      <div className="mt-3 flex flex-wrap gap-x-5 gap-y-2">
        {series.map((item) => (
          <span key={item.key} className="flex items-center gap-2 text-xs text-slate-300">
            <span className="h-2 w-2 rounded-full" style={{ backgroundColor: item.color }} />
            {item.label}
          </span>
        ))}
      </div>
    </div>
  );
}

function BreakdownBars({
  title,
  items,
  description,
}: {
  title: string;
  items: Breakdown[];
  description: string;
}) {
  const max = Math.max(1, ...items.map((item) => item.value));
  return (
    <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
      <h2 className="text-lg font-semibold">{title}</h2>
      <p className="mt-1 text-xs leading-5 text-slate-400">{description}</p>
      {items.length === 0 ? (
        <p className="mt-4 text-sm text-slate-400">No attributed records in this range.</p>
      ) : (
        <div className="mt-4 space-y-4">
          {items.slice(0, 10).map((item) => (
            <div key={`${item.metric}:${item.category}`}>
              <div className="mb-1 flex justify-between gap-4 text-xs">
                <span className="truncate text-slate-300">
                  {item.category} <span className="text-slate-500">· {item.metric.replaceAll("_", " ")}</span>
                </span>
                <span className="shrink-0 text-slate-400">{item.value.toLocaleString()}</span>
              </div>
              <div className="h-1.5 rounded bg-slate-800">
                <div
                  className="h-1.5 rounded bg-cyan-400"
                  style={{ width: `${Math.max(2, (item.value / max) * 100)}%` }}
                />
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

export default function DashboardPage() {
  const auth = useAuth();
  const [tenant, setTenant] = useState<TenantSummary | null>(null);
  const [organisations, setOrganisations] = useState<OrganisationSummary[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [country, setCountry] = useState("");
  const [department, setDepartment] = useState("");
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [exporting, setExporting] = useState(false);

  useEffect(() => {
    if (!auth.authenticated) return;
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    const headers = tenantHeaders(auth.getAccessToken(), tenantId);
    Promise.all([
      fetch(apiUrl("/api/v1/tenants/current"), { headers }),
      fetch(apiUrl("/api/v1/organisations"), { headers }),
    ])
      .then(async ([tenantResponse, organisationResponse]) => {
        if (!tenantResponse.ok || !organisationResponse.ok) {
          throw new Error("Unable to load tenant and organisation context.");
        }
        const [tenantPayload, organisationPayload] = await Promise.all([
          tenantResponse.json(),
          organisationResponse.json(),
        ]);
        const rows: OrganisationSummary[] = organisationPayload?.organisations || [];
        const today = new Date();
        const startDate = new Date(today);
        startDate.setUTCDate(startDate.getUTCDate() - 364);
        setTenant(tenantPayload?.tenant || null);
        setOrganisations(rows);
        setOrganisationId((current) => current || rows[0]?.id || "");
        setFrom((current) => current || isoDate(startDate));
        setTo((current) => current || isoDate(today));
      })
      .catch((cause: unknown) => {
        setError(cause instanceof Error ? cause.message : "Unable to load dashboard context.");
      });
  }, [auth.authenticated, auth]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    const controller = new AbortController();
    const params = new URLSearchParams({
      organisation_id: organisationId,
      from,
      to,
      country,
      department,
    });
    Promise.resolve()
      .then(() => {
        if (controller.signal.aborted) return null;
        setLoading(true);
        setError("");
        return fetch(apiUrl(`/api/v1/dashboard/executive?${params.toString()}`), {
          headers: tenantHeaders(auth.getAccessToken(), tenantId),
          signal: controller.signal,
        });
      })
      .then(async (response) => {
        if (!response) return null;
        if (!response.ok) throw new Error(`Dashboard request failed (${response.status}).`);
        return (await response.json()) as Snapshot;
      })
      .then((result) => {
        if (result) setSnapshot(result);
      })
      .catch((cause: unknown) => {
        if (cause instanceof DOMException && cause.name === "AbortError") return;
        setError(cause instanceof Error ? cause.message : "Unable to load dashboard data.");
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [auth.authenticated, auth, organisationId, from, to, country, department]);

  const countries = useMemo(() => {
    const values = new Set<string>();
    snapshot?.organisation.jurisdiction_codes.forEach((value) => values.add(value));
    if (snapshot?.organisation.country) values.add(snapshot.organisation.country);
    snapshot?.breakdowns
      .filter((item) => item.dimension === "country" && item.category !== "Unspecified")
      .forEach((item) => values.add(item.category));
    return [...values].sort();
  }, [snapshot]);
  const departments = useMemo(
    () =>
      [...new Set(
        snapshot?.breakdowns
          .filter((item) => item.dimension === "department" && item.category !== "Unassigned")
          .map((item) => item.category) || [],
      )].sort(),
    [snapshot],
  );

  async function exportReport() {
    if (!snapshot) return;
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    setExporting(true);
    setError("");
    const params = new URLSearchParams({
      organisation_id: organisationId,
      from,
      to,
      country,
      department,
    });
    try {
      const response = await fetch(
        apiUrl(`/api/v1/dashboard/executive/export.csv?${params.toString()}`),
        { headers: tenantHeaders(auth.getAccessToken(), tenantId) },
      );
      if (!response.ok) throw new Error(`Report export failed (${response.status}).`);
      const blob = await response.blob();
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = "executive-compliance-dashboard.csv";
      anchor.click();
      URL.revokeObjectURL(url);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to export dashboard report.");
    } finally {
      setExporting(false);
    }
  }

  const groupedMetrics = [
    { title: "Organisation & data", keys: ["data_assets", "processing_activities"] },
    { title: "Privacy operations", keys: ["consent_events", "consent_grants", "consent_withdrawals", "consent_expiries", "rights_requests", "grievances"] },
    { title: "Risk & governance", keys: ["security_incidents", "reportable_incidents", "vendors", "high_risk_vendors", "international_transfers", "privacy_assessments"] },
    { title: "Assurance & obligations", keys: ["retention_alerts", "audit_findings", "compliance_assessments", "compliance_supported", "compliance_gaps", "compliance_insufficient_evidence", "confirmed_applicable_regulations", "potentially_applicable_regulations", "regulatory_change_alerts", "overdue_tasks"] },
  ];

  return (
    <main className="min-h-screen bg-slate-950 px-5 py-8 text-slate-100 sm:px-8">
      <div className="mx-auto max-w-7xl">
        <header className="flex flex-col gap-5 border-b border-slate-800 pb-6 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <p className="text-xs font-semibold uppercase tracking-[0.2em] text-cyan-300">
              Global Privacy OS
            </p>
            <h1 className="mt-2 text-3xl font-semibold">Executive compliance dashboard</h1>
            <p className="mt-2 text-sm text-slate-400">
              Evidence-backed operational metrics from persisted application records.
            </p>
          </div>
          <TenantSwitcher />
        </header>

        {!tenant ? (
          <p className="mt-8 text-slate-400">Sign in and select or register a tenant.</p>
        ) : (
          <>
            <section className="mt-6 grid gap-3 rounded-xl border border-slate-800 bg-slate-900 p-4 md:grid-cols-3 lg:grid-cols-6">
              <label className="text-xs text-slate-400">
                Organisation
                <select
                  className="mt-1 block w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100"
                  value={organisationId}
                  onChange={(event) => setOrganisationId(event.target.value)}
                >
                  {organisations.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.display_name || item.legal_name || item.id}
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-xs text-slate-400">
                From
                <input className="mt-1 block w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100" type="date" value={from} onChange={(event) => setFrom(event.target.value)} />
              </label>
              <label className="text-xs text-slate-400">
                To
                <input className="mt-1 block w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100" type="date" value={to} onChange={(event) => setTo(event.target.value)} />
              </label>
              <label className="text-xs text-slate-400">
                Country / jurisdiction
                <select className="mt-1 block w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100" value={country} onChange={(event) => setCountry(event.target.value)}>
                  <option value="">All recorded jurisdictions</option>
                  {countries.map((item) => <option key={item} value={item}>{item}</option>)}
                </select>
              </label>
              <label className="text-xs text-slate-400">
                Department
                <select className="mt-1 block w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100" value={department} onChange={(event) => setDepartment(event.target.value)}>
                  <option value="">All recorded departments</option>
                  {departments.map((item) => <option key={item} value={item}>{item}</option>)}
                </select>
              </label>
              <div className="flex items-end">
                <button
                  type="button"
                  disabled={!snapshot || exporting}
                  onClick={exportReport}
                  className="w-full rounded-md border border-cyan-700 px-3 py-2 text-sm font-medium text-cyan-200 hover:bg-cyan-950 disabled:cursor-not-allowed disabled:opacity-50"
                >
                  {exporting ? "Exporting…" : "Export CSV"}
                </button>
              </div>
            </section>

            {error && <p role="alert" className="mt-4 rounded-lg border border-rose-900 bg-rose-950/50 p-3 text-sm text-rose-200">{error}</p>}
            {loading && <p className="mt-4 text-sm text-slate-400">Refreshing from application records…</p>}
            {snapshot && (
              <>
                <section className="mt-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
                  <article className="rounded-xl border border-slate-800 bg-slate-900 p-4">
                    <p className="text-xs text-slate-400">Organisation</p>
                    <p className="mt-1 truncate font-semibold">{snapshot.organisation.name}</p>
                    <p className="mt-1 text-xs text-slate-500">{snapshot.organisation.country || "Country not recorded"}</p>
                    <p className="mt-1 truncate text-xs text-slate-500">
                      {snapshot.organisation.jurisdiction_codes.join(", ") || "No jurisdictions recorded"}
                    </p>
                  </article>
                  {[
                    ["Jurisdictions", snapshot.organisation.jurisdiction_codes.length],
                    ["Active branches", snapshot.organisation.branches],
                    ["Active departments", snapshot.organisation.departments],
                    ["Active employees", snapshot.organisation.employees],
                  ].map(([label, value]) => (
                    <article key={label} className="rounded-xl border border-slate-800 bg-slate-900 p-4">
                      <p className="text-xs text-slate-400">{label}</p>
                      <p className="mt-1 text-xl font-semibold">{Number(value).toLocaleString()}</p>
                    </article>
                  ))}
                </section>

                {groupedMetrics.map((group) => (
                  <section key={group.title} className="mt-7">
                    <h2 className="mb-3 text-lg font-semibold">{group.title}</h2>
                    <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
                      {snapshot.metrics.filter((metric) => group.keys.includes(metric.key)).map((metric) => {
                        const breakdownKey = metric.key.startsWith("consent_")
                          ? "consent_events"
                          : metric.key === "reportable_incidents"
                            ? "security_incidents"
                            : metric.key;
                        const detailRows = snapshot.breakdowns.filter(
                          (item) => item.dimension === "detail" && item.metric === breakdownKey,
                        );
                        return (
                          <article key={metric.key} className="rounded-xl border border-slate-800 bg-slate-900 p-4">
                            <p className="text-sm text-slate-300">{metric.label}</p>
                            <p className="mt-3 text-3xl font-semibold tabular-nums">{metric.value.toLocaleString()}</p>
                            <details className="mt-3 text-xs text-slate-400">
                              <summary className="cursor-pointer text-cyan-300">Methodology & drill-down</summary>
                              <p className="mt-2 leading-5">{metric.methodology}</p>
                              {metric.filter_notes?.map((note) => <p key={note} className="mt-2 text-amber-200">{note}</p>)}
                              {detailRows.length > 0 ? (
                                <ul className="mt-3 space-y-1 border-t border-slate-800 pt-2">
                                  {detailRows.map((item) => (
                                    <li key={`${item.metric}:${item.category}`} className="flex justify-between gap-3">
                                      <span>{item.category}</span>
                                      <span className="tabular-nums">{item.value.toLocaleString()}</span>
                                    </li>
                                  ))}
                                </ul>
                              ) : (
                                <p className="mt-2">No supporting category breakdown is recorded for this metric.</p>
                              )}
                              {metric.drilldown && (
                                <a href={metric.drilldown} className="mt-3 inline-block text-cyan-300 hover:text-cyan-100">
                                  Open module
                                </a>
                              )}
                            </details>
                          </article>
                        );
                      })}
                    </div>
                  </section>
                ))}

                <section className="mt-7 rounded-xl border border-slate-800 bg-slate-900 p-5">
                  <div className="flex flex-col justify-between gap-2 sm:flex-row sm:items-end">
                    <div>
                      <h2 className="text-lg font-semibold">Operational trends</h2>
                      <p className="mt-1 text-xs text-slate-400">Monthly record counts; series are zero-filled for months with no matching records.</p>
                    </div>
                    <p className="text-xs text-slate-500">Generated {new Date(snapshot.generated_at).toLocaleString()}</p>
                  </div>
                  <div className="mt-4"><TrendChart snapshot={snapshot} /></div>
                </section>

                <section className="mt-7 grid gap-4 lg:grid-cols-2">
                  <BreakdownBars
                    title="Country / jurisdiction comparison"
                    items={snapshot.breakdowns.filter((item) => item.dimension === "country")}
                    description="Counts are separated by source module and are not unique people or deduplicated records. Operational records use the selected period; organisation and branch locations are current setup. Department filters do not affect slices without department attribution."
                  />
                  <BreakdownBars
                    title="Department comparison"
                    items={snapshot.breakdowns.filter((item) => item.dimension === "department")}
                    description="Only stored department assignments are compared. Country filtering cannot be applied to incident department counts because incidents have no country attribution."
                  />
                </section>

                <details className="mt-7 rounded-xl border border-slate-800 bg-slate-900 p-5">
                  <summary className="cursor-pointer font-semibold">Dashboard methodology and limitations</summary>
                  <ul className="mt-3 list-disc space-y-2 pl-5 text-sm leading-6 text-slate-300">
                    {snapshot.methodology.map((item) => <li key={item}>{item}</li>)}
                  </ul>
                </details>
              </>
            )}
          </>
        )}
      </div>
    </main>
  );
}
