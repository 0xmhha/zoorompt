import React, { useCallback, useEffect, useId, useMemo, useState } from "react";
import { apiClient, type ZooromptClient } from "../api/client";
import type {
  AcademyCheckResultDTO,
  AcademyModuleDTO,
  AcademyProviderTrack,
  AcademyStepDTO,
  AcademyTrackSummaryDTO,
  AcademyTracksResponseDTO,
} from "../api/schemas";
import { IconAcademy, IconSparkles } from "./Icons";

export interface AcademyHubPanelProps {
  client?: ZooromptClient;
  renderLessonMarkdown: (md: string) => React.ReactNode;
}

function isSafeHttpsUrl(url: string): boolean {
  try {
    const parsed = new URL(url);
    return parsed.protocol === "https:";
  } catch {
    return false;
  }
}

function providerMeta(provider: AcademyProviderTrack): {
  shortBadge: string;
  modelTag: string;
  toneClass: string;
} {
  switch (provider) {
    case "anthropic":
      return {
        shortBadge: "Anthropic",
        modelTag: "Claude",
        toneClass: "warn",
      };
    case "openai":
      return {
        shortBadge: "OpenAI",
        modelTag: "GPT / o-series",
        toneClass: "",
      };
    case "google":
      return {
        shortBadge: "Google",
        modelTag: "Gemini / Antigravity",
        toneClass: "pass",
      };
  }
}

function difficultyLabel(difficulty: AcademyModuleDTO["difficulty"]): {
  label: string;
  toneClass: string;
} {
  switch (difficulty) {
    case "beginner":
      return { label: "입문 · beginner", toneClass: "pass" };
    case "intermediate":
      return { label: "중급 · intermediate", toneClass: "" };
    case "advanced":
      return { label: "심화 · advanced", toneClass: "warn" };
  }
}

function runnerLabel(runner: string): string {
  switch (runner.toLowerCase()) {
    case "claudecode":
      return "Claude Code (claudecode)";
    case "openai":
      return "OpenAI / Codex (openai)";
    case "antigravity":
      return "Antigravity / Gemini (antigravity)";
    default:
      return runner;
  }
}

function stepProgressKey(moduleId: string, stepId: string): string {
  return `${moduleId}:${stepId}`;
}

interface ProgressBarSvgProps {
  completed: number;
  total: number;
  label: string;
}

const ProgressBarSvg: React.FC<ProgressBarSvgProps> = ({
  completed,
  total,
  label,
}) => {
  const ratio = total > 0 ? Math.min(1, Math.max(0, completed / total)) : 0;
  const fillWidth = Math.round(ratio * 120);

  return (
    <svg
      className="academy-progress-svg"
      viewBox="0 0 120 6"
      role="progressbar"
      aria-label={label}
      aria-valuenow={completed}
      aria-valuemin={0}
      aria-valuemax={total}
    >
      <rect
        className="academy-progress-track"
        x={0}
        y={0}
        width={120}
        height={6}
        rx={3}
      />
      <rect
        className={`academy-progress-fill${ratio >= 1 ? " complete" : ""}`}
        x={0}
        y={0}
        width={fillWidth}
        height={6}
        rx={3}
      />
    </svg>
  );
};

