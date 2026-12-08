export function apiUrl(path: string) {
  const base = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8080";
  return `${base}${path}`;
}

export function tenantHeaders(token?: string, tenantId?: string) {
  return {
    Accept: "application/json",
    "Content-Type": "application/json",
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
    ...(tenantId ? { "X-Tenant-ID": tenantId } : {}),
  };
}

export function requireApiSuccess(response: Response, action: string) {
  if (!response.ok) {
    throw new Error(`${action} failed (HTTP ${response.status}).`);
  }
  return response;
}
