// Minimal MiniCloud MSI client for a pod. It uses only the local sidecar;
// no certificate or long-lived secret is present in the application container.

const endpoint = process.env.IDENTITY_ENDPOINT || process.env.MSI_ENDPOINT || "http://127.0.0.1:42690/msi/token";
const headerName = process.env.IDENTITY_HEADER ? "X-IDENTITY-HEADER" : "Metadata";
const headerValue = process.env.IDENTITY_HEADER || process.env.MSI_SECRET || "true";
const clientId = process.env.MINICLOUD_CLIENT_ID || "";
const resource = process.env.MINICLOUD_RESOURCE || "api://minicloud/.default";

const url = new URL(endpoint);
url.searchParams.set("api-version", "2019-08-01");
url.searchParams.set("scope", resource);
if (clientId) url.searchParams.set("client_id", clientId);

const response = await fetch(url, {
  method: "POST",
  headers: { [headerName]: headerValue },
});
if (!response.ok) {
  throw new Error(`MSI token request failed: HTTP ${response.status}`);
}
const token = await response.json();
console.log(JSON.stringify({ tokenType: token.token_type, expiresIn: token.expires_in, clientId: token.client_id }));
