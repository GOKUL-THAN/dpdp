"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; legal_name?: string; display_name?: string };
type Workflow = {
  id: string;
  name: string;
  domain: string;
  trigger: { type: string; event_type?: string; schedule_interval_seconds?: number };
  stages: { name: string; kind: string; assignees: string[] }[];
  enabled: boolean;
  version: number;
};
type Task = {
  id: string;
  run_id: string;
  workflow_id: string;
  stage_name: string;
  kind: string;
  assigned_to: string;
  status: string;
  due_at?: string;
};
type Run = {
  id: string;
  workflow_id: string;
  event_type: string;
  status: string;
  started_at: string;
};
type History = {
  id: string;
  run_id: string;
  event_type: string;
  actor_subject: string;
  created_at: string;
};
type ConfigurationHistory = {
  id: string;
  resource_type: string;
  action: string;
  actor_subject: string;
  created_at: string;
};
type Notification = {
  id: string;
  subject: string;
  body: string;
  read_at?: string;
  created_at: string;
};
type Template = { id: string; code: string; channel: string; name: string };

const initialStages = JSON.stringify(
  [
    {
      name: "Privacy review",
      kind: "approval",
      assignees: ["privacy-officer"],
      completion_policy: "any",
      sla_seconds: 86400,
    },
  ],
  null,
  2,
);

function formatDate(value?: string) {
  return value ? new Date(value).toLocaleString() : "No deadline";
}

