import React, { useState } from "react";
import type {
  CaseDTO,
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
  ScenarioDTO,
  VersionDTO,
} from "../api/schemas";

export interface SecondaryExplorerProps {
  versions: VersionDTO[];
  activeVersionId: string | null;
  activeFilePath: string;
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  historyItems: HistorySearchItemDTO[];
  onSelectVersion: (versionId: string) => void;
  onSelectFile: (path: string) => void;
  onSelectExperiment: (expId: string) => void;
  onJumpToTimeline: () => void;
  onSearchHistory: (query: string) => void;
}

export const SecondaryExplorer: React.FC<SecondaryExplorerProps> = ({
  versions,
  activeVersionId,
  activeFilePath,
  cases,
  scenarios,
  experiments,
  activeExperimentId,
  historyItems,
  onSelectVersion,
  onSelectFile,
  onSelectExperiment,
  onJumpToTimeline,
  onSearchHistory,
}) => {
  const [searchQuery, setSearchQuery] = useState("");
  const activeVersion =
    versions.find((v) => v.id === activeVersionId) ?? versions[versions.length - 1];
  const files = activeVersion?.files ?? [];

  const filteredHistory = searchQuery.trim()
    ? historyItems.filter((item) => {
        const q = searchQuery.trim().toLowerCase();
        return (
          (item.aText ?? "").toLowerCase().includes(q) ||
          (item.bText ?? "").toLowerCase().includes(q) ||
          item.file.toLowerCase().includes(q)
        );
      })
    : historyItems;

  return (
    <aside className="explorer-pane" aria-label="Project explorer">
      <div className="explorer-scroll">
        {/* Prompt / Skill Files */}
        <section className="explorer-section">
          <div className="explorer-section-head">
            <span>Files</span>
            <span className="mono">{files.length}</span>
          </div>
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
        </section>

        {/* Immutable Version Lineage */}
        <section className="explorer-section">
          <div className="explorer-section-head">
            <span>Version Lineage</span>
            <span className="mono">{versions.length}</span>
          </div>
          <div className="flat-list">
            {versions.map((ver, idx) => {
              const label = ver.lineage[0]?.label || `v${idx + 1}`;
              const origin = ver.lineage[0]?.originKind || "edit";
              return (
                <button
                  key={ver.id}
                  type="button"
                  className={`flat-row${activeVersionId === ver.id ? " active" : ""}`}
                  onClick={() => onSelectVersion(ver.id)}
                >
                  <span className="flat-row-label">
                    {idx > 0 ? "↳ " : ""}
                    {label}
                  </span>
                  <span className="type-micro mono muted">
                    {origin} · {ver.id.slice(0, 6)}
                  </span>
                </button>
              );
            })}
          </div>
        </section>

        {/* Cases & Scenarios */}
        <section className="explorer-section">
          <div className="explorer-section-head">
            <span>Cases &amp; Scenarios</span>
            <span className="mono">{cases.length + scenarios.length}</span>
          </div>
          <div className="flat-list">
            {cases.map((c) => (
              <div key={c.id} className="flat-row">
                <span className="flat-row-label">{c.name}</span>
                <span className="type-micro mono muted">case</span>
              </div>
            ))}
            {scenarios.map((s) => (
              <div key={s.id} className="flat-row">
                <span className="flat-row-label">{s.name}</span>
                <span className="type-micro mono muted">{s.turns.length}T</span>
              </div>
            ))}
          </div>
        </section>

        {/* Experiments */}
        <section className="explorer-section">
          <div className="explorer-section-head">
            <span>Experiments</span>
            <span className="mono">{experiments.length}</span>
          </div>
          <div className="flat-list">
            {experiments.map((exp) => {
              const topVerdict = exp.verdicts[0]?.result ?? exp.status;
              return (
                <button
                  key={exp.id}
                  type="button"
                  className={`flat-row${activeExperimentId === exp.id ? " active" : ""}`}
                  onClick={() => {
                    onSelectExperiment(exp.id);
                    onJumpToTimeline();
                  }}
                >
                  <span className="flat-row-label">{exp.name}</span>
                  <span className="type-micro mono">{topVerdict}</span>
                </button>
              );
            })}
          </div>
        </section>

        {/* Sentence & Change-Unit History Search (F-24) */}
        <section className="explorer-section">
          <div className="explorer-section-head">
            <span>Sentence History (F-24)</span>
          </div>
          <form
            className="stack-sm"
            onSubmit={(e) => {
              e.preventDefault();
              onSearchHistory(searchQuery);
            }}
          >
            <input
              type="search"
              className="input-control"
              placeholder="Search sentence or rule..."
              aria-label="Sentence history search"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
            />
          </form>
          <div className="flat-list mt-6">
            {filteredHistory.map((item) => (
              <button
                key={`${item.changeUnitSeq}-${item.file}`}
                type="button"
                className="flat-row"
                onClick={onJumpToTimeline}
              >
                <span className="flat-row-label">
                  {item.bText ?? item.aText ?? item.file}
                </span>
                <span className="type-micro mono muted">
                  {item.verdict ?? item.kind}
                </span>
              </button>
            ))}
          </div>
        </section>
      </div>
    </aside>
  );
};
