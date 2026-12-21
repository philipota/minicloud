export type ThemeMode = "dark" | "light";

const STORAGE_KEY = "arp-portal-theme";

function initialMode(): ThemeMode {
  if (typeof window === "undefined") return "dark";
  const saved = window.localStorage.getItem(STORAGE_KEY);
  return saved === "light" || saved === "dark" ? saved : "dark";
}

export const theme = $state({ mode: initialMode() as ThemeMode });

function apply(mode: ThemeMode) {
  if (typeof document !== "undefined") {
    document.documentElement.dataset.theme = mode;
  }
  if (typeof window !== "undefined") {
    window.localStorage.setItem(STORAGE_KEY, mode);
  }
}

export function initTheme(): void {
  const saved = typeof window !== "undefined" ? window.localStorage.getItem(STORAGE_KEY) : null;
  theme.mode = saved === "light" || saved === "dark" ? saved : "dark";
  apply(theme.mode);
}

export function setTheme(mode: ThemeMode): void {
  theme.mode = mode;
  apply(mode);
}

export function toggleTheme(): void {
  setTheme(theme.mode === "dark" ? "light" : "dark");
}
