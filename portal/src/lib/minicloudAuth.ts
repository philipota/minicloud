// Petit SDK OIDC/OAuth2 pour MiniCloud Identity : découverte, Authorization Code + PKCE,
// refresh token, userinfo, révocation et introspection.

export type MiniCloudAuthConfig = {
  issuer: string;
  clientId: string;
  clientSecret?: string;
  redirectUri?: string;
  scopes?: string[];
  fetchImpl?: typeof fetch;
};

export type MiniCloudDiscovery = {
  issuer: string;
  authorization_endpoint: string;
  token_endpoint: string;
  userinfo_endpoint: string;
  jwks_uri: string;
  revocation_endpoint?: string;
  introspection_endpoint?: string;
};

export type MiniCloudTokens = {
  access_token: string;
  token_type?: string;
  expires_in?: number;
  id_token?: string;
  refresh_token?: string;
  scope?: string;
};

function base64Url(bytes: Uint8Array): string {
  let binary = "";
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export async function createPkcePair(): Promise<{ verifier: string; challenge: string }> {
  const random = new Uint8Array(32);
  crypto.getRandomValues(random);
  const verifier = base64Url(random);
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(verifier));
  return { verifier, challenge: base64Url(new Uint8Array(digest)) };
}

export class MiniCloudAuthClient {
  private readonly config: MiniCloudAuthConfig;
  private readonly fetcher: typeof fetch;
  private discoveryCache: MiniCloudDiscovery | null = null;

  constructor(config: MiniCloudAuthConfig) {
    this.config = { ...config, issuer: config.issuer.replace(/\/+$/, "") };
    this.fetcher = config.fetchImpl ?? fetch.bind(globalThis);
  }

  async discovery(): Promise<MiniCloudDiscovery> {
    if (this.discoveryCache) return this.discoveryCache;
    const response = await this.fetcher(`${this.config.issuer}/.well-known/openid-configuration`, {
      headers: { Accept: "application/json" },
    });
    if (!response.ok) throw new Error(`Découverte OIDC impossible (HTTP ${response.status})`);
    this.discoveryCache = (await response.json()) as MiniCloudDiscovery;
    return this.discoveryCache;
  }

  async buildAuthorizeUrl(params: {
    state: string;
    verifier: string;
    nonce?: string;
    scopes?: string[];
  }): Promise<string> {
    const discovery = await this.discovery();
    const url = new URL(discovery.authorization_endpoint);
    const scopes = params.scopes ?? this.config.scopes ?? ["openid", "profile", "email", "groups"];
    const challenge = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(params.verifier));
    url.searchParams.set("client_id", this.config.clientId);
    if (this.config.redirectUri) url.searchParams.set("redirect_uri", this.config.redirectUri);
    url.searchParams.set("response_type", "code");
    url.searchParams.set("scope", scopes.join(" "));
    url.searchParams.set("state", params.state);
    if (params.nonce) url.searchParams.set("nonce", params.nonce);
    url.searchParams.set("code_challenge", base64Url(new Uint8Array(challenge)));
    url.searchParams.set("code_challenge_method", "S256");
    return url.toString();
  }

  private async postForm(endpoint: string, values: Record<string, string>, accessToken?: string): Promise<Record<string, unknown>> {
    const headers: Record<string, string> = {
      "Content-Type": "application/x-www-form-urlencoded",
      Accept: "application/json",
    };
    if (accessToken) headers.Authorization = `Bearer ${accessToken}`;
    const response = await this.fetcher(endpoint, {
      method: "POST",
      headers,
      body: new URLSearchParams(values).toString(),
    });
    const text = await response.text();
    let data: Record<string, unknown> = {};
    if (text) {
      try { data = JSON.parse(text) as Record<string, unknown>; } catch { data = { raw: text }; }
    }
    if (!response.ok) {
      const err = data.error as { message?: string } | undefined;
      throw new Error(err?.message || `MiniCloud Identity : HTTP ${response.status}`);
    }
    return data;
  }

  async exchangeCode(params: { code: string; verifier: string; redirectUri?: string }): Promise<MiniCloudTokens> {
    const discovery = await this.discovery();
    const form: Record<string, string> = {
      grant_type: "authorization_code",
      code: params.code,
      client_id: this.config.clientId,
    };
    form["code_verifier"] = params.verifier;
    const redirectUri = params.redirectUri ?? this.config.redirectUri;
    if (redirectUri) form.redirect_uri = redirectUri;
    if (this.config.clientSecret) form["client_secret"] = this.config.clientSecret;
    return (await this.postForm(discovery.token_endpoint, form)) as unknown as MiniCloudTokens;
  }

  async refresh(refreshToken: string): Promise<MiniCloudTokens> {
    const discovery = await this.discovery();
    const form: Record<string, string> = {
      grant_type: "refresh_token",
      client_id: this.config.clientId,
    };
    form["refresh_token"] = refreshToken;
    if (this.config.clientSecret) form["client_secret"] = this.config.clientSecret;
    return (await this.postForm(discovery.token_endpoint, form)) as unknown as MiniCloudTokens;
  }

  async clientCredentials(scopes?: string[]): Promise<MiniCloudTokens> {
    if (!this.config.clientSecret) throw new Error("clientSecret requis pour client_credentials");
    const discovery = await this.discovery();
    const form: Record<string, string> = {
      grant_type: "client_credentials",
      client_id: this.config.clientId,
      scope: (scopes ?? this.config.scopes ?? ["api://minicloud/all"]).join(" "),
    };
    form["client_secret"] = this.config.clientSecret;
    return (await this.postForm(discovery.token_endpoint, form)) as unknown as MiniCloudTokens;
  }

  async userInfo(accessToken: string): Promise<Record<string, unknown>> {
    const discovery = await this.discovery();
    const response = await this.fetcher(discovery.userinfo_endpoint, {
      headers: { Authorization: `Bearer ${accessToken}`, Accept: "application/json" },
    });
    if (!response.ok) throw new Error(`userinfo : HTTP ${response.status}`);
    return (await response.json()) as Record<string, unknown>;
  }

  async revoke(token: string): Promise<void> {
    const discovery = await this.discovery();
    if (!discovery.revocation_endpoint) throw new Error("revocation_endpoint absent");
    await this.postForm(discovery.revocation_endpoint, { token });
  }

  async introspect(token: string): Promise<Record<string, unknown>> {
    const discovery = await this.discovery();
    if (!discovery.introspection_endpoint) throw new Error("introspection_endpoint absent");
    return this.postForm(discovery.introspection_endpoint, { token });
  }
}
