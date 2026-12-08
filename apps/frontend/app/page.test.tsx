import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { AuthProvider } from "../components/auth-provider";
import Home from "./page";

vi.mock("../lib/keycloak", () => ({
  keycloak: {
    init: vi.fn().mockResolvedValue(false),
    login: vi.fn(),
    logout: vi.fn(),
    updateToken: vi.fn().mockResolvedValue(false),
    tokenParsed: undefined,
    realmAccess: { roles: [] },
  },
}));

describe("Home", () => {
  it("renders the infrastructure landing page", () => {
    render(
      <AuthProvider>
        <Home />
      </AuthProvider>,
    );
    expect(screen.getByText("GLOBAL PRIVACY OS")).toBeInTheDocument();
    expect(
      screen.getByText("Privacy operations infrastructure"),
    ).toBeInTheDocument();
  });
});
