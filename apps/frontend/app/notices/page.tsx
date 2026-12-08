"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; display_name?: string; legal_name?: string };
type Purpose = {
  id: string;
  purpose_code: string;
  purpose_name: string;
  processing_authority: string;
};
type Activity = {
  id: string;
  name: string;
  processing_purpose?: string;
  legal_basis?: string;
};
type Notice = {
  id: string;
  notice_code: string;
  version: number;
  title: string;
  content: string;
  notice_url?: string;
  template_id?: string;
  language_code: string;
  jurisdiction_codes: string[];
  purpose_ids: string[];
  processing_activity_asset_ids: string[];
  locales: string[];
  review_status: string;
  status: string;
  content_hash: string;
  published_at?: string;
};
type Template = {
  id: string;
  jurisdiction_code: string;
  language_code: string;
  template_code: string;
  version: number;
  template_name: string;
  content: string;
  source_url: string;
  review_status: string;
};
type Notification = {
  id: string;
  notice_id: string;
  notice_code: string;
  version: number;
  title: string;
  status: string;
};
type Review = {
  decision: string;
  reviewer_subject: string;
  comments?: string;
  created_at: string;
};
type Acknowledgement = {
  subject_ref: string;
  language_code: string;
  source_application: string;
  acknowledgement_channel: string;
  acknowledged_at: string;
};

const textFields =
  "field rounded border border-slate-700 bg-slate-950 p-2 text-slate-100";

