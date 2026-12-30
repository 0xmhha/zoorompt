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
import {
  StatusBadge,
  type StatusBadgeTone,
  UnderlineTabs,
  type UnderlineTabItem,
} from "../components/atoms";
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

type TimelinePrimaryTab = "diff" | "timeline" | "inspect" | "placement";
type TimelineInspectSection = "verdicts" | "runs" | "output" | "context";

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
  initialPrimaryTab?: TimelinePrimaryTab;
  initialInspectSection?: TimelineInspectSection;
  initialSpineOpen?: boolean;
}

const NOISE_FILTER_ITEMS: ReadonlyArray<{
  id: DiffNoiseFilter;
  label: string;
  hint: string;
}> = [
  {
    id: "all",
    label: "All",
    hint: "공백·서식을 포함한 모든 변경 단위를 표시합니다.",
  },
  {
    id: "substantive",
    label: "Substantive",
    hint: "의미를 바꾼 핵심 수정(추가·삭제·수정)만 표시하고 서식 및 단순 순서 이동을 숨깁니다.",
  },
  {
    id: "word_sentence",
    label: "Word/Sentence",
    hint: "단어·문장 범위의 실질 변경 단위만 표시합니다.",
  },
  {
    id: "structure",
    label: "Structure",
    hint: "섹션·블록 구조 변경 및 재배치(reorder) 단위만 표시합니다.",
  },
  {
    id: "hide_format",
    label: "Hide Format",
    hint: "서식 전용 노이즈만 숨기고 구조 재배치를 포함한 변경을 표시합니다.",
  },
];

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

function resolveVerdictTone(
  adoptionAllowed: boolean,
  result: string,
): StatusBadgeTone {
  if (adoptionAllowed) return "pass";
  if (result === "Tie") return "neutral";
  return "warn";
}

