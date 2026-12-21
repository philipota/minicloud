export interface User {
  username: string;
  name?: string;
  email?: string;
  groups?: string[];
  is_admin: boolean;
}

export interface MeResponse {
  user: User;
  csrf_token: string;
  passkeys_url: string;
}

export interface Service {
  id: string;
  name: string;
  description?: string;
  category?: string;
  url_public?: string;
  url_internal?: string;
  health_url?: string;
  unit?: string;
  protected?: boolean;
  tags?: string[];
  version?: number;
  created_at?: string;
  updated_at?: string;
}

export interface ServiceDetail extends Service {
  protected?: boolean;
}

export interface StatusResult {
  id: string;
  status: "up" | "down" | "unknown";
  http_status?: number;
  latency_ms?: number;
  checked_at?: string;
  error?: string;
}

export interface StatusSnapshot {
  checked_at: string;
  items: StatusResult[];
}

export interface CPUInfo {
  percent: number;
  count: number;
  load1: number;
  load5: number;
  load15: number;
}

export interface MemoryInfo {
  total_bytes: number;
  used_bytes: number;
  available_bytes: number;
  percent: number;
  swap_total_bytes: number;
  swap_used_bytes: number;
  swap_percent: number;
}

export interface DiskInfo {
  label: string;
  path: string;
  mount: string;
  filesystem: string;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
  percent: number;
}

export interface SystemInfo {
  hostname: string;
  timestamp: string;
  uptime_seconds: number;
  cpu: CPUInfo;
  memory: MemoryInfo;
  disks: DiskInfo[];
}

export interface UnitStatus {
  unit: string;
  load_state: string;
  active_state: string;
  sub_state: string;
  unit_file_state: string;
  main_pid: number;
  exec_main_code: number;
}

export interface UnitList {
  units: UnitStatus[];
}

export interface LogsResult {
  unit: string;
  lines: string[];
}

export interface ActionResult {
  unit: string;
  action: string;
  force?: boolean;
  result: string;
  ok: boolean;
}

export interface ArchLayer {
  id: string;
  label: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface ArchNode {
  id: string;
  label: string;
  subtitle: string;
  layer: string;
  role: string;
  url_public: string;
  url_internal: string;
  unit: string;
  service_id: string;
  service_exists: boolean;
  health_id: string;
  health_label: string;
  health_class: string;
  unit_label: string;
  unit_class: string;
  unit_active: boolean;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface ArchEdge {
  from: string;
  to: string;
  label: string;
  kind: string;
  path: string;
  mid_x: number;
  mid_y: number;
}

export interface ArchitectureData {
  width: number;
  height: number;
  layers: ArchLayer[];
  nodes: ArchNode[];
  edges: ArchEdge[];
}

export interface IdentityProviderInfo {
  name: string;
  issuer: string;
  admin_group: string;
  passkeys_url: string;
  auth_methods: string[];
}

export interface IdentityDirectoryInfo {
  provider: string;
  configured: boolean;
  url?: string;
}

export interface IdentityResponse {
  provider: IdentityProviderInfo;
  user: User;
  role: "admin" | "viewer";
  groups: string[];
  directory: IdentityDirectoryInfo;
}

export interface DirectoryGroupRef {
  id: number;
  display_name: string;
}

export interface DirectoryMember {
  id: string;
  email?: string;
  display_name: string;
}

export interface DirectoryUser {
  id: string;
  email?: string;
  display_name: string;
  first_name?: string;
  last_name?: string;
  groups: DirectoryGroupRef[];
  is_admin: boolean;
}

export interface DirectoryGroup {
  id: number;
  display_name: string;
  members: DirectoryMember[];
  is_admin_group: boolean;
}

export interface DirectoryListResponse<T> {
  items: T[];
  total: number;
}

export interface APIErrorEnvelope {
  error?: {
    code?: string;
    message?: string;
    fields?: Record<string, string>;
  };
}

export class ApiError extends Error {
  status: number;
  code: string;
  fields?: Record<string, string>;

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.fields = fields;
  }
}

let unauthorizedHandler = () => {
  if (typeof window !== "undefined") {
    window.location.assign("/auth/login");
  }
};

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler;
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  const response = await fetch(path, {
    ...init,
    credentials: "same-origin",
    headers,
  });

  if (response.status === 401) {
    unauthorizedHandler();
    throw new ApiError(401, "unauthorized", "Session expirée");
  }

  let payload: unknown = null;
  const contentType = response.headers.get("Content-Type") || "";
  if (contentType.includes("application/json")) {
    payload = await response.json();
  } else {
    const text = await response.text();
    payload = text ? { error: { code: `http_${response.status}`, message: text } } : null;
  }

  if (!response.ok) {
    const envelope = (payload || {}) as APIErrorEnvelope;
    const code = envelope.error?.code || `http_${response.status}`;
    const message = envelope.error?.message || `Erreur HTTP ${response.status}`;
    throw new ApiError(response.status, code, message, envelope.error?.fields);
  }

  return payload as T;
}

export interface ApiJSONOptions {
  method?: "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  csrf?: string;
}

export async function apiJSON<T>(path: string, options: ApiJSONOptions = {}): Promise<T> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (options.csrf) headers["X-CSRF-Token"] = options.csrf;
  return apiFetch<T>(path, {
    method: options.method || "POST",
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  });
}

export function getMe(): Promise<MeResponse> {
  return apiFetch<MeResponse>("/api/v1/me");
}

export async function logout(csrf: string): Promise<void> {
  const response = await fetch("/auth/logout", {
    method: "POST",
    credentials: "same-origin",
    redirect: "manual",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ csrf }).toString(),
  });
  // A manual redirect returns an opaque redirect (status 0) in the browser or
  // a 303 response in tests/mocks. Both mean the server accepted the logout.
  if (response.type === "opaqueredirect" || response.status < 400) {
    return;
  }
  throw new ApiError(response.status, "logout_failed", "Impossible de se déconnecter");
}

export function errorMessage(error: unknown, fallback = "Une erreur est survenue."): string {
  if (error instanceof ApiError) return error.message || fallback;
  if (error instanceof Error && error.message) return error.message;
  return fallback;
}
