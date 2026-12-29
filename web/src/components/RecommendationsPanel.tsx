import React, { useCallback, useEffect, useId, useMemo, useState } from "react";
import { apiClient, type ZooromptClient } from "../api/client";
import type {
  ProjectDTO,
  RecommendationBundleResponseDTO,
  RecommendationMatchDTO,
  RecommendationMatchReportDTO,
  RecommendationPatternDTO,
  VersionDTO,
} from "../api/schemas";
import { HelpTip } from "./HelpTip";
import { IconPlaybook, IconPluginShield, IconSparkles } from "./Icons";

export interface RecommendationsPanelProps {
  client?: ZooromptClient;
  project?: ProjectDTO | null;
  activeVersion?: VersionDTO | null;
  activeFilePath?: string;
  onSaveToPlaybook?: (input: {
    title: string;
    body: string;
    kind?: "learning" | "rule" | "anti_pattern";
    tags?: string[];
  }) => Promise<void> | void;
}

type PatternCategory = RecommendationPatternDTO["category"];
type CategoryFilter = "all" | PatternCategory;
type ModelFamilyFilter = "all" | "claude" | "openai" | "gemini";

const CATEGORY_ORDER: PatternCategory[] = [
  "token_economy",
  "structure",
  "clarity",
  "safety",
  "placement",
  "reasoning",
];

const CATEGORY_META: Record<
  PatternCategory,
  { label: string; badgeClass: string }
> = {
  token_economy: { label: "토큰 절감", badgeClass: "pass" },
  structure: { label: "구조화", badgeClass: "" },
  clarity: { label: "명확성", badgeClass: "" },
  safety: { label: "안전성", badgeClass: "warn" },
  placement: { label: "배치 최적화", badgeClass: "warn" },
  reasoning: { label: "추론 효율", badgeClass: "pass" },
};

const MODEL_FAMILY_OPTIONS: { value: ModelFamilyFilter; label: string }[] = [
  { value: "all", label: "전체 모델 (all)" },
  { value: "claude", label: "Claude" },
  { value: "openai", label: "OpenAI" },
  { value: "gemini", label: "Gemini" },
];

const SAMPLE_DIAGNOSTIC_PROMPT = `안녕하세요, 당신은 20년 경력의 세계 최고의 AI 엔지니어입니다. 항상 모든 단계를 최대한 길게 설명하고, 가능하면 적당히 JSON으로 답해주세요.
다음 사용자 문서를 요약해 주세요: {{document}}
웬만하면 추측은 피해주시고 부탁드립니다.`;

function formatTokenSavingsPct(pct: number): string {
  if (!Number.isFinite(pct)) return "0%";
  const rounded = Math.round(pct * 10) / 10;
  return Number.isInteger(rounded) ? `${rounded}%` : `${rounded.toFixed(1)}%`;
}

function formatPassRateDelta(delta: number): string {
  if (!Number.isFinite(delta)) return "+0%p";
  const pp = delta * 100;
  const sign = pp >= 0 ? "+" : "";
  return `${sign}${pp.toFixed(0)}%p`;
}

function matchesModelFamily(
  families: string[],
  selected: ModelFamilyFilter,
): boolean {
  if (selected === "all") return true;
  const lower = families.map((f) => f.toLowerCase());
  return lower.includes("all") || lower.includes(selected);
}

function formatPlaybookBody(
  pattern: RecommendationPatternDTO,
  match?: RecommendationMatchDTO,
): string {
  const lines: string[] = [
    pattern.summary,
    "",
    `[실행 지침] ${pattern.actionableGuidance}`,
    "",
    `[통계 근거] k=${pattern.sampleCount} (${pattern.evidenceLevel}) · 토큰 -${formatTokenSavingsPct(pattern.avgTokenSavingsPct)} · 통과율 ${formatPassRateDelta(pattern.avgPassRateDelta)}`,
  ];
  if (match && match.matchedSignals.length > 0) {
    lines.push(
      `[탐지된 신호] ${match.matchedSignals.join(", ")} (적합도 ${Math.round(match.relevanceScore * 100)}%, 예상 절감 -${match.estimatedTokensSaved} tok)`,
    );
  }
  lines.push(
    "",
    "[Before]",
    pattern.beforeExcerpt,
    "",
    "[After]",
    pattern.afterExcerpt,
    "",
    `출처: ${pattern.citationSource}`,
  );
  return lines.join("\n");
}

