"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = {
  id: string;
  legal_name?: string;
  display_name?: string;
};

type AssistantDocument = {
  id: string;
  title: string;
  source_type: string;
  status: string;
  official_source_url?: string;
  jurisdiction?: string;
  regulation?: string;
  legal_provision?: string;
  effective_date?: string;
  verification_date?: string;
  issuing_authority?: string;
  created_at: string;
};

type AssistantDraft = {
  id: string;
  task: string;
  status: string;
  created_by: string;
  reviewed_by?: string;
  created_at: string;
  answer: Answer;
};

type Citation = {
  id: string;
  title: string;
  source_type: string;
  excerpt: string;
  official: boolean;
  jurisdiction?: string;
  regulation?: string;
  legal_provision?: string;
  official_source_url?: string;
  effective_date?: string;
  verification_date?: string;
  issuing_authority?: string;
};

type Answer = {
  id: string;
  status: string;
  task: string;
  response: string;
  citations: Citation[];
  confidence: string;
  confidence_note: string;
  limitations: string[];
  requires_human_review: boolean;
  execution_performed: boolean;
  model: string;
};

const taskOptions = [
  ["regulatory_research", "Regulatory research"],
  ["legal_document_search", "Legal document search"],
  ["privacy_notice_analysis", "Privacy notice analysis"],
  ["contract_analysis", "Contract analysis"],
  ["pii_classification", "PII classification assistance"],
  ["compliance_gap_analysis", "Compliance gap analysis"],
  ["risk_summary", "Risk summarisation"],
  ["breach_report_assistance", "Breach report assistance"],
  ["audit_preparation", "Audit preparation"],
  ["regulatory_change_summary", "Regulatory change summary"],
  ["inventory_search", "Natural-language inventory search"],
];

const sourceTypes = [
  ["official_legal", "Official legal source"],
  ["privacy_notice", "Privacy notice"],
  ["contract", "Contract"],
  ["assessment", "Assessment"],
  ["incident", "Incident or breach report"],
  ["audit", "Audit material"],
  ["other", "Other"],
];

