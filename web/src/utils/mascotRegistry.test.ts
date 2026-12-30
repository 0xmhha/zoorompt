import { afterEach, describe, expect, it, vi } from "vitest";
import {
  BUILTIN_MASCOTS,
  computeMascotPace,
  DEFAULT_MASCOT_ID,
  getBuiltinMascot,
  isBuiltinMascotId,
  isMascotSelectionId,
  isSafeSvgPath,
  loadMascotPreference,
  MASCOT_STORAGE_KEY,
  parseCustomMascotJson,
  SAMPLE_CUSTOM_MASCOT_JSON,
  SAFE_SVG_PATH_RE,
  saveMascotPreference,
} from "./mascotRegistry";

describe("mascotRegistry", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("defines lion-cub as DEFAULT_MASCOT_ID and exposes all 5 built-in presets with safe SVG paths", () => {
    expect(DEFAULT_MASCOT_ID).toBe("lion-cub");
    expect(MASCOT_STORAGE_KEY).toBe("zoorompt_mascot_v1");
    expect(BUILTIN_MASCOTS.map((m) => m.id)).toEqual([
      "lion-cub",
      "rabbit",
      "corgi",
      "horse",
      "tiger-cub",
    ]);

    for (const preset of BUILTIN_MASCOTS) {
      expect(preset.nameKo.length).toBeGreaterThan(0);
      expect(preset.nameEn.length).toBeGreaterThan(0);
      expect(preset.tagline.length).toBeGreaterThan(0);
      expect(isSafeSvgPath(preset.geometry.bodyPath)).toBe(true);
      expect(SAFE_SVG_PATH_RE.test(preset.geometry.bodyPath)).toBe(true);

      if (preset.geometry.legFrontPath) {
        expect(isSafeSvgPath(preset.geometry.legFrontPath)).toBe(true);
      }
      if (preset.geometry.legBackPath) {
        expect(isSafeSvgPath(preset.geometry.legBackPath)).toBe(true);
      }
      if (preset.geometry.tailPath) {
        expect(isSafeSvgPath(preset.geometry.tailPath)).toBe(true);
      }
      if (preset.geometry.detailPath) {
        expect(isSafeSvgPath(preset.geometry.detailPath)).toBe(true);
      }
    }
  });

  it("checks mascot ID guards and preset lookup fallback", () => {
    expect(isBuiltinMascotId("lion-cub")).toBe(true);
    expect(isBuiltinMascotId("corgi")).toBe(true);
    expect(isBuiltinMascotId("custom")).toBe(false);
    expect(isMascotSelectionId("custom")).toBe(true);
    expect(isMascotSelectionId("off")).toBe(true);
    expect(isMascotSelectionId("dragon")).toBe(false);
    expect(getBuiltinMascot("rabbit").nameEn).toBe("Baby Rabbit");
  });

  it("strictly validates SVG path strings via SAFE_SVG_PATH_RE and isSafeSvgPath", () => {
    expect(isSafeSvgPath("M 10 10 L 20 20 Z")).toBe(true);
    expect(isSafeSvgPath("m0,0 c5,-2 10,+2 15,0 z")).toBe(true);

    // Rejects short/empty/oversized/non-moveto or injection payloads
    expect(isSafeSvgPath("")).toBe(false);
    expect(isSafeSvgPath("M1")).toBe(false);
    expect(isSafeSvgPath("class")).toBe(false);
    expect(isSafeSvgPath(`M 0 0 ${"L 1 1 ".repeat(500)}`)).toBe(false);
    expect(isSafeSvgPath('M0 0" onload="alert(1)')).toBe(false);
    expect(isSafeSvgPath("M0 0<script>alert(1)</script>")).toBe(false);
    expect(isSafeSvgPath("url(https://evil.example/x.svg)")).toBe(false);
    expect(isSafeSvgPath("javascript:alert(1)")).toBe(false);
  });

  it("parses SAMPLE_CUSTOM_MASCOT_JSON cleanly and rejects malicious custom JSON inputs", () => {
    const sampleRes = parseCustomMascotJson(SAMPLE_CUSTOM_MASCOT_JSON);
    expect(sampleRes.ok).toBe(true);
    if (sampleRes.ok) {
      expect(sampleRes.config.name).toContain("여우");
      expect(isSafeSvgPath(sampleRes.config.bodyPath)).toBe(true);
      expect(sampleRes.config.tailPath).toBeDefined();
    }

    expect(parseCustomMascotJson("").ok).toBe(false);
    expect(parseCustomMascotJson("{not-json").ok).toBe(false);
    expect(parseCustomMascotJson("[]").ok).toBe(false);

    // Rejects forbidden name characters / length / control chars
    expect(
      parseCustomMascotJson(
        JSON.stringify({ name: "", bodyPath: "M 0 0 L 10 10 Z" }),
      ).ok,
    ).toBe(false);
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "A".repeat(33),
          bodyPath: "M 0 0 L 10 10 Z",
        }),
      ).ok,
    ).toBe(false);
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "<img src=x onerror=1>",
          bodyPath: "M 0 0 L 10 10 Z",
        }),
      ).ok,
    ).toBe(false);
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "javascript:evil",
          bodyPath: "M 0 0 L 10 10 Z",
        }),
      ).ok,
    ).toBe(false);
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "Fox\u0007",
          bodyPath: "M 0 0 L 10 10 Z",
        }),
      ).ok,
    ).toBe(false);

    // Rejects unsafe bodyPath or optional paths
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "BadBody",
          bodyPath: "M 0 0 url(https://evil.test/a)",
        }),
      ).ok,
    ).toBe(false);
    expect(
      parseCustomMascotJson(
        JSON.stringify({
          name: "BadTail",
          bodyPath: "M 0 0 L 10 10 Z",
          tailPath: "' onclick='alert(1)",
        }),
      ).ok,
    ).toBe(false);
  });

  it("loads and saves mascot preferences safely with localStorage fallback", () => {
    // SSR / unavailable storage defaults to lion-cub
    vi.stubGlobal("localStorage", undefined);
    expect(loadMascotPreference()).toEqual({
      selection: "lion-cub",
      custom: null,
    });

    const store = new Map<string, string>();
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => {
        store.set(k, v);
      },
    });

    saveMascotPreference({ selection: "corgi", custom: null });
    expect(loadMascotPreference()).toEqual({
      selection: "corgi",
      custom: null,
    });

    const sample = parseCustomMascotJson(SAMPLE_CUSTOM_MASCOT_JSON);
    expect(sample.ok).toBe(true);
    if (sample.ok) {
      saveMascotPreference({ selection: "custom", custom: sample.config });
      const loaded = loadMascotPreference();
      expect(loaded.selection).toBe("custom");
      expect(loaded.custom?.name).toBe(sample.config.name);
    }

    // Tampered custom storage without valid custom config falls back to lion-cub
    store.set(
      MASCOT_STORAGE_KEY,
      JSON.stringify({
        selection: "custom",
        custom: { name: "Evil", bodyPath: "<script>" },
      }),
    );
    expect(loadMascotPreference()).toEqual({
      selection: "lion-cub",
      custom: null,
    });
  });

  it("computes mascot pace accurately from execution load", () => {
    expect(computeMascotPace({})).toBe("idle");
    expect(
      computeMascotPace({
        activeRun: null,
        pluginProgress: null,
        busy: false,
      }),
    ).toBe("idle");

    expect(computeMascotPace({ busy: true })).toBe("active");
    expect(computeMascotPace({ pluginProgress: { step: "scan" } })).toBe(
      "active",
    );
    expect(computeMascotPace({ activeRun: { totalRuns: 1 } })).toBe("active");

    // Multi-run experiment or concurrent run + plugin progress -> turbo
    expect(computeMascotPace({ activeRun: { totalRuns: 4 } })).toBe("turbo");
    expect(
      computeMascotPace({
        activeRun: { totalRuns: 1 },
        pluginProgress: { step: "eval" },
      }),
    ).toBe("turbo");
  });
});
