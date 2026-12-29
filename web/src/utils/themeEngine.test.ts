import { describe, expect, it } from "vitest";
import type { ThemePackDTO } from "../api/schemas";
import {
  ACTIVE_THEME_STORAGE_KEY,
  ALLOWED_THEME_TOKEN_KEYS,
  BUILTIN_FALLBACK_THEME,
  DEFAULT_THEME_ID,
  THEME_STYLE_ELEMENT_ID,
  applyThemePackToDocument,
  buildSafeThemeCSS,
  isSafeColorSwatch,
  isSafeThemeTokenValue,
} from "./themeEngine";

function makeSampleTheme(overrides: Partial<ThemePackDTO> = {}): ThemePackDTO {
  return {
    id: "plugin:com.example.atelier:midnight-paper",
    source: "plugin",
    pluginInstallId: "01JF9Z0009PLG0000000000001",
    pluginId: "com.example.atelier",
    name: "Midnight Paper",
    description: "Editorial test theme pack",
    author: "zoorompt-test",
    version: "1.0.0",
    appearance: "both",
    previewSwatches: [
      "oklch(0.97 0.008 258)",
      "oklch(0.14 0.02 268)",
      "#1A2138",
    ],
    lightTokens: {
      "--bg-canvas": "oklch(0.968 0.008 258)",
      "--text-primary": "#1A2138",
      "--border-hairline": "rgba(24, 32, 58, 0.09)",
      "--zone-editor": "hsl(220, 65%, 45%)",
      "--radius-panel": "12px",
      "--action-primary-highlight": "inset 0 1px 0 rgba(255, 255, 255, 0.16)",
    },
    darkTokens: {
      "--bg-canvas": "oklch(0.142 0.020 268)",
      "--text-primary": "oklch(0.94 0.005 260)",
      "--zone-timeline": "oklch(0.68 0.15 264 / 0.9)",
      "--action-primary-highlight": "none",
    },
    ...overrides,
  };
}

interface MockStyleEl {
  tagName: string;
  id: string;
  textContent: string | null;
  attrs: Record<string, string>;
  removed: boolean;
  setAttribute: (k: string, v: string) => void;
  getAttribute: (k: string) => string | null;
  remove: () => void;
}

function createMockDocument(cspNonce?: string) {
  const rootAttrs = new Map<string, string>();
  const headChildren: MockStyleEl[] = [];

  const mockDoc = {
    documentElement: {
      setAttribute: (k: string, v: string) => rootAttrs.set(k, v),
      getAttribute: (k: string) => rootAttrs.get(k) ?? null,
      removeAttribute: (k: string) => rootAttrs.delete(k),
    },
    head: {
      appendChild: (el: MockStyleEl) => {
        headChildren.push(el);
        return el;
      },
    },
    querySelector: (sel: string) => {
      if (sel === 'meta[name="csp-nonce"]' && cspNonce) {
        return { content: cspNonce };
      }
      return null;
    },
    getElementById: (id: string) =>
      headChildren.find((el) => el.id === id && !el.removed) ?? null,
    createElement: (tag: string): MockStyleEl => {
      const el: MockStyleEl = {
        tagName: tag.toUpperCase(),
        id: "",
        textContent: "",
        attrs: {},
        removed: false,
        setAttribute: (k: string, v: string) => {
          el.attrs[k] = v;
        },
        getAttribute: (k: string) => el.attrs[k] ?? null,
        remove: () => {
          el.removed = true;
          const idx = headChildren.indexOf(el);
          if (idx >= 0) headChildren.splice(idx, 1);
        },
      };
      return el;
    },
  };

  return {
    doc: mockDoc as unknown as Document,
    rootAttrs,
    headChildren,
  };
}

