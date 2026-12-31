export type MeetLobbyRequest = {
  id: string;
  name: string;
  nick: string;
  requestedAt: string;
};

export type MeetLobbyState = {
  uid: string;
  available: boolean;
  lobbyModeration: boolean;
  capability: string;
  room?: string;
  requests: MeetLobbyRequest[];
  reason?: string;
  error?: string;
  loaded?: boolean;
  loading?: boolean;
};

export function meetingExpiryMs(meeting: any): number | null {
  const raw = String(meeting?.expiresAt ?? "").trim();
  if (!raw) return null;
  const parsed = Date.parse(raw);
  return Number.isFinite(parsed) ? parsed : null;
}

export function isMeetingExpired(meeting: any, nowMs = Date.now()): boolean {
  const expiry = meetingExpiryMs(meeting);
  return expiry !== null && expiry <= nowMs;
}

export function filterActiveMeetings<T = any>(meetings: T[] | null | undefined, nowMs = Date.now()): T[] {
  if (!Array.isArray(meetings)) return [];
  return meetings.filter((meeting) => !isMeetingExpired(meeting, nowMs));
}

export function nextMeetingExpiryDelay(meetings: any[] | null | undefined, nowMs = Date.now()): number | null {
  if (!Array.isArray(meetings)) return null;
  let next: number | null = null;
  for (const meeting of meetings) {
    const expiry = meetingExpiryMs(meeting);
    if (expiry === null) continue;
    const delta = expiry - nowMs;
    if (delta > 0 && (next === null || delta < next)) next = delta;
  }
  return next;
}

export function isMeetingOwner(meeting: any, principalUid: unknown): boolean {
  const owner = String(meeting?.ownerPrincipalUid ?? "").trim();
  const principal = String(principalUid ?? "").trim();
  return !!owner && !!principal && owner === principal;
}

export function moderatorFallbackUrl(meeting: any, createdMeeting: any): string {
  if (!meeting || !createdMeeting || String(meeting.uid || "") !== String(createdMeeting.uid || "")) return "";
  const raw = String(createdMeeting.moderatorUrl ?? "").trim();
  if (!raw || raw.includes("\n") || raw.includes("\r")) return "";
  if (!raw.startsWith("https://") && !raw.startsWith("http://")) return "";
  return raw;
}

function normalizeLobbyRequest(raw: any): MeetLobbyRequest | null {
  const id = String(raw?.id ?? raw?.requestId ?? "").trim();
  if (!id) return null;
  return {
    id,
    name: String(raw?.name ?? "").trim(),
    nick: String(raw?.nick ?? "").trim(),
    requestedAt: String(raw?.requestedAt ?? "").trim(),
  };
}

export function lobbyRequestLabel(request: any): string {
  return String(request?.name || request?.nick || request?.id || "").trim() || "Invité";
}

export function normalizeMeetLobbyResponse(raw: any, uid = ""): MeetLobbyState {
  const available = raw?.available === true || raw?.lobbyModeration === true;
  const requests = available && Array.isArray(raw?.requests)
    ? raw.requests.map(normalizeLobbyRequest).filter(Boolean) as MeetLobbyRequest[]
    : [];
  return {
    uid: String(uid || raw?.room || ""),
    room: String(raw?.room ?? "").trim(),
    available,
    lobbyModeration: available,
    capability: String(raw?.capability ?? "lobbyModeration"),
    requests,
    reason: String(raw?.reason ?? (available ? "" : "lobby_moderation_unavailable")),
    error: "",
    loaded: true,
    loading: false,
  };
}

export function describeMeetLobbyError(error: any): string {
  const status = Number(error?.status || 0);
  const code = String(error?.code || "");
  if (status === 403) return "Modération du lobby réservée au propriétaire de la réunion.";
  if (status === 404) return "Réunion ou demande de lobby introuvable (expirée ou déjà traitée).";
  if (status === 503 || code === "lobby_moderation_unavailable") return "Modération native du lobby indisponible pour cet adaptateur Meet.";
  if (status === 401) return "Session expirée : reconnectez-vous pour modérer le lobby.";
  return String(error?.message || "Impossible de charger le lobby de la réunion.");
}

export type ExpiryWatcherOptions = {
  now?: () => number;
  setTimeout?: (fn: () => void, ms: number) => any;
  clearTimeout?: (handle: any) => void;
};

/** Schedules a single timer for the next active meeting expiry and clears it on reschedule. */
export class MeetingExpiryWatcher {
  private handle: any = null;
  private onExpire: (nowMs: number) => void;
  private now: () => number;
  private setTimer: (fn: () => void, ms: number) => any;
  private clearTimer: (handle: any) => void;

  constructor(onExpire: (nowMs: number) => void, options: ExpiryWatcherOptions = {}) {
    this.onExpire = onExpire;
    this.now = options.now ?? (() => Date.now());
    this.setTimer = options.setTimeout ?? ((fn, ms) => setTimeout(fn, ms));
    this.clearTimer = options.clearTimeout ?? ((handle) => clearTimeout(handle));
  }

  schedule(meetings: any[] | null | undefined): number | null {
    this.stop();
    const nowMs = this.now();
    const delay = nextMeetingExpiryDelay(meetings, nowMs);
    if (delay === null) return null;
    this.handle = this.setTimer(() => {
      this.handle = null;
      this.onExpire(this.now());
    }, delay);
    return delay;
  }

  stop(): void {
    if (this.handle !== null && this.handle !== undefined) {
      this.clearTimer(this.handle);
      this.handle = null;
    }
  }
}
