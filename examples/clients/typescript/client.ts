// MiniCloud API client example (Node.js 22+ with built-in fetch and TypeScript).
//
// Run with: node --experimental-strip-types client.ts
// Required: MINICLOUD_CLIENT_ID, MINICLOUD_CLIENT_SECRET
// Optional: MINICLOUD_URL, MINICLOUD_TENANT

interface TokenResponse {
  access_token: string;
  token_type?: string;
  expires_in?: number;
}

interface MeResponse {
  uid: string;
  kind: string;
  tenantUid: string;
  name?: string;
}

interface Project {
  uid: string;
  name: string;
}

interface ListResponse<T> {
  items: T[];
}

function env(name: string, fallback: string): string {
  const value = process.env[name]?.trim();
  return value ? value : fallback;
}

async function requestJson<T>(url: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: {
      Accept: "application/json",
      ...(init.headers ?? {}),
    },
  });
  const text = await response.text();
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}: ${text.trim()}`);
  }
  return (text ? JSON.parse(text) : {}) as T;
}

async function main(): Promise<void> {
  const baseUrl = env("MINICLOUD_URL", "http://127.0.0.1:8443").replace(/\/+$/, "");
  const tenant = env("MINICLOUD_TENANT", "acme");
  const clientId = process.env.MINICLOUD_CLIENT_ID?.trim() ?? "";
  const clientSecret = process.env.MINICLOUD_CLIENT_SECRET?.trim() ?? "";
  if (!clientId || !clientSecret) {
    console.error("MINICLOUD_CLIENT_ID et MINICLOUD_CLIENT_SECRET sont requis");
    process.exitCode = 2;
    return;
  }

  const token = await requestJson<TokenResponse>(`${baseUrl}/api/v1/auth/token`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ clientId, clientSecret }),
  });
  if (!token.access_token) {
    throw new Error("réponse d'authentification sans access_token");
  }
  const authHeaders = { Authorization: `Bearer ${token.access_token}` };

  const me = await requestJson<MeResponse>(`${baseUrl}/api/v1/me`, {
    headers: authHeaders,
  });
  const projects = await requestJson<ListResponse<Project>>(
    `${baseUrl}/api/v1/tenants/${encodeURIComponent(tenant)}/projects`,
    { headers: authHeaders },
  );
  const catalog = await requestJson<ListResponse<unknown>>(`${baseUrl}/api/v1/catalog`, {
    headers: authHeaders,
  });

  const summary = {
    principal: {
      uid: me.uid,
      kind: me.kind,
      tenantUid: me.tenantUid,
      name: me.name ?? "",
    },
    projects: projects.items.map((item) => item.name),
    catalogCount: catalog.items.length,
  };
  console.log(JSON.stringify(summary, null, 2));
}

main().catch((error: unknown) => {
  console.error("Erreur MiniCloud:", error instanceof Error ? error.message : String(error));
  process.exitCode = 1;
});
