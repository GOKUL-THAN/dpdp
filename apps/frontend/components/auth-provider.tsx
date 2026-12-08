"use client";

import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { keycloak } from "../lib/keycloak";

type AuthContextValue = {
  authenticated: boolean;
  initializing: boolean;
  username?: string;
  email?: string;
  roles: string[];
  login: () => Promise<void>;
  register: () => Promise<void>;
  logout: () => Promise<void>;
  resetPassword: () => void;
  openAccountConsole: () => void;
  getAccessToken: () => string | undefined;
};

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [authenticated, setAuthenticated] = useState(false);
  const [initializing, setInitializing] = useState(true);
  const [username, setUsername] = useState<string>();
  const [email, setEmail] = useState<string>();
  const [roles, setRoles] = useState<string[]>([]);

  useEffect(() => {
    keycloak
      .init({
        onLoad: "check-sso",
        pkceMethod: "S256",
        checkLoginIframe: true,
        silentCheckSsoRedirectUri:
          typeof window === "undefined"
            ? undefined
            : `${window.location.origin}/silent-check-sso.html`,
      })
      .then((isAuthenticated) => {
        setAuthenticated(isAuthenticated);
        setUsername(keycloak.tokenParsed?.preferred_username);
        setEmail(keycloak.tokenParsed?.email);
        setRoles(keycloak.realmAccess?.roles || []);
      })
      .finally(() => setInitializing(false));

    keycloak.onAuthSuccess = () => setAuthenticated(true);
    keycloak.onAuthLogout = () => setAuthenticated(false);
  }, []);

  useEffect(() => {
    if (!authenticated) return;
    const interval = window.setInterval(() => {
      keycloak.updateToken(30).catch(() => keycloak.login());
    }, 20_000);
    return () => window.clearInterval(interval);
  }, [authenticated]);

  const value = useMemo<AuthContextValue>(
    () => ({
      authenticated,
      initializing,
      username,
      email,
      roles,
      login: () =>
        keycloak.login({
          redirectUri: window.location.origin,
        }),
      register: () =>
        keycloak.login({
          action: "register",
          redirectUri: window.location.origin,
        }),
      logout: () =>
        keycloak.logout({
          redirectUri: window.location.origin,
        }),
      resetPassword: () => {
        const issuer = keycloak.authServerUrl || "http://localhost:8081";
        const realm = keycloak.realm || "global-privacy-os";
        const clientId = keycloak.clientId || "global-privacy-os-web";
        const redirectUri = encodeURIComponent(window.location.origin);
        window.open(
          `${issuer}/realms/${realm}/login-actions/reset-credentials?client_id=${encodeURIComponent(clientId)}&redirect_uri=${redirectUri}`,
          "_self",
        );
      },
      openAccountConsole: () => {
        const issuer = keycloak.authServerUrl || "http://localhost:8081";
        const realm = keycloak.realm || "global-privacy-os";
        window.open(`${issuer}/realms/${realm}/account/`, "_self");
      },
      getAccessToken: () => keycloak.token,
    }),
    [authenticated, email, initializing, roles, username],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  const value = useContext(AuthContext);
  if (!value) throw new Error("useAuth must be used within AuthProvider");
  return value;
}
