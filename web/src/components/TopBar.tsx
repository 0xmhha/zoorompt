import React, { useEffect, useMemo, useRef, useState } from "react";
import type {
  AgentProviderDTO,
  DataClass,
  ProjectDTO,
  RecommendedModelDTO,
  RunnerDetailDTO,
  RunnerInfoDTO,
  ThemePackDTO,
} from "../api/schemas";
import type {
  EffortLevel,
  LayoutPreset,
  RunnerHarnessMode,
  ThemeMode,
  UIExperienceMode,
} from "../state/workspaceReducer";
import { VerifiedAgentSelector } from "./agent";
import { BrandLockup } from "./BrandMark";
import { HelpTip } from "./HelpTip";
import {
  IconAgent,
  IconLock,
  IconPalette,
  IconSearch,
  IconTheme,
  ThemeSwatches,
} from "./Icons";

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
  onToggleExplorer: () => void;
  onToggleInspector: () => void;
}

const CUSTOM_MODEL_SENTINEL = "__custom__";

const FALLBACK_RECOMMENDED_MODELS: Record<string, RecommendedModelDTO[]> = {
  claudecode: [
    { id: "opus", label: "Claude Opus (Latest)", tier: "flagship", recommended: true },
    { id: "sonnet", label: "Claude Sonnet (Latest)", tier: "balanced", recommended: true },
    { id: "claude-opus-4-6", label: "Claude Opus 4.6", tier: "flagship", recommended: false },
    { id: "claude-sonnet-4-6", label: "Claude Sonnet 4.6", tier: "balanced", recommended: false },
  ],
  antigravity: [
    { id: "gemini-4-neon-high", label: "Gemini Neon (High)", tier: "flagship", recommended: true },
    { id: "gemini-4-neon-xhigh", label: "Gemini Neon (XHigh)", tier: "flagship", recommended: false },
    { id: "gemini-4-neon-medium", label: "Gemini Neon (Medium)", tier: "balanced", recommended: false },
    { id: "gemini-4-hydrogen-high", label: "Gemini Hydrogen (High)", tier: "balanced", recommended: true },
    { id: "gemini-4-hydrogen-medium", label: "Gemini Hydrogen (Medium)", tier: "fast", recommended: false },
    { id: "gemini-4-hydrogen-low", label: "Gemini Hydrogen (Low)", tier: "fast", recommended: false },
  ],
  agy: [
    { id: "gemini-4-neon-high", label: "Gemini Neon (High)", tier: "flagship", recommended: true },
    { id: "gemini-4-neon-xhigh", label: "Gemini Neon (XHigh)", tier: "flagship", recommended: false },
    { id: "gemini-4-neon-medium", label: "Gemini Neon (Medium)", tier: "balanced", recommended: false },
    { id: "gemini-4-hydrogen-high", label: "Gemini Hydrogen (High)", tier: "balanced", recommended: true },
    { id: "gemini-4-hydrogen-medium", label: "Gemini Hydrogen (Medium)", tier: "fast", recommended: false },
    { id: "gemini-4-hydrogen-low", label: "Gemini Hydrogen (Low)", tier: "fast", recommended: false },
  ],
  claudeapi: [
    { id: "claude-opus-4-6", label: "Claude Opus 4.6", tier: "flagship", recommended: true },
    { id: "claude-sonnet-4-6", label: "Claude Sonnet 4.6", tier: "balanced", recommended: true },
    { id: "claude-haiku-4-5", label: "Claude Haiku 4.5", tier: "fast", recommended: false },
  ],
  ollama: [
    { id: "llama3.2:latest", label: "Llama 3.2 (Local)", tier: "local", recommended: true },
    { id: "qwen2.5:14b", label: "Qwen 2.5 14B (Local)", tier: "local", recommended: false },
    { id: "gemma3:latest", label: "Gemma 3 (Local)", tier: "local", recommended: false },
  ],
  openai: [
    { id: "gpt-4o", label: "GPT-4o", tier: "balanced", recommended: true },
    { id: "gpt-5", label: "GPT-5", tier: "flagship", recommended: true },
    { id: "gpt-4.1", label: "GPT-4.1", tier: "balanced", recommended: false },
    { id: "gpt-4.1-mini", label: "GPT-4.1 Mini", tier: "fast", recommended: false },
    { id: "o4-mini", label: "o4-mini", tier: "balanced", recommended: false },
  ],
  codex: [
    { id: "o4-mini", label: "o4-mini", tier: "balanced", recommended: true },
    { id: "gpt-5", label: "GPT-5", tier: "flagship", recommended: true },
    { id: "codex-mini-latest", label: "Codex Mini", tier: "fast", recommended: false },
  ],
  huggingface: [
    { id: "Qwen/Qwen2.5-72B-Instruct", label: "Qwen 2.5 72B Instruct", tier: "flagship", recommended: true },
    { id: "meta-llama/Llama-3.3-70B-Instruct", label: "Llama 3.3 70B Instruct", tier: "flagship", recommended: true },
    { id: "mistralai/Mistral-Small-24B-Instruct-2501", label: "Mistral Small 24B", tier: "balanced", recommended: false },
  ],
};