function resolveRunStatusTone(status: string): StatusBadgeTone {
  if (status === "passed") return "pass";
  if (status === "env_failed") return "warn";
  return "fail";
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
  initialPrimaryTab = "diff",
  initialInspectSection = "verdicts",
  initialSpineOpen,
}) => {
  const [noiseFilter, setNoiseFilter] = useState<DiffNoiseFilter>("substantive");
  const [selectedDiffFile, setSelectedDiffFile] = useState<string>("");
  const [primaryTab, setPrimaryTab] =
    useState<TimelinePrimaryTab>(initialPrimaryTab);
  const [inspectSection, setInspectSection] =
    useState<TimelineInspectSection>(initialInspectSection);
  const [spineOpen, setSpineOpen] = useState<boolean>(
    () => initialSpineOpen ?? selectedChangeUnitSeq !== null,
  );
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
    if (
      fileDiffs.length > 0 &&
      !fileDiffs.some((f) => f.path === selectedDiffFile)
    ) {
      setSelectedDiffFile(fileDiffs[0].path);
    }
  }, [fileDiffs, selectedDiffFile]);

  // Auto-open Change-Unit Spine drawer and sync diffed file when a change unit is selected
  useEffect(() => {
    if (selectedChangeUnitSeq !== null) {
      setSpineOpen(true);
      if (bundle) {
        const matched = bundle.changeUnits.find(
          (u) => u.seq === selectedChangeUnitSeq,
        );
        if (matched && fileDiffs.some((fd) => fd.path === matched.file)) {
          setSelectedDiffFile(matched.file);
        }
      }
    }
  }, [selectedChangeUnitSeq, bundle, fileDiffs]);

  // Mount real CodeMirror 6 MergeView (@codemirror/merge) WITH strict CSP style nonce (N-03)
  useEffect(() => {
    if (primaryTab !== "diff" || !bundle || loading || Boolean(error)) {
      return;
    }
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
  }, [
    aContent,
    bContent,
    primaryFileDiff?.path,
    Boolean(bundle),
    loading,
    Boolean(error),
    primaryTab,
  ]);

  const visibleUnits = useMemo(
    () => filterChangeUnits(bundle?.changeUnits ?? [], noiseFilter),
    [bundle?.changeUnits, noiseFilter],
  );

  const firstDivergenceStep =
    divergence?.firstDivergenceStep ?? bundle?.firstDivergenceStep ?? 0;

  // Dynamic causal change-unit jump (ZERO hardcoded #3!)
  const causalUnitSeq = useMemo(() => {
    if (
      divergence?.linkedChangeUnitSeqs &&
      divergence.linkedChangeUnitSeqs.length > 0
    ) {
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
  const runsCount = experimentDetail?.runs.length ?? 0;

  const confoundWarnings = useMemo(() => {
    const set = new Set<string>([
      ...(experimentDetail?.confoundWarnings ?? []),
      ...(bundle?.verdictDelta?.confoundWarnings ?? []),
    ]);
    return Array.from(set);
  }, [
    experimentDetail?.confoundWarnings,
    bundle?.verdictDelta?.confoundWarnings,
  ]);

  const envFailuresTotal =
    experimentDetail?.envFailures ??
    verdicts.reduce((acc, v) => acc + v.envFailures, 0);

  const handleTriggerExport = async (format: "csv" | "json" | "html") => {
    if (!activeExperimentId) return;
    if (format === "html" && !htmlExportAllowed) return;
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
      lines.join("\n") || "Diff & Timeline 분석 메모",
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
    const emptyActiveTab =
      primaryTab === "placement" ? "placement" : "overview";
    const emptyTabs: UnderlineTabItem[] = [
      {
        id: "overview",
        label: "Overview",
        testId: "timeline-tab-overview",
      },
      {
        id: "placement",
        label: "Placement Debugger",
        testId: "timeline-tab-placement",
      },
    ];

    return (
      <div className="main-stage" data-testid="synced-diff-empty">
        <div className="stage-header">
          <div className="stage-header-group">
            <StatusBadge
              tone="info"
              mono
              title="두 프롬프트 버전의 변경 단위와 에이전트 실행 궤적 분기점을 동기화해 비교합니다."
            >
              Timeline
            </StatusBadge>
            <h2 className="type-heading">Diff &amp; Timeline</h2>
          </div>
        </div>

        <div
          className="tab-strip"
          data-zone="timeline"
          data-testid="timeline-primary-tabs"
        >
          <UnderlineTabs
            tabs={emptyTabs}
            activeId={emptyActiveTab}
            onSelect={(id) =>
              setPrimaryTab(id === "placement" ? "placement" : "diff")
            }
            accent="teal"
            ariaLabel="Diff and Timeline empty-state navigation"
          />
        </div>

        <div className="stage-scroll stack-md">
          {emptyActiveTab === "placement" ? (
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
                <h3 className="type-heading">
                  프롬프트 변경과 실행 분기점 동기화 비교
                </h3>
                <StatusBadge tone="neutral" mono>
                  Change-Unit Diff
                </StatusBadge>
                <StatusBadge tone="neutral" mono>
                  Dual-Lane Divergence
                </StatusBadge>
                <StatusBadge tone="neutral" mono>
                  Fisher &amp; Blind Vote
                </StatusBadge>
              </div>

              <p className="prose">
                아직 비교할 버전 쌍이나 A/B 실험 기록이 없습니다. 에디터에서 새 버전을
                저장하고 A/B 비교를 실행하면 문장·구조 Diff, 에이전트 행동 분기
                타임라인, 통계 판정이 한 화면에서 연결됩니다.
              </p>

              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  onClick={() => onOpenPlaygroundCompare?.()}
                  data-testid="empty-open-playground-compare"
                  title="A/B Lab에서 두 프롬프트 버전을 비교 실행합니다"
                >
                  <IconSparkles size={14} />
                  <span>A/B 비교 실험 열기</span>
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setPrimaryTab("placement")}
                  data-testid="empty-open-placement-debugger"
                  title="단일 프롬프트의 문단 배치 민감도(Primacy/Middle/Recency)를 분석합니다"
                >
                  <IconPlacement size={14} />
                  <span>Placement Debugger 열기</span>
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    );
  }

  const topVerdict = verdicts[0];
  const versionPairLabel = `${bundle.aVersionId.slice(0, 6)} → ${bundle.bVersionId.slice(0, 6)}`;
  const primaryTabs: UnderlineTabItem[] = [
    {
      id: "diff",
      label: "Synced Diff",
      badge: visibleUnits.length,
      testId: "timeline-tab-diff",
    },
    {
      id: "timeline",
      label: "Execution Timeline",
      badge: firstDivergenceStep > 0 ? `#${firstDivergenceStep}` : undefined,
      testId: "timeline-tab-execution",
    },
    {
      id: "inspect",
      label: "Verdicts & Runs",
      badge:
        verdicts.length > 0
          ? verdicts.length
          : runsCount > 0
            ? runsCount
            : undefined,
      testId: "timeline-tab-inspect",
    },
    {
      id: "placement",
      label: "Placement Debugger",
      testId: "timeline-tab-placement",
    },
  ];

  return (
    <div className="main-stage" data-testid="synced-diff-timeline-view">
      {/* Crisp Single-Line Header: Title + Version-Pair Chip + Verdict + Grouped Actions */}
      <div className="stage-header">
        <div className="stage-header-group">
          <h2 className="type-heading">Diff &amp; Timeline</h2>
          <StatusBadge
            tone="info"
            mono
            testId="timeline-version-pair-chip"
            title={`비교 버전 쌍: Arm A (${bundle.aVersionId.slice(0, 8)}) → Arm B (${bundle.bVersionId.slice(0, 8)})`}
          >
            {versionPairLabel}
          </StatusBadge>

          {topVerdict && (
            <StatusBadge
              tone={resolveVerdictTone(
                topVerdict.adoptionAllowed,
                topVerdict.result,
              )}
              dot
              mono
              testId="timeline-verdict-badge"
              title={`Fisher 정확 검정 판정: ${topVerdict.result} · Arm A ${topVerdict.kA}/${topVerdict.nA} vs Arm B ${topVerdict.kB}/${topVerdict.nB} · p=${topVerdict.fisherP.toFixed(4)} · 채택=${topVerdict.adoptionAllowed ? "allowed" : "hold"}`}
            >
              {topVerdict.result} · A:{topVerdict.kA}/{topVerdict.nA} B:
              {topVerdict.kB}/{topVerdict.nB} (p=
              {topVerdict.fisherP.toFixed(3)})
            </StatusBadge>
          )}

          {envFailuresTotal > 0 && (
            <StatusBadge
              tone="warn"
              mono
              title="환경 장애(env_failed)는 프롬프트 실패율 통계에서 엄격히 분리됩니다."
            >
              env_failed: {envFailuresTotal}
            </StatusBadge>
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
                title="이 실험의 분기점과 판정 결과를 근거로 에디터에서 AI 개선안을 생성합니다"
              >
                <IconSparkles size={13} />
                <span>AI 최적화</span>
              </button>
              <button
                type="button"
                className="btn btn-sm"
                onClick={handleSaveFinding}
                data-testid="timeline-save-playbook-btn"
                title="현재 버전 비교·판정·선택된 변경 단위 요약을 플레이북 인사이트 노트로 저장합니다"
              >
                <IconPlaybook size={13} />
                <span>
                  {playbookSavedFlash ? "기록됨 ✓" : "플레이북 저장"}
                </span>
              </button>
            </>
          ) : (
            onOpenPlaygroundCompare && (
              <button
                type="button"
                className="btn btn-sm"
                onClick={onOpenPlaygroundCompare}
                title="A/B Lab에서 두 프롬프트 버전을 비교 실행합니다"
              >
                <IconSparkles size={13} />
                <span>A/B 비교 실행</span>
              </button>
            )
          )}

          <select
            aria-label="Export experiment results"
            data-testid="timeline-export-select"
            className="select-control select-compact"
            value=""
            disabled={!activeExperimentId || exportBusy !== null}
            title={
              !activeExperimentId
                ? "내보낼 실험을 먼저 선택하세요"
                : htmlExportAllowed
                  ? "실험 결과를 CSV, JSON, 또는 정적 HTML 리포트로 내보냅니다"
                  : `CSV/JSON 내보내기 가능 (정적 HTML 리포트는 shareable 등급에서만 허용됨 · 현재: ${resolvedDataClass})`
            }
            onChange={(e) => {
              const fmt = e.target.value;
              if (fmt === "csv" || fmt === "json" || fmt === "html") {
                void handleTriggerExport(fmt);
              }
            }}
          >
            <option value="" disabled>
              {exportBusy
                ? `Export (${exportBusy.toUpperCase()}...)`
                : "Export ▾"}
            </option>
            <option value="csv">CSV (.csv)</option>
            <option value="json">JSON (.json)</option>
            <option value="html" disabled={!htmlExportAllowed}>
              {htmlExportAllowed
                ? "HTML Report (.html)"
                : `HTML (${resolvedDataClass} 제한)`}
            </option>
          </select>

          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!activeExperimentId}
            onClick={onOpenBlindVote}
            data-testid="timeline-blind-vote-btn"
            title="Arm A/B와 버전 라벨을 숨기고 좌·우 무작위 순서로 결과물만 비교하는 블라인드 쌍대 투표를 엽니다"
          >
            <span>Blind Vote</span>
          </button>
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

      {/* Clean 4-Tab Underline Navigation */}
      <div
        className="tab-strip"
        data-zone="timeline"
        data-testid="timeline-primary-tabs"
      >
        <UnderlineTabs
          tabs={primaryTabs}
          activeId={primaryTab}
          onSelect={(id) => setPrimaryTab(id as TimelinePrimaryTab)}
          accent="teal"
          ariaLabel="Timeline primary workspace tabs"
        />
      </div>

      {/* Active Primary Tab Shell */}
      <div className="timeline-v2-shell">
        {/* Primary Tab 1: Synced Diff (Full-Width MergeView + Toggleable Change-Unit Spine Drawer) */}
        {primaryTab === "diff" && (
          <>
            <div className="filter-bar">
              <div
                className="filter-group"
                role="group"
                aria-label="Change unit noise filter"
              >
                <span className="type-micro muted">변경 필터:</span>
                {NOISE_FILTER_ITEMS.map(({ id, label, hint }) => (
                  <button
                    key={id}
                    type="button"
                    className={`filter-chip${noiseFilter === id ? " active" : ""}`}
                    onClick={() => setNoiseFilter(id)}
                    title={hint}
                    data-testid={`timeline-noise-filter-${id}`}
                  >
                    {label}
                  </button>
                ))}
              </div>

              <div className="row-inline">
                {fileDiffs.length > 1 ? (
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
                ) : (
                  primaryFileDiff && (
                    <StatusBadge tone="neutral" mono>
                      {primaryFileDiff.path}
                    </StatusBadge>
                  )
                )}

                {firstDivergenceStep > 0 && (
                  <button
                    type="button"
                    className="filter-chip mono"
                    onClick={() => setPrimaryTab("timeline")}
                    title="클릭하여 Execution Timeline의 최초 행동 분기점으로 이동합니다"
                  >
                    Divergence #{firstDivergenceStep} →
                  </button>
                )}

                <button
                  type="button"
                  className={`btn btn-sm${spineOpen ? " active" : ""}`}
                  aria-expanded={spineOpen}
                  data-testid="timeline-toggle-spine-btn"
                  onClick={() => setSpineOpen((prev) => !prev)}
                  title="문장·단어·구조 변경 단위(Change-Unit Spine) 사이드 드로어를 여닫습니다"
                >
                  <span>Change Units ({visibleUnits.length})</span>
                </button>
              </div>
            </div>

            <div
              className="timeline-diff-workspace"
              data-spine-open={spineOpen ? "true" : "false"}
            >
              <div className="timeline-merge-pane">
                <div
                  ref={mergeContainerRef}
                  className="cm-host cm-merge-host"
                  data-testid="cm6-merge-view"
                />
              </div>

              {spineOpen && (
                <aside
                  className="timeline-spine-drawer"
                  data-testid="timeline-spine-drawer"
                  aria-label="Change unit spine"
                >
                  <div className="row-between">
                    <span
                      className="type-micro mono muted"
                      title="+ 추가, - 삭제, ~ 수정, ⇅ 순서 변경, · 서식 변경"
                    >
                      CHANGE UNITS ({visibleUnits.length}/
                      {bundle.changeUnits.length})
                    </span>
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      aria-label="Close change units drawer"
                      onClick={() => setSpineOpen(false)}
                      title="변경 단위 드로어 닫기"
                    >
                      <span>닫기</span>
                    </button>
                  </div>

                  {visibleUnits.length === 0 ? (
                    <p className="type-micro muted">
                      No change units match this filter.
                    </p>
                  ) : (
                    visibleUnits.map((unit) => {
                      const isSelected = selectedChangeUnitSeq === unit.seq;
                      return (
                        <button
                          key={`${unit.file}-${unit.seq}`}
                          type="button"
                          className={`spine-detent${isSelected ? " active" : ""}`}
                          data-testid={`timeline-spine-unit-${unit.seq}`}
                          onClick={() => {
                            setSpineOpen(true);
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
              )}
            </div>
          </>
        )}

        {/* Primary Tab 2: Execution Timeline (Dual-Lane Decision Timeline + Divergence Summary) */}
        {primaryTab === "timeline" && (
          <div className="stage-scroll">
            <section className="stack-md">
              <div className="row-between">
                <div className="row-inline">
                  <h3
                    className="type-heading"
                    title="Arm A와 Arm B의 실행 스텝을 턴 단위로 정렬해 선택이 처음 달라진 분기점을 추적합니다."
                  >
                    Dual-Lane Decision Timeline
                  </h3>
                  {firstDivergenceStep > 0 && (
                    <StatusBadge
                      tone="warn"
                      dot
                      mono
                      title="Arm A와 Arm B가 처음 다른 행동을 선택한 스텝"
                    >
                      First Divergence: Step #{firstDivergenceStep}
                    </StatusBadge>
                  )}
                </div>

                {causalUnitSeq !== null && firstDivergenceStep > 0 && (
                  <button
                    type="button"
                    className="btn btn-sm"
                    data-testid="timeline-jump-causal-unit-btn"
                    onClick={() => {
                      onSelectChangeUnit(causalUnitSeq);
                      setSpineOpen(true);
                      setPrimaryTab("diff");
                    }}
                    title="최초 행동 분기와 연결된 프롬프트 변경 단위(Change Unit)를 Synced Diff 드로어에서 엽니다"
                  >
                    <span>Jump to Matched Change Unit (#{causalUnitSeq})</span>
                  </button>
                )}
              </div>

              {divergence && divergence.alignedSteps.length > 0 ? (
                <div className="dual-lane-grid" data-testid="dual-lane-timeline">
                  <div className="dual-lane-header">
                    <span>Step</span>
                    <span>Arm A ({divergence.armARunId.slice(0, 8)})</span>
                    <span>Arm B ({divergence.armBRunId.slice(0, 8)})</span>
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
                            <span className="type-micro mono muted">
                              {step.kind}
                            </span>
                            {isDiv && (
                              <span className="divergence-tag">
                                First Divergence
                              </span>
                            )}
                          </div>
                          <p className="prose">{step.summary}</p>
                        </div>

                        <span className="mono type-micro muted">
                          T{step.turnSeq} · {step.durationMs}ms · {step.tokens}{" "}
                          tok
                        </span>
                      </button>
                    );
                  })}
                </div>
              ) : (
                <div className="empty-state-box">
                  <p className="prose">
                    이 버전 쌍에 대해 기록된 A/B 실행 궤적이 아직 없습니다. A/B
                    비교 실험을 실행하면 턴별 행동 분기점(Divergence)이 여기에
                    표시됩니다.
                  </p>
                  {onOpenPlaygroundCompare && (
                    <div className="row-inline">
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        onClick={onOpenPlaygroundCompare}
                      >
                        <IconSparkles size={13} />
                        <span>A/B 비교 실험 열기</span>
                      </button>
                    </div>
                  )}
                </div>
              )}
            </section>
          </div>
        )}

        {/* Primary Tab 3: Verdicts & Runs (Grouped Sub-Selector for Verdicts | Runs | Output | Context) */}
        {primaryTab === "inspect" && (
          <>
            <div
              className="filter-bar"
              data-testid="timeline-inspect-subtabs"
            >
              <div
                className="filter-group"
                role="tablist"
                aria-label="Verdicts and runs detail panels"
              >
                {(
                  [
                    ["verdicts", `Verdicts (${verdicts.length})`],
                    ["runs", `Runs (${runsCount})`],
                    ["output", "Output"],
                    ["context", `Context (${bundle.contextDeltas.length})`],
                  ] as const
                ).map(([sectionId, sectionLabel]) => {
                  const isActive = inspectSection === sectionId;
                  return (
                    <button
                      key={sectionId}
                      type="button"
                      role="tab"
                      aria-selected={isActive}
                      className={`filter-chip${isActive ? " active" : ""}`}
                      data-testid={`timeline-inspect-${sectionId}`}
                      onClick={() => setInspectSection(sectionId)}
                    >
                      {sectionLabel}
                    </button>
                  );
                })}
              </div>

              <div className="row-inline">
                <span className="mono type-micro muted">
                  env_failures: {envFailuresTotal}
                </span>
              </div>
            </div>

            <div className="stage-scroll stack-md">
              {/* Sub-panel 1: Full Case × Grader Verdict Matrix */}
              {inspectSection === "verdicts" && (
                <section className="stack-md">
                  <div className="row-between">
                    <h3
                      className="type-heading"
                      title="각 테스트 케이스·채점기별 통과율(k/N)과 양측 Fisher 정확 검정 유의확률(p-value) 판정표입니다."
                    >
                      Case × Grader Verdict Matrix (Fisher Exact)
                    </h3>
                    {activeExperimentId && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={onOpenBlindVote}
                        title="블라인드 쌍대 투표 열기"
                      >
                        <span>Blind Vote 열기</span>
                      </button>
                    )}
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
                            <td className="mono type-micro">
                              {v.caseId.slice(0, 12)}
                            </td>
                            <td className="mono type-micro">
                              {v.graderId || "overall"}
                            </td>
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
                            <td className="mono tnum">
                              {v.fisherP.toFixed(4)}
                            </td>
                            <td className="mono type-micro">
                              <StatusBadge
                                tone={v.adoptionAllowed ? "pass" : "warn"}
                                mono
                              >
                                {v.adoptionAllowed ? "allowed" : "hold"}
                              </StatusBadge>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </section>
              )}

              {/* Sub-panel 2: Runs, Grader Results & Behaviour Events (F-10, F-12) */}
              {inspectSection === "runs" && (
                <section className="stack-md">
                  <div className="split-2">
                    <div className="stack-sm">
                      <h3 className="type-heading">
                        Experiment Runs ({runsCount})
                      </h3>
                      {!experimentDetail || runsCount === 0 ? (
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
                                  <StatusBadge
                                    tone={resolveRunStatusTone(run.status)}
                                    mono
                                  >
                                    {run.status}
                                  </StatusBadge>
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
                            <span className="kv-val mono">
                              {activeRunDetail.id}
                            </span>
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
                              Grader Results (
                              {activeRunDetail.graderResults.length})
                            </span>
                            {activeRunDetail.graderResults.length === 0 ? (
                              <span className="type-micro muted">
                                None recorded.
                              </span>
                            ) : (
                              activeRunDetail.graderResults.map((gr, idx) => (
                                <div key={idx} className="hairline-row stack-sm">
                                  <div className="row-between mono type-micro">
                                    <strong>{gr.graderId}</strong>
                                    <StatusBadge
                                      tone={
                                        gr.result === "pass" ? "pass" : "fail"
                                      }
                                      mono
                                    >
                                      {gr.result}
                                    </StatusBadge>
                                  </div>
                                  <p className="type-micro secondary">
                                    {gr.reason}
                                  </p>
                                </div>
                              ))
                            )}
                          </div>

                          <div className="stack-sm">
                            <span className="type-micro muted">
                              Behaviour Events (
                              {activeRunDetail.behaviourEvents.length})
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

              {/* Sub-panel 3: Output & Artifact Diff (F-14, N-10) */}
              {inspectSection === "output" && (
                <section className="stack-md">
                  {bundle.replyDiff ? (
                    <div className="split-2">
                      <div className="stack-sm">
                        <h3 className="type-heading">
                          Arm A Reply ({bundle.replyDiff.aRunId.slice(0, 8)})
                        </h3>
                        <pre className="code-block">
                          {bundle.replyDiff.aText}
                        </pre>
                      </div>
                      <div className="stack-sm">
                        <h3 className="type-heading">
                          Arm B Reply ({bundle.replyDiff.bRunId.slice(0, 8)})
                        </h3>
                        <pre className="code-block">
                          {bundle.replyDiff.bText}
                        </pre>
                      </div>
                    </div>
                  ) : (
                    <p className="prose muted">
                      No paired run reply diff available for this version pair
                      yet.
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

              {/* Sub-panel 4: Per-Turn Outbound Context Deltas (F-47) */}
              {inspectSection === "context" && (
                <section className="stack-md">
                  <h3 className="type-heading">
                    Per-Turn Outbound Context Deltas
                  </h3>
                  {bundle.contextDeltas.length === 0 ? (
                    <p className="prose muted">
                      No paired context turn deltas recorded for this comparison
                      yet.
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
                                sys:{td.systemPromptChanged ? "changed" : "same"}{" "}
                                · tools:{td.toolsChanged ? "changed" : "same"}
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
          </>
        )}

        {/* Primary Tab 4: Structural Placement & Positional Impact Debugger (F-51) */}
        {primaryTab === "placement" && (
          <div className="stage-scroll stack-md">
            <PlacementDebuggerPanel
              client={client}
              projectId={projectId}
              activeVersionId={
                activeVersionId ?? bundle.bVersionId ?? bundle.aVersionId
              }
              activeFilePath={
                activeFilePath || primaryFileDiff?.path || "SKILL.md"
              }
              fallbackText={bContent || aContent || undefined}
              onSweepVersionsCreated={onSweepVersionsCreated}
            />
          </div>
        )}
      </div>
    </div>
  );
};
