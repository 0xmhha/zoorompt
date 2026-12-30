import React, { useState } from "react";
import type { GraderSpecInput } from "../../api/client";
import type {
  CaseDTO,
  EstimateResultDTO,
  ExperimentSummaryDTO,
  ProjectDTO,
  QuickCompareResponseDTO,
  ScenarioDTO,
  VersionDTO,
} from "../../api/schemas";
import {
  StatusBadge,
  type StatusBadgeTone,
  UnderlineTabs,
} from "../../components/atoms";
import { IconAgent, IconSparkles } from "../../components/Icons";
import type {
  EffortLevel,
  RunnerHarnessMode,
} from "../../state/workspaceReducer";

export type PlaygroundModeTab = "quick" | "advanced";
export type PlaygroundAdvancedDomain =
  | "case"
  | "scenario"
  | "eval-import"
  | "formal-builder";

const QUICK_COMPARE_REPEAT_OPTIONS: { value: number; label: string }[] = [
  { value: 1, label: "1회" },
  { value: 2, label: "2회" },
  { value: 3, label: "3회" },
  { value: 5, label: "5회 통계" },
];

const ADVANCED_DOMAINS: { id: PlaygroundAdvancedDomain; label: string }[] = [
  { id: "case", label: "케이스 추가" },
  { id: "scenario", label: "멀티턴 시나리오" },
  { id: "eval-import", label: "Eval 폴더 Import" },
  { id: "formal-builder", label: "다중 케이스 실험 생성 (Formal Builder)" },
];

function versionDisplayLabel(version: VersionDTO, index: number): string {
  return version.lineage[0]?.label || `v${index + 1}`;
}

function resolveVersionLabel(versions: VersionDTO[], versionId: string): string {
  const idx = versions.findIndex((v) => v.id === versionId);
  if (idx >= 0) {
    return `${versionDisplayLabel(versions[idx], idx)} (${versionId.slice(0, 6)})`;
  }
  return versionId.slice(0, 8);
}

function summarizeVersionFiles(version: VersionDTO | undefined): string {
  if (!version) return "버전 없음";
  const count = version.files?.length ?? 0;
  const firstPath = version.files?.[0]?.path;
  const origin = version.lineage[0]?.originKind ?? version.kind;
  if (count === 0) return `${origin} · ${version.id.slice(0, 8)}`;
  return `${count} file${count > 1 ? "s" : ""} (${firstPath}${count > 1 ? ` +${count - 1}` : ""}) · ${origin}`;
}

function formatExperimentStatusTone(
  status: ExperimentSummaryDTO["status"],
): StatusBadgeTone {
  if (status === "completed") return "pass";
  if (status === "running" || status === "paused_cost_cap") return "warn";
  if (status === "cancelled") return "fail";
  return "neutral";
}

export interface FisherPowerSummary {
  minPValue: number;
  poweredFor05: boolean;
  estimatedRuns: number;
  estimatedCostUsd: number;
}

export interface ABLabComparePaneProps {
  project: ProjectDTO;
  versions: VersionDTO[];
  cases: CaseDTO[];
  casesWithMessage: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  externalDisabled: boolean;
  quickCompareRef?: React.RefObject<HTMLElement | null>;
  initialPlaygroundTab?: PlaygroundModeTab;
  initialAdvancedDomain?: PlaygroundAdvancedDomain;
  // Quick A/B state & handlers
  qcAVersionId: string;
  qcBVersionId: string;
  qcPrompt: string;
  qcCriteria: string;
  qcRepeats: number;
  qcCostCap: string;
  qcBusy: boolean;
  qcError: string | null;
  qcLastResult: QuickCompareResponseDTO | null;
  qcPower: FisherPowerSummary;
  canStartQuickAB: boolean;
  onQcAVersionChange: (id: string) => void;
  onQcBVersionChange: (id: string) => void;
  onQcPromptChange: (prompt: string) => void;
  onQcCriteriaChange: (criteria: string) => void;
  onQcRepeatsChange: (repeats: number) => void;
  onQcCostCapChange: (cap: string) => void;
  onLaunchQuickCompare: (e: React.FormEvent) => void;
  // Experiment grid actions
  resumeCapByExp: Record<string, string>;
  onResumeCapChange: (expId: string, cap: string) => void;
  onStartExperiment: (expId: string) => Promise<void>;
  onResumeExperiment: (expId: string, newCostCap: number) => Promise<void>;
  onCancelExperiment: (expId: string) => Promise<void>;
  onNavigateToExperiment?: (experimentId: string) => void;
  // Advanced builders: Case, Scenario, Eval Folder, Formal Builder
  onCreateCase: (input: {
    name?: string;
    message?: string;
    scenarioId?: string;
    graders?: GraderSpecInput[];
    files?: { path: string; content: string }[];
    evalFolder?: string;
  }) => Promise<void>;
  onSaveScenario: (
    name: string,
    turns: { role: string; content: string }[],
    runId?: string,
  ) => Promise<void>;
  onReplayScenarioInEditor: (scenarioId: string) => void;
  expName: string;
  expAId: string;
  expBId: string;
  expRepeats: number;
  expCostCap: string;
  expCriteria: string;
  expError: string | null;
  expPower: FisherPowerSummary;
  estimateResult: EstimateResultDTO | null;
  estimateBusy: boolean;
  onExpNameChange: (name: string) => void;
  onExpAIdChange: (id: string) => void;
  onExpBIdChange: (id: string) => void;
  onExpRepeatsChange: (repeats: number) => void;
  onExpCostCapChange: (cap: string) => void;
  onExpCriteriaChange: (criteria: string) => void;
  onRunEstimate: () => void;
  onCreateExperimentSubmit: (e: React.FormEvent) => void;
  // Navigation
  onBackToEditor: () => void;
  onRequestNewVersionInEditor: () => void;
  onOpenAgentCenter?: () => void;
}