export const AcademyHubPanel: React.FC<AcademyHubPanelProps> = ({
  client,
  renderLessonMarkdown,
}) => {
  const resolvedClient = client ?? apiClient;
  const promptInputId = useId();

  const [data, setData] = useState<AcademyTracksResponseDTO | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [selectedProvider, setSelectedProvider] =
    useState<AcademyProviderTrack>("anthropic");
  const [selectedModuleId, setSelectedModuleId] = useState<string>("");
  const [selectedStepId, setSelectedStepId] = useState<string>("");

  const [draftPrompt, setDraftPrompt] = useState<string>("");
  const [referenceNotice, setReferenceNotice] = useState<boolean>(false);
  const [checkBusy, setCheckBusy] = useState<boolean>(false);
  const [checkError, setCheckError] = useState<string | null>(null);
  const [checkResult, setCheckResult] = useState<AcademyCheckResultDTO | null>(
    null,
  );

  const loadTracks = useCallback(
    async (silent = false) => {
      if (!silent) {
        setLoading(true);
        setLoadError(null);
      }
      try {
        const res = await resolvedClient.listAcademyTracks();
        setData(res);
        setLoadError(null);
      } catch (err) {
        if (!silent) {
          setLoadError(
            err instanceof Error
              ? err.message
              : "AI Client Academy 커리큘럼을 불러오지 못했습니다.",
          );
        }
      } finally {
        if (!silent) {
          setLoading(false);
        }
      }
    },
    [resolvedClient],
  );

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadError(null);

    resolvedClient
      .listAcademyTracks()
      .then((res) => {
        if (cancelled) return;
        setData(res);
        if (res.tracks.length > 0) {
          const defaultTrack =
            res.tracks.find((t) => t.providerTrack === "anthropic") ??
            res.tracks[0];
          setSelectedProvider(defaultTrack.providerTrack);
          const firstMod = [...defaultTrack.modules].sort(
            (a, b) => a.order - b.order,
          )[0];
          if (firstMod) {
            setSelectedModuleId(firstMod.moduleId);
            if (firstMod.steps[0]) {
              setSelectedStepId(firstMod.steps[0].stepId);
              setDraftPrompt(firstMod.steps[0].starterPrompt);
            }
          }
        }
      })
      .catch((err) => {
        if (cancelled) return;
        setLoadError(
          err instanceof Error
            ? err.message
            : "AI Client Academy 커리큘럼을 불러오지 못했습니다.",
        );
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });

    return () => {
      cancelled = true;
    };
  }, [resolvedClient]);

  const tracks = data?.tracks ?? [];
  const completedStepsMap = data?.completedSteps ?? {};

  const activeTrack: AcademyTrackSummaryDTO | undefined = useMemo(() => {
    return (
      tracks.find((t) => t.providerTrack === selectedProvider) ?? tracks[0]
    );
  }, [tracks, selectedProvider]);

  const sortedModules: AcademyModuleDTO[] = useMemo(() => {
    if (!activeTrack) return [];
    return [...activeTrack.modules].sort((a, b) => a.order - b.order);
  }, [activeTrack]);

  const activeModule: AcademyModuleDTO | undefined = useMemo(() => {
    return (
      sortedModules.find((m) => m.moduleId === selectedModuleId) ??
      sortedModules[0]
    );
  }, [sortedModules, selectedModuleId]);

  const activeStep: AcademyStepDTO | undefined = useMemo(() => {
    if (!activeModule) return undefined;
    return (
      activeModule.steps.find((s) => s.stepId === selectedStepId) ??
      activeModule.steps[0]
    );
  }, [activeModule, selectedStepId]);

  // Keep selected module/step valid when provider changes
  useEffect(() => {
    if (!activeModule) return;
    if (activeModule.moduleId !== selectedModuleId) {
      setSelectedModuleId(activeModule.moduleId);
    }
    if (
      activeModule.steps.length > 0 &&
      !activeModule.steps.some((s) => s.stepId === selectedStepId)
    ) {
      setSelectedStepId(activeModule.steps[0].stepId);
    }
  }, [activeModule, selectedModuleId, selectedStepId]);

  // Reset editor draft and transient check feedback when switching module or step
  useEffect(() => {
    if (!activeStep) {
      setDraftPrompt("");
      return;
    }
    setDraftPrompt(activeStep.starterPrompt);
    setReferenceNotice(false);
    setCheckResult(null);
    setCheckError(null);
  }, [activeModule?.moduleId, activeStep?.stepId, activeStep?.starterPrompt]);

  const handleSelectProvider = (track: AcademyTrackSummaryDTO) => {
    setSelectedProvider(track.providerTrack);
    const firstMod = [...track.modules].sort((a, b) => a.order - b.order)[0];
    if (firstMod) {
      setSelectedModuleId(firstMod.moduleId);
      setSelectedStepId(firstMod.steps[0]?.stepId ?? "");
    }
  };

  const handleSelectModule = (mod: AcademyModuleDTO) => {
    setSelectedModuleId(mod.moduleId);
    setSelectedStepId(mod.steps[0]?.stepId ?? "");
  };

  const handleSelectStep = (step: AcademyStepDTO) => {
    setSelectedStepId(step.stepId);
  };

  const handleResetStarter = () => {
    if (!activeStep) return;
    setDraftPrompt(activeStep.starterPrompt);
    setReferenceNotice(false);
    setCheckResult(null);
    setCheckError(null);
  };

  const handleLoadReference = () => {
    if (!activeStep) return;
    setDraftPrompt(activeStep.referencePrompt);
    setReferenceNotice(true);
    setCheckError(null);
  };

  const handleCheckStep = async () => {
    if (!activeModule || !activeStep) return;
    if (!draftPrompt.trim()) {
      setCheckError("채점할 프롬프트 내용을 먼저 입력해 주세요.");
      return;
    }
    setCheckBusy(true);
    setCheckError(null);
    try {
      const res = await resolvedClient.checkAcademyStep(
        activeModule.moduleId,
        activeStep.stepId,
        { prompt: draftPrompt },
      );
      setCheckResult(res);
      if (res.passed) {
        await loadTracks(true);
      }
    } catch (err) {
      setCheckError(
        err instanceof Error
          ? err.message
          : "로컬 채점 중 오류가 발생했습니다.",
      );
    } finally {
      setCheckBusy(false);
    }
  };

  if (loading && !data) {
    return (
      <section
        className="ui-card stack-sm"
        data-testid="academy-hub-loading"
        aria-busy="true"
      >
        <div className="row-inline">
          <IconAcademy size={16} />
          <strong className="type-heading">
            AI Client Academy 허브를 불러오는 중...
          </strong>
        </div>
        <p className="type-micro secondary">
          Anthropic · OpenAI · Google 공식 아카데미 9개 모듈과 진행률을
          조회하고 있습니다.
        </p>
      </section>
    );
  }

  if (loadError && !data) {
    return (
      <section className="ui-card stack-sm" data-testid="academy-hub-error">
        <div className="banner-notice warn">{loadError}</div>
        <div className="row-inline">
          <button
            type="button"
            className="btn btn-sm btn-primary"
            onClick={() => void loadTracks(false)}
          >
            <span>다시 불러오기</span>
          </button>
        </div>
      </section>
    );
  }

  if (!data || tracks.length === 0) {
    return (
      <div className="empty-state-box" data-testid="academy-hub-empty">
        <p className="prose">
          등록된 AI Client Academy 트랙이 없습니다. 로컬 서버 상태를 확인해
          주세요.
        </p>
      </div>
    );
  }

  const activeModCompletedCount = activeModule
    ? activeModule.steps.filter(
        (st) => completedStepsMap[stepProgressKey(activeModule.moduleId, st.stepId)],
      ).length
    : 0;

  return (
    <div className="stack-md" data-testid="academy-hub-panel">
      {/* Top Overview Banner */}
      <section className="ui-card stack-sm" data-testid="academy-hub-summary">
        <div className="row-between">
          <div className="row-inline">
            <IconAcademy size={16} />
            <h3 className="type-heading">
              AI Client Academies (Anthropic · OpenAI · Google)
            </h3>
            <span className="badge-mono pass">$0 로컬 자동 채점</span>
          </div>
          <div className="row-inline type-micro mono">
            <span className="muted">
              전체 진행률 {data.completedCount} / {data.totalSteps} 완료 (
              {data.totalModules}개 모듈)
            </span>
          </div>
        </div>
        <p className="prose">
          Anthropic, OpenAI, Google 공식 문서와 아카데미 핵심 패턴을 API 키 없이
          로컬 결정론적 채점기($0)로 직접 작성·검증하며 익힙니다. 모든 모듈에는
          공식 출처 URL과 <span className="mono">F-16</span> SHA-256 인용 해시가
          고정되어 있습니다.
        </p>
      </section>

      {/* 1. 3 Official Provider Academy Selector Cards */}
      <section className="stack-sm">
        <div className="row-between">
          <h3 className="type-heading">
            공식 AI 클라이언트 아카데미 선택 ({tracks.length})
          </h3>
          <span className="type-micro muted">
            트랙 카드를 클릭하면 3개 공식 모듈과 $0 실습 랩이 바로 열립니다.
          </span>
        </div>

        <div
          className="academy-provider-grid"
          data-testid="academy-provider-grid"
        >
          {tracks.map((track) => {
            const isSelected =
              activeTrack?.providerTrack === track.providerTrack;
            const meta = providerMeta(track.providerTrack);
            const allDone =
              track.totalSteps > 0 && track.completedSteps >= track.totalSteps;

            return (
              <div
                key={track.providerTrack}
                className={`academy-provider-card${isSelected ? " active" : ""}`}
                data-provider={track.providerTrack}
                data-testid={`academy-provider-card-${track.providerTrack}`}
                onClick={() => handleSelectProvider(track)}
              >
                <button
                  type="button"
                  className="academy-provider-select"
                  aria-pressed={isSelected}
                  onClick={(e) => {
                    e.stopPropagation();
                    handleSelectProvider(track);
                  }}
                >
                  <div className="row-between">
                    <span
                      className={`badge-mono${meta.toneClass ? ` ${meta.toneClass}` : ""}`}
                    >
                      {meta.shortBadge} · {meta.modelTag}
                    </span>
                    <span
                      className={`mono type-micro${allDone ? " badge-mono pass" : " muted"}`}
                    >
                      {track.completedSteps} / {track.totalSteps} 완료
                    </span>
                  </div>

                  <strong className="type-heading">{track.academyName}</strong>
                  <p className="type-micro secondary">{track.description}</p>

                  <div className="stack-xs">
                    <ProgressBarSvg
                      completed={track.completedSteps}
                      total={track.totalSteps}
                      label={`${track.academyName} 진행률 ${track.completedSteps}/${track.totalSteps}`}
                    />
                  </div>
                </button>

                <div className="row-between academy-provider-footer">
                  <span className="type-micro mono muted">
                    {track.modules.length}개 모듈 · {track.totalSteps}개 실습
                  </span>
                  {isSafeHttpsUrl(track.officialUrl) ? (
                    <a
                      href={track.officialUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="academy-official-link type-micro"
                      onClick={(e) => e.stopPropagation()}
                    >
                      공식 아카데미 열기 ↗
                    </a>
                  ) : (
                    <span className="type-micro muted">{track.displayName}</span>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* 2. Module List & 3. Hands-On $0 Keyless Practice Lab */}
      {activeTrack && (
        <div className="academy-split-layout">
          {/* Module List & Official Citation Provenance */}
          <section className="stack-sm">
            <div className="row-between">
              <h3 className="type-heading">
                {activeTrack.academyName} 모듈 ({sortedModules.length})
              </h3>
              <span className="type-micro mono muted">
                {activeTrack.completedSteps}/{activeTrack.totalSteps} 완료
              </span>
            </div>

            <div
              className="academy-module-list"
              data-testid="academy-module-list"
            >
              {sortedModules.map((mod) => {
                const isSelected = activeModule?.moduleId === mod.moduleId;
                const diff = difficultyLabel(mod.difficulty);
                const doneCount = mod.steps.filter(
                  (st) =>
                    completedStepsMap[stepProgressKey(mod.moduleId, st.stepId)],
                ).length;
                const totalCount = mod.steps.length;
                const modDone = totalCount > 0 && doneCount === totalCount;

                return (
                  <article
                    key={mod.moduleId}
                    className={`academy-module-card${isSelected ? " active" : ""}`}
                    data-testid={`academy-module-card-${mod.moduleId}`}
                    onClick={() => handleSelectModule(mod)}
                  >
                    <button
                      type="button"
                      className="academy-module-select"
                      aria-pressed={isSelected}
                      onClick={(e) => {
                        e.stopPropagation();
                        handleSelectModule(mod);
                      }}
                    >
                      <div className="row-between">
                        <span className="row-inline">
                          <span className="mono type-micro muted">
                            M{mod.order}
                          </span>
                          <span
                            className={`badge-mono${diff.toneClass ? ` ${diff.toneClass}` : ""}`}
                          >
                            {diff.label}
                          </span>
                          <span className="type-micro mono muted">
                            ~{mod.estimatedMins}분
                          </span>
                        </span>
                        <span
                          className={`badge-mono${modDone ? " pass" : ""}`}
                        >
                          {doneCount}/{totalCount}
                          {modDone ? " ✓" : ""}
                        </span>
                      </div>

                      <strong className="type-heading">{mod.title}</strong>
                      <span className="type-micro secondary">
                        {mod.subtitle}
                      </span>
                    </button>

                    {/* F-16 Official Citation Provenance Badge */}
                    <div
                      className="academy-citation-pill"
                      data-testid={`academy-citation-${mod.moduleId}`}
                    >
                      <span className="badge-mono">F-16 출처</span>
                      {isSafeHttpsUrl(mod.sourceUrl) ? (
                        <a
                          href={mod.sourceUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="academy-citation-link type-micro"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {mod.sourceTitle} ↗
                        </a>
                      ) : (
                        <span className="type-micro">{mod.sourceTitle}</span>
                      )}
                      <span className="mono type-micro muted">
                        sha256:{mod.citationSha256.slice(0, 10)}
                      </span>
                    </div>

                    {isSelected && mod.keyTakeaways.length > 0 && (
                      <div className="academy-takeaways-box stack-xs">
                        <span className="type-micro muted">
                          핵심 요점 (Key Takeaways)
                        </span>
                        <ul className="md-list">
                          {mod.keyTakeaways.map((point, idx) => (
                            <li key={idx} className="type-micro">
                              {point}
                            </li>
                          ))}
                        </ul>
                      </div>
                    )}
                  </article>
                );
              })}
            </div>
          </section>

          {/* Hands-On $0 Keyless Practice Lab */}
          {activeModule && activeStep && (
            <section
              className="academy-lab-workspace ui-card stack-md"
              data-testid="academy-lab-workspace"
            >
              {/* Module Header & Step Selector Pills */}
              <div className="stack-sm">
                <div className="row-between">
                  <div className="stack-xs">
                    <span className="type-micro mono muted">
                      {activeTrack.academyName} · Module {activeModule.order} (
                      {activeModCompletedCount}/{activeModule.steps.length} 완료)
                    </span>
                    <h3 className="type-heading">{activeModule.title}</h3>
                  </div>

                  <div
                    className="filter-group"
                    role="tablist"
                    aria-label="실습 스텝 선택"
                  >
                    {activeModule.steps.map((step, idx) => {
                      const isStepActive = activeStep.stepId === step.stepId;
                      const isCompleted = Boolean(
                        completedStepsMap[
                          stepProgressKey(activeModule.moduleId, step.stepId)
                        ],
                      );
                      return (
                        <button
                          key={step.stepId}
                          type="button"
                          role="tab"
                          aria-selected={isStepActive}
                          className={`filter-chip${isStepActive ? " active" : ""}${
                            isCompleted ? " pass" : ""
                          }`}
                          onClick={() => handleSelectStep(step)}
                          data-testid={`academy-step-pill-${step.stepId}`}
                        >
                          <span>Step {idx + 1}</span>
                          {isCompleted && (
                            <span className="badge-mono pass">✓ 완료</span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>

                {/* Step Meta Badges: Target Client/Model & $0 Keyless Badge */}
                <div className="row-between">
                  <strong className="type-heading">{activeStep.title}</strong>
                  <div className="row-inline">
                    <span className="badge-mono">
                      {runnerLabel(activeStep.targetRunner)} ·{" "}
                      {activeStep.targetModel}
                    </span>
                    {activeStep.keylessReady && (
                      <span
                        className="badge-mono pass"
                        data-testid="academy-keyless-badge"
                      >
                        $0 로컬 자동 채점 (API 키 불필요)
                      </span>
                    )}
                  </div>
                </div>
              </div>

              {/* Rendered Lesson Markdown (Safe Pure React) */}
              <div
                className="academy-lesson-body"
                data-testid="academy-lesson-markdown"
              >
                {renderLessonMarkdown(activeStep.lessonMarkdown)}
              </div>

              {/* Task Instruction Box */}
              <div
                className="banner-notice stack-xs"
                data-testid="academy-task-instruction"
              >
                <strong className="type-micro">실습 과제 (Task)</strong>
                <p className="prose">{activeStep.taskInstruction}</p>
              </div>

              {/* Prompt Editor Textarea */}
              <div className="field-group">
                <div className="row-between">
                  <label htmlFor={promptInputId} className="field-label">
                    프롬프트 작성 에디터 ({activeStep.targetRunner} ·{" "}
                    {activeStep.assertions.length}개 자동 검증 규칙)
                  </label>
                  <span className="mono type-micro muted">
                    {draftPrompt.split("\n").length} lines ·{" "}
                    {draftPrompt.length} chars
                  </span>
                </div>
                <textarea
                  id={promptInputId}
                  className="input-control mono academy-prompt-textarea"
                  rows={11}
                  value={draftPrompt}
                  onChange={(e) => {
                    setDraftPrompt(e.target.value);
                    if (referenceNotice) setReferenceNotice(false);
                  }}
                  placeholder="여기에 과제 요구사항을 충족하는 프롬프트를 작성하세요..."
                  data-testid="academy-prompt-textarea"
                />
                {referenceNotice && (
                  <span className="type-micro muted">
                    모범 답안 패턴이 에디터에 채워졌습니다. 구조를 확인한 뒤
                    &lsquo;실습 채점하기&rsquo; 버튼으로 통과 결과를 바로 검증해
                    보세요.
                  </span>
                )}
              </div>

              {/* Action Row */}
              <div className="row-between">
                <div className="row-inline">
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={checkBusy || !draftPrompt.trim()}
                    onClick={() => void handleCheckStep()}
                    data-testid="academy-check-submit"
                  >
                    <IconSparkles size={14} />
                    <span>
                      {checkBusy
                        ? "로컬 채점 중..."
                        : "실습 채점하기 ($0 로컬 검증)"}
                    </span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={handleResetStarter}
                    data-testid="academy-reset-starter"
                  >
                    <span>스타터 초기화</span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={handleLoadReference}
                    data-testid="academy-load-reference"
                  >
                    <span>모범 답안 보기/채우기</span>
                  </button>
                </div>
              </div>

              {/* Collapsible Hints */}
              {activeStep.hints.length > 0 && (
                <details
                  className="details-disclosure"
                  data-testid="academy-hints-disclosure"
                >
                  <summary className="details-summary">
                    <span>
                      실습 힌트 보기 ({activeStep.hints.length}개)
                    </span>
                    <span className="type-micro mono muted">Hints</span>
                  </summary>
                  <div className="details-body stack-xs">
                    <ul className="md-list">
                      {activeStep.hints.map((hint, idx) => (
                        <li key={idx} className="type-micro">
                          {hint}
                        </li>
                      ))}
                    </ul>
                  </div>
                </details>
              )}

              {/* Check Error */}
              {checkError && (
                <div
                  className="banner-notice warn"
                  data-testid="academy-check-error"
                >
                  {checkError}
                </div>
              )}

              {/* Live Assertion Feedback Panel */}
              {checkResult && (
                <div
                  className="ui-card stack-sm"
                  data-severity={checkResult.passed ? "success" : "warn"}
                  data-testid="academy-check-result"
                >
                  <div className="row-between">
                    <div className="row-inline">
                      <span
                        className={`badge-mono ${
                          checkResult.passed ? "pass" : "warn"
                        }`}
                      >
                        {checkResult.passed ? "통과 · PASSED" : "보완 필요"}
                      </span>
                      <strong className="type-heading">
                        {Math.round(checkResult.score)}점 / 100점
                      </strong>
                    </div>
                    <div className="row-inline type-micro mono muted">
                      <span>~{checkResult.tokenCount} tokens</span>
                      <span>
                        evidence:{checkResult.evidenceHash.slice(0, 12)}
                      </span>
                    </div>
                  </div>

                  <div
                    className="academy-assertion-list"
                    data-testid="academy-assertion-list"
                  >
                    {checkResult.checks.map((item) => (
                      <div
                        key={item.assertionId}
                        className={`academy-assertion-item ${
                          item.passed ? "pass" : "fail"
                        }`}
                        data-testid={`academy-assertion-${item.assertionId}`}
                      >
                        <div className="row-between">
                          <strong className="type-micro">
                            {item.passed ? "✓" : "✕"} {item.description}
                          </strong>
                          <span
                            className={`badge-mono ${
                              item.passed ? "pass" : "fail"
                            }`}
                          >
                            {item.passed ? "PASS" : "FAIL"}
                          </span>
                        </div>
                        <p className="type-micro secondary">{item.feedback}</p>
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </section>
          )}
        </div>
      )}
    </div>
  );
};
