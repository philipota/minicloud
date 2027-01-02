// MiniCloud runtime helpers: serviceConnectors and MSI token acquisition.
import { readFile } from "node:fs/promises";

const connectorsFile = process.env.MINICLOUD_SERVICE_CONNECTORS_FILE || "/run/minicloud/service-connectors.json";

export async function serviceConnectors() {
  try {
    return JSON.parse(await readFile(connectorsFile, "utf8"));
  } catch {
    return {};
  }
}

export async function msiCredential(resource) {
  const endpoint = process.env.IDENTITY_ENDPOINT || process.env.MSI_ENDPOINT || "";
  const header = process.env.IDENTITY_HEADER || process.env.MSI_SECRET || "";
  if (!endpoint || !header) throw new Error("MSI endpoint absent");
  const url = new URL(endpoint);
  url.searchParams.set("resource", resource);
  url.searchParams.set("api-version", "2019-08-01");
  const response = await fetch(url, { headers: { Secret: header, Metadata: "true" } });
  if (!response.ok) throw new Error(`MSI HTTP ${response.status}`);
  return response.json();
}
