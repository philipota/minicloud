export type ClipboardEnvironment = {
  navigator?: any;
  document?: any;
  setTimeout?: (fn: () => void, delay: number) => any;
  clearTimeout?: (id: any) => void;
};

export type ClipboardOptions = ClipboardEnvironment & {
  /** Secret copies require the async Clipboard API so the clipboard can be cleared safely. */
  secret?: boolean;
};

function resolveNavigator(env: ClipboardEnvironment): any {
  if (env.navigator !== undefined) return env.navigator;
  return typeof navigator !== "undefined" ? navigator : null;
}

function resolveDocument(env: ClipboardEnvironment): any {
  if (env.document !== undefined) return env.document;
  return typeof document !== "undefined" ? document : null;
}

function restoreFocus(doc: any, previous: any) {
  if (!previous || typeof previous.focus !== "function") return;
  try {
    if (typeof previous.isConnected === "boolean" && !previous.isConnected) return;
    previous.focus({ preventScroll: true });
  } catch {
    try { previous.focus(); } catch { /* ignore */ }
  }
}

/**
 * Copies text with the async Clipboard API and falls back to a temporary
 * textarea + execCommand("copy") when the API is unavailable or rejected
 * (insecure context, denied permission, older browsers).
 *
 * Secret copies never use the legacy fallback: without the Clipboard API the
 * secret cannot be overwritten automatically, so the operation is refused and
 * the caller can show a clear manual-copy message instead of leaving a secret
 * on the clipboard.
 */
export async function copyText(value: string, options: ClipboardOptions = {}): Promise<boolean> {
  const text = String(value ?? "");
  if (!text) return false;
  const isSecretCopy = options.secret === true;
  const env: ClipboardEnvironment = options;

  const nav = resolveNavigator(env);
  const clipboard = nav?.clipboard;
  if (clipboard && typeof clipboard.writeText === "function") {
    try {
      await clipboard.writeText(text);
      return true;
    } catch { /* fall through to the legacy fallback for non-secret values */ }
  }
  if (isSecretCopy) return false;

  const doc = resolveDocument(env);
  if (!doc || typeof doc.createElement !== "function") return false;
  const textarea = doc.createElement("textarea");
  if (!textarea) return false;
  const previousFocus = doc.activeElement;
  try {
    textarea.value = text;
    textarea.setAttribute?.("readonly", "");
    textarea.setAttribute?.("aria-hidden", "true");
    if (textarea.style) {
      textarea.style.position = "fixed";
      textarea.style.top = "0";
      textarea.style.left = "0";
      textarea.style.opacity = "0";
      textarea.style.pointerEvents = "none";
    }
    doc.body?.appendChild?.(textarea);
    textarea.focus?.();
    textarea.select?.();
    textarea.setSelectionRange?.(0, text.length);
    const copied = typeof doc.execCommand === "function" && !!doc.execCommand("copy");
    textarea.remove?.();
    if (!textarea.remove) textarea.parentNode?.removeChild?.(textarea);
    restoreFocus(doc, previousFocus);
    return copied;
  } catch {
    try {
      textarea.remove?.();
      if (!textarea.remove) textarea.parentNode?.removeChild?.(textarea);
    } catch { /* ignore cleanup failures */ }
    restoreFocus(doc, previousFocus);
    return false;
  }
}

/**
 * Schedules clearing the clipboard after a secret copy. Returns a cancel
 * function to clear timers on hide/unmount. The timer itself is also
 * cancelled when the returned function runs.
 */
export function scheduleClipboardClear(delayMs = 45000, env: ClipboardEnvironment = {}): () => void {
  const nav = resolveNavigator(env);
  const setT = env.setTimeout || ((fn: () => void, delay: number) => setTimeout(fn, delay));
  const clearT = env.clearTimeout || ((id: any) => clearTimeout(id));
  const timer = setT(() => {
    if (nav?.clipboard && typeof nav.clipboard.writeText === "function") {
      try { void nav.clipboard.writeText("").catch?.(() => {}); } catch { /* ignore */ }
    }
  }, delayMs);
  return () => clearT(timer);
}
