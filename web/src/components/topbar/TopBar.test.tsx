import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  AgentProviderDTO,
  ProjectDTO,
  RunnerInfoDTO,
  ThemePackDTO,
} from "../../api/schemas";
import {
  defaultModelForRunner as reExportedDefaultModelForRunner,
  TopBar as ReExportedTopBar,
  ZooMascotRunner as ReExportedZooMascotRunner,
  type TopBarProps,
} from "../TopBar";
import { UnifiedNavRail } from "../UnifiedNavRail";
import {
  ExecutionOptionsPopover,
  formatShortEffort,
} from "./ExecutionOptionsPopover";
import { dataClassToBadgeTone, ProjectSwitcher } from "./ProjectSwitcher";
import {
  defaultModelForRunner,
  FALLBACK_RECOMMENDED_MODELS,
  formatCompactModelOption,
  TopBar,
} from "./TopBar";
import { TopBarThemeMenu } from "./TopBarThemeMenu";
import { ZooMascotRunner } from "./ZooMascotRunner";

const SAMPLE_PROJECTS: ProjectDTO[] = [
  {
    id: "01ARZ3NDEKTSV4RRFFQ69G5FAV",
    name: "prompt-craft",
    dataClass: "shareable",
    createdAt: "2026-12-30T00:00:00Z",
  },
  {
    id: "01ARZ3NDEKTSV4RRFFQ69G5FAW",
    name: "tutorial:skill-basics",
    dataClass: "local-only",
    createdAt: "2026-12-30T00:01:00Z",
  },
];

const SAMPLE_RUNNERS: RunnerInfoDTO[] = [
  {
    id: "claudecode",
    name: "Claude Code",
    available: true,
    version: "1.0.0",
    authModes: ["cli"],
    loopbackOnly: false,
  },
  {
    id: "ollama",
    name: "Ollama",
    available: false,
    version: "",
    authModes: ["none"],
    loopbackOnly: true,
  },
];

const SAMPLE_AGENT_PROVIDER: AgentProviderDTO = {
  id: "claudecode",
  name: "Claude Code",
  category: "client",
  priority: 1,
  description: "Local Claude Code CLI harness",
  available: true,
  version: "1.0.0",
  resolvedPath: "/usr/local/bin/claude",
  authReady: true,
  authKind: "cli_session",
  authHint: "Authenticated",
  authModes: ["cli"],
  secretKeyName: "",
  secretConfigured: false,
  defaultModel: "sonnet",
  recommendedModels: [
    {
      id: "sonnet",
      label: "Claude Sonnet (Latest)",
      tier: "balanced",
      recommended: true,
    },
    {
      id: "opus",
      label: "Claude Opus (Latest)",
      tier: "flagship",
      recommended: true,
    },
  ],
  supportsHarness: true,
  supportsControlled: true,
  supportsCustomEndpoint: false,
  loopbackOnly: false,
  binaryPath: "/usr/local/bin/claude",
  defaultBinary: "claude",
  clientConfigDir: "",
  defaultClientConfigDir: "",
  baseUrl: "",
  defaultBaseUrl: "",
  endpointMode: "default",
  verified: true,
  verifiedAt: "2026-12-30T00:00:00Z",
  verifiedModel: "sonnet",
  verifiedLatencyMs: 120,
  configFingerprint: "abc123",
};

const SAMPLE_THEMES: ThemePackDTO[] = [
  {
    id: "builtin:archival-stone",
    source: "builtin",
    pluginInstallId: null,
    pluginId: null,
    name: "Archival Stone",
    description: "Warm archival paper palette",
    author: "zoorompt",
    version: "1.0.0",
    appearance: "both",
    previewSwatches: ["#F7F6F3", "#FFFFFF", "#141416"],
    lightTokens: {},
    darkTokens: {},
  },
  {
    id: "plugin:solar-ink",
    source: "plugin",
    pluginInstallId: "01ARZ3NDEKTSV4RRFFQ69G5FAX",
    pluginId: "theme-solar-ink",
    name: "Solar Ink",
    description: "Editorial ink contrast pack",
    author: "community",
    version: "1.2.0",
    appearance: "both",
    previewSwatches: ["#FDF6E3", "#EEE8D5", "#073642"],
    lightTokens: {},
    darkTokens: {},
  },
];

