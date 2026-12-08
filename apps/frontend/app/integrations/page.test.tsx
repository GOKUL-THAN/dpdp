import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import IntegrationsPage from "./page";

vi.mock("../../components/auth-provider", () => ({
  useAuth: () => ({
    authenticated: true,
    getAccessToken: () => "test-token",
  }),
}));

vi.mock("../../components/tenant-switcher", () => ({
  TenantSwitcher: () => null,
}));

describe("Enterprise integrations", () => {
  beforeEach(() => {
    window.localStorage.setItem("privacyos.tenantId", "tenant-1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith("/api/v1/organisations")) {
          return {
            ok: true,
            json: async () => ({
              organisations: [{ id: "org-1", legal_name: "Example Org" }],
            }),
          } as Response;
        }
        if (url.endsWith("/api/v1/integrations/connector-types")) {
          return {
            ok: true,
            json: async () => ({
              connector_types: ["postgresql", "mongodb"],
              built_in_adapter_types: ["postgresql"],
            }),
          } as Response;
        }
        if (url.includes("/api/v1/integrations/connectors")) {
          return {
            ok: true,
            json: async () => ({ connectors: [] }),
          } as Response;
        }
        if (url.includes("/api/v1/integrations/discovery/runs")) {
          return {
            ok: true,
            json: async () => ({ runs: [] }),
          } as Response;
        }
        return { ok: true, json: async () => ({}) } as Response;
      }),
    );
  });

  it("registers scheduled metadata discovery with secret references, not credential values", async () => {
    render(<IntegrationsPage />);

    await screen.findByRole("option", { name: "Example Org" });
    expect(screen.getByRole("option", { name: "MongoDB (agent plugin required)" })).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("Connector name"), {
      target: { value: "Production database" },
    });
    fireEvent.change(screen.getByLabelText("Provider"), {
      target: { value: "postgresql" },
    });
    fireEvent.change(screen.getByLabelText("Source system label"), {
      target: { value: "customer-data" },
    });
    fireEvent.change(screen.getByLabelText("Secret-manager reference"), {
      target: { value: "vault://kv/data/customer/postgres" },
    });
    fireEvent.change(screen.getByLabelText("Assigned agent subject IDs (comma-separated)"), {
      target: { value: "agent-1" },
    });

    fireEvent.click(screen.getByRole("button", { name: "Register connector" }));
    await waitFor(() => {
      const request = vi.mocked(fetch).mock.calls.find(
        ([url, init]) =>
          String(url).endsWith("/api/v1/integrations/connectors") &&
          init?.method === "POST",
      );
      expect(request).toBeDefined();
      const body = JSON.parse(String(request?.[1]?.body));
      expect(body.credential_reference).toBe("vault://kv/data/customer/postgres");
      expect(body.permissions).toContain("read_metadata");
      expect(body.permissions).toContain("read_schema");
      expect(body).not.toHaveProperty("password");
    });
  });
});
