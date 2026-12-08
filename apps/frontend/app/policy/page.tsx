"use client";

import { FormEvent, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../lib/api";

type Rule = {
  id: string;
  rule_key: string;
  jurisdiction_code: string;
  industry_code: string;
  version_label: string;
  priority: number;
  status: string;
  review_status: string;
};

type Trace = {
  rule_key: string;
  version: string;
  outcome: string;
  reasons: string[];
};

export default function PolicySimulatorPage() {
  const auth = useAuth();
  const [rules, setRules] = useState<Rule[]>([]);
  const [trace, setTrace] = useState<Trace[]>([]);
  const [obligations, setObligations] = useState<Record<string, unknown>[]>([]);
  const [loading, setLoading] = useState(true);
  const [simulating, setSimulating] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    async function loadRules() {
      setLoading(true);
      setError("");
      try {
        const response = requireApiSuccess(
          await fetch(apiUrl("/api/v1/policy/rules"), {
            headers: tenantHeaders(auth.getAccessToken()),
          }),
          "Loading policy rules",
        );
        const payload = await response.json();
        if (active) setRules(payload.rules || []);
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load policy rules.",
          );
        }
      } finally {
        if (active) setLoading(false);
      }
    }
    void loadRules();
    return () => {
      active = false;
    };
  }, [auth.authenticated, auth]);

  async function simulate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    const form = new FormData(event.currentTarget);
    const processing = {
      cross_border: form.get("cross_border") === "true",
      employee_data: form.get("employee_data") === "true",
      consent_present: form.get("consent_present") === "true",
      profiling: form.get("profiling") === "true",
      small_scale: form.get("small_scale") === "true",
    };
    setError("");
    setSimulating(true);
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/policy/simulator"), {
          method: "POST",
          headers: tenantHeaders(auth.getAccessToken(), tenantId || undefined),
          body: JSON.stringify({
            jurisdiction_code: form.get("jurisdiction"),
            industry_code: form.get("industry"),
            country: form.get("country"),
            processing,
            organisation: { small_scale: processing.small_scale },
            as_of: form.get("as_of")
              ? `${form.get("as_of")}T00:00:00Z`
              : new Date().toISOString(),
          }),
        }),
        "Running policy simulation",
      );
      const payload = await response.json();
      setTrace(payload.result?.trace || []);
      setObligations(payload.result?.obligations || []);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to run policy simulation.",
      );
    } finally {
      setSimulating(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <div className="flex items-center justify-between">
          <h1 className="text-3xl font-semibold">Policy Rule Simulator</h1>
          <TenantSwitcher />
        </div>
        {error && (
          <p role="alert" className="mt-4 text-rose-300">
            {error}
          </p>
        )}
        {!auth.authenticated && (
          <p role="status" className="mt-4 text-slate-400">
            Sign in to view policy rules.
          </p>
        )}
        {auth.authenticated && loading && (
          <p role="status" className="mt-4 text-slate-400">
            Loading policy rules...
          </p>
        )}
        <div className="mt-8 grid gap-6 lg:grid-cols-2">
          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Processing activity</h2>
            <form onSubmit={simulate} className="mt-4 grid gap-3">
              <input
                name="jurisdiction"
                required
                defaultValue="EU"
                placeholder="Jurisdiction code"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="industry"
                placeholder="Industry code"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="country"
                placeholder="Country code"
                maxLength={2}
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="as_of"
                type="date"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              {[
                ["cross_border", "Cross-border transfer"],
                ["employee_data", "Employee personal data"],
                ["consent_present", "Consent present"],
                ["profiling", "Automated profiling"],
                ["small_scale", "Small-scale exemption"],
              ].map(([name, label]) => (
                <label
                  key={name}
                  className="flex items-center justify-between text-sm"
                >
                  {label}
                  <select
                    name={name}
                    defaultValue="false"
                    className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
                  >
                    <option value="false">False</option>
                    <option value="true">True</option>
                  </select>
                </label>
              ))}
              <button
                disabled={simulating}
                className="rounded-md bg-cyan-500 px-3 py-2 font-semibold text-slate-950 disabled:opacity-50"
              >
                Simulate rules
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Rule decision trace</h2>
            {trace.length === 0 ? (
              <p className="mt-3 text-sm text-slate-400">
                {simulating
                  ? "Running simulation..."
                  : "Run the simulator to see applied and not-applied reasons."}
              </p>
            ) : (
              trace.map((item, index) => (
                <article
                  key={`${item.rule_key}-${index}`}
                  className="mt-3 border-l border-cyan-700 pl-4"
                >
                  <p className="font-medium">
                    {item.rule_key} · {item.version}
                  </p>
                  <p
                    className={
                      item.outcome === "applied"
                        ? "text-sm text-emerald-400"
                        : "text-sm text-amber-300"
                    }
                  >
                    {item.outcome}
                  </p>
                  <ul className="mt-1 list-disc pl-5 text-sm text-slate-400">
                    {item.reasons.map((reason) => (
                      <li key={reason}>{reason}</li>
                    ))}
                  </ul>
                </article>
              ))
            )}
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5 lg:col-span-2">
            <h2 className="font-semibold">Generated obligations</h2>
            {obligations.length === 0 ? (
              <p className="mt-3 text-sm text-slate-400">
                No obligations generated by the active rules.
              </p>
            ) : (
              <pre className="mt-3 overflow-auto rounded-lg bg-slate-950 p-4 text-xs text-slate-300">
                {JSON.stringify(obligations, null, 2)}
              </pre>
            )}
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5 lg:col-span-2">
            <h2 className="font-semibold">Rule versions</h2>
            {!loading && rules.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No policy rules are available to this account.
              </p>
            )}
            {rules.map((rule) => (
              <p key={rule.id} className="mt-2 text-sm text-slate-300">
                {rule.rule_key} · {rule.version_label} · priority{" "}
                {rule.priority} · {rule.status} · {rule.review_status}
              </p>
            ))}
          </section>
        </div>
      </div>
    </main>
  );
}
