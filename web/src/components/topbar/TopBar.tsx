import React, { useEffect, useMemo, useState } from "react";
import type {
  AgentProviderDTO,
  ProjectDTO,
  RecommendedModelDTO,
  RunnerDetailDTO,
  RunnerInfoDTO,
  ThemePackDTO,
} from "../../api/schemas";
import type {
  EffortLevel,
  LayoutPreset,
  RunnerHarnessMode,
  ThemeMode,
  UIExperienceMode,
} from "../../state/workspaceReducer";
import {
  getSupportedEffortsForRunner,
  inferEffortFromModel,
  normalizeEffortForRunner,
  resolveModelForEffortChange,
} from "../../utils/effortCatalog";
import {
  DEFAULT_MASCOT_ID,
  type MascotPace,
  type StoredMascotPreference,
} from "../../utils/mascotRegistry";
import { VerifiedAgentSelector } from "../agent";
import { IconAgent, IconSearch } from "../Icons";
import {
  ExecutionOptionsPopover,
  type ExecutionOptionsPopoverProps,
  formatShortEffort,
} from "./ExecutionOptionsPopover";
import {
  dataClassToBadgeTone,
  privacyClassTooltip,
  ProjectSwitcher,
  type ProjectSwitcherProps,
} from "./ProjectSwitcher";
import {
  TopBarThemeMenu,
  type TopBarThemeMenuProps,
} from "./TopBarThemeMenu";
import {
  ZooMascotRunner,
  type ZooMascotRunnerProps,
} from "./ZooMascotRunner";

export {
  ExecutionOptionsPopover,
  type ExecutionOptionsPopoverProps,
  formatShortEffort,
  ProjectSwitcher,
  type ProjectSwitcherProps,
  dataClassToBadgeTone,
  privacyClassTooltip,
  TopBarThemeMenu,
  type TopBarThemeMenuProps,
  ZooMascotRunner,
  type ZooMascotRunnerProps,
};

export interface TopBarProps {
  projects: ProjectDTO[];
  activeProject: ProjectDTO | null;
  runners: RunnerInfoDTO[];
  runnerDetails?: RunnerDetailDTO[];
  agentProviders?: AgentProviderDTO[];
  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  uiMode?: UIExperienceMode;
  layoutPreset: LayoutPreset;
  spentUsd: number;
  costCap: number;
  theme: ThemeMode;
  themes?: ThemePackDTO[];
  activeThemeId?: string;
  offlineMode: boolean;
  explorerSupported?: boolean;
  explorerOpen: boolean;
  inspectorOpen: boolean;
  mascotPreference?: StoredMascotPreference;
  mascotPace?: MascotPace;
  onSelectProject: (projectId: string) => void;
  onOpenCreateProject: () => void;
  onSelectRunner: (
    runner: string,
    model?: string,
    mode?: RunnerHarnessMode,
    effort?: EffortLevel,
  ) => void;
  onSetUIMode?: (mode: UIExperienceMode) => void;
  onOpenAgentCenter?: () => void;
  onApplyLayoutPreset: (preset: LayoutPreset) => void;
  onOpenCommandPalette: () => void;
  onCycleTheme: () => void;
  onSelectTheme?: (themeId: string) => void;
  onOpenThemeGallery?: () => void;
  onOpenMascotSettings?: () => void;
  onToggleExplorer: () => void;
  onToggleInspector: () => void;
}

const CUSTOM_MODEL_SENTINEL = "__custom__";

const DEFAULT_MASCOT_PREFERENCE: StoredMascotPreference = {
  selection: DEFAULT_MASCOT_ID,
  custom: null,
};

