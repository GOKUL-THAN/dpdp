"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../lib/api";

type Document = {
  id: string;
  title: string;
  document_hash: string;
  source_url: string;
  publication_date?: string;
  effective_date?: string;
  ingestion_status: string;
};

type Impact = {
  id: string;
  change_id: string;
  assessment_status: string;
  human_approved: boolean;
  impact_summary: string;
};

type Task = { id: string; title: string; status: string; priority: string };
type Alert = { id: string; title: string; severity: string; status: string };

export default function ChangeManagementPage() {
  const auth = useAuth();
  const [documents, setDocuments] = useState<Document[]>([]);
  const [impacts, setImpacts] = useState<Impact[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [loading, setLoading] = useState(true);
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
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    let active = true;
    async function load() {
      setLoading(true);
      setError("");
      try {
        const responses = await Promise.all([
          fetch(apiUrl("/api/v1/change/documents"), {
            headers: headers(false),
          }),
          fetch(apiUrl("/api/v1/change/impacts"), { headers: headers() }),
          fetch(apiUrl("/api/v1/change/tasks"), { headers: headers() }),
          fetch(apiUrl("/api/v1/change/alerts"), { headers: headers() }),
        ]);
        const [documentPayload, impactPayload, taskPayload, alertPayload] =
          await Promise.all([
            requireApiSuccess(responses[0], "Loading change documents").json(),
            requireApiSuccess(
              responses[1],
              "Loading impact assessments",
            ).json(),
            requireApiSuccess(responses[2], "Loading compliance tasks").json(),
            requireApiSuccess(responses[3], "Loading regulatory alerts").json(),
          ]);
        if (!active) return;
        setDocuments(documentPayload.documents || []);
        setImpacts(impactPayload.impacts || []);
        setTasks(taskPayload.tasks || []);
        setAlerts(alertPayload.alerts || []);
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load change-management data.",
          );
        }
      } finally {
        if (active) setLoading(false);
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, [auth.authenticated, headers]);

  async function createAISummary(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      requireApiSuccess(
        await fetch(apiUrl("/api/v1/change/ai-summaries"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            change_id: form.get("change_id"),
            model_provider: form.get("model_provider"),
            model_name: form.get("model_name"),
            prompt_version: form.get("prompt_version"),
            summary: form.get("summary"),
            uncertainty: form.get("uncertainty"),
            citations: [],
            document_hashes: String(form.get("document_hashes") || "")
              .split(",")
              .map((value) => value.trim())
              .filter(Boolean),
          }),
        }),
        "Saving AI summary",
      );
      setMessage("AI summary saved as a draft for human review.");
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to save AI summary.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function createImpact(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/change/impacts"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            change_id: form.get("change_id"),
            processing_activity_id: form.get("processing_activity_id"),
            affected: form.get("affected") === "true",
            impact_summary: form.get("impact_summary"),
            recommended_actions: [],
          }),
        }),
        "Saving impact assessment",
      );
      const payload = await response.json();
      setImpacts((current) => [payload.impact, ...current]);
      setMessage("Impact assessment saved as a draft.");
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to save impact assessment.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function createTask(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/change/tasks"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            change_id: form.get("change_id"),
            title: form.get("title"),
            description: form.get("description"),
            priority: form.get("priority"),
            status: "open",
            source_url: form.get("source_url"),
          }),
        }),
        "Creating compliance task",
      );
      const payload = await response.json();
      setTasks((current) => [payload.task, ...current]);
      setMessage("Compliance task created.");
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to create compliance task.",
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <div className="flex items-center justify-between">
          <h1 className="text-3xl font-semibold">Legal Change Management</h1>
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
            Sign in to view change-management data.
          </p>
        )}
        {auth.authenticated && !hasTenant && (
          <p role="status" className="mt-4 text-slate-400">
            Select a tenant to view change-management data.
          </p>
        )}
        {auth.authenticated && hasTenant && loading && (
          <p role="status" className="mt-4 text-slate-400">
            Loading change-management data...
          </p>
        )}

        <div className="mt-8 grid gap-6 lg:grid-cols-2">
          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Official document ingestion</h2>
            {!loading && documents.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No documents are available.
              </p>
            )}
            {documents.map((document) => (
              <article
                key={document.id}
                className="mt-3 border-l border-cyan-700 pl-4 text-sm"
              >
                <p className="font-medium">
                  {document.title || "Official document"}
                </p>
                <p className="break-all text-slate-400">
                  SHA-256: {document.document_hash}
                </p>
                <p className="text-slate-400">
                  {document.ingestion_status} ·{" "}
                  {document.publication_date || "Publication date pending"} ·{" "}
                  {document.effective_date || "Effective date pending"}
                </p>
              </article>
            ))}
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">AI-assisted impact draft</h2>
            <p className="mt-2 text-sm text-amber-300">
              AI output is draft evidence only. Human legal approval is
              mandatory.
            </p>
            <form onSubmit={createAISummary} className="mt-4 grid gap-2">
              <input
                name="change_id"
                required
                placeholder="Change ID"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="model_provider"
                placeholder="Model provider"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="model_name"
                placeholder="Model name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="prompt_version"
                placeholder="Prompt version"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <textarea
                name="summary"
                required
                placeholder="AI-assisted change summary"
                className="min-h-24 rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <textarea
                name="uncertainty"
                placeholder="Uncertainty and human-review points"
                className="min-h-20 rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="document_hashes"
                placeholder="Document SHA-256 hashes, comma separated"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Save AI draft
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Customer impact assessments</h2>
            {!loading && impacts.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No impact assessments yet.
              </p>
            )}
            {impacts.map((impact) => (
              <article
                key={impact.id}
                className="mt-3 border-l border-cyan-700 pl-4 text-sm"
              >
                <p className="font-medium">{impact.impact_summary}</p>
                <p className="text-slate-400">
                  {impact.assessment_status} · Human approved:{" "}
                  {impact.human_approved ? "yes" : "no"}
                </p>
              </article>
            ))}
            <form onSubmit={createImpact} className="mt-4 grid gap-2">
              <input
                name="change_id"
                required
                placeholder="Change ID"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="processing_activity_id"
                placeholder="Processing activity ID"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <select
                name="affected"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              >
                <option value="false">Not affected</option>
                <option value="true">Potentially affected</option>
              </select>
              <textarea
                name="impact_summary"
                required
                placeholder="Human-reviewed customer impact"
                className="min-h-20 rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Save impact draft
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Compliance tasks and alerts</h2>
            <div className="mt-3 grid gap-3 sm:grid-cols-2">
              <div>
                <h3 className="text-sm font-semibold text-slate-300">Tasks</h3>
                {!loading && tasks.length === 0 && (
                  <p className="mt-2 text-sm text-slate-400">No tasks yet.</p>
                )}
                {tasks.map((task) => (
                  <p key={task.id} className="mt-2 text-sm">
                    {task.title} · {task.priority} · {task.status}
                  </p>
                ))}
              </div>
              <div>
                <h3 className="text-sm font-semibold text-slate-300">Alerts</h3>
                {!loading && alerts.length === 0 && (
                  <p className="mt-2 text-sm text-slate-400">No alerts yet.</p>
                )}
                {alerts.map((alert) => (
                  <p key={alert.id} className="mt-2 text-sm">
                    {alert.title} · {alert.severity} · {alert.status}
                  </p>
                ))}
              </div>
            </div>
            <form onSubmit={createTask} className="mt-4 grid gap-2">
              <input
                name="change_id"
                placeholder="Change ID"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="title"
                required
                placeholder="Compliance task"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="description"
                placeholder="Task description"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <select
                name="priority"
                defaultValue="normal"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              >
                <option value="low">Low</option>
                <option value="normal">Normal</option>
                <option value="high">High</option>
                <option value="critical">Critical</option>
              </select>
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
                Create compliance task
              </button>
            </form>
          </section>
        </div>
      </div>
    </main>
  );
}