describe("Theme Engine Allow-List & CSS Token Sanitization (F-50, N-10, RT-10)", () => {
  it("contains the exact 59 allowed CSS custom property keys and excludes privacy/font/layout tokens", () => {
    expect(ALLOWED_THEME_TOKEN_KEYS.size).toBe(59);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--bg-canvas")).toBe(true);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--zone-editor")).toBe(true);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--seg-excluded-private")).toBe(true);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--radius-micro")).toBe(true);

    // Security-immutable & forbidden keys must NEVER be allowed
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--state-privacy-bg")).toBe(false);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--state-privacy-fg")).toBe(false);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--font-sans")).toBe(false);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--font-mono")).toBe(false);
    expect(ALLOWED_THEME_TOKEN_KEYS.has("--type-body")).toBe(false);
  });

  it("allows valid OKLCH, hex, rgb/rgba, hsl/hsla, bounded radii, highlight, and --zone-* tokens", () => {
    expect(isSafeThemeTokenValue("--bg-canvas", "oklch(0.972 0.004 80)")).toBe(true);
    expect(isSafeThemeTokenValue("--bg-canvas", "oklch(97.2% 0.004 80deg / 90%)")).toBe(true);
    expect(isSafeThemeTokenValue("--action-primary-bg", "#141416")).toBe(true);
    expect(isSafeThemeTokenValue("--action-primary-fg", "#fff")).toBe(true);
    expect(isSafeThemeTokenValue("--accent-focus-bg", "#3a56d41a")).toBe(true);
    expect(isSafeThemeTokenValue("--border-hairline", "rgba(24, 32, 58, 0.09)")).toBe(true);
    expect(isSafeThemeTokenValue("--border-strong", "rgb(24 32 58 / 20%)")).toBe(true);
    expect(isSafeThemeTokenValue("--zone-editor", "hsl(210, 60%, 45%)")).toBe(true);
    expect(isSafeThemeTokenValue("--zone-plugins", "hsla(280deg 55% 50% / 0.85)")).toBe(true);
    expect(isSafeThemeTokenValue("--radius-panel", "0")).toBe(true);
    expect(isSafeThemeTokenValue("--radius-panel", "12px")).toBe(true);
    expect(isSafeThemeTokenValue("--radius-modal", "24px")).toBe(true);
    expect(isSafeThemeTokenValue("--action-primary-highlight", "none")).toBe(true);
    expect(
      isSafeThemeTokenValue(
        "--action-primary-highlight",
        "inset 0 1px 0 rgba(255, 255, 255, 0.16)",
      ),
    ).toBe(true);

    expect(isSafeColorSwatch("#1A2138")).toBe(true);
    expect(isSafeColorSwatch("oklch(0.66 0.16 264)")).toBe(true);
    expect(isSafeColorSwatch("rgba(10, 20, 30, 0.5)")).toBe(true);
  });

  it("rejects CSS injection vectors, disallowed keys, and out-of-bounds radii/colors", () => {
    // Injection vectors
    expect(isSafeThemeTokenValue("--bg-canvas", "url(https://evil.test/x)")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "URL(https://evil.test/x)")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "@import url('https://evil.test')")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "expression(alert(1))")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "#fff</style><script>alert(1)</script>")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "#ffffff; color: red")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "#ffffff } body { display: none")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "javascript:alert(1)")).toBe(false);
    expect(isSafeThemeTokenValue("--bg-canvas", "data:image/svg+xml,<svg/>")).toBe(false);

    // Disallowed keys
    expect(isSafeThemeTokenValue("--state-privacy-bg", "#000000")).toBe(false);
    expect(isSafeThemeTokenValue("--state-privacy-fg", "#ffffff")).toBe(false);
    expect(isSafeThemeTokenValue("--font-sans", "Comic Sans")).toBe(false);

    // Out-of-bounds radius & highlight
    expect(isSafeThemeTokenValue("--radius-panel", "999px")).toBe(false);
    expect(isSafeThemeTokenValue("--radius-panel", "25px")).toBe(false);
    expect(isSafeThemeTokenValue("--radius-panel", "-4px")).toBe(false);
    expect(isSafeThemeTokenValue("--radius-panel", "1rem")).toBe(false);
    expect(
      isSafeThemeTokenValue(
        "--action-primary-highlight",
        "inset 0 1px 0 rgba(300, 0, 0, 0.5)",
      ),
    ).toBe(false);

    // Swatch rejections
    expect(isSafeColorSwatch("url(https://evil.test/beacon.svg)")).toBe(false);
    expect(isSafeColorSwatch("#fff; fill: red")).toBe(false);
    expect(isSafeColorSwatch("<script>")).toBe(false);
    expect(isSafeColorSwatch("oklch(0.5 0.9 200)")).toBe(false); // chroma > 0.5
  });
});

