import React, { useState } from "react";
import type {
  CaseDTO,
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
  ScenarioDTO,
  VersionDTO,
} from "../api/schemas";
import type { NavDestination } from "../state/workspaceReducer";

export const HISTORY_PREVIEW_LIMIT = 6;

export interface ExplorerTabConfig {
  title: string;
  footerHint?: string;
  showFiles: boolean;
  showVersionLineage: boolean;
  showVersionImport: boolean;
  showCompareBase: boolean;
  showCompareBaseCompact: boolean;
  showCasesScenarios: boolean;
  showExperiments: boolean;
  showChangeHistory: boolean;
}

export function getExplorerConfig(nav: NavDestination): ExplorerTabConfig {
  switch (nav) {
    case "editor":
      return {
        title: "Editor · 파일 및 버전",
        footerHint: "편집 및 버전 관리 항목만 표시됩니다",
        showFiles: true,
        showVersionLineage: true,
        showVersionImport: true,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: false,
        showChangeHistory: false,
      };
    case "playground":
      return {
        title: "A/B Lab · 테스트 & 실험",
        showFiles: false,
        showVersionLineage: true,
        showVersionImport: false,
        showCompareBase: true,
        showCompareBaseCompact: false,
        showCasesScenarios: true,
        showExperiments: true,
        showChangeHistory: false,
      };
    case "timeline":
      return {
        title: "Timeline · 실험 & 변경 이력",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: true,
        showCasesScenarios: false,
        showExperiments: true,
        showChangeHistory: true,
      };
    case "playbook":
      return {
        title: "Playbook · 근거 실험 & 이력",
        footerHint: "Playbook 근거 빠른 탐색",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: true,
        showChangeHistory: true,
      };
    default:
      return {
        title: "",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: false,
        showChangeHistory: false,
      };
  }
}

export interface HistorySearchQuery {
  q: string;
  kind?: string;
  model?: string;
  includeTutorials: boolean;
}

export interface SecondaryExplorerProps {
  activeNav: NavDestination;
  hasActiveProject: boolean;
  loading?: boolean;
  versions: VersionDTO[];
  activeVersionId: string | null;
  compareVersionId: string | null;
  activeFilePath: string;
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  historyItems: HistorySearchItemDTO[];
  historySearching?: boolean;
  onClose?: () => void;
  onOpenImportVersion: () => void;
  onSelectVersion: (versionId: string) => void;
  onSelectCompareVersion: (versionId: string) => void;
  onSelectFile: (path: string) => void;
  onSelectCase: (c: CaseDTO) => void;
  onSelectScenario: (s: ScenarioDTO) => void;
  onSelectExperiment: (expId: string) => void;
  onOpenHistoryHit: (item: HistorySearchItemDTO) => void;
  onSearchHistory: (query: HistorySearchQuery) => void;
}

