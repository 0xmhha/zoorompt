import React, { useEffect, useMemo, useRef, useState } from "react";
import { MergeView } from "@codemirror/merge";
import { EditorState } from "@codemirror/state";
import { EditorView, lineNumbers } from "@codemirror/view";
import { markdown } from "@codemirror/lang-markdown";
import {
  defaultHighlightStyle,
  syntaxHighlighting,
} from "@codemirror/language";
import type {
  ChangeUnitDTO,
  DataClass,
  DivergenceReportDTO,
  ExperimentDetailDTO,
  RunDetailDTO,
  RunTimelineDTO,
  SyncedDiffBundleDTO,
  TraceStepDTO,
} from "../api/schemas";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";

export type DiffNoiseFilter =
  | "all"
  | "substantive"
  | "word_sentence"
  | "structure"
  | "hide_format";

export interface SyncedDiffTimelineViewProps {
  projectDataClass: DataClass;
  effectiveDataClass?: DataClass;
  activeExperimentId: string | null;
  experimentDetail: ExperimentDetailDTO | null;
  bundle: SyncedDiffBundleDTO | null;
  timeline: RunTimelineDTO | null;
  divergence: DivergenceReportDTO | null;
  activeRunDetail: RunDetailDTO | null;
  activeRunId: string | null;
  loading?: boolean;
  error?: string | null;
  selectedChangeUnitSeq: number | null;
  selectedStep: TraceStepDTO | null;
  onSelectChangeUnit: (seq: number | null) => void;
  onSelectStep: (step: TraceStepDTO) => void;
  onSelectRun: (runId: string) => void;
  onOpenBlindVote: () => void;
  onExportExperiment: (format: "csv" | "json" | "html") => Promise<void>;
  onRetry?: () => void;
}

function detentGlyph(kind: ChangeUnitDTO["kind"]): string {
  switch (kind) {
    case "add":
      return "+";
    case "remove":
      return "-";
    case "modify":
      return "~";
    case "reorder":
      return "⇅";
    case "format":
      return "·";
  }
}

/**
 * INF-10 Distinct Change-Unit Noise Filters:
 * - all: every change unit including whitespace/format
 * - substantive: semantic content edits only (add | remove | modify; hides format & pure reorder)
 * - word_sentence: word/sentence-scoped edits (non-format)
 * - structure: section/block structure & reorder units
 * - hide_format: hides formatting-only noise while keeping reorders
 */
export function filterChangeUnits(
  units: ChangeUnitDTO[],
  filter: DiffNoiseFilter,
): ChangeUnitDTO[] {
  switch (filter) {
    case "all":
      return units;
    case "substantive":
      return units.filter(
        (u) => u.kind === "add" || u.kind === "remove" || u.kind === "modify",
      );
    case "word_sentence":
      return units.filter(
        (u) =>
          (u.scope === "word" || u.scope === "sentence") && u.kind !== "format",
      );
    case "structure":
      return units.filter((u) => u.scope === "structure");
    case "hide_format":
      return units.filter((u) => u.kind !== "format");
  }
}

