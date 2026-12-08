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
  jurisdiction_codes: string[];
  active: boolean;
  consent_expiry_days?: number;
};
type Rule = {
  id: string;
  jurisdiction_code: string;
  rule_code: string;
  mechanism_code: string;
  supported_authorities: string[];
  preference_codes: string[];
  supported_choices: string[];
  official_source_url?: string;
  review_status: string;
  active: boolean;
};
type Notice = {
  id: string;
  notice_code: string;
  version: number;
  title: string;
  content_hash: string;
  status: string;
  review_status: string;
  jurisdiction_codes: string[];
};
type ConsentState = {
  subject_ref: string;
  purpose_code: string;
  jurisdiction_code: string;
  state: string;
  expires_at?: string;
};
type Preference = {
  preference_code: string;
  jurisdiction_code: string;
  choice: string;
};
type Event = {
  id: string;
  purpose_code?: string;
  preference_code?: string;
  jurisdiction_code: string;
  event_type: string;
  preference_choice?: string;
  notice_code?: string;
  notice_version?: number;
  source_application: string;
  occurred_at: string;
  evidence_hash?: string;
};
type Destination = {
  id: string;
  destination_code: string;
  destination_name: string;
  authorized_client_id: string;
  enabled: boolean;
};

const authorities = [
  "consent",
  "contract",
  "legal_obligation",
  "vital_interests",
  "public_task",
  "legitimate_interests",
  "specified_use",
  "other",
];

