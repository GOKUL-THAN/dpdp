import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import AssistantPage from "./page";

const { assistantAuth } = vi.hoisted(() => ({
  assistantAuth: {
    authenticated: true,
    roles: ["assistant-user"],
    getAccessToken: () => "test-token",
  },
}));

vi.mock("../../components/auth-provider", () => ({
  useAuth: () => assistantAuth,
}));

vi.mock("../../components/tenant-switcher", () => ({
  TenantSwitcher: () => null,
}));

describe("Privacy intelligence assistant", () => {
  beforeEach(() => {
    window.localStorage.setItem("privacyos.tenantId", "tenant-1");
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        organisations: [{ id: "org-1", legal_name: "Example Org" }],
      }),
    });
    vi.stubGlobal("fetch", fetchMock);
  });

  it("requires explicit provider-processing confirmation and renders returned legal citation metadata", async () => {
    render(<AssistantPage />);

    await screen.findByRole("option", { name: "Example Org" });
    fireEvent.change(screen.getByLabelText("Organisation"), {
      target: { value: "org-1" },
    });
    fireEvent.change(screen.getByLabelText("Question"), {
      target: { value: "Summarise the applicable requirement." },
    });

    const submit = screen.getByRole("button", { name: "Ask assistant" });
    expect(submit).toBeDisabled();
    fireEvent.click(screen.getByRole("checkbox"));
    expect(submit).toBeEnabled();

    const fetchMock = vi.mocked(fetch);
    fetchMock.mockResolvedValueOnce({
      ok: true,
      json: async () => ({
        answer: {
          status: "draft",
          task: "regulatory_research",
          response: "Advisory answer.",
          citations: [{
            id: "source-1",
            title: "Privacy Act",
            source_type: "official_legal",
            excerpt: "Reviewed official provision.",
            official: true,
            jurisdiction: "IN",
            regulation: "Privacy Act",
            legal_provision: "Section 5",
            official_source_url: "https://example.test/act",
            effective_date: "2025-01-01",
            verification_date: "2025-02-01",
            issuing_authority: "Official Authority",
          }],
          confidence: "medium",
          confidence_note: "Uncalibrated model estimate.",
          limitations: ["Human review is required."],
          requires_human_review: true,
          execution_performed: false,
          model: "test-model",
        },
      }),
    } as Response);

    fireEvent.click(submit);
    expect(await screen.findByText("Advisory answer.")).toBeInTheDocument();
    expect(screen.getByText("Section 5")).toBeInTheDocument();
    expect(screen.getByText("2025-02-01")).toBeInTheDocument();
    const askCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith("/api/v1/assistant/ask"));
    expect(askCall).toBeDefined();
    expect(JSON.parse(String(askCall?.[1]?.body)).confirm_external_processing).toBe(true);
    await waitFor(() => expect(screen.getByText(/No approval or operation was performed/)).toBeInTheDocument());
  });
});
