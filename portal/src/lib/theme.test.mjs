import { test } from "node:test";
import assert from "node:assert/strict";
import {
  normalizeThemePreference,
  resolveTheme,
  applyThemePreference,
  initThemePreference,
  THEME_STORAGE_KEY,
} from "./theme.ts";

/**
 * @param {Record<string, string>} [initial]
 * @returns {any}
 */
function mockStorage(initial = {}) {
  const map = new Map(Object.entries(initial));
  return {
    get length() { return map.size; },
    clear: () => { map.clear(); },
    getItem: (/** @type {string} */ key) => (map.get(key) ?? null),
    key: (/** @type {number} */ i) => [...map.keys()][i] ?? null,
    removeItem: (/** @type {string} */ key) => { map.delete(key); },
    setItem: (/** @type {string} */ key, /** @type {string} */ value) => { map.set(key, String(value)); },
  };
}

/**
 * @param {boolean} systemDark
 * @returns {any}
 */
function mockMatchMedia(systemDark) {
  return (/** @type {string} */ query) => ({
    matches: query.includes("dark") ? systemDark : !systemDark,
    media: query,
    onchange: null,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() { return false; },
  });
}

/**
 * @param {{ stored?: Record<string, string>, systemDark?: boolean }} [opts]
 * @returns {any}
 */
function mockDocument(opts = {}) {
  const { stored = {}, systemDark = true } = opts;
  const element = { dataset: {}, style: {} };
  const win = { localStorage: mockStorage(stored), matchMedia: mockMatchMedia(systemDark) };
  return { documentElement: element, defaultView: win };
}

test("absence de préférence → dark", () => {
  assert.equal(normalizeThemePreference(undefined), "dark");
  assert.equal(normalizeThemePreference(null), "dark");
  assert.equal(initThemePreference(mockDocument()), "dark");
});

test("préférence stockée light → light", () => {
  assert.equal(normalizeThemePreference("light"), "light");
  assert.equal(initThemePreference(mockDocument({ stored: { [THEME_STORAGE_KEY]: "light" } })), "light");
});

test("auto suit prefers-color-scheme", () => {
  assert.equal(resolveTheme("auto", true), "dark");
  assert.equal(resolveTheme("auto", false), "light");
  assert.equal(resolveTheme("dark", false), "dark");
  assert.equal(resolveTheme("light", true), "light");
});

test("valeur invalide → dark", () => {
  assert.equal(normalizeThemePreference("bogus"), "dark");
  assert.equal(normalizeThemePreference(42), "dark");
  assert.equal(initThemePreference(mockDocument({ stored: { [THEME_STORAGE_KEY]: "bogus" } })), "dark");
});

test("applyThemePreference applique data-theme et persiste la préférence", () => {
  const doc = mockDocument();
  const storage = doc.defaultView.localStorage;

  assert.equal(applyThemePreference("light", { document: doc, matchMedia: doc.defaultView.matchMedia, storage }), "light");
  assert.equal(doc.documentElement.dataset.theme, "light");
  assert.equal(storage.getItem(THEME_STORAGE_KEY), "light");

  assert.equal(applyThemePreference("dark", { document: doc, matchMedia: doc.defaultView.matchMedia, storage }), "dark");
  assert.equal(doc.documentElement.dataset.theme, "dark");
  assert.equal(storage.getItem(THEME_STORAGE_KEY), "dark");

  assert.equal(applyThemePreference("auto", { document: doc, matchMedia: mockMatchMedia(false), storage }), "light");
  assert.equal(doc.documentElement.dataset.theme, "light");
  assert.equal(storage.getItem(THEME_STORAGE_KEY), "auto");
});