const ANTIGRAVITY_FALLBACK_MODELS: RecommendedModelDTO[] = [
  {
    id: "gemini-4-neon-high",
    label: "Gemini Neon (High)",
    tier: "flagship",
    recommended: true,
  },
  {
    id: "gemini-4-neon-xhigh",
    label: "Gemini Neon (XHigh)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "gemini-4-neon-medium",
    label: "Gemini Neon (Medium)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-neon-low",
    label: "Gemini Neon (Low)",
    tier: "fast",
    recommended: false,
  },
  {
    id: "gemini-4-carbon-high",
    label: "Gemini Carbon (High)",
    tier: "flagship",
    recommended: true,
  },
  {
    id: "gemini-4-carbon-medium",
    label: "Gemini Carbon (Medium)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-carbon-low",
    label: "Gemini Carbon (Low)",
    tier: "fast",
    recommended: false,
  },
  {
    id: "gemini-4-helium-xhigh",
    label: "Gemini Helium (XHigh)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "gemini-4-helium-high",
    label: "Gemini Helium (High)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-helium-medium",
    label: "Gemini Helium (Medium)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-helium-low",
    label: "Gemini Helium (Low)",
    tier: "fast",
    recommended: false,
  },
  {
    id: "gemini-4-hydrogen-xhigh",
    label: "Gemini Hydrogen (XHigh)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-hydrogen-high",
    label: "Gemini Hydrogen (High)",
    tier: "balanced",
    recommended: true,
  },
  {
    id: "gemini-4-hydrogen-medium",
    label: "Gemini Hydrogen (Medium)",
    tier: "fast",
    recommended: false,
  },
  {
    id: "gemini-4-hydrogen-low",
    label: "Gemini Hydrogen (Low)",
    tier: "fast",
    recommended: false,
  },
  {
    id: "orchestrator-neon",
    label: "Orchestrator (Neon)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "orchestrator-carbon",
    label: "Orchestrator (Carbon)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "gemini-4-neon",
    label: "Gemini 4 Neon (Explicit Effort)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "gemini-4-carbon",
    label: "Gemini 4 Carbon (Explicit Effort)",
    tier: "flagship",
    recommended: false,
  },
  {
    id: "gemini-4-helium",
    label: "Gemini 4 Helium (Explicit Effort)",
    tier: "balanced",
    recommended: false,
  },
  {
    id: "gemini-4-hydrogen",
    label: "Gemini 4 Hydrogen (Explicit Effort)",
    tier: "fast",
    recommended: false,
  },
];

export const FALLBACK_RECOMMENDED_MODELS: Record<
  string,
  RecommendedModelDTO[]
