import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import IndividualRightsPortal from "./portal";

describe("IndividualRightsPortal", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("does not offer rights when the jurisdiction has no approved configuration", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({
        ok: true,
        json: async () => ({ rights: [] }),
      }),
    );
    render(
      <IndividualRightsPortal
        tenantId="00000000-0000-4000-8000-000000000001"
        organisationId="00000000-0000-4000-8000-000000000002"
      />,
    );

    fireEvent.change(
      screen.getByPlaceholderText("Country or configured region (e.g. US-CA)"),
      {
        target: { value: "US-CA" },
      },
    );

    await waitFor(() =>
      expect(
        screen.getByText(/No rights have been legally reviewed/),
      ).toBeInTheDocument(),
    );
    expect(
      screen.getByRole("button", { name: "Submit request" }),
    ).toBeDisabled();
  });
});
