"use client";

import { FormEvent, useState } from "react";
import { useAuth } from "../../../components/auth-provider";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../../lib/api";

export default function TenantRegistrationPage() {
  const auth = useAuth();
  const [result, setResult] = useState<{ tenant: { name: string } } | null>(
    null,
  );
  const [error, setError] = useState("");
  const [submitting, setSubmitting] = useState(false);

  async function register(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setError("");
    setSubmitting(true);
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/tenants/register"), {
          method: "POST",
          headers: tenantHeaders(auth.getAccessToken()),
          body: JSON.stringify({
            name: form.get("name"),
            slug: form.get("slug"),
            country: form.get("country"),
            region: form.get("region"),
          }),
        }),
        "Creating tenant",
      );
      const payload = await response.json();
      setResult(payload);
      window.localStorage.setItem("privacyos.tenantId", payload.tenant.id);
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to create tenant.",
      );
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-xl">
        <h1 className="text-3xl font-semibold">Register organisation</h1>
        <form
          onSubmit={register}
          className="mt-8 grid gap-4 rounded-xl border border-slate-800 bg-slate-900 p-6"
        >
          <input
            name="name"
            required
            placeholder="Organisation name"
            className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
          />
          <input
            name="slug"
            required
            pattern="[a-z0-9-]+"
            placeholder="tenant-slug"
            className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
          />
          <input
            name="country"
            required
            maxLength={2}
            placeholder="Country code"
            className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
          />
          <input
            name="region"
            placeholder="Primary region"
            className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
          />
          <p className="text-sm text-slate-400">
            New tenants start on the Starter plan. Plan upgrades require an
            approved billing workflow.
          </p>
          {error && (
            <p role="alert" className="text-sm text-rose-300">
              {error}
            </p>
          )}
          <button
            disabled={submitting}
            className="rounded-md bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50"
          >
            Create tenant
          </button>
        </form>
        {result && (
          <p className="mt-4 text-emerald-400">
            Tenant {result.tenant.name} created.
          </p>
        )}
      </div>
    </main>
  );
}
