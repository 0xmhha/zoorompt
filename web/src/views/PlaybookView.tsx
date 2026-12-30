import React, { useMemo, useState } from "react";
import type { ZooromptClient } from "../api/client";
import type {
  ClaimDTO,
  GuideEntryDTO,
  PlaybookNoteCategory,
  PlaybookNoteDTO,
  ProjectDTO,
  ProjectPlaybookDTO,
  VersionDTO,
} from "../api/schemas";
import { HelpTip } from "../components/HelpTip";
import { IconPlaybook, IconSparkles } from "../components/Icons";
import { RecommendationsPanel } from "../components/RecommendationsPanel";

export interface PlaybookViewProps {
  client?: ZooromptClient;
  project: ProjectDTO | null;
  activeVersion: VersionDTO | null;
  activeFilePath?: string;
  activeExperimentId: string | null;
  activeRunId: string | null;
  playbook: ProjectPlaybookDTO | null;
  loading?: boolean;
  explorerOpen?: boolean;
  onToggleExplorer?: () => void;
  onRefresh: () => Promise<void>;
  onAddNote: (input: {
    versionId?: string;
    experimentId?: string;
    runId?: string;
    category: PlaybookNoteCategory;
    title: string;
    body: string;
    tags?: string[];
  }) => Promise<void>;
  onOpenVersion?: (versionId: string) => void;
  onOpenExperiment?: (experimentId: string) => void;
  onOpenCreateProject: () => void;
  onLoadSampleProject?: () => Promise<void>;
}

const CATEGORY_META: Record<
  PlaybookNoteCategory,
  { label: string; shortLabel: string; badgeClass: string }
> = {
  insight: {
    label: "인사이트",
    shortLabel: "인사이트",
    badgeClass: "",
  },
  pitfall: {
    label: "실패 패턴/함정",
    shortLabel: "함정",
    badgeClass: "fail",
  },
  rule: {
    label: "검증된 규칙",
    shortLabel: "규칙",
    badgeClass: "pass",
  },
  todo: {
    label: "다음 개선 아이디어",
    shortLabel: "아이디어",
    badgeClass: "warn",
  },
};

const CATEGORY_ORDER: PlaybookNoteCategory[] = [
  "insight",
  "pitfall",
  "rule",
  "todo",
];

