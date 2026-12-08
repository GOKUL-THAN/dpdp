import Keycloak from "keycloak-js";

export const keycloak = new Keycloak({
  url: process.env.NEXT_PUBLIC_KEYCLOAK_URL || "http://localhost:8081",
  realm: process.env.NEXT_PUBLIC_KEYCLOAK_REALM || "global-privacy-os",
  clientId:
    process.env.NEXT_PUBLIC_KEYCLOAK_CLIENT_ID || "global-privacy-os-web",
});