function privacyClassDescription(dc: DataClass): string {
  switch (dc) {
    case "shareable":
      return "현재 등급 shareable: 익명화 완료 상태입니다. 외부 LLM 실험, 팀 공유, 스킬/플러그인 패키징 및 배포가 모두 허용됩니다.";
    case "redacted":
      return "현재 등급 redacted: 민감 정보 자동 마스킹(redaction)을 거친 경우에만 외부 모델 실행과 백업이 허용됩니다.";
    default:
      return "현재 등급 local-only: 외부 네트워크 전송이 완전 차단됩니다. 로컬 편집·비교·Loopback Ollama(127.0.0.1)만 허용됩니다.";
  }
}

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

function formatCompactModelOption(m: RecommendedModelDTO): string {
  if (m.id === "opus") return "opus (Latest)";
  if (m.id === "sonnet") return "sonnet (Latest)";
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
  onToggleExplorer,
  onToggleInspector,
}) => {
  const [customModelMode, setCustomModelMode] = useState(false);
  const [themeMenuOpen, setThemeMenuOpen] = useState(false);
  const themePickerRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!themeMenuOpen) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setThemeMenuOpen(false);
      }
    };
    const handleMouseDown = (e: MouseEvent) => {
      if (
        themePickerRef.current &&
        e.target instanceof Node &&
        !themePickerRef.current.contains(e.target)
      ) {
        setThemeMenuOpen(false);
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    window.addEventListener("mousedown", handleMouseDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
      window.removeEventListener("mousedown", handleMouseDown);
    };
  }, [themeMenuOpen]);

  const builtinThemes = useMemo(
    () => themes.filter((t) => t.source === "builtin"),
    [themes],
  );
  const pluginThemes = useMemo(
    () => themes.filter((t) => t.source === "plugin"),
    [themes],
  );
  const activeTheme = useMemo(
    () => themes.find((t) => t.id === activeThemeId) ?? themes[0] ?? null,
    [themes, activeThemeId],
  );
  const activePreviewSwatches =
    activeTheme && activeTheme.previewSwatches.length > 0
      ? activeTheme.previewSwatches.slice(0, 3)
      : ["#F7F6F3", "#FFFFFF", "#141416"];

  const dc: DataClass = activeProject?.dataClass ?? "local-only";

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
    const models =
      activeRunnerOpt?.recommendedModels ??
      FALLBACK_RECOMMENDED_MODELS[selectedRunner] ??
      [];
    return models;
  }, [activeAgentProvider, activeRunnerOpt, selectedRunner]);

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
  const isAdvanced = uiMode === "advanced";
  const showCostMeter = isAdvanced || spentUsd > 0 || costCap > 0;

  const userProjects = useMemo(
    () => projects.filter((p) => !p.name.startsWith("tutorial:")),
    [projects],
  );
  const tutorialProjects = useMemo(
    () => projects.filter((p) => p.name.startsWith("tutorial:")),
    [projects],
  );

  return (
    <header className="topbar" role="banner">
      <div className="topbar-left">
        <BrandLockup size={20} />
        <span className="topbar-sep">/</span>
        <select
          aria-label="Active project"
          className="select-ghost topbar-project-select"
          value={activeProject?.id ?? ""}
          onChange={(e) => {
            if (e.target.value) onSelectProject(e.target.value);
          }}
        >
          {(!activeProject || projects.length === 0) && (
            <option value="">
              {userProjects.length === 0
                ? "No projects yet"
                : "Select project"}
            </option>
          )}
          {userProjects.map((proj) => (
            <option key={proj.id} value={proj.id}>
              {proj.name}
            </option>
          ))}
          {tutorialProjects.length > 0 && (
            <optgroup label="Tutorial Sandboxes">
              {tutorialProjects.map((proj) => (
                <option key={proj.id} value={proj.id}>
                  {proj.name}
                </option>
              ))}
            </optgroup>
          )}
        </select>

        <button
          type="button"
          className="btn btn-sm"
          onClick={onOpenCreateProject}
          title="Create a new prompt or skill project"
        >
          <span>+ New</span>
        </button>

        {activeProject && (
          <span className="privacy-chip-group">
            <span
              className="privacy-chip"
              data-class={dc}
              title={`Host-derived sensitivity class: ${dc}`}
            >
              <IconLock size={11} />
              <span>{dc}</span>
            </span>
            <HelpTip
              title="프로젝트 데이터 보안 등급"
              body="local-only: 외부 전송 완전 차단(로컬·Ollama만 허용) · redacted: 민감 정보 자동 마스킹 후 외부 실행/백업 허용 · shareable: 익명화 완료 상태(외부 실험·공유·배포 모두 허용)."
              impact={privacyClassDescription(dc)}
              align="left"
            />
          </span>
        )}

        {offlineMode && (
          <span
            className="offline-chip"
            data-testid="offline-keyless-chip"
            title="Zero external API keys configured or offline mode active; local editing, diff, timeline, search, and Loopback Ollama remain available (INF-14)."
          >
            <span className="dot dot-warn" />
            <span>Local / Keyless</span>
          </span>
        )}
      </div>

      <div className="topbar-center">
        <div
          className="mode-chip"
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
                onSelectRunner(
                  providerId,
                  defaultModel,
                  nextMode,
                  selectedEffort,
                );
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
                  onSelectRunner(
                    nextRunner,
                    nextModel,
                    selectedMode,
                    selectedEffort,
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
              onSelectRunner(
                selectedRunner,
                val,
                selectedMode,
                selectedEffort,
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
                onChange={(e) =>
                  onSelectRunner(
                    selectedRunner,
                    e.target.value,
                    selectedMode,
                    selectedEffort,
                  )
                }
                size={Math.max(10, Math.min(20, selectedModel.length + 1))}
              />
            </>
          )}

          <select
            aria-label="Harness isolation mode"
            className="select-ghost mono topbar-compact-select"
            value={selectedMode}
            onChange={(e) =>
              onSelectRunner(
                selectedRunner,
                selectedModel,
                e.target.value as RunnerHarnessMode,
                selectedEffort,
              )
            }
            title="F-06 dual execution mode: harness vs controlled"
          >
            <option value="harness">harness</option>
            <option value="controlled">controlled</option>
          </select>
          <HelpTip
            title="실행 모드 (harness / controlled)"
            body="harness: 실제 Claude Code / Antigravity 환경 그대로 스킬·플러그인을 실행해 실전 동작을 측정합니다. controlled: 하네스 기본 프롬프트를 제거(--bare)하고 내가 쓴 프롬프트 문장 자체의 순수 효과만 격리 측정합니다 (API 키 필요)."
            impact="실제 에이전트 동작 검증은 harness, 프롬프트 문장 자체의 순수 A/B 비교는 controlled를 사용하세요."
            align="center"
          />

          <select
            aria-label="Reasoning effort level"
            className="select-ghost mono topbar-compact-select"
            value={selectedEffort}
            onChange={(e) =>
              onSelectRunner(
                selectedRunner,
                selectedModel,
                selectedMode,
                e.target.value as EffortLevel,
              )
            }
            title="F-07 pinned effort level"
          >
            <option value="low">low</option>
            <option value="medium">medium</option>
            <option value="high">high</option>
          </select>
          <HelpTip
            title="추론 깊이 (Effort: low / medium / high)"
            body="모델의 내부 사고(Reasoning) 깊이를 고정합니다. low는 빠른 응답·낮은 비용, medium은 일상 균형, high는 복잡한 코드·분석에 적합합니다."
            impact="높은 effort는 응답 지연과 토큰 비용이 늘어나지만 복잡한 규칙 준수율이 올라갑니다. A/B 비교 시 동일하게 고정됩니다."
            align="center"
          />
        </div>

        <button
          type="button"
          className="btn btn-sm pill"
          data-testid="topbar-agents-btn"
          onClick={() => onOpenAgentCenter?.()}
          title={agentsButtonTitle}
        >
          <IconAgent size={13} />
          <span
            className={`dot ${activeAgentHealthy ? "dot-pass" : "dot-warn"}`}
          />
          <span>Agents</span>
        </button>
      </div>

      <div className="topbar-right">
        <span className="topbar-inline-group">
          <button
            type="button"
            className="guided-mode-pill"
            data-mode={uiMode}
            data-testid="topbar-ui-mode-toggle"
            aria-pressed={isAdvanced}
            onClick={() => onSetUIMode?.(isAdvanced ? "guided" : "advanced")}
            title={
              isAdvanced
                ? "현재 고급 모드 — 클릭하여 간편 모드로 전환"
                : "현재 간편 모드 — 클릭하여 고급 모드로 전환"
            }
          >
            <span>{isAdvanced ? "고급" : "간편"}</span>
          </button>
          <HelpTip
            title="간편 모드 / 고급 모드"
            body="간편 모드(Guided)는 복잡한 통계 검정·보안 고급 제어 옵션을 숨기고, 매일 쓰는 프롬프트 편집·AI 최적화·빠른 A/B 비교 도구만 깔끔하게 전면에 보여줍니다."
            impact="고급 모드(Advanced)로 전환하면 레이아웃 프리셋, 블라인드 평가, 상세 보안·통계 제어 패널이 모두 표시됩니다."
            align="right"
          />
        </span>

        {isAdvanced && (
          <select
            aria-label="Workspace layout preset"
            className="select-ghost type-micro topbar-layout-select"
            value={layoutPreset}
            onChange={(e) => onApplyLayoutPreset(e.target.value as LayoutPreset)}
            title="INF-13 Workspace Layout Presets"
          >
            <option value="default">Layout: Standard</option>
            <option value="focus_writing">Focus Writing</option>
            <option value="diff_analysis">Diff Analysis</option>
            <option value="timeline_fullscreen">Timeline Fullscreen</option>
          </select>
        )}

        {showCostMeter && (
          <span className="cost-meter" title="Session spend vs cost cap (N-05)">
            <strong>${spentUsd.toFixed(3)}</strong> / ${costCap.toFixed(2)}
          </span>
        )}

        <button
          type="button"
          className="icon-btn"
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
          onClick={onToggleInspector}
          aria-pressed={inspectorOpen}
          title="Toggle Right Inspector (⌘I)"
        >
          <span className="mono type-micro">⌘I</span>
        </button>

        <button
          type="button"
          className="icon-btn"
          onClick={onCycleTheme}
          title={`Theme: ${theme} (click to cycle Auto / Light / Dark)`}
          aria-label={`Theme mode: ${theme}`}
        >
          <IconTheme size={14} />
          <span className="mono type-micro">{theme}</span>
        </button>

        <div className="theme-picker-wrap" ref={themePickerRef}>
          <button
            type="button"
            className={`icon-btn theme-picker-btn${themeMenuOpen ? " active" : ""}`}
            aria-label="테마 선택 (Theme Picker)"
            aria-expanded={themeMenuOpen}
            aria-haspopup="menu"
            data-testid="topbar-theme-picker-btn"
            title={
              activeTheme
                ? `테마 선택 — 현재: ${activeTheme.name}`
                : "테마 선택 (Theme Picker)"
            }
            onClick={() => setThemeMenuOpen((prev) => !prev)}
          >
            <IconPalette size={14} />
            <ThemeSwatches
              swatches={activePreviewSwatches}
              size={9}
              label={
                activeTheme
                  ? `${activeTheme.name} 색상 팔레트`
                  : "현재 테마 색상 팔레트"
              }
            />
          </button>

          {themeMenuOpen && (
            <div
              className="theme-popover"
              role="menu"
              aria-label="워크벤치 테마 선택"
              data-testid="topbar-theme-popover"
            >
              <div className="theme-popover-section">
                <div className="theme-popover-section-title">
                  기본 테마 (Built-in Themes)
                </div>
                {builtinThemes.length > 0 ? (
                  builtinThemes.map((t) => {
                    const isSelected = t.id === activeThemeId;
                    return (
                      <button
                        key={t.id}
                        type="button"
                        role="menuitemradio"
                        aria-checked={isSelected}
                        className={`theme-popover-item${isSelected ? " active" : ""}`}
                        onClick={() => {
                          onSelectTheme?.(t.id);
                          setThemeMenuOpen(false);
                        }}
                      >
                        <span className="theme-popover-item-name">
                          <span>{t.name}</span>
                          {isSelected && (
                            <span
                              className="theme-popover-check"
                              aria-label="활성 테마"
                            >
                              ✓
                            </span>
                          )}
                        </span>
                        <ThemeSwatches
                          swatches={t.previewSwatches}
                          size={11}
                          label={`${t.name} 색상 스와치`}
                        />
                      </button>
                    );
                  })
                ) : (
                  <p className="theme-popover-hint type-micro muted">
                    기본 테마 목록을 불러오는 중입니다.
                  </p>
                )}
              </div>

              <div className="theme-popover-section">
                <div className="theme-popover-section-title">
                  설치된 테마 플러그인 (Installed Theme Plugins)
                </div>
                {pluginThemes.length > 0 ? (
                  pluginThemes.map((t) => {
                    const isSelected = t.id === activeThemeId;
                    return (
                      <button
                        key={t.id}
                        type="button"
                        role="menuitemradio"
                        aria-checked={isSelected}
                        className={`theme-popover-item${isSelected ? " active" : ""}`}
                        onClick={() => {
                          onSelectTheme?.(t.id);
                          setThemeMenuOpen(false);
                        }}
                      >
                        <span className="theme-popover-item-name">
                          <span>{t.name}</span>
                          {isSelected && (
                            <span
                              className="theme-popover-check"
                              aria-label="활성 테마"
                            >
                              ✓
                            </span>
                          )}
                        </span>
                        <ThemeSwatches
                          swatches={t.previewSwatches}
                          size={11}
                          label={`${t.name} 색상 스와치`}
                        />
                      </button>
                    );
                  })
                ) : (
                  <p className="theme-popover-hint type-micro muted">
                    플러그인 카탈로그에서 테마 추가 가능
                  </p>
                )}
              </div>

              <div className="theme-popover-footer">
                <button
                  type="button"
                  className="theme-popover-gallery-btn"
                  onClick={() => {
                    setThemeMenuOpen(false);
                    onOpenThemeGallery?.();
                  }}
                >
                  <span>외관 &amp; 테마 설정 열기 →</span>
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </header>
  );
};
