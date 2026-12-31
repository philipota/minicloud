const PASSWORD_FIELD = "password";

export type MeetPayloadResult = {
  payload: Record<string, any>;
  error: string;
};

function parseExpiresInMinutes(raw: unknown, fallback = 60): { value: number; error: string } {
  if (raw === undefined || raw === null || (typeof raw === "string" && raw.trim() === "")) {
    return { value: fallback, error: "" };
  }
  const value = typeof raw === "number" ? raw : Number(String(raw).trim());
  if (!Number.isInteger(value) || value < 5 || value > 480) {
    return { value: 0, error: "La durée de la réunion doit être un entier compris entre 5 et 480 minutes." };
  }
  return { value, error: "" };
}

function parseMaxParticipants(raw: unknown): { value: number; present: boolean; error: string } {
  if (raw === undefined || raw === null || (typeof raw === "string" && raw.trim() === "")) {
    return { value: 0, present: false, error: "" };
  }
  const value = typeof raw === "number" ? raw : Number(String(raw).trim());
  if (!Number.isInteger(value) || value < 1) {
    return { value: 0, present: false, error: "Le nombre maximal de participants doit être un entier positif." };
  }
  return { value, present: true, error: "" };
}

export function buildMeetCreatePayload(input: any = {}): MeetPayloadResult {
  const title = String(input?.title ?? "").trim();
  if (!title) return { payload: {}, error: "Le titre de la réunion est requis." };
  if (title.length > 255) return { payload: {}, error: "Le titre de la réunion est limité à 255 caractères." };

  const expires = parseExpiresInMinutes(input?.expiresInMinutes, 60);
  if (expires.error) return { payload: {}, error: expires.error };

  const max = parseMaxParticipants(input?.maxParticipants);
  if (max.error) return { payload: {}, error: max.error };

  const payload: Record<string, any> = {
    title,
    lobby: input?.lobby !== false,
    expiresInMinutes: expires.value,
  };
  const password = String(input?.password ?? "");
  if (password.trim() !== "") {
    if (password.length > 256) return { payload: {}, error: "Le mot de passe de la réunion est limité à 256 caractères." };
    payload[PASSWORD_FIELD] = password;
  }
  if (max.present) payload.maxParticipants = max.value;
  return { payload, error: "" };
}

export function buildMeetPatchPayload(input: any = {}): MeetPayloadResult {
  const payload: Record<string, any> = {};

  if (input?.title !== undefined) {
    const title = String(input.title ?? "").trim();
    if (!title) return { payload: {}, error: "Le titre de la réunion est requis." };
    if (title.length > 255) return { payload: {}, error: "Le titre de la réunion est limité à 255 caractères." };
    payload.title = title;
  }

  if (input?.lobby !== undefined) payload.lobby = !!input.lobby;

  if (input?.expiresInMinutes !== undefined && input?.expiresInMinutes !== null && String(input.expiresInMinutes).trim() !== "") {
    const expires = parseExpiresInMinutes(input.expiresInMinutes, 60);
    if (expires.error) return { payload: {}, error: expires.error };
    payload.expiresInMinutes = expires.value;
  }

  const password = String(input?.password ?? "");
  const clearPassword = !!input?.clearPassword;
  if (clearPassword && password.trim() !== "") {
    return { payload: {}, error: "Indiquez soit un nouveau mot de passe, soit l'option effacer, pas les deux." };
  }
  if (clearPassword) {
    payload[PASSWORD_FIELD] = "";
  } else if (password.trim() !== "") {
    if (password.length > 256) return { payload: {}, error: "Le mot de passe de la réunion est limité à 256 caractères." };
    payload[PASSWORD_FIELD] = password;
  }

  if (Object.keys(payload).length === 0) return { payload: {}, error: "Aucune modification demandée." };
  return { payload, error: "" };
}

export type SecretRequestScope = {
  tenantUid?: unknown;
  tenantName?: unknown;
  subscriptionUid?: unknown;
  principalUid?: unknown;
  routeName?: unknown;
  routeService?: unknown;
  routeUid?: unknown;
  serviceId?: unknown;
};

export type SecretRequestCapture = {
  epoch: number;
  scope: Required<{ [K in keyof SecretRequestScope]: string }>;
};

