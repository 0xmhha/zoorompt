import React, { useEffect, useMemo, useState } from "react";
import { apiClient } from "../api/client";
import type { HistorySearchItemDTO } from "../api/schemas";
import type { LayoutPreset, NavDestination } from "../state/workspaceReducer";

export interface CommandPaletteProps {
  open: boolean;
  historyItems: HistorySearchItemDTO[];
  onClose: () => void;
  onNavigate: (nav: NavDestination) => void;
  onApplyLayoutPreset: (preset: LayoutPreset) => void;
  onOpenHistoryHit: (item: HistorySearchItemDTO) => void;
  onToggleRail: () => void;
  onToggleExplorer: () => void;
  onToggleInspector: () => void;
  onCycleTheme: () => void;
  onOpenBlindVote: () => void;
  onEmergencyStop: () => void;
}

interface PaletteAction {
  id: string;
  label: string;
  category: string;
  shortcut?: string;
  run: () => void;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  historyItems,
  onClose,
  onNavigate,
  onApplyLayoutPreset,
  onOpenHistoryHit,
  onToggleRail,
  onToggleExplorer,
  onToggleInspector,
  onCycleTheme,
  onOpenBlindVote,
  onEmergencyStop,
}) => {
  const [query, setQuery] = useState("");
  const [liveHistory, setLiveHistory] = useState<HistorySearchItemDTO[]>([]);
  const [searching, setSearching] = useState(false);

  // Live debounced F-24 server history search inside ⌘K Command Palette
  useEffect(() => {
    if (!open) return;
    const trimmed = query.trim();
    if (!trimmed) {
      setLiveHistory(historyItems.slice(0, 5));
      setSearching(false);
      return;
    }
    let cancelled = false;
    setSearching(true);
    const timer = setTimeout(() => {
      void apiClient
        .searchHistory({ q: trimmed, limit: 10 })
        .then((res) => {
          if (!cancelled) {
            setLiveHistory(res.items);
            setSearching(false);
          }
        })
        .catch(() => {
          if (!cancelled) {
            setLiveHistory([]);
            setSearching(false);
          }
        });
    }, 200);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [open, query, historyItems]);

  const actions = useMemo<PaletteAction[]>(
    () => [
      { id: "nav-editor", label: "Go to Editor", category: "Navigate", shortcut: "⌘1", run: () => onNavigate("editor") },
      { id: "nav-playground", label: "Go to Playground", category: "Navigate", shortcut: "⌘2", run: () => onNavigate("playground") },
      { id: "nav-timeline", label: "Go to Timeline & Synced Diff", category: "Navigate", shortcut: "⌘3", run: () => onNavigate("timeline") },
      { id: "nav-plugins", label: "Go to Plugins & Security Guard", category: "Navigate", shortcut: "⌘4", run: () => onNavigate("plugins") },
      { id: "nav-publish", label: "Go to Publish & Live Check", category: "Navigate", shortcut: "⌘5", run: () => onNavigate("publish") },
      { id: "nav-tutorials", label: "Go to Model-Tagged Tutorials", category: "Navigate", shortcut: "⌘6", run: () => onNavigate("tutorials") },
      { id: "nav-settings", label: "Go to Settings & Keychain Security", category: "Navigate", shortcut: "⌘,", run: () => onNavigate("settings") },
      { id: "preset-focus", label: "Layout Preset: Focus Writing (Editor Full Canvas)", category: "Preset", run: () => onApplyLayoutPreset("focus_writing") },
      { id: "preset-diff", label: "Layout Preset: Diff Analysis (Synced Diff + Inspector)", category: "Preset", run: () => onApplyLayoutPreset("diff_analysis") },
      { id: "preset-timeline", label: "Layout Preset: Timeline Fullscreen", category: "Preset", run: () => onApplyLayoutPreset("timeline_fullscreen") },
      { id: "preset-default", label: "Layout Preset: Standard 4-Zone Workbench", category: "Preset", run: () => onApplyLayoutPreset("default") },
      { id: "act-blind", label: "Open Blind Pairwise Vote Modal (F-13)", category: "Action", run: onOpenBlindVote },
      { id: "act-rail", label: "Toggle Left Navigation Rail", category: "Layout", shortcut: "⌘\\", run: onToggleRail },
      { id: "act-explorer", label: "Toggle Secondary Explorer", category: "Layout", shortcut: "⌘B", run: onToggleExplorer },
      { id: "act-inspector", label: "Toggle Right Inspector", category: "Layout", shortcut: "⌘I", run: onToggleInspector },
      { id: "act-theme", label: "Cycle Theme (Auto / Light / Dark)", category: "Appearance", run: onCycleTheme },
      { id: "act-stop", label: "Emergency Stop All Running Slots (INF-04)", category: "Safety", shortcut: "⌘.", run: onEmergencyStop },
    ],
    [
      onNavigate,
      onApplyLayoutPreset,
      onOpenBlindVote,
      onToggleRail,
      onToggleExplorer,
      onToggleInspector,
      onCycleTheme,
      onEmergencyStop,
    ],
  );

  if (!open) return null;

  const q = query.trim().toLowerCase();
  const matchedActions = q
    ? actions.filter(
        (a) =>
          a.label.toLowerCase().includes(q) ||
          a.category.toLowerCase().includes(q),
      )
    : actions;

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Command palette"
      onClick={onClose}
    >
      <div className="palette-panel" onClick={(e) => e.stopPropagation()}>
        <div className="stage-header">
          <input
            autoFocus
            type="text"
            className="input-control"
            placeholder="Type a command, layout preset, or sentence history query..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") onClose();
              if (e.key === "Enter" && matchedActions[0]) {
                matchedActions[0].run();
                onClose();
              }
            }}
          />
          <button type="button" className="btn btn-sm" onClick={onClose}>
            <span>Esc</span>
          </button>
        </div>

        <div className="stage-scroll stack-md">
          <div>
            <div className="explorer-section-head">
              <span>Commands &amp; Layout Presets (INF-13)</span>
              <span className="mono">{matchedActions.length}</span>
            </div>
            <div className="flat-list">
              {matchedActions.map((act) => (
                <button
                  key={act.id}
                  type="button"
                  className="flat-row"
                  onClick={() => {
                    act.run();
                    onClose();
                  }}
                >
                  <span>
                    <span className="muted type-micro">{act.category} · </span>
                    {act.label}
                  </span>
                  {act.shortcut && <kbd className="kbd">{act.shortcut}</kbd>}
                </button>
              ))}
            </div>
          </div>

          <div>
            <div className="explorer-section-head">
              <span>Sentence History (F-24 · Live Search)</span>
              <span className="mono">
                {searching ? "searching..." : liveHistory.length}
              </span>
            </div>
            {liveHistory.length === 0 ? (
              <p className="type-micro muted">
                {query.trim()
                  ? "No matching sentence history hits on server."
                  : "Type a word or sentence to search across past experiments."}
              </p>
            ) : (
              <div className="flat-list">
                {liveHistory.map((h, idx) => (
                  <button
                    key={`${h.experimentId ?? "na"}-${h.changeUnitSeq}-${h.file}-${idx}`}
                    type="button"
                    className="flat-row"
                    onClick={() => {
                      onOpenHistoryHit(h);
                      onClose();
                    }}
                  >
                    <span className="flat-row-label">
                      {h.bText ?? h.aText ?? h.file}
                    </span>
                    <span className="mono type-micro muted">
                      {h.verdict ?? h.kind}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
