import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const css = readFileSync(new URL("../app.css", import.meta.url), "utf8");

/** @param {string} startMarker */
function blockAt(startMarker) {
  const start = css.indexOf(startMarker);
  assert.ok(start >= 0, `app.css missing ${startMarker}`);
  return css.slice(start, css.indexOf("}", start));
}

/** @param {string} block @param {string} token */
function tokenValue(block, token) {
  const match = block.match(new RegExp(`${token}:\\s*([^;]+);`));
  assert.ok(match, `missing token ${token}`);
  return match[1].trim();
}

/** @param {string} hex */
function luminance(hex) {
  const value = hex.replace("#", "");
  const channels = [0, 2, 4].map((offset) => {
    const channel = parseInt(value.slice(offset, offset + 2), 16) / 255;
    return channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
}

/** @param {string} foreground @param {string} background */
function contrast(foreground, background) {
  const [light, dark] = [luminance(foreground), luminance(background)].sort((a, b) => b - a);
  return (light + 0.05) / (dark + 0.05);
}

const ARCH_TOKENS = [
  "--arch-toolbar-bg",
  "--arch-legend-bg",
  "--arch-canvas-bg",
  "--arch-grid",
  "--arch-project-bg",
  "--arch-project-border",
  "--arch-frame-selected-border",
  "--arch-group-bg",
  "--arch-group-border",
  "--arch-title",
  "--arch-subtitle",
  "--arch-muted",
  "--arch-edge",
  "--arch-arrow",
  "--arch-edge-label",
  "--arch-edge-label-bg",
  "--arch-node-bg",
  "--arch-node-border",
  "--arch-node-hover-bg",
  "--arch-node-selected-bg",
  "--arch-node-neighbor-border",
  "--arch-node-match-border",
  "--arch-neutral",
  "--arch-node-title",
  "--arch-node-type",
  "--arch-node-meta",
  "--arch-tenant-bg",
  "--arch-tenant-hover-bg",
  "--arch-tenant-title",
  "--arch-tenant-sub",
  "--arch-badge-public-bg",
  "--arch-badge-public-border",
  "--arch-badge-public-text",
  "--arch-badge-private-bg",
  "--arch-badge-private-border",
  "--arch-badge-private-text",
  "--ep-pill-public-bg",
  "--ep-pill-public-border",
  "--ep-pill-public-text",
  "--ep-pill-private-bg",
  "--ep-pill-private-border",
  "--ep-pill-private-text",
];

test("Logical architecture tokens support both dark and light themes", () => {
  const dark = blockAt(":root {");
  const light = blockAt(':root[data-theme="light"]');
  for (const token of ARCH_TOKENS) {
    assert.ok(dark.includes(`${token}:`), `dark theme missing ${token}`);
    assert.ok(light.includes(`${token}:`), `light theme missing ${token}`);
  }
  assert.notEqual(
    tokenValue(dark, "--arch-canvas-bg"),
    tokenValue(light, "--arch-canvas-bg"),
    "light and dark architecture canvases must differ",
  );
  assert.notEqual(
    tokenValue(dark, "--arch-node-bg"),
    tokenValue(light, "--arch-node-bg"),
    "light and dark architecture nodes must differ",
  );
});

test("Architecture rules use semantic tokens, never hardcoded dark palette variables", () => {
  const architectureRules = css
    .split("\n")
    .filter((line) => /\.(arch-[\w-]+|ep-pill)\b/.test(line) && line.includes("{"))
    .filter((line) => !line.trimStart().startsWith("--arch-"));
  assert.ok(architectureRules.length > 20, "expected architecture style rules");
  for (const line of architectureRules) {
    assert.ok(!line.includes("var(--palette-"), `hardcoded palette remains in architecture rule: ${line.trim()}`);
  }
  const archSvelte = readFileSync(new URL("./Architecture.svelte", import.meta.url), "utf8");
  assert.ok(!archSvelte.includes("--palette-"), "Architecture.svelte must not reference palette tokens inline");
});

test("Architecture text tokens meet WCAG AA contrast in both themes", () => {
  const dark = blockAt(":root {");
  const light = blockAt(':root[data-theme="light"]');
  const pairs = [
    ["--arch-node-title", "--arch-node-bg"],
    ["--arch-node-type", "--arch-node-bg"],
    ["--arch-node-meta", "--arch-node-bg"],
    ["--arch-title", "--arch-group-bg"],
    ["--arch-subtitle", "--arch-group-bg"],
    ["--arch-tenant-title", "--arch-tenant-bg"],
    ["--arch-tenant-sub", "--arch-tenant-bg"],
    ["--arch-edge-label", "--arch-edge-label-bg"],
    ["--arch-muted", "--arch-canvas-bg"],
    ["--arch-muted", "--arch-group-bg"],
  ];
  for (const [name, block] of [["dark", dark], ["light", light]]) {
    for (const [fg, bg] of pairs) {
      const ratio = contrast(tokenValue(block, fg), tokenValue(block, bg));
      assert.ok(ratio >= 4.5, `${name} ${fg} on ${bg} contrast ${ratio.toFixed(2)} < 4.5`);
    }
  }
});