function normalizeSecretScope(scope: SecretRequestScope = {}): SecretRequestCapture["scope"] {
  return {
    tenantUid: String(scope.tenantUid ?? ""),
    tenantName: String(scope.tenantName ?? ""),
    subscriptionUid: String(scope.subscriptionUid ?? ""),
    principalUid: String(scope.principalUid ?? ""),
    routeName: String(scope.routeName ?? ""),
    routeService: String(scope.routeService ?? ""),
    routeUid: String(scope.routeUid ?? ""),
    serviceId: String(scope.serviceId ?? ""),
  };
}

export class SecretRequestGuard {
  epoch = 0;

  invalidate(): number {
    this.epoch += 1;
    return this.epoch;
  }

  capture(scope: SecretRequestScope = {}): SecretRequestCapture {
    return { epoch: this.epoch, scope: normalizeSecretScope(scope) };
  }

  isCurrent(captured: SecretRequestCapture | null | undefined, scope: SecretRequestScope = {}): boolean {
    if (!captured || captured.epoch !== this.epoch) return false;
    const current = normalizeSecretScope(scope);
    const expected = captured.scope;
    return expected.tenantUid === current.tenantUid
      && expected.tenantName === current.tenantName
      && expected.subscriptionUid === current.subscriptionUid
      && expected.principalUid === current.principalUid
      && expected.routeName === current.routeName
      && expected.routeService === current.routeService
      && expected.routeUid === current.routeUid
      && expected.serviceId === current.serviceId;
  }

  applyIfCurrent(captured: SecretRequestCapture | null | undefined, scope: SecretRequestScope, apply: () => void): boolean {
    if (!this.isCurrent(captured, scope)) return false;
    apply();
    return true;
  }
}

export type MeetEditDraftInput = {
  title?: unknown;
  lobby?: unknown;
  password?: unknown;
  clearPassword?: unknown;
  expiresInMinutes?: unknown;
  expiryEdited?: unknown;
};

export function buildMeetEditDraft(input: MeetEditDraftInput = {}): Record<string, any> {
  const draft: Record<string, any> = {
    title: input.title,
    lobby: input.lobby,
    [PASSWORD_FIELD]: input.password,
    clearPassword: !!input.clearPassword,
  };
  if (input.expiryEdited) draft.expiresInMinutes = input.expiresInMinutes;
  return draft;
}

export type NormalizedChatCredential = {
  jid: string;
  username: string;
  localpart: string;
  domain: string;
  server: string;
  clientPort: number;
  directTls: boolean;
  password: string;
  portalUrl: string;
  webUrl: string;
  websocketUrl: string;
  boshUrl: string;
  issuedAt: string;
};

export function normalizeChatCredential(raw: any = {}): NormalizedChatCredential {
  const jid = String(raw?.jid || "").trim();
  const jidParts = jid.split("@");
  const domain = String(raw?.domain || "").trim() || (jidParts.length > 1 ? jidParts[1].trim() : "");
  const server = String(raw?.server || "").trim() || domain;
  const localpart = String(raw?.localpart || "").trim() || (jidParts.length > 1 ? jidParts[0] : "");
  const username = String(raw?.username || "").trim() || localpart;
  const portNumber = Number(raw?.clientPort);
  const clientPort = Number.isInteger(portNumber) && portNumber > 0 && portNumber <= 65535 ? portNumber : 5223;
  const webUrl = String(raw?.webUrl || "").trim();
  const portalUrl = String(raw?.portalUrl || "").trim() || webUrl;
  return {
    jid,
    username,
    localpart,
    domain,
    server,
    clientPort,
    directTls: raw?.directTls !== false,
    password: String(raw?.password || ""),
    portalUrl,
    webUrl,
    websocketUrl: String(raw?.websocketUrl || "").trim(),
    boshUrl: String(raw?.boshUrl || "").trim(),
    issuedAt: String(raw?.issuedAt || "").trim(),
  };
}

export function formatSnikketAndroidInstructions(raw: any = {}): string {
  const credential = normalizeChatCredential(raw);
  return [
    "Application mobile XMPP (Snikket Android) — configuration manuelle :",
    "1. Installez Snikket puis choisissez une connexion manuelle.",
    `2. JID : ${credential.jid}`,
    `3. Serveur : ${credential.server}`,
    `4. Port : ${credential.clientPort}`,
    `5. TLS direct : ${credential.directTls ? "activé" : "désactivé"}`,
    "6. Connectez-vous avec le mot de passe affiché une seule fois.",
  ].join("\n");
}