export default function PrivacyNoticesPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [tenantId, setTenantId] = useState("");
  const [notices, setNotices] = useState<Notice[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [purposes, setPurposes] = useState<Purpose[]>([]);
  const [activities, setActivities] = useState<Activity[]>([]);
  const [notifications, setNotifications] = useState<Notification[]>([]);
  const [selectedNotice, setSelectedNotice] = useState<Notice | null>(null);
  const [history, setHistory] = useState<Review[]>([]);
  const [translations, setTranslations] = useState<Record<string, string[]>>(
    {},
  );
  const [acknowledgements, setAcknowledgements] = useState<Acknowledgement[]>(
    [],
  );
  const [editingNotice, setEditingNotice] = useState<Notice | null>(null);
  const [suggestedContent, setSuggestedContent] = useState("");
  const [noticeMessage, setNoticeMessage] = useState("");
  const [error, setError] = useState("");

  const headers = useCallback(() => {
    const activeTenant =
      window.localStorage.getItem("privacyos.tenantId") || "";
    return tenantHeaders(auth.getAccessToken(), activeTenant || undefined);
  }, [auth]);

  const query = useCallback(
    (extra: Record<string, string> = {}) =>
      new URLSearchParams({
        organisation_id: organisationId,
        ...extra,
      }).toString(),
    [organisationId],
  );

  const refresh = useCallback(async () => {
    if (!organisationId) return;
    const requestHeaders = headers();
    const paths = [
      `/api/v1/privacy/notices?${query()}`,
      `/api/v1/privacy/notice-templates?${query()}`,
      `/api/v1/privacy/purposes?${query()}`,
      `/api/v1/inventory/assets?${query()}`,
      `/api/v1/privacy/notices/notifications?${query()}`,
    ];
    const responses = await Promise.all(
      paths.map((path) => fetch(apiUrl(path), { headers: requestHeaders })),
    );
    if (responses.some((response) => !response.ok)) {
      throw new Error("Unable to load notice management data.");
    }
    const [
      noticeData,
      templateData,
      purposeData,
      activityData,
      notificationData,
    ] = await Promise.all(responses.map((response) => response.json()));
    setNotices(noticeData.notices || []);
    setTemplates(templateData.templates || []);
    setPurposes(purposeData.purposes || []);
    setActivities(activityData.assets || []);
    setNotifications(notificationData.notifications || []);
  }, [headers, organisationId, query]);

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
          cause instanceof Error ? cause.message : "Notice setup failed.",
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
              : "Notice data failed to load.",
          );
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, refresh]);

  async function saveNotice(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setNoticeMessage("");
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const body = {
      organisation_id: organisationId,
      notice_code: String(form.get("notice_code") || ""),
      version: Number(form.get("version") || 1),
      title: String(form.get("title") || ""),
      notice_url: String(form.get("notice_url") || ""),
      content: String(form.get("content") || ""),
      language_code: String(form.get("language_code") || "en"),
      jurisdiction_codes: String(form.get("jurisdiction_codes") || "")
        .split(",")
        .map((code) => code.trim().toUpperCase())
        .filter(Boolean),
      template_id: String(form.get("template_id") || ""),
      purpose_ids: form.getAll("purpose_ids").map(String),
      processing_activity_asset_ids: form
        .getAll("activity_asset_ids")
        .map(String),
    };
    const path = editingNotice
      ? `/api/v1/privacy/notices/${editingNotice.id}`
      : "/api/v1/privacy/notices";
    const response = await fetch(apiUrl(path), {
      method: editingNotice ? "PUT" : "POST",
      headers: headers(),
      body: JSON.stringify(body),
    });
    if (!response.ok) {
      setError(
        "Notice save failed. Check the draft, template, purpose and activity links.",
      );
      return;
    }
    setNoticeMessage(
      editingNotice ? "Notice draft updated." : "Notice draft created.",
    );
    setEditingNotice(null);
    setSuggestedContent("");
    formElement.reset();
    await refresh();
  }

  async function createTemplate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const response = await fetch(apiUrl("/api/v1/privacy/notice-templates"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({
        organisation_id: organisationId,
        jurisdiction_code: String(
          form.get("jurisdiction_code") || "",
        ).toUpperCase(),
        language_code: form.get("language_code"),
        template_code: form.get("template_code"),
        version: Number(form.get("version")),
        template_name: form.get("template_name"),
        content: form.get("content"),
        source_url: form.get("source_url"),
      }),
    });
    if (!response.ok) {
      setError("Template draft could not be saved.");
      return;
    }
    formElement.reset();
    setNoticeMessage("Jurisdiction-specific template saved as a draft.");
    await refresh();
  }

  async function reviewTemplate(id: string, approved: boolean) {
    const response = await fetch(
      apiUrl("/api/v1/privacy/notice-templates/review"),
      {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ id, approved }),
      },
    );
    if (!response.ok) {
      setError(
        "Template review failed. Approval requires an HTTPS source and a different reviewer.",
      );
      return;
    }
    await refresh();
  }

  async function reviewNotice(
    id: string,
    decision: "submit" | "approve" | "reject",
  ) {
    const response = await fetch(apiUrl("/api/v1/privacy/notices/review"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({ id, decision }),
    });
    if (!response.ok) {
      setError(
        "Notice review failed. Approval requires a separate reviewer and submission first.",
      );
      return;
    }
    await refresh();
  }

  async function publishNotice(notice: Notice) {
    const response = await fetch(apiUrl("/api/v1/privacy/notices/publish"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({ id: notice.id }),
    });
    if (!response.ok) {
      setError("Publishing requires an approved notice.");
      return;
    }
    setNoticeMessage(
      "Notice published. Public link and member notifications are active.",
    );
    await refresh();
  }

  async function saveTranslation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selectedNotice) return;
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const response = await fetch(
      apiUrl(
        `/api/v1/privacy/notices/translations?${query({ notice_id: selectedNotice.id })}`,
      ),
      {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          language_code: form.get("translation_language"),
          title: form.get("translation_title"),
          content: form.get("translation_content"),
        }),
      },
    );
    if (!response.ok) {
      setError(
        "Translation save failed. Translations lock when review starts.",
      );
      return;
    }
    formElement.reset();
    setNoticeMessage(
      "Translation saved. It will be reviewed with this notice version.",
    );
    await refresh();
  }

  async function loadHistory(notice: Notice) {
    setSelectedNotice(notice);
    const response = await fetch(
      apiUrl(
        `/api/v1/privacy/notices/history?${query({ notice_id: notice.id })}`,
      ),
      { headers: headers() },
    );
    if (!response.ok) {
      setError("Notice history could not be loaded.");
      return;
    }
    const payload = await response.json();
    setHistory(payload.history || []);
    const translationResponse = await fetch(
      apiUrl(
        `/api/v1/privacy/notices/translations?${query({ notice_id: notice.id })}`,
      ),
      { headers: headers() },
    );
    if (translationResponse.ok) {
      const translationsPayload = await translationResponse.json();
      setTranslations((current) => ({
        ...current,
        [notice.id]: (translationsPayload.translations || []).map(
          (item: { language_code: string }) => item.language_code,
        ),
      }));
    }
    const acknowledgementResponse = await fetch(
      apiUrl(
        `/api/v1/privacy/notices/acknowledgements?${query({ notice_id: notice.id })}`,
      ),
      { headers: headers() },
    );
    if (acknowledgementResponse.ok) {
      const acknowledgementData = await acknowledgementResponse.json();
      setAcknowledgements(acknowledgementData.acknowledgements || []);
    }
  }

  async function markNotificationRead(notificationId: string) {
    const response = await fetch(
      apiUrl("/api/v1/privacy/notices/notifications/ack"),
      {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({
          organisation_id: organisationId,
          notification_id: notificationId,
        }),
      },
    );
    if (!response.ok) {
      setError("Unable to mark the notice notification as read.");
      return;
    }
    await refresh();
  }

  async function generateAIDraft(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    const form = new FormData(event.currentTarget);
    const response = await fetch(apiUrl("/api/v1/privacy/notices/ai-draft"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({
        organisation_id: organisationId,
        notice_code: form.get("ai_notice_code"),
        title: form.get("ai_title"),
        language_code: form.get("ai_language"),
        jurisdiction_codes: String(form.get("ai_jurisdictions") || "")
          .split(",")
          .map((code) => code.trim().toUpperCase())
          .filter(Boolean),
        purpose_codes: form.getAll("ai_purpose_codes").map(String),
        processing_activity_asset_ids: [],
        known_facts: form.get("known_facts"),
      }),
    });
    if (!response.ok) {
      setError(
        "AI drafting is unavailable or failed. Configure an approved provider; no notice was saved.",
      );
      return;
    }
    const payload = await response.json();
    setSuggestedContent(payload.draft.content);
    setNoticeMessage(
      "AI suggestion received. It remains unsaved and requires legal review.",
    );
  }

  function publicPageURL(notice: Notice, locale = notice.language_code) {
    return `${window.location.origin}/public-notice/${tenantId}/${notice.id}/${locale}`;
  }

  const isAdmin = auth.roles.includes("privacy-admin");

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm uppercase tracking-widest text-cyan-400">
              Privacy operations
            </p>
            <h1 className="mt-2 text-3xl font-semibold">
              Privacy notice management
            </h1>
          </div>
          <TenantSwitcher />
        </header>

        <section className="mt-6">
          <label className="text-sm text-slate-300">
            Organisation
            <select
              className="ml-3 rounded border border-slate-700 bg-slate-900 p-2"
              value={organisationId}
              onChange={(event) => {
                setOrganisationId(event.target.value);
                setSelectedNotice(null);
                setEditingNotice(null);
              }}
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
        </section>

        {error && (
          <p
            role="alert"
            className="mt-4 rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}
        {noticeMessage && (
          <p className="mt-4 text-emerald-300">{noticeMessage}</p>
        )}

        <section className="mt-8 grid gap-6 lg:grid-cols-2">
          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              {editingNotice ? "Edit notice draft" : "Build a notice version"}
            </h2>
            <p className="mt-2 text-sm text-slate-400">
              Link purposes and inventory processing activities. The legal basis
              is sourced from the linked purpose; review is required before
              publication.
            </p>
            {isAdmin && (
              <form
                key={`${editingNotice?.id || "new"}:${suggestedContent}`}
                onSubmit={saveNotice}
                className="mt-4 grid gap-3"
              >
                <div className="grid gap-3 sm:grid-cols-2">
                  <input
                    required
                    name="notice_code"
                    defaultValue={editingNotice?.notice_code}
                    readOnly={!!editingNotice}
                    placeholder="Notice code"
                    className={textFields}
                  />
                  <input
                    required
                    name="version"
                    type="number"
                    min="1"
                    defaultValue={editingNotice?.version || 1}
                    readOnly={!!editingNotice}
                    placeholder="Version"
                    className={textFields}
                  />
                  <input
                    required
                    name="title"
                    defaultValue={editingNotice?.title}
                    placeholder="Notice title"
                    className={textFields}
                  />
                  <select
                    name="language_code"
                    defaultValue={editingNotice?.language_code || "en"}
                    className={textFields}
                  >
                    <option value="en">English (en)</option>
                    <option value="hi">Hindi (hi)</option>
                    <option value="fr">French (fr)</option>
                    <option value="de">German (de)</option>
                    <option value="pt-BR">Portuguese (pt-BR)</option>
                    <option value="ja">Japanese (ja)</option>
                  </select>
                  <input
                    name="jurisdiction_codes"
                    defaultValue={editingNotice?.jurisdiction_codes.join(", ")}
                    placeholder="Jurisdictions (IN, GB)"
                    className={textFields}
                  />
                  <input
                    name="notice_url"
                    type="url"
                    defaultValue={editingNotice?.notice_url}
                    placeholder="Optional HTTPS notice source URL"
                    className={textFields}
                  />
                </div>
                <select
                  name="template_id"
                  defaultValue={editingNotice?.template_id || ""}
                  className={textFields}
                >
                  <option value="">No template</option>
                  {templates
                    .filter((template) => template.review_status === "approved")
                    .map((template) => (
                      <option key={template.id} value={template.id}>
                        {template.jurisdiction_code} · {template.language_code}{" "}
                        · {template.template_name} v{template.version}
                      </option>
                    ))}
                </select>
                <label className="text-sm text-slate-300">
                  Processing purposes and legal bases
                  <select
                    multiple
                    name="purpose_ids"
                    defaultValue={editingNotice?.purpose_ids || []}
                    className={`${textFields} mt-1 min-h-24 w-full`}
                  >
                    {purposes.map((purpose) => (
                      <option key={purpose.id} value={purpose.id}>
                        {purpose.purpose_name} · {purpose.processing_authority}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="text-sm text-slate-300">
                  Processing activity records (inventory assets)
                  <select
                    multiple
                    name="activity_asset_ids"
                    defaultValue={
                      editingNotice?.processing_activity_asset_ids || []
                    }
                    className={`${textFields} mt-1 min-h-24 w-full`}
                  >
                    {activities.map((activity) => (
                      <option key={activity.id} value={activity.id}>
                        {activity.name} ·{" "}
                        {activity.processing_purpose || "purpose not entered"} ·{" "}
                        {activity.legal_basis || "basis not entered"}
                      </option>
                    ))}
                  </select>
                </label>
                <textarea
                  name="content"
                  maxLength={65536}
                  defaultValue={editingNotice?.content || suggestedContent}
                  placeholder="Notice content (max 64 KB; an approved template can supply the initial text)"
                  className={`${textFields} min-h-40`}
                />
                <div className="flex flex-wrap gap-3">
                  <button className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950">
                    {editingNotice
                      ? "Save draft changes"
                      : "Create notice draft"}
                  </button>
                  {editingNotice && (
                    <button
                      type="button"
                      className="rounded border border-slate-700 px-4 py-2"
                      onClick={() => setEditingNotice(null)}
                    >
                      Cancel edit
                    </button>
                  )}
                </div>
              </form>
            )}
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Jurisdiction-specific template builder
            </h2>
            <p className="mt-2 text-sm text-slate-400">
              Templates are customer-managed, versioned by language and
              jurisdiction, and must be approved against a source before use.
            </p>
            {isAdmin && (
              <form
                onSubmit={createTemplate}
                className="mt-4 grid gap-3 sm:grid-cols-2"
              >
                <input
                  required
                  name="jurisdiction_code"
                  maxLength={2}
                  placeholder="Jurisdiction (IN)"
                  className={textFields}
                />
                <input
                  required
                  name="language_code"
                  defaultValue="en"
                  placeholder="Language (en, pt-BR)"
                  className={textFields}
                />
                <input
                  required
                  name="template_code"
                  placeholder="Template code"
                  className={textFields}
                />
                <input
                  required
                  name="version"
                  type="number"
                  min="1"
                  defaultValue="1"
                  placeholder="Version"
                  className={textFields}
                />
                <input
                  required
                  name="template_name"
                  placeholder="Template name"
                  className={textFields}
                />
                <input
                  required
                  name="source_url"
                  type="url"
                  placeholder="HTTPS official source"
                  className={textFields}
                />
                <textarea
                  required
                  name="content"
                  maxLength={65536}
                  placeholder="Template content and placeholders"
                  className={`${textFields} min-h-32 sm:col-span-2`}
                />
                <button className="rounded border border-cyan-700 px-4 py-2 text-cyan-300 sm:col-span-2">
                  Save template draft
                </button>
              </form>
            )}
            <ul className="mt-4 space-y-3 text-sm">
              {templates.map((template) => (
                <li
                  key={template.id}
                  className="border-t border-slate-800 pt-3"
                >
                  <div className="flex flex-wrap justify-between gap-2">
                    <span>
                      {template.jurisdiction_code} · {template.language_code} ·{" "}
                      {template.template_name} v{template.version} ·{" "}
                      {template.review_status}
                    </span>
                    {isAdmin && template.review_status !== "approved" && (
                      <button
                        className="text-cyan-300 underline"
                        onClick={() => reviewTemplate(template.id, true)}
                      >
                        Approve
                      </button>
                    )}
                  </div>
                  {template.source_url && (
                    <a
                      className="text-cyan-400 underline"
                      href={template.source_url}
                      target="_blank"
                      rel="noreferrer"
                    >
                      Source
                    </a>
                  )}
                </li>
              ))}
            </ul>
          </article>

          {isAdmin && (
            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <h2 className="text-xl font-semibold">AI-assisted draft</h2>
              <p className="mt-2 text-sm text-amber-300">
                The configured provider receives only the fields entered here.
                Do not include personal data. AI output is unsaved, unverified,
                and cannot be published without independent human review.
              </p>
              <form onSubmit={generateAIDraft} className="mt-4 grid gap-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <input
                    required
                    name="ai_notice_code"
                    placeholder="Notice code"
                    className={textFields}
                  />
                  <input
                    required
                    name="ai_title"
                    placeholder="Notice title"
                    className={textFields}
                  />
                  <input
                    required
                    name="ai_language"
                    defaultValue="en"
                    placeholder="Language"
                    className={textFields}
                  />
                  <input
                    required
                    name="ai_jurisdictions"
                    placeholder="Jurisdictions (IN, GB)"
                    className={textFields}
                  />
                </div>
                <label className="text-sm text-slate-300">
                  Purpose codes for context
                  <select
                    multiple
                    name="ai_purpose_codes"
                    className={`${textFields} mt-1 min-h-20 w-full`}
                  >
                    {purposes.map((purpose) => (
                      <option key={purpose.id} value={purpose.purpose_code}>
                        {purpose.purpose_name} · {purpose.processing_authority}
                      </option>
                    ))}
                  </select>
                </label>
                <textarea
                  required
                  name="known_facts"
                  maxLength={8000}
                  placeholder="Verified processing facts only. Never include subject-level personal data."
                  className={`${textFields} min-h-24`}
                />
                <button className="rounded border border-amber-700 px-4 py-2 text-amber-200">
                  Generate suggestion
                </button>
              </form>
              {suggestedContent && (
                <div className="mt-4">
                  <label className="text-sm text-slate-300">
                    Unapproved suggestion
                  </label>
                  <textarea
                    readOnly
                    value={suggestedContent}
                    className={`${textFields} mt-1 min-h-40 w-full`}
                  />
                  <p className="mt-2 text-xs text-slate-400">
                    Suggested text is available in the notice content editor
                    above for human editing.
                  </p>
                </div>
              )}
            </article>
          )}

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Notice versions and approval history
            </h2>
            <ul className="mt-4 space-y-4">
              {notices.map((notice) => (
                <li key={notice.id} className="border-t border-slate-800 pt-3">
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div>
                      <strong>{notice.title}</strong> · v{notice.version} ·{" "}
                      {notice.status}
                      <p className="text-sm text-slate-400">
                        {notice.notice_code} · {notice.language_code} · review:{" "}
                        {notice.review_status} · SHA-256{" "}
                        {notice.content_hash.slice(0, 12)}
                      </p>
                      <p className="text-xs text-slate-500">
                        {notice.purpose_ids.length} purpose/legal-basis links ·{" "}
                        {notice.processing_activity_asset_ids.length} activity
                        links · locales: {notice.locales.join(", ")}
                      </p>
                    </div>
                    <div className="flex flex-wrap gap-3 text-sm">
                      {isAdmin &&
                        notice.status === "draft" &&
                        ["draft", "rejected"].includes(
                          notice.review_status,
                        ) && (
                          <>
                            <button
                              className="text-cyan-300 underline"
                              onClick={() => setEditingNotice(notice)}
                            >
                              Edit
                            </button>
                            <button
                              className="text-cyan-300 underline"
                              onClick={() => reviewNotice(notice.id, "submit")}
                            >
                              Submit for review
                            </button>
                          </>
                        )}
                      {isAdmin &&
                        notice.status === "draft" &&
                        notice.review_status === "submitted" && (
                          <>
                            <button
                              className="text-emerald-300 underline"
                              onClick={() => reviewNotice(notice.id, "approve")}
                            >
                              Approve
                            </button>
                            <button
                              className="text-rose-300 underline"
                              onClick={() => reviewNotice(notice.id, "reject")}
                            >
                              Reject
                            </button>
                          </>
                        )}
                      {isAdmin &&
                        notice.status === "draft" &&
                        notice.review_status === "approved" && (
                          <button
                            className="text-cyan-300 underline"
                            onClick={() => publishNotice(notice)}
                          >
                            Publish
                          </button>
                        )}
                      {notice.status === "published" &&
                        (notice.locales.length
                          ? notice.locales
                          : [notice.language_code]
                        ).map((locale) => (
                          <a
                            key={locale}
                            className="text-cyan-300 underline"
                            href={publicPageURL(notice, locale)}
                            target="_blank"
                            rel="noreferrer"
                          >
                            Public {locale}
                          </a>
                        ))}
                      {isAdmin && (
                        <button
                          className="text-cyan-300 underline"
                          onClick={() => loadHistory(notice)}
                        >
                          History
                        </button>
                      )}
                    </div>
                  </div>
                  {selectedNotice?.id === notice.id && (
                    <div className="mt-3 rounded border border-slate-700 p-3">
                      <p className="text-xs text-slate-400">Review history</p>
                      <ul className="mt-2 space-y-1 text-xs">
                        {history.map((item, index) => (
                          <li key={`${item.created_at}-${index}`}>
                            {item.decision} · {item.reviewer_subject} ·{" "}
                            {new Date(item.created_at).toLocaleString()}{" "}
                            {item.comments}
                          </li>
                        ))}
                      </ul>
                      <p className="mt-2 text-xs text-slate-400">
                        Saved translations:{" "}
                        {(translations[notice.id] || []).join(", ") || "none"}
                      </p>
                      <p className="mt-2 text-xs text-slate-400">
                        Acknowledgements: {acknowledgements.length}
                      </p>
                      <ul className="mt-2 space-y-1 text-xs text-slate-400">
                        {acknowledgements.slice(0, 20).map((item) => (
                          <li key={`${item.subject_ref}-${item.language_code}`}>
                            {item.subject_ref} · {item.language_code} ·{" "}
                            {item.acknowledgement_channel} ·{" "}
                            {new Date(item.acknowledged_at).toLocaleString()}
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                </li>
              ))}
            </ul>
          </article>

          {isAdmin && (
            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <h2 className="text-xl font-semibold">
                Add a reviewed translation
              </h2>
              <form onSubmit={saveTranslation} className="mt-4 grid gap-3">
                <select
                  required
                  value={selectedNotice?.id || ""}
                  onChange={(event) => {
                    const selected =
                      notices.find((item) => item.id === event.target.value) ||
                      null;
                    setSelectedNotice(selected);
                  }}
                  className={textFields}
                >
                  <option value="">Select a notice draft</option>
                  {notices
                    .filter(
                      (item) =>
                        item.status === "draft" &&
                        ["draft", "rejected"].includes(item.review_status),
                    )
                    .map((item) => (
                      <option key={item.id} value={item.id}>
                        {item.notice_code} v{item.version} · {item.title}
                      </option>
                    ))}
                </select>
                <input
                  required
                  name="translation_language"
                  placeholder="Language (e.g. fr, pt-BR)"
                  className={textFields}
                />
                <input
                  required
                  name="translation_title"
                  placeholder="Translated title"
                  className={textFields}
                />
                <textarea
                  required
                  name="translation_content"
                  maxLength={65536}
                  placeholder="Translated notice content"
                  className={`${textFields} min-h-32`}
                />
                <button
                  disabled={!selectedNotice}
                  className="rounded border border-cyan-700 px-4 py-2 text-cyan-300 disabled:opacity-50"
                >
                  Save translation
                </button>
              </form>
            </article>
          )}

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Notice change notifications
            </h2>
            <ul className="mt-4 space-y-3 text-sm">
              {notifications.map((item) => (
                <li
                  key={item.id}
                  className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-800 pt-3"
                >
                  <span>
                    {item.title} · {item.notice_code} v{item.version} ·{" "}
                    {item.status}
                  </span>
                  {item.status !== "read" && (
                    <button
                      className="text-cyan-300 underline"
                      onClick={() => markNotificationRead(item.id)}
                    >
                      Mark read
                    </button>
                  )}
                </li>
              ))}
              {notifications.length === 0 && (
                <li className="text-slate-400">
                  No notice change notifications.
                </li>
              )}
            </ul>
          </article>
        </section>
      </div>
    </main>
  );
}
