import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import {
  BUILTIN_MASCOTS,
  DEFAULT_MASCOT_ID,
  parseCustomMascotJson,
  SAMPLE_CUSTOM_MASCOT_JSON,
} from "../../utils/mascotRegistry";
import { ZooMascotSettingsCard } from "../settings/ZooMascotSettingsCard";
import { ZooMascotRunner } from "./ZooMascotRunner";

describe("ZooMascotRunner & ZooMascotSettingsCard", () => {
  it("renders lion-cub default mascot button with crisp SVG groups and zero inline styles", () => {
    const html = renderToStaticMarkup(
      <ZooMascotRunner selection={DEFAULT_MASCOT_ID} pace="idle" />,
    );

    expect(html).toContain("<button");
    expect(html).toContain('class="zoo-mascot-btn"');
    expect(html).toContain('data-testid="topbar-zoo-mascot"');
    expect(html).toContain('data-mascot="lion-cub"');
    expect(html).toContain('data-pace="idle"');
    expect(html).toContain('viewBox="0 0 40 24"');
    expect(html).toContain('class="zoo-mascot-track"');
    expect(html).toContain('class="zoo-mascot-dust"');
    expect(html).toContain('class="zoo-mascot-tail"');
    expect(html).toContain('class="zoo-mascot-leg-back"');
    expect(html).toContain('class="zoo-mascot-body"');
    expect(html).toContain('class="zoo-mascot-leg-front"');
    expect(html).toContain("아기 사자");
    expect(html).not.toContain("style=");
    expect(html).not.toContain("http://");
    expect(html).not.toContain("https://");
  });

  it("renders rabbit, corgi, horse, and tiger-cub presets across idle/active/turbo paces", () => {
    const paces = ["idle", "active", "turbo"] as const;
    for (const preset of BUILTIN_MASCOTS) {
      const pace = paces[BUILTIN_MASCOTS.indexOf(preset) % paces.length];
      const html = renderToStaticMarkup(
        <ZooMascotRunner selection={preset.id} pace={pace} />,
      );

      expect(html).toContain(`data-mascot="${preset.id}"`);
      expect(html).toContain(`data-pace="${pace}"`);
      expect(html).toContain(preset.nameKo);
      expect(html).toContain(preset.geometry.bodyPath.slice(0, 18));
      expect(html).not.toContain("style=");
    }
  });

  it("returns empty markup when selection is off", () => {
    const html = renderToStaticMarkup(
      <ZooMascotRunner selection="off" pace="active" />,
    );
    expect(html).toBe("");
  });

  it("renders sanitized custom mascot geometry and falls back to lion-cub if custom config is unsafe", () => {
    const parsed = parseCustomMascotJson(SAMPLE_CUSTOM_MASCOT_JSON);
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;

    const customHtml = renderToStaticMarkup(
      <ZooMascotRunner
        selection="custom"
        customMascot={parsed.config}
        pace="turbo"
        interactive={false}
        testId="custom-preview"
      />,
    );

    expect(customHtml).toContain("<span");
    expect(customHtml).toContain('class="zoo-mascot-btn zoo-mascot-preview"');
    expect(customHtml).toContain('data-testid="custom-preview"');
    expect(customHtml).toContain('data-mascot="custom"');
    expect(customHtml).toContain('data-pace="turbo"');
    expect(customHtml).toContain("아기 여우");
    expect(customHtml).toContain(parsed.config.bodyPath.slice(0, 20));
    expect(customHtml).not.toContain("style=");

    // Unsafe unvalidated prop falls back cleanly to lion-cub silhouette
    const fallbackHtml = renderToStaticMarkup(
      <ZooMascotRunner
        selection="custom"
        customMascot={{ name: "Evil<script>", bodyPath: "<script>" }}
        pace="active"
      />,
    );
    expect(fallbackHtml).toContain("아기 사자");
    expect(fallbackHtml).not.toContain("<script>");
    expect(fallbackHtml).not.toContain("style=");
  });

  it("renders ZooMascotSettingsCard with all presets, speed pills, custom importer, and Theme Authoring Guide with zero inline styles", () => {
    const parsed = parseCustomMascotJson(SAMPLE_CUSTOM_MASCOT_JSON);
    expect(parsed.ok).toBe(true);
    const custom = parsed.ok ? parsed.config : null;

    const html = renderToStaticMarkup(
      <ZooMascotSettingsCard
        preference={{ selection: "lion-cub", custom }}
        onChangePreference={vi.fn()}
      />,
    );

    // Mascot picker card & pace preview pills
    expect(html).toContain("Zoo 러닝 마스코트");
    expect(html).toContain('data-testid="mascot-pace-pill-idle"');
    expect(html).toContain('data-testid="mascot-pace-pill-active"');
    expect(html).toContain('data-testid="mascot-pace-pill-turbo"');

    // All 5 built-in presets + custom + off
    for (const id of [
      "lion-cub",
      "rabbit",
      "corgi",
      "horse",
      "tiger-cub",
      "custom",
      "off",
    ]) {
      expect(html).toContain(`data-testid="mascot-option-${id}"`);
    }

    // Custom importer actions
    expect(html).toContain("커스텀 동물 SVG Path 등록하기");
    expect(html).toContain("예시 불러오기 (Load Sample Fox)");
    expect(html).toContain("검증 및 적용");
    expect(html).toContain("기본 아기 사자로 복원");

    // Theme Authoring Guide card
    expect(html).toContain('class="ui-card theme-authoring-card"');
    expect(html).toContain("59-Token OKLCH 허용 목록");
    expect(html).toContain("대비 안전 기준 (RT-10)");
    expect(html).toContain("|L_bg - L_fg| &gt;= 0.42");
    expect(html).toContain("--state-privacy-bg");
    expect(html).toContain("--state-privacy-fg");
    expect(html).toContain("theme/getTokens");
    expect(html).toContain("docs/guides/theme-plugin-authoring.md");

    // Strict N-10 CSP check
    expect(html).not.toContain("style=");
  });
});