export default function AssistantPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [documents, setDocuments] = useState<AssistantDocument[]>([]);
  const [drafts, setDrafts] = useState<AssistantDraft[]>([]);
  const [task, setTask] = useState(taskOptions[0][0]);
  const [question, setQuestion] = useState("");
  const [material, setMaterial] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [answer, setAnswer] = useState<Answer>();
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  const canCurate = auth.roles.includes("assistant-curator") || auth.roles.includes("privacy-admin");
  const canReview = auth.roles.includes("assistant-reviewer") || auth.roles.includes("privacy-admin");
  const headers = useCallback(
    () =>
      tenantHeaders(
        auth.getAccessToken(),
        window.localStorage.getItem("privacyos.tenantId") || undefined,
      ),
    [auth],
  );

  const loadDocuments = useCallback(async () => {
    if (!organisationId || (!canCurate && !canReview)) return;
    const response = await fetch(
      apiUrl(`/api/v1/assistant/documents?organisation_id=${encodeURIComponent(organisationId)}`),
      { headers: headers() },
    );
    if (!response.ok) throw new Error("Unable to load assistant source records.");
    const payload = (await response.json()) as { documents: AssistantDocument[] };
    setDocuments(payload.documents || []);
  }, [canCurate, canReview, headers, organisationId]);

  const loadDrafts = useCallback(async () => {
    if (!organisationId || !canReview) return;
    const response = await fetch(
      apiUrl(`/api/v1/assistant/answers?organisation_id=${encodeURIComponent(organisationId)}`),
      { headers: headers() },
    );
    if (!response.ok) throw new Error("Unable to load assistant draft reviews.");
    const payload = (await response.json()) as { drafts: AssistantDraft[] };
    setDrafts(payload.drafts || []);
  }, [canReview, headers, organisationId]);

  useEffect(() => {
    if (!auth.authenticated) return;
    fetch(apiUrl("/api/v1/organisations"), { headers: headers() })
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load organisations.");
        const payload = (await response.json()) as { organisations: Organisation[] };
        const nextOrganisations = payload.organisations || [];
        setOrganisations(nextOrganisations);
        if (nextOrganisations.length) {
          setOrganisationId((current) => current || nextOrganisations[0].id);
        }
      })
      .catch((cause: Error) => setError(cause.message));
  }, [auth.authenticated, headers]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId || (!canCurate && !canReview)) return;
    fetch(
      apiUrl(`/api/v1/assistant/documents?organisation_id=${encodeURIComponent(organisationId)}`),
      { headers: headers() },
    )
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load assistant source records.");
        return (await response.json()) as { documents: AssistantDocument[] };
      })
      .then((payload) => setDocuments(payload.documents || []))
      .catch((cause: Error) => setError(cause.message));
  }, [auth.authenticated, canCurate, canReview, headers, organisationId]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId || !canReview) return;
    fetch(
      apiUrl(`/api/v1/assistant/answers?organisation_id=${encodeURIComponent(organisationId)}`),
      { headers: headers() },
    )
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load assistant draft reviews.");
        return (await response.json()) as { drafts: AssistantDraft[] };
      })
      .then((payload) => setDrafts(payload.drafts || []))
      .catch((cause: Error) => setError(cause.message));
  }, [auth.authenticated, canReview, headers, organisationId]);

  async function ask(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    setNotice("");
    setAnswer(undefined);
    try {
      const response = await fetch(apiUrl("/api/v1/assistant/ask"), {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          organisation_id: organisationId,
          task,
          question,
          material,
          confirm_external_processing: confirmed,
        }),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload.code || "Assistant request failed.");
      setAnswer(payload.answer as Answer);
      if (canReview) await loadDrafts();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Assistant request failed.");
    } finally {
      setBusy(false);
    }
  }

  async function ingest(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    setBusy(true);
    setError("");
    setNotice("");
    const form = new FormData(event.currentTarget);
    const body = {
      organisation_id: organisationId,
      title: String(form.get("title") || ""),
      source_type: String(form.get("source_type") || ""),
      content: String(form.get("content") || ""),
      official_source_url: String(form.get("official_source_url") || ""),
      jurisdiction: String(form.get("jurisdiction") || ""),
      regulation: String(form.get("regulation") || ""),
      legal_provision: String(form.get("legal_provision") || ""),
      effective_date: String(form.get("effective_date") || ""),
      verification_date: String(form.get("verification_date") || ""),
      issuing_authority: String(form.get("issuing_authority") || ""),
      confirm_external_processing: confirmed,
    };
    try {
      const response = await fetch(apiUrl("/api/v1/assistant/documents"), {
        method: "POST",
        headers: headers(),
        body: JSON.stringify(body),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload.code || "Document ingestion failed.");
      setNotice("Source added to the independent human-review queue. It is not available to the assistant until approved.");
      formElement.reset();
      await loadDocuments();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Document ingestion failed.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewDocument(documentId: string, decision: "approve" | "reject") {
    const rationale = window.prompt(`Rationale for ${decision}ing this source:`);
    if (!rationale?.trim()) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const response = await fetch(apiUrl("/api/v1/assistant/documents/review"), {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          organisation_id: organisationId,
          document_id: documentId,
          decision,
          rationale,
        }),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload.code || "Document review failed.");
      setNotice(`Source ${decision}d. ${decision === "approve" ? "It is now available to authorised assistant users." : "It will remain excluded from retrieval."}`);
      await loadDocuments();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Document review failed.");
    } finally {
      setBusy(false);
    }
  }

  async function reviewDraft(draftId: string, decision: "accept_advisory" | "reject") {
    const rationale = window.prompt(
      decision === "accept_advisory"
        ? "Rationale for accepting this as an advisory draft (not legal approval):"
        : "Rationale for rejecting this draft:",
    );
    if (!rationale?.trim()) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const response = await fetch(apiUrl("/api/v1/assistant/answers/review"), {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          organisation_id: organisationId,
          draft_id: draftId,
          decision,
          rationale,
        }),
      });
      const payload = await response.json();
      if (!response.ok) throw new Error(payload.code || "Draft review failed.");
      setNotice(
        decision === "accept_advisory"
          ? "Advisory-use review recorded. This does not approve any legal decision or execute an operation."
          : "Draft rejected. No operation was executed.",
      );
      await loadDrafts();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Draft review failed.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-8 text-slate-100">
      <div className="mx-auto max-w-6xl space-y-8">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm font-semibold uppercase tracking-[0.2em] text-cyan-300">
              Privacy intelligence
            </p>
            <h1 className="mt-2 text-3xl font-semibold">AI assistant</h1>
            <p className="mt-2 max-w-3xl text-sm text-slate-400">
              Permission-aware research and analysis over independently reviewed sources. The
              assistant is advisory only and cannot approve legal decisions or execute operations.
            </p>
          </div>
          <TenantSwitcher />
        </header>

        {error && <p role="alert" className="rounded-lg border border-rose-800 bg-rose-950/50 p-3 text-rose-200">{error}</p>}
        {notice && <p role="status" className="rounded-lg border border-emerald-800 bg-emerald-950/40 p-3 text-emerald-200">{notice}</p>}

        <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-6">
          <form onSubmit={ask} className="space-y-5">
            <div className="grid gap-4 md:grid-cols-2">
              <label className="space-y-2 text-sm text-slate-300">
                <span>Organisation</span>
                <select
                  required
                  value={organisationId}
                  onChange={(event) => setOrganisationId(event.target.value)}
                  className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                >
                  <option value="">Select an organisation</option>
                  {organisations.map((organisation) => (
                    <option key={organisation.id} value={organisation.id}>
                      {organisation.display_name || organisation.legal_name || organisation.id}
                    </option>
                  ))}
                </select>
              </label>
              <label className="space-y-2 text-sm text-slate-300">
                <span>Analysis task</span>
                <select
                  value={task}
                  onChange={(event) => setTask(event.target.value)}
                  className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-white"
                >
                  {taskOptions.map(([value, label]) => (
                    <option value={value} key={value}>{label}</option>
                  ))}
                </select>
              </label>
            </div>
            <label className="block space-y-2 text-sm text-slate-300">
              <span>Question</span>
              <textarea
                required
                value={question}
                onChange={(event) => setQuestion(event.target.value)}
                maxLength={8000}
                rows={4}
                placeholder="Ask a privacy, compliance, or data-inventory question."
                className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </label>
            <label className="block space-y-2 text-sm text-slate-300">
              <span>Optional text to analyse</span>
              <textarea
                value={material}
                onChange={(event) => setMaterial(event.target.value)}
                maxLength={30000}
                rows={5}
                placeholder="Paste a notice, contract clause, breach summary, or other text. Avoid unnecessary personal data."
                className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2 text-white"
              />
            </label>
            <label className="flex items-start gap-3 text-sm text-amber-100">
              <input
                type="checkbox"
                checked={confirmed}
                onChange={(event) => setConfirmed(event.target.checked)}
                className="mt-1 accent-cyan-400"
              />
              <span>
                I confirm that this question, supplied or ingested text, and permission-matched source
                excerpts may be sent to the organisation&apos;s configured AI and embedding provider for
                this request. Do not include data that is not authorised for that provider.
              </span>
            </label>
            <button
              type="submit"
              disabled={busy || !organisationId || !confirmed || !question.trim()}
              className="rounded-md bg-cyan-500 px-5 py-2.5 font-semibold text-slate-950 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {busy ? "Working…" : "Ask assistant"}
            </button>
          </form>
        </section>

        {answer && (
          <section aria-live="polite" className="space-y-5 rounded-xl border border-cyan-900 bg-slate-900/70 p-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <h2 className="text-xl font-semibold">Assistant response</h2>
              <span className="rounded-full border border-amber-700 px-3 py-1 text-xs font-semibold uppercase text-amber-200">
                {answer.status.replace(/_/g, " ")} · human review required
              </span>
            </div>
            <p className="whitespace-pre-wrap leading-7 text-slate-200">{answer.response}</p>
            <p className="text-xs text-slate-400">
              Model confidence: {answer.confidence} — {answer.confidence_note} Model: {answer.model}.
              No approval or operation was performed.
            </p>
            {answer.limitations.length > 0 && (
              <div>
                <h3 className="font-semibold text-slate-200">Limitations</h3>
                <ul className="mt-2 list-disc space-y-1 pl-5 text-sm text-slate-400">
                  {answer.limitations.map((limitation, index) => <li key={`${index}-${limitation}`}>{limitation}</li>)}
                </ul>
              </div>
            )}
            <div className="space-y-3">
              <h3 className="font-semibold text-slate-200">Retrieved citations</h3>
              {answer.citations.length === 0 && <p className="text-sm text-slate-400">No source was cited.</p>}
              {answer.citations.map((citation) => (
                <article key={citation.id} className="rounded-lg border border-slate-800 bg-slate-950/70 p-4">
                  <div className="flex flex-wrap items-center gap-2">
                    <h4 className="font-medium">{citation.title}</h4>
                    <span className="rounded bg-slate-800 px-2 py-1 text-xs">{citation.source_type}</span>
                    {citation.official && <span className="rounded bg-emerald-950 px-2 py-1 text-xs text-emerald-200">Approved official source</span>}
                  </div>
                  {citation.official && (
                    <dl className="mt-3 grid gap-2 text-sm text-slate-300 md:grid-cols-2">
                      <div><dt className="text-slate-500">Jurisdiction</dt><dd>{citation.jurisdiction}</dd></div>
                      <div><dt className="text-slate-500">Regulation</dt><dd>{citation.regulation}</dd></div>
                      <div><dt className="text-slate-500">Provision</dt><dd>{citation.legal_provision}</dd></div>
                      <div><dt className="text-slate-500">Issuing authority</dt><dd>{citation.issuing_authority}</dd></div>
                      <div><dt className="text-slate-500">Effective date</dt><dd>{citation.effective_date}</dd></div>
                      <div><dt className="text-slate-500">Verified</dt><dd>{citation.verification_date}</dd></div>
                    </dl>
                  )}
                  {citation.official_source_url && (
                    <a className="mt-3 inline-block text-sm text-cyan-300 underline" href={citation.official_source_url} target="_blank" rel="noreferrer">
                      Open official source
                    </a>
                  )}
                  <p className="mt-3 whitespace-pre-wrap text-sm text-slate-400">{citation.excerpt}</p>
                </article>
              ))}
            </div>
          </section>
        )}

        {(canCurate || canReview) && (
          <section className="grid gap-6 lg:grid-cols-[1fr_1.2fr]">
            {canCurate && (
              <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-6">
                <h2 className="text-xl font-semibold">Ingest knowledge source</h2>
                <p className="mt-2 text-sm text-slate-400">
                  Content is encrypted at rest and excluded from retrieval until an independent reviewer approves it.
                </p>
                <form onSubmit={ingest} className="mt-5 space-y-4">
                  <label className="block space-y-2 text-sm">
                    <span>Title</span>
                    <input required name="title" maxLength={240} className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" />
                  </label>
                  <label className="block space-y-2 text-sm">
                    <span>Source type</span>
                    <select name="source_type" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2">
                      {sourceTypes.map(([value, label]) => <option value={value} key={value}>{label}</option>)}
                    </select>
                  </label>
                  <div className="grid gap-3 sm:grid-cols-2">
                    <label className="space-y-2 text-sm"><span>Jurisdiction</span><input name="jurisdiction" placeholder="IN, DE, EU" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                    <label className="space-y-2 text-sm"><span>Issuing authority</span><input name="issuing_authority" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                    <label className="space-y-2 text-sm"><span>Regulation</span><input name="regulation" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                    <label className="space-y-2 text-sm"><span>Provision</span><input name="legal_provision" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                    <label className="space-y-2 text-sm"><span>Effective date</span><input type="date" name="effective_date" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                    <label className="space-y-2 text-sm"><span>Verification date</span><input type="date" name="verification_date" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" /></label>
                  </div>
                  <label className="block space-y-2 text-sm">
                    <span>Official source URL (required for official legal sources)</span>
                    <input type="url" name="official_source_url" className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" />
                  </label>
                  <label className="block space-y-2 text-sm">
                    <span>Document text (up to 60,000 characters)</span>
                    <textarea required name="content" maxLength={60000} rows={8} className="w-full rounded-md border border-slate-700 bg-slate-950 px-3 py-2" />
                  </label>
                  <button disabled={busy || !confirmed} className="rounded-md border border-cyan-700 px-4 py-2 text-cyan-200 disabled:opacity-50">
                    Add for review
                  </button>
                </form>
              </div>
            )}
            <div className="rounded-xl border border-slate-800 bg-slate-900/70 p-6">
              <h2 className="text-xl font-semibold">Source review queue</h2>
              <p className="mt-2 text-sm text-slate-400">Only approved and permission-matched sources can be retrieved.</p>
              <div className="mt-4 space-y-3">
                {documents.length === 0 && <p className="text-sm text-slate-500">No source records for this organisation.</p>}
                {documents.map((document) => (
                  <article key={document.id} className="rounded-lg border border-slate-800 bg-slate-950/70 p-4">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                      <div>
                        <h3 className="font-medium">{document.title}</h3>
                        <p className="mt-1 text-xs text-slate-400">{document.source_type} · {document.status}</p>
                        {document.source_type === "official_legal" && (
                          <p className="mt-2 text-xs text-slate-500">
                            {document.jurisdiction} · {document.regulation} · {document.legal_provision}
                          </p>
                        )}
                      </div>
                      {canReview && document.status === "pending_review" && (
                        <div className="flex gap-2">
                          <button disabled={busy} onClick={() => reviewDocument(document.id, "approve")} className="rounded border border-emerald-800 px-3 py-1 text-xs text-emerald-200 disabled:opacity-50">Approve</button>
                          <button disabled={busy} onClick={() => reviewDocument(document.id, "reject")} className="rounded border border-rose-800 px-3 py-1 text-xs text-rose-200 disabled:opacity-50">Reject</button>
                        </div>
                      )}
                    </div>
                  </article>
                ))}
              </div>
            </div>
          </section>
        )}

        {canReview && (
          <section className="rounded-xl border border-slate-800 bg-slate-900/70 p-6">
            <h2 className="text-xl font-semibold">Human review of assistant drafts</h2>
            <p className="mt-2 text-sm text-slate-400">
              Accepting a draft records its advisory-use review only. It never approves a legal position or executes a workflow.
            </p>
            <div className="mt-4 space-y-4">
              {drafts.length === 0 && <p className="text-sm text-slate-500">No assistant drafts have been generated for this organisation.</p>}
              {drafts.map((draft) => (
                <article key={draft.id} className="rounded-lg border border-slate-800 bg-slate-950/70 p-4">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div>
                      <h3 className="font-medium">{draft.answer.task.replace(/_/g, " ")}</h3>
                      <p className="mt-1 text-xs text-slate-400">
                        {draft.status.replace(/_/g, " ")} · created by {draft.created_by}
                      </p>
                    </div>
                    {draft.status === "pending_review" && (
                      <div className="flex flex-wrap gap-2">
                        <button disabled={busy} onClick={() => reviewDraft(draft.id, "accept_advisory")} className="rounded border border-emerald-800 px-3 py-1 text-xs text-emerald-200 disabled:opacity-50">Accept as advisory</button>
                        <button disabled={busy} onClick={() => reviewDraft(draft.id, "reject")} className="rounded border border-rose-800 px-3 py-1 text-xs text-rose-200 disabled:opacity-50">Reject</button>
                      </div>
                    )}
                  </div>
                  <p className="mt-3 whitespace-pre-wrap text-sm text-slate-300">{draft.answer.response}</p>
                  <div className="mt-3 space-y-2">
                    {draft.answer.citations.map((citation) => (
                      <p key={citation.id} className="text-xs text-slate-400">
                        {citation.title}
                        {citation.official && ` · ${citation.jurisdiction} · ${citation.regulation} · ${citation.legal_provision} · verified ${citation.verification_date}`}
                      </p>
                    ))}
                  </div>
                </article>
              ))}
            </div>
          </section>
        )}

        <aside className="rounded-lg border border-amber-900/70 bg-amber-950/30 p-4 text-sm text-amber-100">
          Legal outputs are advisory drafts, not legal advice or verified legal determinations. Legal responses
          require an approved official citation with jurisdiction, regulation, provision, source URL, effective date,
          and verification date. Review each result with a qualified human before relying on it.
        </aside>
      </div>
    </main>
  );
}