function createBaseProps(overrides: Partial<TopBarProps> = {}): TopBarProps {
  return {
    projects: SAMPLE_PROJECTS,
    activeProject: SAMPLE_PROJECTS[0] ?? null,
    runners: SAMPLE_RUNNERS,
    runnerDetails: [],
    agentProviders: [SAMPLE_AGENT_PROVIDER],
    selectedRunner: "claudecode",
    selectedModel: "sonnet",
    selectedMode: "harness",
    selectedEffort: "medium",
    uiMode: "guided",
    layoutPreset: "default",
    spentUsd: 0,
    costCap: 1.0,
    theme: "light",
    themes: SAMPLE_THEMES,
    activeThemeId: "builtin:archival-stone",
    offlineMode: false,
    explorerSupported: true,
    explorerOpen: true,
    inspectorOpen: false,
    onSelectProject: vi.fn(),
    onOpenCreateProject: vi.fn(),
    onSelectRunner: vi.fn(),
    onSetUIMode: vi.fn(),
    onOpenAgentCenter: vi.fn(),
    onApplyLayoutPreset: vi.fn(),
    onOpenCommandPalette: vi.fn(),
    onCycleTheme: vi.fn(),
    onSelectTheme: vi.fn(),
    onOpenThemeGallery: vi.fn(),
    onToggleExplorer: vi.fn(),
    onToggleInspector: vi.fn(),
    ...overrides,
  };
}

function extractEffortSelectHtml(html: string): string {
  const match = html.match(
    /<select[^>]*id="topbar-effort-select"[^>]*>[\s\S]*?<\/select>/,
  );
  return match?.[0] ?? "";
}