> = {
  claudecode: [
    {
      id: "opus",
      label: "Claude Opus (Latest)",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "sonnet",
      label: "Claude Sonnet (Latest)",
      tier: "balanced",
      recommended: true,
    },
    {
      id: "haiku",
      label: "Claude Haiku (Latest)",
      tier: "fast",
      recommended: true,
    },
    {
      id: "opusplan",
      label: "Claude Opus Plan + Sonnet",
      tier: "flagship",
      recommended: false,
    },
    {
      id: "claude-opus-4-6",
      label: "Claude Opus 4.6",
      tier: "flagship",
      recommended: false,
    },
    {
      id: "claude-sonnet-4-6",
      label: "Claude Sonnet 4.6",
      tier: "balanced",
      recommended: false,
    },
    {
      id: "claude-opus-4-5",
      label: "Claude Opus 4.5",
      tier: "flagship",
      recommended: false,
    },
    {
      id: "claude-sonnet-4-5",
      label: "Claude Sonnet 4.5",
      tier: "balanced",
      recommended: false,
    },
    {
      id: "claude-haiku-4-5",
      label: "Claude Haiku 4.5",
      tier: "fast",
      recommended: false,
    },
  ],
  antigravity: [...ANTIGRAVITY_FALLBACK_MODELS],
  agy: [...ANTIGRAVITY_FALLBACK_MODELS],
  claudeapi: [
    {
      id: "claude-opus-4-6",
      label: "Claude Opus 4.6",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "claude-sonnet-4-6",
      label: "Claude Sonnet 4.6",
      tier: "balanced",
      recommended: true,
    },
    {
      id: "claude-opus-4-5",
      label: "Claude Opus 4.5",
      tier: "flagship",
      recommended: false,
    },
    {
      id: "claude-sonnet-4-5",
      label: "Claude Sonnet 4.5",
      tier: "balanced",
      recommended: false,
    },
    {
      id: "claude-haiku-4-5",
      label: "Claude Haiku 4.5",
      tier: "fast",
      recommended: false,
    },
  ],
  ollama: [
    {
      id: "llama3.2:latest",
      label: "Llama 3.2 (Local)",
      tier: "local",
      recommended: true,
    },
    {
      id: "qwen2.5:14b",
      label: "Qwen 2.5 14B (Local)",
      tier: "local",
      recommended: false,
    },
    {
      id: "gemma3:latest",
      label: "Gemma 3 (Local)",
      tier: "local",
      recommended: false,
    },
  ],
  openai: [
    { id: "gpt-5.4", label: "GPT-5.4", tier: "flagship", recommended: true },
    { id: "gpt-5", label: "GPT-5", tier: "flagship", recommended: true },
    { id: "gpt-4.1", label: "GPT-4.1", tier: "balanced", recommended: false },
    {
      id: "gpt-4.1-mini",
      label: "GPT-4.1 Mini",
      tier: "fast",
      recommended: false,
    },
    { id: "gpt-4o", label: "GPT-4o", tier: "balanced", recommended: true },
    { id: "o4-mini", label: "o4-mini", tier: "reasoning", recommended: false },
    { id: "o3", label: "o3", tier: "flagship", recommended: false },
  ],
  codex: [
    { id: "gpt-5.4", label: "GPT-5.4", tier: "flagship", recommended: true },
    {
      id: "gpt-5.3-codex",
      label: "GPT-5.3 Codex",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "gpt-5.2-codex",
      label: "GPT-5.2 Codex",
      tier: "flagship",
      recommended: false,
    },
    { id: "gpt-5.2", label: "GPT-5.2", tier: "balanced", recommended: false },
    {
      id: "gpt-5.1-codex",
      label: "GPT-5.1 Codex",
      tier: "balanced",
      recommended: false,
    },
    {
      id: "gpt-5.1-codex-mini",
      label: "GPT-5.1 Codex Mini",
      tier: "fast",
      recommended: false,
    },
    { id: "gpt-5", label: "GPT-5", tier: "flagship", recommended: false },
    { id: "o4-mini", label: "o4-mini", tier: "balanced", recommended: true },
    { id: "o3", label: "o3", tier: "flagship", recommended: false },
    {
      id: "codex-mini-latest",
      label: "Codex Mini (Latest)",
      tier: "fast",
      recommended: false,
    },
    { id: "gpt-4.1", label: "GPT-4.1", tier: "balanced", recommended: false },
  ],
  huggingface: [
    {
      id: "Qwen/Qwen2.5-72B-Instruct",
      label: "Qwen 2.5 72B Instruct",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "meta-llama/Llama-3.3-70B-Instruct",
      label: "Llama 3.3 70B Instruct",
      tier: "flagship",
      recommended: true,
    },
    {
      id: "mistralai/Mistral-Small-24B-Instruct-2501",
      label: "Mistral Small 24B",
      tier: "balanced",
      recommended: false,
    },
  ],
};

export function defaultModelForRunner(runnerId: string): string {
  switch (runnerId) {
    case "claudecode":
      return "sonnet";
    case "claudeapi":
      return "claude-sonnet-4-6";
    case "antigravity":
    case "agy":
      return "gemini-4-neon-high";
    case "openai":
      return "gpt-4o";
    case "codex":
      return "o4-mini";
    case "ollama":
      return "llama3.2:latest";
    case "huggingface":
      return "Qwen/Qwen2.5-72B-Instruct";
    default:
      return "sonnet";
  }
}

export function formatCompactModelOption(m: RecommendedModelDTO): string {
  if (m.id === "opus") return "opus (Latest)";
  if (m.id === "sonnet") return "sonnet (Latest)";
  if (m.id === "haiku") return "haiku (Latest)";
  if (m.id.startsWith("gemini-4-")) {
    return m.id.slice("gemini-4-".length);
  }
  return m.id;
}

interface NormalizedRunnerOption {
  id: string;
  name: string;
  available: boolean;
  authReady: boolean;
  loopbackOnly: boolean;
  defaultModel: string;
  recommendedModels: RecommendedModelDTO[];
}

