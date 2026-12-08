#!/usr/bin/env bash
set -euo pipefail

: "${APP_URL:?APP_URL is required}"
: "${API_URL:?API_URL is required}"
: "${KEYCLOAK_URL:?KEYCLOAK_URL is required}"
: "${KEYCLOAK_REALM:=global-privacy-os}"

for url in "$APP_URL" "$API_URL" "$KEYCLOAK_URL"; do
  case "$url" in
    https://*) ;;
    *) echo "Deployment endpoints must use HTTPS." >&2; exit 1 ;;
  esac
done

app_url="${APP_URL%/}"
api_url="${API_URL%/}"
keycloak_url="${KEYCLOAK_URL%/}"

curl --silent --show-error --fail --connect-timeout 5 --max-time 20 "$app_url/" >/dev/null
curl --silent --show-error --fail --connect-timeout 5 --max-time 20 "$api_url/health/live" >/dev/null
curl --silent --show-error --fail --connect-timeout 5 --max-time 20 "$api_url/health/ready" >/dev/null
status="$(curl --silent --show-error --fail --connect-timeout 5 --max-time 20 "$api_url/api/v1/status")"
printf '%s' "$status" | grep -q '"status":"operational"'
curl --silent --show-error --fail --connect-timeout 5 --max-time 20 \
  "$keycloak_url/realms/$KEYCLOAK_REALM/.well-known/openid-configuration" >/dev/null

echo "Application, API liveness/readiness, status, and OIDC discovery checks passed."