export const ABLabComparePane: React.FC<ABLabComparePaneProps> = ({
  project,
  versions,
  cases,
  casesWithMessage,
  scenarios,
  experiments,
  selectedRunner,
  selectedModel,
  selectedMode,
  selectedEffort,
  externalDisabled,
  quickCompareRef,
  initialPlaygroundTab = "quick",
  initialAdvancedDomain = "case",
  qcAVersionId,
  qcBVersionId,
  qcPrompt,
  qcCriteria,
  qcRepeats,
  qcCostCap,
  qcBusy,
  qcError,
  qcLastResult,
  qcPower,
  canStartQuickAB,
  onQcAVersionChange,
  onQcBVersionChange,
  onQcPromptChange,
  onQcCriteriaChange,
  onQcRepeatsChange,
  onQcCostCapChange,
  onLaunchQuickCompare,
  resumeCapByExp,
  onResumeCapChange,
  onStartExperiment,
  onResumeExperiment,
  onCancelExperiment,
  onNavigateToExperiment,
  onCreateCase,
  onSaveScenario,
  onReplayScenarioInEditor,
  expName,
  expAId,
  expBId,
  expRepeats,
  expCostCap,
  expCriteria,
  expError,
  expPower,
  estimateResult,
  estimateBusy,
  onExpNameChange,
  onExpAIdChange,
  onExpBIdChange,
  onExpRepeatsChange,
  onExpCostCapChange,
  onExpCriteriaChange,
  onRunEstimate,
  onCreateExperimentSubmit,
  onBackToEditor,
  onRequestNewVersionInEditor,
  onOpenAgentCenter,
}) => {
  const [activeTab, setActiveTab] =
    useState<PlaygroundModeTab>(initialPlaygroundTab);
  const [advancedDomain, setAdvancedDomain] =
    useState<PlaygroundAdvancedDomain>(initialAdvancedDomain);

  // Case builder local form state
  const [newCaseName, setNewCaseName] = useState("");
  const [newCaseMessage, setNewCaseMessage] = useState("");
  const [newCaseScenarioId, setNewCaseScenarioId] = useState("");
  const [newCaseFilePath, setNewCaseFilePath] = useState("");
  const [newCaseFileContent, setNewCaseFileContent] = useState("");
  const [graders, setGraders] = useState<GraderSpecInput[]>([]);
  const [graderId, setGraderId] = useState("check-output");
  const [graderKind, setGraderKind] =
    useState<GraderSpecInput["kind"]>("regex");
  const [graderParam, setGraderParam] = useState("");
  const [evalFolder, setEvalFolder] = useState("");
  const [caseBusy, setCaseBusy] = useState(false);

  // Scenario builder local form state
  const [draftScenarioName, setDraftScenarioName] = useState(
    "multi-turn-scenario",
  );
  const [draftScenarioTurnsText, setDraftScenarioTurnsText] = useState("");
  const [scenarioBusy, setScenarioBusy] = useState(false);

  const qcAVersion = versions.find((v) => v.id === qcAVersionId);
  const qcBVersion = versions.find((v) => v.id === qcBVersionId);

  const handleAddGrader = () => {
    const cleanId = graderId.trim();
    if (!cleanId) return;
    let config: Record<string, unknown> = {};
    switch (graderKind) {
      case "regex":
        config = { pattern: graderParam.trim() || ".*" };
        break;
      case "file":
        config = { path: graderParam.trim() || "report.html", mustExist: true };
        break;
      case "behaviour":
        config = { forbidKind: graderParam.trim() || "install_attempt" };
        break;
      case "llm":
        config = {
          rubric: graderParam.trim() || "Output fulfills prompt constraints.",
        };
        break;
      case "plugin":
        config = { pluginId: graderParam.trim() };
        break;
    }
    setGraders((prev) => [
      ...prev.filter((g) => g.id !== cleanId),
      { id: cleanId, kind: graderKind, config },
    ]);
    setGraderId(`grader-${graders.length + 2}`);
    setGraderParam("");
  };

  const handleCaseSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!newCaseName.trim()) return;
    if (!newCaseMessage.trim() && !newCaseScenarioId) return;
    setCaseBusy(true);
    void onCreateCase({
      name: newCaseName.trim(),
      message: newCaseScenarioId ? undefined : newCaseMessage.trim(),
      scenarioId: newCaseScenarioId || undefined,
      files: newCaseFilePath.trim()
        ? [{ path: newCaseFilePath.trim(), content: newCaseFileContent }]
        : undefined,
      graders: graders.length > 0 ? graders : undefined,
    })
      .then(() => {
        setNewCaseName("");
        setNewCaseMessage("");
        setNewCaseScenarioId("");
        setNewCaseFilePath("");
        setNewCaseFileContent("");
        setGraders([]);
      })
      .finally(() => setCaseBusy(false));
  };

  const handleScenarioCreateSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const lines = draftScenarioTurnsText
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
    if (lines.length === 0) return;
    setScenarioBusy(true);
    void onSaveScenario(
      draftScenarioName.trim() || "scenario",
      lines.map((content) => ({ role: "user", content })),
    )
      .then(() => {
        setDraftScenarioTurnsText("");
      })
      .finally(() => setScenarioBusy(false));
  };

  return (
    <div className="main-stage" data-testid="playground-ab-lab">
      {/* Crisp 1-line A/B Lab Header */}
      <header className="stage-header ab-lab-header">
        <div className="stage-header-group minw-0">
          <span className="zone-header-badge" data-zone="playground">
            A/B Lab
          </span>
          <h2 className="type-heading editor-title-truncate">
            A/B 비교 실험실
          </h2>
          <span className="type-micro mono muted">
            {project.name} · {versions.length} versions · {experiments.length}{" "}
            experiments
          </span>
        </div>

        <div className="stage-header-group">
          <span
            className="mode-chip"
            title="동일 실험의 Arm A와 B는 같은 실행 모드로 인터리빙 실행됩니다"
          >
            <IconAgent size={12} />
            <strong>{selectedRunner}</strong>
            <span>
              · {selectedModel} · {selectedMode}
            </span>
          </span>
          {onOpenAgentCenter && (
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="AI 에이전트 변경"
              onClick={onOpenAgentCenter}
            >
              <span>변경</span>
            </button>
          )}
          <button
            type="button"
            className="btn btn-sm"
            data-testid="ab-back-to-editor-btn"
            onClick={onBackToEditor}
          >
            <span>Editor로 돌아가기</span>
          </button>
        </div>
      </header>

      {/* Clean UnderlineTabs (zone="playground") */}
      <div
        className="ab-mode-tabs-bar"
        data-zone="playground"
        data-testid="playground-mode-tabs"
      >
        <UnderlineTabs
          accent="blue"
          ariaLabel="A/B 실험실 모드"
          activeId={activeTab}
          onSelect={(id) => setActiveTab(id as PlaygroundModeTab)}
          tabs={[
            {
              id: "quick",
              label: "Quick A/B 비교",
              badge: experiments.length > 0 ? experiments.length : undefined,
              testId: "playground-tab-quick",
            },
            {
              id: "advanced",
              label: "다중 케이스 & 시나리오",
              badge:
                cases.length + scenarios.length > 0
                  ? cases.length + scenarios.length
                  : undefined,
              testId: "playground-tab-advanced",
            },
          ]}
        />
      </div>

      <div className="ab-lab-v2-scroll">
        {activeTab === "quick" ? (
          <>
            {versions.length < 2 && (
              <section
                className="ui-card row-between ab-need-v2-banner"
                data-testid="playground-need-v2-banner"
              >
                <span className="type-micro secondary">
                  A/B 비교에는 최소 2개의 불변 버전이 필요합니다. Editor에서 새
                  버전을 저장하거나 AI 개선을 실행해 주세요.
                </span>
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  onClick={onRequestNewVersionInEditor}
                >
                  <IconSparkles size={13} />
                  <span>Editor에서 새 버전 만들기</span>
                </button>
              </section>
            )}

            {/* Quick A/B Compare Runner */}
            <section
              ref={quickCompareRef}
              className="ui-card stack-md quick-compare-card"
              data-testid="playground-ab-runner"
              aria-label="Quick A/B 비교"
            >
              <form className="stack-md" onSubmit={onLaunchQuickCompare}>
                {/* Version A vs Version B selector row */}
                <div className="ab-compare-grid">
                  <div className="ab-arm-card">
                    <div className="row-between">
                      <StatusBadge tone="neutral" mono>
                        Arm A (Base)
                      </StatusBadge>
                      <span className="type-micro mono muted">
                        {summarizeVersionFiles(qcAVersion)}
                      </span>
                    </div>
                    <select
                      aria-label="Arm A (Base) version"
                      className="select-control mono"
                      value={qcAVersionId}
                      onChange={(e) => onQcAVersionChange(e.target.value)}
                    >
                      {versions.map((v, i) => (
                        <option key={v.id} value={v.id}>
                          {versionDisplayLabel(v, i)} ({v.id.slice(0, 6)})
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="ab-arm-card">
                    <div className="row-between">
                      <StatusBadge tone="pass" mono>
                        Arm B (Candidate)
                      </StatusBadge>
                      <span className="type-micro mono muted">
                        {summarizeVersionFiles(qcBVersion)}
                      </span>
                    </div>
                    <select
                      aria-label="Arm B (Candidate) version"
                      className="select-control mono"
                      value={qcBVersionId}
                      onChange={(e) => onQcBVersionChange(e.target.value)}
                    >
                      {versions.map((v, i) => (
                        <option key={v.id} value={v.id}>
                          {versionDisplayLabel(v, i)} ({v.id.slice(0, 6)})
                        </option>
                      ))}
                    </select>
                  </div>
                </div>

                {/* Test Prompt + Criteria side-by-side inputs */}
                <div className="split-2">
                  <div className="stack-xs minw-0">
                    <div className="row-between">
                      <label
                        htmlFor="qc-prompt-input"
                        className="type-micro muted"
                      >
                        테스트 프롬프트 (Arm A / B 동일 입력)
                      </label>
                      {casesWithMessage.length > 0 && (
                        <select
                          aria-label="저장된 케이스에서 프롬프트 불러오기"
                          className="select-control select-compact mono"
                          value=""
                          onChange={(e) => {
                            const found = casesWithMessage.find(
                              (c) => c.id === e.target.value,
                            );
                            if (found?.message) {
                              onQcPromptChange(found.message);
                            }
                          }}
                        >
                          <option value="">저장된 케이스 불러오기</option>
                          {casesWithMessage.map((c) => (
                            <option key={c.id} value={c.id}>
                              {c.name}
                            </option>
                          ))}
                        </select>
                      )}
                    </div>
                    <textarea
                      id="qc-prompt-input"
                      className="textarea-control"
                      value={qcPrompt}
                      onChange={(e) => onQcPromptChange(e.target.value)}
                      placeholder="Arm A와 Arm B에 동일하게 실행할 사용자 요청..."
                    />
                  </div>

                  <div className="stack-xs minw-0">
                    <label
                      htmlFor="qc-criteria-input"
                      className="type-micro muted"
                      title="실험 시작 시 불변으로 잠겨 사후 끼워맞추기를 방지하는 판정 기준"
                    >
                      성공 기준 (Criteria · 시작 시 불변 잠금)
                    </label>
                    <textarea
                      id="qc-criteria-input"
                      className="textarea-control"
                      value={qcCriteria}
                      onChange={(e) => onQcCriteriaChange(e.target.value)}
                      placeholder="예: 출력 형식을 지키고 누락 없이 정확한 결과를 반환해야 함"
                    />
                  </div>
                </div>

                {/* Compact Repeats + Fisher Power Badge + Cost Cap Row */}
                <div className="row-between">
                  <div className="row-inline">
                    <span className="type-micro mono muted">반복:</span>
                    <div
                      className="filter-group"
                      role="radiogroup"
                      aria-label="A/B 비교 반복 횟수"
                    >
                      {QUICK_COMPARE_REPEAT_OPTIONS.map((opt) => (
                        <button
                          key={opt.value}
                          type="button"
                          role="radio"
                          aria-checked={qcRepeats === opt.value}
                          className={`filter-chip mono${qcRepeats === opt.value ? " active" : ""}`}
                          onClick={() => onQcRepeatsChange(opt.value)}
                        >
                          {opt.label}
                        </button>
                      ))}
                    </div>
                    <StatusBadge
                      tone={qcPower.poweredFor05 ? "pass" : "warn"}
                      mono
                      title="Fisher 정확 검정 최소 달성 가능 양측 p-value"
                    >
                      {qcPower.estimatedRuns} runs · Fisher min p ={" "}
                      {qcPower.minPValue}
                    </StatusBadge>
                  </div>

                  <label
                    className="row-inline type-micro mono"
                    title="누적 비용이 상한 도달 시 paused_cost_cap 상태로 자동 일시정지"
                  >
                    <span>상한 ($):</span>
                    <input
                      type="text"
                      aria-label="비교 실험 비용 상한 (USD)"
                      className="select-control select-compact mono editor-cost-input"
                      value={qcCostCap}
                      onChange={(e) => onQcCostCapChange(e.target.value)}
                    />
                  </label>
                </div>

                {qcError && <div className="banner-notice fail">{qcError}</div>}

                {qcLastResult && (
                  <div className="banner-notice pass row-between">
                    <span>
                      비교 실험 시작됨 ({qcLastResult.experimentId.slice(0, 8)} ·{" "}
                      {qcLastResult.status} · n={qcLastResult.repeats})
                    </span>
                    {onNavigateToExperiment && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={() =>
                          onNavigateToExperiment(qcLastResult.experimentId)
                        }
                      >
                        <span>Timeline 열기 →</span>
                      </button>
                    )}
                  </div>
                )}

                <button
                  type="submit"
                  className="btn btn-primary editor-run-cta"
                  data-testid="playground-start-ab-btn"
                  disabled={!canStartQuickAB}
                  title={`${selectedRunner}/${selectedModel} (${selectedMode}) · 총 ${qcPower.estimatedRuns}회 격리 실행`}
                >
                  <span>
                    {qcBusy
                      ? `A/B 비교 실험 시작 중... (${selectedRunner} · ${selectedModel})`
                      : "▶ A/B 비교 실험 시작"}
                  </span>
                </button>
              </form>
            </section>

            {/* Recent A/B Experiments 2-Column Grid */}
            <section
              className="stack-sm"
              data-testid="playground-experiments-list"
              aria-label="최근 A/B 실험 목록"
            >
              <div className="row-between">
                <h3 className="type-heading">
                  최근 A/B 실험 ({experiments.length})
                </h3>
                <span className="type-micro muted">
                  Synced Diff · 행동 분기점 · Context Ledger · 통계 판정
                </span>
              </div>

              {experiments.length === 0 ? (
                <div className="empty-state-box">
                  <p className="prose">
                    아직 실행된 A/B 실험이 없습니다. 위 비교 실행기에서 Arm A와
                    Arm B를 선택해 첫 실험을 시작해 보세요.
                  </p>
                </div>
              ) : (
                <div className="ab-experiment-grid ab-experiment-grid-v2">
                  {experiments.map((exp) => {
                    const nextCap =
                      resumeCapByExp[exp.id] ??
                      String(Number((exp.costCap * 2 || 1).toFixed(2)));
                    const statusTone = formatExperimentStatusTone(exp.status);
                    return (
                      <article
                        key={exp.id}
                        className="ui-card ab-experiment-card stack-sm"
                      >
                        <div className="row-between">
                          <strong className="type-heading">{exp.name}</strong>
                          <StatusBadge tone={statusTone} mono>
                            {exp.status} · {exp.completedRuns}/{exp.totalRuns}
                          </StatusBadge>
                        </div>

                        <div className="row-between type-micro mono muted">
                          <span>
                            A: {resolveVersionLabel(versions, exp.aVersionId)}{" "}
                            vs B:{" "}
                            {resolveVersionLabel(versions, exp.bVersionId)}
                          </span>
                          <span>
                            {exp.runner}/{exp.model} · n={exp.repeats}
                          </span>
                        </div>

                        <div className="row-between type-micro mono muted">
                          <span>
                            ${exp.spentUsd.toFixed(4)} / $
                            {exp.costCap.toFixed(2)}
                          </span>
                          {exp.verdicts.length > 0 && (
                            <span className="row-inline">
                              {exp.verdicts.slice(0, 2).map((v) => (
                                <StatusBadge
                                  key={`${v.caseId}:${v.graderId}`}
                                  tone={
                                    v.result === "B wins" ||
                                    v.result === "A wins"
                                      ? "pass"
                                      : v.result === "Hold" ||
                                          v.result === "Tie, unstable"
                                        ? "warn"
                                        : "neutral"
                                  }
                                  mono
                                >
                                  {v.result} (p={v.fisherP.toFixed(3)})
                                </StatusBadge>
                              ))}
                            </span>
                          )}
                        </div>

                        <div className="row-between">
                          <div className="row-inline">
                            {(exp.status === "draft" ||
                              exp.status === "ready") && (
                              <button
                                type="button"
                                className="btn btn-sm btn-primary"
                                disabled={externalDisabled}
                                onClick={() => void onStartExperiment(exp.id)}
                              >
                                <span>▶ Start</span>
                              </button>
                            )}
                            {exp.status === "paused_cost_cap" && (
                              <>
                                <input
                                  type="text"
                                  className="input-control select-compact mono editor-cost-input"
                                  aria-label="New cost cap USD"
                                  value={nextCap}
                                  onChange={(e) =>
                                    onResumeCapChange(exp.id, e.target.value)
                                  }
                                />
                                <button
                                  type="button"
                                  className="btn btn-sm btn-primary"
                                  onClick={() =>
                                    void onResumeExperiment(
                                      exp.id,
                                      Number.parseFloat(nextCap) ||
                                        exp.costCap + 1,
                                    )
                                  }
                                >
                                  <span>Resume</span>
                                </button>
                              </>
                            )}
                            {(exp.status === "running" ||
                              exp.status === "paused_cost_cap") && (
                              <button
                                type="button"
                                className="btn btn-sm btn-danger"
                                onClick={() => void onCancelExperiment(exp.id)}
                              >
                                <span>Cancel</span>
                              </button>
                            )}
                          </div>

                          {onNavigateToExperiment && (
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              onClick={() => onNavigateToExperiment(exp.id)}
                            >
                              <span>Timeline →</span>
                            </button>
                          )}
                        </div>
                      </article>
                    );
                  })}
                </div>
              )}
            </section>
          </>
        ) : (
          /* Tab 2: Grouped Multi-Case & Scenario Builders (Single Active Form at a Time) */
          <section
            className="stack-md"
            data-testid="guided-advanced-disclosure"
            aria-label="다중 케이스 및 시나리오 빌더"
          >
            <div className="ui-card row-between ab-domain-switcher-bar">
              <div
                className="filter-group"
                role="tablist"
                aria-label="고급 실험 빌더 도메인"
              >
                {ADVANCED_DOMAINS.map((dom) => (
                  <button
                    key={dom.id}
                    type="button"
                    role="tab"
                    aria-selected={advancedDomain === dom.id}
                    data-testid={`ab-domain-${dom.id}`}
                    className={`filter-chip${advancedDomain === dom.id ? " active" : ""}`}
                    onClick={() => setAdvancedDomain(dom.id)}
                  >
                    {dom.label}
                  </button>
                ))}
              </div>

              <select
                aria-label="빌더 도구 선택"
                data-testid="ab-domain-select"
                className="select-control select-compact"
                value={advancedDomain}
                onChange={(e) =>
                  setAdvancedDomain(e.target.value as PlaygroundAdvancedDomain)
                }
              >
                {ADVANCED_DOMAINS.map((dom) => (
                  <option key={dom.id} value={dom.id}>
                    {dom.label}
                  </option>
                ))}
              </select>
            </div>

            {/* Domain 1: Add Test Case & Graders */}
            {advancedDomain === "case" && (
              <div
                className="ui-card stack-md"
                data-testid="ab-panel-case"
              >
                <div className="row-between">
                  <h3 className="type-heading">
                    테스트 케이스 &amp; 채점기 ({cases.length})
                  </h3>
                  <span className="type-micro muted">불변 테스트 케이스</span>
                </div>

                {cases.length > 0 && (
                  <div className="stack-xs">
                    {cases.map((c) => (
                      <div key={c.id} className="hairline-row row-between">
                        <div className="stack-xs minw-0">
                          <strong className="type-micro mono">{c.name}</strong>
                          {c.message && (
                            <span className="type-micro muted editor-turn-text">
                              {c.message}
                            </span>
                          )}
                        </div>
                        {c.message && (
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost"
                            onClick={() => {
                              onQcPromptChange(c.message ?? "");
                              setActiveTab("quick");
                            }}
                          >
                            <span>Quick A/B에 채우기</span>
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}

                <form className="stack-sm" onSubmit={handleCaseSubmit}>
                  <input
                    type="text"
                    className="input-control"
                    placeholder="Case name (e.g. empty-csv-edge)"
                    value={newCaseName}
                    onChange={(e) => setNewCaseName(e.target.value)}
                  />

                  {scenarios.length > 0 && (
                    <select
                      aria-label="Bind case to multi-turn scenario (optional)"
                      className="select-control mono"
                      value={newCaseScenarioId}
                      onChange={(e) => setNewCaseScenarioId(e.target.value)}
                    >
                      <option value="">Single-turn user message</option>
                      {scenarios.map((sc) => (
                        <option key={sc.id} value={sc.id}>
                          Scenario: {sc.name} ({sc.turns.length}T)
                        </option>
                      ))}
                    </select>
                  )}

                  {!newCaseScenarioId && (
                    <textarea
                      className="textarea-control"
                      placeholder="User input message for isolated test case..."
                      value={newCaseMessage}
                      onChange={(e) => setNewCaseMessage(e.target.value)}
                    />
                  )}

                  <div className="row-inline">
                    <input
                      type="text"
                      className="input-control select-compact mono editor-add-file-input"
                      placeholder="Optional input file (e.g. data.csv)"
                      value={newCaseFilePath}
                      onChange={(e) => setNewCaseFilePath(e.target.value)}
                    />
                    {newCaseFilePath.trim() && (
                      <input
                        type="text"
                        className="input-control select-compact mono editor-add-file-input"
                        placeholder="File contents"
                        value={newCaseFileContent}
                        onChange={(e) => setNewCaseFileContent(e.target.value)}
                      />
                    )}
                  </div>

                  <div className="ui-card stack-xs">
                    <span className="type-micro muted">
                      Case Graders ({graders.length} attached)
                    </span>
                    <div className="row-inline">
                      <input
                        type="text"
                        className="input-control select-compact mono editor-grader-input"
                        placeholder="grader id"
                        value={graderId}
                        onChange={(e) => setGraderId(e.target.value)}
                      />
                      <select
                        aria-label="Grader kind"
                        className="select-control select-compact mono"
                        value={graderKind}
                        onChange={(e) =>
                          setGraderKind(
                            e.target.value as GraderSpecInput["kind"],
                          )
                        }
                      >
                        <option value="regex">regex</option>
                        <option value="file">file</option>
                        <option value="behaviour">behaviour</option>
                        <option value="llm">llm</option>
                        <option value="plugin">plugin</option>
                      </select>
                      <input
                        type="text"
                        className="input-control select-compact mono editor-grader-input"
                        placeholder={
                          graderKind === "regex"
                            ? "pattern"
                            : graderKind === "file"
                              ? "report.html"
                              : graderKind === "behaviour"
                                ? "install_attempt"
                                : graderKind === "llm"
                                  ? "rubric"
                                  : "pluginId"
                        }
                        value={graderParam}
                        onChange={(e) => setGraderParam(e.target.value)}
                      />
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={handleAddGrader}
                      >
                        <span>+ Grader</span>
                      </button>
                    </div>
                    {graders.map((g) => (
                      <div key={g.id} className="row-between type-micro mono">
                        <span>
                          {g.id} ({g.kind})
                        </span>
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() =>
                            setGraders((prev) =>
                              prev.filter((x) => x.id !== g.id),
                            )
                          }
                        >
                          <span>×</span>
                        </button>
                      </div>
                    ))}
                  </div>

                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={caseBusy}
                  >
                    <span>
                      {caseBusy ? "추가 중..." : "불변 테스트 케이스 추가"}
                    </span>
                  </button>
                </form>
              </div>
            )}

            {/* Domain 2: Multi-Turn Scenarios */}
            {advancedDomain === "scenario" && (
              <div
                className="ui-card stack-md"
                data-testid="ab-panel-scenario"
              >
                <div className="row-between">
                  <h3 className="type-heading">
                    멀티턴 시나리오 ({scenarios.length})
                  </h3>
                  <span className="type-micro muted">멀티턴 대화 리플레이</span>
                </div>

                {scenarios.length === 0 ? (
                  <p className="type-micro muted">
                    저장된 멀티턴 시나리오가 없습니다. 아래에서 새 시나리오를
                    추가하거나 Editor 실행 출력창에서 대화를 저장할 수 있습니다.
                  </p>
                ) : (
                  <div className="stack-xs">
                    {scenarios.map((sc) => (
                      <div key={sc.id} className="hairline-row row-between">
                        <div className="stack-xs minw-0">
                          <strong className="type-micro mono">
                            {sc.name} ({sc.turns.length}턴)
                          </strong>
                          <span className="type-micro muted editor-turn-text">
                            {sc.turns[0]?.content ?? ""}
                          </span>
                        </div>
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() => onReplayScenarioInEditor(sc.id)}
                        >
                          <span>Editor에서 리플레이</span>
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                <form
                  className="stack-sm hairline-row"
                  onSubmit={handleScenarioCreateSubmit}
                >
                  <input
                    type="text"
                    className="input-control"
                    aria-label="새 멀티턴 시나리오 이름"
                    placeholder="Scenario name (e.g. csv-followup-check)"
                    value={draftScenarioName}
                    onChange={(e) => setDraftScenarioName(e.target.value)}
                  />
                  <textarea
                    className="textarea-control"
                    rows={3}
                    aria-label="시나리오 사용자 턴 목록 (줄바꿈 구분)"
                    placeholder="각 줄에 사용자 발화 턴을 하나씩 입력하세요..."
                    value={draftScenarioTurnsText}
                    onChange={(e) => setDraftScenarioTurnsText(e.target.value)}
                  />
                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={scenarioBusy || !draftScenarioTurnsText.trim()}
                  >
                    <span>
                      {scenarioBusy ? "저장 중..." : "멀티턴 시나리오 추가"}
                    </span>
                  </button>
                </form>
              </div>
            )}

            {/* Domain 3: Eval Folder Import */}
            {advancedDomain === "eval-import" && (
              <div
                className="ui-card stack-md"
                data-testid="ab-panel-eval-import"
              >
                <div className="row-between">
                  <h3 className="type-heading">Eval 폴더 Import</h3>
                  <span className="type-micro mono muted">
                    claude plugin eval
                  </span>
                </div>
                <p className="type-micro muted">
                  로컬 Eval 스위트 디렉터리 경로를 지정해 테스트 케이스와 채점기를
                  일괄 가져옵니다.
                </p>
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control mono editor-scenario-input"
                    aria-label="Eval suite folder path"
                    placeholder="/path/to/eval-suite"
                    value={evalFolder}
                    onChange={(e) => setEvalFolder(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={!evalFolder.trim() || caseBusy}
                    onClick={() => {
                      setCaseBusy(true);
                      void onCreateCase({ evalFolder: evalFolder.trim() })
                        .then(() => setEvalFolder(""))
                        .finally(() => setCaseBusy(false));
                    }}
                  >
                    <span>Import Eval Folder</span>
                  </button>
                </div>
              </div>
            )}

            {/* Domain 4: Formal Multi-Case Experiment Builder */}
            {advancedDomain === "formal-builder" && (
              <div
                className="ui-card stack-md"
                data-testid="ab-panel-formal-builder"
              >
                <div className="row-between">
                  <h3 className="type-heading">
                    다중 케이스 실험 생성 ({cases.length} cases)
                  </h3>
                  <span className="type-micro mono muted">
                    {selectedRunner} · {selectedMode} · {selectedEffort}
                  </span>
                </div>

                <form
                  className="stack-sm"
                  onSubmit={onCreateExperimentSubmit}
                >
                  <input
                    type="text"
                    className="input-control"
                    placeholder="Experiment name"
                    value={expName}
                    onChange={(e) => onExpNameChange(e.target.value)}
                  />
                  <div className="ab-arm-pair">
                    <select
                      aria-label="Arm A version"
                      className="select-control mono"
                      value={expAId}
                      onChange={(e) => onExpAIdChange(e.target.value)}
                    >
                      {versions.map((v, i) => (
                        <option key={v.id} value={v.id}>
                          Arm A: {versionDisplayLabel(v, i)}
                        </option>
                      ))}
                    </select>
                    <select
                      aria-label="Arm B version"
                      className="select-control mono"
                      value={expBId}
                      onChange={(e) => onExpBIdChange(e.target.value)}
                    >
                      {versions.map((v, i) => (
                        <option key={v.id} value={v.id}>
                          Arm B: {versionDisplayLabel(v, i)}
                        </option>
                      ))}
                    </select>
                  </div>

                  <div className="row-inline">
                    <label
                      className="row-inline type-micro mono"
                      title="케이스당 Arm별 반복 실행 횟수 (p < 0.05 도달은 n >= 4 권장)"
                    >
                      <span>Repeats (n/arm):</span>
                      <input
                        type="number"
                        min={1}
                        max={20}
                        className="select-control select-compact mono editor-cost-input"
                        value={expRepeats}
                        onChange={(e) =>
                          onExpRepeatsChange(
                            Number.parseInt(e.target.value, 10) || 1,
                          )
                        }
                      />
                    </label>
                    <label
                      className="row-inline type-micro mono"
                      title="누적 비용이 상한 도달 시 paused_cost_cap 상태로 자동 일시정지"
                    >
                      <span>Cap ($):</span>
                      <input
                        type="text"
                        className="select-control select-compact mono editor-cost-input"
                        value={expCostCap}
                        onChange={(e) => onExpCostCapChange(e.target.value)}
                      />
                    </label>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={estimateBusy || !expAId || !expBId}
                      onClick={onRunEstimate}
                    >
                      <span>
                        {estimateBusy
                          ? "비용 추정 중..."
                          : "서버 비용 추정 (Estimate Cost)"}
                      </span>
                    </button>
                  </div>

                  {estimateResult ? (
                    <div className="stack-sm">
                      <div
                        className={`banner-notice ${
                          estimateResult.powerAtRequestedRepeats >= 0.8
                            ? "pass"
                            : "warn"
                        }`}
                      >
                        <span className="mono">
                          Server Estimate ({estimateResult.estimateSource}):{" "}
                          {estimateResult.totalRuns} runs · $
                          {estimateResult.totalEstimateUsd.toFixed(4)} total ($
                          {estimateResult.perRunEstimateUsd.toFixed(4)}/run) ·
                          power{" "}
                          {(
                            estimateResult.powerAtRequestedRepeats * 100
                          ).toFixed(0)}
                          % (rec n≥{estimateResult.recommendedRepeats})
                        </span>
                      </div>
                      {estimateResult.authModeConfound && (
                        <div className="banner-notice fail">
                          <strong>
                            인증 모드 혼란 변수 경고 (Auth-Mode Confound)
                          </strong>
                          : {estimateResult.authModeConfoundWarning}
                        </div>
                      )}
                    </div>
                  ) : (
                    <div
                      className={`banner-notice ${expPower.poweredFor05 ? "pass" : "warn"}`}
                    >
                      <span className="mono">
                        Fisher 검정력: n={expRepeats}/arm (
                        {expPower.estimatedRuns} runs/case) · min Fisher p ={" "}
                        {expPower.minPValue}
                        {expPower.poweredFor05
                          ? " (p < 0.05 도달 가능)"
                          : " (통계 검증은 n ≥ 4 권장)"}
                      </span>
                    </div>
                  )}

                  <label className="type-micro muted">
                    평가 성공 기준 (Criteria · 시작 시 불변 잠금)
                  </label>
                  <textarea
                    className="textarea-control"
                    aria-label="Mandatory locked evaluation criteria"
                    placeholder="Required criteria (locked immutable on start, e.g. B wins on all target cases with zero regression)..."
                    value={expCriteria}
                    onChange={(e) => onExpCriteriaChange(e.target.value)}
                  />
                  {expError && (
                    <div className="banner-notice fail">{expError}</div>
                  )}

                  <button
                    type="submit"
                    className="btn btn-primary"
                    disabled={
                      externalDisabled ||
                      versions.length < 2 ||
                      cases.length === 0
                    }
                    title={
                      externalDisabled
                        ? "External runners disabled in Local / Keyless mode"
                        : versions.length < 2
                          ? "Create at least 2 versions before creating an A/B experiment"
                          : cases.length === 0
                            ? "Add at least 1 test case first"
                            : "Create controlled experiment draft"
                    }
                  >
                    <span>Create Controlled Experiment</span>
                  </button>
                </form>
              </div>
            )}
          </section>
        )}
      </div>
    </div>
  );
};