export const SecondaryExplorer: React.FC<SecondaryExplorerProps> = ({
  activeNav,
  hasActiveProject,
  loading = false,
  versions,
  activeVersionId,
  compareVersionId,
  activeFilePath,
  cases,
  scenarios,
  experiments,
  activeExperimentId,
  historyItems,
  historySearching = false,
  onClose,
  onOpenImportVersion,
  onSelectVersion,
  onSelectCompareVersion,
  onSelectFile,
  onSelectCase,
  onSelectScenario,
  onSelectExperiment,
  onOpenHistoryHit,
  onSearchHistory,
}) => {
  const [searchQuery, setSearchQuery] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [modelFilter, setModelFilter] = useState("");
  const [includeTutorials, setIncludeTutorials] = useState(false);
  const [historyExpanded, setHistoryExpanded] = useState(true);
  const [showAllHistory, setShowAllHistory] = useState(false);

  const config = getExplorerConfig(activeNav);

  const activeVersion =
    versions.find((v) => v.id === activeVersionId) ??
    versions[versions.length - 1];
  const activeVersionIndex = activeVersion
    ? versions.findIndex((v) => v.id === activeVersion.id)
    : -1;
  const activeVersionLabel = activeVersion
    ? activeVersion.lineage[0]?.label ||
      `v${activeVersionIndex >= 0 ? activeVersionIndex + 1 : versions.length}`
    : "v2";
  const files = activeVersion?.files ?? [];

  const visibleHistoryItems = showAllHistory
    ? historyItems
    : historyItems.slice(0, HISTORY_PREVIEW_LIMIT);

  const submitSearch = (overrides?: Partial<HistorySearchQuery>) => {
    onSearchHistory({
      q: overrides?.q ?? searchQuery.trim(),
      kind: (overrides?.kind ?? kindFilter) || undefined,
      model: (overrides?.model ?? modelFilter).trim() || undefined,
      includeTutorials: overrides?.includeTutorials ?? includeTutorials,
    });
  };

  return (
    <aside
      className="explorer-pane"
      aria-label="Project explorer"
      data-testid="secondary-explorer"
      data-explorer-nav={activeNav}
    >
      <div className="explorer-context-head">
        <span
          className="explorer-context-title"
          data-testid="explorer-context-title"
        >
          {config.title}
        </span>
        <div className="explorer-context-actions">
          <kbd className="explorer-kbd">⌘B</kbd>
          {onClose && (
            <button
              type="button"
              className="explorer-close-btn"
              data-testid="explorer-close-btn"
              aria-label="사이드바 접기"
              title="사이드바 접기 (⌘B)"
              onClick={onClose}
            >
              ×
            </button>
          )}
        </div>
      </div>

      <div className="explorer-scroll">
        {loading ? (
          <div className="explorer-section skeleton-stack" aria-busy="true">
            <div className="skeleton-bar skeleton-bar-short" />
            <div className="skeleton-bar" />
            <div className="skeleton-bar skeleton-bar-med" />
            <div className="skeleton-bar" />
          </div>
        ) : (
          <>
            {/* Prompt / Skill Files */}
            {config.showFiles && (
              <section
                className="explorer-section"
                data-testid="explorer-section-files"
              >
                <div className="explorer-section-head">
                  <span>Files</span>
                  <span className="mono">{files.length}</span>
                </div>
                {files.length === 0 ? (
                  <p className="type-micro muted">No files in active version.</p>
                ) : (
                  <div className="flat-list">
                    {files.map((f) => (
                      <button
                        key={f.path}
                        type="button"
                        className={`flat-row${activeFilePath === f.path ? " active" : ""}`}
                        onClick={() => onSelectFile(f.path)}
                      >
                        <span className="flat-row-label mono">{f.path}</span>
                        <span className="type-micro mono muted">
                          {f.sizeBytes}B
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </section>
            )}

            {/* Immutable Version Lineage + Import + Compare Selector */}
            {config.showVersionLineage && (
              <section
                className="explorer-section"
                data-testid="explorer-section-lineage"
              >
                <div className="explorer-section-head">
                  <span>Version Lineage ({versions.length})</span>
                  {config.showVersionImport && hasActiveProject && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={onOpenImportVersion}
                      title="Import prompt file or skill folder (F-01, F-37)"
                    >
                      <span>+ Import</span>
                    </button>
                  )}
                </div>

                {config.showCompareBase && versions.length >= 2 && (
                  <div className="stack-sm mb-6">
                    <label className="type-micro muted">
                      Compare Base (v1):
                      <select
                        aria-label="Compare baseline version"
                        className="select-control select-compact mono"
                        value={compareVersionId ?? ""}
                        onChange={(e) => {
                          if (e.target.value) {
                            onSelectCompareVersion(e.target.value);
                          }
                        }}
                      >
                        {versions.map((ver, idx) => (
                          <option key={ver.id} value={ver.id}>
                            {ver.lineage[0]?.label || `v${idx + 1}`} (
                            {ver.id.slice(0, 6)})
                          </option>
                        ))}
                      </select>
                    </label>
                  </div>
                )}

                {versions.length === 0 ? (
                  <p className="type-micro muted">
                    No versions yet. Import a file/skill or save from the Editor.
                  </p>
                ) : (
                  <div className="flat-list">
                    {versions.map((ver, idx) => {
                      const label = ver.lineage[0]?.label || `v${idx + 1}`;
                      const origin = ver.lineage[0]?.originKind || "edit";
                      const isBase = compareVersionId === ver.id;
                      const isHead = activeVersionId === ver.id;
                      const versionTag = `v${idx + 1}`;
                      return (
                        <button
                          key={ver.id}
                          type="button"
                          className={`flat-row${isHead ? " active" : ""}`}
                          onClick={() => onSelectVersion(ver.id)}
                          title={
                            config.showCompareBase &&
                            versions.length >= 2 &&
                            isBase
                              ? `${label} (Compare Base)`
                              : label
                          }
                        >
                          <span className="flat-row-label">
                            {idx > 0 ? "↳ " : ""}
                            {label}
                          </span>
                          <span className="type-micro mono muted">
                            {versionTag}·{origin}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                )}
              </section>
            )}

            {/* Compact Compare Base (Timeline) */}
            {config.showCompareBaseCompact && (
              <section
                className="explorer-section"
                data-testid="explorer-section-compare-compact"
              >
                <div className="explorer-section-head">
                  <span>COMPARE BASE (v1 → v2)</span>
                </div>
                {versions.length >= 2 ? (
                  <div className="explorer-compare-compact">
                    <select
                      aria-label="Compare baseline version"
                      className="select-control select-compact mono"
                      value={compareVersionId ?? versions[0]?.id ?? ""}
                      onChange={(e) => {
                        if (e.target.value) {
                          onSelectCompareVersion(e.target.value);
                        }
                      }}
                    >
                      {versions.map((ver, idx) => (
                        <option key={ver.id} value={ver.id}>
                          {ver.lineage[0]?.label || `v${idx + 1}`} (
                          {ver.id.slice(0, 6)})
                        </option>
                      ))}
                    </select>
                    <span
                      className="explorer-compare-arrow"
                      aria-hidden="true"
                    >
                      →
                    </span>
                    <span className="explorer-compare-target mono">
                      {activeVersionLabel}
                    </span>
                  </div>
                ) : (
                  <p className="type-micro muted">
                    비교할 버전이 2개 이상 필요합니다.
                  </p>
                )}
              </section>
            )}

            {/* Cases & Scenarios */}
            {config.showCasesScenarios && (
              <section
                className="explorer-section"
                data-testid="explorer-section-cases"
              >
                <div className="explorer-section-head">
                  <span>Cases &amp; Scenarios</span>
                  <span className="mono">{cases.length + scenarios.length}</span>
                </div>
                {cases.length === 0 && scenarios.length === 0 ? (
                  <p className="type-micro muted">
                    Add a test case or record a multi-turn scenario in
                    Editor/Playground.
                  </p>
                ) : (
                  <div className="flat-list">
                    {cases.map((c) => (
                      <button
                        key={c.id}
                        type="button"
                        className="flat-row"
                        title="Click to load case into Playground"
                        onClick={() => onSelectCase(c)}
                      >
                        <span className="flat-row-label">{c.name}</span>
                        <span className="type-micro mono muted">case</span>
                      </button>
                    ))}
                    {scenarios.map((s) => (
                      <button
                        key={s.id}
                        type="button"
                        className="flat-row"
                        title="Click to load multi-turn scenario into Playground"
                        onClick={() => onSelectScenario(s)}
                      >
                        <span className="flat-row-label">{s.name}</span>
                        <span className="type-micro mono muted">
                          {s.turns.length}T
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </section>
            )}

            {/* Experiments */}
            {config.showExperiments && (
              <section
                className="explorer-section"
                data-testid="explorer-section-experiments"
              >
                <div className="explorer-section-head">
                  <span>Experiments</span>
                  <span className="mono">{experiments.length}</span>
                </div>
                {experiments.length === 0 ? (
                  <p className="type-micro muted">No experiments created yet.</p>
                ) : (
                  <div className="flat-list">
                    {experiments.map((exp) => {
                      const topVerdict = exp.verdicts[0]?.result ?? exp.status;
                      return (
                        <button
                          key={exp.id}
                          type="button"
                          className={`flat-row${activeExperimentId === exp.id ? " active" : ""}`}
                          onClick={() => onSelectExperiment(exp.id)}
                        >
                          <span className="flat-row-label">{exp.name}</span>
                          <span className="type-micro mono">{topVerdict}</span>
                        </button>
                      );
                    })}
                  </div>
                )}
              </section>
            )}

            {/* Sentence & Change-Unit History Search (F-24) */}
            {config.showChangeHistory && (
              <section
                className="explorer-section"
                data-testid="explorer-section-history"
              >
                <button
                  type="button"
                  className="explorer-section-toggle"
                  data-testid="explorer-history-toggle"
                  aria-expanded={historyExpanded}
                  title="Sentence & Word Change History"
                  onClick={() => setHistoryExpanded((prev) => !prev)}
                >
                  <span className="explorer-toggle-label">
                    <span aria-hidden="true">
                      {historyExpanded ? "▾" : "▸"}
                    </span>{" "}
                    <span>문장·단어 변경 이력</span>
                  </span>
                  <span className="mono">{historyItems.length}</span>
                </button>

                {historyExpanded && (
                  <>
                    <form
                      className="stack-sm explorer-history-form"
                      onSubmit={(e) => {
                        e.preventDefault();
                        submitSearch();
                      }}
                    >
                      <input
                        type="search"
                        className="input-control"
                        placeholder="Search sentence or word..."
                        aria-label="Sentence history search"
                        value={searchQuery}
                        onChange={(e) => setSearchQuery(e.target.value)}
                      />
                      <div className="row-inline">
                        <select
                          aria-label="Filter change kind"
                          className="select-control select-compact mono"
                          value={kindFilter}
                          onChange={(e) => {
                            setKindFilter(e.target.value);
                            submitSearch({ kind: e.target.value });
                          }}
                        >
                          <option value="">kind: all</option>
                          <option value="add">add</option>
                          <option value="remove">remove</option>
                          <option value="modify">modify</option>
                          <option value="reorder">reorder</option>
                          <option value="format">format</option>
                        </select>
                        <button type="submit" className="btn btn-sm">
                          <span>{historySearching ? "..." : "Search"}</span>
                        </button>
                      </div>
                      <div className="row-between explorer-history-subfilters">
                        <input
                          type="text"
                          className="input-control select-compact mono"
                          aria-label="Filter by model"
                          placeholder="model filter"
                          value={modelFilter}
                          onChange={(e) => setModelFilter(e.target.value)}
                        />
                        <label className="row-inline type-micro muted">
                          <input
                            type="checkbox"
                            checked={includeTutorials}
                            onChange={(e) => {
                              setIncludeTutorials(e.target.checked);
                              submitSearch({
                                includeTutorials: e.target.checked,
                              });
                            }}
                          />
                          <span>Include tutorials</span>
                        </label>
                      </div>
                    </form>

                    <div
                      className="flat-list mt-6"
                      data-testid="explorer-history-list"
                    >
                      {historyItems.length === 0 ? (
                        <p className="type-micro muted">
                          No matching change units.
                        </p>
                      ) : (
                        visibleHistoryItems.map((item, idx) => (
                          <button
                            key={`${item.experimentId ?? "na"}-${item.changeUnitSeq}-${item.file}-${idx}`}
                            type="button"
                            className="flat-row"
                            data-testid="explorer-history-row"
                            onClick={() => onOpenHistoryHit(item)}
                          >
                            <span className="flat-row-label">
                              {item.bText ?? item.aText ?? item.file}
                            </span>
                            <span className="type-micro mono muted">
                              {item.verdict ?? item.kind}
                            </span>
                          </button>
                        ))
                      )}
                    </div>

                    {historyItems.length > HISTORY_PREVIEW_LIMIT && (
                      <button
                        type="button"
                        className="explorer-more-btn"
                        data-testid="explorer-history-more-btn"
                        onClick={() => setShowAllHistory((prev) => !prev)}
                      >
                        {showAllHistory
                          ? "간략히 보기"
                          : `더 보기 (${historyItems.length - HISTORY_PREVIEW_LIMIT}건)`}
                      </button>
                    )}
                  </>
                )}
              </section>
            )}
          </>
        )}
      </div>

      {config.footerHint && (
        <div className="explorer-footer-hint" data-testid="explorer-footer-hint">
          {config.footerHint}
        </div>
      )}
    </aside>
  );
};