export default function WorkflowsPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [runs, setRuns] = useState<Run[]>([]);
  const [history, setHistory] = useState<History[]>([]);
  const [configurationHistory, setConfigurationHistory] = useState<ConfigurationHistory[]>([]);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  const requestHeaders = useCallback(() => {
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    return tenantHeaders(auth.getAccessToken(), tenantId || undefined);
  }, [auth]);

  const loadWorkflowData = useCallback(async () => {
    if (!organisationId) return null;
    const headers = requestHeaders();
    const query = `organisation_id=${encodeURIComponent(organisationId)}`;
    const [workflowResponse, taskResponse, runResponse, historyResponse, configurationResponse, notificationResponse, templateResponse] =
      await Promise.all([
        fetch(apiUrl(`/api/v1/workflows/definitions?${query}`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/tasks?${query}`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/runs?${query}&limit=50`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/history?${query}&limit=100`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/configuration-history?${query}&limit=100`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/notifications?${query}&limit=50`), { headers }),
        fetch(apiUrl(`/api/v1/workflows/notification-templates?${query}`), { headers }),
      ]);
    if (
      !workflowResponse.ok ||
      !taskResponse.ok ||
      !runResponse.ok ||
      !historyResponse.ok ||
      !configurationResponse.ok ||
      !notificationResponse.ok ||
      !templateResponse.ok
    ) {
      throw new Error("Unable to load workflow data. Check your organisation and workflow roles.");
    }
    const [workflowData, taskData, runData, historyData, configurationData, notificationData, templateData] =
      await Promise.all([
        workflowResponse.json(),
        taskResponse.json(),
        runResponse.json(),
        historyResponse.json(),
        configurationResponse.json(),
        notificationResponse.json(),
        templateResponse.json(),
      ]);
    return {
      workflows: workflowData.workflows || [],
      tasks: taskData.tasks || [],
      runs: runData.runs || [],
      history: historyData.history || [],
      configurationHistory: configurationData.history || [],
      notifications: notificationData.notifications || [],
      templates: templateData.templates || [],
    };
  }, [organisationId, requestHeaders]);

  const refresh = useCallback(async () => {
    const data = await loadWorkflowData();
    if (!data) return;
    setWorkflows(data.workflows);
    setTasks(data.tasks);
    setRuns(data.runs);
    setHistory(data.history);
    setConfigurationHistory(data.configurationHistory);
    setNotifications(data.notifications);
    setTemplates(data.templates);
  }, [loadWorkflowData]);

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    fetch(apiUrl("/api/v1/organisations"), { headers: requestHeaders() })
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load organisations.");
        return response.json();
      })
      .then((payload) => {
        if (!active) return;
        const items = payload.organisations || [];
        setOrganisations(items);
        setOrganisationId((current) => current || items[0]?.id || "");
      })
      .catch((cause: unknown) => {
        if (active) setError(cause instanceof Error ? cause.message : "Workflow setup failed.");
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, requestHeaders]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    let active = true;
    loadWorkflowData()
      .then((data) => {
        if (!active || !data) return;
        setWorkflows(data.workflows);
        setTasks(data.tasks);
        setRuns(data.runs);
        setHistory(data.history);
        setConfigurationHistory(data.configurationHistory);
        setNotifications(data.notifications);
        setTemplates(data.templates);
      })
      .catch((cause: unknown) => {
        if (active) setError(cause instanceof Error ? cause.message : "Workflow refresh failed.");
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, loadWorkflowData]);

  async function createWorkflow(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    setBusy(true);
    setError("");
    setNotice("");
    let conditions: unknown;
    let stages: unknown;
    try {
      conditions = JSON.parse(String(form.get("conditions") || "[]"));
      stages = JSON.parse(String(form.get("stages") || "[]"));
      if (!Array.isArray(conditions) || !Array.isArray(stages)) {
        throw new Error("Conditions and stages must be JSON arrays.");
      }
    } catch (cause: unknown) {
      setBusy(false);
      setError(cause instanceof Error ? cause.message : "Invalid workflow JSON.");
      return;
    }
    const triggerType = String(form.get("trigger_type"));
    const response = await fetch(apiUrl("/api/v1/workflows/definitions"), {
      method: "POST",
      headers: requestHeaders(),
      body: JSON.stringify({
        organisation_id: organisationId,
        name: form.get("name"),
        domain: form.get("domain"),
        trigger: {
          type: triggerType,
          event_type: triggerType === "schedule" ? undefined : form.get("event_type"),
          schedule_interval_seconds:
            triggerType === "schedule" ? Number(form.get("schedule_minutes")) * 60 : undefined,
        },
        conditions,
        stages,
        notification_template_ids: String(form.get("notification_template_ids") || "")
          .split(",")
          .map((id) => id.trim())
          .filter(Boolean),
        enabled: form.get("enabled") === "on",
      }),
    });
    setBusy(false);
    if (!response.ok) {
      setError("Workflow creation failed. Check the event, stages, assignments, and template IDs.");
      return;
    }
    formElement.reset();
    setNotice("Workflow saved. Domain events and schedules are processed by the tenant worker.");
    await refresh();
  }

  async function createTemplate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    setBusy(true);
    setError("");
    const response = await fetch(apiUrl("/api/v1/workflows/notification-templates"), {
      method: "POST",
      headers: requestHeaders(),
      body: JSON.stringify({
        organisation_id: organisationId,
        code: form.get("code"),
        name: form.get("template_name"),
        channel: form.get("channel"),
        recipient: form.get("recipient"),
        subject: form.get("subject"),
        body: form.get("body"),
        credential_reference: form.get("credential_reference"),
      }),
    });
    setBusy(false);
    if (!response.ok) {
      setError("Template creation failed. External channels require a secret-manager reference.");
      return;
    }
    formElement.reset();
    setNotice("Notification template created.");
    await refresh();
  }

  async function actOnTask(task: Task, action: string) {
    setError("");
    setNotice("");
    const response = await fetch(
      apiUrl(
        `/api/v1/workflows/tasks/${encodeURIComponent(task.id)}?organisation_id=${encodeURIComponent(organisationId)}`,
      ),
      {
        method: "POST",
        headers: requestHeaders(),
        body: JSON.stringify({ action }),
      },
    );
    if (!response.ok) {
      setError("Task action failed. Only the assigned user can act on a pending task.");
      return;
    }
    setNotice("Task action recorded.");
    await refresh();
  }

  async function setWorkflowEnabled(workflow: Workflow) {
    setError("");
    const response = await fetch(
      apiUrl(`/api/v1/workflows/definitions/${encodeURIComponent(workflow.id)}/enabled`),
      {
        method: "PATCH",
        headers: requestHeaders(),
        body: JSON.stringify({ organisation_id: organisationId, enabled: !workflow.enabled }),
      },
    );
    if (!response.ok) {
      setError("Workflow status could not be changed. Administrator access is required.");
      return;
    }
    await refresh();
  }

  async function markNotificationRead(notificationId: string) {
    const response = await fetch(
      apiUrl(`/api/v1/workflows/notifications/${encodeURIComponent(notificationId)}/read`),
      {
        method: "POST",
        headers: requestHeaders(),
        body: JSON.stringify({ organisation_id: organisationId }),
      },
    );
    if (!response.ok) {
      setError("Notification could not be marked read.");
      return;
    }
    await refresh();
  }

  if (!auth.authenticated) {
    return <main className="p-8 text-slate-300">Sign in to manage workflows.</main>;
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl space-y-8">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div>
            <p className="text-sm font-semibold uppercase tracking-[0.2em] text-cyan-400">
              Privacy operations
            </p>
            <h1 className="mt-2 text-3xl font-semibold">Workflow automation</h1>
            <p className="mt-2 max-w-3xl text-sm text-slate-400">
              Configure event and scheduled workflows, approval stages, assignments, SLAs, and
              notifications. Workflow completion records decisions; it never executes domain
              operations such as deletion or consent changes.
            </p>
          </div>
          <label className="text-sm text-slate-300">
            Organisation
            <select
              className="mt-1 block min-w-64 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2"
              value={organisationId}
              onChange={(event) => setOrganisationId(event.target.value)}
            >
              {organisations.map((organisation) => (
                <option key={organisation.id} value={organisation.id}>
                  {organisation.display_name || organisation.legal_name || organisation.id}
                </option>
              ))}
            </select>
          </label>
        </header>

        {error && <p role="alert" className="rounded-lg border border-rose-800 bg-rose-950 p-3 text-rose-200">{error}</p>}
        {notice && <p role="status" className="rounded-lg border border-emerald-800 bg-emerald-950 p-3 text-emerald-200">{notice}</p>}

        <section className="grid gap-6 xl:grid-cols-2">
          <form onSubmit={createWorkflow} className="space-y-4 rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">Workflow designer</h2>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="text-sm text-slate-300">
                Name
                <input name="name" required maxLength={160} className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" />
              </label>
              <label className="text-sm text-slate-300">
                Domain
                <select name="domain" defaultValue="incident" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2">
                  {["consent", "deletion", "rights", "incident", "vendor", "audit", "custom"].map((item) => <option key={item}>{item}</option>)}
                </select>
              </label>
              <label className="text-sm text-slate-300">
                Trigger
                <select name="trigger_type" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2">
                  <option value="event">Domain event</option>
                  <option value="manual">Custom event</option>
                  <option value="schedule">Scheduled</option>
                </select>
              </label>
              <label className="text-sm text-slate-300">
                Event type
                <input name="event_type" defaultValue="incident.status_changed" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" />
              </label>
              <label className="text-sm text-slate-300">
                Schedule interval (minutes)
                <input name="schedule_minutes" type="number" min={1} max={525600} defaultValue={60} className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" />
              </label>
              <label className="text-sm text-slate-300">
                Start notification template IDs
                <input name="notification_template_ids" placeholder="UUIDs, comma-separated" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" />
              </label>
            </div>
            <label className="block text-sm text-slate-300">
              Conditions (all must match)
              <textarea name="conditions" defaultValue="[]" rows={3} className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs" />
            </label>
            <label className="block text-sm text-slate-300">
              Ordered stages (JSON)
              <textarea name="stages" required defaultValue={initialStages} rows={10} className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs" />
            </label>
            <label className="flex items-center gap-2 text-sm text-slate-300">
              <input name="enabled" type="checkbox" className="accent-cyan-400" />
              Enable immediately
            </label>
            <button disabled={busy || !organisationId} className="rounded-lg bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50">
              Save workflow
            </button>
            <p className="text-xs text-slate-500">
              Conditions use allowlisted metadata paths. Stage assignments are authenticated subject IDs;
              the first valid event starts the workflow.
            </p>
          </form>

          <form onSubmit={createTemplate} className="space-y-4 rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">Notification template</h2>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="text-sm text-slate-300">Code<input name="code" required placeholder="incident.alert" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
              <label className="text-sm text-slate-300">Name<input name="template_name" required className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
              <label className="text-sm text-slate-300">Channel<select name="channel" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2">{["in_app", "email", "sms", "webhook"].map((item) => <option key={item}>{item}</option>)}</select></label>
              <label className="text-sm text-slate-300">Recipient<input name="recipient" required placeholder="Subject, address, E.164 number, or HTTPS endpoint" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
              <label className="text-sm text-slate-300">Subject<input name="subject" placeholder="Required for email" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
              <label className="text-sm text-slate-300">Secret reference<input name="credential_reference" placeholder="vault://secret/data/tenants/&lt;tenant-id&gt;/organisations/&lt;organisation-id&gt;/workflows/channel" className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
            </div>
            <label className="block text-sm text-slate-300">Body<textarea name="body" required maxLength={4000} rows={4} placeholder="Use {{payload.status}} and other allowlisted metadata fields." className="mt-1 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2" /></label>
            <button disabled={busy || !organisationId} className="rounded-lg border border-cyan-700 px-4 py-2 text-cyan-200 disabled:opacity-50">Create template</button>
            <p className="text-xs text-slate-500">
              Email/SMS require configured HTTPS provider endpoints and Vault credentials.
              Webhooks are signed; raw credentials are never stored in templates.
            </p>
            <div className="text-xs text-slate-400">
              Active templates: {templates.map((template) => `${template.code} (${template.channel})`).join(", ") || "none"}
            </div>
          </form>
        </section>

        <section className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
          <h2 className="mb-4 text-xl font-semibold">Definitions</h2>
          <div className="overflow-x-auto">
            <table className="w-full min-w-[700px] text-left text-sm">
              <thead className="text-slate-400"><tr><th className="pb-2">Workflow</th><th>Domain / trigger</th><th>Stages</th><th>Version</th><th>Status</th></tr></thead>
              <tbody>
                {workflows.map((workflow) => (
                  <tr key={workflow.id} className="border-t border-slate-800">
                    <td className="py-3">{workflow.name}</td>
                    <td>{workflow.domain} / {workflow.trigger.event_type || workflow.trigger.type}</td>
                    <td>{workflow.stages.length}</td>
                    <td>{workflow.version}</td>
                    <td>
                      <button onClick={() => void setWorkflowEnabled(workflow)} className="rounded border border-slate-700 px-2 py-1">
                        {workflow.enabled ? "Enabled" : "Disabled"}
                      </button>
                    </td>
                  </tr>
                ))}
                {workflows.length === 0 && <tr><td className="py-4 text-slate-500" colSpan={5}>No workflows configured.</td></tr>}
              </tbody>
            </table>
          </div>
        </section>

        <section className="grid gap-6 xl:grid-cols-2">
          <div className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="mb-1 text-xl font-semibold">Task inbox</h2>
            <p className="mb-4 text-xs text-slate-500">Showing tasks assigned to your authenticated account.</p>
            <div className="space-y-3">
              {tasks.map((task) => (
                <article key={task.id} className="rounded-xl border border-slate-800 p-4">
                  <div className="flex flex-wrap justify-between gap-2">
                    <strong>{task.stage_name}</strong>
                    <span className="text-xs text-slate-400">{task.status} · due {formatDate(task.due_at)}</span>
                  </div>
                  <p className="mt-1 text-xs text-slate-500">{task.kind} · assigned to {task.assigned_to}</p>
                  {task.status === "pending" && (
                    <div className="mt-3 flex gap-2">
                      {(task.kind === "approval" ? ["approve", "reject"] : ["complete"]).map((action) => (
                        <button key={action} onClick={() => void actOnTask(task, action)} className="rounded border border-cyan-800 px-3 py-1 text-sm text-cyan-200">
                          {action}
                        </button>
                      ))}
                    </div>
                  )}
                </article>
              ))}
              {tasks.length === 0 && <p className="text-sm text-slate-500">No workflow tasks found.</p>}
            </div>
          </div>
          <div className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="mb-4 text-xl font-semibold">In-app notifications</h2>
            <div className="space-y-3">
              {notifications.map((notification) => (
                <article key={notification.id} className="rounded-xl border border-slate-800 p-4">
                  <div className="flex items-start justify-between gap-4">
                    <div><strong>{notification.subject}</strong><p className="mt-1 text-sm text-slate-300">{notification.body}</p><time className="mt-2 block text-xs text-slate-500">{formatDate(notification.created_at)}</time></div>
                    {!notification.read_at && <button onClick={() => void markNotificationRead(notification.id)} className="text-xs text-cyan-300">Mark read</button>}
                  </div>
                </article>
              ))}
              {notifications.length === 0 && <p className="text-sm text-slate-500">Inbox is empty.</p>}
            </div>
          </div>
        </section>

        <section className="grid gap-6 xl:grid-cols-2">
          <div className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="mb-4 text-xl font-semibold">Recent runs</h2>
            <div className="space-y-2 text-sm">
              {runs.map((run) => <div key={run.id} className="flex justify-between gap-3 border-b border-slate-800 py-2"><span>{run.event_type}</span><span className="text-slate-400">{run.status} · {formatDate(run.started_at)}</span></div>)}
              {runs.length === 0 && <p className="text-slate-500">No workflow runs yet.</p>}
            </div>
          </div>
          <div className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="mb-4 text-xl font-semibold">Audit history</h2>
            <div className="max-h-80 space-y-2 overflow-auto text-sm">
              {history.map((entry) => <div key={entry.id} className="border-b border-slate-800 py-2"><strong>{entry.event_type}</strong><span className="ml-2 text-slate-400">{entry.actor_subject} · {formatDate(entry.created_at)}</span></div>)}
              {history.length === 0 && <p className="text-slate-500">No workflow history yet.</p>}
            </div>
          </div>
        </section>

        <section className="rounded-2xl border border-slate-800 bg-slate-900 p-5">
          <h2 className="mb-4 text-xl font-semibold">Configuration audit</h2>
          <div className="max-h-72 space-y-2 overflow-auto text-sm">
            {configurationHistory.map((entry) => (
              <div key={entry.id} className="border-b border-slate-800 py-2">
                <strong>{entry.action} · {entry.resource_type}</strong>
                <span className="ml-2 text-slate-400">{entry.actor_subject} · {formatDate(entry.created_at)}</span>
              </div>
            ))}
            {configurationHistory.length === 0 && <p className="text-slate-500">No configuration changes recorded.</p>}
          </div>
        </section>
      </div>
    </main>
  );
}
