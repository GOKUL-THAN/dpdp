"use client";

import { useAuth } from "../components/auth-provider";

export default function Home() {
  const auth = useAuth();

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-16 text-slate-100">
      <section className="mx-auto max-w-5xl">
        <p className="mb-3 text-sm font-semibold uppercase tracking-[0.2em] text-cyan-400">
          GLOBAL PRIVACY OS
        </p>
        <h1 className="max-w-3xl text-4xl font-semibold leading-tight sm:text-6xl">
          Privacy operations infrastructure
        </h1>
        <p className="mt-6 max-w-2xl text-lg leading-8 text-slate-300">
          Development environment for regulatory intelligence, tenant isolation,
          privacy operations and regional data governance.
        </p>
        <div className="mt-6 flex flex-wrap gap-3">
          {auth.initializing ? (
            <span className="text-sm text-slate-400">Checking identity...</span>
          ) : auth.authenticated ? (
            <>
              <button
                className="rounded-lg bg-cyan-500 px-4 py-2 font-semibold text-slate-950"
                onClick={auth.openAccountConsole}
              >
                Manage account
              </button>
              <button
                className="rounded-lg border border-slate-700 px-4 py-2"
                onClick={auth.logout}
              >
                Logout
              </button>
            </>
          ) : (
            <>
              <button
                className="rounded-lg bg-cyan-500 px-4 py-2 font-semibold text-slate-950"
                onClick={auth.login}
              >
                Login
              </button>
              <button
                className="rounded-lg border border-slate-700 px-4 py-2"
                onClick={auth.register}
              >
                Register
              </button>
              <button
                className="rounded-lg px-4 py-2 text-cyan-300"
                onClick={auth.resetPassword}
              >
                Reset password
              </button>
            </>
          )}
        </div>
        {auth.authenticated && (
          <nav className="mt-6 flex flex-wrap gap-4 text-sm text-cyan-300">
            <a href="/dashboard">Dashboard</a>
            <a href="/inventory">Data inventory</a>
            <a href="/integrations">Integrations &amp; discovery</a>
            <a href="/workflows">Workflow automation</a>
            <a href="/privacy">Consent &amp; preferences</a>
            <a href="/notices">Privacy notices</a>
            <a href="/rights">Individual rights</a>
            <a href="/retention">Data retention</a>
            <a href="/deletion">Data deletion</a>
            <a href="/organizations">Organisations</a>
            <a href="/organizations/settings">Tenant settings</a>
            <a href="/organizations/register">Register tenant</a>
            <a href="/regulatory">Regulatory intelligence</a>
            <a href="/assistant">Privacy intelligence assistant</a>
            <a href="/policy">Policy simulator</a>
            <a href="/change-management">Change management</a>
          </nav>
        )}
        <div className="mt-10 grid gap-4 sm:grid-cols-3">
          {[
            ["Control plane", "Tenant, identity and policy"],
            ["Data plane", "Regional privacy operations"],
            ["API", "Versioned OpenAPI service"],
          ].map(([title, description]) => (
            <article
              key={title}
              className="rounded-2xl border border-slate-800 bg-slate-900 p-5"
            >
              <h2 className="font-semibold text-white">{title}</h2>
              <p className="mt-2 text-sm text-slate-400">{description}</p>
            </article>
          ))}
        </div>
      </section>
    </main>
  );
}
