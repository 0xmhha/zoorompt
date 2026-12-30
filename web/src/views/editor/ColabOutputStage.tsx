import React, { useEffect, useRef, useState } from "react";
import type {
  CaseDTO,
  PlaybookNoteCategory,
  PlaygroundRunResponseDTO,
  ScenarioDTO,
} from "../../api/schemas";
import {
  StatusBadge,
  type StatusBadgeTone,
  UnderlineTabs,
} from "../../components/atoms";
import { IconPlaybook, IconSparkles } from "../../components/Icons";
import type { EffortLevel } from "../../state/workspaceReducer";

export type ColabOutputSize = "compact" | "expanded" | "fullscreen";
export type ColabOutputTab = "output" | "trace" | "followup";

export interface ColabConversationTurn {
  role: "user" | "assistant";
  content: string;
}

const QUICK_NOTE_CATEGORIES: { id: PlaybookNoteCategory; label: string }[] = [
  { id: "insight", label: "인사이트" },
  { id: "pitfall", label: "실패 패턴/함정" },
  { id: "rule", label: "검증된 규칙" },
  { id: "todo", label: "다음 개선 아이디어" },
];

export function resolveRunStatusBadge(
  status: PlaygroundRunResponseDTO["status"],
): { label: string; tone: StatusBadgeTone } {
  if (status === "passed") return { label: "PASS", tone: "pass" };
  if (status === "env_failed") return { label: "ENV_FAIL", tone: "warn" };
  if (status === "cancelled") return { label: "CANCELLED", tone: "neutral" };
  return { label: "FAIL", tone: "fail" };
}

export interface ColabOutputStageProps {
  selectedRunner: string;
  selectedModel: string;
  selectedEffort: EffortLevel;
  dataClassLabel?: string;
  externalDisabled: boolean;
  hasUnsavedChanges: boolean;
  testInput: string;
  selectedScenarioId: string;
  runCostCap: string;
  runBusy: boolean;
  runError: string | null;
  effectiveLastRun: PlaygroundRunResponseDTO | null;
  smartSuggestion: { label: string; message: string };
  casesWithMessage: CaseDTO[];
  scenarios: ScenarioDTO[];
  conversationTurns: ColabConversationTurn[];
  scenarioName: string;
  scenarioSavedNotice: string | null;
  quickNoteCategory: PlaybookNoteCategory;
  quickNoteTitle: string;
  quickNoteBody: string;
  quickNoteBusy: boolean;
  quickNoteFeedback: string | null;
  outputSize?: ColabOutputSize;
  activeTab?: ColabOutputTab;
  onOutputSizeChange?: (size: ColabOutputSize) => void;
  onActiveTabChange?: (tab: ColabOutputTab) => void;
  onTestInputChange: (val: string) => void;
  onSelectScenarioId: (scenarioId: string) => void;
  onRunCostCapChange: (cap: string) => void;
  onRun: () => void;
  onInspectRun: (runId: string) => Promise<void>;
  onOpenAgentCenter?: () => void;
  onOptimizeFromRun: (run: PlaygroundRunResponseDTO) => void;
  onJumpToABCompare: () => void;
  onClearConversationTurns: () => void;
  onScenarioNameChange: (name: string) => void;
  onSaveMultiTurnScenario: () => void;
  onQuickNoteCategoryChange: (cat: PlaybookNoteCategory) => void;
  onQuickNoteTitleChange: (title: string) => void;
  onQuickNoteBodyChange: (body: string) => void;
  onPrefillQuickNoteFromRun: (run: PlaygroundRunResponseDTO) => void;
  onSubmitQuickPlaybookNote?: (e: React.FormEvent) => void;
}

