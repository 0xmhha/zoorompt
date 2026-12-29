import React, { useEffect, useMemo, useState } from "react";
import type {
  RunnerConfigDTO,
  RunnerDetailDTO,
  RunnerTestResultDTO,
  SecretStatusItem,
} from "../api/schemas";
import type { EffortLevel } from "../state/workspaceReducer";
import { HelpTip } from "./HelpTip";
import { IconAgent, IconLock } from "./Icons";

export interface AgentConnectModalProps {
  open: boolean;
  runnerDetails: RunnerDetailDTO[];
  runnerConfig: RunnerConfigDTO | null;
  secretsStatus: SecretStatusItem[];
  selectedRunner: string;
  selectedModel: string;
  selectedEffort: EffortLevel;
  loading?: boolean;
  onClose: () => void;
  onRefresh: () => Promise<void>;
  onSelectAgent: (runner: string, model: string, effort?: EffortLevel) => void;
  onTestRunner: (
    runner: string,
    model: string,
    effort?: EffortLevel,
  ) => Promise<RunnerTestResultDTO>;
  onSaveConfig: (cfg: RunnerConfigDTO) => Promise<RunnerConfigDTO | null>;
  onSaveSecret: (provider: string, secretValue: string) => Promise<void>;
}

const PRIORITY_MODEL_IDS = new Set([
  "opus",
  "sonnet",
  "gemini-4-neon-high",
  "gemini-4-hydrogen-high",
]);

const CLI_RUNNER_BINARY_PLACEHOLDERS: Record<string, string> = {
  claudecode: "/Users/username/.local/bin/claude",
  antigravity: "/Users/username/.local/bin/agy",
  codex: "/usr/local/bin/codex",
};

interface ApiSecretSpec {
  provider: string;
  aliases: string[];
  label: string;
  placeholder: string;
}

const API_RUNNER_SECRETS: Record<string, ApiSecretSpec> = {
  claudeapi: {
    provider: "anthropic_api_key",
    aliases: ["anthropic_api_key", "anthropic"],
    label: "Anthropic API Key",
    placeholder: "sk-ant-...",
  },
  openai: {
    provider: "openai_api_key",
    aliases: ["openai_api_key", "openai"],
    label: "OpenAI API Key",
    placeholder: "sk-...",
  },
};

function statusDotClass(r: RunnerDetailDTO): string {
  if (r.available && r.authReady) return "dot dot-pass";
  if (r.available) return "dot dot-warn";
  return "dot dot-fail";
}

function resolveInitialModel(
  r: RunnerDetailDTO,
  selectedRunner: string,
  selectedModel: string,
): string {
  if (r.id === selectedRunner && selectedModel.trim().length > 0) {
    return selectedModel;
  }
  if (r.defaultModel.trim().length > 0) {
    return r.defaultModel;
  }
  return r.recommendedModels[0]?.id ?? "";
}