export const SyncedDiffTimelineView: React.FC<SyncedDiffTimelineViewProps> = ({
  projectDataClass,
  effectiveDataClass,
  activeExperimentId,
  experimentDetail,
  bundle,
  timeline,
  divergence,
  activeRunDetail,
  activeRunId,
  loading = false,
  error = null,
  selectedChangeUnitSeq,
  selectedStep,
  onSelectChangeUnit,
  onSelectStep,
  onSelectRun,
  onOpenBlindVote,
  onExportExperiment,
  onRetry,
}) => {
  const [noiseFilter, setNoiseFilter] = useState<DiffNoiseFilter>("substantive");
  const [selectedDiffFile, setSelectedDiffFile] = useState<string>("");
  const [bottomTab, setBottomTab] = useState<
    "timeline" | "verdicts" | "runs" | "output" | "context"
  >("timeline");
  const [exportBusy, setExportBusy] = useState<string | null>(null);
  const mergeContainerRef = useRef<HTMLDivElement | null>(null);
  const mergeViewRef = useRef<MergeView | null>(null);

  const fileDiffs = bundle?.fileDiffs ?? [];
  const primaryFileDiff =
    fileDiffs.find((f) => f.path === selectedDiffFile) ?? fileDiffs[0];
  const aContent = primaryFileDiff?.aContent ?? "";
  const bContent = primaryFileDiff?.bContent ?? "";

  useEffect(() => {
    if (fileDiffs.length > 0 && !fileDiffs.some((f) => f.path === selectedDiffFile)) {
      setSelectedDiffFile(fileDiffs[0].path);
    }
  }, [fileDiffs, selectedDiffFile]);

  // Mount real CodeMirror 6 MergeView (@codemirror/merge) WITH strict CSP style nonce (N-03)
  useEffect(() => {
    const container = mergeContainerRef.current;
    if (!container) return;

    const commonExtensions = [
      ...getCodeMirrorCSPExtensions(),
      lineNumbers(),
      markdown(),
      syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
      EditorView.editable.of(false),
      EditorState.readOnly.of(true),
      EditorView.lineWrapping,
    ];

    const mv = new MergeView({
      parent: container,
      a: {
        doc: aContent,
        extensions: commonExtensions,
      },
      b: {
        doc: bContent,
        extensions: commonExtensions,
      },
      highlightChanges: true,
      gutter: true,
    });
    mergeViewRef.current = mv;

    return () => {
      mv.destroy();
      mergeViewRef.current = null;
    };
  }, [aContent, bContent, primaryFileDiff?.path]);

  const visibleUnits = useMemo(
    () => filterChangeUnits(bundle?.changeUnits ?? [], noiseFilter),
    [bundle?.changeUnits, noiseFilter],
  );

  const firstDivergenceStep =
    divergence?.firstDivergenceStep ?? bundle?.firstDivergenceStep ?? 0;

  // Dynamic causal change-unit jump (ZERO hardcoded #3!)
  const causalUnitSeq = useMemo(() => {
    if (divergence?.linkedChangeUnitSeqs && divergence.linkedChangeUnitSeqs.length > 0) {
      return divergence.linkedChangeUnitSeqs[0];
    }
    const units = bundle?.changeUnits ?? [];
    const substantive = units.find(
      (u) => u.kind === "modify" || u.kind === "add" || u.kind === "remove",
    );
    return substantive?.seq ?? units[0]?.seq ?? null;
  }, [divergence?.linkedChangeUnitSeqs, bundle?.changeUnits]);

  const resolvedDataClass: DataClass =
    effectiveDataClass ??
    experimentDetail?.effectiveClass ??
    projectDataClass;
  const htmlExportAllowed = resolvedDataClass === "shareable";

  const verdicts =
    experimentDetail?.verdicts ?? bundle?.verdictDelta?.verdicts ?? [];
  const confoundWarnings = useMemo(() => {
    const set = new Set<string>([
      ...(experimentDetail?.confoundWarnings ?? []),
      ...(bundle?.verdictDelta?.confoundWarnings ?? []),
    ]);
    return Array.from(set);
  }, [experimentDetail?.confoundWarnings, bundle?.verdictDelta?.confoundWarnings]);

  const envFailuresTotal =
    experimentDetail?.envFailures ??
    verdicts.reduce((acc, v) => acc + v.envFailures, 0);

  const handleTriggerExport = async (format: "csv" | "json" | "html") => {
    if (!activeExperimentId) return;
    setExportBusy(format);
    try {
      await onExportExperiment(format);
    } finally {
      setExportBusy(null);
    }
  };

  if (loading) {
    return (
      <div className="main-stage" data-testid="synced-diff-loading">
        <div className="stage-scroll skeleton-stack" aria-busy="true">
          <div className="skeleton-bar skeleton-bar-short" />
          <div className="skeleton-bar" />
          <div className="skeleton-bar skeleton-bar-med" />
          <div className="skeleton-bar" />
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="main-stage">
        <div className="stage-scroll">
          <div className="banner-notice fail row-between">
            <span>{error}</span>
            {onRetry && (
              <button type="button" className="btn btn-sm" onClick={onRetry}>
                <span>Retry</span>
              </button>
            )}
          </div>
        </div>
      </div>
    );
  }

  if (!bundle) {
    return (
      <div className="main-stage" data-testid="synced-diff-empty">
        <div className="stage-scroll">
          <div className="empty-state-box">
            <h2 className="type-heading">Synced Diff &amp; Decision Timeline</h2>
            <p className="prose">
              Create at least two immutable prompt versions (or select two versions
              in the Explorer) to view a synchronized CodeMirror 6 MergeView diff,
              3-pass EN/KR Change-Unit Spine, and dual-lane Arm A vs Arm B visual
              decision timeline.
            </p>
          </div>
        </div>
      </div>
    );
  }

  const topVerdict = verdicts[0];

  return (
    <div className="main-stage" data-testid="synced-diff-timeline-view">
      {/* Header with Verdict Rollup, Real Server Export & Blind Vote */}
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            Synced v1 ↔ v2 Diff &amp; Decision Timeline
          </h2>
          {topVerdict && (
            <span className="row-inline mono type-micro">
              <span
                className={`dot ${
                  topVerdict.adoptionAllowed ? "dot-pass" : "dot-warn"
                }`}
              />
              <strong>{topVerdict.result}</strong>
              <span className="muted">
                A:{topVerdict.kA}/{topVerdict.nA} vs B:{topVerdict.kB}/
                {topVerdict.nB} · p={topVerdict.fisherP.toFixed(3)}
              </span>
            </span>
          )}
          {envFailuresTotal > 0 && (
            <span
              className="badge-mono warn"
              title="F-12: Environment failures are strictly separated from prompt failure rates"
            >
              env_failed: {envFailuresTotal}
            </span>
          )}
        </div>

        <div className="stage-header-group">
          <button
            type="button"
            className="btn btn-sm"
            disabled={!activeExperimentId || exportBusy !== null}
            onClick={() => void handleTriggerExport("csv")}
            title="Download CSV via GET /api/experiments/{id}/export?format=csv (F-15)"
          >
            <span>{exportBusy === "csv" ? "..." : "CSV"}</span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={!activeExperimentId || exportBusy !== null}
            onClick={() => void handleTriggerExport("json")}
            title="Download JSON via GET /api/experiments/{id}/export?format=json (F-15)"
          >
            <span>{exportBusy === "json" ? "..." : "JSON"}</span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={
              !activeExperimentId || !htmlExportAllowed || exportBusy !== null
            }
            onClick={() => void handleTriggerExport("html")}
            title={
              htmlExportAllowed
                ? "Download static script-free HTML report via GET /api/experiments/{id}/export?format=html (INF-16)"
                : `Static HTML export (INF-16) is blocked for ${resolvedDataClass}; requires shareable class.`
            }
          >
            <span>{exportBusy === "html" ? "..." : "HTML"}</span>
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!activeExperimentId}
            onClick={onOpenBlindVote}
          >
            <span>Blind Vote (F-13)</span>
          </button>
        </div>
      </div>

      {/* D-09 Confound Warning Banner */}
      {confoundWarnings.length > 0 && (
        <div className="toast-bar" data-kind="warn" role="alert">
          <span>
            <strong>D-09 Confound Warning:</strong>{" "}
            {confoundWarnings.join(" · ")}
          </span>
        </div>
      )}

      {/* INF-10 Distinct 5-Chip Noise Filter + Multi-File Diff Picker */}
      <div className="filter-bar">
        <div className="filter-group" role="group" aria-label="Change unit noise filter">
          <span className="type-micro muted">INF-10 Filter:</span>
          {(
            [
              ["all", "All"],
              ["substantive", "Substantive"],
              ["word_sentence", "Word/Sentence"],
              ["structure", "Structure"],
              ["hide_format", "Hide Format"],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              className={`filter-chip${noiseFilter === id ? " active" : ""}`}
              onClick={() => setNoiseFilter(id)}
            >
              {label}
            </button>
          ))}
        </div>

        <div className="row-inline">
          {fileDiffs.length > 1 && (
            <select
              aria-label="Select diffed file"
              className="select-control select-compact mono"
              value={primaryFileDiff?.path ?? ""}
              onChange={(e) => setSelectedDiffFile(e.target.value)}
            >
              {fileDiffs.map((fd) => (
                <option key={fd.path} value={fd.path}>
                  {fd.path} ({fd.status})
                </option>
              ))}
            </select>
          )}
          <span className="type-micro mono muted">
            {visibleUnits.length} / {bundle.changeUnits.length} units
            {firstDivergenceStep > 0
              ? ` · first divergence #${firstDivergenceStep}`
              : ""}
          </span>
        </div>
      </div>

      {/* Scrollable Split Workbench */}
      <div className="stage-scroll stage-scroll-flush stack-md">
        {/* Top: CodeMirror 6 MergeView + Centre Change-Unit Spine */}
        <div className="diff-spine-grid">
          <div
            ref={mergeContainerRef}
            className="cm-host cm-merge-host"
            data-testid="cm6-merge-view"
          />

          <aside className="spine-rail" aria-label="Change unit spine">
            <div className="explorer-section-head">
              <span>Change-Unit Spine</span>
              <span className="mono">{visibleUnits.length}</span>
            </div>
            {visibleUnits.length === 0 ? (
              <p className="type-micro muted">No change units match this filter.</p>
            ) : (
              visibleUnits.map((unit) => {
                const isSelected = selectedChangeUnitSeq === unit.seq;
                return (
                  <button
                    key={`${unit.file}-${unit.seq}`}
                    type="button"
                    className={`spine-detent${isSelected ? " active" : ""}`}
                    onClick={() => {
                      onSelectChangeUnit(isSelected ? null : unit.seq);
                      if (
                        fileDiffs.some((fd) => fd.path === unit.file) &&
                        unit.file !== selectedDiffFile
                      ) {
                        setSelectedDiffFile(unit.file);
                      }
                    }}
                  >
                    <span className="detent-glyph" data-kind={unit.kind}>
                      {detentGlyph(unit.kind)}
                    </span>
                    <div className="minw-0">
                      <div className="mono type-micro">
                        #{unit.seq} {unit.kind} · {unit.scope}
                      </div>
                      <div className="type-micro secondary">
                        {unit.bText ?? unit.aText ?? unit.file}
                      </div>
                      <div className="type-micro mono muted">
                        {unit.aRange || "∅"} → {unit.bRange || "∅"}
                      </div>
                    </div>
                  </button>
                );
              })
            )}
          </aside>
        </div>

        {/* Lower Synchronized Sub-Tabs */}
        <div className="tab-strip">
          <button
            type="button"
            className={`tab-btn${bottomTab === "timeline" ? " active" : ""}`}
            onClick={() => setBottomTab("timeline")}
          >
            <span>Visual Decision Timeline (F-40)</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "verdicts" ? " active" : ""}`}
            onClick={() => setBottomTab("verdicts")}
          >
            <span>Verdict Matrix ({verdicts.length})</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "runs" ? " active" : ""}`}
            onClick={() => setBottomTab("runs")}
          >
            <span>
              Runs &amp; Behaviour ({experimentDetail?.runs.length ?? 0})
            </span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "output" ? " active" : ""}`}
            onClick={() => setBottomTab("output")}
          >
            <span>Output &amp; Artifact Diff (F-14)</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "context" ? " active" : ""}`}
            onClick={() => setBottomTab("context")}
          >
            <span>Context Turn Deltas (F-47)</span>
          </button>
        </div>

        {/* Tab 1: Dual-Lane Arm A vs Arm B Visual Decision Timeline (F-40) */}
        {bottomTab === "timeline" && (
          <section className="timeline-canvas stack-md">
            <div className="row-between">
              <div>
                <h3 className="type-heading">
                  Dual-Lane Arm A vs Arm B Decision Timeline
                </h3>
                <p className="prose">
                  Aligned trace steps from{" "}
                  <span className="mono">/api/runs/&#123;id&#125;/divergence</span>{" "}
                  highlighting the exact turn and action where Arm A and Arm B diverged.
                </p>
              </div>
              {causalUnitSeq !== null && firstDivergenceStep > 0 && (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => onSelectChangeUnit(causalUnitSeq)}
                >
                  <span>Jump to Matched Change Unit (#{causalUnitSeq})</span>
                </button>
              )}
            </div>

            {divergence && divergence.alignedSteps.length > 0 ? (
              <div className="dual-lane-grid" data-testid="dual-lane-timeline">
                <div className="dual-lane-header">
                  <span>Step</span>
                  <span>
                    Arm A ({divergence.armARunId.slice(0, 8)})
                  </span>
                  <span>
                    Arm B ({divergence.armBRunId.slice(0, 8)})
                  </span>
                </div>
                {divergence.alignedSteps.map((row) => (
                  <div
                    key={row.index}
                    className={`dual-lane-row${row.isDivergence ? " divergence" : ""}`}
                  >
                    <div className="stack-sm mono type-micro muted">
                      <span>#{row.index + 1}</span>
                      <span>T{row.turnSeq}</span>
                      {row.isDivergence && (
                        <span className="divergence-tag">Diverged</span>
                      )}
                    </div>

                    {row.armA ? (
                      <button
                        type="button"
                        className={`dual-lane-cell${
                          selectedStep?.stepSeq === row.armA.stepSeq &&
                          selectedStep?.title === row.armA.title
                            ? " active"
                            : ""
                        }`}
                        onClick={() => onSelectStep(row.armA!)}
                      >
                        <div className="row-between">
                          <strong className="type-ui">{row.armA.title}</strong>
                          <span className="mono type-micro muted">
                            {row.armA.durationMs}ms · {row.armA.tokens}t
                          </span>
                        </div>
                        <span className="type-micro secondary">
                          {row.armA.summary}
                        </span>
                      </button>
                    ) : (
                      <div className="dual-lane-cell muted type-micro mono">
                        — (no step)
                      </div>
                    )}

                    {row.armB ? (
                      <button
                        type="button"
                        className={`dual-lane-cell${
                          selectedStep?.stepSeq === row.armB.stepSeq &&
                          selectedStep?.title === row.armB.title
                            ? " active"
                            : ""
                        }`}
                        onClick={() => onSelectStep(row.armB!)}
                      >
                        <div className="row-between">
                          <strong className="type-ui">{row.armB.title}</strong>
                          <span className="mono type-micro muted">
                            {row.armB.durationMs}ms · {row.armB.tokens}t
                          </span>
                        </div>
                        <span className="type-micro secondary">
                          {row.armB.summary}
                        </span>
                      </button>
                    ) : (
                      <div className="dual-lane-cell muted type-micro mono">
                        — (no step)
                      </div>
                    )}
                  </div>
                ))}
              </div>
            ) : timeline && timeline.steps.length > 0 ? (
              <div className="timeline-track-list">
                {timeline.steps.map((step, idx) => {
                  const isDiv =
                    firstDivergenceStep > 0 &&
                    step.stepSeq === firstDivergenceStep;
                  const isSel = selectedStep?.stepSeq === step.stepSeq;
                  const ringState = isDiv
                    ? "divergence"
                    : step.isError
                      ? "fail"
                      : "pass";
                  return (
                    <button
                      key={step.stepSeq}
                      type="button"
                      className={`timeline-node${isSel ? " active" : ""}${isDiv ? " divergence" : ""}`}
                      onClick={() => onSelectStep(step)}
                    >
                      <div className="timeline-rail-col">
                        <span className="station-ring" data-state={ringState} />
                        {idx < timeline.steps.length - 1 && (
                          <span className="station-line" />
                        )}
                      </div>

                      <div className="stack-sm">
                        <div className="row-inline">
                          <strong>{step.title}</strong>
                          <span className="type-micro mono muted">{step.kind}</span>
                          {isDiv && (
                            <span className="divergence-tag">
                              First Divergence
                            </span>
                          )}
                        </div>
                        <p className="prose">{step.summary}</p>
                      </div>

                      <span className="mono type-micro muted">
                        T{step.turnSeq} · {step.durationMs}ms · {step.tokens} tok
                      </span>
                    </button>
                  );
                })}
              </div>
            ) : (
              <p className="prose muted">
                No trace steps recorded for this comparison yet. Run an experiment
                or select a completed run in the Runs tab.
              </p>
            )}
          </section>
        )}

        {/* Tab 2: Full Case × Grader Verdict Matrix (F-11, F-12) */}
        {bottomTab === "verdicts" && (
          <section className="timeline-canvas stack-md">
            <div className="row-between">
              <h3 className="type-heading">
                Case × Grader Verdict Matrix (9-4 &amp; Fisher Exact)
              </h3>
              <span className="mono type-micro muted">
                env_failures total: {envFailuresTotal}
              </span>
            </div>
            {verdicts.length === 0 ? (
              <p className="prose muted">
                No formal verdicts computed yet for this experiment.
              </p>
            ) : (
              <table className="hairline-table">
                <thead>
                  <tr>
                    <th>Case</th>
                    <th>Grader</th>
                    <th>Arm A</th>
                    <th>Arm B</th>
                    <th>Env Fail</th>
                    <th>Verdict</th>
                    <th>Fisher p</th>
                    <th>Adoption</th>
                  </tr>
                </thead>
                <tbody>
                  {verdicts.map((v, idx) => (
                    <tr key={`${v.caseId}-${v.graderId}-${idx}`}>
                      <td className="mono type-micro">{v.caseId.slice(0, 12)}</td>
                      <td className="mono type-micro">{v.graderId || "overall"}</td>
                      <td className="mono tnum">
                        {v.kA}/{v.nA}
                      </td>
                      <td className="mono tnum">
                        {v.kB}/{v.nB}
                      </td>
                      <td className="mono tnum">{v.envFailures}</td>
                      <td className="mono">
                        <strong>{v.result}</strong>
                      </td>
                      <td className="mono tnum">{v.fisherP.toFixed(4)}</td>
                      <td className="mono type-micro">
                        <span
                          className={`badge-mono ${
                            v.adoptionAllowed ? "pass" : "warn"
                          }`}
                        >
                          {v.adoptionAllowed ? "allowed" : "hold"}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        )}

        {/* Tab 3: Runs, Grader Results & 9 Behaviour Events (F-10, F-12) */}
        {bottomTab === "runs" && (
          <section className="timeline-canvas stack-md">
            <div className="split-2">
              <div className="stack-sm">
                <h3 className="type-heading">
                  Experiment Runs ({experimentDetail?.runs.length ?? 0})
                </h3>
                {!experimentDetail || experimentDetail.runs.length === 0 ? (
                  <p className="prose muted">No runs recorded yet.</p>
                ) : (
                  <table className="hairline-table">
                    <thead>
                      <tr>
                        <th>Run</th>
                        <th>Arm</th>
                        <th>Status</th>
                        <th>Cost</th>
                        <th>Dur</th>
                      </tr>
                    </thead>
                    <tbody>
                      {experimentDetail.runs.map((run) => (
                        <tr
                          key={run.id}
                          onClick={() => onSelectRun(run.id)}
                          className={
                            activeRunId === run.id ? "active" : undefined
                          }
                        >
                          <td>
                            <button
                              type="button"
                              className="btn btn-sm btn-ghost mono"
                              onClick={() => onSelectRun(run.id)}
                            >
                              <span>{run.id.slice(0, 8)}</span>
                            </button>
                          </td>
                          <td className="mono type-micro">
                            {run.arm ?? "—"} #{run.repeat}
                          </td>
                          <td className="mono type-micro">
                            <span
                              className={`badge-mono ${
                                run.status === "passed"
                                  ? "pass"
                                  : run.status === "env_failed"
                                    ? "warn"
                                    : "fail"
                              }`}
                            >
                              {run.status}
                            </span>
                          </td>
                          <td className="mono tnum type-micro">
                            ${run.costUsd.toFixed(4)}
                          </td>
                          <td className="mono tnum type-micro">
                            {run.durationMs}ms
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>

              <div className="stack-sm">
                <h3 className="type-heading">
                  Run Grader Results &amp; Behaviour Events (F-12)
                </h3>
                {!activeRunDetail ? (
                  <p className="prose muted">
                    Click any run on the left to load full grader results,
                    behaviour events, context ledger, and artifacts.
                  </p>
                ) : (
                  <>
                    <div className="kv-grid">
                      <span className="kv-key">Run ID</span>
                      <span className="kv-val mono">{activeRunDetail.id}</span>
                      <span className="kv-key">Models</span>
                      <span className="kv-val mono">
                        {activeRunDetail.answeredModels.join(", ") || "—"}
                      </span>
                      <span className="kv-key">Capture</span>
                      <span className="kv-val mono">
                        {activeRunDetail.contextCaptureStatus}
                      </span>
                      {activeRunDetail.envFailureReason && (
                        <>
                          <span className="kv-key">Env Failure</span>
                          <span className="kv-val mono">
                            {activeRunDetail.envFailureReason}
                          </span>
                        </>
                      )}
                    </div>

                    <div className="stack-sm">
                      <span className="type-micro muted">
                        Grader Results ({activeRunDetail.graderResults.length})
                      </span>
                      {activeRunDetail.graderResults.length === 0 ? (
                        <span className="type-micro muted">None recorded.</span>
                      ) : (
                        activeRunDetail.graderResults.map((gr, idx) => (
                          <div key={idx} className="hairline-row stack-sm">
                            <div className="row-between mono type-micro">
                              <strong>{gr.graderId}</strong>
                              <span
                                className={`badge-mono ${
                                  gr.result === "pass" ? "pass" : "fail"
                                }`}
                              >
                                {gr.result}
                              </span>
                            </div>
                            <p className="type-micro secondary">{gr.reason}</p>
                          </div>
                        ))
                      )}
                    </div>

                    <div className="stack-sm">
                      <span className="type-micro muted">
                        Behaviour Events ({activeRunDetail.behaviourEvents.length})
                      </span>
                      {activeRunDetail.behaviourEvents.length === 0 ? (
                        <span className="type-micro muted">
                          Zero behaviour events recorded.
                        </span>
                      ) : (
                        activeRunDetail.behaviourEvents.map((ev) => (
                          <div
                            key={ev.seq}
                            className="hairline-row row-between mono type-micro"
                          >
                            <span>
                              <span
                                className={`dot ${
                                  ev.isError ? "dot-fail" : "dot-focus"
                                }`}
                              />{" "}
                              {ev.kind}: {ev.subject}
                            </span>
                            <span className="muted">#{ev.seq}</span>
                          </div>
                        ))
                      )}
                    </div>
                  </>
                )}
              </div>
            </div>
          </section>
        )}

        {/* Tab 4: Output & Artifact Diff (F-14, N-10) */}
        {bottomTab === "output" && (
          <section className="timeline-canvas stack-md">
            {bundle.replyDiff ? (
              <div className="split-2">
                <div className="stack-sm">
                  <h3 className="type-heading">
                    Arm A Reply ({bundle.replyDiff.aRunId.slice(0, 8)})
                  </h3>
                  <pre className="code-block">{bundle.replyDiff.aText}</pre>
                </div>
                <div className="stack-sm">
                  <h3 className="type-heading">
                    Arm B Reply ({bundle.replyDiff.bRunId.slice(0, 8)})
                  </h3>
                  <pre className="code-block">{bundle.replyDiff.bText}</pre>
                </div>
              </div>
            ) : (
              <p className="prose muted">
                No paired run reply diff available for this version pair yet.
              </p>
            )}

            {bundle.writtenFileDiffs.map((wf) => (
              <div key={wf.path} className="stack-sm">
                <div className="row-between">
                  <h3 className="type-heading mono">
                    Written Artifact: {wf.path} ({wf.status})
                  </h3>
                  <span className="type-micro mono muted">
                    Opaque sandbox preview (N-10)
                  </span>
                </div>
                {(wf.bContent ?? wf.aContent) && (
                  <SandboxedArtifactFrame
                    title={wf.path}
                    content={wf.bContent ?? wf.aContent ?? ""}
                    contentType="text/html; charset=utf-8"
                  />
                )}
              </div>
            ))}
          </section>
        )}

        {/* Tab 5: Per-Turn Outbound Context Deltas (F-47) */}
        {bottomTab === "context" && (
          <section className="timeline-canvas stack-md">
            <h3 className="type-heading">Per-Turn Outbound Context Deltas</h3>
            {bundle.contextDeltas.length === 0 ? (
              <p className="prose muted">
                No paired context turn deltas recorded for this comparison yet.
              </p>
            ) : (
              <table className="hairline-table">
                <thead>
                  <tr>
                    <th>Turn</th>
                    <th>Segment</th>
                    <th>Arm A (tok)</th>
                    <th>Arm B (tok)</th>
                    <th>Delta</th>
                    <th>System / Tools</th>
                  </tr>
                </thead>
                <tbody>
                  {bundle.contextDeltas.flatMap((td) =>
                    td.segmentDeltas.map((sd, idx) => (
                      <tr key={`${td.turnSeq}-${sd.kind}-${idx}`}>
                        <td className="mono">T{td.turnSeq}</td>
                        <td className="mono">{sd.kind}</td>
                        <td className="mono tnum">{sd.aEstTokens}</td>
                        <td className="mono tnum">{sd.bEstTokens}</td>
                        <td className="mono tnum">
                          {sd.deltaEstTokens >= 0
                            ? `+${sd.deltaEstTokens}`
                            : sd.deltaEstTokens}
                        </td>
                        <td className="mono type-micro muted">
                          sys:{td.systemPromptChanged ? "changed" : "same"} ·
                          tools:{td.toolsChanged ? "changed" : "same"}
                        </td>
                      </tr>
                    )),
                  )}
                </tbody>
              </table>
            )}
          </section>
        )}
      </div>
    </div>
  );
};
