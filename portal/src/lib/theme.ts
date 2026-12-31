export type ThemePreference = "dark" | "light" | "auto";
export type ResolvedTheme = "dark" | "light";

/** Clé localStorage qui mémorise la préférence de thème de l'utilisateur. */
export const THEME_STORAGE_KEY = "minicloud.theme";

/**
 * Normalise une valeur arbitraire en préférence de thème valide. Toute valeur
 * non reconnue retombe sur `dark`, le thème par défaut du portail.
 */
export function normalizeThemePreference(value: unknown): ThemePreference {
  if (value === "dark" || value === "light" || value === "auto") return value;
  return "dark";
}

/**
 * Résout une préférence (`dark` / `light` / `auto`) en thème effectif en
 * fonction de la préférence système `prefers-color-scheme`.
 */
export function resolveTheme(pref: ThemePreference, systemPrefersDark: boolean): ResolvedTheme {
  if (pref === "auto") return systemPrefersDark ? "dark" : "light";
  return pref;
}

function systemPrefersDark(matchMedia?: (query: string) => MediaQueryList): boolean {
  if (!matchMedia) return true;
  try {
    return !!matchMedia("(prefers-color-scheme: dark)").matches;
  } catch {
    return true;
  }
}

function readStoredPreference(storage?: Storage | null): ThemePreference {
  if (!storage) return "dark";
  try {
    return normalizeThemePreference(storage.getItem(THEME_STORAGE_KEY));
  } catch {
    return "dark";
  }
}

function browserDocument(): Document | undefined {
  try {
    return (globalThis as { document?: Document }).document;
  } catch {
    return undefined;
  }
}

function browserWindow(): (Window & typeof globalThis) | undefined {
  try {
    return browserDocument()?.defaultView ?? undefined;
  } catch {
    return undefined;
  }
}

function browserStorage(): Storage | undefined {
  try {
    return browserWindow()?.localStorage ?? undefined;
  } catch {
    return undefined;
  }
}

function browserMatchMedia(): ((query: string) => MediaQueryList) | undefined {
  const win = browserWindow();
  if (!win || typeof win.matchMedia !== "function") return undefined;
  return (query: string) => win.matchMedia(query);
}

/**
 * Applique une préférence : pose `data-theme` sur `<html>`, persiste la
 * préférence sous `minicloud.theme` et renvoie le thème effectif. En l'absence
 * d'options, utilise les globals du navigateur (document/storage/matchMedia).
 */
export function applyThemePreference(
  pref: ThemePreference,
  opts?: { document?: Document; matchMedia?: (query: string) => MediaQueryList; storage?: Storage },
): ResolvedTheme {
  const normalized = normalizeThemePreference(pref);
  const matchMedia = opts?.matchMedia ?? browserMatchMedia();
  const doc = opts?.document ?? browserDocument();
  const storage = opts?.storage ?? browserStorage();
  const resolved = resolveTheme(normalized, systemPrefersDark(matchMedia));
  if (doc?.documentElement) {
    doc.documentElement.dataset.theme = resolved;
  }
  if (storage) {
    try {
      storage.setItem(THEME_STORAGE_KEY, normalized);
    } catch {
      /* stockage indisponible (mode privé, quota…) : on ignore */
    }
  }
  return resolved;
}

/**
 * Lit la préférence persistée, l'applique au document et la renvoie. Utilisé
 * au démarrage du portail pour refléter le choix déjà appliqué par
 * `theme-init.js` avant le rendu.
 */
export function initThemePreference(document?: Document): ThemePreference {
  const doc = document ?? browserDocument();
  const win = doc?.defaultView;
  const storage = (() => {
    try {
      return win?.localStorage ?? undefined;
    } catch {
      return undefined;
    }
  })();
  const matchMedia = (() => {
    if (!win || typeof win.matchMedia !== "function") return undefined;
    return (query: string) => win.matchMedia(query);
  })();
  const pref = readStoredPreference(storage);
  applyThemePreference(pref, { document: doc, storage, matchMedia });
  return pref;
}
