"use client";

import { FormEvent, useEffect, useState } from "react";
import { apiUrl } from "../../../../lib/api";

type Rule = {
  right_code: string;
  display_name: string;
  legal_citation: string;
  official_source_url: string;
  deadline_amount: number;
  deadline_unit: string;
  deadline_starts: string;
  deadline_start_day: string;
  deadline_timezone: string;
  applicability?: string;
  exemptions_configured: boolean;
};

type Receipt = {
  request_reference: string;
  access_token: string;
  status: string;
  identity_status: string;
  deadline_at?: string;
  deadline_starts: string;
  deadline_timezone: string;
};

type PublicStatus = {
  status: string;
  identity_status: string;
  right_code: string;
  jurisdiction_code: string;
  deadline_at?: string;
  deadline_starts: string;
  deadline_timezone: string;
  resolution?: string;
  notifications: { message: string; created_at: string }[];
};

const jurisdictions = [
  ["AU", "Australia"],
  ["BR", "Brazil"],
  ["CN", "China"],
  ["EU", "European Union"],
  ["GB", "United Kingdom"],
  ["IN", "India"],
  ["JP", "Japan"],
  ["SG", "Singapore"],
  ["US", "United States"],
  ["US-CA", "United States - California"],
  ["US-CO", "United States - Colorado"],
  ["US-CT", "United States - Connecticut"],
  ["US-VA", "United States - Virginia"],
];