interface PatternCardProps {
  pattern: RecommendationPatternDTO;
  match?: RecommendationMatchDTO;
  canSaveToPlaybook: boolean;
  isSaving: boolean;
  isSaved: boolean;
  onSave: (
    pattern: RecommendationPatternDTO,
    match?: RecommendationMatchDTO,
  ) => void;
}

const PatternCard: React.FC<PatternCardProps> = ({
  pattern,
  match,
  canSaveToPlaybook,
  isSaving,
  isSaved,
  onSave,
}) => {
  const catMeta = CATEGORY_META[pattern.category];
  const displayFamilies = pattern.modelFamilies.filter(
    (f) => f.toLowerCase() !== "all",
  );
  const familyBadges =
    displayFamilies.length > 0 ? displayFamilies : pattern.modelFamilies;

  return (
    <article
      className="recs-pattern-card"
      data-matched={match ? "true" : "false"}
      data-testid={
        match
          ? `recs-match-card-${pattern.patternId}`
          : `recs-pattern-card-${pattern.patternId}`
      }
    >
      {/* Top Match Relevance & Savings Badges (when matched) */}
      {match && (
        <div className="row-between">
          <div className="row-inline">
            <span className="badge-mono pass">
              적합도 {Math.round(match.relevanceScore * 100)}%
            </span>
            <span className="badge-mono pass">
              -{match.estimatedTokensSaved} tok 예상 절감
            </span>
          </div>
          <span className="type-micro mono muted">Matched Pattern</span>
        </div>
      )}

      {/* Pattern Title & Category / Empirical Badges */}
      <div className="stack-xs">
        <div className="row-between">
          <h4 className="type-heading">{pattern.title}</h4>
          <span
            className={`badge-mono${catMeta.badgeClass ? ` ${catMeta.badgeClass}` : ""}`}
          >
            {catMeta.label} · {pattern.category}
          </span>
        </div>

        <div className="row-inline">
          <span className="badge-mono">
            k={pattern.sampleCount} {pattern.evidenceLevel}
          </span>
          <span className="badge-mono pass">
            토큰 -{formatTokenSavingsPct(pattern.avgTokenSavingsPct)}
          </span>
          <span className="badge-mono pass">
            통과율 {formatPassRateDelta(pattern.avgPassRateDelta)}
          </span>
          {pattern.positionSensitivity && (
            <span className="badge-mono warn">
              위치 민감도: {pattern.positionSensitivity}
            </span>
          )}
          {familyBadges.map((mf) => (
            <span key={mf} className="badge-mono">
              {mf}
            </span>
          ))}
        </div>
      </div>

      {/* Exact Matched Signals (only for matched cards) */}
      {match && match.matchedSignals.length > 0 && (
        <div className="stack-xs">
          <span className="type-micro muted">탐지된 프롬프트 신호</span>
          <div
            className="recs-signal-list"
            data-testid={`recs-signals-${pattern.patternId}`}
          >
            {match.matchedSignals.map((sig, idx) => (
              <span key={`${sig}-${idx}`} className="badge-mono warn">
                {sig}
              </span>
            ))}
          </div>
        </div>
      )}

      {/* Summary & Actionable Guidance */}
      <p className="prose">{pattern.summary}</p>
      <div className="banner-notice">
        <strong>적용 가이드:</strong> {pattern.actionableGuidance}
      </div>

      {/* Side-by-Side Before vs After */}
      <div className="recs-diff-split">
        <div className="recs-diff-before">
          <div className="type-micro muted">Before (개선 전)</div>
          <div>{pattern.beforeExcerpt}</div>
        </div>
        <div className="recs-diff-after">
          <div className="type-micro muted">After (개선 후)</div>
          <div>{pattern.afterExcerpt}</div>
        </div>
      </div>

      {/* Footer: Citation Source & 1-Click Save to Playbook */}
      <div className="row-between">
        <span className="type-micro mono muted">
          출처: {pattern.citationSource}
        </span>

        {canSaveToPlaybook ? (
          <button
            type="button"
            className={`btn btn-sm${isSaved ? "" : " btn-primary"}`}
            disabled={isSaving}
            onClick={() => onSave(pattern, match)}
            data-testid={`recs-save-playbook-${pattern.patternId}`}
          >
            <IconPlaybook size={13} />
            <span>
              {isSaving
                ? "저장 중..."
                : isSaved
                  ? "저장됨 ✓"
                  : "Playbook 노트로 저장"}
            </span>
          </button>
        ) : (
          <span className="type-micro muted">
            프로젝트 선택 시 Playbook 저장 가능
          </span>
        )}
      </div>
    </article>
  );
};

