import React, { useState } from "react";
import type {
  CaseDTO,
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
  ScenarioDTO,
  VersionDTO,
} from "../api/schemas";

export interface HistorySearchQuery {
  q: string;
  kind?: string;
  model?: string;
  includeTutorials: boolean;
}

export interface SecondaryExplorerProps {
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

  const activeVersion =
    versions.find((v) => v.id === activeVersionId) ??
    versions[versions.length - 1];
  const files = activeVersion?.files ?? [];

  const submitSearch = (
    overrides?: Partial<HistorySearchQuery>,
  ) => {
    onSearchHistory({
      q: overrides?.q ?? searchQuery.trim(),
      kind: (overrides?.kind ?? kindFilter) || undefined,
      model: (overrides?.model ?? modelFilter).trim() || undefined,
      includeTutorials: overrides?.includeTutorials ?? includeTutorials,
    });
  };

  return (
    <aside className="explorer-pane" aria-label="Project explorer">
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
            <section className="explorer-section">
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
                      <span className="type-micro mono muted">{f.sizeBytes}B</span>
                    </button>
                  ))}
                </div>
              )}
            </section>

            {/* Immutable Version Lineage + Import + Compare Selector */}
            <section className="explorer-section">
              <div className="explorer-section-head">
                <span>Version Lineage ({versions.length})</span>
                {hasActiveProject && (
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

              {versions.length >= 2 && (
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
                          {ver.lineage[0]?.label || `v${idx + 1}`} ({ver.id.slice(0, 6)})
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
                          versions.length >= 2 && isBase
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

            {/* Cases & Scenarios */}
            <section className="explorer-section">
              <div className="explorer-section-head">
                <span>Cases &amp; Scenarios</span>
                <span className="mono">{cases.length + scenarios.length}</span>
              </div>
              {cases.length === 0 && scenarios.length === 0 ? (
                <p className="type-micro muted">
                  Add a test case or record a multi-turn scenario in Editor/Playground.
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

            {/* Experiments */}
            <section className="explorer-section">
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

            {/* Sentence & Change-Unit History Search (F-24) */}
            <section className="explorer-section">
              <div className="explorer-section-head">
                <span title="Sentence & Word Change History">
                  문장·단어 변경 이력
                </span>
                <span className="mono">{historyItems.length}</span>
              </div>
              <form
                className="stack-sm"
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
                  <input
                    type="text"
                    className="input-control select-compact mono"
                    aria-label="Filter by model"
                    placeholder="model filter"
                    value={modelFilter}
                    onChange={(e) => setModelFilter(e.target.value)}
                  />
                </div>
                <div className="row-between">
                  <label className="row-inline type-micro muted">
                    <input
                      type="checkbox"
                      checked={includeTutorials}
                      onChange={(e) => {
                        setIncludeTutorials(e.target.checked);
                        submitSearch({ includeTutorials: e.target.checked });
                      }}
                    />
                    <span>Include tutorials</span>
                  </label>
                  <button type="submit" className="btn btn-sm">
                    <span>{historySearching ? "..." : "Search"}</span>
                  </button>
                </div>
              </form>
              <div className="flat-list mt-6">
                {historyItems.length === 0 ? (
                  <p className="type-micro muted">No matching change units.</p>
                ) : (
                  historyItems.map((item, idx) => (
                    <button
                      key={`${item.experimentId ?? "na"}-${item.changeUnitSeq}-${item.file}-${idx}`}
                      type="button"
                      className="flat-row"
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
            </section>
          </>
        )}
      </div>
    </aside>
  );
};