export function formatChatCredentialCopy(raw: any = {}): string {
  const credential = normalizeChatCredential(raw);
  return [
    `JID: ${credential.jid}`,
    `Serveur: ${credential.server}`,
    `Port: ${credential.clientPort}`,
    `TLS direct: ${credential.directTls ? "oui" : "non"}`,
    `Mot de passe: ${credential.password}`,
    credential.portalUrl ? `Portail: ${credential.portalUrl}` : "",
  ].filter(Boolean).join("\n");
}

export function describeChatCredentialError(error: any): string {
  const status = Number(error?.status || 0);
  const code = String(error?.code || "");
  const message = String(error?.message || "");
  if (status === 403) return "Accès Chat refusé : la permission shared/chat/use est requise ou le compte Chat est désactivé.";
  if (status === 404) return "Compte Chat introuvable pour cet utilisateur. Vérifiez la synchronisation des comptes partagés.";
  if (status === 503 || code === "shared_service_unavailable") return "Service Chat indisponible ou non configuré. Réessayez plus tard.";
  if (status === 401) return "Session expirée : reconnectez-vous pour obtenir un accès Chat.";
  return message || "Impossible d'obtenir le credential Chat.";
}

export function describeBrokerCredentialError(error: any): string {
  const status = Number(error?.status || 0);
  const code = String(error?.code || "");
  const message = String(error?.message || "");
  if (status === 403) return "Accès Message Broker refusé : la permission shared/broker/use est requise ou le compte broker est inactif.";
  if (status === 404) return "Compte Message Broker introuvable. Vérifiez la synchronisation des comptes partagés.";
  if (status === 503 || code === "shared_service_unavailable") return "MiniCloud Message Broker indisponible : aucune ressource messaging/broker active pour ce tenant.";
  if (status === 502 || code === "upstream_error") return "Console Artemis momentanément indisponible.";
  if (status === 401) return "Session expirée : reconnectez-vous pour accéder à la console Message Broker.";
  return message || "Impossible d'obtenir l'accès Message Broker.";
}

export function describeNotifyError(error: any): string {
  const status = Number(error?.status || 0);
  const code = String(error?.code || "");
  const message = String(error?.message || "");
  if (status === 409 || code === "token_limit") return "Limite de 20 jetons personnels atteinte : révoquez un jeton avant d'en créer un nouveau.";
  if (status === 403) return "Permission shared/notify/use requise ou compte de notification inactif.";
  if (status === 404) return "Compte de notification introuvable pour ce service.";
  if (status === 429 || code === "quota_exceeded") return "Quota de notification dépassé : réessayez plus tard.";
  if (status === 503 || code === "shared_service_unavailable") return "Service de notifications indisponible ou non configuré.";
  if (status === 502 || code === "upstream_error") return "Service de notifications momentanément indisponible.";
  if (status === 401) return "Session expirée : reconnectez-vous pour gérer vos jetons.";
  return message || "Erreur de notification.";
}

export type NotifyOneTimeSecret = {
  serviceId: string;
  tokenId: string;
  label: string;
  token: string;
  operation: "created" | "rotated";
};

export function notifyOneTimeSecret(serviceId: string, response: any, operation: "created" | "rotated"): NotifyOneTimeSecret | null {
  const token = typeof response?.token === "string" ? response.token : "";
  const tokenId = typeof response?.id === "string" ? response.id : "";
  if (!token || !tokenId) return null;
  return {
    serviceId,
    tokenId,
    label: String(response?.label || "MiniCloud"),
    token,
    operation,
  };
}

export function sanitizeNotifyTokens(items: any): any[] {
  if (!Array.isArray(items)) return [];
  return items
    .map((item) => ({
      id: String(item?.id || ""),
      label: String(item?.label || ""),
      createdAt: item?.createdAt || "",
      updatedAt: item?.updatedAt || "",
    }))
    .filter((item) => item.id);
}

export function extractNotifyTokenList(tokensResponse: any, me: any): any[] {
  if (Array.isArray(tokensResponse?.items)) return sanitizeNotifyTokens(tokensResponse.items);
  if (Array.isArray(me?.tokens)) return sanitizeNotifyTokens(me.tokens);
  return [];
}
