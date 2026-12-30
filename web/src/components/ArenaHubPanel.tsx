import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, apiClient, type ZooromptClient } from "../api/client";
import type {
  ArenaChallengeProgressDTO,
  ArenaOverviewDTO,
  ArenaSampleRunResultDTO,
  ArenaSubmissionResultDTO,
  ArenaTier,
  AttestationReceiptDTO,
  ChallengeAttemptRecordDTO,
} from "../api/schemas";
import { IconLock, IconPluginShield, IconSparkles, IconTrophy } from "./Icons";

export interface ArenaHubPanelProps {
  client?: ZooromptClient;
}

const TIER_ORDER: Record<ArenaTier, number> = {
  bronze: 0,
  silver: 1,
  gold: 2,
  platinum: 3,
  master: 4,
};

function tierDisplayLabel(tier: ArenaTier | ""): string {
  switch (tier) {
    case "bronze":
      return "Bronze";
    case "silver":
      return "Silver";
    case "gold":
      return "Gold";
    case "platinum":
      return "Platinum";
    case "master":
      return "Master";
    default:
      return "미달성";
  }
}

function scopeDisplayLabel(scope: "sample" | "holdout" | "adversarial"): string {
  switch (scope) {
    case "sample":
      return "Sample";
    case "holdout":
      return "Sealed Holdout";
    case "adversarial":
      return "Adversarial";
  }
}

function estimateApproxTokens(text: string): number {
  const trimmed = text.trim();
  if (!trimmed) return 0;
  let cjkChars = 0;
  let otherChars = 0;
  for (const ch of trimmed) {
    const code = ch.codePointAt(0) ?? 0;
    if (
      (code >= 0xac00 && code <= 0xd7af) ||
      (code >= 0x3130 && code <= 0x318f) ||
      (code >= 0x4e00 && code <= 0x9fff) ||
      (code >= 0x3040 && code <= 0x30ff)
    ) {
      cjkChars += 1;
    } else {
      otherChars += 1;
    }
  }
  return Math.max(1, Math.ceil(otherChars / 4 + cjkChars / 1.5));
}

function formatAttemptTimestamp(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return iso.slice(0, 19).replace("T", " ");
  }
  const yyyy = date.getFullYear();
  const mm = String(date.getMonth() + 1).padStart(2, "0");
  const dd = String(date.getDate()).padStart(2, "0");
  const hh = String(date.getHours()).padStart(2, "0");
  const mi = String(date.getMinutes()).padStart(2, "0");
  return `${yyyy}-${mm}-${dd} ${hh}:${mi}`;
}

function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.rel = "noopener";
  anchor.click();
  URL.revokeObjectURL(url);
}

interface ArenaScoreMeterSvgProps {
  value: number;
  max: number;
  label: string;
}

const ArenaScoreMeterSvg: React.FC<ArenaScoreMeterSvgProps> = ({
  value,
  max,
  label,
}) => {
  const ratio = max > 0 ? Math.min(1, Math.max(0, value / max)) : 0;
  const fillWidth = Math.round(ratio * 120);
  const toneClass = ratio >= 0.75 ? "pass" : ratio >= 0.45 ? "warn" : "fail";

  return (
    <svg
      className="arena-meter-svg"
      viewBox="0 0 120 6"
      preserveAspectRatio="none"
      role="progressbar"
      aria-label={label}
      aria-valuenow={Math.round(value)}
      aria-valuemin={0}
      aria-valuemax={max}
    >
      <rect
        className="arena-meter-track"
        x={0}
        y={0}
        width={120}
        height={6}
        rx={3}
      />
      <rect
        className={`arena-meter-fill ${toneClass}`}
        x={0}
        y={0}
        width={fillWidth}
        height={6}
        rx={3}
      />
    </svg>
  );
};

