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
  RunTimelineDTO,
  SyncedDiffBundleDTO,
  TraceStepDTO,
} from "../api/schemas";
import { DEMO_ARM_A_DIVERGENT_STEP } from "../state/demoFixtures";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";

export type DiffNoiseFilter =
  | "substantive"
  | "word_sentence"
  | "structure"
  | "hide_format";

export interface SyncedDiffTimelineViewProps {
  projectDataClass: DataClass;
  bundle: SyncedDiffBundleDTO | null;
  timeline: RunTimelineDTO | null;
  selectedChangeUnitSeq: number | null;
  selectedStep: TraceStepDTO | null;
  onSelectChangeUnit: (seq: number | null) => void;
  onSelectStep: (step: TraceStepDTO) => void;
  onOpenBlindVote: () => void;
  onExportNotice: (msg: { kind: "info" | "warn" | "pass"; text: string }) => void;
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

export function filterChangeUnits(
  units: ChangeUnitDTO[],
  filter: DiffNoiseFilter,
): ChangeUnitDTO[] {
  switch (filter) {
    case "substantive":
      return units.filter((u) => u.kind !== "format");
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

function escapeHtml(raw: string): string {
  return raw
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

function downloadBlob(filename: string, mime: string, body: string): void {
  const blob = new Blob([body], { type: mime });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.click();
  URL.revokeObjectURL(url);
}

export const SyncedDiffTimelineView: React.FC<SyncedDiffTimelineViewProps> = ({
  projectDataClass,
  bundle,
  timeline,
  selectedChangeUnitSeq,
  selectedStep,
  onSelectChangeUnit,
  onSelectStep,
  onOpenBlindVote,
  onExportNotice,
}) => {
  const [noiseFilter, setNoiseFilter] = useState<DiffNoiseFilter>("substantive");
  const [bottomTab, setBottomTab] = useState<"timeline" | "output" | "context">(
    "timeline",
  );
  const mergeContainerRef = useRef<HTMLDivElement | null>(null);
  const mergeViewRef = useRef<MergeView | null>(null);

  const primaryFileDiff = bundle?.fileDiffs[0];
  const aContent = primaryFileDiff?.aContent ?? "";
  const bContent = primaryFileDiff?.bContent ?? "";

  // Mount real CodeMirror 6 MergeView (@codemirror/merge)
  useEffect(() => {
    const container = mergeContainerRef.current;
    if (!container) return;

    const commonExtensions = [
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
  }, [aContent, bContent]);

  const visibleUnits = useMemo(
    () => filterChangeUnits(bundle?.changeUnits ?? [], noiseFilter),
    [bundle?.changeUnits, noiseFilter],
  );

  const firstDivergenceStep = bundle?.firstDivergenceStep ?? 0;

  const handleJumpToPromptUnit = () => {
    const target =
      bundle?.changeUnits.find((u) => u.seq === 3) ?? bundle?.changeUnits[0];
    if (target) {
      onSelectChangeUnit(target.seq);
    }
  };

  const handleExport = (format: "csv" | "json" | "html") => {
    if (!bundle) return;
    if (format === "html" && projectDataClass !== "shareable") {
      onExportNotice({
        kind: "warn",
        text: `Static HTML share export (INF-16) requires shareable class; current project is ${projectDataClass}. Exported local-only report instead.`,
      });
    } else {
      onExportNotice({
        kind: "pass",
        text: `Exported synchronized diff bundle as ${format.toUpperCase()} (zero scripts, local download).`,
      });
    }

    if (format === "json") {
      downloadBlob(
        "zoorompt-diff-bundle.json",
        "application/json;charset=utf-8",
        JSON.stringify(bundle, null, 2),
      );
      return;
    }

    if (format === "csv") {
      const header = "seq,file,kind,scope,aRange,bRange,aText,bText\n";
      const rows = bundle.changeUnits
        .map((u) =>
          [
            u.seq,
            u.file,
            u.kind,
            u.scope,
            u.aRange,
            u.bRange,
            JSON.stringify(u.aText ?? ""),
            JSON.stringify(u.bText ?? ""),
          ].join(","),
        )
        .join("\n");
      downloadBlob("zoorompt-change-units.csv", "text/csv;charset=utf-8", header + rows);
      return;
    }

    // INF-16: Strictly script-free static HTML export
    const htmlRows = bundle.changeUnits
      .map(
        (u) =>
          `<tr><td>${u.seq}</td><td>${escapeHtml(u.kind)}</td><td>${escapeHtml(u.scope)}</td><td>${escapeHtml(u.aText ?? "")}</td><td>${escapeHtml(u.bText ?? "")}</td></tr>`,
      )
      .join("");
    const staticHtml = `<!doctype html><html lang="en"><head><meta charset="utf-8"/><title>zoorompt Report</title></head><body><h1>zoorompt Synchronized Diff Report</h1><p>First divergence step: #${bundle.firstDivergenceStep}</p><table><thead><tr><th>#</th><th>Kind</th><th>Scope</th><th>v1</th><th>v2</th></tr></thead><tbody>${htmlRows}</tbody></table></body></html>`;
    downloadBlob("zoorompt-report.html", "text/html;charset=utf-8", staticHtml);
  };

  if (!bundle) {
    return (
      <div className="main-stage">
        <div className="stage-scroll">
          <p className="prose muted">
            Create at least two immutable versions or run an A/B experiment to inspect synchronized diffs and decision timelines.
          </p>
        </div>
      </div>
    );
  }

  const verdict = bundle.verdictDelta?.verdicts[0];

  return (
    <div className="main-stage" data-testid="synced-diff-timeline-view">
      {/* Header with Verdict Rollup, Export & Blind Vote */}
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">
            Synced v1 ↔ v2 Diff &amp; Decision Timeline
          </h2>
          {verdict && (
            <span className="row-inline mono type-micro">
              <span className="dot dot-pass" />
              <strong>{verdict.result}</strong>
              <span className="muted">
                A:{verdict.kA}/{verdict.nA} vs B:{verdict.kB}/{verdict.nB} · p=
                {verdict.fisherP.toFixed(3)}
              </span>
            </span>
          )}
        </div>

        <div className="stage-header-group">
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => handleExport("csv")}
          >
            <span>CSV</span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => handleExport("json")}
          >
            <span>JSON</span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => handleExport("html")}
          >
            <span>HTML</span>
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            onClick={onOpenBlindVote}
          >
            <span>Blind Vote (F-13)</span>
          </button>
        </div>
      </div>

      {/* INF-10 Noise Filter Chips */}
      <div className="filter-bar">
        <div className="filter-group" role="group" aria-label="Change unit noise filter">
          <span className="type-micro muted">INF-10 Filter:</span>
          {(
            [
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
        <span className="type-micro mono muted">
          {visibleUnits.length} / {bundle.changeUnits.length} change units ·
          first divergence step #{firstDivergenceStep}
        </span>
      </div>

      {/* Scrollable Split Workbench: MergeView + Spine on top, Cartographic Timeline / Output / Context below */}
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
            {visibleUnits.map((unit) => {
              const isSelected = selectedChangeUnitSeq === unit.seq;
              return (
                <button
                  key={unit.seq}
                  type="button"
                  className={`spine-detent${isSelected ? " active" : ""}`}
                  onClick={() =>
                    onSelectChangeUnit(isSelected ? null : unit.seq)
                  }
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
            })}
          </aside>
        </div>

        {/* Synchronized Lower Sub-Tabs: Visual Decision Timeline | Output Diff | Context Delta */}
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

        {bottomTab === "timeline" && (
          <section className="timeline-canvas stack-md">
            <div className="row-between">
              <div>
                <h3 className="type-heading">
                  Cartographic 6-Step Decision Timeline
                </h3>
                <p className="prose">
                  Plain-language sequence of how the LLM read context, activated
                  skills, decided tool calls, and where Arm A and Arm B first diverged.
                </p>
              </div>
              {firstDivergenceStep > 0 && (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={handleJumpToPromptUnit}
                >
                  <span>Jump to Causal Change Unit (#3)</span>
                </button>
              )}
            </div>

            <div className="timeline-track-list">
              {(timeline?.steps ?? []).map((step, idx) => {
                const isDiv = step.stepSeq === firstDivergenceStep;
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
                      {idx < (timeline?.steps.length ?? 0) - 1 && (
                        <span className="station-line" />
                      )}
                    </div>

                    <div className="stack-sm">
                      <div className="row-inline">
                        <strong>{step.title}</strong>
                        <span className="type-micro mono muted">{step.kind}</span>
                        {isDiv && (
                          <span className="divergence-tag">
                            여기서 달라짐 · First Divergence
                          </span>
                        )}
                      </div>
                      <p className="prose">{step.summary}</p>
                      {isDiv && (
                        <div className="banner-notice warn">
                          <strong>Arm A (v1)</strong>:{" "}
                          {DEMO_ARM_A_DIVERGENT_STEP.title} —{" "}
                          {DEMO_ARM_A_DIVERGENT_STEP.summary}
                        </div>
                      )}
                    </div>

                    <span className="mono type-micro muted">
                      T{step.turnSeq} · {step.durationMs}ms · {step.tokens} tok
                    </span>
                  </button>
                );
              })}
            </div>
          </section>
        )}

        {bottomTab === "output" && (
          <section className="timeline-canvas stack-md">
            {bundle.replyDiff && (
              <div className="split-2">
                <div className="stack-sm">
                  <h3 className="type-heading">Arm A Reply (v1)</h3>
                  <pre className="code-block">{bundle.replyDiff.aText}</pre>
                </div>
                <div className="stack-sm">
                  <h3 className="type-heading">Arm B Reply (v2)</h3>
                  <pre className="code-block">{bundle.replyDiff.bText}</pre>
                </div>
              </div>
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
                {wf.bContent && (
                  <SandboxedArtifactFrame
                    title={wf.path}
                    content={wf.bContent}
                    contentType="text/html; charset=utf-8"
                  />
                )}
              </div>
            ))}
          </section>
        )}

        {bottomTab === "context" && (
          <section className="timeline-canvas stack-md">
            <h3 className="type-heading">Per-Turn Outbound Context Deltas</h3>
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
          </section>
        )}
      </div>
    </div>
  );
};
