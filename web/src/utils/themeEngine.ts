import type { ThemePackDTO } from "../api/schemas";
import { getCSPNonce } from "./cspNonce";

/**
 * Canonical default built-in workbench theme ID (F-50).
 * Matches `plugins.DefaultThemeID` in `internal/plugins/theme.go`.
 */
export const DEFAULT_THEME_ID = "builtin:archival-stone";

/**
 * DOM element ID for the single CSP-nonce-protected `<style>` sheet used to
 * apply active theme pack CSS custom property overrides (F-50, N-10).
 */
export const THEME_STYLE_ELEMENT_ID = "zoorompt-plugin-theme";

/**
 * LocalStorage persistence key for the active theme pack ID.
 */
export const ACTIVE_THEME_STORAGE_KEY = "zoorompt_active_theme_id";

/**
 * Built-in fallback ThemePack matching `builtin:archival-stone` from
 * `internal/plugins/theme.go` (`BuiltinThemePacks()[0]`).
 */
export const BUILTIN_FALLBACK_THEME: ThemePackDTO = {
  id: DEFAULT_THEME_ID,
  source: "builtin",
  pluginInstallId: null,
  pluginId: null,
  name: "Archival Stone",
  description:
    "Default warm archival paper-stone light & deep charcoal dark with restrained editorial OKLCH accents.",
  author: "zoorompt",
  version: "1.0.0",
  appearance: "both",
  previewSwatches: [
    "oklch(0.972 0.004 80)",
    "oklch(0.135 0.003 260)",
    "#141416",
    "oklch(0.52 0.14 255)",
    "oklch(0.48 0.12 155)",
  ],
  lightTokens: {},
  darkTokens: {},
};

/**
 * Strict 59-key allow-list of CSS custom properties that built-in and plugin
 * theme packs may customize (F-50, N-10, RT-10).
 *
 * Kept 100% in sync with `AllowedThemeTokenKeys` in `internal/plugins/theme.go`.
 * Security-critical privacy tokens (`--state-privacy-bg`, `--state-privacy-fg`),
 * typography (`--font-*`, `--type-*`), and layout dimensions are intentionally forbidden.
 */
export const ALLOWED_THEME_TOKEN_KEYS: ReadonlySet<string> = new Set([
  // Surfaces (8)
  "--bg-canvas",
  "--bg-rail",
  "--bg-surface",
  "--bg-elevated",
  "--bg-inspector",
  "--bg-subtle",
  "--bg-hover",
  "--bg-active",

  // Borders (2)
  "--border-hairline",
  "--border-strong",

  // Text (3)
  "--text-primary",
  "--text-secondary",
  "--text-muted",

  // Actions & Brand (5)
  "--action-primary-bg",
  "--action-primary-fg",
  "--brand-mark-fg",
  "--action-primary-hover",
  "--action-primary-highlight",

  // Semantic States & Focus (13 — privacy badge tokens explicitly excluded)
  "--accent-focus",
  "--accent-focus-bg",
  "--state-pass",
  "--state-pass-bg",
  "--state-pass-line",
  "--state-warn",
  "--state-warn-bg",
  "--state-warn-line",
  "--state-fail",
  "--state-fail-bg",
  "--state-fail-line",
  "--state-envfail",
  "--state-envfail-bg",

  // Semantic Nav Zones (8)
  "--zone-editor",
  "--zone-playground",
  "--zone-timeline",
  "--zone-playbook",
  "--zone-plugins",
  "--zone-publish",
  "--zone-tutorials",
  "--zone-settings",

  // Context Ledger 9 Segments (9)
  "--seg-harness-system",
  "--seg-author-prompt",
  "--seg-skill-body",
  "--seg-tool-definitions",
  "--seg-harness-reminder",
  "--seg-user-input",
  "--seg-assistant-history",
  "--seg-tool-results",
  "--seg-excluded-private",

  // Diff & Track (7)
  "--diff-add-bg",
  "--diff-add-word",
  "--diff-del-bg",
  "--diff-del-word",
  "--diff-mod-bg",
  "--diff-mod-word",
  "--track-shared",

  // Radii (4)
  "--radius-modal",
  "--radius-panel",
  "--radius-control",
  "--radius-micro",
]);