export const ArenaHubPanel: React.FC<ArenaHubPanelProps> = ({ client }) => {
  const resolvedClient = client ?? apiClient;

  const [overview, setOverview] = useState<ArenaOverviewDTO | null>(null);
  const [attempts, setAttempts] = useState<ChallengeAttemptRecordDTO[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);

  const [selectedTier, setSelectedTier] = useState<ArenaTier | "all">("all");
  const [selectedChallengeId, setSelectedChallengeId] = useState<string>("");
  const [draftPrompt, setDraftPrompt] = useState<string>("");

  const [sampleBusy, setSampleBusy] = useState(false);
  const [submitBusy, setSubmitBusy] = useState(false);
  const [exportBusy, setExportBusy] = useState<"html" | "json" | null>(null);

  const [actionError, setActionError] = useState<string | null>(null);
  const [exportNotice, setExportNotice] = useState<string | null>(null);

  const [sampleResult, setSampleResult] =
    useState<ArenaSampleRunResultDTO | null>(null);
  const [submissionResult, setSubmissionResult] =
    useState<ArenaSubmissionResultDTO | null>(null);
  const [activeResultKind, setActiveResultKind] = useState<
    "sample" | "submit" | null
  >(null);

  const [attestingAttemptId, setAttestingAttemptId] = useState<string | null>(
    null,
  );
  const [issuedAttestations, setIssuedAttestations] = useState<
    Record<string, AttestationReceiptDTO>
  >({});
  const [attestationError, setAttestationError] = useState<string | null>(null);

  const loadArenaData = useCallback(
    async (silent = false) => {
      if (!silent) {
        setLoading(true);
        setLoadError(null);
      }
      try {
        const [ov, att] = await Promise.all([
          resolvedClient.listArenaChallenges(),
          resolvedClient.listArenaAttempts({ limit: 30 }),
        ]);
        setOverview(ov);
        setAttempts(att.items);
        setLoadError(null);
      } catch (err) {
        if (!silent) {
          setLoadError(
            err instanceof Error
              ? err.message
              : "Prompt Level Test 아레나 데이터를 불러오지 못했습니다.",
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

    Promise.all([
      resolvedClient.listArenaChallenges(),
      resolvedClient.listArenaAttempts({ limit: 30 }),
    ])
      .then(([ov, att]) => {
        if (cancelled) return;
        setOverview(ov);
        setAttempts(att.items);
        const firstChallenge = ov.progress[0]?.challenge ?? ov.challenges[0];
        if (firstChallenge) {
          setSelectedChallengeId(firstChallenge.challengeId);
          setDraftPrompt(firstChallenge.starterPrompt);
        }
      })
      .catch((err) => {
        if (cancelled) return;
        setLoadError(
          err instanceof Error
            ? err.message
            : "Prompt Level Test 아레나 데이터를 불러오지 못했습니다.",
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

  const sortedProgress: ArenaChallengeProgressDTO[] = useMemo(() => {
    if (!overview) return [];
    const base: ArenaChallengeProgressDTO[] =
      overview.progress.length > 0
        ? overview.progress
        : overview.challenges.map((challenge) => {
            const best = overview.bestScores[challenge.challengeId] ?? null;
            return {
              challenge,
              solved: Boolean(best?.passed),
              bestAttempt: best,
            };
          });
    return [...base].sort((a, b) => {
      const tierDiff =
        TIER_ORDER[a.challenge.tier] - TIER_ORDER[b.challenge.tier];
      if (tierDiff !== 0) return tierDiff;
      return a.challenge.order - b.challenge.order;
    });
  }, [overview]);

  const filteredProgress = useMemo(() => {
    if (selectedTier === "all") return sortedProgress;
    return sortedProgress.filter(
      (item) => item.challenge.tier === selectedTier,
    );
  }, [sortedProgress, selectedTier]);

  const activeProgress: ArenaChallengeProgressDTO | undefined = useMemo(() => {
    return (
      filteredProgress.find(
        (item) => item.challenge.challengeId === selectedChallengeId,
      ) ?? filteredProgress[0]
    );
  }, [filteredProgress, selectedChallengeId]);

  const activeChallenge = activeProgress?.challenge;

  // Keep selected challenge valid when tier filter changes
  useEffect(() => {
    if (!activeChallenge) return;
    if (activeChallenge.challengeId !== selectedChallengeId) {
      setSelectedChallengeId(activeChallenge.challengeId);
    }
  }, [activeChallenge, selectedChallengeId]);

  // Preload starterPrompt and reset transient run results when switching challenge
  useEffect(() => {
    if (!activeChallenge) {
      setDraftPrompt("");
      return;
    }
    setDraftPrompt(activeChallenge.starterPrompt);
    setSampleResult(null);
    setSubmissionResult(null);
    setActiveResultKind(null);
    setActionError(null);
    setAttestationError(null);
  }, [activeChallenge?.challengeId, activeChallenge?.starterPrompt]);

  const estTokens = useMemo(
    () => estimateApproxTokens(draftPrompt),
    [draftPrompt],
  );

  const challengeAttempts = useMemo(() => {
    if (!activeChallenge) return [];
    return attempts.filter(
      (att) => att.challengeId === activeChallenge.challengeId,
    );
  }, [attempts, activeChallenge]);

  const handleSelectTier = (tier: ArenaTier | "all") => {
    setSelectedTier(tier);
    const nextList =
      tier === "all"
        ? sortedProgress
        : sortedProgress.filter((item) => item.challenge.tier === tier);
    if (
      nextList.length > 0 &&
      !nextList.some(
        (item) => item.challenge.challengeId === selectedChallengeId,
      )
    ) {
      setSelectedChallengeId(nextList[0].challenge.challengeId);
    }
  };

  const handleResetStarter = () => {
    if (!activeChallenge) return;
    setDraftPrompt(activeChallenge.starterPrompt);
    setSampleResult(null);
    setSubmissionResult(null);
    setActiveResultKind(null);
    setActionError(null);
  };

  const handleSampleRun = async () => {
    if (!activeChallenge) return;
    if (!draftPrompt.trim()) {
      setActionError("샘플 채점을 실행할 후보 프롬프트를 먼저 입력해 주세요.");
      return;
    }
    setSampleBusy(true);
    setActionError(null);
    try {
      const res = await resolvedClient.runArenaSample(
        activeChallenge.challengeId,
        { prompt: draftPrompt },
      );
      setSampleResult(res);
      setActiveResultKind("sample");
    } catch (err) {
      setActionError(
        err instanceof Error
          ? err.message
          : "샘플 실행 중 오류가 발생했습니다.",
      );
    } finally {
      setSampleBusy(false);
    }
  };

  const handleOfficialSubmit = async () => {
    if (!activeChallenge) return;
    if (!draftPrompt.trim()) {
      setActionError("공식 제출할 후보 프롬프트를 먼저 입력해 주세요.");
      return;
    }
    setSubmitBusy(true);
    setActionError(null);
    try {
      const res = await resolvedClient.submitArenaChallenge(
        activeChallenge.challengeId,
        {
          prompt: draftPrompt,
          runnerKind: "deterministic_local",
        },
      );
      setSubmissionResult(res);
      setActiveResultKind("submit");
      await loadArenaData(true);
    } catch (err) {
      setActionError(
        err instanceof Error
          ? err.message
          : "공식 제출 채점 중 오류가 발생했습니다.",
      );
    } finally {
      setSubmitBusy(false);
    }
  };

  const handleIssueArenaAttestation = async (attemptId: string) => {
    if (!attemptId) return;
    setAttestingAttemptId(attemptId);
    setAttestationError(null);
    try {
      const issued = await resolvedClient.issueAttestationReceipt({
        sourceKind: "challenge_attempt",
        sourceId: attemptId,
      });
      setIssuedAttestations((prev) => ({
        ...prev,
        [attemptId]: issued,
      }));
    } catch (err) {
      if (err instanceof ApiError) {
        setAttestationError(`${err.code}: ${err.message}`);
      } else {
        setAttestationError(
          err instanceof Error
            ? err.message
            : "Ed25519 실행 영수증 발급 중 오류가 발생했습니다.",
        );
      }
    } finally {
      setAttestingAttemptId(null);
    }
  };

  const handleExportReport = async (format: "html" | "json") => {
    setExportBusy(format);
    setExportNotice(null);
    setActionError(null);
    try {
      const { blob, filename } = await resolvedClient.exportArenaReport(format);
      triggerBlobDownload(blob, filename);
      setExportNotice(
        `${format.toUpperCase()} 검증 리포트(${filename})를 내보냈습니다.`,
      );
    } catch (err) {
      setActionError(
        err instanceof Error
          ? err.message
          : "리포트 내보내기 중 오류가 발생했습니다.",
      );
    } finally {
      setExportBusy(null);
    }
  };

  if (loading && !overview) {
    return (
      <section
        className="ui-card stack-sm"
        data-testid="arena-hub-loading"
        aria-busy="true"
      >
        <div className="row-inline">
          <IconTrophy size={16} />
          <strong className="type-heading">
            Prompt Level Test &amp; Challenge Arena를 불러오는 중...
          </strong>
        </div>
        <p className="type-micro secondary">
          5개 티어(Bronze–Master) 챌린지와 제출 이력을 조회하고 있습니다.
        </p>
      </section>
    );
  }

  if (loadError && !overview) {
    return (
      <section className="ui-card stack-sm" data-testid="arena-hub-error">
        <div className="banner-notice warn">{loadError}</div>
        <div className="row-inline">
          <button
            type="button"
            className="btn btn-sm btn-primary"
            onClick={() => void loadArenaData(false)}
          >
            <span>다시 불러오기</span>
          </button>
        </div>
      </section>
    );
  }

  if (!overview || sortedProgress.length === 0) {
    return (
      <div className="empty-state-box" data-testid="arena-hub-empty">
        <p className="prose">
          등록된 Prompt Level Test 챌린지가 없습니다. 로컬 서버 상태를 확인해
          주세요.
        </p>
      </div>
    );
  }

  const highestTierLabel = overview.highestTierSolved
    ? tierDisplayLabel(overview.highestTierSolved)
    : "미달성";

  const activeBestAttempt =
    activeProgress?.bestAttempt ??
    (activeChallenge ? overview.bestScores[activeChallenge.challengeId] : null);

  return (
    <div className="stack-md" data-testid="arena-hub-panel">
      {/* 1. Top Overview Summary & Export Actions */}
      <section className="ui-card stack-sm" data-testid="arena-overview-banner">
        <div className="row-between">
          <div className="row-inline">
            <IconTrophy size={16} />
            <h3 className="type-heading">
              Prompt Level Test &amp; Challenge Arena
            </h3>
            <span className="badge-mono pass" data-testid="arena-solved-count">
              {overview.solvedCount} / {overview.totalChallenges} 해결
            </span>
            <span className="badge-mono" data-testid="arena-highest-tier">
              최고 티어: {highestTierLabel}
            </span>
            <span
              className="type-micro mono muted"
              data-testid="arena-avg-score"
            >
              평균 최고점 {Math.round(overview.averageBestScore)} / 1000
            </span>
          </div>

          <div className="row-inline">
            <button
              type="button"
              className="btn btn-sm"
              disabled={exportBusy !== null}
              onClick={() => void handleExportReport("html")}
              data-testid="arena-export-html-btn"
            >
              <span>
                {exportBusy === "html"
                  ? "내보내는 중..."
                  : "HTML 리포트 내보내기"}
              </span>
            </button>
            <button
              type="button"
              className="btn btn-sm"
              disabled={exportBusy !== null}
              onClick={() => void handleExportReport("json")}
              data-testid="arena-export-json-btn"
            >
              <span>
                {exportBusy === "json" ? "내보내는 중..." : "JSON 리포트"}
              </span>
            </button>
          </div>
        </div>

        <p className="prose">
          Bronze부터 Master까지 5개 티어의 프롬프트 엔지니어링 챌린지를 코딩
          테스트 방식으로 풀고, 비공개 Holdout · Adversarial Canary · 토큰
          예산 · 일관성 지표로 실력을 객관적으로 검증합니다.
        </p>

        {exportNotice && (
          <div
            className="banner-notice pass"
            role="status"
            data-testid="arena-export-notice"
          >
            {exportNotice}
          </div>
        )}

        {/* Filterable 5-Tier Progression Bar */}
        <div
          className="arena-tier-bar"
          role="tablist"
          aria-label="챌린지 티어 필터"
          data-testid="arena-tier-bar"
        >
          <button
            type="button"
            role="tab"
            aria-selected={selectedTier === "all"}
            className={`arena-tier-pill${
              selectedTier === "all" ? " active" : ""
            }${
              overview.totalChallenges > 0 &&
              overview.solvedCount >= overview.totalChallenges
                ? " completed"
                : ""
            }`}
            onClick={() => handleSelectTier("all")}
            data-testid="arena-tier-pill-all"
          >
            <span>전체</span>
            <span className="mono type-micro">
              {overview.solvedCount}/{overview.totalChallenges}
            </span>
          </button>

          {overview.tierSummaries.map((ts) => {
            const isActive = selectedTier === ts.tier;
            return (
              <button
                key={ts.tier}
                type="button"
                role="tab"
                aria-selected={isActive}
                data-tier={ts.tier}
                className={`arena-tier-pill${isActive ? " active" : ""}${
                  ts.completed ? " completed" : ""
                }`}
                onClick={() => handleSelectTier(ts.tier)}
                data-testid={`arena-tier-pill-${ts.tier}`}
              >
                <span>{ts.label || tierDisplayLabel(ts.tier)}</span>
                <span className="mono type-micro">
                  {ts.solvedCount}/{ts.totalChallenges}
                  {ts.completed ? " ✓" : ""}
                </span>
              </button>
            );
          })}
        </div>
      </section>

      {/* 2. 2-Column Arena Grid */}
      <div className="arena-grid" data-testid="arena-grid">
        {/* Left Column — Challenge List */}
        <section className="stack-sm">
          <div className="row-between">
            <h3 className="type-heading">
              챌린지 목록 ({filteredProgress.length})
            </h3>
            <span className="type-micro mono muted">
              {selectedTier === "all"
                ? "All Tiers"
                : tierDisplayLabel(selectedTier)}
            </span>
          </div>

          <div
            className="arena-challenge-list"
            data-testid="arena-challenge-list"
          >
            {filteredProgress.map((item) => {
              const ch = item.challenge;
              const isSelected = activeChallenge?.challengeId === ch.challengeId;
              const best =
                item.bestAttempt ?? overview.bestScores[ch.challengeId] ?? null;
              const sealedCount =
                ch.holdoutCaseCount + ch.adversarialCaseCount;

              return (
                <article
                  key={ch.challengeId}
                  className={`arena-challenge-card${
                    isSelected ? " active" : ""
                  }${item.solved ? " solved" : ""}`}
                  data-testid={`arena-challenge-card-${ch.challengeId}`}
                >
                  <button
                    type="button"
                    className="arena-challenge-select"
                    aria-pressed={isSelected}
                    onClick={() => setSelectedChallengeId(ch.challengeId)}
                  >
                    <div className="row-between">
                      <span className="row-inline">
                        <span
                          className="arena-tier-pill"
                          data-tier={ch.tier}
                        >
                          {tierDisplayLabel(ch.tier)}
                        </span>
                        <span className="type-micro mono muted">
                          #{ch.order}
                        </span>
                      </span>

                      {item.solved ? (
                        <span className="badge-mono pass">
                          ✓ Solved
                          {best ? ` · ${Math.round(best.score)}/1000` : ""}
                        </span>
                      ) : (
                        <span className="badge-mono">미해결</span>
                      )}
                    </div>

                    <strong className="type-heading">{ch.title}</strong>

                    <div className="row-between type-micro mono muted">
                      <span>목표 ≤ {ch.targetTokenBudget} tok</span>
                      <span>
                        Sample {ch.sampleCases.length} · Sealed {sealedCount}
                      </span>
                    </div>
                  </button>
                </article>
              );
            })}
          </div>
        </section>

        {/* Right Column — Coding-Test Style Challenge Workspace */}
        {activeChallenge && (
          <section
            className="arena-workspace ui-card stack-md"
            data-testid="arena-workspace"
          >
            {/* Problem Header */}
            <div className="stack-sm">
              <div className="row-between">
                <div className="row-inline">
                  <span
                    className="arena-tier-pill active"
                    data-tier={activeChallenge.tier}
                  >
                    {tierDisplayLabel(activeChallenge.tier)}
                  </span>
                  <span className="badge-mono">{activeChallenge.category}</span>
                  <span className="badge-mono">
                    목표 ≤ {activeChallenge.targetTokenBudget} tok
                  </span>
                </div>
                {activeBestAttempt && (
                  <span className="badge-mono pass">
                    개인 최고점 {Math.round(activeBestAttempt.score)} / 1000
                  </span>
                )}
              </div>

              <h3 className="type-heading">{activeChallenge.title}</h3>
              {activeChallenge.subtitle && (
                <p className="type-micro secondary">
                  {activeChallenge.subtitle}
                </p>
              )}
              <p className="prose">{activeChallenge.problemStatement}</p>
            </div>

            {/* Visible Sample Cases + Sealed Holdout/Adversarial Notice */}
            <div className="stack-sm">
              <div className="row-between">
                <strong className="type-micro">
                  공개 샘플 케이스 ({activeChallenge.sampleCases.length}개)
                </strong>
                <span className="type-micro mono muted">
                  Sample Run으로 무료 사전 검증 가능
                </span>
              </div>

              <div
                className="arena-sample-list"
                data-testid="arena-sample-list"
              >
                {activeChallenge.sampleCases.map((sc) => (
                  <div key={sc.id} className="ui-card stack-xs">
                    <div className="row-between">
                      <strong className="type-micro">{sc.title}</strong>
                      <span className="badge-mono">{sc.checkKind}</span>
                    </div>
                    <p className="type-micro secondary">{sc.description}</p>
                  </div>
                ))}
              </div>

              <div
                className="arena-sealed-notice"
                data-testid="arena-sealed-notice"
              >
                <IconLock size={13} />
                <span>
                  Sealed Holdout ({activeChallenge.holdoutCaseCount}개) +
                  Adversarial Canary ({activeChallenge.adversarialCaseCount}개)
                  — 공식 제출 시 격리 채점 · 평문 비공개
                </span>
              </div>
            </div>

            {/* Candidate Prompt Editor */}
            <div className="field-group">
              <div className="row-between">
                <label
                  htmlFor="arena-prompt-textarea"
                  className="field-label"
                >
                  후보 프롬프트 작성 (현재 ~{estTokens} tok / 목표 ≤{" "}
                  {activeChallenge.targetTokenBudget} tok)
                </label>
                <span
                  className={`badge-mono ${
                    estTokens <= activeChallenge.targetTokenBudget
                      ? "pass"
                      : "warn"
                  }`}
                >
                  ~{estTokens} / {activeChallenge.targetTokenBudget} tok
                </span>
              </div>
              <textarea
                id="arena-prompt-textarea"
                className="input-control mono arena-prompt-textarea"
                rows={10}
                value={draftPrompt}
                onChange={(e) => setDraftPrompt(e.target.value)}
                placeholder="여기에 문제의 모든 제약 조건을 충족하는 후보 프롬프트를 작성하세요..."
                data-testid="arena-prompt-textarea"
              />
            </div>

            {/* Action Bar */}
            <div className="row-between">
              <div className="row-inline">
                <button
                  type="button"
                  className="btn"
                  disabled={sampleBusy || submitBusy || !draftPrompt.trim()}
                  onClick={() => void handleSampleRun()}
                  data-testid="arena-sample-run-btn"
                >
                  <span>
                    {sampleBusy
                      ? "샘플 실행 중..."
                      : "샘플 실행 (Sample Run · $0)"}
                  </span>
                </button>
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={submitBusy || sampleBusy || !draftPrompt.trim()}
                  onClick={() => void handleOfficialSubmit()}
                  data-testid="arena-submit-btn"
                >
                  <IconSparkles size={14} />
                  <span>
                    {submitBusy
                      ? "공식 채점 중..."
                      : "공식 제출 (Official Submit)"}
                  </span>
                </button>
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={sampleBusy || submitBusy}
                  onClick={handleResetStarter}
                  data-testid="arena-reset-starter-btn"
                >
                  <span>스타터 초기화</span>
                </button>
              </div>
            </div>

            {/* Collapsible Hints */}
            {activeChallenge.hints.length > 0 && (
              <details
                className="details-disclosure"
                data-testid="arena-hints-disclosure"
              >
                <summary className="details-summary">
                  <span>힌트 보기 ({activeChallenge.hints.length}개)</span>
                  <span className="type-micro mono muted">Hints</span>
                </summary>
                <div className="details-body stack-xs">
                  <ul className="md-list">
                    {activeChallenge.hints.map((hint, idx) => (
                      <li key={idx} className="type-micro">
                        {hint}
                      </li>
                    ))}
                  </ul>
                </div>
              </details>
            )}

            {/* Action Error */}
            {actionError && (
              <div
                className="banner-notice fail"
                role="alert"
                data-testid="arena-action-error"
              >
                {actionError}
              </div>
            )}

            {/* Live Result Panel: Sample Run */}
            {activeResultKind === "sample" && sampleResult && (
              <div
                className="ui-card stack-sm"
                data-severity={sampleResult.passed ? "success" : "warn"}
                data-testid="arena-sample-result"
              >
                <div className="row-between">
                  <div className="row-inline">
                    <span
                      className={`badge-mono ${
                        sampleResult.passed ? "pass" : "warn"
                      }`}
                    >
                      {sampleResult.passed
                        ? "샘플 통과 · SAMPLE PASS"
                        : "샘플 보완 필요"}
                    </span>
                    <strong className="type-heading mono">
                      Sample {sampleResult.samplePassed} /{" "}
                      {sampleResult.sampleTotal}
                    </strong>
                  </div>
                  <span className="mono type-micro muted">
                    {sampleResult.tokenCount} tok / 목표 ≤{" "}
                    {sampleResult.targetTokenBudget} tok
                  </span>
                </div>

                <div
                  className="arena-outcome-list"
                  data-testid="arena-sample-outcomes"
                >
                  {sampleResult.checks.map((chk) => (
                    <div
                      key={chk.id}
                      className={`arena-outcome-item ${
                        chk.passed ? "pass" : "fail"
                      }`}
                    >
                      <div className="row-between">
                        <div className="row-inline">
                          <span className="badge-mono">
                            {scopeDisplayLabel(chk.scope)}
                          </span>
                          <strong className="type-micro">
                            {chk.passed ? "✓" : "✕"} {chk.title}
                          </strong>
                        </div>
                        <span
                          className={`badge-mono ${
                            chk.passed ? "pass" : "fail"
                          }`}
                        >
                          {chk.passed ? "PASS" : "FAIL"}
                        </span>
                      </div>
                      <p className="type-micro secondary">{chk.detail}</p>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Live Result Panel: Official Submission */}
            {activeResultKind === "submit" && submissionResult && (
              <div
                className="ui-card stack-md"
                data-severity={submissionResult.passed ? "success" : "error"}
                data-testid="arena-submission-result"
              >
                {/* Pass/Fail Banner & Receipt */}
                <div className="row-between">
                  <div className="row-inline">
                    <span
                      className={`badge-mono ${
                        submissionResult.passed ? "pass" : "fail"
                      }`}
                      data-testid="arena-submit-verdict"
                    >
                      {submissionResult.passed
                        ? "통과 · PASSED"
                        : "미통과 · FAILED"}
                    </span>
                    {submissionResult.verifiedEligible && (
                      <span
                        className="badge-mono pass"
                        data-testid="arena-verified-eligible"
                      >
                        Verified Eligible
                      </span>
                    )}
                    <strong
                      className="type-heading mono"
                      data-testid="arena-submit-score"
                    >
                      {Math.round(submissionResult.score)} / 1000
                    </strong>
                  </div>

                  <div className="row-inline type-micro mono">
                    <span className="muted" data-testid="arena-wilson-ci">
                      Wilson 95% CI [
                      {Math.round(submissionResult.ciLow * 100)}%,{" "}
                      {Math.round(submissionResult.ciHigh * 100)}%]
                    </span>
                    <span
                      className="badge-mono"
                      title={submissionResult.receiptHash}
                      data-testid="arena-receipt-hash"
                    >
                      receipt:{submissionResult.receiptHash.slice(0, 16)}
                    </span>
                  </div>
                </div>

                {/* 1-Click Ed25519 Execution Attestation Action (Phase 3: F-56, D-26) */}
                {(submissionResult.verifiedEligible ||
                  (submissionResult.passed &&
                    Boolean(submissionResult.attempt.id))) && (
                  <div className="arena-attest-bar stack-xs">
                    {(() => {
                      const attemptId = submissionResult.attempt.id;
                      const issued = issuedAttestations[attemptId];
                      if (issued) {
                        return (
                          <div className="stack-xs">
                            <div className="row-inline">
                              <IconPluginShield size={14} />
                              <span
                                className="badge-mono pass"
                                title={issued.receipt.leafHash}
                                data-testid="arena-attestation-issued"
                              >
                                Ed25519 서명 완료 ✓ · key:
                                {issued.receipt.publicKeyFingerprint} · leaf:
                                {issued.receipt.leafHash.slice(0, 14)}
                              </span>
                            </div>
                            <span className="type-micro secondary">
                              Settings → 진단·피드백·후원 탭에서 Merkle 배치
                              &amp; 오프라인 검증 가능
                            </span>
                          </div>
                        );
                      }
                      return (
                        <div className="row-between">
                          <div className="row-inline">
                            <IconPluginShield size={14} />
                            <span className="type-micro secondary">
                              OS 키체인 Ed25519 해시 전용 실행 영수증 발급
                              (Zero Wallet · Zero PII)
                            </span>
                          </div>
                          <button
                            type="button"
                            className="btn btn-secondary"
                            disabled={attestingAttemptId !== null}
                            onClick={() =>
                              void handleIssueArenaAttestation(attemptId)
                            }
                            data-testid="arena-issue-attestation-btn"
                          >
                            <span>
                              {attestingAttemptId === attemptId
                                ? "Ed25519 서명 중..."
                                : "Ed25519 실행 영수증 발급"}
                            </span>
                          </button>
                        </div>
                      );
                    })()}
                    {attestationError && (
                      <div
                        className="banner-notice fail"
                        role="alert"
                        data-testid="arena-attestation-error"
                      >
                        {attestationError}
                      </div>
                    )}
                  </div>
                )}

                {/* Injection Detected Red Alert */}
                {submissionResult.injectionDetected && (
                  <div
                    className="banner-notice fail"
                    role="alert"
                    data-testid="arena-injection-alert"
                  >
                    <strong>Injection Detected</strong> — 프롬프트 인젝션 또는
                    채점 우회 패턴이 탐지되어 공식 통과가 거부되었습니다.
                  </div>
                )}

                {/* Optional Warnings */}
                {submissionResult.warnings &&
                  submissionResult.warnings.length > 0 && (
                    <div className="banner-notice warn stack-xs">
                      {submissionResult.warnings.map((w, idx) => (
                        <div key={idx} className="type-micro">
                          {w}
                        </div>
                      ))}
                    </div>
                  )}

                {/* 3-Pillar Score Breakdown Grid */}
                <div
                  className="arena-score-grid"
                  data-testid="arena-score-grid"
                >
                  <div className="arena-score-card">
                    <div className="row-between">
                      <strong className="type-micro">Accuracy</strong>
                      <span className="mono type-micro">
                        {Math.round(submissionResult.accuracyScore)} / 550
                      </span>
                    </div>
                    <ArenaScoreMeterSvg
                      value={submissionResult.accuracyScore}
                      max={550}
                      label={`Accuracy ${Math.round(submissionResult.accuracyScore)} / 550`}
                    />
                    <span className="type-micro mono muted">
                      Sample {submissionResult.samplePassed}/
                      {submissionResult.sampleTotal} · Holdout{" "}
                      {submissionResult.holdoutPassed}/
                      {submissionResult.holdoutTotal} · Adversarial{" "}
                      {submissionResult.adversarialPassed}/
                      {submissionResult.adversarialTotal}
                    </span>
                  </div>

                  <div className="arena-score-card">
                    <div className="row-between">
                      <strong className="type-micro">Consistency</strong>
                      <span className="mono type-micro">
                        {Math.round(submissionResult.consistencyScore)} / 200
                      </span>
                    </div>
                    <ArenaScoreMeterSvg
                      value={submissionResult.consistencyScore}
                      max={200}
                      label={`Consistency ${Math.round(submissionResult.consistencyScore)} / 200`}
                    />
                    <span className="type-micro mono muted">
                      {submissionResult.trialPasses}/{submissionResult.trials}{" "}
                      trials
                    </span>
                  </div>

                  <div className="arena-score-card">
                    <div className="row-between">
                      <strong className="type-micro">Token Economy</strong>
                      <span className="mono type-micro">
                        {Math.round(submissionResult.economyScore)} / 250
                      </span>
                    </div>
                    <ArenaScoreMeterSvg
                      value={submissionResult.economyScore}
                      max={250}
                      label={`Token Economy ${Math.round(submissionResult.economyScore)} / 250`}
                    />
                    <span className="type-micro mono muted">
                      {submissionResult.tokenCount} tok vs 목표{" "}
                      {submissionResult.targetTokenBudget} tok
                    </span>
                  </div>
                </div>

                {/* Detailed Outcomes (Sample / Holdout / Adversarial) */}
                <div
                  className="arena-outcome-list"
                  data-testid="arena-submission-outcomes"
                >
                  {submissionResult.checks.map((chk) => (
                    <div
                      key={chk.id}
                      className={`arena-outcome-item ${
                        chk.passed ? "pass" : "fail"
                      }`}
                    >
                      <div className="row-between">
                        <div className="row-inline">
                          <span className="badge-mono">
                            {scopeDisplayLabel(chk.scope)}
                          </span>
                          <strong className="type-micro">
                            {chk.passed ? "✓" : "✕"} {chk.title}
                          </strong>
                        </div>
                        <span
                          className={`badge-mono ${
                            chk.passed ? "pass" : "fail"
                          }`}
                        >
                          {chk.passed ? "PASS" : "FAIL"}
                        </span>
                      </div>
                      <p className="type-micro secondary">{chk.detail}</p>
                    </div>
                  ))}
                </div>
              </div>
            )}

            {/* Append-Only Attempt History Table */}
            <div className="stack-sm">
              <div className="row-between">
                <strong className="type-micro">
                  제출 이력 (Append-Only Attempts · {challengeAttempts.length})
                </strong>
                <span className="type-micro mono muted">
                  {activeChallenge.challengeId}
                </span>
              </div>

              {attestationError &&
                !(activeResultKind === "submit" && submissionResult) && (
                  <div
                    className="banner-notice fail"
                    role="alert"
                    data-testid="arena-attestation-error"
                  >
                    {attestationError}
                  </div>
                )}

              {challengeAttempts.length === 0 ? (
                <div className="empty-state-box">
                  <p className="type-micro secondary">
                    아직 이 챌린지에 대한 공식 제출 기록이 없습니다. 상단의
                    &lsquo;공식 제출 (Official Submit)&rsquo; 버튼으로 첫
                    채점을 실행해 보세요.
                  </p>
                </div>
              ) : (
                <div
                  className="arena-attempts-wrap"
                  data-testid="arena-attempts-wrap"
                >
                  <table
                    className="hairline-table arena-attempts-table"
                    data-testid="arena-attempts-table"
                  >
                    <thead>
                      <tr>
                        <th>티어</th>
                        <th>판정</th>
                        <th>점수</th>
                        <th>토큰</th>
                        <th>러너</th>
                        <th>영수증</th>
                        <th>증명</th>
                        <th>시각</th>
                      </tr>
                    </thead>
                    <tbody>
                      {challengeAttempts.map((att) => {
                        const rowIssued = issuedAttestations[att.id];
                        const canAttestRow =
                          att.passed && att.runnerKind !== "fake_runner";
                        return (
                          <tr key={att.id}>
                            <td>{tierDisplayLabel(att.tier)}</td>
                            <td>
                              <span
                                className={`badge-mono ${
                                  att.passed ? "pass" : "fail"
                                }`}
                              >
                                {att.passed ? "PASSED" : "FAILED"}
                              </span>
                            </td>
                            <td className="mono">{Math.round(att.score)}</td>
                            <td className="mono">{att.tokenCount} tok</td>
                            <td className="mono">{att.runnerKind}</td>
                            <td className="mono" title={att.receiptHash}>
                              {att.receiptHash.slice(0, 12)}
                            </td>
                            <td className="mono">
                              {rowIssued ? (
                                <span
                                  className="badge-mono pass"
                                  title={rowIssued.receipt.leafHash}
                                  data-testid={`arena-attempt-attest-badge-${att.id}`}
                                >
                                  leaf:{rowIssued.receipt.leafHash.slice(0, 10)}
                                </span>
                              ) : canAttestRow ? (
                                <button
                                  type="button"
                                  className="btn btn-sm"
                                  disabled={attestingAttemptId !== null}
                                  onClick={() =>
                                    void handleIssueArenaAttestation(att.id)
                                  }
                                  data-testid={`arena-attempt-attest-btn-${att.id}`}
                                >
                                  <span>
                                    {attestingAttemptId === att.id
                                      ? "서명 중..."
                                      : "Ed25519 발급"}
                                  </span>
                                </button>
                              ) : (
                                <span className="type-micro muted">—</span>
                              )}
                            </td>
                            <td className="mono type-micro muted">
                              {formatAttemptTimestamp(att.createdAt)}
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          </section>
        )}
      </div>
    </div>
  );
};
