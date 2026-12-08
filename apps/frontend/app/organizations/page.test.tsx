import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import OrganisationsPage from "./page";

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

describe("OrganisationsPage", () => {
  beforeEach(() => {
    window.localStorage.setItem("privacyos.tenantId", "tenant-1");
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({ organisations: [] }),
        })
        .mockResolvedValueOnce({
          ok: false,
          status: 403,
        }),
    );
  });

  it("shows failed organisation creation instead of silently ignoring it", async () => {
    const { container } = render(<OrganisationsPage />);
    await screen.findByText("No organisations yet.");

    fireEvent.change(screen.getByPlaceholderText("Legal name"), {
      target: { value: "Example Legal Name" },
    });
    fireEvent.change(screen.getByPlaceholderText("Display name"), {
      target: { value: "Example" },
    });
    const form = container.querySelector("form");
    expect(form).not.toBeNull();
    if (form) fireEvent.submit(form);

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Creating organisation failed (HTTP 403).",
    );
  });
});
