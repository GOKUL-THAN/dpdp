"use client";

import { useEffect, useState } from "react";
import { useAuth } from "../../../../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../../../../lib/api";

type PublicNotice = {
  organisation_id: string;
  notice_id: string;
  notice_code: string;
  version: number;
  title: string;
  language_code: string;
  content: string;
  content_hash: string;
  published_at: string;
};

export default function PublicNoticeClient({
  tenantId,
  noticeId,
  locale,
}: {
  tenantId: string;
  noticeId: string;
  locale: string;
}) {
  const auth = useAuth();
  const [notice, setNotice] = useState<PublicNotice | null>(null);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  useEffect(() => {
    let active = true;
    fetch(
      apiUrl(
        `/api/v1/public/privacy-notices/${encodeURIComponent(tenantId)}/${encodeURIComponent(noticeId)}/${encodeURIComponent(locale)}`,
      ),
    )
      .then(async (response) => {
        if (!response.ok)
          throw new Error("This notice or translation is unavailable.");
        const payload = await response.json();
        if (active) setNotice(payload.notice);
      })
      .catch((cause: unknown) => {
        if (active)
          setError(
            cause instanceof Error ? cause.message : "Notice unavailable.",
          );
      });
    return () => {
      active = false;
    };
  }, [locale, noticeId, tenantId]);

  async function acknowledgeNotice() {
    if (!notice || !auth.authenticated) return;
    const response = await fetch(
      apiUrl("/api/v1/privacy/notices/acknowledge"),
      {
        method: "POST",
        headers: tenantHeaders(auth.getAccessToken(), tenantId),
        body: JSON.stringify({
          organisation_id: notice.organisation_id,
          notice_id: notice.notice_id,
          language_code: notice.language_code,
          channel: "public_notice_page",
        }),
      },
    );
    if (!response.ok) {
      setError(
        "Sign in with an authorised organisation account to record acknowledgement.",
      );
      return;
    }
    setError("");
    setMessage(
      "Your acknowledgement has been recorded. This does not constitute consent.",
    );
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <article className="mx-auto max-w-4xl rounded-xl border border-slate-800 bg-slate-900 p-6 sm:p-10">
        <p className="text-sm uppercase tracking-widest text-cyan-400">
          Privacy notice
        </p>
        {error && (
          <p
            role="alert"
            className="mt-4 rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}
        {notice ? (
          <>
            <h1 className="mt-3 text-3xl font-semibold">{notice.title}</h1>
            <p className="mt-2 text-sm text-slate-400">
              Version {notice.version} · {notice.language_code} · Published{" "}
              {new Date(notice.published_at).toLocaleDateString()}
            </p>
            <div className="mt-8 whitespace-pre-wrap leading-7 text-slate-200">
              {notice.content}
            </div>
            <p className="mt-8 break-all text-xs text-slate-500">
              Content SHA-256: {notice.content_hash}
            </p>
            {auth.authenticated && (
              <button
                onClick={acknowledgeNotice}
                className="mt-6 rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950"
              >
                Acknowledge receipt
              </button>
            )}
            {message && <p className="mt-4 text-emerald-300">{message}</p>}
            {!auth.authenticated && (
              <p className="mt-6 text-sm text-slate-400">
                Sign in to record an acknowledgement. Reading or acknowledging
                this notice is separate from giving consent.
              </p>
            )}
          </>
        ) : !error ? (
          <p className="mt-6 text-slate-400">Loading published notice…</p>
        ) : null}
      </article>
    </main>
  );
}