export const TopBar: React.FC<TopBarProps> = ({
  projects,
  activeProject,
  runners,
  runnerDetails = [],
  agentProviders = [],
  selectedRunner,
  selectedModel,
  selectedMode,
  selectedEffort,
  uiMode = "guided",
  layoutPreset,
  spentUsd,
  costCap,
  theme,
  themes = [],
  activeThemeId = "builtin:archival-stone",
  offlineMode,
  explorerSupported = true,
  explorerOpen,
  inspectorOpen,
  mascotPreference,
  mascotPace = "idle",
  onSelectProject,
  onOpenCreateProject,
  onSelectRunner,
  onSetUIMode,
  onOpenAgentCenter,
  onApplyLayoutPreset,
  onOpenCommandPalette,
  onCycleTheme,
  onSelectTheme,
  onOpenThemeGallery,
  onOpenMascotSettings,
  onToggleExplorer,
  onToggleInspector,
}) => {
  const [customModelMode, setCustomModelMode] = useState(false);

  const resolvedMascot = mascotPreference ?? DEFAULT_MASCOT_PREFERENCE;

  const runnerOptions = useMemo<NormalizedRunnerOption[]>(() => {
    if (runnerDetails.length > 0) {
      return [...runnerDetails]
        .sort((a, b) => a.priority - b.priority)
        .map((d) => ({
          id: d.id,
          name: d.name,
          available: d.available,
          authReady: d.authReady,
          loopbackOnly: d.loopbackOnly,
          defaultModel: d.defaultModel || defaultModelForRunner(d.id),
          recommendedModels:
            d.recommendedModels.length > 0
              ? d.recommendedModels
              : FALLBACK_RECOMMENDED_MODELS[d.id] ?? [],
        }));
    }

    if (runners.length > 0) {
      return runners.map((r) => ({
        id: r.id,
        name: r.name || r.id,
        available: r.available,
        authReady: r.available,
        loopbackOnly: r.loopbackOnly,
        defaultModel: defaultModelForRunner(r.id),
        recommendedModels: FALLBACK_RECOMMENDED_MODELS[r.id] ?? [],
      }));
    }

    return [
      {
        id: selectedRunner,
        name: selectedRunner,
        available: false,
        authReady: false,
        loopbackOnly: selectedRunner === "ollama",
        defaultModel: defaultModelForRunner(selectedRunner),
        recommendedModels: FALLBACK_RECOMMENDED_MODELS[selectedRunner] ?? [],
      },
    ];
  }, [runnerDetails, runners, selectedRunner]);

  const hasAgentProviders = agentProviders.length > 0;
  const activeAgentProvider = useMemo(
    () => agentProviders.find((p) => p.id === selectedRunner) ?? null,
    [agentProviders, selectedRunner],
  );
  const verifiedCount = useMemo(
    () => agentProviders.filter((p) => p.verified).length,
    [agentProviders],
  );
  const activeAgentVerified = Boolean(activeAgentProvider?.verified);

  const activeRunnerOpt =
    runnerOptions.find((r) => r.id === selectedRunner) ?? runnerOptions[0];

  const activeModels = useMemo<RecommendedModelDTO[]>(() => {
    if (
      activeAgentProvider &&
      activeAgentProvider.recommendedModels.length > 0
    ) {
      return activeAgentProvider.recommendedModels;
    }
    return (
      activeRunnerOpt?.recommendedModels ??
      FALLBACK_RECOMMENDED_MODELS[selectedRunner] ??
      []
    );
  }, [activeAgentProvider, activeRunnerOpt, selectedRunner]);

  const supportedEfforts = useMemo(
    () => getSupportedEffortsForRunner(selectedRunner),
    [selectedRunner],
  );
  const effectiveEffort = useMemo(
    () => normalizeEffortForRunner(selectedRunner, selectedEffort),
    [selectedRunner, selectedEffort],
  );

  const isKnownModel = activeModels.some((m) => m.id === selectedModel);
  const showCustomInput =
    customModelMode || (selectedModel.trim().length > 0 && !isKnownModel);

  useEffect(() => {
    if (isKnownModel) {
      setCustomModelMode(false);
    }
  }, [selectedRunner, isKnownModel]);

  const activeRunnerAvailable = Boolean(activeRunnerOpt?.available);
  const activeAgentHealthy = hasAgentProviders
    ? verifiedCount > 0
    : Boolean(activeRunnerOpt?.available && activeRunnerOpt?.authReady);
  const agentsButtonTitle = hasAgentProviders
    ? verifiedCount > 0
      ? `검증된 연결 ${verifiedCount}개 · Agent 연결 센터 열기`
      : "연결 테스트 필요 · Agent 연결 센터 열기"
    : "AI Agent Connection Center 열기 — 로컬 CLI·API 연결 상태 확인 및 테스트";

  const handleEffortChange = (nextEffort: EffortLevel) => {
    const nextModel = resolveModelForEffortChange(
      selectedRunner,
      selectedModel,
      nextEffort,
      activeModels.map((m) => m.id),
    );
    onSelectRunner(selectedRunner, nextModel, selectedMode, nextEffort);
  };

  return (
    <header className="topbar" role="banner">
      <ProjectSwitcher
        projects={projects}
        activeProject={activeProject}
        offlineMode={offlineMode}
        onSelectProject={onSelectProject}
        onOpenCreateProject={onOpenCreateProject}
      />

      <div className="topbar-center">
        <div
          className="mode-chip topbar-center-pill"
          data-verified={
            hasAgentProviders ? String(activeAgentVerified) : undefined
          }
        >
          {hasAgentProviders ? (
            <VerifiedAgentSelector
              providers={agentProviders}
              selectedProviderId={selectedRunner}
              selectedModel={selectedModel}
              onSelectProvider={(providerId, defaultModel) => {
                setCustomModelMode(false);
                const nextMode =
                  providerId === "claudecode" ||
                  providerId === "antigravity" ||
                  providerId === "codex"
                    ? selectedMode
                    : "controlled";
                const nextEffort =
                  inferEffortFromModel(providerId, defaultModel) ??
                  normalizeEffortForRunner(providerId, selectedEffort);
                onSelectRunner(providerId, defaultModel, nextMode, nextEffort);
              }}
              onOpenAgentCenter={() => onOpenAgentCenter?.()}
            />
          ) : (
            <>
              <span
                className={`dot ${activeRunnerAvailable ? "dot-pass" : "dot-warn"}`}
                aria-label={
                  activeRunnerAvailable
                    ? "Runner available"
                    : "Runner unavailable"
                }
              />
              <label htmlFor="topbar-runner-select" className="sr-only">
                Runner
              </label>
              <select
                id="topbar-runner-select"
                aria-label="Execution runner"
                className="select-ghost mono topbar-runner-select"
                value={selectedRunner}
                onChange={(e) => {
                  const nextRunner = e.target.value;
                  const nextOpt = runnerOptions.find(
                    (r) => r.id === nextRunner,
                  );
                  const nextModel =
                    nextOpt?.defaultModel || defaultModelForRunner(nextRunner);
                  setCustomModelMode(false);
                  const nextEffort =
                    inferEffortFromModel(nextRunner, nextModel) ??
                    normalizeEffortForRunner(nextRunner, selectedEffort);
                  onSelectRunner(
                    nextRunner,
                    nextModel,
                    selectedMode,
                    nextEffort,
                  );
                }}
              >
                {runnerOptions.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.id}
                    {r.loopbackOnly ? " (local)" : ""}
                    {r.available ? "" : " [unavailable]"}
                  </option>
                ))}
              </select>
            </>
          )}

          <label htmlFor="topbar-model-select" className="sr-only">
            Model selection
          </label>
          <select
            id="topbar-model-select"
            aria-label="Model preset"
            className="select-ghost mono topbar-model-select"
            value={showCustomInput ? CUSTOM_MODEL_SENTINEL : selectedModel}
            onChange={(e) => {
              const val = e.target.value;
              if (val === CUSTOM_MODEL_SENTINEL) {
                setCustomModelMode(true);
                return;
              }
              setCustomModelMode(false);
              const inferredEffort = inferEffortFromModel(selectedRunner, val);
              onSelectRunner(
                selectedRunner,
                val,
                selectedMode,
                inferredEffort ?? effectiveEffort,
              );
            }}
          >
            {activeModels.map((m) => (
              <option key={m.id} value={m.id} title={`${m.id} — ${m.label}`}>
                {formatCompactModelOption(m)}
              </option>
            ))}
            <option value={CUSTOM_MODEL_SENTINEL}>Custom...</option>
          </select>

          {showCustomInput && (
            <>
              <label htmlFor="topbar-model-input" className="sr-only">
                Custom model identifier
              </label>
              <input
                id="topbar-model-input"
                type="text"
                className="select-ghost select-compact mono topbar-model-select"
                aria-label="Model name"
                placeholder="model-id..."
                value={selectedModel}
                onChange={(e) => {
                  const nextVal = e.target.value;
                  const inferredEffort = inferEffortFromModel(
                    selectedRunner,
                    nextVal,
                  );
                  onSelectRunner(
                    selectedRunner,
                    nextVal,
                    selectedMode,
                    inferredEffort ?? effectiveEffort,
                  );
                }}
                size={Math.max(10, Math.min(20, selectedModel.length + 1))}
              />
            </>
          )}

          <label htmlFor="topbar-effort-select" className="sr-only">
            Reasoning effort
          </label>
          <select
            id="topbar-effort-select"
            data-testid="topbar-effort-select"
            aria-label="Reasoning effort"
            className="select-ghost mono topbar-effort-select"
            value={effectiveEffort}
            title="F-07 pinned reasoning effort level"
            onChange={(e) => handleEffortChange(e.target.value as EffortLevel)}
          >
            {supportedEfforts.map((opt) => (
              <option
                key={opt.value}
                value={opt.value}
                title={`${opt.label} — ${opt.description}`}
              >
                {`E:${opt.shortLabel}`}
              </option>
            ))}
          </select>

          <ExecutionOptionsPopover
            selectedRunner={selectedRunner}
            selectedMode={selectedMode}
            selectedEffort={effectiveEffort}
            uiMode={uiMode}
            layoutPreset={layoutPreset}
            spentUsd={spentUsd}
            costCap={costCap}
            onChangeMode={(nextMode) =>
              onSelectRunner(
                selectedRunner,
                selectedModel,
                nextMode,
                effectiveEffort,
              )
            }
            onChangeEffort={handleEffortChange}
            onSetUIMode={onSetUIMode}
            onApplyLayoutPreset={onApplyLayoutPreset}
          />

          <button
            type="button"
            className="btn btn-sm pill topbar-agents-btn"
            data-testid="topbar-agents-btn"
            onClick={() => onOpenAgentCenter?.()}
            title={agentsButtonTitle}
          >
            <IconAgent size={13} />
            <span
              className={`dot ${activeAgentHealthy ? "dot-pass" : "dot-warn"}`}
            />
            <span className="topbar-agents-label">Agents</span>
          </button>
        </div>
      </div>

      <div className="topbar-right">
        <button
          type="button"
          className="icon-btn"
          data-testid="topbar-search-btn"
          onClick={onOpenCommandPalette}
          title="Command Palette & History Search (⌘K)"
        >
          <IconSearch size={14} />
          <kbd className="kbd">⌘K</kbd>
        </button>

        <button
          type="button"
          className="icon-btn"
          data-testid="topbar-toggle-explorer"
          disabled={!explorerSupported}
          aria-disabled={!explorerSupported}
          onClick={onToggleExplorer}
          aria-pressed={explorerSupported && explorerOpen}
          title={
            explorerSupported
              ? "사이드바 토글 (⌘B)"
              : "현재 화면은 자체 레이아웃을 사용합니다"
          }
        >
          <span className="mono type-micro">⌘B</span>
        </button>

        <button
          type="button"
          className="icon-btn"
          data-testid="topbar-toggle-inspector"
          onClick={onToggleInspector}
          aria-pressed={inspectorOpen}
          title="Toggle Right Inspector (⌘I)"
        >
          <span className="mono type-micro">⌘I</span>
        </button>

        <TopBarThemeMenu
          theme={theme}
          themes={themes}
          activeThemeId={activeThemeId}
          onCycleTheme={onCycleTheme}
          onSelectTheme={onSelectTheme}
          onOpenThemeGallery={onOpenThemeGallery}
        />

        <ZooMascotRunner
          selection={resolvedMascot.selection}
          customMascot={resolvedMascot.custom}
          pace={mascotPace}
          onClick={onOpenMascotSettings ?? onOpenThemeGallery}
        />
      </div>
    </header>
  );
};
