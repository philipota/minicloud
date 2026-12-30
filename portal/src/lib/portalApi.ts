export class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, message: string, code = "") {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

export type PortalApiOptions = {
  fetchImpl?: typeof fetch;
  getToken?: () => string;
  getCsrf?: () => string;
  onUnauthorized?: () => void;
};

export class PortalApi {
  private fetchImpl: typeof fetch;
  private getToken: () => string;
  private getCsrf: () => string;
  private onUnauthorized?: () => void;

  constructor(options: PortalApiOptions = {}) {
    this.fetchImpl = options.fetchImpl ?? fetch.bind(globalThis);
    this.getToken = options.getToken ?? (() => "");
    this.getCsrf = options.getCsrf ?? (() => "");
    this.onUnauthorized = options.onUnauthorized;
  }

  private async request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers || {});
    const bearerValue = this.getToken();
    if (bearerValue) headers.set("Authorization", `Bearer ${bearerValue}`);
    const method = (init.method || "GET").toUpperCase();
    if (method !== "GET" && method !== "HEAD") {
      const csrf = this.getCsrf();
      if (csrf) headers.set("X-CSRF-Token", csrf);
    }
    if (init.body && !headers.has("Content-Type")) headers.set("Content-Type", "application/json");
    const response = await this.fetchImpl(path, { ...init, cache: "no-store", headers });
    if (response.status === 401) {
      this.onUnauthorized?.();
      throw new ApiError(401, "Session expirée", "unauthenticated");
    }
    const text = await response.text();
    let data: any = null;
    if (text) {
      try { data = JSON.parse(text); } catch { data = text; }
    }
    if (!response.ok) {
      const code = data?.error?.code || "";
      const message = data?.error?.message || `Erreur HTTP ${response.status}`;
      throw new ApiError(response.status, message, code);
    }
    return data as T;
  }

  get<T = any>(path: string, init?: RequestInit): Promise<T> { return this.request<T>(path, init); }
  post<T = any>(path: string, body?: any): Promise<T> { return this.request<T>(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) }); }
  put<T = any>(path: string, body?: any): Promise<T> { return this.request<T>(path, { method: "PUT", body: body === undefined ? undefined : JSON.stringify(body) }); }
  patch<T = any>(path: string, body?: any): Promise<T> { return this.request<T>(path, { method: "PATCH", body: body === undefined ? undefined : JSON.stringify(body) }); }
  putHeaders<T = any>(path: string, body: any, headers: Record<string, string>): Promise<T> { return this.request<T>(path, { method: "PUT", body: JSON.stringify(body), headers }); }
  postHeaders<T = any>(path: string, body: any, headers: Record<string, string>): Promise<T> { return this.request<T>(path, { method: "POST", body: body === undefined || body === null ? undefined : JSON.stringify(body), headers }); }
  del<T = any>(path: string): Promise<T> { return this.request<T>(path, { method: "DELETE" }); }
  delHeaders<T = any>(path: string, headers: Record<string, string>): Promise<T> { return this.request<T>(path, { method: "DELETE", headers }); }
  async text(path: string): Promise<string> {
    const headers = new Headers();
    const bearerValue = this.getToken();
    if (bearerValue) headers.set("Authorization", `Bearer ${bearerValue}`);
    const response = await this.fetchImpl(path, { headers });
    if (!response.ok) throw new ApiError(response.status, `Erreur HTTP ${response.status}`);
    return response.text();
  }
}
