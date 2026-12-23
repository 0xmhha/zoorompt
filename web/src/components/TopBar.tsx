import React from "react";
import type { DataClass, ProjectDTO, RunnerInfoDTO } from "../api/schemas";
import type {
  EffortLevel,
  LayoutPreset,
  RunnerHarnessMode,
  ThemeMode,
} from "../state/workspaceReducer";
import { BrandLockup } from "./BrandMark";
import { IconLock, IconSearch, IconTheme } from "./Icons";

export interface TopBarProps {
  projects: ProjectDTO[];
  activeProject: ProjectDTO | null;
  runners: RunnerInfoDTO[];
  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  layoutPreset: LayoutPreset;
  spentUsd: number;
  costCap: number;
  theme: ThemeMode;
  offlineMode: boolean;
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
  onApplyLayoutPreset: (preset: LayoutPreset) => void;
  onOpenCommandPalette: () => void;
  onCycleTheme: () => void;
  onToggleExplorer: () => void;
  onToggleInspector: () => void;
}

export function defaultModelForRunner(runnerId: string): string {
  switch (runnerId) {
    case "claudecode":
    case "claudeapi":
      return "claude-sonnet-4-6";
    case "openai":
      return "gpt-4o";
    case "codex":
      return "o4-mini";
    case "antigravity":
    case "agy":
      return "gemini-2.5-pro";
    case "ollama":
      return "llama3.2:latest";
    default:
      return "claude-sonnet-4-6";
  }
}

export const TopBar: React.FC<TopBarProps> = ({
  projects,
  activeProject,
  runners,
  selectedRunner,
  selectedModel,
  selectedMode,
  selectedEffort,
  layoutPreset,
  spentUsd,
  costCap,
  theme,
  offlineMode,
  explorerOpen,
  inspectorOpen,
  onSelectProject,
  onOpenCreateProject,
  onSelectRunner,
  onApplyLayoutPreset,
  onOpenCommandPalette,
  onCycleTheme,
  onToggleExplorer,
  onToggleInspector,
}) => {
  const dc: DataClass = activeProject?.dataClass ?? "local-only";
  const runnerList =
    runners.length > 0
      ? runners
      : [
          {
            id: selectedRunner,
            name: selectedRunner,
            available: false,
            version: "",
            authModes: [],
            loopbackOnly: selectedRunner === "ollama",
          },
        ];
  const activeRunnerObj = runnerList.find((r) => r.id === selectedRunner);

  return (
    <header className="topbar" role="banner">
      <div className="topbar-left">
        <BrandLockup size={22} />
        <span className="topbar-sep">/</span>
        <select
          aria-label="Active project"
          className="select-ghost"
          value={activeProject?.id ?? ""}
          onChange={(e) => {
            if (e.target.value) onSelectProject(e.target.value);
          }}
        >
          {projects.length === 0 ? (
            <option value="">No projects yet</option>
          ) : (
            projects.map((proj) => (
              <option key={proj.id} value={proj.id}>
                {proj.name}
              </option>
            ))
          )}
        </select>

        <button
          type="button"
          className="btn btn-sm"
          onClick={onOpenCreateProject}
          title="Create a new prompt or skill project"
        >
          <span>+ New Project</span>
        </button>

        {activeProject && (
          <span
            className="privacy-chip"
            data-class={dc}
            title={`Host-derived sensitivity class: ${dc}`}
          >
            <IconLock size={11} />
            <span>{dc}</span>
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
        <div className="mode-chip">
          <span
            className={`dot ${
              activeRunnerObj?.available ? "dot-pass" : "dot-warn"
            }`}
          />
          <label htmlFor="topbar-runner-select" className="sr-only">
            Runner
          </label>
          <select
            id="topbar-runner-select"
            className="select-ghost mono"
            value={selectedRunner}
            onChange={(e) => {
              const nextRunner = e.target.value;
              onSelectRunner(
                nextRunner,
                defaultModelForRunner(nextRunner),
                selectedMode,
                selectedEffort,
              );
            }}
          >
            {runnerList.map((r) => (
              <option key={r.id} value={r.id}>
                {r.id}
                {r.loopbackOnly ? " (loopback)" : ""}
                {r.available ? "" : " [unavailable]"}
              </option>
            ))}
          </select>

          <label htmlFor="topbar-model-input" className="sr-only">
            Model identifier
          </label>
          <input
            id="topbar-model-input"
            type="text"
            className="select-ghost mono"
            aria-label="Model name"
            value={selectedModel}
            onChange={(e) =>
              onSelectRunner(
                selectedRunner,
                e.target.value,
                selectedMode,
                selectedEffort,
              )
            }
            size={Math.max(12, Math.min(24, selectedModel.length + 1))}
          />

          <select
            aria-label="Harness isolation mode"
            className="select-ghost mono"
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

          <select
            aria-label="Reasoning effort level"
            className="select-ghost mono"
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
        </div>
      </div>

      <div className="topbar-right">
        <select
          aria-label="Workspace layout preset"
          className="select-ghost type-micro"
          value={layoutPreset}
          onChange={(e) => onApplyLayoutPreset(e.target.value as LayoutPreset)}
          title="INF-13 Workspace Layout Presets"
        >
          <option value="default">Layout: Standard</option>
          <option value="focus_writing">Focus Writing</option>
          <option value="diff_analysis">Diff Analysis</option>
          <option value="timeline_fullscreen">Timeline Fullscreen</option>
        </select>

        <span className="cost-meter" title="Session spend vs cost cap (N-05)">
          <strong>${spentUsd.toFixed(3)}</strong> / ${costCap.toFixed(2)}
        </span>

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
          onClick={onToggleExplorer}
          aria-pressed={explorerOpen}
          title="Toggle Secondary Explorer (⌘B)"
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
      </div>
    </header>
  );
};