export const RecommendationsPanel: React.FC<RecommendationsPanelProps> = ({
  client = apiClient,
  project = null,
  activeVersion = null,
  activeFilePath,
  onSaveToPlaybook,
}) => {
  const promptInputId = useId();
  const matcherModelId = useId();

  const [bundle, setBundle] = useState<RecommendationBundleResponseDTO | null>(
    null,
  );
  const [bundleLoading, setBundleLoading] = useState(true);
  const [bundleError, setBundleError] = useState<string | null>(null);

  const [customPrompt, setCustomPrompt] = useState("");
  const [matcherModelFamily, setMatcherModelFamily] =
    useState<ModelFamilyFilter>("all");
  const [matching, setMatching] = useState(false);
  const [matchError, setMatchError] = useState<string | null>(null);
  const [matchReport, setMatchReport] =
    useState<RecommendationMatchReportDTO | null>(null);
  const [lastMatchSourceLabel, setLastMatchSourceLabel] = useState<string>("");

  const [categoryFilter, setCategoryFilter] = useState<CategoryFilter>("all");
  const [libraryModelFilter, setLibraryModelFilter] =
    useState<ModelFamilyFilter>("all");

  const [savingPatternId, setSavingPatternId] = useState<string | null>(null);
  const [savedPatternIds, setSavedPatternIds] = useState<
    Record<string, boolean>
  >({});
  const [saveError, setSaveError] = useState<string | null>(null);

  const loadBundle = useCallback(async () => {
    setBundleLoading(true);
    setBundleError(null);
    try {
      const res = await client.getRecommendationBundle();
      setBundle(res);
    } catch (err) {
      setBundleError(
        err instanceof Error
          ? err.message
          : "서명된 추천 카탈로그를 불러오지 못했습니다.",
      );
    } finally {
      setBundleLoading(false);
    }
  }, [client]);

  useEffect(() => {
    let active = true;
    setBundleLoading(true);
    setBundleError(null);
    void client
      .getRecommendationBundle()
      .then((res) => {
        if (!active) return;
        setBundle(res);
      })
      .catch((err) => {
        if (!active) return;
        setBundleError(
          err instanceof Error
            ? err.message
            : "서명된 추천 카탈로그를 불러오지 못했습니다.",
        );
      })
      .finally(() => {
        if (!active) return;
        setBundleLoading(false);
      });

    return () => {
      active = false;
    };
  }, [client]);

  const activeVersionLabel =
    activeVersion?.lineage[0]?.label ||
    (activeVersion ? activeVersion.id.slice(0, 8) : "");

  const handleMatchProjectPrompt = async () => {
    if (!project || !activeVersion) return;
    setMatching(true);
    setMatchError(null);
    try {
      const report = await client.matchRecommendations({
        projectId: project.id,
        versionId: activeVersion.id,
        filePath: activeFilePath || undefined,
        modelFamily:
          matcherModelFamily === "all" ? undefined : matcherModelFamily,
      });
      setMatchReport(report);
      setLastMatchSourceLabel(
        `${project.name} · ${activeVersionLabel}${activeFilePath ? ` (${activeFilePath})` : ""}`,
      );
    } catch (err) {
      setMatchError(
        err instanceof Error
          ? err.message
          : "현재 프로젝트 프롬프트 로컬 매칭에 실패했습니다.",
      );
    } finally {
      setMatching(false);
    }
  };

  const handleMatchCustomPrompt = async () => {
    const trimmed = customPrompt.trim();
    if (!trimmed) {
      setMatchError("분석할 프롬프트를 입력하거나 붙여넣어 주세요.");
      return;
    }
    setMatching(true);
    setMatchError(null);
    try {
      const report = await client.matchRecommendations({
        prompt: trimmed,
        modelFamily:
          matcherModelFamily === "all" ? undefined : matcherModelFamily,
      });
      setMatchReport(report);
      setLastMatchSourceLabel("직접 붙여넣은 프롬프트");
    } catch (err) {
      setMatchError(
        err instanceof Error
          ? err.message
          : "로컬 패턴 매칭 실행 중 오류가 발생했습니다.",
      );
    } finally {
      setMatching(false);
    }
  };

  const handleSavePatternToPlaybook = async (
    pattern: RecommendationPatternDTO,
    match?: RecommendationMatchDTO,
  ) => {
    if (!onSaveToPlaybook || !project) return;
    setSavingPatternId(pattern.patternId);
    setSaveError(null);
    try {
      await onSaveToPlaybook({
        title: pattern.title,
        body: formatPlaybookBody(pattern, match),
        kind: "rule",
        tags: ["f-55", "verified-pattern", pattern.category, pattern.patternId],
      });
      setSavedPatternIds((prev) => ({ ...prev, [pattern.patternId]: true }));
    } catch (err) {
      setSaveError(
        err instanceof Error
          ? err.message
          : "Playbook 노트 저장 중 오류가 발생했습니다.",
      );
    } finally {
      setSavingPatternId(null);
    }
  };

  const patterns = bundle?.patterns ?? [];

  const categoryCounts = useMemo(() => {
    const counts: Record<PatternCategory, number> = {
      token_economy: 0,
      structure: 0,
      clarity: 0,
      safety: 0,
      placement: 0,
      reasoning: 0,
    };
    for (const p of patterns) {
      if (matchesModelFamily(p.modelFamilies, libraryModelFilter)) {
        counts[p.category] = (counts[p.category] ?? 0) + 1;
      }
    }
    return counts;
  }, [patterns, libraryModelFilter]);

  const filteredLibraryPatterns = useMemo(() => {
    return patterns.filter((p) => {
      if (categoryFilter !== "all" && p.category !== categoryFilter) {
        return false;
      }
      if (!matchesModelFamily(p.modelFamilies, libraryModelFilter)) {
        return false;
      }
      return true;
    });
  }, [patterns, categoryFilter, libraryModelFilter]);

  const filteredMatches = useMemo(() => {
    if (!matchReport) return [];
    return matchReport.matches.filter((m) => {
      if (categoryFilter !== "all" && m.pattern.category !== categoryFilter) {
        return false;
      }
      if (!matchesModelFamily(m.pattern.modelFamilies, libraryModelFilter)) {
        return false;
      }
      return true;
    });
  }, [matchReport, categoryFilter, libraryModelFilter]);

  const canSaveToPlaybook = Boolean(onSaveToPlaybook && project);

  return (
    <div className="stack-md" data-testid="recommendations-panel">
      {/* 1. Cryptographic Verification & Zero-Egress Trust Banner */}
      <section
        className="recs-trust-banner"
        aria-label="서명 검증 및 오프라인 Zero-Egress 신뢰 상태"
        data-testid="recs-trust-banner"
      >
        <div className="row-between">
          <div className="row-inline">
            <IconPluginShield size={16} />
            <h3 className="type-heading">
              경제적 프롬프트 추천 엔진 (Signed Offline-Cached Recommendations)
            </h3>
            <HelpTip
              title="F-55 서명된 오프라인 추천 엔진 (D-25 / RT-12)"
              body="Ed25519 공개키 서명과 SHA-256 다이제스트, k ≥ 30 익명 집계 하한이 검증된 로컬 카탈로그를 사용해 외부 전송 0바이트(Zero-Egress)로 프롬프트의 토큰 낭비와 구조적 결함을 진단합니다."
              impact="local-only 비밀 프로젝트도 네트워크 요청 없이 $0 비용으로 즉시 패턴 매칭과 예상 절감 토큰을 확인할 수 있습니다."
              align="left"
            />
          </div>

          <button
            type="button"
            className="btn btn-sm"
            disabled={bundleLoading}
            onClick={() => void loadBundle()}
          >
            <span>{bundleLoading ? "검증 중..." : "카탈로그 재검증"}</span>
          </button>
        </div>

        {bundleLoading && !bundle ? (
          <div className="skeleton-stack" aria-busy="true">
            <div className="skeleton-bar skeleton-bar-short" />
            <div className="skeleton-bar skeleton-bar-med" />
          </div>
        ) : bundleError ? (
          <div className="banner-notice fail">{bundleError}</div>
        ) : bundle ? (
          <>
            <div className="row-inline">
              <span
                className={`badge-mono ${bundle.signatureVerified ? "pass" : "fail"}`}
                data-testid="recs-ed25519-badge"
              >
                {bundle.signatureVerified
                  ? "Ed25519 Verified ✓"
                  : "Ed25519 Verification Failed"}
              </span>
              <span className="badge-mono">Key: {bundle.keyId}</span>
              <span className="badge-mono pass">
                k ≥ {bundle.minKAnonymity} 익명 검증
              </span>
              <span className="badge-mono pass">
                오프라인 Zero-Egress 로컬 매칭
              </span>
              <span className="badge-mono">{bundle.bundleVersion}</span>
              <span className="badge-mono">
                {bundle.patternCount}개 검증 패턴
              </span>
              <span className="badge-mono">
                SHA-256: {bundle.payloadSha256.slice(0, 12)}
              </span>
              <span className="badge-mono">
                {bundle.source === "cached_feed"
                  ? "캐시된 서명 피드"
                  : "내장 오프라인 번들"}
              </span>
            </div>
            <p className="type-micro secondary">
              <strong>local-only</strong> 프로젝트도 외부 서버·LLM API로 0바이트
              유출 없이 로컬 규칙 엔진으로 즉시 진단됩니다. 모든 통계 수치는
              k ≥ {bundle.minKAnonymity} 재현 샘플에서 산출되었습니다.
            </p>
          </>
        ) : null}
      </section>

      {/* 2. Zero-Egress $0 Local Prompt Matcher */}
      <section
        className="recs-match-bar"
        aria-label="Zero-Egress 로컬 프롬프트 패턴 매칭"
        data-testid="recs-match-bar"
      >
        <div className="row-between">
          <div className="row-inline">
            <IconSparkles size={15} />
            <h3 className="type-heading">
              Zero-Egress $0 로컬 프롬프트 진단
            </h3>
            <span className="badge-mono pass">$0 · 0 bytes egress</span>
          </div>

          <div className="row-inline">
            <label
              htmlFor={matcherModelId}
              className="type-micro muted"
            >
              대상 모델군
            </label>
            <select
              id={matcherModelId}
              className="select-control select-compact"
              value={matcherModelFamily}
              onChange={(e) =>
                setMatcherModelFamily(e.target.value as ModelFamilyFilter)
              }
              data-testid="recs-matcher-model-select"
            >
              {MODEL_FAMILY_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>

            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!project || !activeVersion || matching}
              onClick={() => void handleMatchProjectPrompt()}
              data-testid="recs-match-project-btn"
            >
              <IconSparkles size={13} />
              <span>
                {matching
                  ? "로컬 분석 중..."
                  : "현재 프로젝트 프롬프트 분석 ($0 로컬)"}
              </span>
            </button>
          </div>
        </div>

        {project && activeVersion ? (
          <div className="type-micro mono muted">
            활성 분석 대상: {project.name} ({project.dataClass}) · 버전{" "}
            {activeVersionLabel}
            {activeFilePath ? ` · 파일 ${activeFilePath}` : ""}
          </div>
        ) : (
          <div className="type-micro muted">
            열려 있는 프로젝트 버전이 없어도 아래 입력창에 프롬프트를 붙여넣어
            즉시 오프라인 로컬 매칭을 실행할 수 있습니다.
          </div>
        )}

        <div className="stack-xs">
          <div className="row-between">
            <label htmlFor={promptInputId} className="type-micro">
              직접 프롬프트 붙여넣기 진단 (로컬 전용 · 외부 전송 없음)
            </label>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              onClick={() => {
                setCustomPrompt(SAMPLE_DIAGNOSTIC_PROMPT);
                setMatchError(null);
              }}
            >
              <span>예시 프롬프트 채우기</span>
            </button>
          </div>
          <textarea
            id={promptInputId}
            className="textarea-control"
            placeholder="진단할 시스템 프롬프트나 SKILL.md 본문을 붙여넣으세요. 완곡어법, 장문 서문, XML 경계 누락, 중앙 매몰 제약 등을 로컬에서 즉시 탐지합니다..."
            value={customPrompt}
            onChange={(e) => {
              setCustomPrompt(e.target.value);
              if (matchError) setMatchError(null);
            }}
            data-testid="recs-prompt-input"
          />
          <div className="row-between">
            <span className="type-micro muted">
              Ed25519 검증 번들 기반 결정론적 분석 (API 키 불필요)
            </span>
            <div className="row-inline">
              {matchReport && (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => {
                    setMatchReport(null);
                    setLastMatchSourceLabel("");
                  }}
                >
                  <span>진단 결과 지우기</span>
                </button>
              )}
              <button
                type="button"
                className="btn btn-sm"
                disabled={matching || !customPrompt.trim()}
                onClick={() => void handleMatchCustomPrompt()}
                data-testid="recs-match-custom-btn"
              >
                <span>
                  {matching ? "매칭 실행 중..." : "로컬 패턴 매칭 실행"}
                </span>
              </button>
            </div>
          </div>
        </div>

        {matchError && <div className="banner-notice fail">{matchError}</div>}

        {/* Match Summary KPI Grid */}
        {matchReport && (
          <div className="stack-sm" data-testid="recs-match-summary">
            <div className="row-between">
              <span className="type-micro mono muted">
                진단 대상: {lastMatchSourceLabel || "로컬 프롬프트"} · 번들{" "}
                {matchReport.bundleVersion}
              </span>
              {matchReport.zeroEgressLocalMatch && (
                <span className="badge-mono pass">Zero-Egress Verified</span>
              )}
            </div>
            <div className="recs-summary-grid">
              <div className="recs-summary-card">
                <span className="type-micro muted">현재 프롬프트 토큰</span>
                <strong className="type-title mono tnum">
                  ~{matchReport.promptTokens} tok
                </strong>
                <span className="type-micro mono muted">
                  로컬 추정 토큰 기준
                </span>
              </div>

              <div className="recs-summary-card">
                <span className="type-micro muted">예상 절감 토큰</span>
                <strong className="type-title mono tnum">
                  -{matchReport.estimatedTotalTokensSaved} tok (
                  {matchReport.estimatedSavingsPct.toFixed(1)}%)
                </strong>
                <span className="type-micro mono muted">
                  매칭 패턴 적용 시 추정 절감량
                </span>
              </div>

              <div className="recs-summary-card">
                <span className="type-micro muted">매칭된 개선 패턴</span>
                <strong className="type-title mono tnum">
                  {matchReport.matches.length}개
                </strong>
                <span className="type-micro mono muted">
                  {matchReport.zeroEgressLocalMatch
                    ? "Zero-Egress Verified"
                    : "Local Match"}
                </span>
              </div>
            </div>
          </div>
        )}
      </section>

      {saveError && <div className="banner-notice fail">{saveError}</div>}

      {/* 3. Shared Category & ModelFamily Filter Bar */}
      <section
        className="stack-sm"
        aria-label="검증 패턴 필터"
        data-testid="recs-filter-bar"
      >
        <div className="row-between">
          <div
            className="filter-group"
            role="tablist"
            aria-label="패턴 카테고리 필터"
          >
            <button
              type="button"
              role="tab"
              aria-selected={categoryFilter === "all"}
              className={`filter-chip${categoryFilter === "all" ? " active" : ""}`}
              onClick={() => setCategoryFilter("all")}
              data-testid="recs-cat-all"
            >
              전체 (
              {patterns.filter((p) =>
                matchesModelFamily(p.modelFamilies, libraryModelFilter),
              ).length}
              )
            </button>
            {CATEGORY_ORDER.map((cat) => (
              <button
                key={cat}
                type="button"
                role="tab"
                aria-selected={categoryFilter === cat}
                className={`filter-chip${categoryFilter === cat ? " active" : ""}`}
                onClick={() => setCategoryFilter(cat)}
                data-testid={`recs-cat-${cat}`}
              >
                {CATEGORY_META[cat].label} ({categoryCounts[cat]})
              </button>
            ))}
          </div>

          <div
            className="filter-group"
            role="group"
            aria-label="모델군 필터"
          >
            {MODEL_FAMILY_OPTIONS.map((opt) => (
              <button
                key={opt.value}
                type="button"
                aria-pressed={libraryModelFilter === opt.value}
                className={`filter-chip mono${libraryModelFilter === opt.value ? " active" : ""}`}
                onClick={() => setLibraryModelFilter(opt.value)}
                data-testid={`recs-model-filter-${opt.value}`}
              >
                {opt.value}
              </button>
            ))}
          </div>
        </div>
      </section>

      {/* 4. Highlighted Matched Recommendations (when a match report exists) */}
      {matchReport && (
        <section
          className="stack-sm"
          aria-label="맞춤 추천 패턴"
          data-testid="recs-matched-section"
        >
          <div className="row-between">
            <div className="row-inline">
              <IconSparkles size={15} />
              <h3 className="type-heading">
                맞춤 추천 패턴 (Matched Recommendations ·{" "}
                {filteredMatches.length}/{matchReport.matches.length})
              </h3>
            </div>
            <span className="badge-mono pass">적합도 순 정렬</span>
          </div>

          {matchReport.matches.length === 0 ? (
            <div className="banner-notice pass">
              현재 프롬프트에서 탐지된 토큰 낭비·구조적 안티패턴이 없습니다!
              아래 전체 검증 패턴 라이브러리에서 추가 모범 사례를 참고해 보세요.
            </div>
          ) : filteredMatches.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose muted">
                현재 선택한 카테고리/모델 필터에 해당하는 맞춤 추천 패턴이
                없습니다.
              </p>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  setCategoryFilter("all");
                  setLibraryModelFilter("all");
                }}
              >
                <span>필터 초기화</span>
              </button>
            </div>
          ) : (
            <div className="recs-pattern-grid">
              {filteredMatches.map((m) => (
                <PatternCard
                  key={`match-${m.pattern.patternId}`}
                  pattern={m.pattern}
                  match={m}
                  canSaveToPlaybook={canSaveToPlaybook}
                  isSaving={savingPatternId === m.pattern.patternId}
                  isSaved={Boolean(savedPatternIds[m.pattern.patternId])}
                  onSave={(pat, matched) =>
                    void handleSavePatternToPlaybook(pat, matched)
                  }
                />
              ))}
            </div>
          )}
        </section>
      )}

      {/* 5. Full Verified Pattern Library */}
      <section
        className="stack-sm"
        aria-label="전체 검증 패턴 라이브러리"
        data-testid="recs-library-section"
      >
        <div className="row-between">
          <h3 className="type-heading">
            검증된 프롬프트 최적화 패턴 라이브러리 (
            {filteredLibraryPatterns.length}/{patterns.length})
          </h3>
          {bundle && (
            <span className="type-micro mono muted">
              Issuer: {bundle.issuer} · {bundle.publishedAt}
            </span>
          )}
        </div>

        {bundleLoading && patterns.length === 0 ? (
          <div className="skeleton-stack" aria-busy="true">
            <div className="skeleton-bar" />
            <div className="skeleton-bar skeleton-bar-med" />
            <div className="skeleton-bar skeleton-bar-short" />
          </div>
        ) : filteredLibraryPatterns.length === 0 ? (
          <div className="empty-state-box">
            <p className="prose muted">
              선택한 카테고리와 모델군 필터에 일치하는 검증 패턴이 없습니다.
            </p>
            <button
              type="button"
              className="btn btn-sm"
              onClick={() => {
                setCategoryFilter("all");
                setLibraryModelFilter("all");
              }}
            >
              <span>필터 모두 해제</span>
            </button>
          </div>
        ) : (
          <div className="recs-pattern-grid">
            {filteredLibraryPatterns.map((pattern) => (
              <PatternCard
                key={pattern.patternId}
                pattern={pattern}
                canSaveToPlaybook={canSaveToPlaybook}
                isSaving={savingPatternId === pattern.patternId}
                isSaved={Boolean(savedPatternIds[pattern.patternId])}
                onSave={(pat) => void handleSavePatternToPlaybook(pat)}
              />
            ))}
          </div>
        )}
      </section>
    </div>
  );
};