function formatTimestamp(iso: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString("ko-KR", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function formatPassRatePct(rate: number): string {
  const clamped = Number.isFinite(rate) ? Math.max(0, Math.min(1, rate)) : 0;
  return `${(clamped * 100).toFixed(1)}%`;
}

function isSafeHttpUrl(url: string): boolean {
  const trimmed = url.trim();
  return trimmed.startsWith("https://") || trimmed.startsWith("http://");
}

function claimStatusBadgeClass(status: ClaimDTO["status"]): string {
  switch (status) {
    case "verified":
      return "pass";
    case "refuted":
      return "fail";
    default:
      return "warn";
  }
}

function claimStatusLabel(status: ClaimDTO["status"]): string {
  switch (status) {
    case "verified":
      return "verified · 검증됨";
    case "refuted":
      return "refuted · 반박됨";
    default:
      return "hypothesis · 가설";
  }
}

function guideLayerBadgeClass(layer: string): string {
  switch (layer.toLowerCase()) {
    case "model":
      return "pass";
    case "vendor":
      return "warn";
    default:
      return "";
  }
}

function guideDisplayTitle(guide: GuideEntryDTO): string {
  if (guide.quote && guide.quote.trim().length > 0) {
    return guide.quote.trim();
  }
  if (guide.text && guide.text.trim().length > 0) {
    const firstLine = guide.text.trim().split("\n")[0];
    return firstLine.length > 140 ? `${firstLine.slice(0, 140)}…` : firstLine;
  }
  return `Guide ${guide.hash.slice(0, 8)}`;
}

export const PlaybookView: React.FC<PlaybookViewProps> = ({
  client,
  project,
  activeVersion,
  activeFilePath,
  activeExperimentId,
  activeRunId,
  playbook,
  loading = false,
  explorerOpen,
  onToggleExplorer,
  onRefresh,
  onAddNote,
  onOpenVersion,
  onOpenExperiment,
  onOpenCreateProject,
  onLoadSampleProject,
}) => {
  const [playbookMode, setPlaybookMode] = useState<
    "playbook" | "recommendations"
  >("playbook");
  const [category, setCategory] = useState<PlaybookNoteCategory>("insight");
  const [title, setTitle] = useState("");
  const [body, setBody] = useState("");
  const [tagsText, setTagsText] = useState("");
  const [linkCurrentContext, setLinkCurrentContext] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [sampleBusy, setSampleBusy] = useState(false);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitSuccess, setSubmitSuccess] = useState<string | null>(null);

  const [filterCategory, setFilterCategory] = useState<
    "all" | PlaybookNoteCategory
  >("all");
  const [searchQuery, setSearchQuery] = useState("");

  const notes = playbook?.notes ?? [];
  const claims = playbook?.claims ?? [];
  const guides = playbook?.guides ?? [];
  const versions = playbook?.versions ?? [];
  const experiments = playbook?.experiments ?? [];

  const versionLabelById = useMemo(() => {
    const map = new Map<string, string>();
    for (const v of versions) {
      map.set(v.id, v.label || v.id.slice(0, 8));
    }
    if (activeVersion && !map.has(activeVersion.id)) {
      map.set(
        activeVersion.id,
        activeVersion.lineage[0]?.label || activeVersion.id.slice(0, 8),
      );
    }
    return map;
  }, [versions, activeVersion]);

  const experimentNameById = useMemo(() => {
    const map = new Map<string, string>();
    for (const e of experiments) {
      map.set(e.id, e.name || e.id.slice(0, 8));
    }
    return map;
  }, [experiments]);

  const categoryCounts = useMemo(() => {
    const counts: Record<PlaybookNoteCategory, number> = {
      insight: 0,
      pitfall: 0,
      rule: 0,
      todo: 0,
    };
    for (const n of notes) {
      counts[n.category] = (counts[n.category] ?? 0) + 1;
    }
    return counts;
  }, [notes]);

  const filteredNotes = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    const sorted = [...notes].sort((a, b) =>
      b.createdAt.localeCompare(a.createdAt),
    );
    return sorted.filter((n: PlaybookNoteDTO) => {
      if (filterCategory !== "all" && n.category !== filterCategory) {
        return false;
      }
      if (!q) return true;
      const haystack = [
        n.title,
        n.body,
        n.category,
        CATEGORY_META[n.category]?.label ?? "",
        ...n.tags,
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(q);
    });
  }, [notes, filterCategory, searchQuery]);

  const activeVersionLabel =
    activeVersion?.lineage[0]?.label ||
    (activeVersion ? activeVersion.id.slice(0, 8) : "");

  const hasActiveContext = Boolean(
    activeVersion || activeExperimentId || activeRunId,
  );

  const contextLinkSummary = useMemo(() => {
    const parts: string[] = [];
    if (activeVersion) {
      parts.push(`버전(${activeVersionLabel})`);
    }
    if (activeExperimentId) {
      const expName = experimentNameById.get(activeExperimentId);
      parts.push(
        expName
          ? `실험(${expName})`
          : `실험(${activeExperimentId.slice(0, 8)})`,
      );
    }
    if (activeRunId) {
      parts.push(`실행(${activeRunId.slice(0, 8)})`);
    }
    return parts.join(" / ");
  }, [
    activeVersion,
    activeVersionLabel,
    activeExperimentId,
    activeRunId,
    experimentNameById,
  ]);

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      await onRefresh();
    } finally {
      setRefreshing(false);
    }
  };

  const handleSubmitNote = async (e: React.FormEvent) => {
    e.preventDefault();
    const trimmedTitle = title.trim();
    const trimmedBody = body.trim();
    if (!trimmedTitle || !trimmedBody) {
      setSubmitError("제목과 내용을 모두 입력해 주세요.");
      return;
    }

    const parsedTags = Array.from(
      new Set(
        tagsText
          .split(",")
          .map((t) => t.trim())
          .filter(Boolean),
      ),
    );

    setSubmitting(true);
    setSubmitError(null);
    setSubmitSuccess(null);
    try {
      await onAddNote({
        versionId:
          linkCurrentContext && activeVersion ? activeVersion.id : undefined,
        experimentId:
          linkCurrentContext && activeExperimentId
            ? activeExperimentId
            : undefined,
        runId: linkCurrentContext && activeRunId ? activeRunId : undefined,
        category,
        title: trimmedTitle,
        body: trimmedBody,
        tags: parsedTags.length > 0 ? parsedTags : undefined,
      });
      setTitle("");
      setBody("");
      setTagsText("");
      setSubmitSuccess(
        `플레이북에 "${trimmedTitle}" 기록을 Append-Only로 저장했습니다.`,
      );
    } catch (err) {
      setSubmitError(
        err instanceof Error
          ? err.message
          : "플레이북 노트 저장 중 오류가 발생했습니다.",
      );
    } finally {
      setSubmitting(false);
    }
  };

  const handleSaveRecommendationToPlaybook = project
    ? async (input: {
        title: string;
        body: string;
        kind?: "learning" | "rule" | "anti_pattern";
        tags?: string[];
      }) => {
        const mappedCategory: PlaybookNoteCategory =
          input.kind === "anti_pattern"
            ? "pitfall"
            : input.kind === "learning"
              ? "insight"
              : "rule";
        await onAddNote({
          versionId: activeVersion?.id,
          experimentId: activeExperimentId ?? undefined,
          runId: activeRunId ?? undefined,
          category: mappedCategory,
          title: input.title,
          body: input.body,
          tags: input.tags,
        });
      }
    : undefined;

  return (
    <div
      className="main-stage"
      data-testid={
        !project && playbookMode === "playbook"
          ? "playbook-empty-state"
          : "playbook-view"
      }
    >
      {/* Header */}
      <div className="stage-header">
        <div className="stage-header-group">
          <IconPlaybook size={18} />
          <h2 className="type-heading">Prompt Knowledge Playbook</h2>
          <HelpTip
            title="Prompt Knowledge Playbook (Append-Only)"
            body="프롬프트를 수정·실행·비교하면서 얻은 인사이트, 실패 패턴, 검증된 규칙, 실험 기반 Claim, 적용된 공식 가이드, 그리고 v1→v2→v3 버전 승률 계보를 한곳에 누적 기록합니다."
            impact="모든 기록은 기존 데이터를 덮어쓰지 않고 추가 전용(Append-Only)으로 저장되므로, 이전 반복의 시행착오와 근거를 언제든 다시 참조할 수 있습니다."
            align="left"
          />
          {project ? (
            <span className="badge-mono">
              {project.name} · 노트 {notes.length} · Claim {claims.length} · 버전{" "}
              {versions.length} · 실험 {experiments.length}
            </span>
          ) : (
            <span className="badge-mono">
              오프라인 추천 패턴 라이브러리 즉시 사용 가능
            </span>
          )}
        </div>

        <div className="stage-header-group">
          {!explorerOpen && onToggleExplorer && (
            <button
              type="button"
              className="btn btn-sm btn-ghost playbook-sidebar-pill"
              data-testid="playbook-open-sidebar-btn"
              onClick={onToggleExplorer}
              title="Playbook 근거 실험 및 변경 이력 사이드바 열기 (⌘B)"
            >
              <span>사이드바 자동 숨김 (⌘B로 이력 열기)</span>
            </button>
          )}
          {project && playbookMode === "playbook" && (
            <button
              type="button"
              className="btn btn-sm"
              disabled={refreshing || loading}
              onClick={() => void handleRefresh()}
            >
              <span>
                {refreshing || loading ? "새로고침 중..." : "새로고침"}
              </span>
            </button>
          )}
        </div>
      </div>

      {/* Mode Switcher: Knowledge Playbook vs Signed Economical Prompt Recommendations (F-55) */}
      <div
        className="playbook-mode-tabs"
        role="tablist"
        aria-label="Playbook 모드 전환"
        data-testid="playbook-mode-tabs"
      >
        <button
          type="button"
          role="tab"
          aria-selected={playbookMode === "playbook"}
          className={`filter-chip${playbookMode === "playbook" ? " active" : ""}`}
          onClick={() => setPlaybookMode("playbook")}
          data-testid="playbook-tab-knowledge"
        >
          <IconPlaybook size={14} />
          <span>지식 플레이북 (Playbook)</span>
          {project && <span className="badge-mono">{notes.length}</span>}
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={playbookMode === "recommendations"}
          className={`filter-chip${playbookMode === "recommendations" ? " active" : ""}`}
          onClick={() => setPlaybookMode("recommendations")}
          data-testid="playbook-tab-recommendations"
        >
          <IconSparkles size={14} />
          <span>경제적 프롬프트 추천 (Verified Patterns)</span>
          <span className="badge-mono pass">Ed25519 · 12 패턴</span>
        </button>
      </div>

      {playbookMode === "recommendations" ? (
        <div className="stage-scroll stack-md">
          <RecommendationsPanel
            client={client}
            project={project}
            activeVersion={activeVersion}
            activeFilePath={activeFilePath}
            onSaveToPlaybook={handleSaveRecommendationToPlaybook}
          />
        </div>
      ) : !project ? (
        <div className="stage-scroll">
          <div className="empty-state-box">
            <div className="row-inline">
              <IconPlaybook size={20} />
              <h2 className="type-title">Prompt Knowledge Playbook</h2>
            </div>
            <p className="prose">
              프롬프트와 스킬을 반복 개선하며 발견한 인사이트, 실패 패턴(함정),
              A/B 실험으로 검증된 규칙과 승률 기록을 프로젝트별로 Append-Only로
              축적하는 지식 허브입니다. 먼저 프로젝트를 만들거나 샘플 스킬을
              불러와 시작해 보세요.
            </p>
            <div className="row-inline">
              <button
                type="button"
                className="btn btn-primary"
                onClick={onOpenCreateProject}
              >
                <span>+ 새 프로젝트 만들기</span>
              </button>
              {onLoadSampleProject && (
                <button
                  type="button"
                  className="btn"
                  disabled={sampleBusy}
                  onClick={() => {
                    setSampleBusy(true);
                    void onLoadSampleProject().finally(() =>
                      setSampleBusy(false),
                    );
                  }}
                >
                  <span>
                    {sampleBusy
                      ? "샘플 프로젝트 생성 중..."
                      : "샘플 스킬로 바로 체험하기"}
                  </span>
                </button>
              )}
              <button
                type="button"
                className="btn"
                onClick={() => setPlaybookMode("recommendations")}
              >
                <IconSparkles size={14} />
                <span>오프라인 경제적 프롬프트 추천 보기</span>
              </button>
            </div>
          </div>
        </div>
      ) : (
        <div className="stage-scroll stack-md">
        {/* Quick Capture Card */}
        <section
          className="ui-card stack-sm playbook-capture-card"
          aria-label="새 인사이트 및 배운 규칙 기록"
        >
          <div className="row-between">
            <div className="row-inline">
              <h3 className="type-heading">새 인사이트 / 배운 규칙 기록</h3>
              <HelpTip
                title="지식 노트 카테고리"
                body="인사이트(관찰된 패턴), 실패 패턴/함정(피해야 할 지시), 검증된 규칙(실험으로 확인된 원칙), 다음 개선 아이디어(백로그)로 분류해 저장합니다."
                impact="버전·실험·실행 ID를 연결해 두면 나중에 클릭 한 번으로 해당 버전이나 타임라인으로 이동해 근거를 확인할 수 있습니다."
                align="left"
              />
            </div>
            <span className="type-micro mono muted">Append-Only JSONL</span>
          </div>

          <form
            className="stack-sm"
            onSubmit={(e) => void handleSubmitNote(e)}
          >
            {/* Category Selector Pills */}
            <div
              className="filter-group"
              role="radiogroup"
              aria-label="노트 카테고리 선택"
            >
              {CATEGORY_ORDER.map((cat) => (
                <button
                  key={cat}
                  type="button"
                  role="radio"
                  aria-checked={category === cat}
                  className={`filter-chip playbook-category-pill${
                    category === cat ? " active" : ""
                  }`}
                  onClick={() => setCategory(cat)}
                >
                  {CATEGORY_META[cat].label}
                </button>
              ))}
            </div>

            <input
              type="text"
              className="input-control"
              aria-label="노트 제목"
              placeholder="제목 (예: 출력 JSON 스키마와 예시를 함께 명시하면 파싱 실패가 0건으로 감소)"
              value={title}
              onChange={(e) => {
                setTitle(e.target.value);
                if (submitError) setSubmitError(null);
              }}
            />

            <textarea
              className="textarea-control"
              aria-label="노트 본문"
              placeholder="무엇을 시도했고 어떤 실행/A-B 실험 결과가 나왔는지, 다음에 재사용할 규칙이나 주의점을 구체적으로 기록하세요..."
              value={body}
              onChange={(e) => {
                setBody(e.target.value);
                if (submitError) setSubmitError(null);
              }}
            />

            <div className="row-between">
              <input
                type="text"
                className="input-control mono"
                aria-label="태그 (쉼표로 구분)"
                placeholder="태그 (쉼표 구분: json, tool-use, claude-sonnet)"
                value={tagsText}
                onChange={(e) => setTagsText(e.target.value)}
              />
            </div>

            {hasActiveContext && (
              <label className="row-inline type-micro">
                <input
                  type="checkbox"
                  checked={linkCurrentContext}
                  onChange={(e) => setLinkCurrentContext(e.target.checked)}
                />
                <span>
                  현재 {contextLinkSummary}에 연결
                </span>
              </label>
            )}

            {submitError && (
              <div className="banner-notice fail">{submitError}</div>
            )}
            {submitSuccess && (
              <div className="banner-notice pass">{submitSuccess}</div>
            )}

            <div className="row-between">
              <span className="type-micro muted">
                저장된 노트는 수정/삭제되지 않고 시간순 이력으로 누적됩니다.
              </span>
              <button
                type="submit"
                className="btn btn-primary"
                disabled={submitting || !title.trim() || !body.trim()}
              >
                <span>
                  {submitting
                    ? "저장 중..."
                    : "플레이북에 저장 (Append-Only)"}
                </span>
              </button>
            </div>
          </form>
        </section>

        {/* Filterable Knowledge Feed */}
        <section className="stack-sm" aria-label="축적된 지식 피드">
          <div className="row-between">
            <h3 className="type-heading">
              축적된 지식 피드 ({filteredNotes.length}/{notes.length})
            </h3>
            {searchQuery && (
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setSearchQuery("")}
              >
                <span>검색 초기화</span>
              </button>
            )}
          </div>

          <div className="row-between">
            <div className="filter-group" role="tablist" aria-label="카테고리 필터">
              <button
                type="button"
                role="tab"
                aria-selected={filterCategory === "all"}
                className={`filter-chip${filterCategory === "all" ? " active" : ""}`}
                onClick={() => setFilterCategory("all")}
              >
                전체 ({notes.length})
              </button>
              {CATEGORY_ORDER.map((cat) => (
                <button
                  key={cat}
                  type="button"
                  role="tab"
                  aria-selected={filterCategory === cat}
                  className={`filter-chip${filterCategory === cat ? " active" : ""}`}
                  onClick={() => setFilterCategory(cat)}
                >
                  {CATEGORY_META[cat].label} ({categoryCounts[cat]})
                </button>
              ))}
            </div>

            <input
              type="search"
              className="input-control select-compact"
              aria-label="플레이북 노트 검색"
              placeholder="제목, 본문, 태그 검색..."
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
            />
          </div>

          {loading && !playbook ? (
            <div className="skeleton-stack" aria-busy="true">
              <div className="skeleton-bar skeleton-bar-short" />
              <div className="skeleton-bar" />
              <div className="skeleton-bar skeleton-bar-med" />
            </div>
          ) : filteredNotes.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose muted">
                {notes.length === 0
                  ? "아직 기록된 플레이북 노트가 없습니다. 위 카드에서 첫 인사이트나 배운 규칙을 저장하거나, Playground 실행 결과에서 바로 노트를 축적해 보세요."
                  : "선택한 카테고리 또는 검색어와 일치하는 노트가 없습니다."}
              </p>
              {(filterCategory !== "all" || searchQuery) && (
                <div>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      setFilterCategory("all");
                      setSearchQuery("");
                    }}
                  >
                    <span>필터 모두 해제</span>
                  </button>
                </div>
              )}
            </div>
          ) : (
            <div className="stack-sm">
              {filteredNotes.map((note) => {
                const meta = CATEGORY_META[note.category];
                const verLabel = note.versionId
                  ? versionLabelById.get(note.versionId) ??
                    note.versionId.slice(0, 8)
                  : null;
                const expLabel = note.experimentId
                  ? experimentNameById.get(note.experimentId) ??
                    note.experimentId.slice(0, 8)
                  : null;

                return (
                  <article
                    key={note.id}
                    className="ui-card stack-sm playbook-note-card"
                  >
                    <div className="row-between">
                      <div className="row-inline">
                        <span
                          className={`badge-mono${meta.badgeClass ? ` ${meta.badgeClass}` : ""}`}
                        >
                          {meta.label}
                        </span>
                        <strong>{note.title}</strong>
                      </div>
                      <span className="type-micro mono muted">
                        {formatTimestamp(note.createdAt)}
                      </span>
                    </div>

                    <p className="prose playbook-note-body">{note.body}</p>

                    {(note.tags.length > 0 ||
                      note.versionId ||
                      note.experimentId ||
                      note.runId) && (
                      <div className="row-between">
                        <div className="row-inline">
                          {note.tags.map((tag) => (
                            <button
                              key={tag}
                              type="button"
                              className="filter-chip mono playbook-tag"
                              title={`#${tag} 태그로 필터링`}
                              onClick={() => setSearchQuery(tag)}
                            >
                              #{tag}
                            </button>
                          ))}
                        </div>

                        <div className="row-inline">
                          {note.versionId &&
                            (onOpenVersion ? (
                              <button
                                type="button"
                                className="btn btn-sm btn-ghost mono"
                                onClick={() => onOpenVersion(note.versionId!)}
                              >
                                <span>
                                  버전: {verLabel} ({note.versionId.slice(0, 8)})
                                </span>
                              </button>
                            ) : (
                              <span className="badge-mono">
                                버전: {verLabel}
                              </span>
                            ))}

                          {note.experimentId &&
                            (onOpenExperiment ? (
                              <button
                                type="button"
                                className="btn btn-sm btn-ghost mono"
                                onClick={() =>
                                  onOpenExperiment(note.experimentId!)
                                }
                              >
                                <span>
                                  실험: {expLabel} (
                                  {note.experimentId.slice(0, 8)})
                                </span>
                              </button>
                            ) : (
                              <span className="badge-mono">
                                실험: {expLabel}
                              </span>
                            ))}

                          {note.runId && (
                            <span className="badge-mono">
                              run {note.runId.slice(0, 8)}
                            </span>
                          )}
                        </div>
                      </div>
                    )}
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* Two-Column Bottom Evidence Grid */}
        <div className="split-2 playbook-evidence-grid">
          {/* Left: Prompt Evolution Ledger (v1 -> v2 -> v3) & A/B Win Rates */}
          <div className="stack-md">
            <section className="ui-card stack-sm playbook-card">
              <div className="row-between">
                <div className="row-inline">
                  <h3 className="type-heading">
                    Prompt Evolution Ledger ({versions.length})
                  </h3>
                  <HelpTip
                    title="프롬프트 진화 계보 (v1 → v2 → v3)"
                    body="각 버전이 어떤 부모 버전에서 어떤 방식(직접 수정, AI 제안, 린터 픽스, 가져오기)으로 파생되었는지 계보를 보여줍니다."
                    impact="버전 항목을 클릭하면 해당 버전의 파일 내용을 에디터에서 바로 열어볼 수 있습니다."
                    align="left"
                  />
                </div>
                <span className="type-micro mono muted">v1 → v2 → v3</span>
              </div>

              {versions.length === 0 ? (
                <p className="prose muted">
                  아직 저장된 버전이 없습니다. Editor에서 첫 프롬프트를 저장해
                  보세요.
                </p>
              ) : (
                <div className="stack-sm">
                  {versions.map((ver, idx) => {
                    const parentLabel = ver.parentVersionId
                      ? versionLabelById.get(ver.parentVersionId) ??
                        ver.parentVersionId.slice(0, 8)
                      : null;
                    const isCurrent = activeVersion?.id === ver.id;
                    return (
                      <div key={ver.id} className="hairline-row stack-sm">
                        <div className="row-between">
                          <div className="row-inline">
                            <span className="badge-mono">v{idx + 1}</span>
                            <strong>{ver.label}</strong>
                            <span className="badge-mono">{ver.originKind}</span>
                            {isCurrent && (
                              <span className="badge-mono pass">현재</span>
                            )}
                          </div>
                          {onOpenVersion && (
                            <button
                              type="button"
                              className="btn btn-sm"
                              onClick={() => onOpenVersion(ver.id)}
                            >
                              <span>열기</span>
                            </button>
                          )}
                        </div>
                        <div className="row-between type-micro mono muted">
                          <span>
                            {parentLabel
                              ? `${parentLabel} → ${ver.label}`
                              : "root version"}{" "}
                            · {ver.id.slice(0, 8)}
                          </span>
                          <span>{formatTimestamp(ver.createdAt)}</span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>

            <section className="ui-card stack-sm playbook-card">
              <div className="row-between">
                <div className="row-inline">
                  <h3 className="type-heading">
                    A/B 실험 승률 기록 ({experiments.length})
                  </h3>
                  <HelpTip
                    title="A/B 실험 승률 델타"
                    body="각 실험에서 Arm A(기준 버전) 대비 Arm B(개선 버전)의 통과율과 실행 횟수, 그리고 변화폭(%p)을 요약합니다."
                    impact="실험을 클릭하면 타임라인과 동기화 Diff 화면으로 이동해 정확히 어느 스텝에서 결과가 갈렸는지 분석할 수 있습니다."
                    align="left"
                  />
                </div>
              </div>

              {experiments.length === 0 ? (
                <p className="prose muted">
                  아직 A/B 비교 실험이 없습니다. 버전이 2개 이상이면
                  Playground의 1-Click v1 vs v2 비교를 실행해 보세요.
                </p>
              ) : (
                <div className="stack-sm">
                  {experiments.map((exp) => {
                    const labelA =
                      versionLabelById.get(exp.aVersionId) ??
                      exp.aVersionId.slice(0, 8);
                    const labelB =
                      versionLabelById.get(exp.bVersionId) ??
                      exp.bVersionId.slice(0, 8);
                    const deltaPct = (exp.armBPassRate - exp.armAPassRate) * 100;
                    const deltaClass =
                      deltaPct > 0.05
                        ? "pass"
                        : deltaPct < -0.05
                          ? "fail"
                          : "";
                    const deltaFormatted = `${deltaPct >= 0 ? "+" : ""}${deltaPct.toFixed(1)}%p`;

                    return (
                      <div key={exp.id} className="hairline-row stack-sm">
                        <div className="row-between">
                          <div className="row-inline">
                            <strong>{exp.name}</strong>
                            <span className="badge-mono">{exp.status}</span>
                          </div>
                          {onOpenExperiment && (
                            <button
                              type="button"
                              className="btn btn-sm"
                              onClick={() => onOpenExperiment(exp.id)}
                            >
                              <span>타임라인 보기</span>
                            </button>
                          )}
                        </div>

                        <div className="row-between type-micro mono">
                          <span>
                            A ({labelA}):{" "}
                            <strong>{formatPassRatePct(exp.armAPassRate)}</strong>{" "}
                            ({exp.armARuns} runs) vs B ({labelB}):{" "}
                            <strong>{formatPassRatePct(exp.armBPassRate)}</strong>{" "}
                            ({exp.armBRuns} runs)
                          </span>
                          <span
                            className={`badge-mono${deltaClass ? ` ${deltaClass}` : ""}`}
                          >
                            Δ {deltaFormatted}
                          </span>
                        </div>

                        <div className="row-between type-micro mono muted">
                          <span>
                            {exp.runner}/{exp.model}
                          </span>
                          <span>{formatTimestamp(exp.createdAt)}</span>
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>

          {/* Right: Experiment-Verified Claims & Active Layered Guides */}
          <div className="stack-md">
            <section className="ui-card stack-sm playbook-card">
              <div className="row-between">
                <div className="row-inline">
                  <h3 className="type-heading">
                    Experiment-Verified Claims ({claims.length})
                  </h3>
                  <HelpTip
                    title="실험 검증 Claim"
                    body="A/B 실험 분석에서 도출된 가설(hypothesis)이 후속 실험으로 검증(verified)되거나 반박(refuted)된 상태를 추적합니다."
                    impact="검증된 Claim은 단순 감이 아니라 실제 재현 데이터에 기반한 프롬프트 작성 규칙으로 축적됩니다."
                    align="right"
                  />
                </div>
              </div>

              {claims.length === 0 ? (
                <p className="prose muted">
                  아직 도출된 Claim이 없습니다. A/B 실험 완료 후 우측
                  Inspector의 Claims 탭에서 분석을 실행하면 이곳에 자동
                  집계됩니다.
                </p>
              ) : (
                <div className="stack-sm">
                  {claims.map((claim) => (
                    <div key={claim.id} className="hairline-row stack-sm">
                      <div className="row-between">
                        <span
                          className={`badge-mono ${claimStatusBadgeClass(claim.status)}`}
                        >
                          {claimStatusLabel(claim.status)}
                        </span>
                        <span className="type-micro mono muted">
                          인용 실행 {claim.citedRuns.length}건
                          {claim.model ? ` · ${claim.model}` : ""}
                        </span>
                      </div>
                      <p className="prose">{claim.text}</p>
                      <div className="row-between type-micro mono muted">
                        <span>{formatTimestamp(claim.createdAt)}</span>
                        {onOpenExperiment && (
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost mono"
                            onClick={() => onOpenExperiment(claim.experimentId)}
                          >
                            <span>
                              근거 실험 {claim.experimentId.slice(0, 8)}
                            </span>
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>

            <section className="ui-card stack-sm playbook-card">
              <div className="row-between">
                <div className="row-inline">
                  <h3 className="type-heading">
                    Active Layered Guides ({guides.length})
                  </h3>
                  <HelpTip
                    title="계층별 프롬프트 가이드 (common / vendor / model)"
                    body="공통 원칙(common), 벤더별 가이드(vendor), 특정 모델 최적화 지침(model) 순으로 조합되어 리뷰와 AI 최적화에 근거로 제공됩니다."
                    impact="가이드 항목을 등록해 두면 AI 최적화 시 공식 베스트 프랙티스가 자동으로 함께 전달됩니다."
                    align="right"
                  />
                </div>
              </div>

              {guides.length === 0 ? (
                <p className="prose muted">
                  등록된 가이드 항목이 아직 없습니다. Inspector의 Review 탭이나
                  가이드 팩 플러그인으로 계층별 가이드를 불러올 수 있습니다.
                </p>
              ) : (
                <div className="stack-sm">
                  {guides.map((guide) => {
                    const layerCls = guideLayerBadgeClass(guide.layer);
                    return (
                      <div key={guide.hash} className="hairline-row stack-sm">
                        <div className="row-between">
                          <span
                            className={`badge-mono${layerCls ? ` ${layerCls}` : ""}`}
                          >
                            {guide.layer}
                          </span>
                          <span className="type-micro mono muted">
                            {guide.hash.slice(0, 8)}
                          </span>
                        </div>
                        <p className="prose">{guideDisplayTitle(guide)}</p>
                        {guide.sourceUrl && (
                          <div className="type-micro mono muted">
                            {isSafeHttpUrl(guide.sourceUrl) ? (
                              <a
                                href={guide.sourceUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="secondary"
                              >
                                {guide.sourceUrl}
                              </a>
                            ) : (
                              <span>{guide.sourceUrl}</span>
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </section>
          </div>
        </div>
      </div>
      )}
    </div>
  );
};