describe("Layer-2 Atomic TopBar (P0-UNIT-02 & S1B-Wire-TopBar-Rail)", () => {
  it("renders clean 3-zone resting TopBar with direct effort select, Zoo mascot, zero standalone ? HelpTip clutter, and zero inline style= (N-10)", () => {
    const html = renderToStaticMarkup(<TopBar {...createBaseProps()} />);

    // Clean 3-zone visual rhythm
    expect(html).toContain('class="topbar"');
    expect(html).toContain('class="topbar-left"');
    expect(html).toContain('class="topbar-center"');
    expect(html).toContain('class="mode-chip topbar-center-pill"');
    expect(html).toContain('class="topbar-right"');

    // Resting controls
    expect(html).toContain('data-testid="verified-agent-selector"');
    expect(html).toContain('id="topbar-model-select"');
    expect(html).toContain('id="topbar-effort-select"');
    expect(html).toContain('data-testid="topbar-effort-select"');
    expect(html).toContain('data-testid="topbar-exec-options-btn"');
    expect(html).toContain("harness · med");
    expect(html).toContain('data-testid="topbar-agents-btn"');
    expect(html).toContain('<span class="topbar-agents-label">Agents</span>');
    expect(html).toContain("⌘K");
    expect(html).toContain('data-testid="topbar-toggle-explorer"');
    expect(html).toContain("⌘B");
    expect(html).toContain("⌘I");
    expect(html).toContain('data-testid="topbar-theme-picker-btn"');
    expect(html).toContain('data-testid="topbar-zoo-mascot"');

    // Popovers remain closed on resting bar
    expect(html).not.toContain('data-testid="topbar-exec-options-popover"');
    expect(html).not.toContain('data-testid="topbar-theme-popover"');

    // Zero standalone HelpTip ? triggers crowding the resting TopBar
    expect(html).not.toContain("help-tip-trigger");

    // N-10 strict CSP: zero inline styles
    expect(html).not.toContain('style="');
  });

  it("renders runner-specific effort options in #topbar-effort-select for claudecode, codex, and antigravity", () => {
    const claudeHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          agentProviders: [],
          selectedRunner: "claudecode",
          selectedModel: "sonnet",
          selectedEffort: "xhigh",
        })}
      />,
    );
    const claudeSelect = extractEffortSelectHtml(claudeHtml);
    expect(claudeSelect).toContain('value="low"');
    expect(claudeSelect).toContain('value="medium"');
    expect(claudeSelect).toContain('value="high"');
    expect(claudeSelect).toContain('value="max"');
    expect(claudeSelect).toContain("E:max");
    expect(claudeSelect).not.toContain('value="minimal"');
    expect(claudeSelect).not.toContain('value="xhigh"');
    // Normalizes unsupported xhigh -> max on claudecode
    expect(claudeHtml).toContain("harness · max");
    expect(claudeHtml).not.toContain('style="');

    const codexHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          agentProviders: [],
          selectedRunner: "codex",
          selectedModel: "gpt-5.3-codex",
          selectedEffort: "xhigh",
        })}
      />,
    );
    const codexSelect = extractEffortSelectHtml(codexHtml);
    expect(codexSelect).toContain('value="minimal"');
    expect(codexSelect).toContain("E:min");
    expect(codexSelect).toContain('value="low"');
    expect(codexSelect).toContain('value="medium"');
    expect(codexSelect).toContain('value="high"');
    expect(codexSelect).toContain('value="xhigh"');
    expect(codexSelect).toContain("E:xhigh");
    expect(codexSelect).not.toContain('value="max"');
    expect(codexHtml).not.toContain('style="');

    const agyHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          agentProviders: [],
          selectedRunner: "antigravity",
          selectedModel: "gemini-4-neon-high",
          selectedEffort: "high",
        })}
      />,
    );
    const agySelect = extractEffortSelectHtml(agyHtml);
    expect(agySelect).toContain('value="low"');
    expect(agySelect).toContain('value="medium"');
    expect(agySelect).toContain('value="high"');
    expect(agySelect).toContain('value="xhigh"');
    expect(agySelect).toContain("E:xhigh");
    expect(agySelect).toContain('value="max"');
    expect(agySelect).toContain("E:max");
    expect(agySelect).not.toContain('value="minimal"');
    expect(agyHtml).not.toContain('style="');
  });

  it("matches full Go backend FALLBACK_RECOMMENDED_MODELS catalogs and formats compact model labels cleanly", () => {
    expect(FALLBACK_RECOMMENDED_MODELS.claudecode).toHaveLength(9);
    expect(FALLBACK_RECOMMENDED_MODELS.codex).toHaveLength(11);
    expect(FALLBACK_RECOMMENDED_MODELS.antigravity).toHaveLength(21);
    expect(FALLBACK_RECOMMENDED_MODELS.agy).toHaveLength(21);
    expect(FALLBACK_RECOMMENDED_MODELS.claudeapi).toHaveLength(5);
    expect(FALLBACK_RECOMMENDED_MODELS.openai).toHaveLength(7);

    expect(
      FALLBACK_RECOMMENDED_MODELS.claudecode?.map((m) => m.id),
    ).toEqual([
      "opus",
      "sonnet",
      "haiku",
      "opusplan",
      "claude-opus-4-6",
      "claude-sonnet-4-6",
      "claude-opus-4-5",
      "claude-sonnet-4-5",
      "claude-haiku-4-5",
    ]);

    expect(FALLBACK_RECOMMENDED_MODELS.codex?.map((m) => m.id)).toEqual([
      "gpt-5.4",
      "gpt-5.3-codex",
      "gpt-5.2-codex",
      "gpt-5.2",
      "gpt-5.1-codex",
      "gpt-5.1-codex-mini",
      "gpt-5",
      "o4-mini",
      "o3",
      "codex-mini-latest",
      "gpt-4.1",
    ]);

    expect(
      formatCompactModelOption({
        id: "haiku",
        label: "Claude Haiku (Latest)",
        tier: "fast",
        recommended: true,
      }),
    ).toBe("haiku (Latest)");
    expect(
      formatCompactModelOption({
        id: "gemini-4-neon-high",
        label: "Gemini Neon (High)",
        tier: "flagship",
        recommended: true,
      }),
    ).toBe("neon-high");
    expect(
      formatCompactModelOption({
        id: "gemini-4-neon",
        label: "Gemini 4 Neon (Explicit Effort)",
        tier: "flagship",
        recommended: false,
      }),
    ).toBe("neon");

    const agyHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          agentProviders: [],
          runners: [],
          selectedRunner: "antigravity",
          selectedModel: "gemini-4-neon-high",
        })}
      />,
    );
    expect(agyHtml).toContain(">neon-high</option>");
    expect(agyHtml).toContain(">carbon-high</option>");
    expect(agyHtml).toContain(">orchestrator-neon</option>");
    expect(agyHtml).not.toContain('style="');
  });

  it("renders ZooMascotRunner inside .topbar-right with active selection & pace, and omits it when selection is 'off'", () => {
    const turboHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          mascotPreference: { selection: "lion-cub", custom: null },
          mascotPace: "turbo",
        })}
      />,
    );
    const rightZoneIdx = turboHtml.indexOf('class="topbar-right"');
    const themeBtnIdx = turboHtml.indexOf('data-testid="topbar-theme-picker-btn"');
    const mascotIdx = turboHtml.indexOf('data-testid="topbar-zoo-mascot"');

    expect(rightZoneIdx).toBeGreaterThan(-1);
    expect(themeBtnIdx).toBeGreaterThan(rightZoneIdx);
    expect(mascotIdx).toBeGreaterThan(themeBtnIdx);
    expect(turboHtml).toContain('data-mascot="lion-cub"');
    expect(turboHtml).toContain('data-pace="turbo"');
    expect(turboHtml).not.toContain('style="');

    const offHtml = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          mascotPreference: { selection: "off", custom: null },
          mascotPace: "active",
        })}
      />,
    );
    expect(offHtml).not.toContain('data-testid="topbar-zoo-mascot"');
    expect(offHtml).not.toContain('style="');
  });

  it("renders ProjectSwitcher privacy StatusBadge tones and offline Local / Keyless badge cleanly", () => {
    expect(dataClassToBadgeTone("shareable")).toBe("pass");
    expect(dataClassToBadgeTone("redacted")).toBe("warn");
    expect(dataClassToBadgeTone("local-only")).toBe("fail");

    const html = renderToStaticMarkup(
      <ProjectSwitcher
        projects={SAMPLE_PROJECTS}
        activeProject={{
          id: "01ARZ3NDEKTSV4RRFFQ69G5FAV",
          name: "vault-prompts",
          dataClass: "redacted",
          createdAt: "2026-12-30T00:00:00Z",
        }}
        offlineMode={true}
        onSelectProject={vi.fn()}
        onOpenCreateProject={vi.fn()}
      />,
    );

    expect(html).toContain('optgroup label="Tutorial Sandboxes"');
    expect(html).toContain("+ New");
    expect(html).toContain('data-testid="topbar-privacy-badge"');
    expect(html).toContain('data-tone="warn"');
    expect(html).toContain("민감 정보 자동 마스킹(redaction)");
    expect(html).toContain('data-testid="offline-keyless-chip"');
    expect(html).toContain("Local / Keyless");
    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toContain('style="');
  });

  it("renders fallback runner selector and custom model input when agentProviders are empty and custom model is active", () => {
    const html = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          agentProviders: [],
          selectedRunner: "openai",
          selectedModel: "ft:gpt-4.1:custom-eval",
          spentUsd: 0.045,
        })}
      />,
    );

    expect(html).toContain('id="topbar-runner-select"');
    expect(html).toContain('id="topbar-model-select"');
    expect(html).toContain('id="topbar-model-input"');
    expect(html).toContain('value="ft:gpt-4.1:custom-eval"');
    expect(html).toContain("$0.045");
    expect(html).not.toContain('style="');
  });

  it("ExecutionOptionsPopover (defaultOpen=true) exposes every execution & workspace control with zero feature loss", () => {
    expect(formatShortEffort("minimal")).toBe("min");
    expect(formatShortEffort("low")).toBe("low");
    expect(formatShortEffort("medium")).toBe("med");
    expect(formatShortEffort("high")).toBe("high");
    expect(formatShortEffort("xhigh")).toBe("xhigh");
    expect(formatShortEffort("max")).toBe("max");

    const html = renderToStaticMarkup(
      <ExecutionOptionsPopover
        selectedRunner="codex"
        selectedMode="controlled"
        selectedEffort="high"
        uiMode="advanced"
        layoutPreset="diff_analysis"
        spentUsd={0.012}
        costCap={1.0}
        onChangeMode={vi.fn()}
        onChangeEffort={vi.fn()}
        onSetUIMode={vi.fn()}
        onApplyLayoutPreset={vi.fn()}
        defaultOpen={true}
      />,
    );

    expect(html).toContain('data-testid="topbar-exec-options-btn"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain("controlled · high");
    expect(html).toContain('class="topbar-exec-spend mono">$0.012</span>');

    expect(html).toContain('data-testid="topbar-exec-options-popover"');
    expect(html).toContain('aria-label="Harness isolation mode"');
    expect(html).toContain('aria-label="Reasoning effort level"');
    expect(html).toContain('value="minimal"');
    expect(html).toContain('value="xhigh"');
    expect(html).toContain('data-testid="topbar-ui-mode-toggle"');
    expect(html).toContain('aria-pressed="true"');
    expect(html).toContain("간편");
    expect(html).toContain("고급");
    expect(html).toContain('aria-label="Workspace layout preset"');
    expect(html).toContain("Diff Analysis");
    expect(html).toContain("$0.012 / $1.00");
    expect(html).not.toContain('style="');
  });

  it("TopBarThemeMenu (defaultOpen=true) renders mode cycle button, built-in & plugin themes, and appearance gallery CTA", () => {
    const html = renderToStaticMarkup(
      <TopBarThemeMenu
        theme="dark"
        themes={SAMPLE_THEMES}
        activeThemeId="builtin:archival-stone"
        onCycleTheme={vi.fn()}
        onSelectTheme={vi.fn()}
        onOpenThemeGallery={vi.fn()}
        defaultOpen={true}
      />,
    );

    expect(html).toContain('data-testid="topbar-theme-picker-btn"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('data-testid="topbar-theme-popover"');
    expect(html).toContain("화면 모드");
    expect(html).toContain('data-testid="topbar-theme-mode-cycle"');
    expect(html).toContain(">dark</span>");
    expect(html).toContain('role="menuitemradio"');
    expect(html).toContain('aria-checked="true"');
    expect(html).toContain("Archival Stone");
    expect(html).toContain("Solar Ink");
    expect(html).toContain("외관 &amp; 테마 설정 열기 →");
    expect(html).not.toContain('style="');
  });

  it("disables topbar-toggle-explorer when explorerSupported={false} and marks UnifiedNavRail collapse button with nav-rail-collapse-btn", () => {
    const html = renderToStaticMarkup(
      <TopBar
        {...createBaseProps({
          explorerSupported: false,
          explorerOpen: true,
        })}
      />,
    );

    const explorerBtnMatch = html.match(
      /<button[^>]*data-testid="topbar-toggle-explorer"[^>]*>/,
    );
    expect(explorerBtnMatch).not.toBeNull();
    expect(explorerBtnMatch?.[0]).toContain("disabled");
    expect(explorerBtnMatch?.[0]).toContain('aria-disabled="true"');
    expect(explorerBtnMatch?.[0]).toContain('aria-pressed="false"');
    expect(html).not.toContain('style="');

    const railHtml = renderToStaticMarkup(
      <UnifiedNavRail
        activeNav="editor"
        collapsed={false}
        onSelectNav={vi.fn()}
        onToggleCollapsed={vi.fn()}
      />,
    );
    expect(railHtml).toContain('class="nav-item nav-rail-collapse-btn"');
    expect(railHtml).not.toContain('style="');
  });

  it("preserves backward-compatible re-exports from web/src/components/TopBar.tsx", () => {
    expect(ReExportedTopBar).toBe(TopBar);
    expect(ReExportedZooMascotRunner).toBe(ZooMascotRunner);
    expect(reExportedDefaultModelForRunner).toBe(defaultModelForRunner);
    expect(defaultModelForRunner("claudecode")).toBe("sonnet");
    expect(defaultModelForRunner("claudeapi")).toBe("claude-sonnet-4-6");
    expect(defaultModelForRunner("antigravity")).toBe("gemini-4-neon-high");
    expect(defaultModelForRunner("agy")).toBe("gemini-4-neon-high");
    expect(defaultModelForRunner("openai")).toBe("gpt-4o");
    expect(defaultModelForRunner("codex")).toBe("o4-mini");
    expect(defaultModelForRunner("ollama")).toBe("llama3.2:latest");
    expect(defaultModelForRunner("huggingface")).toBe(
      "Qwen/Qwen2.5-72B-Instruct",
    );
    expect(defaultModelForRunner("unknown-runner")).toBe("sonnet");
    expect(FALLBACK_RECOMMENDED_MODELS.claudecode?.length).toBe(9);
  });
});