const MAX_THEME_TOKEN_VALUE_LEN = 96;

const DANGEROUS_CSS_SUBSTRINGS = [
  "url(",
  "@import",
  "expression(",
  "javascript:",
  "data:",
  "http://",
  "https://",
  ";",
  "{",
  "}",
  "</style",
  "/*",
  "*/",
  "\\",
  "<",
  ">",
  "\n",
  "\r",
] as const;

// Bounded pixel radii: 0 or 0px..24px.
const RE_THEME_RADIUS = /^(0|([0-9]|1[0-9]|2[0-4])px)$/;

// Strict inset top-edge highlight grammar for --action-primary-highlight.
const RE_THEME_HIGHLIGHT =
  /^inset\s+0\s+1px\s+0\s+rgba\(\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*([0-9]{1,3})\s*,\s*(0|1|0?\.[0-9]+)\s*\)$/;

// Strict CSS color value grammars matching internal/plugins/theme.go.
const RE_COLOR_HEX = /^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/;
const RE_COLOR_OKLCH =
  /^oklch\(\s*([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?)\s+([0-9]+(?:\.[0-9]+)?(?:deg)?)(?:\s*\/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$/;
const RE_COLOR_RGB_COMMA =
  /^rgba?\(\s*([0-9]+(?:\.[0-9]+)?%?)\s*,\s*([0-9]+(?:\.[0-9]+)?%?)\s*,\s*([0-9]+(?:\.[0-9]+)?%?)(?:\s*,\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$/;
const RE_COLOR_RGB_SPACE =
  /^rgba?\(\s*([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?%?)\s+([0-9]+(?:\.[0-9]+)?%?)(?:\s*\/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$/;
const RE_COLOR_HSL_COMMA =
  /^hsla?\(\s*([0-9]+(?:\.[0-9]+)?(?:deg)?)\s*,\s*([0-9]+(?:\.[0-9]+)?)%\s*,\s*([0-9]+(?:\.[0-9]+)?)%(?:\s*,\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$/;
const RE_COLOR_HSL_SPACE =
  /^hsla?\(\s*([0-9]+(?:\.[0-9]+)?(?:deg)?)\s+([0-9]+(?:\.[0-9]+)?)%\s+([0-9]+(?:\.[0-9]+)?)%(?:\s*\/\s*([0-9]+(?:\.[0-9]+)?%?))?\s*\)$/;

function hasControlChars(s: string): boolean {
  for (let i = 0; i < s.length; i++) {
    const code = s.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) {
      return true;
    }
  }
  return false;
}

function hasCommonCSSValueSafety(val: string): boolean {
  if (val.length === 0 || val.length > MAX_THEME_TOKEN_VALUE_LEN) {
    return false;
  }
  if (hasControlChars(val)) {
    return false;
  }
  const lower = val.toLowerCase();
  for (const bad of DANGEROUS_CSS_SUBSTRINGS) {
    if (lower.includes(bad)) {
      return false;
    }
  }
  return true;
}

function isUnitOrPercentInRange(raw: string, maxUnit: number): boolean {
  if (raw.endsWith("%")) {
    const num = Number(raw.slice(0, -1));
    return Number.isFinite(num) && num >= 0 && num <= 100;
  }
  const num = Number(raw);
  return Number.isFinite(num) && num >= 0 && num <= maxUnit;
}

function isRGBChannelInRange(raw: string): boolean {
  if (raw.endsWith("%")) {
    const num = Number(raw.slice(0, -1));
    return Number.isFinite(num) && num >= 0 && num <= 100;
  }
  const num = Number(raw);
  return Number.isFinite(num) && num >= 0 && num <= 255;
}

function isValidHighlightValue(val: string): boolean {
  if (val === "none") {
    return true;
  }
  const match = RE_THEME_HIGHLIGHT.exec(val);
  if (!match) {
    return false;
  }
  for (let i = 1; i <= 3; i++) {
    const channel = Number(match[i]);
    if (!Number.isInteger(channel) || channel < 0 || channel > 255) {
      return false;
    }
  }
  const alpha = Number(match[4]);
  return Number.isFinite(alpha) && alpha >= 0 && alpha <= 1;
}

/**
 * Validates that a CSS color string is strictly a safe `#hex`, `oklch()`,
 * `rgb()`, `rgba()`, `hsl()`, or `hsla()` color with zero injection vectors.
 * Safe for direct use in CSS custom properties and SVG `fill` attributes.
 */
export function isSafeColorSwatch(value: string): boolean {
  const val = value.trim();
  if (!hasCommonCSSValueSafety(val)) {
    return false;
  }

  if (RE_COLOR_HEX.test(val)) {
    return true;
  }

  const oklchMatch = RE_COLOR_OKLCH.exec(val);
  if (oklchMatch) {
    const [, lStr, cStr, hStr, aStr] = oklchMatch;
    if (!isUnitOrPercentInRange(lStr, 1)) return false;
    const c = Number(cStr);
    if (!Number.isFinite(c) || c < 0 || c > 0.5) return false;
    const h = Number(hStr.endsWith("deg") ? hStr.slice(0, -3) : hStr);
    if (!Number.isFinite(h) || h < 0 || h > 360) return false;
    if (aStr !== undefined && !isUnitOrPercentInRange(aStr, 1)) return false;
    return true;
  }

  const rgbMatch = RE_COLOR_RGB_COMMA.exec(val) ?? RE_COLOR_RGB_SPACE.exec(val);
  if (rgbMatch) {
    const [, rStr, gStr, bStr, aStr] = rgbMatch;
    if (
      !isRGBChannelInRange(rStr) ||
      !isRGBChannelInRange(gStr) ||
      !isRGBChannelInRange(bStr)
    ) {
      return false;
    }
    if (aStr !== undefined && !isUnitOrPercentInRange(aStr, 1)) return false;
    return true;
  }

  const hslMatch = RE_COLOR_HSL_COMMA.exec(val) ?? RE_COLOR_HSL_SPACE.exec(val);
  if (hslMatch) {
    const [, hStr, sStr, lStr, aStr] = hslMatch;
    const h = Number(hStr.endsWith("deg") ? hStr.slice(0, -3) : hStr);
    const s = Number(sStr);
    const l = Number(lStr);
    if (!Number.isFinite(h) || h < 0 || h > 360) return false;
    if (!Number.isFinite(s) || s < 0 || s > 100) return false;
    if (!Number.isFinite(l) || l < 0 || l > 100) return false;
    if (aStr !== undefined && !isUnitOrPercentInRange(aStr, 1)) return false;
    return true;
  }

  return false;
}

/**
 * Validates a CSS custom property key/value pair against the 59-token
 * allow-list and strict grammar rules (F-50, N-10, RT-10).
 */
export function isSafeThemeTokenValue(key: string, value: string): boolean {
  if (!ALLOWED_THEME_TOKEN_KEYS.has(key)) {
    return false;
  }
  const val = value.trim();
  if (!hasCommonCSSValueSafety(val)) {
    return false;
  }
  if (key.startsWith("--radius-")) {
    return RE_THEME_RADIUS.test(val);
  }
  if (key === "--action-primary-highlight") {
    return isValidHighlightValue(val);
  }
  return isSafeColorSwatch(val);
}

function sanitizeTokenEntries(
  tokens: Record<string, string>,
): Array<[string, string]> {
  const entries: Array<[string, string]> = [];
  for (const key of Object.keys(tokens).sort()) {
    const rawVal = tokens[key];
    if (typeof rawVal !== "string") continue;
    const trimmed = rawVal.trim();
    if (isSafeThemeTokenValue(key, trimmed)) {
      entries.push([key, trimmed]);
    }
  }
  return entries;
}

function escapeCSSAttributeValue(id: string): string {
  // Strip control characters and CSS/HTML-breaking punctuation defensively, then escape \ and ".
  let cleaned = "";
  for (let i = 0; i < id.length; i++) {
    const ch = id[i];
    const code = id.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) continue;
    if (
      ch === "<" ||
      ch === ">" ||
      ch === "{" ||
      ch === "}" ||
      ch === ";" ||
      ch === "]"
    ) {
      continue;
    }
    if (ch === "\\" || ch === '"') {
      cleaned += `\\${ch}`;
    } else {
      cleaned += ch;
    }
  }
  return cleaned;
}

function formatDeclarations(
  entries: Array<[string, string]>,
  indent: string,
): string {
  return entries.map(([k, v]) => `${indent}${k}: ${v};`).join("\n");
}

/**
 * Builds deterministic, scoped, CSP-safe CSS rules for a ThemePackDTO.
 * Defensively drops any unsafe or disallowed token entries.
 * Returns `""` if both token maps are empty after sanitization.
 */
export function buildSafeThemeCSS(theme: ThemePackDTO): string {
  const lightEntries = sanitizeTokenEntries(theme.lightTokens ?? {});
  const darkEntries = sanitizeTokenEntries(theme.darkTokens ?? {});

  const effectiveLight =
    lightEntries.length > 0
      ? lightEntries
      : theme.appearance === "dark"
        ? darkEntries
        : [];
  const effectiveDark =
    darkEntries.length > 0
      ? darkEntries
      : theme.appearance === "light"
        ? lightEntries
        : [];

  if (effectiveLight.length === 0 && effectiveDark.length === 0) {
    return "";
  }

  const escapedId = escapeCSSAttributeValue(theme.id);
  if (!escapedId) {
    return "";
  }

  const blocks: string[] = [];

  if (effectiveLight.length > 0) {
    blocks.push(
      `:root[data-theme-pack="${escapedId}"] {\n${formatDeclarations(effectiveLight, "  ")}\n}`,
    );
  }

  if (effectiveDark.length > 0) {
    blocks.push(
      `@media (prefers-color-scheme: dark) {\n  :root[data-theme-pack="${escapedId}"]:not([data-theme="light"]) {\n${formatDeclarations(effectiveDark, "    ")}\n  }\n}`,
    );
    blocks.push(
      `html[data-theme="dark"][data-theme-pack="${escapedId}"] {\n${formatDeclarations(effectiveDark, "  ")}\n}`,
    );
  }

  return blocks.join("\n\n");
}

/**
 * Applies a ThemePackDTO to the document using a single CSP-nonce-protected
 * `<style id="zoorompt-plugin-theme">` element (zero inline `element.style`).
 * Passing `null` or `builtin:archival-stone` reverts cleanly to built-in CSS defaults.
 * Safe in non-DOM / SSR / Node test environments.
 */
export function applyThemePackToDocument(
  theme: ThemePackDTO | null,
  doc?: Document | null,
): void {
  const activeId = theme?.id ?? DEFAULT_THEME_ID;
  try {
    if (typeof localStorage !== "undefined") {
      localStorage.setItem(ACTIVE_THEME_STORAGE_KEY, activeId);
    }
  } catch {
    // Ignore storage failures (e.g. private browsing / restricted sandbox).
  }

  const targetDoc =
    doc !== undefined
      ? doc
      : typeof document !== "undefined"
        ? document
        : null;
  if (!targetDoc) {
    return;
  }

  const existingStyle = targetDoc.getElementById(THEME_STYLE_ELEMENT_ID);

  if (!theme || theme.id === DEFAULT_THEME_ID) {
    targetDoc.documentElement.removeAttribute("data-theme-pack");
    if (existingStyle) {
      if (typeof existingStyle.remove === "function") {
        existingStyle.remove();
      } else {
        existingStyle.parentNode?.removeChild(existingStyle);
      }
    }
    return;
  }

  const css = buildSafeThemeCSS(theme);
  targetDoc.documentElement.setAttribute("data-theme-pack", theme.id);

  if (!css) {
    if (existingStyle) {
      if (typeof existingStyle.remove === "function") {
        existingStyle.remove();
      } else {
        existingStyle.parentNode?.removeChild(existingStyle);
      }
    }
    return;
  }

  const nonce = getCSPNonce(targetDoc);
  let styleEl = existingStyle as HTMLStyleElement | null;
  if (!styleEl) {
    styleEl = targetDoc.createElement("style");
    styleEl.id = THEME_STYLE_ELEMENT_ID;
    if (nonce) {
      styleEl.setAttribute("nonce", nonce);
    }
    styleEl.textContent = css;
    targetDoc.head.appendChild(styleEl);
  } else {
    if (nonce) {
      styleEl.setAttribute("nonce", nonce);
    }
    styleEl.textContent = css;
  }
}
