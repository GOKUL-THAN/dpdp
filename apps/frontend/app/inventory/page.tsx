"use client";

import { FormEvent, useCallback, useEffect, useState } from "react";
import { TenantSwitcher } from "../../components/tenant-switcher";
import { useAuth } from "../../components/auth-provider";
import { apiUrl, tenantHeaders } from "../../lib/api";

type Organisation = { id: string; display_name?: string; legal_name?: string };
type Category = { code: string; name: string; sensitivity_default: string };
type ClassificationScheme = {
  id: string;
  jurisdiction_code: string;
  scheme_code: string;
  scheme_name: string;
  classification_levels: string[];
};
type Asset = {
  id: string;
  name: string;
  description?: string;
  asset_type: string;
  data_owner_subject?: string;
  source_system: string;
  storage_location?: string;
  storage_region?: string;
  processing_purpose?: string;
  legal_basis?: string;
  category_codes: string[];
  sensitivity: string;
  jurisdiction_codes: string[];
  jurisdiction_classifications: Record<string, string>;
  retention_period_days?: number;
  status: string;
};
type Summary = {
  asset_count: number;
  unclassified_count: number;
  sensitivity_counts: Record<string, number>;
  category_counts: Record<string, number>;
  jurisdiction_counts: Record<string, number>;
};
type Lineage = {
  id: string;
  from_asset_id: string;
  to_asset_id: string;
  relationship: string;
  description?: string;
};
type History = {
  id: string;
  new_sensitivity: string;
  classification_source: string;
  rationale?: string;
  created_at: string;
};

const sensitivities = [
  "unclassified",
  "public",
  "personal",
  "sensitive",
  "highly_sensitive",
];

