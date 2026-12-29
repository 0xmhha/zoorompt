import React, { useEffect, useMemo, useRef, useState } from "react";
import { MergeView } from "@codemirror/merge";
import { EditorState } from "@codemirror/state";
import { EditorView, lineNumbers } from "@codemirror/view";
import { markdown } from "@codemirror/lang-markdown";
import {
  defaultHighlightStyle,
  syntaxHighlighting,
} from "@codemirror/language";
import type { ZooromptClient } from "../api/client";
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
import { HelpTip } from "../components/HelpTip";
import { IconPlacement, IconPlaybook, IconSparkles } from "../components/Icons";
import { PlacementDebuggerPanel } from "../components/PlacementDebuggerPanel";
import { SandboxedArtifactFrame } from "../components/SandboxedArtifactFrame";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";

export type DiffNoiseFilter =
  | "all"
  | "substantive"
  | "word_sentence"
  | "structure"
  | "hide_format";

export interface SyncedDiffTimelineViewProps {
  client?: ZooromptClient;
  projectId?: string | null;
  activeVersionId?: string | null;
  activeFilePath?: string;
  onSweepVersionsCreated?: () => void;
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
  onQuickOptimizeFromExperiment?: (experimentId: string) => void;
  onSaveFindingToPlaybook?: (
    title: string,
    body: string,
    experimentId?: string,
  ) => void;
  onOpenPlaygroundCompare?: () => void;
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
  client,
  projectId,
  activeVersionId,
  activeFilePath,
  onSweepVersionsCreated,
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
  onQuickOptimizeFromExperiment,
  onSaveFindingToPlaybook,
  onOpenPlaygroundCompare,
}) => {
  const [noiseFilter, setNoiseFilter] = useState<DiffNoiseFilter>("substantive");
  const [selectedDiffFile, setSelectedDiffFile] = useState<string>("");
  const [bottomTab, setBottomTab] = useState<
    "timeline" | "verdicts" | "runs" | "output" | "context" | "placement"
  >("timeline");
  const [exportBusy, setExportBusy] = useState<string | null>(null);
  const [playbookSavedFlash, setPlaybookSavedFlash] = useState(false);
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
      markdown({ extensions: { remove: ["SetextHeading"] } }),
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
  }, [aContent, bContent, primaryFileDiff?.path, Boolean(bundle), loading]);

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

  const handleSaveFinding = () => {
    if (!activeExperimentId) return;
    const expName =
      experimentDetail?.experiment.name ??
      `실험 ${activeExperimentId.slice(0, 8)}`;
    const topV = verdicts[0];
    const title = topV
      ? `[${expName}] ${topV.result} (A:${topV.kA}/${topV.nA} vs B:${topV.kB}/${topV.nB})`
      : `[${expName}] 프롬프트 비교 발견 사항`;

    const lines: string[] = [];
    if (bundle) {
      lines.push(
        `비교 버전: Arm A (${bundle.aVersionId.slice(0, 8)}) ↔ Arm B (${bundle.bVersionId.slice(0, 8)})`,
      );
      lines.push(
        `주요 변경 단위(Substantive Change Units): ${
          filterChangeUnits(bundle.changeUnits, "substantive").length
        }개 / 전체 ${bundle.changeUnits.length}개`,
      );
    }
    if (topV) {
      lines.push(
        `판정(Fisher Verdict): ${topV.result} · Fisher p=${topV.fisherP.toFixed(4)} · 채택 가능=${
          topV.adoptionAllowed ? "허용(allowed)" : "보류(hold)"
        }`,
      );
    }
    if (firstDivergenceStep > 0) {
      lines.push(`최초 행동 분기점(First Divergence): Step #${firstDivergenceStep}`);
    }
    if (selectedChangeUnitSeq !== null && bundle) {
      const unit = bundle.changeUnits.find(
        (u) => u.seq === selectedChangeUnitSeq,
      );
      if (unit) {
        lines.push(
          `선택된 Change Unit #${unit.seq} (${unit.kind}/${unit.scope}): ${
            unit.bText ?? unit.aText ?? unit.file
          }`,
        );
      }
    }
    if (selectedStep) {
      lines.push(
        `선택된 타임라인 스텝 #${selectedStep.stepSeq} (T${selectedStep.turnSeq} · ${selectedStep.title}): ${selectedStep.summary}`,
      );
    }

    onSaveFindingToPlaybook?.(
      title,
      lines.join("\n") || "Synced Diff & Decision Timeline 분석 메모",
      activeExperimentId,
    );
    setPlaybookSavedFlash(true);
    window.setTimeout(() => setPlaybookSavedFlash(false), 2200);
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
        <div className="tab-strip">
          <button
            type="button"
            className={`tab-btn${bottomTab !== "placement" ? " active" : ""}`}
            onClick={() => setBottomTab("timeline")}
          >
            <span>Decision Timeline</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "placement" ? " active" : ""}`}
            onClick={() => setBottomTab("placement")}
            data-testid="timeline-tab-placement"
          >
            <IconPlacement size={13} />
            <span>Placement</span>
          </button>
        </div>

        <div className="stage-scroll stack-md">
          {bottomTab === "placement" ? (
            <section className="timeline-canvas stack-md">
              <PlacementDebuggerPanel
                client={client}
                projectId={projectId}
                activeVersionId={activeVersionId}
                activeFilePath={activeFilePath}
                onSweepVersionsCreated={onSweepVersionsCreated}
              />
            </section>
          ) : (
            <div className="empty-state-box">
              <div className="row-inline">
                <span className="badge-mono" data-zone="timeline">
                  Timeline
                </span>
                <h2 className="type-heading">
                  Synced v1 ↔ v2 Diff &amp; Decision Timeline
                </h2>
                <HelpTip
                  align="left"
                  title="Synced Diff & Decision Timeline이란?"
                  body="두 프롬프트 버전(v1 vs v2)의 문장 단위 수정(Change Units)과 실제 에이전트 실행 궤적(Arm A vs Arm B)을 한 화면에서 연결해 왜 성능이 달라졌는지 디버깅하는 공간입니다."
                  impact="버전이 2개 이상이거나 A/B 비교 실험을 실행하면 즉시 활성화됩니다."
                />
              </div>

              <p className="prose">
                아직 비교할 두 프롬프트 버전이나 실행된 A/B 실험이 없습니다. 에디터에서
                새 버전을 저장한 뒤 <strong>Playground 빠른 비교</strong>를 실행하면
                아래 3가지 디버깅 도구가 자동으로 연결됩니다. 단일 버전의 문단 위치
                민감도는 상단 <strong>Placement</strong> 탭에서 바로 디버깅할 수
                있습니다.
              </p>

              <div className="glossary-grid">
                <div className="glossary-card">
                  <strong className="type-heading">
                    1. Change-Unit Spine (문장·구조 Diff)
                  </strong>
                  <p className="type-micro secondary">
                    단순 줄바꿈 노이즈를 걸러내고 실제로 의미를 바꾼 한/영 문장·블록 수정만
                    추출하여 CodeMirror MergeView와 동기화합니다.
                  </p>
                </div>
                <div className="glossary-card">
                  <strong className="type-heading">
                    2. Dual-Lane Decision Timeline
                  </strong>
                  <p className="type-micro secondary">
                    Arm A와 Arm B가 몇 번째 턴·어떤 도구 호출에서 처음 다른 선택(First
                    Divergence)을 했는지 나란히 추적합니다.
                  </p>
                </div>
                <div className="glossary-card">
                  <strong className="type-heading">
                    3. Fisher 통계 판정 &amp; 블라인드 평가
                  </strong>
                  <p className="type-micro secondary">
                    Fisher 정확 검정 유의확률(p-value)과 라벨을 숨긴 블라인드 쌍대 투표로
                    우연이 아닌 진짜 개선을 판정합니다.
                  </p>
                </div>
              </div>

              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => onOpenPlaygroundCompare?.()}
                  data-testid="empty-open-playground-compare"
                >
                  <IconSparkles size={14} />
                  <span>Playground에서 v1 vs v2 빠르게 비교하기</span>
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setBottomTab("placement")}
                  data-testid="empty-open-placement-debugger"
                >
                  <IconPlacement size={14} />
                  <span>구조적 배치(Placement) 디버거 열기</span>
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    );
  }

  const topVerdict = verdicts[0];

  return (
    <div className="main-stage" data-testid="synced-diff-timeline-view">
      {/* Header with Verdict Rollup, AI Optimize, Playbook Capture, Real Server Export & Blind Vote */}
      <div className="stage-header">
        <div className="stage-header-group">
          <span className="badge-mono" data-zone="timeline">
            Timeline
          </span>
          <h2 className="type-heading">
            Synced v1 ↔ v2 Diff &amp; Decision Timeline
          </h2>
          <HelpTip
            align="left"
            title="Synced Diff & Change Units (구조화 변경 단위)"
            body="3-pass 한/영 분석기로 프롬프트 수정을 단어·문장·구조 단위의 Change Unit으로 분해하고 좌측 코드 비교 뷰 및 하단 실행 타임라인과 동기화합니다."
            impact="Substantive 필터를 선택하면 서식 노이즈를 숨기고 모델 행동을 실제로 바꾼 핵심 문장 수정만 추적할 수 있습니다."
          />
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
              <HelpTip
                align="left"
                title="Fisher Exact Verdict (통계적 승자 판정)"
                body="다회차 반복 통과율(kA/nA vs kB/nB)과 Fisher 정확 검정 유의확률(p-value)로 우연한 노이즈와 재현 가능한 성능 향상을 구분합니다."
                impact="환경 장애(env_failed)는 프롬프트 실패율에서 분리되며, 근거가 부족하면 Hold 또는 Tie, unstable로 성급한 채택을 방지합니다."
              />
            </span>
          )}
          {envFailuresTotal > 0 && (
            <span
              className="badge-mono warn"
              title="환경 장애(env_failed)는 프롬프트 실패율 통계에서 엄격히 분리됩니다."
            >
              env_failed: {envFailuresTotal}
            </span>
          )}
        </div>

        <div className="stage-header-group">
          {activeExperimentId ? (
            <>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() =>
                  onQuickOptimizeFromExperiment?.(activeExperimentId)
                }
                data-testid="timeline-quick-optimize-btn"
              >
                <IconSparkles size={13} />
                <span>이 실험 결과로 AI 최적화</span>
              </button>
              <button
                type="button"
                className="btn btn-sm"
                onClick={handleSaveFinding}
                data-testid="timeline-save-playbook-btn"
              >
                <IconPlaybook size={13} />
                <span>
                  {playbookSavedFlash
                    ? "플레이북에 기록됨 ✓"
                    : "발견 사항 플레이북에 기록"}
                </span>
              </button>
            </>
          ) : (
            onOpenPlaygroundCompare && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={onOpenPlaygroundCompare}
              >
                <IconSparkles size={13} />
                <span>Playground에서 v1 vs v2 빠르게 비교하기</span>
              </button>
            )
          )}

          <button
            type="button"
            className="btn btn-sm"
            disabled={!activeExperimentId || exportBusy !== null}
            onClick={() => void handleTriggerExport("csv")}
            title="실험 결과를 CSV 파일로 내보내기"
          >
            <span>{exportBusy === "csv" ? "..." : "CSV"}</span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={!activeExperimentId || exportBusy !== null}
            onClick={() => void handleTriggerExport("json")}
            title="실험 결과를 JSON 파일로 내보내기"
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
                ? "스크립트가 제거된 정적 HTML 리포트로 내보내기"
                : `정적 HTML 리포트 내보내기는 shareable 등급에서만 허용됩니다 (현재: ${resolvedDataClass}).`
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
            <span>블라인드 평가 (Blind Vote)</span>
          </button>
          <HelpTip
            align="right"
            title="Blind Pairwise Vote (블라인드 쌍대 투표)"
            body="서버가 Arm A/B와 버전 이름을 완전히 숨기고 좌·우 무작위 순서로 결과물만 보여 주어 확증 편향 없이 품질을 평가합니다."
            impact="정규식 채점기만으로 측정하기 어려운 문체·설득력·완결성 차이를 사람이 공정하게 판정할 수 있습니다."
          />
        </div>
      </div>

      {/* Confound Warning Banner */}
      {confoundWarnings.length > 0 && (
        <div className="toast-bar" data-kind="warn" role="alert">
          <span>
            <strong>실행 조건 혼란 변수 경고 (Confound Warning):</strong>{" "}
            {confoundWarnings.join(" · ")}
          </span>
        </div>
      )}

      {/* Distinct 5-Chip Noise Filter + Multi-File Diff Picker */}
      <div className="filter-bar">
        <div className="filter-group" role="group" aria-label="Change unit noise filter">
          <span className="type-micro muted">변경 필터:</span>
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
              <span className="row-inline">
                <span>Change-Unit Spine</span>
                <HelpTip
                  align="right"
                  title="Synced Diff & Change Units"
                  body="각 항목을 클릭하면 해당 변경이 포함된 파일과 위치가 선택되며 하단 타임라인의 분기 스텝과 인과관계를 대조할 수 있습니다."
                  impact="+ 추가, - 삭제, ~ 수정, ⇅ 순서 변경, · 서식 변경으로 구분됩니다."
                />
              </span>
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
            <span>Decision Timeline</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "verdicts" ? " active" : ""}`}
            onClick={() => setBottomTab("verdicts")}
          >
            <span>Verdicts ({verdicts.length})</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "runs" ? " active" : ""}`}
            onClick={() => setBottomTab("runs")}
          >
            <span>Runs ({experimentDetail?.runs.length ?? 0})</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "output" ? " active" : ""}`}
            onClick={() => setBottomTab("output")}
          >
            <span>Output Diff</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "context" ? " active" : ""}`}
            onClick={() => setBottomTab("context")}
          >
            <span>Context Deltas</span>
          </button>
          <button
            type="button"
            className={`tab-btn${bottomTab === "placement" ? " active" : ""}`}
            onClick={() => setBottomTab("placement")}
            data-testid="timeline-tab-placement"
          >
            <IconPlacement size={13} />
            <span>Placement</span>
          </button>
        </div>

        {/* Tab 1: Dual-Lane Arm A vs Arm B Visual Decision Timeline (F-40) */}
        {bottomTab === "timeline" && (
          <section className="timeline-canvas stack-md">
            <div className="row-between">
              <div className="stack-sm">
                <div className="row-inline">
                  <h3 className="type-heading">
                    Dual-Lane Arm A vs Arm B Decision Timeline
                  </h3>
                  <HelpTip
                    align="left"
                    title="Dual-Lane Decision Timeline & Divergence"
                    body="Arm A(기존 버전)와 Arm B(수정 버전)의 실행 스텝을 턴 단위로 정렬해 두 에이전트의 선택이 처음 달라진 지점(Diverged)을 강조 표시합니다."
                    impact="스텝 셀을 클릭하면 우측 인스펙터에서 해당 스텝의 상세 컨텍스트와 입출력 로그를 바로 확인할 수 있습니다."
                  />
                </div>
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
              <div className="empty-state-box">
                <p className="prose">
                  이 두 버전에 대해 아직 기록된 A/B 실행 궤적이 없습니다. Playground에서
                  빠른 v1 vs v2 비교 실험을 실행하면 턴별 행동 분기점(Divergence)과
                  통계 판정이 여기에 표시됩니다.
                </p>
                {onOpenPlaygroundCompare && (
                  <div className="row-inline">
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      onClick={onOpenPlaygroundCompare}
                    >
                      <IconSparkles size={13} />
                      <span>Playground에서 v1 vs v2 빠르게 비교하기</span>
                    </button>
                  </div>
                )}
              </div>
            )}
          </section>
        )}

        {/* Tab 2: Full Case × Grader Verdict Matrix */}
        {bottomTab === "verdicts" && (
          <section className="timeline-canvas stack-md">
            <div className="row-between">
              <div className="row-inline">
                <h3 className="type-heading">
                  Case × Grader Verdict Matrix (Fisher Exact)
                </h3>
                <HelpTip
                  align="left"
                  title="Fisher Verdict 판정표 읽는 법"
                  body="각 테스트 케이스와 채점기(Grader) 조합별로 Arm A와 Arm B의 통과 횟수(k/N) 및 양측 Fisher 정확 검정 p-value를 계산합니다."
                  impact="Adoption 컬럼이 allowed인 경우에만 새 버전이 기존 버전 대비 통계적으로 일관된 우위를 확보했음을 의미합니다."
                />
              </div>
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
                  Run Grader Results &amp; Behaviour Events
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
                    격리 샌드박스 미리보기 (스크립트 차단됨)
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

        {/* Tab 6: Structural Placement & Positional Impact Debugger (F-51) */}
        {bottomTab === "placement" && (
          <section className="timeline-canvas stack-md">
            <PlacementDebuggerPanel
              client={client}
              projectId={projectId}
              activeVersionId={
                activeVersionId ?? bundle.bVersionId ?? bundle.aVersionId
              }
              activeFilePath={activeFilePath || primaryFileDiff?.path || "SKILL.md"}
              fallbackText={bContent || aContent || undefined}
              onSweepVersionsCreated={onSweepVersionsCreated}
            />
          </section>
        )}
      </div>
    </div>
  );
};