export const ColabOutputStage: React.FC<ColabOutputStageProps> = ({
  selectedRunner,
  selectedModel,
  selectedEffort,
  dataClassLabel,
  externalDisabled,
  hasUnsavedChanges,
  testInput,
  selectedScenarioId,
  runCostCap,
  runBusy,
  runError,
  effectiveLastRun,
  smartSuggestion,
  casesWithMessage,
  scenarios,
  conversationTurns,
  scenarioName,
  scenarioSavedNotice,
  quickNoteCategory,
  quickNoteTitle,
  quickNoteBody,
  quickNoteBusy,
  quickNoteFeedback,
  outputSize,
  activeTab,
  onOutputSizeChange,
  onActiveTabChange,
  onTestInputChange,
  onSelectScenarioId,
  onRunCostCapChange,
  onRun,
  onInspectRun,
  onOpenAgentCenter,
  onOptimizeFromRun,
  onJumpToABCompare,
  onClearConversationTurns,
  onScenarioNameChange,
  onSaveMultiTurnScenario,
  onQuickNoteCategoryChange,
  onQuickNoteTitleChange,
  onQuickNoteBodyChange,
  onPrefillQuickNoteFromRun,
  onSubmitQuickPlaybookNote,
}) => {
  const [internalSize, setInternalSize] = useState<ColabOutputSize>(() =>
    effectiveLastRun ? "expanded" : "compact",
  );
  const [internalTab, setInternalTab] = useState<ColabOutputTab>("output");
  const [copied, setCopied] = useState(false);

  const lastExpandedRunIdRef = useRef<string | null>(
    effectiveLastRun?.runId ?? null,
  );

  const resolvedSize = outputSize ?? internalSize;
  const resolvedTab = activeTab ?? internalTab;

  const handleSizeChange = (next: ColabOutputSize) => {
    setInternalSize(next);
    onOutputSizeChange?.(next);
  };

  const handleTabChange = (next: ColabOutputTab) => {
    setInternalTab(next);
    onActiveTabChange?.(next);
  };

  // Auto-expand whenever a new run finishes
  useEffect(() => {
    const nextRunId = effectiveLastRun?.runId ?? null;
    if (nextRunId && nextRunId !== lastExpandedRunIdRef.current) {
      lastExpandedRunIdRef.current = nextRunId;
      const nextSize: ColabOutputSize =
        resolvedSize === "fullscreen" ? "fullscreen" : "expanded";
      setInternalSize(nextSize);
      onOutputSizeChange?.(nextSize);
    }
  }, [effectiveLastRun?.runId, onOutputSizeChange, resolvedSize]);

  // Escape exits fullscreen cleanly
  useEffect(() => {
    if (resolvedSize !== "fullscreen" || typeof window === "undefined") return;
    const handleWindowKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        setInternalSize("expanded");
        onOutputSizeChange?.("expanded");
      }
    };
    window.addEventListener("keydown", handleWindowKeyDown);
    return () => window.removeEventListener("keydown", handleWindowKeyDown);
  }, [resolvedSize, onOutputSizeChange]);

  const canExecuteNow =
    !runBusy &&
    !externalDisabled &&
    (Boolean(selectedScenarioId) || Boolean(testInput.trim()));

  const activeScenario = selectedScenarioId
    ? scenarios.find((sc) => sc.id === selectedScenarioId)
    : undefined;

  const statusBadge = effectiveLastRun
    ? resolveRunStatusBadge(effectiveLastRun.status)
    : null;

  const stepCount = effectiveLastRun?.steps.length ?? 0;

  const handleQuickSelectChange = (value: string) => {
    if (!value) return;
    if (value === "clear::input") {
      onSelectScenarioId("");
      return;
    }
    if (value === "suggest::smart") {
      onSelectScenarioId("");
      onTestInputChange(smartSuggestion.message);
      return;
    }
    if (value.startsWith("case::")) {
      const caseId = value.slice("case::".length);
      const found = casesWithMessage.find((c) => c.id === caseId);
      if (found && found.message) {
        onSelectScenarioId("");
        onTestInputChange(found.message);
      }
      return;
    }
    if (value.startsWith("scenario::")) {
      const scId = value.slice("scenario::".length);
      onSelectScenarioId(scId);
    }
  };

  const handleCopyOutput = () => {
    const text = effectiveLastRun?.finalReply ?? "";
    if (!text) return;
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(text).then(() => {
        setCopied(true);
        setTimeout(() => setCopied(false), 1600);
      });
    }
  };

  return (
    <section
      className="colab-output-stage"
      data-testid="colab-output-stage"
      data-size={resolvedSize}
      aria-label="실행 및 출력 스테이지"
      onKeyDown={(e) => {
        if (e.key === "Escape" && resolvedSize === "fullscreen") {
          e.stopPropagation();
          handleSizeChange("expanded");
        }
      }}
    >
      {/* 1-Line Colab Command / Run Bar */}
      <div
        className="colab-run-bar"
        data-testid="editor-run-console"
      >
        <textarea
          id="editor-test-input"
          data-testid="editor-test-input"
          rows={2}
          className="colab-run-textarea"
          aria-label="테스트 입력 (User Message)"
            placeholder={
              activeScenario
                ? `시나리오 '${activeScenario.name}' (${activeScenario.turns.length}턴) 리플레이 준비됨 — 직접 입력 시 단일/이어하기 실행 (⌘Enter)`
                : "테스트 요청을 입력하세요... (⌘Enter 즉시 실행)"
            }
            value={testInput}
            onChange={(e) => {
              if (selectedScenarioId) {
                onSelectScenarioId("");
              }
              onTestInputChange(e.target.value);
            }}
            onKeyDown={(e) => {
              if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                e.preventDefault();
                if (canExecuteNow) {
                  onRun();
                }
              }
            }}
          />

          <div className="colab-run-controls row-inline">
            <select
              aria-label="빠른 입력 및 시나리오 선택"
              data-testid="colab-quick-input-select"
              className="select-control select-compact colab-quick-select"
              title="추천 프롬프트, 저장된 케이스, 멀티턴 시나리오 빠른 선택"
              value={
                selectedScenarioId ? `scenario::${selectedScenarioId}` : ""
              }
              onChange={(e) => handleQuickSelectChange(e.target.value)}
            >
              <option value="">빠른 입력 / 시나리오</option>
              {selectedScenarioId && (
                <option value="clear::input">직접 메시지 입력</option>
              )}
              <optgroup label="추천 프롬프트">
                <option value="suggest::smart">{smartSuggestion.label}</option>
              </optgroup>
              <optgroup label="저장된 케이스">
                {casesWithMessage.length === 0 ? (
                  <option value="" disabled>
                    저장된 케이스 없음
                  </option>
                ) : (
                  casesWithMessage.map((c) => (
                    <option key={c.id} value={`case::${c.id}`}>
                      {c.name}
                    </option>
                  ))
                )}
              </optgroup>
              <optgroup label="멀티턴 시나리오">
                {scenarios.length === 0 ? (
                  <option value="" disabled>
                    저장된 시나리오 없음
                  </option>
                ) : (
                  scenarios.map((sc) => (
                    <option key={sc.id} value={`scenario::${sc.id}`}>
                      {sc.name} ({sc.turns.length}턴)
                    </option>
                  ))
                )}
              </optgroup>
            </select>

            <label
              className="row-inline type-micro mono colab-cost-cap"
              title="단일 테스트 실행 최대 예상 비용 상한 (USD)"
            >
              <span>$</span>
              <input
                type="text"
                aria-label="즉시 실행 비용 상한 (USD)"
                className="input-control select-compact mono editor-cost-input"
                value={runCostCap}
                onChange={(e) => onRunCostCapChange(e.target.value)}
              />
            </label>

            <button
              type="button"
              className="btn btn-primary colab-run-btn"
              data-testid="editor-run-btn"
              disabled={!canExecuteNow}
              title={
                hasUnsavedChanges
                  ? `변경사항 자동 저장 후 격리 슬롯에서 즉시 실행 (${selectedRunner}/${selectedModel}${dataClassLabel ? ` · ${dataClassLabel}` : ""})`
                  : `격리 슬롯에서 즉시 실행 (${selectedRunner}/${selectedModel}${dataClassLabel ? ` · ${dataClassLabel}` : ""})`
              }
              onClick={onRun}
            >
              {runBusy && (
                <span className="editor-run-spinner" aria-hidden="true" />
              )}
              <span>{runBusy ? "실행 중..." : "▶ 실행"}</span>
            </button>
          </div>
        </div>

        {externalDisabled && (
          <div className="banner-notice warn">
            Local / Keyless 모드입니다. Ollama로 전환하거나 에이전트 인증을 설정해
            주세요.
          </div>
        )}

        {runError && <div className="banner-notice fail">{runError}</div>}

        {/* Colab Runtime Pill & Viewport Size Switcher */}
        <div className="colab-runtime-bar">
          <div className="colab-runtime-meta minw-0">
            {runBusy ? (
              <StatusBadge
                tone="info"
                dot
                mono
                testId="colab-status-badge"
              >
                RUNNING
              </StatusBadge>
            ) : statusBadge ? (
              <StatusBadge
                tone={statusBadge.tone}
                dot
                mono
                testId="colab-status-badge"
              >
                {statusBadge.label}
              </StatusBadge>
            ) : (
              <StatusBadge
                tone="neutral"
                dot
                mono
                testId="colab-status-badge"
              >
                IDLE
              </StatusBadge>
            )}

            <span
              className="type-micro mono secondary"
              data-testid="colab-runtime-agent"
            >
              {selectedRunner} / {selectedModel} · {selectedEffort}
            </span>

            {onOpenAgentCenter && (
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title="AI 에이전트 연결 설정"
                onClick={onOpenAgentCenter}
              >
                <span>에이전트</span>
              </button>
            )}

            {effectiveLastRun && (
              <span
                className="type-micro mono muted"
                data-testid="colab-runtime-metrics"
              >
                {effectiveLastRun.tokensIn}/{effectiveLastRun.tokensOut} tok ·{" "}
                {effectiveLastRun.durationMs}ms · $
                {effectiveLastRun.costUsd.toFixed(4)}
              </span>
            )}
          </div>

          <div className="colab-runtime-actions row-inline">
            <button
              type="button"
              className="btn btn-sm"
              data-testid="colab-copy-btn"
              disabled={!effectiveLastRun?.finalReply}
              title="실행 응답 클립보드 복사"
              onClick={handleCopyOutput}
            >
              <span>{copied ? "복사됨" : "복사"}</span>
            </button>

            <button
              type="button"
              className="btn btn-sm"
              data-testid="colab-inspector-btn"
              disabled={!effectiveLastRun}
              title="우측 Inspector에서 컨텍스트 원장 및 아티팩트 열기"
              onClick={() => {
                if (effectiveLastRun) {
                  void onInspectRun(effectiveLastRun.runId);
                }
              }}
            >
              <span>Inspector</span>
            </button>

            <div
              className="colab-size-group"
              role="group"
              aria-label="출력 스테이지 크기"
            >
              <button
                type="button"
                className={`colab-size-btn${resolvedSize === "compact" ? " active" : ""}`}
                data-testid="colab-size-compact"
                aria-pressed={resolvedSize === "compact"}
                title="기본 출력 높이"
                onClick={() => handleSizeChange("compact")}
              >
                기본
              </button>
              <button
                type="button"
                className={`colab-size-btn${resolvedSize === "expanded" ? " active" : ""}`}
                data-testid="colab-size-expanded"
                aria-pressed={resolvedSize === "expanded"}
                title="넓은 읽기 스테이지"
                onClick={() => handleSizeChange("expanded")}
              >
                넓게
              </button>
              <button
                type="button"
                className={`colab-size-btn${resolvedSize === "fullscreen" ? " active" : ""}`}
                data-testid="colab-size-fullscreen"
                aria-pressed={resolvedSize === "fullscreen"}
                title="전체화면 출력 스테이지 (Esc로 복귀)"
                onClick={() => handleSizeChange("fullscreen")}
              >
                전체화면
              </button>
            </div>
          </div>
        </div>

        {/* UnderlineTabs (zone="editor") */}
        <div className="colab-tabs-wrap" data-zone="editor">
          <UnderlineTabs
            accent="blue"
            ariaLabel="실행 결과 탭"
            activeId={resolvedTab}
            onSelect={(id) => handleTabChange(id as ColabOutputTab)}
            tabs={[
              {
                id: "output",
                label: "실행 결과",
                testId: "colab-tab-output",
              },
              {
                id: "trace",
                label: `스텝 트레이스 (${stepCount})`,
                testId: "colab-tab-trace",
              },
              {
                id: "followup",
                label: "멀티턴 & 메모",
                badge:
                  conversationTurns.length > 0
                    ? conversationTurns.length
                    : undefined,
                testId: "colab-tab-followup",
              },
            ]}
          />
        </div>

        {/* Output Stage Body */}
        <div
          className="colab-output-body"
          data-testid="editor-run-result"
        >
          {resolvedTab === "output" && (
            <>
              {runBusy ? (
                <div className="ui-card stack-sm" aria-busy="true">
                  <div className="type-micro muted">
                    {selectedRunner} · {selectedModel} 격리 슬롯에서 실행 중...
                  </div>
                  <div className="skeleton-stack">
                    <div className="skeleton-bar skeleton-bar-short" />
                    <div className="skeleton-bar" />
                    <div className="skeleton-bar skeleton-bar-med" />
                  </div>
                </div>
              ) : !effectiveLastRun ? (
                <div className="editor-run-empty">
                  <p className="type-micro muted">
                    테스트 요청을 입력하거나 빠른 입력을 선택한 뒤{" "}
                    <strong>▶ 실행</strong> (⌘Enter)을 누르면 응답과 트레이스가
                    표시됩니다.
                  </p>
                </div>
              ) : (
                <div className="stack-sm">
                  {effectiveLastRun.envFailureReason && (
                    <div className="banner-notice warn">
                      환경 오류: {effectiveLastRun.envFailureReason}
                    </div>
                  )}

                  <pre
                    className="code-block colab-reply-pre"
                    data-testid="colab-reply-pre"
                  >
                    {effectiveLastRun.finalReply || "(응답 없음)"}
                  </pre>

                  <div className="editor-next-ctas colab-followup-actions row-inline">
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      data-testid="colab-followup-optimize"
                      onClick={() => onOptimizeFromRun(effectiveLastRun)}
                    >
                      <IconSparkles size={12} />
                      <span>이 결과로 AI 개선</span>
                    </button>

                    <button
                      type="button"
                      className="btn btn-sm"
                      data-testid="colab-followup-ab"
                      onClick={onJumpToABCompare}
                    >
                      <span>A/B 비교</span>
                    </button>

                    {onSubmitQuickPlaybookNote && (
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid="colab-followup-playbook"
                        onClick={() => {
                          onPrefillQuickNoteFromRun(effectiveLastRun);
                          handleTabChange("followup");
                        }}
                      >
                        <IconPlaybook size={12} />
                        <span>플레이북 저장</span>
                      </button>
                    )}
                  </div>

                  {quickNoteFeedback && (
                    <div className="banner-notice pass">
                      {quickNoteFeedback}
                    </div>
                  )}
                </div>
              )}
            </>
          )}

          {resolvedTab === "trace" && (
            <div className="stack-xs">
              {!effectiveLastRun ? (
                <p className="type-micro muted">
                  아직 실행된 트레이스가 없습니다.
                </p>
              ) : effectiveLastRun.steps.length === 0 ? (
                <p className="type-micro muted">
                  세부 도구/스킬 호출 스텝이 기록되지 않았습니다.
                </p>
              ) : (
                <div className="editor-trace-list">
                  {effectiveLastRun.steps.map((st) => (
                    <button
                      key={st.stepSeq}
                      type="button"
                      className="editor-trace-step-btn"
                      onClick={() => void onInspectRun(effectiveLastRun.runId)}
                    >
                      <div className="row-between">
                        <span className="row-inline minw-0">
                          <StatusBadge
                            tone={st.isError ? "fail" : "neutral"}
                            mono
                          >
                            {st.kind}
                          </StatusBadge>
                          <strong className="type-micro">
                            #{st.stepSeq} {st.title}
                          </strong>
                        </span>
                        <span className="mono type-micro muted">
                          T{st.turnSeq} · {st.durationMs}ms · {st.tokens} tok
                        </span>
                      </div>
                      {st.summary && (
                        <span className="type-micro secondary">
                          {st.summary}
                        </span>
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          )}

          {resolvedTab === "followup" && (
            <div className="split-2 colab-followup-grid">
              {/* Multi-turn conversation & save scenario */}
              <div className="ui-card stack-sm minw-0">
                <div className="row-between">
                  <strong className="type-micro">
                    멀티턴 대화 ({conversationTurns.length} msgs)
                  </strong>
                  {conversationTurns.length > 0 && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={onClearConversationTurns}
                    >
                      <span>대화 초기화</span>
                    </button>
                  )}
                </div>

                {conversationTurns.length > 0 ? (
                  <div className="editor-turns-preview">
                    {conversationTurns.map((t, idx) => (
                      <div key={idx} className="editor-turn-row">
                        <StatusBadge
                          tone={t.role === "assistant" ? "info" : "neutral"}
                          mono
                        >
                          {t.role}
                        </StatusBadge>
                        <span className="type-micro secondary editor-turn-text">
                          {t.content}
                        </span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <p className="type-micro muted">
                    실행 후 상단 입력창에 후속 질문을 입력하면 멀티턴 대화가
                    누적됩니다.
                  </p>
                )}

                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control select-compact mono editor-scenario-input"
                    aria-label="멀티턴 시나리오 이름"
                    value={scenarioName}
                    onChange={(e) => onScenarioNameChange(e.target.value)}
                    placeholder="multi-turn-scenario-1"
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={
                      conversationTurns.filter((t) => t.role === "user")
                        .length === 0 && !testInput.trim()
                    }
                    onClick={onSaveMultiTurnScenario}
                  >
                    <span>멀티턴 시나리오로 저장</span>
                  </button>
                </div>

                {scenarioSavedNotice && (
                  <span className="type-micro mono muted">
                    {scenarioSavedNotice}
                  </span>
                )}
              </div>

              {/* Quick Playbook Note form */}
              {onSubmitQuickPlaybookNote && (
                <form
                  className="ui-card stack-sm minw-0"
                  onSubmit={onSubmitQuickPlaybookNote}
                >
                  <div className="row-between">
                    <strong className="type-micro">플레이북 빠른 메모</strong>
                    {effectiveLastRun && (
                      <span className="type-micro mono muted">
                        run {effectiveLastRun.runId.slice(0, 8)}
                      </span>
                    )}
                  </div>

                  <div className="filter-group">
                    {QUICK_NOTE_CATEGORIES.map((cat) => (
                      <button
                        key={cat.id}
                        type="button"
                        className={`filter-chip${
                          quickNoteCategory === cat.id ? " active" : ""
                        }`}
                        onClick={() => onQuickNoteCategoryChange(cat.id)}
                      >
                        {cat.label}
                      </button>
                    ))}
                  </div>

                  <input
                    type="text"
                    className="input-control"
                    aria-label="빠른 플레이북 노트 제목"
                    value={quickNoteTitle}
                    onChange={(e) => onQuickNoteTitleChange(e.target.value)}
                    placeholder="관찰한 인사이트 제목"
                  />

                  <textarea
                    className="textarea-control"
                    rows={3}
                    aria-label="빠른 플레이북 노트 내용"
                    value={quickNoteBody}
                    onChange={(e) => onQuickNoteBodyChange(e.target.value)}
                    placeholder="재현 조건과 개선 아이디어를 기록하세요..."
                  />

                  <div className="row-between">
                    {quickNoteFeedback ? (
                      <span className="type-micro mono secondary">
                        {quickNoteFeedback}
                      </span>
                    ) : (
                      <span className="type-micro muted">
                        Append-Only 플레이북 기록
                      </span>
                    )}
                    <button
                      type="submit"
                      className="btn btn-sm btn-primary"
                      disabled={
                        quickNoteBusy ||
                        !effectiveLastRun ||
                        !quickNoteTitle.trim() ||
                        !quickNoteBody.trim()
                      }
                    >
                      <span>
                        {quickNoteBusy ? "저장 중..." : "플레이북 저장"}
                      </span>
                    </button>
                  </div>
                </form>
              )}
            </div>
          )}
        </div>
    </section>
  );
};