export default function InventoryPage() {
  const auth = useAuth();
  const [organisations, setOrganisations] = useState<Organisation[]>([]);
  const [organisationId, setOrganisationId] = useState("");
  const [categories, setCategories] = useState<Category[]>([]);
  const [schemes, setSchemes] = useState<ClassificationScheme[]>([]);
  const [selectedSchemeId, setSelectedSchemeId] = useState("");
  const [assets, setAssets] = useState<Asset[]>([]);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [lineage, setLineage] = useState<Lineage[]>([]);
  const [history, setHistory] = useState<History[]>([]);
  const [selectedAsset, setSelectedAsset] = useState<Asset | null>(null);
  const [search, setSearch] = useState("");
  const [sensitivityFilter, setSensitivityFilter] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const requestHeaders = useCallback(() => {
    const tenantId = window.localStorage.getItem("privacyos.tenantId");
    return tenantHeaders(auth.getAccessToken(), tenantId || undefined);
  }, [auth]);

  const loadInventory = useCallback(async () => {
    if (!organisationId) return;
    const query = new URLSearchParams({ organisation_id: organisationId });
    if (search.trim()) query.set("q", search.trim());
    if (sensitivityFilter) query.set("sensitivity", sensitivityFilter);
    const headers = requestHeaders();
    const [assetsResponse, summaryResponse, lineageResponse, schemesResponse] =
      await Promise.all([
        fetch(apiUrl(`/api/v1/inventory/assets?${query}`), { headers }),
        fetch(
          apiUrl(
            `/api/v1/inventory/summary?organisation_id=${encodeURIComponent(organisationId)}`,
          ),
          { headers },
        ),
        fetch(
          apiUrl(
            `/api/v1/inventory/lineage?organisation_id=${encodeURIComponent(organisationId)}`,
          ),
          { headers },
        ),
        fetch(
          apiUrl(
            `/api/v1/inventory/classification-schemes?organisation_id=${encodeURIComponent(organisationId)}`,
          ),
          { headers },
        ),
      ]);
    if (
      !assetsResponse.ok ||
      !summaryResponse.ok ||
      !lineageResponse.ok ||
      !schemesResponse.ok
    ) {
      throw new Error("Unable to load the organisation inventory.");
    }
    const [assetPayload, summaryPayload, lineagePayload, schemePayload] =
      await Promise.all([
        assetsResponse.json(),
        summaryResponse.json(),
        lineageResponse.json(),
        schemesResponse.json(),
      ]);
    return {
      assets: assetPayload.assets || [],
      summary: summaryPayload,
      lineage: lineagePayload.lineage || [],
      schemes: schemePayload.schemes || [],
    };
  }, [organisationId, requestHeaders, search, sensitivityFilter]);

  const refresh = useCallback(async () => {
    const data = await loadInventory();
    if (!data) return;
    setAssets(data.assets);
    setSummary(data.summary);
    setLineage(data.lineage);
    setSchemes(data.schemes);
  }, [loadInventory]);

  useEffect(() => {
    if (!auth.authenticated) return;
    const headers = requestHeaders();
    Promise.all([
      fetch(apiUrl("/api/v1/organisations"), { headers }),
      fetch(apiUrl("/api/v1/inventory/categories"), { headers }),
    ])
      .then(async ([orgResponse, categoryResponse]) => {
        if (!orgResponse.ok || !categoryResponse.ok) {
          throw new Error("Unable to load organisation and category data.");
        }
        return Promise.all([orgResponse.json(), categoryResponse.json()]);
      })
      .then(([orgPayload, categoryPayload]) => {
        const orgs = orgPayload.organisations || [];
        setOrganisations(orgs);
        setCategories(categoryPayload.categories || []);
        setOrganisationId((current) => current || orgs[0]?.id || "");
      })
      .catch((cause: unknown) =>
        setError(
          cause instanceof Error ? cause.message : "Inventory setup failed.",
        ),
      );
  }, [auth.authenticated, requestHeaders]);

  useEffect(() => {
    if (!auth.authenticated || !organisationId) return;
    let active = true;
    loadInventory()
      .then((data) => {
        if (!active || !data) return;
        setAssets(data.assets);
        setSummary(data.summary);
        setLineage(data.lineage);
        setSchemes(data.schemes);
      })
      .catch((cause: unknown) => {
        if (active) {
          setError(
            cause instanceof Error
              ? cause.message
              : "Inventory refresh failed.",
          );
        }
      });
    return () => {
      active = false;
    };
  }, [auth.authenticated, organisationId, loadInventory]);

  async function createAsset(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    setError("");
    setNotice("");
    const form = new FormData(formElement);
    const response = await fetch(apiUrl("/api/v1/inventory/assets"), {
      method: "POST",
      headers: requestHeaders(),
      body: JSON.stringify({
        organisation_id: organisationId,
        name: form.get("name"),
        description: form.get("description"),
        asset_type: form.get("asset_type"),
        data_owner_subject: form.get("data_owner_subject"),
        source_system: form.get("source_system"),
        storage_location: form.get("storage_location"),
        storage_region: form.get("storage_region"),
        processing_purpose: form.get("processing_purpose"),
        legal_basis: form.get("legal_basis"),
        recipients: String(form.get("recipients") || "")
          .split(",")
          .map((recipient) => recipient.trim())
          .filter(Boolean),
        category_codes: form.getAll("category_codes"),
        sensitivity: form.get("sensitivity"),
        jurisdiction_codes: String(form.get("jurisdiction_codes") || "")
          .split(",")
          .map((code) => code.trim().toUpperCase())
          .filter(Boolean),
        retention_period_days: form.get("retention_period_days")
          ? Number(form.get("retention_period_days"))
          : null,
        retention_description: form.get("retention_description"),
      }),
    });
    if (!response.ok) {
      setError(
        "Asset registration failed. Check required fields and jurisdiction codes.",
      );
      return;
    }
    formElement.reset();
    setNotice("Asset registered.");
    await refresh();
  }

  async function updateClassification(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!selectedAsset) return;
    setError("");
    setNotice("");
    const form = new FormData(event.currentTarget);
    const selectedScheme = schemes.find(
      (scheme) => scheme.id === form.get("scheme_id"),
    );
    const jurisdiction = selectedScheme?.jurisdiction_code || "";
    const level = String(form.get("jurisdiction_classification") || "").trim();
    const classifications = { ...selectedAsset.jurisdiction_classifications };
    if (jurisdiction) {
      classifications[jurisdiction] = selectedScheme
        ? `${selectedScheme.scheme_code}:${level}`
        : level;
    }
    const response = await fetch(
      apiUrl(
        `/api/v1/inventory/assets/${selectedAsset.id}/classification?organisation_id=${encodeURIComponent(organisationId)}`,
      ),
      {
        method: "PATCH",
        headers: requestHeaders(),
        body: JSON.stringify({
          sensitivity: form.get("sensitivity"),
          jurisdiction_classifications: classifications,
          category_codes: String(form.get("category_codes") || "")
            .split(",")
            .map((code) => code.trim())
            .filter(Boolean),
          classification_source: "manual_review",
          rationale: form.get("rationale"),
        }),
      },
    );
    if (!response.ok) {
      setError(
        "Classification update failed. Confirm the jurisdiction code and category codes.",
      );
      return;
    }
    const payload = await response.json();
    setSelectedAsset(payload.asset);
    setNotice("Classification updated and history recorded.");
    await Promise.all([refresh(), loadHistory(selectedAsset.id)]);
  }

  async function createClassificationScheme(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    const form = new FormData(formElement);
    const response = await fetch(
      apiUrl("/api/v1/inventory/classification-schemes"),
      {
        method: "POST",
        headers: requestHeaders(),
        body: JSON.stringify({
          organisation_id: organisationId,
          jurisdiction_code: String(form.get("jurisdiction_code") || "")
            .trim()
            .toUpperCase(),
          scheme_code: form.get("scheme_code"),
          scheme_name: form.get("scheme_name"),
          classification_levels: String(form.get("classification_levels") || "")
            .split(",")
            .map((level) => level.trim())
            .filter(Boolean),
          category_mappings: {},
        }),
      },
    );
    if (!response.ok) {
      setError(
        "Classification scheme could not be saved. Check its jurisdiction and unique levels.",
      );
      return;
    }
    formElement.reset();
    setNotice("Organisation classification scheme saved.");
    await refresh();
  }

  async function loadHistory(assetId: string) {
    const response = await fetch(
      apiUrl(
        `/api/v1/inventory/assets/${assetId}/history?organisation_id=${encodeURIComponent(organisationId)}`,
      ),
      { headers: requestHeaders() },
    );
    if (!response.ok) {
      setError("Unable to load classification history.");
      return;
    }
    const payload = await response.json();
    setHistory(payload.history || []);
  }

  async function addLineage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const formElement = event.currentTarget;
    setError("");
    const form = new FormData(formElement);
    const response = await fetch(
      apiUrl(
        `/api/v1/inventory/lineage?organisation_id=${encodeURIComponent(organisationId)}`,
      ),
      {
        method: "POST",
        headers: requestHeaders(),
        body: JSON.stringify({
          from_asset_id: form.get("from_asset_id"),
          to_asset_id: form.get("to_asset_id"),
          relationship: form.get("relationship"),
          description: form.get("description"),
        }),
      },
    );
    if (!response.ok) {
      setError(
        "Unable to save lineage. Choose two different assets in this organisation.",
      );
      return;
    }
    formElement.reset();
    await refresh();
  }

  function exportInventory() {
    const query = new URLSearchParams({ organisation_id: organisationId });
    if (search.trim()) query.set("q", search.trim());
    if (sensitivityFilter) query.set("sensitivity", sensitivityFilter);
    fetch(apiUrl(`/api/v1/inventory/export.csv?${query}`), {
      headers: requestHeaders(),
    })
      .then(async (response) => {
        if (!response.ok) throw new Error("Inventory export failed.");
        const blob = await response.blob();
        const objectURL = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = objectURL;
        link.download = "data-inventory.csv";
        link.click();
        URL.revokeObjectURL(objectURL);
      })
      .catch((cause: unknown) =>
        setError(cause instanceof Error ? cause.message : "Export failed."),
      );
  }

  const labelForAsset = (id: string) =>
    assets.find((asset) => asset.id === id)?.name || id;

  return (
    <main className="min-h-screen bg-slate-950 px-6 py-10 text-slate-100">
      <div className="mx-auto max-w-7xl">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p className="text-sm uppercase tracking-widest text-cyan-400">
              Privacy operations
            </p>
            <h1 className="mt-2 text-3xl font-semibold">
              Personal data inventory
            </h1>
          </div>
          <TenantSwitcher />
        </header>

        <section className="mt-6 flex flex-wrap items-center gap-3">
          <label className="text-sm text-slate-300">
            Organisation
            <select
              className="ml-3 rounded border border-slate-700 bg-slate-900 p-2"
              value={organisationId}
              onChange={(event) => {
                setOrganisationId(event.target.value);
                setSelectedAsset(null);
                setSelectedSchemeId("");
                setHistory([]);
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
            onClick={exportInventory}
          >
            Export filtered CSV
          </button>
        </section>

        {error && (
          <p
            role="alert"
            className="mt-4 rounded border border-red-800 bg-red-950 p-3 text-red-200"
          >
            {error}
          </p>
        )}
        {notice && <p className="mt-4 text-emerald-300">{notice}</p>}

        <section className="mt-6 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {[
            ["Assets", summary?.asset_count ?? 0],
            ["Unclassified", summary?.unclassified_count ?? 0],
            [
              "Categories in use",
              Object.keys(summary?.category_counts || {}).length,
            ],
            [
              "Jurisdictions",
              Object.keys(summary?.jurisdiction_counts || {}).length,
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

        <section className="mt-8 grid gap-6 lg:grid-cols-[minmax(0,1.5fr)_minmax(320px,1fr)]">
          <div className="space-y-6">
            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <h2 className="text-xl font-semibold">Register data asset</h2>
              <form
                onSubmit={createAsset}
                className="mt-4 grid gap-3 sm:grid-cols-2"
              >
                <input
                  required
                  name="name"
                  placeholder="Asset name"
                  className="field"
                />
                <input
                  name="asset_type"
                  placeholder="Asset type (dataset, application...)"
                  className="field"
                />
                <input
                  required
                  name="source_system"
                  placeholder="Source system"
                  className="field"
                />
                <input
                  name="data_owner_subject"
                  placeholder="Owner subject / team"
                  className="field"
                />
                <input
                  name="storage_location"
                  placeholder="Storage location"
                  className="field"
                />
                <input
                  name="storage_region"
                  placeholder="Storage region"
                  className="field"
                />
                <input
                  name="processing_purpose"
                  placeholder="Processing purpose"
                  className="field"
                />
                <input
                  name="legal_basis"
                  placeholder="Legal basis (organisation-defined)"
                  className="field"
                />
                <input
                  name="recipients"
                  placeholder="Recipients, comma-separated"
                  className="field"
                />
                <input
                  name="jurisdiction_codes"
                  placeholder="Jurisdictions, e.g. IN, EU"
                  className="field"
                />
                <input
                  name="retention_period_days"
                  type="number"
                  min="0"
                  placeholder="Retention (days)"
                  className="field"
                />
                <input
                  name="retention_description"
                  placeholder="Retention description"
                  className="field"
                />
                <select
                  name="sensitivity"
                  defaultValue="unclassified"
                  className="field"
                >
                  {sensitivities.map((value) => (
                    <option key={value}>{value}</option>
                  ))}
                </select>
                <textarea
                  name="description"
                  placeholder="Description"
                  className="field sm:col-span-2"
                />
                <fieldset className="sm:col-span-2">
                  <legend className="mb-2 text-sm text-slate-300">
                    Personal data categories
                  </legend>
                  <div className="flex flex-wrap gap-3">
                    {categories.map((category) => (
                      <label
                        key={category.code}
                        className="flex items-center gap-2 text-sm"
                      >
                        <input
                          type="checkbox"
                          name="category_codes"
                          value={category.code}
                        />
                        {category.name}
                      </label>
                    ))}
                  </div>
                </fieldset>
                <button className="rounded bg-cyan-500 px-4 py-2 font-semibold text-slate-950 sm:col-span-2">
                  Register asset
                </button>
              </form>
            </article>

            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <h2 className="text-xl font-semibold">
                Jurisdiction classification schemes
              </h2>
              <p className="mt-2 text-sm text-slate-400">
                Define organisation-specific labels. These schemes are not
                statements of legal requirements.
              </p>
              <form
                onSubmit={createClassificationScheme}
                className="mt-4 grid gap-3 sm:grid-cols-2"
              >
                <input
                  required
                  name="jurisdiction_code"
                  maxLength={2}
                  placeholder="Jurisdiction code (e.g. IN)"
                  className="field"
                />
                <input
                  required
                  name="scheme_code"
                  placeholder="Scheme key"
                  className="field"
                />
                <input
                  required
                  name="scheme_name"
                  placeholder="Scheme name"
                  className="field"
                />
                <input
                  required
                  name="classification_levels"
                  placeholder="Levels, comma-separated"
                  className="field"
                />
                <button className="rounded border border-cyan-700 px-3 py-2 text-cyan-300 sm:col-span-2">
                  Save classification scheme
                </button>
              </form>
              <ul className="mt-4 space-y-2 text-sm">
                {schemes.map((scheme) => (
                  <li
                    key={scheme.id}
                    className="border-t border-slate-800 pt-2"
                  >
                    {scheme.jurisdiction_code} · {scheme.scheme_name}
                    <p className="text-slate-400">
                      {scheme.classification_levels.join(" / ")}
                    </p>
                  </li>
                ))}
              </ul>
            </article>

            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <h2 className="text-xl font-semibold">Assets</h2>
                <div className="flex gap-2">
                  <input
                    value={search}
                    onChange={(event) => setSearch(event.target.value)}
                    placeholder="Search inventory"
                    className="field"
                    aria-label="Search inventory"
                  />
                  <select
                    value={sensitivityFilter}
                    onChange={(event) =>
                      setSensitivityFilter(event.target.value)
                    }
                    className="field"
                    aria-label="Filter by sensitivity"
                  >
                    <option value="">All sensitivity</option>
                    {sensitivities.map((value) => (
                      <option key={value}>{value}</option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="mt-4 overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead className="text-slate-400">
                    <tr>
                      <th className="p-2">Asset</th>
                      <th className="p-2">Categories</th>
                      <th className="p-2">Classification</th>
                      <th className="p-2">Source / region</th>
                      <th className="p-2">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {assets.map((asset) => (
                      <tr key={asset.id} className="border-t border-slate-800">
                        <td className="p-2">
                          <strong>{asset.name}</strong>
                          <p className="text-slate-400">
                            {asset.processing_purpose}
                          </p>
                        </td>
                        <td className="p-2">
                          {asset.category_codes.join(", ") || "—"}
                        </td>
                        <td className="p-2">
                          {asset.sensitivity}
                          <p className="text-slate-400">
                            {asset.jurisdiction_codes.join(", ")}
                          </p>
                        </td>
                        <td className="p-2">
                          {asset.source_system}
                          <p className="text-slate-400">
                            {asset.storage_region || asset.storage_location}
                          </p>
                        </td>
                        <td className="p-2">
                          <button
                            className="text-cyan-300 underline"
                            onClick={() => {
                              setSelectedAsset(asset);
                              const schemeCode = Object.values(
                                asset.jurisdiction_classifications || {},
                              )[0]?.split(":")[0];
                              setSelectedSchemeId(
                                schemes.find(
                                  (scheme) => scheme.scheme_code === schemeCode,
                                )?.id || "",
                              );
                              loadHistory(asset.id).catch(() =>
                                setError(
                                  "Unable to load classification history.",
                                ),
                              );
                            }}
                          >
                            Classify / history
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {assets.length === 0 && (
                  <p className="p-4 text-slate-400">
                    No assets match this view.
                  </p>
                )}
              </div>
            </article>
          </div>

          <div className="space-y-6">
            {selectedAsset && (
              <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
                <h2 className="text-xl font-semibold">
                  Classify: {selectedAsset.name}
                </h2>
                <p className="mt-2 text-sm text-slate-400">
                  Jurisdiction labels are organisation-configured
                  classifications, not legal determinations.
                </p>
                <form
                  key={`${selectedAsset.id}-${selectedAsset.sensitivity}`}
                  onSubmit={updateClassification}
                  className="mt-4 grid gap-3"
                >
                  <select
                    name="sensitivity"
                    defaultValue={selectedAsset.sensitivity}
                    className="field"
                  >
                    {sensitivities.map((value) => (
                      <option key={value}>{value}</option>
                    ))}
                  </select>
                  <select
                    name="scheme_id"
                    className="field"
                    value={selectedSchemeId}
                    onChange={(event) =>
                      setSelectedSchemeId(event.target.value)
                    }
                  >
                    <option value="">No jurisdiction scheme</option>
                    {schemes.map((scheme) => (
                      <option key={scheme.id} value={scheme.id}>
                        {scheme.jurisdiction_code} · {scheme.scheme_name}
                      </option>
                    ))}
                  </select>
                  <select
                    name="jurisdiction_classification"
                    className="field"
                    defaultValue=""
                  >
                    <option value="">Choose configured level</option>
                    {schemes
                      .find((scheme) => scheme.id === selectedSchemeId)
                      ?.classification_levels.map((level) => (
                        <option key={level} value={level}>
                          {level}
                        </option>
                      ))}
                  </select>
                  <input
                    name="category_codes"
                    defaultValue={selectedAsset.category_codes.join(",")}
                    placeholder="Category codes, comma-separated"
                    className="field"
                  />
                  <textarea
                    required
                    name="rationale"
                    placeholder="Classification rationale"
                    className="field"
                  />
                  <button className="rounded bg-cyan-500 px-3 py-2 font-semibold text-slate-950">
                    Save classification
                  </button>
                </form>
                <h3 className="mt-5 font-semibold">Classification history</h3>
                <ul className="mt-2 space-y-2 text-sm">
                  {history.map((item) => (
                    <li
                      key={item.id}
                      className="border-t border-slate-800 pt-2"
                    >
                      {item.new_sensitivity} · {item.classification_source}
                      <p className="text-slate-400">
                        {item.rationale} ·{" "}
                        {new Date(item.created_at).toLocaleString()}
                      </p>
                    </li>
                  ))}
                </ul>
              </article>
            )}
            <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
              <h2 className="text-xl font-semibold">Data flows and lineage</h2>
              <form onSubmit={addLineage} className="mt-4 grid gap-3">
                <select
                  required
                  name="from_asset_id"
                  className="field"
                  defaultValue=""
                >
                  <option value="" disabled>
                    Source asset
                  </option>
                  {assets.map((asset) => (
                    <option key={asset.id} value={asset.id}>
                      {asset.name}
                    </option>
                  ))}
                </select>
                <select
                  required
                  name="to_asset_id"
                  className="field"
                  defaultValue=""
                >
                  <option value="" disabled>
                    Destination asset
                  </option>
                  {assets.map((asset) => (
                    <option key={asset.id} value={asset.id}>
                      {asset.name}
                    </option>
                  ))}
                </select>
                <input
                  name="relationship"
                  defaultValue="derived_from"
                  placeholder="Relationship"
                  className="field"
                />
                <input
                  name="description"
                  placeholder="Flow description"
                  className="field"
                />
                <button className="rounded border border-cyan-700 px-3 py-2 text-cyan-300">
                  Add data flow
                </button>
              </form>
              <ul className="mt-4 space-y-2 text-sm">
                {lineage.map((item) => (
                  <li key={item.id} className="border-t border-slate-800 pt-2">
                    {labelForAsset(item.from_asset_id)} →{" "}
                    {labelForAsset(item.to_asset_id)}
                    <p className="text-slate-400">
                      {item.relationship}: {item.description}
                    </p>
                  </li>
                ))}
              </ul>
            </article>
            {summary && (
              <article className="rounded-xl border border-slate-800 bg-slate-900 p-5">
                <h2 className="text-xl font-semibold">
                  Classification overview
                </h2>
                <ul className="mt-3 space-y-2 text-sm">
                  {Object.entries(summary.sensitivity_counts || {}).map(
                    ([key, count]) => (
                      <li key={key} className="flex justify-between">
                        <span>{key}</span>
                        <span>{count}</span>
                      </li>
                    ),
                  )}
                </ul>
              </article>
            )}
          </div>
        </section>
      </div>
    </main>
  );
}
