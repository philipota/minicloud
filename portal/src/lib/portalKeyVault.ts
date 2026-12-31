export type KeyVaultPermissions = {
  read: boolean;
  write: boolean;
  reveal: boolean;
};

export type KeyVaultInventoryItem = {
  uid: string;
  name: string;
  kind: string;
  source?: string;
  namespace?: string;
  version?: number;
  keyVersion?: number;
  keyFingerprint?: string;
  createdBy?: string;
  updatedBy?: string;
  createdAt?: number;
  updatedAt?: number;
  secretCount?: number;
  keyCount?: number;
  certificateCount?: number;
  permissions?: Partial<KeyVaultPermissions>;
  resource?: {
    uid: string;
    name: string;
    project?: string;
    resourceGroup?: string;
    projectUid?: string;
    resourceGroupUid?: string;
  };
};

/** Build the unified vault inventory path (metadata only, never values). */
export function keyVaultInventoryPath(tenantName: string, suffix = ""): string {
  return `/api/v1/tenants/${encodeURIComponent(tenantName)}/keyvault/vaults${suffix}`;
}

/**
 * Azure-compatible data-plane path token. Normal vault names stay readable in
 * URLs; names that cannot be represented safely as a single path segment (for
 * example legacy platform names containing "/") fall back to the stable UID.
 */
export function keyVaultPathToken(vault: Partial<KeyVaultInventoryItem> | null | undefined): string {
  const name = String(vault?.name ?? "").trim();
  const uid = String(vault?.uid ?? "").trim();
  if (name && !name.includes("/")) return name;
  return uid || name;
}

function apiVersionSuffix(apiVersion: string): string {
  return `?api-version=${encodeURIComponent(apiVersion || "7.4")}`;
}

export function keyVaultCollectionPath(
  vault: Partial<KeyVaultInventoryItem>,
  resource: "secrets" | "keys" | "certificates",
  apiVersion = "7.4",
): string {
  return `/api/v1/keyvault/${encodeURIComponent(keyVaultPathToken(vault))}/${resource}${apiVersionSuffix(apiVersion)}`;
}

export function keyVaultItemPath(
  vault: Partial<KeyVaultInventoryItem>,
  resource: "secrets" | "keys" | "certificates",
  name: string,
  options: { version?: string; versions?: boolean; policy?: boolean; apiVersion?: string } = {},
): string {
  const base = `/api/v1/keyvault/${encodeURIComponent(keyVaultPathToken(vault))}/${resource}/${encodeURIComponent(name)}`;
  let path = base;
  if (options.versions) path += "/versions";
  else if (options.policy) path += "/policy";
  else if (options.version) path += `/${encodeURIComponent(options.version)}`;
  return `${path}${apiVersionSuffix(options.apiVersion || "7.4")}`;
}

export function keyVaultPermissions(
  vault: Partial<KeyVaultInventoryItem> | null | undefined,
  appPermissions: Record<string, boolean> | null | undefined,
): KeyVaultPermissions {
  const serverPermissions = vault?.permissions;
  if (serverPermissions && typeof serverPermissions === "object") {
    return {
      read: serverPermissions.read === true,
      write: serverPermissions.write === true,
      reveal: serverPermissions.reveal === true,
    };
  }
  return {
    read: appPermissions?.vaultRead === true,
    write: appPermissions?.vaultWrite === true,
    reveal: appPermissions?.vaultReveal === true,
  };
}

export function vaultTypeLabel(kind: string | undefined): string {
  switch (String(kind || "").toLowerCase()) {
    case "platform": return "Plateforme";
    case "resource": return "Ressource";
    case "internal": return "Interne";
    default: return kind ? String(kind) : "Coffre";
  }
}

export function vaultCounts(vault: Partial<KeyVaultInventoryItem> | null | undefined) {
  return {
    secrets: Number(vault?.secretCount ?? 0),
    keys: Number(vault?.keyCount ?? 0),
    certificates: Number(vault?.certificateCount ?? 0),
  };
}

export function vaultResourcePath(vault: Partial<KeyVaultInventoryItem> | null | undefined): string {
  if (vault?.kind !== "resource") return "";
  const uid = String(vault?.resource?.uid || vault?.uid || "");
  return uid ? `/resources/${encodeURIComponent(uid)}` : "";
}