export default function IndividualRightsPortal({
  tenantId,
  organisationId,
}: {
  tenantId: string;
  organisationId: string;
}) {
  const [jurisdiction, setJurisdiction] = useState("");
  const [rules, setRules] = useState<Rule[]>([]);
  const [rightCode, setRightCode] = useState("");
  const [receipt, setReceipt] = useState<Receipt | null>(null);
  const [trackingReference, setTrackingReference] = useState("");
  const [trackingToken, setTrackingToken] = useState("");
  const [status, setStatus] = useState<PublicStatus | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!/^[A-Z]{2}(-[A-Z0-9]{2,12})?$/.test(jurisdiction)) return;
    let active = true;
    fetch(
      apiUrl(
        `/api/v1/public/individual-rights/${encodeURIComponent(tenantId)}/${encodeURIComponent(organisationId)}/rules?jurisdiction=${encodeURIComponent(jurisdiction)}`,
      ),
    )
      .then(async (response) => {
        if (!response.ok) throw new Error("Unable to load applicable rights.");
        const payload = await response.json();
        if (active) {
          setRules(payload.rights || []);
          setRightCode("");
        }
      })
      .catch((cause: unknown) => {
        if (active)
          setError(cause instanceof Error ? cause.message : "Request failed.");
      });
    return () => {
      active = false;
    };
  }, [jurisdiction, organisationId, tenantId]);

  async function submitRequest(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!jurisdiction || !rightCode) return;
    setBusy(true);
    setError("");
    const form = new FormData(event.currentTarget);
    try {
      const response = await fetch(
        apiUrl(
          `/api/v1/public/individual-rights/${encodeURIComponent(tenantId)}/${encodeURIComponent(organisationId)}/requests`,
        ),
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            right_code: rightCode,
            jurisdiction_code: jurisdiction,
            jurisdiction_basis: String(form.get("jurisdiction_basis") || ""),
            requester_name: String(form.get("requester_name") || ""),
            requester_email: String(form.get("requester_email") || ""),
            subject_reference: String(form.get("subject_reference") || ""),
            description: String(form.get("description") || ""),
          }),
        },
      );
      const payload = await response.json();
      if (!response.ok)
        throw new Error(
          payload?.code === "right_not_configured_for_jurisdiction"
            ? "This right is not currently configured for the selected jurisdiction."
            : "Unable to submit your request. Check the form and try again.",
        );
      setReceipt(payload.request);
      setStatus(null);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Request failed.");
    } finally {
      setBusy(false);
    }
  }

  async function trackRequest(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      const response = await fetch(
        apiUrl(
          `/api/v1/public/individual-rights/${encodeURIComponent(tenantId)}/${encodeURIComponent(organisationId)}/requests/${encodeURIComponent(trackingReference)}/status`,
        ),
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ access_token: trackingToken }),
        },
      );
      const payload = await response.json();
      if (!response.ok)
        throw new Error("Request reference or access token is incorrect.");
      setStatus(payload.request);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Request failed.");
    } finally {
      setBusy(false);
    }
  }

  const selectedRule = rules.find((rule) => rule.right_code === rightCode);

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-3xl space-y-8">
        <header>
          <p className="text-sm uppercase tracking-widest text-cyan-400">
            Individual privacy rights
          </p>
          <h1 className="mt-2 text-3xl font-semibold">
            Submit a privacy request
          </h1>
          <p className="mt-3 text-slate-300">
            Available request types and timing depend on the jurisdiction and
            approved legal configuration. Your request is not a determination of
            legal eligibility; the organisation will review its applicability.
          </p>
        </header>

        {error && (
          <p
            role="alert"
            className="rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}

        {receipt ? (
          <section className="rounded-xl border border-emerald-800 bg-slate-900 p-6">
            <h2 className="text-xl font-semibold">Request received</h2>
            <p className="mt-3">
              Reference: <strong>{receipt.request_reference}</strong>
            </p>
            <p className="mt-2">
              Identity verification is pending. Check request status using this
              portal and the access token; outbound email delivery is not
              enabled.
            </p>
            {receipt.deadline_at && (
              <p className="mt-2 text-slate-300">
                Configured target date (subject to identity verification and
                applicable legal rules):{" "}
                {new Date(receipt.deadline_at).toLocaleString(undefined, {
                  timeZone: receipt.deadline_timezone,
                })}{" "}
                ({receipt.deadline_timezone})
              </p>
            )}
            {!receipt.deadline_at &&
              receipt.deadline_starts === "identity_verified" && (
                <p className="mt-2 text-slate-300">
                  The configured deadline begins after identity verification.
                </p>
              )}
            <div className="mt-4 rounded bg-slate-950 p-4">
              <p className="font-semibold text-amber-300">
                Save this access token now
              </p>
              <p className="mt-1 break-all font-mono text-sm">
                {receipt.access_token}
              </p>
              <p className="mt-2 text-xs text-slate-400">
                This token is shown only at submission. Keep it private; it is
                required to view request updates.
              </p>
            </div>
            <button
              className="mt-5 rounded border border-slate-700 px-4 py-2"
              onClick={() => setReceipt(null)}
            >
              Submit another request
            </button>
          </section>
        ) : (
          <form
            onSubmit={submitRequest}
            className="space-y-4 rounded-xl border border-slate-800 bg-slate-900 p-6"
          >
            <label className="block">
              <span className="text-sm text-slate-300">Jurisdiction</span>
              <input
                required
                list="rights-jurisdictions"
                value={jurisdiction}
                onChange={(event) => {
                  setRules([]);
                  setRightCode("");
                  setError("");
                  setJurisdiction(event.target.value.toUpperCase());
                }}
                maxLength={15}
                placeholder="Country or configured region (e.g. US-CA)"
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
              <datalist id="rights-jurisdictions">
                {jurisdictions.map(([code, name]) => (
                  <option key={code} value={code}>
                    {name} ({code})
                  </option>
                ))}
              </datalist>
            </label>

            {jurisdiction && (
              <label className="block">
                <span className="text-sm text-slate-300">
                  Request type available for this jurisdiction
                </span>
                <select
                  required
                  value={rightCode}
                  onChange={(event) => setRightCode(event.target.value)}
                  className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
                >
                  <option value="">Select a configured right</option>
                  {rules.map((rule) => (
                    <option key={rule.right_code} value={rule.right_code}>
                      {rule.display_name} ({rule.right_code})
                    </option>
                  ))}
                </select>
                {rules.length === 0 && (
                  <span className="mt-1 block text-sm text-amber-300">
                    No rights have been legally reviewed and activated for this
                    jurisdiction yet.
                  </span>
                )}
              </label>
            )}

            {selectedRule && (
              <aside className="rounded border border-slate-700 bg-slate-950 p-3 text-sm text-slate-300">
                <p>{selectedRule.legal_citation}</p>
                <a
                  className="mt-1 inline-block text-cyan-300 underline"
                  href={selectedRule.official_source_url}
                  target="_blank"
                  rel="noreferrer"
                >
                  View configured legal source
                </a>
                <p className="mt-2">
                  The configured workflow uses {selectedRule.deadline_amount}{" "}
                  {selectedRule.deadline_unit.replaceAll("_", " ")} from{" "}
                  {selectedRule.deadline_starts.replaceAll("_", " ")}, with the
                  start day{" "}
                  {selectedRule.deadline_start_day === "include"
                    ? "included"
                    : "excluded"}{" "}
                  in {selectedRule.deadline_timezone}. This is not a promise of
                  completion; the case team verifies the applicable deadline.
                </p>
                {selectedRule.applicability && (
                  <p className="mt-2">
                    Applicability: {selectedRule.applicability}
                  </p>
                )}
                {selectedRule.exemptions_configured && (
                  <p className="mt-2">
                    Exemptions may be considered under the configured legal
                    rule.
                  </p>
                )}
              </aside>
            )}

            <label className="block">
              <span className="text-sm text-slate-300">Your name</span>
              <input
                required
                name="requester_name"
                maxLength={200}
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
            </label>
            <label className="block">
              <span className="text-sm text-slate-300">
                Email for organisation response and verification coordination
              </span>
              <input
                required
                type="email"
                name="requester_email"
                maxLength={254}
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
            </label>
            <label className="block">
              <span className="text-sm text-slate-300">
                How does this jurisdiction apply to you?
              </span>
              <textarea
                required
                name="jurisdiction_basis"
                maxLength={1000}
                rows={2}
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
            </label>
            <label className="block">
              <span className="text-sm text-slate-300">
                Account or reference information (optional)
              </span>
              <input
                name="subject_reference"
                maxLength={500}
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
            </label>
            <label className="block">
              <span className="text-sm text-slate-300">
                Describe your request
              </span>
              <textarea
                required
                name="description"
                maxLength={10000}
                rows={5}
                className="mt-1 w-full rounded border border-slate-700 bg-slate-950 p-2"
              />
            </label>
            <p className="text-xs text-slate-400">
              Do not include passwords, government ID numbers, or unnecessary
              sensitive data. The organisation will arrange a proportionate
              verification method. This portal does not verify identity
              automatically and does not send outbound email.
            </p>
            <button
              disabled={busy || !selectedRule}
              className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50"
            >
              {busy ? "Submitting…" : "Submit request"}
            </button>
          </form>
        )}

        <section className="rounded-xl border border-slate-800 bg-slate-900 p-6">
          <h2 className="text-xl font-semibold">Track an existing request</h2>
          <form
            onSubmit={trackRequest}
            className="mt-4 grid gap-3 sm:grid-cols-2"
          >
            <input
              required
              value={trackingReference}
              onChange={(event) => setTrackingReference(event.target.value)}
              placeholder="Request reference"
              className="rounded border border-slate-700 bg-slate-950 p-2"
            />
            <input
              required
              value={trackingToken}
              onChange={(event) => setTrackingToken(event.target.value)}
              placeholder="Access token (shown once)"
              className="rounded border border-slate-700 bg-slate-950 p-2"
            />
            <button
              disabled={busy}
              className="rounded border border-cyan-700 px-4 py-2 text-cyan-300 sm:col-span-2"
            >
              {busy ? "Loading…" : "View status"}
            </button>
          </form>
          {status && (
            <div className="mt-5 border-t border-slate-700 pt-4">
              <p>
                Right: {status.right_code} · Jurisdiction:{" "}
                {status.jurisdiction_code}
              </p>
              <p className="mt-1">
                Status: {status.status} · Identity: {status.identity_status}
              </p>
              {status.deadline_at && (
                <p className="mt-1">
                  Configured date:{" "}
                  {new Date(status.deadline_at).toLocaleString(undefined, {
                    timeZone: status.deadline_timezone,
                  })}{" "}
                  ({status.deadline_timezone})
                </p>
              )}
              {!status.deadline_at &&
                status.deadline_starts === "identity_verified" && (
                  <p className="mt-1 text-slate-300">
                    The configured deadline begins after identity verification.
                  </p>
                )}
              {status.resolution && (
                <p className="mt-2 whitespace-pre-wrap">{status.resolution}</p>
              )}
              <h3 className="mt-4 font-semibold">Updates</h3>
              {status.notifications.map((item, index) => (
                <p
                  key={`${item.created_at}-${index}`}
                  className="mt-2 text-sm text-slate-300"
                >
                  {new Date(item.created_at).toLocaleString()}: {item.message}
                </p>
              ))}
            </div>
          )}
        </section>
      </div>
    </main>
  );
}