describe("buildSafeThemeCSS Scoped Light/Dark/Auto Rules (F-50)", () => {
  it("returns empty string for default fallback theme with empty token maps", () => {
    expect(BUILTIN_FALLBACK_THEME.id).toBe(DEFAULT_THEME_ID);
    expect(BUILTIN_FALLBACK_THEME.previewSwatches).toHaveLength(5);
    expect(buildSafeThemeCSS(BUILTIN_FALLBACK_THEME)).toBe("");
  });

  it("emits scoped light, auto-dark media query, and explicit html[data-theme='dark'] rules while dropping hostile entries", () => {
    const hostileTheme = makeSampleTheme({
      lightTokens: {
        "--bg-canvas": "oklch(0.968 0.008 258)",
        "--state-privacy-bg": "#ff0000",
        "--font-sans": "EvilFont",
        "--text-primary": "#111111; } body { display: none",
        "--radius-panel": "999px",
      },
      darkTokens: {
        "--bg-canvas": "oklch(0.142 0.020 268)",
        "--accent-focus": "url(https://evil.test/x)",
      },
    });

    const css = buildSafeThemeCSS(hostileTheme);
    expect(css).toContain(
      `:root[data-theme-pack="plugin:com.example.atelier:midnight-paper"] {`,
    );
    expect(css).toContain("--bg-canvas: oklch(0.968 0.008 258);");
    expect(css).toContain("@media (prefers-color-scheme: dark)");
    expect(css).toContain(
      `:root[data-theme-pack="plugin:com.example.atelier:midnight-paper"]:not([data-theme="light"]) {`,
    );
    expect(css).toContain(
      `html[data-theme="dark"][data-theme-pack="plugin:com.example.atelier:midnight-paper"] {`,
    );
    expect(css).toContain("--bg-canvas: oklch(0.142 0.020 268);");

    // Dropped hostile entries must not appear anywhere in output CSS
    expect(css).not.toContain("--state-privacy-bg");
    expect(css).not.toContain("--font-sans");
    expect(css).not.toContain("999px");
    expect(css).not.toContain("url(");
    expect(css).not.toContain("display: none");
  });

  it("handles dark-only and light-only appearance fallbacks", () => {
    const darkOnly = makeSampleTheme({
      id: "plugin:test:dark-only",
      appearance: "dark",
      lightTokens: {},
      darkTokens: { "--bg-canvas": "#101218" },
    });
    const darkCss = buildSafeThemeCSS(darkOnly);
    expect(darkCss).toContain(':root[data-theme-pack="plugin:test:dark-only"] {');
    expect(darkCss).toContain("--bg-canvas: #101218;");
    expect(darkCss).toContain('html[data-theme="dark"][data-theme-pack="plugin:test:dark-only"] {');

    const lightOnly = makeSampleTheme({
      id: "plugin:test:light-only",
      appearance: "light",
      lightTokens: { "--bg-canvas": "#faf8f5" },
      darkTokens: {},
    });
    const lightCss = buildSafeThemeCSS(lightOnly);
    expect(lightCss).toContain(':root[data-theme-pack="plugin:test:light-only"] {');
    expect(lightCss).toContain("--bg-canvas: #faf8f5;");
    expect(lightCss).toContain('html[data-theme="dark"][data-theme-pack="plugin:test:light-only"] {');
  });
});

describe("applyThemePackToDocument CSP Nonce & Cleanup (N-10)", () => {
  it("is completely safe in non-DOM environments without throwing", () => {
    expect(() => applyThemePackToDocument(makeSampleTheme(), null)).not.toThrow();
    expect(() => applyThemePackToDocument(null, null)).not.toThrow();
  });

  it("injects <style id='zoorompt-plugin-theme' nonce='...'> when <meta name='csp-nonce'> exists and cleans up on revert to default", () => {
    const storage = new Map<string, string>();
    const prevLocalStorage = globalThis.localStorage;
    Object.defineProperty(globalThis, "localStorage", {
      value: {
        getItem: (k: string) => storage.get(k) ?? null,
        setItem: (k: string, v: string) => storage.set(k, v),
        removeItem: (k: string) => storage.delete(k),
      },
      configurable: true,
    });

    try {
      const { doc, rootAttrs, headChildren } = createMockDocument(
        "dGVzdC1jc3Atbm9uY2UtMTIz",
      );
      const customTheme = makeSampleTheme();

      applyThemePackToDocument(customTheme, doc);
      expect(rootAttrs.get("data-theme-pack")).toBe(customTheme.id);
      expect(storage.get(ACTIVE_THEME_STORAGE_KEY)).toBe(customTheme.id);
      expect(headChildren).toHaveLength(1);
      expect(headChildren[0].id).toBe(THEME_STYLE_ELEMENT_ID);
      expect(headChildren[0].getAttribute("nonce")).toBe(
        "dGVzdC1jc3Atbm9uY2UtMTIz",
      );
      expect(headChildren[0].textContent).toContain("--bg-canvas:");

      // Updating to a second theme reuses the same <style> element
      const secondTheme = makeSampleTheme({
        id: "builtin:midnight-ink",
        source: "builtin",
        pluginInstallId: null,
        pluginId: null,
        lightTokens: { "--bg-canvas": "#f5f7ff" },
        darkTokens: { "--bg-canvas": "#111625" },
      });
      applyThemePackToDocument(secondTheme, doc);
      expect(headChildren).toHaveLength(1);
      expect(rootAttrs.get("data-theme-pack")).toBe("builtin:midnight-ink");
      expect(headChildren[0].textContent).toContain("#f5f7ff");

      // Reverting to default theme removes attribute & <style> element cleanly
      applyThemePackToDocument(BUILTIN_FALLBACK_THEME, doc);
      expect(rootAttrs.has("data-theme-pack")).toBe(false);
      expect(headChildren).toHaveLength(0);
      expect(storage.get(ACTIVE_THEME_STORAGE_KEY)).toBe(DEFAULT_THEME_ID);

      // Re-applying then passing null also cleans up cleanly
      applyThemePackToDocument(customTheme, doc);
      expect(headChildren).toHaveLength(1);
      applyThemePackToDocument(null, doc);
      expect(rootAttrs.has("data-theme-pack")).toBe(false);
      expect(headChildren).toHaveLength(0);
      expect(storage.get(ACTIVE_THEME_STORAGE_KEY)).toBe(DEFAULT_THEME_ID);
    } finally {
      Object.defineProperty(globalThis, "localStorage", {
        value: prevLocalStorage,
        configurable: true,
      });
    }
  });
});
