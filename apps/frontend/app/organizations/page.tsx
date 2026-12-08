"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { useAuth } from "../../components/auth-provider";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { apiUrl, requireApiSuccess, tenantHeaders } from "../../lib/api";

type Organisation = {
  id: string;
  display_name: string;
  legal_name: string;
  industry_name?: string;
  country?: string;
};

type Branch = {
  id: string;
  name: string;
  country?: string;
};

type Department = {
  id: string;
  name: string;
  code?: string;
};

type Employee = {
  id: string;
  first_name?: string;
  last_name?: string;
  email: string;
};

export default function OrganisationsPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [branches, setBranches] = useState<Branch[]>([]);
  const [departments, setDepartments] = useState<Department[]>([]);
  const [employees, setEmployees] = useState<Employee[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  const headers = useCallback(() => {
    return tenantHeaders(
      auth.getAccessToken(),
      window.localStorage.getItem("privacyos.tenantId") || undefined,
    );
  }, [auth]);

  const loadOrganisationData = useCallback(
    async (organisationId: string) => {
      setSelectedId(organisationId);
      if (!organisationId) return;
      const suffix = `?organisation_id=${encodeURIComponent(organisationId)}`;
      const [branchResponse, departmentResponse, employeeResponse] =
        await Promise.all([
          fetch(apiUrl(`/api/v1/branches${suffix}`), { headers: headers() }),
          fetch(apiUrl(`/api/v1/departments${suffix}`), { headers: headers() }),
          fetch(apiUrl(`/api/v1/employees${suffix}`), { headers: headers() }),
        ]);
      const [branchPayload, departmentPayload, employeePayload] =
        await Promise.all([
          requireApiSuccess(branchResponse, "Loading branches").json(),
          requireApiSuccess(departmentResponse, "Loading departments").json(),
          requireApiSuccess(employeeResponse, "Loading employees").json(),
        ]);
      setBranches(branchPayload.branches || []);
      setDepartments(departmentPayload.departments || []);
      setEmployees(employeePayload.employees || []);
    },
    [headers],
  );

  useEffect(() => {
    if (!auth.authenticated) return;
    let active = true;
    async function load() {
      setLoading(true);
      setError("");
      try {
        const response = requireApiSuccess(
          await fetch(apiUrl("/api/v1/organisations"), { headers: headers() }),
          "Loading organisations",
        );
        const payload = await response.json();
        const list = payload.organisations || [];
        if (!active) return;
        setOrganisations(list);
        if (list.length) {
          await loadOrganisationData(list[0].id);
        } else {
          setSelectedId("");
          setBranches([]);
          setDepartments([]);
          setEmployees([]);
        }
      } catch (cause) {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Unable to load organisations.",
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
  }, [auth.authenticated, headers, loadOrganisationData]);

  async function selectOrganisation(organisationId: string) {
    setLoading(true);
    setError("");
    setMessage("");
    try {
      await loadOrganisationData(organisationId);
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to load organisation data.",
      );
    } finally {
      setLoading(false);
    }
  }

  async function addOrganisation(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(apiUrl("/api/v1/organisations"), {
          method: "POST",
          headers: headers(),
          body: JSON.stringify({
            legal_name: form.get("legal_name"),
            display_name: form.get("display_name"),
            industry_name: form.get("industry_name"),
            country: form.get("country"),
            jurisdiction_codes: [form.get("country")].filter(Boolean),
          }),
        }),
        "Creating organisation",
      );
      const payload = await response.json();
      setOrganisations((current) => [...current, payload.organisation]);
      setMessage("Organisation created.");
      formElement.reset();
    } catch (cause) {
      setError(
        cause instanceof Error
          ? cause.message
          : "Unable to create organisation.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function addBranch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(
          apiUrl(
            `/api/v1/branches?organisation_id=${encodeURIComponent(selectedId)}`,
          ),
          {
            method: "POST",
            headers: headers(),
            body: JSON.stringify({
              name: form.get("name"),
              code: form.get("code"),
              country: form.get("country"),
              active: true,
            }),
          },
        ),
        "Creating branch",
      );
      const payload = await response.json();
      setBranches((current) => [...current, payload.branch]);
      setMessage("Branch created.");
      formElement.reset();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to create branch.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function addDepartment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(
          apiUrl(
            `/api/v1/departments?organisation_id=${encodeURIComponent(selectedId)}`,
          ),
          {
            method: "POST",
            headers: headers(),
            body: JSON.stringify({
              name: form.get("name"),
              code: form.get("code"),
              active: true,
            }),
          },
        ),
        "Creating department",
      );
      const payload = await response.json();
      setDepartments((current) => [...current, payload.department]);
      setMessage("Department created.");
      formElement.reset();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to create department.",
      );
    } finally {
      setSaving(false);
    }
  }

  async function addEmployee(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(event.currentTarget);
    setSaving(true);
    setError("");
    setMessage("");
    try {
      const response = requireApiSuccess(
        await fetch(
          apiUrl(
            `/api/v1/employees?organisation_id=${encodeURIComponent(selectedId)}`,
          ),
          {
            method: "POST",
            headers: headers(),
            body: JSON.stringify({
              email: form.get("email"),
              first_name: form.get("first_name"),
              last_name: form.get("last_name"),
              job_title: form.get("job_title"),
              status: "invited",
            }),
          },
        ),
        "Inviting employee",
      );
      const payload = await response.json();
      setEmployees((current) => [...current, payload.employee]);
      setMessage("Employee invited.");
      formElement.reset();
    } catch (cause) {
      setError(
        cause instanceof Error ? cause.message : "Unable to invite employee.",
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-6xl">
        <div className="flex items-center justify-between">
          <h1 className="text-3xl font-semibold">Organisations</h1>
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
            Sign in to view organisations.
          </p>
        )}
        {auth.authenticated && loading && (
          <p role="status" className="mt-4 text-slate-400">
            Loading organisation data...
          </p>
        )}

        {organisations.length > 0 && (
          <select
            value={selectedId}
            onChange={(event) => selectOrganisation(event.target.value)}
            className="mt-6 rounded-md border border-slate-700 bg-slate-900 px-3 py-2"
          >
            {organisations.map((organisation) => (
              <option value={organisation.id} key={organisation.id}>
                {organisation.display_name}
              </option>
            ))}
          </select>
        )}

        <div className="mt-8 grid gap-6 lg:grid-cols-2">
          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Organisation hierarchy</h2>
            {!loading && organisations.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No organisations yet.
              </p>
            )}
            {organisations.map((organisation) => (
              <div
                key={organisation.id}
                className="mt-3 border-l border-slate-700 pl-4"
              >
                <p className="font-medium">{organisation.display_name}</p>
                <p className="text-sm text-slate-400">
                  {organisation.industry_name || "Industry not set"} ·{" "}
                  {organisation.country || "Country not set"}
                </p>
              </div>
            ))}
            <form onSubmit={addOrganisation} className="mt-5 grid gap-2">
              <input
                name="legal_name"
                required
                placeholder="Legal name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="display_name"
                required
                placeholder="Display name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="industry_name"
                placeholder="Industry"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="country"
                placeholder="Country code"
                maxLength={2}
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={saving}
                className="rounded-md bg-cyan-500 px-3 py-2 font-semibold text-slate-950 disabled:opacity-50"
              >
                Add organisation
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Branches</h2>
            {!loading && branches.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No branches for this organisation.
              </p>
            )}
            <ul className="mt-3 text-sm text-slate-300">
              {branches.map((branch) => (
                <li key={branch.id}>
                  {branch.name} · {branch.country || "No country"}
                </li>
              ))}
            </ul>
            <form onSubmit={addBranch} className="mt-4 grid gap-2">
              <input
                name="name"
                required
                placeholder="Branch name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="code"
                placeholder="Code"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="country"
                placeholder="Country code"
                maxLength={2}
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={!selectedId || saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Add branch
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Departments</h2>
            {!loading && departments.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No departments for this organisation.
              </p>
            )}
            <ul className="mt-3 text-sm text-slate-300">
              {departments.map((department) => (
                <li key={department.id}>
                  {department.name} · {department.code || "No code"}
                </li>
              ))}
            </ul>
            <form onSubmit={addDepartment} className="mt-4 grid gap-2">
              <input
                name="name"
                required
                placeholder="Department name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="code"
                placeholder="Code"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={!selectedId || saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Add department
              </button>
            </form>
          </section>

          <section className="rounded-xl border border-slate-800 bg-slate-900 p-5">
            <h2 className="font-semibold">Employees</h2>
            {!loading && employees.length === 0 && (
              <p className="mt-3 text-sm text-slate-400">
                No employees for this organisation.
              </p>
            )}
            <ul className="mt-3 text-sm text-slate-300">
              {employees.map((employee) => (
                <li key={employee.id}>
                  {employee.first_name} {employee.last_name} · {employee.email}
                </li>
              ))}
            </ul>
            <form onSubmit={addEmployee} className="mt-4 grid gap-2">
              <input
                name="email"
                type="email"
                required
                placeholder="Email"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="first_name"
                placeholder="First name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="last_name"
                placeholder="Last name"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <input
                name="job_title"
                placeholder="Job title"
                className="rounded-md border border-slate-700 bg-slate-950 px-3 py-2"
              />
              <button
                disabled={!selectedId || saving}
                className="rounded-md border border-slate-700 px-3 py-2 disabled:opacity-50"
              >
                Invite employee
              </button>
            </form>
          </section>
        </div>
      </div>
    </main>
  );
}
