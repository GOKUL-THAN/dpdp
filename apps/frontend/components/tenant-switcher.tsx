"use client";

import { useEffect, useState } from "react";
import { useAuth } from "./auth-provider";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../lib/api";

type Tenant = { id: string; name: string; slug: string };

export function TenantSwitcher() {
  const auth = useAuth();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [tenantId, setTenantId] = useState(
    typeof window === "undefined"
      ? ""
      : window.localStorage.getItem("privacyos.tenantId") || "",
  );
  const [loading, setLoading] = useState(true);
  const [switching, setSwitching] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    async function loadTenants() {
      setLoading(true);
      setError("");
      try {
        const response = requireApiSuccess(
          await fetch(apiUrl("/api/v1/tenants"), {
            headers: tenantHeaders(auth.getAccessToken()),
          }),
          "Loading tenants",
        );
        const payload = await response.json();
        if (!active) return;
        setTenants(payload.tenants || []);
        if (!tenantId && payload.tenants?.length) {
          const first = payload.tenants[0];
          setTenantId(first.id);
          window.localStorage.setItem("privacyos.tenantId", first.id);
        }
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error ? cause.message : "Unable to load tenants.",
          );
        }
      } finally {
        if (active) setLoading(false);
      }
    }
    void loadTenants();
    return () => {
      active = false;
    };
  }, [auth.authenticated, auth, tenantId]);

  async function switchTenant(nextTenantId: string) {
    setError("");
    setSwitching(true);
    try {
      requireApiSuccess(
        await fetch(apiUrl("/api/v1/tenants/switch"), {
          method: "POST",
          headers: tenantHeaders(auth.getAccessToken()),
          body: JSON.stringify({ tenant_id: nextTenantId }),
        }),
        "Switching tenant",
      );
      setTenantId(nextTenantId);
      window.localStorage.setItem("privacyos.tenantId", nextTenantId);
      window.location.reload();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to switch tenants.",
      );
      setSwitching(false);
    }
  }

  if (!auth.authenticated) return null;
  return (
    <div>
      <label className="flex items-center gap-2 text-sm text-slate-300">
        <span>Tenant</span>
        <select
          value={tenantId}
          disabled={loading || switching || !tenants.length}
          onChange={(event) => switchTenant(event.target.value)}
          className="rounded-md border border-slate-700 bg-slate-900 px-3 py-2 text-white disabled:opacity-50"
        >
          {!tenants.length && (
            <option value="">
              {loading ? "Loading tenants..." : "No tenants available"}
            </option>
          )}
          {tenants.map((tenant) => (
            <option value={tenant.id} key={tenant.id}>
              {tenant.name}
            </option>
          ))}
        </select>
      </label>
      {error && (
        <p role="alert" className="mt-2 text-sm text-rose-300">
          {error}
        </p>
      )}
    </div>
  );
}