export default function PrivacyPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [purposes, setPurposes] = useState<Purpose[]>([]);
  const [rules, setRules] = useState<Rule[]>([]);
  const [notices, setNotices] = useState<Notice[]>([]);
  const [destinations, setDestinations] = useState<Destination[]>([]);
  const [consents, setConsents] = useState<ConsentState[]>([]);
  const [preferences, setPreferences] = useState<Preference[]>([]);
  const [events, setEvents] = useState<Event[]>([]);
  const [subjectInput, setSubjectInput] = useState("");
  const [subjectRef, setSubjectRef] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const headers = useCallback(() => {
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    return tenantHeaders(auth.getAccessToken(), tenantId || undefined);
  }, [auth]);

  const query = useCallback(
    (extra: Record<string, string> = {}) => {
      const params = new URLSearchParams({
        organisation_id: organisationId,
        ...extra,
      });
      return params.toString();
    },
    [organisationId],
  );

  const loadData = useCallback(async () => {
    if (!organisationId) return null;
    const requestHeaders = headers();
    const [purposeResponse, ruleResponse, noticeResponse, destinationResponse] =
      await Promise.all([
        fetch(apiUrl(`/api/v1/privacy/purposes?${query()}`), {
          headers: requestHeaders,
        }),
        fetch(apiUrl(`/api/v1/privacy/jurisdiction-rules?${query()}`), {
          headers: requestHeaders,
        }),
        fetch(apiUrl(`/api/v1/privacy/notices?${query()}`), {
          headers: requestHeaders,
        }),
        fetch(apiUrl(`/api/v1/privacy/sync/destinations?${query()}`), {
          headers: requestHeaders,
        }),
      ]);
    if (
      !purposeResponse.ok ||
      !ruleResponse.ok ||
      !noticeResponse.ok ||
      !destinationResponse.ok
    ) {
      throw new Error("Unable to load privacy configuration.");
    }
    const [purposeData, ruleData, noticeData, destinationData] =
      await Promise.all([
        purposeResponse.json(),
        ruleResponse.json(),
        noticeResponse.json(),
        destinationResponse.json(),
      ]);
    let subjectData = {
      consents: [] as ConsentState[],
      preferences: [] as Preference[],
      events: [] as Event[],
    };
    if (subjectRef) {
      const [consentResponse, preferenceResponse, eventResponse] =
        await Promise.all([
          fetch(
            apiUrl(
              `/api/v1/privacy/consents/current?${query({ subject_ref: subjectRef })}`,
            ),
            { headers: requestHeaders },
          ),
          fetch(
            apiUrl(
              `/api/v1/privacy/preferences?${query({ subject_ref: subjectRef })}`,
            ),
            { headers: requestHeaders },
          ),
          fetch(
            apiUrl(
              `/api/v1/privacy/consents/events?${query({ subject_ref: subjectRef })}`,
            ),
            { headers: requestHeaders },
          ),
        ]);
      if (!consentResponse.ok || !preferenceResponse.ok || !eventResponse.ok) {
        throw new Error("Unable to load the subject's privacy state.");
      }
      const [consentData, preferenceData, eventData] = await Promise.all([
        consentResponse.json(),
        preferenceResponse.json(),
        eventResponse.json(),
      ]);
      subjectData = {
        consents: consentData.consents || [],
        preferences: preferenceData.preferences || [],
        events: eventData.events || [],
      };
    }
    return {
      purposes: purposeData.purposes || [],
      rules: ruleData.rules || [],
      notices: noticeData.notices || [],
      destinations: destinationData.destinations || [],
      ...subjectData,
    };
  }, [headers, organisationId, query, subjectRef]);

  const refresh = useCallback(async () => {
    const data = await loadData();
    if (!data) return;
    setPurposes(data.purposes);
    setRules(data.rules);
    setNotices(data.notices);
    setDestinations(data.destinations);
    setConsents(data.consents);
    setPreferences(data.preferences);
    setEvents(data.events);
  }, [loadData]);

  useEffect(() => {
    if (!auth.authenticated) return;
    fetch(apiUrl("/api/v1/organisations"), { headers: headers() })
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load organisations.");
        return response.json();
      })
      .then((payload) => {
        const values = payload.organisations || [];
        setOrganisations(values);
        setOrganisationId((current) => current || values[0]?.id || "");
      })
      .catch((cause: unknown) =>
        setError(
          cause instanceof Error ? cause.message : "Privacy setup failed.",
        ),
      );
  }, [auth.authenticated, headers]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    let active = true;
    loadData()
      .then((data) => {
        if (!active || !data) return;
        setPurposes(data.purposes);
        setRules(data.rules);
        setNotices(data.notices);
        setDestinations(data.destinations);
        setConsents(data.consents);
        setPreferences(data.preferences);
        setEvents(data.events);
      })
      .catch((cause: unknown) => {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Privacy data failed to load.",
          );
        }
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, loadData]);

  async function submit(
    event: FormEvent<HTMLFormElement>,
    path: string,
    body: Record<string, unknown>,
    successMessage: string,
  ) {
    event.preventDefault();
    setError("");
    setNotice("");
    const response = await fetch(apiUrl(path), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify(body),
    });
    if (!response.ok) {
      setError(
        "Request failed. Verify fields, tenant permissions, and configuration status.",
      );
      return;
    }
    setNotice(successMessage);
    await refresh();
  }

  async function createPurpose(event: FormEvent<HTMLFormElement>) {
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    await submit(
      event,
      "/api/v1/privacy/purposes",
      {
        organisation_id: organisationId,
        purpose_code: form.get("purpose_code"),
        purpose_name: form.get("purpose_name"),
        description: form.get("description"),
        processing_authority: form.get("processing_authority"),
        jurisdiction_codes: String(form.get("jurisdiction_codes") || "")
          .split(",")
          .map((code) => code.trim().toUpperCase())
          .filter(Boolean),
        consent_expiry_days: form.get("consent_expiry_days")
          ? Number(form.get("consent_expiry_days"))
          : null,
      },
      "Purpose recorded. Its processing authority remains distinct from consent.",
    );
    formElement.reset();
  }

  async function createRule(event: FormEvent<HTMLFormElement>) {
    const form = new FormData(event.currentTarget);
    await submit(
      event,
      "/api/v1/privacy/jurisdiction-rules",
      {
        organisation_id: organisationId,
        jurisdiction_code: String(form.get("jurisdiction_code") || "")
          .trim()
          .toUpperCase(),
        rule_code: form.get("rule_code"),
        mechanism_code: form.get("mechanism_code"),
        supported_authorities: String(form.get("supported_authorities") || "")
          .split(",")
          .map((value) => value.trim())
          .filter(Boolean),
        preference_codes: String(form.get("preference_codes") || "")
          .split(",")
          .map((value) => value.trim())
          .filter(Boolean),
        supported_choices: String(form.get("supported_choices") || "")
          .split(",")
          .map((value) => value.trim())
          .filter(Boolean),
        official_source_url: form.get("official_source_url"),
        configuration: {},
      },
      "Rule saved as a draft. It is not active until reviewed and activated.",
    );
    event.currentTarget.reset();
  }

  async function createNotice(event: FormEvent<HTMLFormElement>) {
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    await submit(
      event,
      "/api/v1/privacy/notices",
      {
        organisation_id: organisationId,
        notice_code: form.get("notice_code"),
        version: Number(form.get("version")),
        title: form.get("title"),
        notice_url: form.get("notice_url"),
        content: form.get("content"),
        jurisdiction_codes: String(form.get("jurisdiction_codes") || "")
          .split(",")
          .map((code) => code.trim().toUpperCase())
          .filter(Boolean),
      },
      "Notice version stored with a server-computed content hash.",
    );
    formElement.reset();
  }

  async function recordConsent(event: FormEvent<HTMLFormElement>) {
    const form = new FormData(event.currentTarget);
    const purpose = purposes.find(
      (item) => item.purpose_code === form.get("purpose_code"),
    );
    await submit(
      event,
      "/api/v1/privacy/consents/collect",
      {
        organisation_id: organisationId,
        subject_ref: form.get("subject_ref"),
        purpose_code: form.get("purpose_code"),
        jurisdiction_code: form.get("jurisdiction_code"),
        notice_code: form.get("notice_code"),
        notice_version: Number(form.get("notice_version")),
        collection_channel: form.get("collection_channel"),
        evidence: { affirmative_action: form.get("affirmative_action") },
      },
      "Consent grant appended to history.",
    );
    if (purpose) {
      setSubjectInput(String(form.get("subject_ref") || ""));
      setSubjectRef(String(form.get("subject_ref") || ""));
    }
  }

  async function withdrawConsent(event: FormEvent<HTMLFormElement>) {
    const form = new FormData(event.currentTarget);
    await submit(
      event,
      "/api/v1/privacy/consents/withdraw",
      {
        organisation_id: organisationId,
        subject_ref: form.get("subject_ref"),
        purpose_code: form.get("purpose_code"),
        jurisdiction_code: form.get("jurisdiction_code"),
        collection_channel: form.get("collection_channel"),
        evidence: { withdrawal_request: form.get("withdrawal_request") },
      },
      "Withdrawal appended. Enabled downstream destinations have been queued.",
    );
    setSubjectInput(String(form.get("subject_ref") || ""));
    setSubjectRef(String(form.get("subject_ref") || ""));
  }

  async function setPreference(event: FormEvent<HTMLFormElement>) {
    const form = new FormData(event.currentTarget);
    await submit(
      event,
      "/api/v1/privacy/preferences",
      {
        organisation_id: organisationId,
        subject_ref: form.get("subject_ref"),
        preference_code: form.get("preference_code"),
        jurisdiction_code: form.get("jurisdiction_code"),
        choice: form.get("choice"),
        collection_channel: form.get("collection_channel"),
        evidence: { preference_source: form.get("preference_source") },
      },
      "Preference event recorded.",
    );
    setSubjectInput(String(form.get("subject_ref") || ""));
    setSubjectRef(String(form.get("subject_ref") || ""));
  }

  async function reviewRule(id: string, approved: boolean) {
    const response = await fetch(
      apiUrl("/api/v1/privacy/jurisdiction-rules/review"),
      {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ id, approved }),
      },
    );
    if (!response.ok) {
      setError(
        "Rule review failed. An approved rule requires an HTTPS source URL.",
      );
      return;
    }
    await refresh();
  }

  async function activateRule(id: string, active: boolean) {
    const response = await fetch(
      apiUrl("/api/v1/privacy/jurisdiction-rules/activate"),
      {
        method: "POST",
        headers: headers(),
        body: JSON.stringify({ id, active }),
      },
    );
    if (!response.ok) {
      setError("Rule activation failed. Only reviewed rules can be activated.");
      return;
    }
    await refresh();
  }

  async function publishNotice(id: string) {
    const response = await fetch(apiUrl("/api/v1/privacy/notices/publish"), {
      method: "POST",
      headers: headers(),
      body: JSON.stringify({ id }),
    });
    if (!response.ok) {
      setError("Notice publication failed.");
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
        "Notice review failed. Approval requires submission and a separate reviewer.",
      );
      return;
    }
    await refresh();
  }

  async function createDestination(event: FormEvent<HTMLFormElement>) {
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    await submit(
      event,
      "/api/v1/privacy/sync/destinations",
      {
        organisation_id: organisationId,
        destination_code: form.get("destination_code"),
        destination_name: form.get("destination_name"),
        authorized_client_id: form.get("authorized_client_id"),
      },
      "Downstream connector destination registered.",
    );
    formElement.reset();
  }

  async function processExpiry() {
    const response = await fetch(
      apiUrl(`/api/v1/privacy/consents/expiry/process?${query()}`),
      { method: "POST", headers: headers() },
    );
    if (!response.ok) {
      setError("Expiry processing failed; privacy-admin role is required.");
      return;
    }
    const result = await response.json();
    setNotice(
      `${result.expired} expired consents processed and propagation tasks queued.`,
    );
    await refresh();
  }

  function exportAudit() {
    fetch(apiUrl(`/api/v1/privacy/audit.csv?${query()}`), {
      headers: headers(),
    })
      .then(async (response) => {
        if (!response.ok) throw new Error("Audit export failed.");
        const blob = await response.blob();
        const objectURL = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = objectURL;
        link.download = "privacy-consent-audit.csv";
        link.click();
        URL.revokeObjectURL(objectURL);
      })
      .catch((cause: unknown) =>
        setError(
          cause instanceof Error ? cause.message : "Audit export failed.",
        ),
      );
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
              Consent and privacy preferences
            </h1>
          </div>
          <TenantSwitcher />
        </header>

        <section className="mt-6 flex flex-wrap items-center gap-4">
          <label className="text-sm text-slate-300">
            Organisation
            <select
              className="ml-3 rounded border border-slate-700 bg-slate-900 p-2"
              value={organisationId}
              onChange={(event) => {
                setOrganisationId(event.target.value);
                setSubjectRef("");
                setSubjectInput("");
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
          <button
            type="button"
            className="rounded border border-cyan-700 px-3 py-2 text-sm text-cyan-300"
            onClick={exportAudit}
          >
            Export audit CSV
          </button>
          {isAdmin && (
            <button
              type="button"
              className="rounded border border-amber-700 px-3 py-2 text-sm text-amber-300"
              onClick={processExpiry}
            >
              Process expired consent
            </button>
          )}
        </section>

        <p className="mt-4 max-w-4xl text-sm text-slate-400">
          Processing authority is configured separately from consent.
          Jurisdiction rules are drafts until an authorised reviewer approves an
          HTTPS source and activates them. This engine records configured
          choices; it does not make legal applicability determinations.
        </p>
        {error && (
          <p
            role="alert"
            className="mt-4 rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}
        {notice && <p className="mt-4 text-emerald-300">{notice}</p>}

        <section className="mt-6 grid gap-3 sm:grid-cols-3">
          {[
            ["Purposes", purposes.length],
            [
              "Active jurisdiction rules",
              rules.filter((rule) => rule.active).length,
            ],
            [
              "Sync destinations",
              destinations.filter((item) => item.enabled).length,
            ],
          ].map(([label, count]) => (
            <article
              key={label}
              className="rounded-xl border border-slate-800 bg-slate-900 p-4"
            >
              <p className="text-sm text-slate-400">{label}</p>
              <p className="mt-2 text-2xl font-semibold">{count}</p>
            </article>
          ))}
        </section>

        <section className="mt-8 grid gap-6 lg:grid-cols-2">
          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Purpose and processing authority
            </h2>
            <p className="mt-2 text-sm text-slate-400">
              Examples include consent, contract, legal obligation, legitimate
              interests, and configured specified use. Non-consent authorities
              cannot be collected through the consent-grant API.
            </p>
            <form
              onSubmit={createPurpose}
              className="mt-4 grid gap-3 sm:grid-cols-2"
            >
              <input
                required
                name="purpose_code"
                placeholder="Purpose code"
                className="field"
              />
              <input
                required
                name="purpose_name"
                placeholder="Purpose name"
                className="field"
              />
              <select
                name="processing_authority"
                defaultValue="consent"
                className="field"
              >
                {authorities.map((value) => (
                  <option key={value}>{value}</option>
                ))}
              </select>
              <input
                name="jurisdiction_codes"
                placeholder="Jurisdictions (IN, EU, US)"
                className="field"
              />
              <input
                name="consent_expiry_days"
                type="number"
                min="1"
                placeholder="Consent expiry days (optional)"
                className="field"
              />
              <input
                name="description"
                placeholder="Purpose description"
                className="field"
              />
              <button className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 sm:col-span-2">
                Save purpose
              </button>
            </form>
            <ul className="mt-4 space-y-2 text-sm">
              {purposes.map((purpose) => (
                <li key={purpose.id} className="border-t border-slate-800 pt-2">
                  <strong>{purpose.purpose_name}</strong> ·{" "}
                  {purpose.purpose_code}
                  <p className="text-slate-400">
                    Authority: {purpose.processing_authority} · Jurisdictions:{" "}
                    {purpose.jurisdiction_codes.join(", ") || "not limited"}
                  </p>
                </li>
              ))}
            </ul>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">Versioned privacy notices</h2>
            {isAdmin && (
              <form onSubmit={createNotice} className="mt-4 grid gap-3">
                <div className="grid gap-3 sm:grid-cols-2">
                  <input
                    required
                    name="notice_code"
                    placeholder="Notice code"
                    className="field"
                  />
                  <input
                    required
                    name="version"
                    type="number"
                    min="1"
                    placeholder="Version"
                    className="field"
                  />
                  <input
                    required
                    name="title"
                    placeholder="Notice title"
                    className="field"
                  />
                  <input
                    name="notice_url"
                    type="url"
                    placeholder="HTTPS notice URL"
                    className="field"
                  />
                  <input
                    name="jurisdiction_codes"
                    placeholder="Jurisdictions (IN, GB)"
                    className="field"
                  />
                </div>
                <textarea
                  required
                  name="content"
                  maxLength={65536}
                  placeholder="Immutable notice text snapshot (max 64 KB)"
                  className="field min-h-28"
                />
                <button className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950">
                  Save notice version
                </button>
              </form>
            )}
            <ul className="mt-4 space-y-2 text-sm">
              {notices.map((item) => (
                <li
                  key={item.id}
                  className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-800 pt-2"
                >
                  <span>
                    {item.title} · v{item.version} · {item.status} ·{" "}
                    {item.review_status}
                    <p className="text-slate-400">
                      {item.notice_code} · {item.content_hash.slice(0, 12)}
                    </p>
                  </span>
                  {isAdmin &&
                    item.status === "draft" &&
                    ["draft", "rejected"].includes(item.review_status) && (
                      <button
                        className="text-cyan-300 underline"
                        onClick={() => reviewNotice(item.id, "submit")}
                      >
                        Submit for review
                      </button>
                    )}
                  {isAdmin &&
                    item.status === "draft" &&
                    item.review_status === "submitted" && (
                      <>
                        <button
                          className="text-cyan-300 underline"
                          onClick={() => reviewNotice(item.id, "approve")}
                        >
                          Approve
                        </button>
                        <button
                          className="text-rose-300 underline"
                          onClick={() => reviewNotice(item.id, "reject")}
                        >
                          Reject
                        </button>
                      </>
                    )}
                  {isAdmin &&
                    item.status === "draft" &&
                    item.review_status === "approved" && (
                      <button
                        className="text-cyan-300 underline"
                        onClick={() => publishNotice(item.id)}
                      >
                        Publish
                      </button>
                    )}
                  {item.status === "published" && (
                    <a className="text-cyan-300 underline" href="/notices">
                      Public notice management
                    </a>
                  )}
                </li>
              ))}
            </ul>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Configurable jurisdiction rules
            </h2>
            <p className="mt-2 text-sm text-slate-400">
              Rule values must be grounded in reviewed source material. No
              jurisdiction rules are pre-seeded as legal advice.
            </p>
            {isAdmin && (
              <form
                onSubmit={createRule}
                className="mt-4 grid gap-3 sm:grid-cols-2"
              >
                <input
                  required
                  name="jurisdiction_code"
                  maxLength={2}
                  placeholder="Jurisdiction code"
                  className="field"
                />
                <input
                  required
                  name="rule_code"
                  placeholder="Rule key"
                  className="field"
                />
                <input
                  required
                  name="mechanism_code"
                  placeholder="Mechanism (consent, sale_share_opt_out...)"
                  className="field"
                />
                <input
                  name="supported_authorities"
                  placeholder="Authorities, comma-separated"
                  className="field"
                />
                <input
                  name="preference_codes"
                  placeholder="Preference codes, comma-separated"
                  className="field"
                />
                <input
                  name="supported_choices"
                  placeholder="Choices (opt_in,opt_out)"
                  className="field"
                />
                <input
                  required
                  name="official_source_url"
                  type="url"
                  placeholder="HTTPS official source URL"
                  className="field sm:col-span-2"
                />
                <button className="rounded border border-cyan-700 px-3 py-2 text-cyan-300 sm:col-span-2">
                  Save rule draft
                </button>
              </form>
            )}
            <ul className="mt-4 space-y-3 text-sm">
              {rules.map((rule) => (
                <li key={rule.id} className="border-t border-slate-800 pt-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span>
                      {rule.jurisdiction_code} · {rule.mechanism_code}
                      <p className="text-slate-400">
                        {rule.rule_code} · {rule.review_status} ·{" "}
                        {rule.active ? "active" : "inactive"}
                      </p>
                    </span>
                    {isAdmin && (
                      <span className="flex gap-2">
                        {rule.review_status === "draft" && (
                          <button
                            className="text-cyan-300 underline"
                            onClick={() => reviewRule(rule.id, true)}
                          >
                            Approve
                          </button>
                        )}
                        {rule.review_status === "approved" && (
                          <button
                            className="text-cyan-300 underline"
                            onClick={() => activateRule(rule.id, !rule.active)}
                          >
                            {rule.active ? "Deactivate" : "Activate"}
                          </button>
                        )}
                      </span>
                    )}
                  </div>
                  <p className="text-slate-400">
                    Authorities: {rule.supported_authorities.join(", ")} ·
                    Preferences: {rule.preference_codes.join(", ")} · Choices:{" "}
                    {rule.supported_choices.join(", ")}
                  </p>
                </li>
              ))}
            </ul>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">Consent collection</h2>
            <form
              onSubmit={recordConsent}
              className="mt-4 grid gap-3 sm:grid-cols-2"
            >
              <input
                required
                name="subject_ref"
                placeholder="Opaque subject reference"
                className="field"
              />
              <select
                required
                name="purpose_code"
                className="field"
                defaultValue=""
              >
                <option value="" disabled>
                  Consent-based purpose
                </option>
                {purposes
                  .filter(
                    (purpose) => purpose.processing_authority === "consent",
                  )
                  .map((purpose) => (
                    <option key={purpose.id} value={purpose.purpose_code}>
                      {purpose.purpose_name}
                    </option>
                  ))}
              </select>
              <input
                required
                name="jurisdiction_code"
                maxLength={2}
                placeholder="Jurisdiction code"
                className="field"
              />
              <select
                required
                name="notice_code"
                className="field"
                defaultValue=""
              >
                <option value="" disabled>
                  Published notice
                </option>
                {notices
                  .filter((item) => item.status === "published")
                  .map((item) => (
                    <option key={item.id} value={item.notice_code}>
                      {item.notice_code} v{item.version}
                    </option>
                  ))}
              </select>
              <select
                required
                name="notice_version"
                className="field"
                defaultValue=""
              >
                <option value="" disabled>
                  Notice version
                </option>
                {notices
                  .filter((item) => item.status === "published")
                  .map((item) => (
                    <option key={item.id} value={item.version}>
                      {item.notice_code} · v{item.version}
                    </option>
                  ))}
              </select>
              <input
                required
                name="collection_channel"
                placeholder="Collection channel"
                className="field"
              />
              <input
                required
                name="affirmative_action"
                placeholder="Affirmative action evidence"
                className="field sm:col-span-2"
              />
              <button className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 sm:col-span-2">
                Record consent
              </button>
            </form>
            <p className="mt-3 text-xs text-slate-500">
              The API requires a published notice version and an active approved
              jurisdiction consent rule.
            </p>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Withdrawal and preference choices
            </h2>
            <form
              onSubmit={withdrawConsent}
              className="mt-4 grid gap-3 sm:grid-cols-2"
            >
              <input
                required
                name="subject_ref"
                placeholder="Opaque subject reference"
                className="field"
              />
              <select
                required
                name="purpose_code"
                className="field"
                defaultValue=""
              >
                <option value="" disabled>
                  Purpose
                </option>
                {purposes
                  .filter(
                    (purpose) => purpose.processing_authority === "consent",
                  )
                  .map((purpose) => (
                    <option key={purpose.id} value={purpose.purpose_code}>
                      {purpose.purpose_name}
                    </option>
                  ))}
              </select>
              <input
                required
                name="jurisdiction_code"
                maxLength={2}
                placeholder="Jurisdiction code"
                className="field"
              />
              <input
                required
                name="collection_channel"
                defaultValue="privacy-center"
                placeholder="Channel"
                className="field"
              />
              <input
                required
                name="withdrawal_request"
                placeholder="Withdrawal evidence"
                className="field sm:col-span-2"
              />
              <button className="rounded border border-amber-700 px-4 py-2 text-amber-300 sm:col-span-2">
                Withdraw consent
              </button>
            </form>
            <form
              onSubmit={setPreference}
              className="mt-6 grid gap-3 sm:grid-cols-2"
            >
              <input
                required
                name="subject_ref"
                placeholder="Opaque subject reference"
                className="field"
              />
              <input
                required
                name="preference_code"
                placeholder="Configured preference code"
                className="field"
              />
              <input
                required
                name="jurisdiction_code"
                maxLength={2}
                placeholder="Jurisdiction code"
                className="field"
              />
              <input
                required
                name="choice"
                placeholder="Configured choice (e.g. opt_out)"
                className="field"
              />
              <input
                required
                name="collection_channel"
                defaultValue="privacy-center"
                placeholder="Channel"
                className="field"
              />
              <input
                name="preference_source"
                placeholder="Preference evidence"
                className="field"
              />
              <button className="rounded border border-cyan-700 px-4 py-2 text-cyan-300 sm:col-span-2">
                Save privacy preference
              </button>
            </form>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">Subject state and history</h2>
            <form
              className="mt-4 flex gap-2"
              onSubmit={(event) => {
                event.preventDefault();
                setSubjectRef(subjectInput.trim());
              }}
            >
              <input
                value={subjectInput}
                onChange={(event) => setSubjectInput(event.target.value)}
                placeholder="Opaque subject reference"
                className="field flex-1"
              />
              <button className="rounded border border-cyan-700 px-3 text-cyan-300">
                Retrieve
              </button>
            </form>
            <h3 className="mt-5 font-semibold">Consent states</h3>
            <ul className="mt-2 space-y-2 text-sm">
              {consents.map((item, index) => (
                <li
                  key={`${item.purpose_code}-${item.jurisdiction_code}-${index}`}
                  className="border-t border-slate-800 pt-2"
                >
                  {item.purpose_code} · {item.jurisdiction_code} ·{" "}
                  <strong>{item.state}</strong>
                </li>
              ))}
            </ul>
            <h3 className="mt-5 font-semibold">Privacy preferences</h3>
            <ul className="mt-2 space-y-2 text-sm">
              {preferences.map((item, index) => (
                <li
                  key={`${item.preference_code}-${item.jurisdiction_code}-${index}`}
                  className="border-t border-slate-800 pt-2"
                >
                  {item.preference_code} · {item.jurisdiction_code} ·{" "}
                  <strong>{item.choice}</strong>
                </li>
              ))}
            </ul>
            <h3 className="mt-5 font-semibold">Append-only event history</h3>
            <ul className="mt-2 max-h-80 space-y-2 overflow-auto text-sm">
              {events.map((item) => (
                <li key={item.id} className="border-t border-slate-800 pt-2">
                  {item.event_type} ·{" "}
                  {item.purpose_code || item.preference_code} ·{" "}
                  {item.jurisdiction_code}
                  <p className="text-slate-400">
                    {new Date(item.occurred_at).toLocaleString()} ·{" "}
                    {item.source_application} ·{" "}
                    {item.notice_code &&
                      `notice ${item.notice_code} v${item.notice_version}`}
                  </p>
                  <p className="text-xs text-slate-500">
                    Evidence hash: {item.evidence_hash}
                  </p>
                </li>
              ))}
            </ul>
          </article>

          <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="text-xl font-semibold">
              Withdrawal propagation destinations
            </h2>
            {isAdmin && (
              <form
                onSubmit={createDestination}
                className="mt-4 grid gap-3 sm:grid-cols-2"
              >
                <input
                  required
                  name="destination_code"
                  placeholder="Connector code"
                  className="field"
                />
                <input
                  required
                  name="destination_name"
                  placeholder="Connector name"
                  className="field"
                />
                <input
                  required
                  name="authorized_client_id"
                  placeholder="Keycloak OIDC client ID"
                  className="field sm:col-span-2"
                />
                <button className="rounded border border-cyan-700 px-3 py-2 text-cyan-300 sm:col-span-2">
                  Register destination
                </button>
              </form>
            )}
            <p className="mt-3 text-sm text-slate-400">
              Propagation is pull-based: the configured OIDC client retrieves
              queued tasks, applies them in its system, then acknowledges the
              result. No arbitrary callback URLs are invoked.
            </p>
            <ul className="mt-4 space-y-2 text-sm">
              {destinations.map((destination) => (
                <li
                  key={destination.id}
                  className="border-t border-slate-800 pt-2"
                >
                  {destination.destination_name} ·{" "}
                  {destination.destination_code} ·{" "}
                  {destination.enabled ? "enabled" : "disabled"}
                  <p className="text-slate-400">
                    Authorized OIDC client: {destination.authorized_client_id}
                  </p>
                </li>
              ))}
            </ul>
          </article>
        </section>
      </div>
    </main>
  );
}
