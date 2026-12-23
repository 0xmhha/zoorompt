import React from "react";
import type { DataClass, ProjectDTO } from "../api/schemas";
import type { ThemeMode } from "../state/workspaceReducer";
import { BrandLockup } from "./BrandMark";
import { IconLock, IconSearch, IconTheme } from "./Icons";

export interface TopBarProps {
  projects: ProjectDTO[];
  activeProject: ProjectDTO | null;
  selectedRunner: string;
  selectedModel: string;
  spentUsd: number;
  costCap: number;
  theme: ThemeMode;
  offlineMode: boolean;
  explorerOpen: boolean;
  inspectorOpen: boolean;
  onSelectProject: (projectId: string) => void;
  onSelectRunner: (runner: string, model: string) => void;
  onOpenCommandPalette: () => void;
  onCycleTheme: () => void;
  onToggleExplorer: () => void;
  onToggleInspector: () => void;
}

const RUNNER_OPTIONS = [
  { id: "claudecode", model: "claude-sonnet-4-6", label: "claudecode · sonnet-4-6" },
  { id: "claudeapi", model: "claude-sonnet-4-6", label: "claudeapi · controlled" },
  { id: "ollama", model: "llama3.2:latest", label: "ollama · loopback local" },
];

function dataClassLabel(dc: DataClass): string {
  return dc;
}

export const TopBar: React.FC<TopBarProps> = ({
  projects,
  activeProject,
  selectedRunner,
  selectedModel,
  spentUsd,
  costCap,
  theme,
  offlineMode,
  explorerOpen,
  inspectorOpen,
  onSelectProject,
  onSelectRunner,
  onOpenCommandPalette,
  onCycleTheme,
  onToggleExplorer,
  onToggleInspector,
}) => {
  const dc: DataClass = activeProject?.dataClass ?? "local-only";

  return (
    <header className="topbar" role="banner">
      <div className="topbar-left">
        <BrandLockup size={22} />
        <span className="topbar-sep">/</span>
        <select
          aria-label="Active project"
          className="select-ghost"
          value={activeProject?.id ?? ""}
          onChange={(e) => onSelectProject(e.target.value)}
        >
          {projects.map((proj) => (
            <option key={proj.id} value={proj.id}>
              {proj.name}
            </option>
          ))}
        </select>
        <span
          className="privacy-chip"
          data-class={dc}
          title={`Host-derived sensitivity class: ${dc}`}
        >
          <IconLock size={11} />
          <span>{dataClassLabel(dc)}</span>
        </span>
        {offlineMode && (
          <span
            className="offline-chip"
            title="External API key missing or offline mode active; local editing, diff, timeline, search, and Ollama remain available (INF-14)."
          >
            <span className="dot dot-warn" />
            <span>Local / Keyless</span>
          </span>
        )}
      </div>

      <div className="topbar-center">
        <div className="mode-chip">
          <span className="dot dot-pass" />
          <label htmlFor="topbar-runner-select" className="sr-only">
            Runner and model
          </label>
          <select
            id="topbar-runner-select"
            className="select-ghost mono"
            value={`${selectedRunner}::${selectedModel}`}
            onChange={(e) => {
              const [r, m] = e.target.value.split("::");
              onSelectRunner(r, m);
            }}
          >
            {RUNNER_OPTIONS.map((opt) => (
              <option key={opt.id} value={`${opt.id}::${opt.model}`}>
                {opt.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      <div className="topbar-right">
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
