import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ChangeManagementPage from "./page";

const { auth } = vi.hoisted(() => ({
  auth: {
    authenticated: true,
    getAccessToken: () => "test-token",
  },
}));

vi.mock("../../components/auth-provider", () => ({
  useAuth: () => auth,
}));

vi.mock("../../components/tenant-switcher", () => ({
  TenantSwitcher: () => null,
}));

describe("ChangeManagementPage", () => {
  beforeEach(() => {
    window.localStorage.setItem("privacyos.tenantId", "tenant-1");
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const path = String(input);
        const body = path.endsWith("/change/documents")
          ? { documents: [] }
          : path.endsWith("/change/impacts")
            ? { impacts: [] }
            : path.endsWith("/change/tasks")
              ? { tasks: [] }
              : path.endsWith("/change/alerts")
                ? { alerts: [] }
                : {};
        return {
          ok: true,
          status: 200,
          json: async () => body,
        };
      }),
    );
  });

  it("includes the selected tenant when saving a tenant-scoped AI draft", async () => {
    render(<ChangeManagementPage />);
    await screen.findByText("No documents are available.");

    fireEvent.change(screen.getAllByPlaceholderText("Change ID")[0], {
      target: { value: "change-1" },
    });
    fireEvent.change(
      screen.getByPlaceholderText("AI-assisted change summary"),
      {
        target: { value: "Draft summary requiring review." },
      },
    );
    const form = screen
      .getByRole("button", { name: "Save AI draft" })
      .closest("form");
    expect(form).not.toBeNull();
    if (form) fireEvent.submit(form);

    expect(
      await screen.findByText("AI summary saved as a draft for human review."),
    ).toBeInTheDocument();
    const call = vi
      .mocked(fetch)
      .mock.calls.find(([input]) =>
        String(input).endsWith("/api/v1/change/ai-summaries"),
      );
    expect(call?.[1]?.headers).toMatchObject({ "X-Tenant-ID": "tenant-1" });
  });
});
