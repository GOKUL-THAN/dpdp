"use client";

import { FormEvent, useEffect, useState } from "react";
import { useAuth } from "../../../components/auth-provider";
import { TenantSwitcher } from "../../../components/tenant-switcher";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../../lib/api";

export default function TenantSettingsPage() {
  const auth = useAuth();
  const [tenant, setTenant] = useState<{
    name: string;
    primary_country?: string;
    primary_region?: string;
    configuration?: Record<string, unknown>;
  } | null>(null);
  const [regionalResidencyEnabled, setRegionalResidencyEnabled] =
    useState(false);
  const [saved, setSaved] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!auth.authenticated) return;
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    if (!tenantId) return;
    const headers = tenantHeaders(auth.getAccessToken(), tenantId);
    let active = true;
    async function loadSettings() {
      setLoading(true);
      setError("");
      try {
        const [tenantResponse, entitlementResponse] = await Promise.all([
          fetch(apiUrl("/api/v1/tenants/current"), { headers }),
          fetch(apiUrl("/api/v1/entitlements"), { headers }),
        ]);
        const [tenantPayload, entitlementPayload] = await Promise.all([
          requireApiSuccess(tenantResponse, "Loading tenant settings").json(),
          requireApiSuccess(
            entitlementResponse,
            "Loading tenant entitlements",
          ).json(),
        ]);
        if (!active) return;
        setTenant(tenantPayload.tenant || null);
        setRegionalResidencyEnabled(
          (entitlementPayload.entitlements || []).some(
            (entitlement: { feature_code: string; enabled: boolean }) =>
              entitlement.feature_code === "regional_residency" &&
              entitlement.enabled,
          ),
        );
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load tenant settings.",
          );
        }
      } finally {
        if (active) setLoading(false);
      }
    }
    void loadSettings();
    return () => {
      active = false;
    };
  }, [auth.authenticated, auth]);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    const form = new FormData(event.currentTarget);
    setError("");
    setSaved(false);
    setSaving(true);
    try {
      requireApiSuccess(
        await fetch(apiUrl("/api/v1/tenants/current"), {
          method: "PATCH",
          headers: tenantHeaders(auth.getAccessToken(), tenantId || undefined),
          body: JSON.stringify({
            name: form.get("name"),
            country: form.get("country"),
            region: tenant?.primary_region || "",
            configuration: {
              ...tenant?.configuration,
              data_residency_region: regionalResidencyEnabled
                ? form.get("data_residency_region")
                : tenant?.configuration?.data_residency_region || "",
            },
          }),
        }),
        "Saving tenant settings",
      );
      setSaved(true);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to save tenant settings.",
      );
    } finally {
      setSaving(false);
    }
  }

  if (!tenant) {
    return (
      <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
        <TenantSwitcher />
        {!auth.authenticated ? (
          <p role="status" className="mt-8 text-slate-400">
            Sign in to configure tenant settings.
          </p>
        ) : error ? (
          <p role="alert" className="mt-8 text-rose-300">
            {error}
          </p>
        ) : loading ? (
          <p role="status" className="mt-8 text-slate-400">
            Loading tenant settings...
          </p>
        ) : (
          <p className="mt-8 text-slate-400">Select a tenant to configure.</p>
        )}
      </main>
    );
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-3xl">
        <TenantSwitcher />
        <h1 className="mt-6 text-3xl font-semibold">Tenant settings</h1>
        {error && (
          <p role="alert" className="mt-4 text-rose-300">
            {error}
          </p>
        )}
        <form
          onSubmit={save}
          className="mt-8 grid gap-4 rounded-xl border border-slate-800 bg-slate-900 p-6"
        >
          <label className="grid gap-2 text-sm">
            Company / tenant name
            <input
              name="name"
              defaultValue={tenant.name}
              required
              className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
            />
          </label>
          <label className="grid gap-2 text-sm">
            Primary country
            <input
              name="country"
              defaultValue={tenant.primary_country || ""}
              maxLength={2}
              className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
            />
          </label>
          <label className="grid gap-2 text-sm">
            Data residency region
            <input
              name="data_residency_region"
              defaultValue={
                typeof tenant.configuration?.data_residency_region === "string"
                  ? tenant.configuration.data_residency_region
                  : tenant.primary_region || ""
              }
              readOnly={!regionalResidencyEnabled}
              className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
            />
          </label>
          {!regionalResidencyEnabled && (
            <p className="text-sm text-slate-400">
              Changing the data residency region requires the regional residency
              entitlement.
            </p>
          )}
          <button
            disabled={saving}
            className="rounded-md bg-cyan-500 px-4 py-2 font-semibold text-slate-950 disabled:opacity-50"
          >
            Save settings
          </button>
          {saved && <p className="text-sm text-emerald-400">Settings saved.</p>}
        </form>
      </div>
    </main>
  );
}