function safeDecode(value: string): string {
  try { return decodeURIComponent(value); } catch { return value; }
}

/** Extract the logical item name from an Azure-compatible list entry. */
export function keyVaultItemName(
  item: any,
  resource: "secrets" | "keys" | "certificates",
): string {
  if (typeof item?.name === "string" && item.name.trim()) return item.name.trim();
  const raw = String((resource === "keys" ? item?.kid : item?.id) || (resource === "keys" ? item?.id : item?.kid) || "");
  const clean = raw.split(/[?#]/)[0];
  const segments = clean.split("/").filter(Boolean);
  if (segments.length < 2) return "";
  return safeDecode(segments[segments.length - 2] || "");
}

/** Extract the version segment from an Azure-compatible list entry. */
export function keyVaultItemVersion(item: any): string {
  const raw = String(item?.kid || item?.id || "").split(/[?#]/)[0];
  const segments = raw.split("/").filter(Boolean);
  return segments.length ? safeDecode(segments[segments.length - 1] || "") : "";
}

export function formatVaultTime(value: number | string | null | undefined): string {
  if (value === null || value === undefined || value === "") return "—";
  const date = typeof value === "number" ? new Date(value * 1000) : new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString("fr-FR");
}

/** Names accepted by the Azure-compatible KeyVault data plane. */
export function keyVaultNameValid(name: string): boolean {
  return /^[A-Za-z0-9-]{1,127}$/.test(String(name || "").trim());
}

/** Secret names: strict Azure grammar for resource vaults, legacy/extended
 * grammar (api_key, client_secret, db.password, slash-separated internal names)
 * for platform and internal vaults. */
export function keyVaultSecretNameValid(
  name: string,
  vault: Partial<KeyVaultInventoryItem> | null | undefined,
): boolean {
  const raw = String(name ?? "");
  const kind = String(vault?.kind || "").toLowerCase();
  if (kind === "platform" || kind === "internal") {
    if (!raw || raw !== raw.trim() || raw.length > 128) return false;
    if (/[\x00-\x1f\x7f\\]/.test(raw)) return false;
    if (raw.startsWith("/") || raw.endsWith("/") || raw.includes("//")) return false;
    return raw.split("/").every((segment) => segment !== "" && segment !== "." && segment !== "..");
  }
  return keyVaultNameValid(raw);
}

export function parseDnsNames(raw: string): string[] {
  return Array.from(new Set(String(raw || "")
    .split(/[\s,;]+/)
    .map((part) => part.trim())
    .filter(Boolean)));
}

/**
 * Keep only role assignments that actually apply to a vault: tenant-wide
 * assignments, ancestor project/resource-group scopes for resource vaults,
 * the resource scope itself, and explicit vault_secret bindings for the vault.
 */
export function filterVaultAssignments(
  vault: Partial<KeyVaultInventoryItem> | null | undefined,
  assignments: any[] | null | undefined,
): any[] {
  if (!vault || !Array.isArray(assignments)) return [];
  const uid = String(vault.uid || "");
  const kind = String(vault.kind || "");
  const resource = vault.resource;
  return assignments.filter((assignment) => {
    if (!assignment || typeof assignment !== "object") return false;
    const scopeType = String(assignment.scopeType || "");
    const scopeUid = String(assignment.scopeUid || "");
    if (scopeType === "tenant") return true;
    if (scopeType === "vault_secret") {
      return !!uid && (scopeUid === uid || scopeUid.startsWith(`${uid}/`));
    }
    if (kind !== "resource") return false;
    if (scopeType === "resource") return scopeUid === uid || (!!resource?.uid && scopeUid === resource.uid);
    if (scopeType === "project") return !!resource?.projectUid && scopeUid === resource.projectUid;
    if (scopeType === "resource_group" || scopeType === "resourceGroup") {
      return !!resource?.resourceGroupUid && scopeUid === resource.resourceGroupUid;
    }
    return false;
  });
}

export function vaultKindBadgeTone(kind: string | undefined): string {
  switch (String(kind || "").toLowerCase()) {
    case "platform": return "ok";
    case "resource": return "info";
    case "internal": return "warn";
    default: return "";
  }
}