export const AgentConnectModal: React.FC<AgentConnectModalProps> = ({
  open,
  runnerDetails,
  runnerConfig,
  secretsStatus,
  selectedRunner,
  selectedModel,
  selectedEffort,
  loading = false,
  onClose,
  onRefresh,
  onSelectAgent,
  onTestRunner,
  onSaveConfig,
  onSaveSecret,
}) => {
  const [cardModels, setCardModels] = useState<Record<string, string>>({});
  const [expandedRunners, setExpandedRunners] = useState<
    Record<string, boolean>
  >({});
  const [testingById, setTestingById] = useState<Record<string, boolean>>({});
  const [testResults, setTestResults] = useState<
    Record<string, RunnerTestResultDTO>
  >({});
  const [binaryDrafts, setBinaryDrafts] = useState<Record<string, string>>({});
  const [secretDrafts, setSecretDrafts] = useState<Record<string, string>>({});
  const [savingBinaryId, setSavingBinaryId] = useState<string | null>(null);
  const [savingSecretId, setSavingSecretId] = useState<string | null>(null);
  const [usingAgentId, setUsingAgentId] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [cardNotice, setCardNotice] = useState<
    Record<string, { kind: "pass" | "warn" | "fail"; text: string }>
  >({});

  const sortedRunners = useMemo(
    () => [...runnerDetails].sort((a, b) => a.priority - b.priority),
    [runnerDetails],
  );

  // Esc closes the modal; clear any unsent secret drafts & transient notices on close (N-08).
  useEffect(() => {
    if (!open) {
      setSecretDrafts({});
      setBinaryDrafts({});
      setCardNotice({});
      return;
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  // Keep binary override drafts synced when runnerConfig or runnerDetails refresh.
  useEffect(() => {
    if (!open) return;
    setBinaryDrafts((prev) => {
      const next: Record<string, string> = { ...prev };
      for (const r of runnerDetails) {
        if (next[r.id] === undefined) {
          next[r.id] =
            runnerConfig?.binaryOverrides?.[r.id] ?? r.customBinaryPath ?? "";
        }
      }
      return next;
    });
  }, [open, runnerDetails, runnerConfig]);

  if (!open) return null;

  const getChosenModel = (r: RunnerDetailDTO): string =>
    cardModels[r.id] ??
    resolveInitialModel(r, selectedRunner, selectedModel);

  const isSecretConfigured = (spec: ApiSecretSpec): boolean =>
    secretsStatus.some(
      (item) =>
        item.configured && spec.aliases.includes(item.provider.toLowerCase()),
    );

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await onRefresh();
    } finally {
      setRefreshing(false);
    }
  };

  const handleSelectAndPersist = async (r: RunnerDetailDTO) => {
    const chosenModel = getChosenModel(r);
    setUsingAgentId(r.id);
    try {
      onSelectAgent(r.id, chosenModel, selectedEffort);
      const nextCfg: RunnerConfigDTO = {
        defaultRunner: r.id,
        defaultModel: chosenModel,
        defaultEffort: selectedEffort,
        binaryOverrides: {
          ...(runnerConfig?.binaryOverrides ?? {}),
        },
      };
      await onSaveConfig(nextCfg);
      onClose();
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "기본 에이전트 설정 저장 실패";
      setCardNotice((prev) => ({
        ...prev,
        [r.id]: { kind: "warn", text: `선택됨 (설정 저장 경고: ${msg})` },
      }));
    } finally {
      setUsingAgentId(null);
    }
  };

  const handleTestLive = async (r: RunnerDetailDTO) => {
    const chosenModel = getChosenModel(r);
    setTestingById((prev) => ({ ...prev, [r.id]: true }));
    try {
      const result = await onTestRunner(r.id, chosenModel, selectedEffort);
      setTestResults((prev) => ({ ...prev, [r.id]: result }));
    } catch (err) {
      const message =
        err instanceof Error ? err.message : "연결 테스트 요청 중 오류가 발생했습니다.";
      setTestResults((prev) => ({
        ...prev,
        [r.id]: {
          ok: false,
          runner: r.id,
          model: chosenModel,
          answeredModel: "",
          version: r.version,
          latencyMs: 0,
          replyPreview: "",
          error: message,
          remediation:
            r.authHint ||
            "CLI 설치 경로 또는 인증(Keychain API 키 / OAuth 로그인) 상태를 확인한 뒤 다시 테스트하세요.",
        },
      }));
    } finally {
      setTestingById((prev) => ({ ...prev, [r.id]: false }));
    }
  };

  const handleSaveBinaryPath = async (
    e: React.FormEvent,
    r: RunnerDetailDTO,
  ) => {
    e.preventDefault();
    const rawPath = (binaryDrafts[r.id] ?? "").trim();
    const nextOverrides: Record<string, string> = {
      ...(runnerConfig?.binaryOverrides ?? {}),
    };
    if (rawPath.length > 0) {
      nextOverrides[r.id] = rawPath;
    } else {
      delete nextOverrides[r.id];
    }

    const nextCfg: RunnerConfigDTO = {
      defaultRunner: runnerConfig?.defaultRunner || selectedRunner,
      defaultModel: runnerConfig?.defaultModel || selectedModel,
      defaultEffort: runnerConfig?.defaultEffort || selectedEffort,
      binaryOverrides: nextOverrides,
    };

    setSavingBinaryId(r.id);
    try {
      await onSaveConfig(nextCfg);
      await onRefresh();
      setCardNotice((prev) => ({
        ...prev,
        [r.id]: {
          kind: "pass",
          text:
            rawPath.length > 0
              ? "커스텀 바이너리 경로를 저장하고 재탐지했습니다."
              : "경로 지정을 해제하고 기본 PATH로 재탐지했습니다.",
        },
      }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : "바이너리 경로 저장 실패";
      setCardNotice((prev) => ({
        ...prev,
        [r.id]: { kind: "fail", text: msg },
      }));
    } finally {
      setSavingBinaryId(null);
    }
  };

  const handleSaveApiKey = async (
    e: React.FormEvent,
    r: RunnerDetailDTO,
    spec: ApiSecretSpec,
  ) => {
    e.preventDefault();
    const value = (secretDrafts[r.id] ?? "").trim();
    if (value.length === 0) return;

    // N-08: Immediately clear password input state before awaiting network call.
    setSecretDrafts((prev) => ({ ...prev, [r.id]: "" }));
    setSavingSecretId(r.id);
    try {
      await onSaveSecret(spec.provider, value);
      await onRefresh();
      setCardNotice((prev) => ({
        ...prev,
        [r.id]: {
          kind: "pass",
          text: `${spec.label}가 OS Keychain에 안전하게 저장되었습니다 (값은 디스크나 UI에 남지 않습니다).`,
        },
      }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Keychain 저장 실패";
      setCardNotice((prev) => ({
        ...prev,
        [r.id]: { kind: "fail", text: msg },
      }));
    } finally {
      setSavingSecretId(null);
    }
  };

  return (
    <div
      className="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="agent-connect-modal-title"
      data-testid="agent-connect-modal"
      onClick={onClose}
    >
      <div
        className="modal-dialog agent-modal"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="stage-header">
          <div className="stack-xs minw-0">
            <div className="row">
              <IconAgent size={18} />
              <h2 id="agent-connect-modal-title" className="type-title">
                AI Agent Connection Center
              </h2>
              <HelpTip
                title="AI 에이전트 연결 방식"
                body="로컬에 설치된 CLI(Claude Code, Antigravity, Codex)는 기존 로그인 세션을 그대로 활용하며, API 러너는 OS Keychain에 저장된 키만 사용합니다."
                impact="여기서 선택한 에이전트와 모델이 편집기·플레이그라운드·AI 최적화·A/B 실험의 기본값으로 저장됩니다."
                align="left"
              />
            </div>
            <p className="prose type-micro muted">
              권장 우선순위: <strong>1순위 Claude Code Opus/Sonnet</strong> ·{" "}
              <strong>2순위 Antigravity Neon/Hydrogen</strong> · Claude API ·
              Ollama · OpenAI · Codex
            </p>
          </div>

          <div className="row">
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={refreshing || loading}
              onClick={() => void handleRefresh()}
            >
              <span>{refreshing ? "재탐지 중..." : "새로고침"}</span>
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={onClose}
              aria-label="Close AI Agent Connection Center"
            >
              <span>닫기 (Esc)</span>
            </button>
          </div>
        </div>

        <div className="modal-body stack-md">
          {loading && sortedRunners.length === 0 ? (
            <div className="skeleton-stack" aria-busy="true">
              <div className="skeleton-bar skeleton-bar-med" />
              <div className="skeleton-bar" />
              <div className="skeleton-bar skeleton-bar-short" />
              <p className="prose type-micro muted">
                로컬 CLI 및 API 연결 상태를 탐지하고 있습니다...
              </p>
            </div>
          ) : sortedRunners.length === 0 ? (
            <div className="empty-state-box">
              <h3 className="type-heading">탐지된 AI 에이전트가 없습니다</h3>
              <p className="prose">
                새로고침을 눌러 로컬 CLI(claude, agy, codex), Ollama, 또는
                Keychain API 키 상태를 다시 확인하세요.
              </p>
              <div className="row">
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  onClick={() => void handleRefresh()}
                >
                  <span>다시 탐지</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="stack-sm">
              {sortedRunners.map((r) => {
                const isActive = r.id === selectedRunner;
                const chosenModel = getChosenModel(r);
                const isTesting = Boolean(testingById[r.id]);
                const testResult = testResults[r.id];
                const notice = cardNotice[r.id];
                const isCliRunner = r.id in CLI_RUNNER_BINARY_PLACEHOLDERS;
                const apiSecretSpec = API_RUNNER_SECRETS[r.id];
                const keyConfigured = apiSecretSpec
                  ? isSecretConfigured(apiSecretSpec)
                  : false;

                return (
                  <article
                    key={r.id}
                    className={`runner-card${isActive ? " active" : ""}`}
                    data-testid={`runner-card-${r.id}`}
                  >
                    <div className="runner-card-head">
                      <div className="row minw-0">
                        <span
                          className={statusDotClass(r)}
                          aria-label={
                            r.available && r.authReady
                              ? "연결 준비됨"
                              : r.available
                                ? "인증 필요"
                                : "미설치"
                          }
                        />
                        <span className="pill mono type-micro">
                          #{r.priority}
                        </span>
                        <h3 className="type-heading">{r.name}</h3>
                        <span className="mono type-micro muted">{r.id}</span>
                        {isActive && (
                          <span className="pill type-micro">현재 사용 중</span>
                        )}
                      </div>

                      <div className="row">
                        {r.loopbackOnly && (
                          <span className="pill mono type-micro">
                            127.0.0.1
                          </span>
                        )}
                        {r.supportsHarness && (
                          <span className="pill mono type-micro">harness</span>
                        )}
                        {r.supportsControlled && (
                          <span className="pill mono type-micro">
                            controlled
                          </span>
                        )}
                        <span
                          className={`pill type-micro ${
                            r.authReady ? "pass" : "warn"
                          }`}
                        >
                          <span
                            className={`dot ${
                              r.authReady ? "dot-pass" : "dot-warn"
                            }`}
                          />
                          <span>
                            {r.authReady ? "연결 준비됨" : "인증 필요"}
                          </span>
                        </span>
                      </div>
                    </div>

                    <div className="stack-xs">
                      <p className="prose">{r.description}</p>
                      <div className="row-between type-micro mono muted">
                        <span>
                          {r.version
                            ? `버전: ${r.version}`
                            : r.available
                              ? "버전 정보 없음"
                              : "바이너리 미탐지"}
                          {r.resolvedPath ? ` · 경로: ${r.resolvedPath}` : ""}
                        </span>
                        {r.authHint && <span>{r.authHint}</span>}
                      </div>
                    </div>

                    {r.recommendedModels.length > 0 && (() => {
                      const allModels = r.recommendedModels;
                      const recommendedCount = allModels.filter(
                        (m) => m.recommended,
                      ).length;
                      const defaultVisible =
                        recommendedCount < 2
                          ? allModels.filter(
                              (m, idx) =>
                                idx < 3 || m.recommended || m.id === chosenModel,
                            )
                          : allModels.filter(
                              (m) => m.recommended || m.id === chosenModel,
                            );
                      const isExpanded = Boolean(expandedRunners[r.id]);
                      const visibleModels = isExpanded
                        ? allModels
                        : defaultVisible;
                      const hiddenCount =
                        allModels.length - defaultVisible.length;

                      return (
                        <div className="stack-xs">
                          <span className="type-micro muted">추천 모델</span>
                          <div
                            className="runner-model-chips"
                            role="group"
                            aria-label={`${r.name} 추천 모델 선택`}
                          >
                            {visibleModels.map((m) => {
                              const isModelSelected = chosenModel === m.id;
                              const isPriorityModel =
                                PRIORITY_MODEL_IDS.has(m.id) || m.recommended;
                              return (
                                <button
                                  key={m.id}
                                  type="button"
                                  className={`model-chip${
                                    isModelSelected ? " selected" : ""
                                  }`}
                                  aria-pressed={isModelSelected}
                                  onClick={() =>
                                    setCardModels((prev) => ({
                                      ...prev,
                                      [r.id]: m.id,
                                    }))
                                  }
                                >
                                  <span>{m.label}</span>
                                  <span className="mono type-micro muted">
                                    {m.id}
                                  </span>
                                  {isPriorityModel && (
                                    <span className="pill type-micro">추천</span>
                                  )}
                                </button>
                              );
                            })}
                            {hiddenCount > 0 && (
                              <button
                                type="button"
                                className="model-expand-btn"
                                aria-expanded={isExpanded}
                                onClick={() =>
                                  setExpandedRunners((prev) => ({
                                    ...prev,
                                    [r.id]: !prev[r.id],
                                  }))
                                }
                              >
                                {isExpanded
                                  ? "추천 모델만 보기"
                                  : `+ ${hiddenCount}개 모델 더 보기`}
                              </button>
                            )}
                          </div>
                        </div>
                      );
                    })()}

                    <div className="row-between">
                      <div className="row">
                        <button
                          type="button"
                          className="btn btn-primary btn-sm"
                          disabled={usingAgentId === r.id}
                          onClick={() => void handleSelectAndPersist(r)}
                          data-testid={`use-agent-${r.id}`}
                        >
                          <span>
                            {usingAgentId === r.id
                              ? "적용 중..."
                              : "이 에이전트 사용 (Use Agent)"}
                          </span>
                        </button>
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          disabled={isTesting}
                          onClick={() => void handleTestLive(r)}
                          data-testid={`test-agent-${r.id}`}
                        >
                          <span>
                            {isTesting
                              ? "실제 호출 테스트 중..."
                              : "연결 테스트 (Test Live)"}
                          </span>
                        </button>
                      </div>
                      <span className="mono type-micro muted">
                        선택 모델: <strong>{chosenModel || "default"}</strong>
                      </span>
                    </div>

                    {testResult && (
                      <div
                        className={`runner-test-result ${
                          testResult.ok ? "pass" : "fail"
                        }`}
                        role="status"
                        data-testid={`runner-test-result-${r.id}`}
                      >
                        {testResult.ok ? (
                          <div className="stack-xs">
                            <div className="runner-test-status-row mono type-micro">
                              <span className="dot dot-pass" />
                              <strong>
                                PASS · 응답 모델:{" "}
                                {testResult.answeredModel || testResult.model} ·{" "}
                                {Math.round(testResult.latencyMs)}ms
                              </strong>
                            </div>
                            {testResult.replyPreview && (
                              <p className="prose mono type-micro">
                                &ldquo;{testResult.replyPreview}&rdquo;
                              </p>
                            )}
                          </div>
                        ) : (
                          <div className="stack-xs">
                            <div className="runner-test-status-row mono type-micro">
                              <span className="dot dot-fail" />
                              <strong>
                                FAIL ·{" "}
                                {testResult.error ||
                                  "에이전트 호출에 실패했습니다."}
                              </strong>
                            </div>
                            {testResult.remediation && (
                              <p className="prose type-micro">
                                조치 방법: {testResult.remediation}
                              </p>
                            )}
                          </div>
                        )}
                      </div>
                    )}

                    {notice && (
                      <div
                        className={`banner-notice ${notice.kind}`}
                        role="status"
                      >
                        {notice.text}
                      </div>
                    )}

                    {isCliRunner && (
                      <details className="stack-xs">
                        <summary className="type-micro muted">
                          고급 설정 · 커스텀 CLI 바이너리 경로 지정
                        </summary>
                        <form
                          className="row mt-6"
                          onSubmit={(e) => void handleSaveBinaryPath(e, r)}
                        >
                          <label
                            htmlFor={`binary-override-${r.id}`}
                            className="sr-only"
                          >
                            {r.name} 커스텀 바이너리 경로
                          </label>
                          <input
                            id={`binary-override-${r.id}`}
                            type="text"
                            className="input-control mono"
                            placeholder={CLI_RUNNER_BINARY_PLACEHOLDERS[r.id]}
                            value={binaryDrafts[r.id] ?? ""}
                            onChange={(e) =>
                              setBinaryDrafts((prev) => ({
                                ...prev,
                                [r.id]: e.target.value,
                              }))
                            }
                          />
                          <button
                            type="submit"
                            className="btn btn-secondary btn-sm"
                            disabled={savingBinaryId === r.id}
                          >
                            <span>
                              {savingBinaryId === r.id
                                ? "저장 중..."
                                : "경로 저장 & 재탐지"}
                            </span>
                          </button>
                        </form>
                      </details>
                    )}

                    {apiSecretSpec && (
                      <details className="stack-xs">
                        <summary className="type-micro muted">
                          고급 설정 · OS Keychain API 키 등록 (
                          {keyConfigured ? "등록됨" : "미등록"})
                        </summary>
                        <form
                          className="row mt-6"
                          onSubmit={(e) =>
                            void handleSaveApiKey(e, r, apiSecretSpec)
                          }
                        >
                          <IconLock size={13} />
                          <label
                            htmlFor={`secret-input-${r.id}`}
                            className="sr-only"
                          >
                            {apiSecretSpec.label}
                          </label>
                          <input
                            id={`secret-input-${r.id}`}
                            type="password"
                            autoComplete="off"
                            className="input-control mono"
                            placeholder={`${apiSecretSpec.label} (${apiSecretSpec.placeholder}) — Keychain에만 저장`}
                            value={secretDrafts[r.id] ?? ""}
                            onChange={(e) =>
                              setSecretDrafts((prev) => ({
                                ...prev,
                                [r.id]: e.target.value,
                              }))
                            }
                          />
                          <button
                            type="submit"
                            className="btn btn-secondary btn-sm"
                            disabled={
                              savingSecretId === r.id ||
                              (secretDrafts[r.id] ?? "").trim().length === 0
                            }
                          >
                            <span>
                              {savingSecretId === r.id
                                ? "저장 중..."
                                : "Keychain에 저장"}
                            </span>
                          </button>
                        </form>
                      </details>
                    )}
                  </article>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
