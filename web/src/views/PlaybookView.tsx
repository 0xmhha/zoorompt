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
import {
  StatusBadge,
  type StatusBadgeTone,
  UnderlineTabs,
  type UnderlineTabItem,
} from "../components/atoms";
import { IconPlaybook, IconSparkles } from "../components/Icons";
import { RecommendationsPanel } from "../components/RecommendationsPanel";

export type PlaybookMode = "playbook" | "recommendations" | "evidence";

export type PlaybookEvidenceFilter =
  | "all"
  | "claims"
  | "guides"
  | "summaries";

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
  initialMode?: PlaybookMode;
  defaultComposeOpen?: boolean;
  initialEvidenceFilter?: PlaybookEvidenceFilter;
  initialFilterCategory?: "all" | PlaybookNoteCategory;
  initialSearchQuery?: string;
}

const CATEGORY_META: Record<
  PlaybookNoteCategory,
  { label: string; shortLabel: string; tone: StatusBadgeTone }
> = {
  insight: {
    label: "인사이트",
    shortLabel: "인사이트",
    tone: "info",
  },
  pitfall: {
    label: "실패 패턴/함정",
    shortLabel: "함정",
    tone: "fail",
  },
  rule: {
    label: "검증된 규칙",
    shortLabel: "규칙",
    tone: "pass",
  },
  todo: {
    label: "다음 개선 아이디어",
    shortLabel: "아이디어",
    tone: "warn",
  },
};

const CATEGORY_ORDER: PlaybookNoteCategory[] = [
  "insight",
  "pitfall",
  "rule",
  "todo",
];

export function categoryToBadgeTone(
  category: PlaybookNoteCategory,
): StatusBadgeTone {
  return CATEGORY_META[category].tone;
}

export function claimStatusToBadgeTone(
  status: ClaimDTO["status"],
): StatusBadgeTone {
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
      return "검증됨";
    case "refuted":
      return "반박됨";
    default:
      return "가설";
  }
}

export function guideLayerToBadgeTone(layer: string): StatusBadgeTone {
  switch (layer.toLowerCase()) {
    case "model":
      return "pass";
    case "vendor":
      return "warn";
    case "common":
      return "info";
    default:
      return "neutral";
  }
}

export function formatConciseTimestamp(iso: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const yyyy = d.getUTCFullYear();
  const mm = String(d.getUTCMonth() + 1).padStart(2, "0");
  const dd = String(d.getUTCDate()).padStart(2, "0");
  const hh = String(d.getUTCHours()).padStart(2, "0");
  const min = String(d.getUTCMinutes()).padStart(2, "0");
  return `${yyyy}.${mm}.${dd} ${hh}:${min}`;
}

function formatPassRatePct(rate: number): string {
  const clamped = Number.isFinite(rate) ? Math.max(0, Math.min(1, rate)) : 0;
  return `${(clamped * 100).toFixed(1)}%`;
}

function isSafeHttpUrl(url: string): boolean {
  const trimmed = url.trim();
  return trimmed.startsWith("https://") || trimmed.startsWith("http://");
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

export function parseNoteTags(tagsText: string): string[] {
  return Array.from(
    new Set(
      tagsText
        .split(",")
        .map((t) => t.trim())
        .filter(Boolean),
    ),
  );
}

export function filterPlaybookNotes(
  notes: readonly PlaybookNoteDTO[],
  filterCategory: "all" | PlaybookNoteCategory,
  searchQuery: string,
): PlaybookNoteDTO[] {
  const q = searchQuery.trim().toLowerCase();
  const sorted = [...notes].sort((a, b) =>
    b.createdAt.localeCompare(a.createdAt),
  );
  return sorted.filter((n: PlaybookNoteDTO) => {
    if (filterCategory !== "all" && n.category !== filterCategory) {
      return false;
    }
    if (!q) return true;
    const meta = CATEGORY_META[n.category];
    const haystack = [
      n.title,
      n.body,
      n.category,
      meta?.label ?? "",
      meta?.shortLabel ?? "",
      ...n.tags,
    ]
      .join(" ")
      .toLowerCase();
    return haystack.includes(q);
  });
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
  initialMode = "playbook",
  defaultComposeOpen = false,
  initialEvidenceFilter = "all",
  initialFilterCategory = "all",
  initialSearchQuery = "",
}) => {
  const [playbookMode, setPlaybookMode] = useState<PlaybookMode>(initialMode);
  const [composeOpen, setComposeOpen] = useState<boolean>(defaultComposeOpen);
  const [evidenceFilter, setEvidenceFilter] =
    useState<PlaybookEvidenceFilter>(initialEvidenceFilter);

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
  >(initialFilterCategory);
  const [searchQuery, setSearchQuery] = useState(initialSearchQuery);

  const notes = playbook?.notes ?? [];
  const claims = playbook?.claims ?? [];
  const guides = playbook?.guides ?? [];
  const versions = playbook?.versions ?? [];
  const experiments = playbook?.experiments ?? [];

  const modeTabs: UnderlineTabItem[] = useMemo(
    () => [
      {
        id: "playbook",
        label: "노트 & 규칙",
        badge: notes.length,
        testId: "playbook-tab-knowledge",
      },
      {
        id: "recommendations",
        label: "AI 추천",
        testId: "playbook-tab-recommendations",
      },
      {
        id: "evidence",
        label: "가이드 & 클레임",
        badge: guides.length + claims.length,
        testId: "playbook-tab-evidence",
      },
    ],
    [notes.length, guides.length, claims.length],
  );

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

  const filteredNotes = useMemo(
    () => filterPlaybookNotes(notes, filterCategory, searchQuery),
    [notes, filterCategory, searchQuery],
  );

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
    return parts.join(" · ");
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

    const parsedTags = parseNoteTags(tagsText);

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
      setComposeOpen(false);
      setSubmitSuccess(`"${trimmedTitle}" 노트를 저장했습니다.`);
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

  const isFiltered =
    filterCategory !== "all" || searchQuery.trim().length > 0;

  const showClaimsSection =
    evidenceFilter === "all" || evidenceFilter === "claims";
  const showGuidesSection =
    evidenceFilter === "all" || evidenceFilter === "guides";
  const showSummariesSection =
    evidenceFilter === "all" || evidenceFilter === "summaries";

  return (
    <div
      className="main-stage"
      data-testid={
        !project && playbookMode !== "recommendations"
          ? "playbook-empty-state"
          : "playbook-view"
      }
    >
      {/* Header */}
      <div className="stage-header">
        <div className="stage-header-group minw-0">
          <span className="zone-header-badge" data-zone="playbook">
            <IconPlaybook size={14} />
            <span>Playbook</span>
          </span>
          <h2 className="type-heading">
            {project ? project.name : "Prompt Knowledge Playbook"}
          </h2>
          {project ? (
            <StatusBadge tone="neutral" mono>
              {`노트 ${notes.length} · 클레임 ${claims.length} · 실험 ${experiments.length}`}
            </StatusBadge>
          ) : (
            <StatusBadge tone="pass" mono>
              오프라인 패턴 즉시 사용
            </StatusBadge>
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
              <span>사이드바 자동 숨김 (⌘B)</span>
            </button>
          )}
          {project && playbookMode !== "recommendations" && (
            <button
              type="button"
              className="btn btn-sm"
              data-testid="playbook-refresh-btn"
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

      {/* Rose UnderlineTabs Mode Switcher */}
      <div
        className="settings-tabs"
        data-zone="playbook"
        data-testid="playbook-mode-tabs"
      >
        <UnderlineTabs
          tabs={modeTabs}
          activeId={playbookMode}
          onSelect={(id) => setPlaybookMode(id as PlaybookMode)}
          accent="rose"
          ariaLabel="Playbook 모드 전환"
        />
      </div>

      {/* Tab 2: AI Recommendations (available with or without active project) */}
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
        /* Empty Project State */
        <div className="stage-scroll">
          <div className="empty-state-box">
            <div className="row-inline">
              <IconPlaybook size={20} />
              <h2 className="type-title">Prompt Knowledge Playbook</h2>
            </div>
            <p className="prose">
              프롬프트와 스킬을 반복 개선하며 얻은 규칙, 실패 패턴, 실험 검증
              클레임과 계층형 가이드를 프로젝트별로 누적 관리합니다.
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
                      ? "샘플 생성 중..."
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
                <span>AI 추천 패턴 보기</span>
              </button>
            </div>
          </div>
        </div>
      ) : playbookMode === "playbook" ? (
        /* Tab 1: 노트 & 규칙 (1-line toolbar + collapsible composer + 2-column card grid) */
        <div className="stage-scroll stack-md">
          {/* Crisp 1-Line Search + Category Select + New Note CTA Toolbar */}
          <div
            className="row-between minw-0"
            data-testid="playbook-notes-toolbar"
          >
            <input
              type="search"
              className="input-control minw-0"
              aria-label="플레이북 노트 검색"
              data-testid="playbook-search-input"
              placeholder="노트 제목·본문·태그 검색..."
              value={searchQuery}
              onChange={(e) => {
                setSearchQuery(e.target.value);
                if (submitSuccess) setSubmitSuccess(null);
              }}
            />

            <select
              className="select-control"
              aria-label="카테고리 필터"
              data-testid="playbook-category-filter"
              value={filterCategory}
              onChange={(e) =>
                setFilterCategory(
                  e.target.value as "all" | PlaybookNoteCategory,
                )
              }
            >
              <option value="all">{`전체 (${notes.length})`}</option>
              {CATEGORY_ORDER.map((cat) => (
                <option key={cat} value={cat}>
                  {`${CATEGORY_META[cat].shortLabel} (${categoryCounts[cat]})`}
                </option>
              ))}
            </select>

            {isFiltered && (
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                data-testid="playbook-reset-filter-btn"
                onClick={() => {
                  setFilterCategory("all");
                  setSearchQuery("");
                }}
              >
                <span>초기화</span>
              </button>
            )}

            <button
              type="button"
              className={`btn${composeOpen ? "" : " btn-primary"}`}
              data-testid="playbook-toggle-compose-btn"
              aria-expanded={composeOpen}
              onClick={() => {
                setComposeOpen((prev) => !prev);
                setSubmitError(null);
                setSubmitSuccess(null);
              }}
            >
              <span>{composeOpen ? "작성 닫기" : "+ 새 노트 기록"}</span>
            </button>
          </div>

          {submitSuccess && (
            <div
              className="banner-notice pass"
              data-testid="playbook-submit-success"
            >
              {submitSuccess}
            </div>
          )}

          {/* Collapsible Note Composer Drawer */}
          {composeOpen && (
            <section
              className="playbook-compose-drawer"
              aria-label="새 노트 기록"
              data-testid="playbook-compose-drawer"
            >
              <div className="row-between">
                <strong className="type-heading">새 노트 기록</strong>
                <StatusBadge tone="neutral" mono>
                  Append-Only
                </StatusBadge>
              </div>

              <form
                className="stack-sm"
                onSubmit={(e) => void handleSubmitNote(e)}
              >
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
                      className={`filter-chip${category === cat ? " active" : ""}`}
                      data-testid={`playbook-compose-cat-${cat}`}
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
                  data-testid="playbook-compose-title"
                  placeholder="제목 (예: JSON 스키마와 예시를 함께 명시하면 파싱 실패가 제거됨)"
                  value={title}
                  onChange={(e) => {
                    setTitle(e.target.value);
                    if (submitError) setSubmitError(null);
                  }}
                />

                <textarea
                  className="textarea-control"
                  aria-label="노트 본문"
                  data-testid="playbook-compose-body"
                  placeholder="관찰한 패턴, 실험 근거, 재사용할 규칙이나 주의점을 간결하게 기록하세요..."
                  value={body}
                  onChange={(e) => {
                    setBody(e.target.value);
                    if (submitError) setSubmitError(null);
                  }}
                />

                <input
                  type="text"
                  className="input-control mono"
                  aria-label="태그 (쉼표로 구분)"
                  data-testid="playbook-compose-tags"
                  placeholder="태그 (쉼표 구분: json, schema, sonnet)"
                  value={tagsText}
                  onChange={(e) => setTagsText(e.target.value)}
                />

                {hasActiveContext && (
                  <label className="row-inline type-micro">
                    <input
                      type="checkbox"
                      data-testid="playbook-compose-link-context"
                      checked={linkCurrentContext}
                      onChange={(e) => setLinkCurrentContext(e.target.checked)}
                    />
                    <span>{`현재 컨텍스트 연결 (${contextLinkSummary})`}</span>
                  </label>
                )}

                {submitError && (
                  <div
                    className="banner-notice fail"
                    data-testid="playbook-submit-error"
                  >
                    {submitError}
                  </div>
                )}

                <div className="row-between">
                  <span className="type-micro muted">
                    시간순 추가 전용으로 기록됩니다.
                  </span>
                  <div className="row-inline">
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      data-testid="playbook-cancel-compose-btn"
                      onClick={() => {
                        setComposeOpen(false);
                        setSubmitError(null);
                      }}
                    >
                      <span>취소</span>
                    </button>
                    <button
                      type="submit"
                      className="btn btn-sm btn-primary"
                      data-testid="playbook-submit-note-btn"
                      disabled={submitting || !title.trim() || !body.trim()}
                    >
                      <span>{submitting ? "저장 중..." : "노트 저장"}</span>
                    </button>
                  </div>
                </div>
              </form>
            </section>
          )}

          {/* Breathable 2-Column Notes Grid */}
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
                  ? "아직 기록된 노트가 없습니다. '+ 새 노트 기록' 버튼으로 첫 규칙이나 인사이트를 추가해 보세요."
                  : "선택한 필터 또는 검색어와 일치하는 노트가 없습니다."}
              </p>
              {notes.length === 0 ? (
                <div>
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    onClick={() => setComposeOpen(true)}
                  >
                    <span>+ 첫 노트 기록하기</span>
                  </button>
                </div>
              ) : (
                isFiltered && (
                  <div>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => {
                        setFilterCategory("all");
                        setSearchQuery("");
                      }}
                    >
                      <span>필터 초기화</span>
                    </button>
                  </div>
                )
              )}
            </div>
          ) : (
            <div className="playbook-v2-grid" data-testid="playbook-notes-grid">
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
                    className="playbook-note-card"
                    data-testid={`playbook-note-card-${note.id}`}
                  >
                    <div className="row-between">
                      <div className="row-inline minw-0">
                        <StatusBadge tone={meta.tone} dot>
                          {meta.shortLabel}
                        </StatusBadge>
                        <strong>{note.title}</strong>
                      </div>
                      <span className="type-micro mono muted">
                        {formatConciseTimestamp(note.createdAt)}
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
                              {`#${tag}`}
                            </button>
                          ))}
                        </div>

                        <div className="row-inline">
                          {note.versionId &&
                            (onOpenVersion ? (
                              <button
                                type="button"
                                className="filter-chip mono"
                                data-testid={`playbook-note-version-${note.id}`}
                                title={`버전 ${verLabel} (${note.versionId.slice(0, 8)}) 열기`}
                                onClick={() => onOpenVersion(note.versionId!)}
                              >
                                {`↗ ${verLabel}`}
                              </button>
                            ) : (
                              <StatusBadge tone="neutral" mono>
                                {verLabel}
                              </StatusBadge>
                            ))}

                          {note.experimentId &&
                            (onOpenExperiment ? (
                              <button
                                type="button"
                                className="filter-chip mono"
                                data-testid={`playbook-note-experiment-${note.id}`}
                                title={`실험 ${expLabel} (${note.experimentId.slice(0, 8)}) 타임라인 열기`}
                                onClick={() =>
                                  onOpenExperiment(note.experimentId!)
                                }
                              >
                                {`⚡ ${expLabel}`}
                              </button>
                            ) : (
                              <StatusBadge tone="neutral" mono>
                                {expLabel}
                              </StatusBadge>
                            ))}

                          {note.runId && (
                            <StatusBadge tone="neutral" mono>
                              {`run:${note.runId.slice(0, 6)}`}
                            </StatusBadge>
                          )}
                        </div>
                      </div>
                    )}
                  </article>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        /* Tab 3: 가이드 & 클레임 (Compact Sub-Filter + Breathable Cards) */
        <div className="stage-scroll stack-md">
          {/* Compact Sub-Filter Bar */}
          <div
            className="row-between"
            data-testid="playbook-evidence-subfilter"
          >
            <div
              className="filter-group"
              role="tablist"
              aria-label="가이드 및 클레임 필터"
            >
              <button
                type="button"
                role="tab"
                aria-selected={evidenceFilter === "all"}
                className={`filter-chip${evidenceFilter === "all" ? " active" : ""}`}
                data-testid="playbook-evidence-filter-all"
                onClick={() => setEvidenceFilter("all")}
              >
                {`전체 (${claims.length + guides.length + versions.length + experiments.length})`}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={evidenceFilter === "claims"}
                className={`filter-chip${evidenceFilter === "claims" ? " active" : ""}`}
                data-testid="playbook-evidence-filter-claims"
                onClick={() => setEvidenceFilter("claims")}
              >
                {`클레임 (${claims.length})`}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={evidenceFilter === "guides"}
                className={`filter-chip${evidenceFilter === "guides" ? " active" : ""}`}
                data-testid="playbook-evidence-filter-guides"
                onClick={() => setEvidenceFilter("guides")}
              >
                {`가이드 (${guides.length})`}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={evidenceFilter === "summaries"}
                className={`filter-chip${evidenceFilter === "summaries" ? " active" : ""}`}
                data-testid="playbook-evidence-filter-summaries"
                onClick={() => setEvidenceFilter("summaries")}
              >
                {`버전·실험 요약 (${versions.length + experiments.length})`}
              </button>
            </div>
          </div>

          {/* 1. Experiment-Verified Claims */}
          {showClaimsSection && (
            <section
              className="stack-sm"
              aria-label="실험 검증 클레임"
              data-testid="playbook-claims-section"
            >
              <div className="row-inline">
                <h3 className="type-heading">실험 검증 클레임</h3>
                <StatusBadge tone="neutral" mono>
                  {claims.length}
                </StatusBadge>
              </div>

              {claims.length === 0 ? (
                <div className="empty-state-box">
                  <p className="prose muted">
                    도출된 클레임이 없습니다. A/B 실험 완료 후 우측 Inspector
                    Claims 분석을 실행하면 자동 집계됩니다.
                  </p>
                </div>
              ) : (
                <div
                  className="playbook-v2-grid"
                  data-testid="playbook-claims-grid"
                >
                  {claims.map((claim) => (
                    <article key={claim.id} className="playbook-note-card">
                      <div className="row-between">
                        <StatusBadge
                          tone={claimStatusToBadgeTone(claim.status)}
                          dot
                        >
                          {claimStatusLabel(claim.status)}
                        </StatusBadge>
                        <span className="type-micro mono muted">
                          {`인용 ${claim.citedRuns.length}건${claim.model ? ` · ${claim.model}` : ""}`}
                        </span>
                      </div>
                      <p className="prose">{claim.text}</p>
                      <div className="row-between type-micro mono muted">
                        <span>{formatConciseTimestamp(claim.createdAt)}</span>
                        {onOpenExperiment && (
                          <button
                            type="button"
                            className="filter-chip mono"
                            onClick={() => onOpenExperiment(claim.experimentId)}
                          >
                            {`⚡ ${experimentNameById.get(claim.experimentId) ?? claim.experimentId.slice(0, 8)}`}
                          </button>
                        )}
                      </div>
                    </article>
                  ))}
                </div>
              )}
            </section>
          )}

          {/* 2. Active Layered Guides */}
          {showGuidesSection && (
            <section
              className="stack-sm"
              aria-label="계층형 프롬프트 가이드"
              data-testid="playbook-guides-section"
            >
              <div className="row-inline">
                <h3 className="type-heading">계층형 프롬프트 가이드</h3>
                <StatusBadge tone="neutral" mono>
                  {guides.length}
                </StatusBadge>
              </div>

              {guides.length === 0 ? (
                <div className="empty-state-box">
                  <p className="prose muted">
                    등록된 가이드가 없습니다. Inspector Review 탭이나 가이드 팩
                    플러그인으로 불러올 수 있습니다.
                  </p>
                </div>
              ) : (
                <div
                  className="playbook-v2-grid"
                  data-testid="playbook-guides-grid"
                >
                  {guides.map((guide) => (
                    <article key={guide.hash} className="playbook-note-card">
                      <div className="row-between">
                        <StatusBadge
                          tone={guideLayerToBadgeTone(guide.layer)}
                          mono
                        >
                          {guide.layer}
                        </StatusBadge>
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
                    </article>
                  ))}
                </div>
              )}
            </section>
          )}

          {/* 3. Version & Experiment Cross-Reference Summaries */}
          {showSummariesSection && (
            <div
              className="playbook-v2-grid"
              data-testid="playbook-summaries-grid"
            >
              {/* Versions Summary Card */}
              <section
                className="playbook-note-card"
                aria-label="버전 요약"
                data-testid="playbook-versions-summary"
              >
                <div className="row-between">
                  <h3 className="type-heading">버전 요약</h3>
                  <StatusBadge tone="neutral" mono>
                    {versions.length}
                  </StatusBadge>
                </div>

                {versions.length === 0 ? (
                  <p className="prose muted">저장된 버전이 없습니다.</p>
                ) : (
                  <div>
                    {versions.map((ver, idx) => {
                      const parentLabel = ver.parentVersionId
                        ? versionLabelById.get(ver.parentVersionId) ??
                          ver.parentVersionId.slice(0, 8)
                        : null;
                      const isCurrent = activeVersion?.id === ver.id;
                      return (
                        <div key={ver.id} className="hairline-row stack-sm">
                          <div className="row-between">
                            <div className="row-inline minw-0">
                              <StatusBadge
                                tone={isCurrent ? "info" : "neutral"}
                                mono
                              >
                                {`v${idx + 1}`}
                              </StatusBadge>
                              <strong>{ver.label}</strong>
                              <StatusBadge tone="neutral" mono>
                                {ver.originKind}
                              </StatusBadge>
                              {isCurrent && (
                                <StatusBadge tone="pass">현재</StatusBadge>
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
                                ? `↳ ${parentLabel} · ${ver.id.slice(0, 8)}`
                                : `root · ${ver.id.slice(0, 8)}`}
                            </span>
                            <span>{formatConciseTimestamp(ver.createdAt)}</span>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>

              {/* A/B Experiments Summary Card */}
              <section
                className="playbook-note-card"
                aria-label="A/B 실험 요약"
                data-testid="playbook-experiments-summary"
              >
                <div className="row-between">
                  <h3 className="type-heading">A/B 실험 요약</h3>
                  <StatusBadge tone="neutral" mono>
                    {experiments.length}
                  </StatusBadge>
                </div>

                {experiments.length === 0 ? (
                  <p className="prose muted">실행된 A/B 실험이 없습니다.</p>
                ) : (
                  <div>
                    {experiments.map((exp) => {
                      const labelA =
                        versionLabelById.get(exp.aVersionId) ??
                        exp.aVersionId.slice(0, 8);
                      const labelB =
                        versionLabelById.get(exp.bVersionId) ??
                        exp.bVersionId.slice(0, 8);
                      const deltaPct =
                        (exp.armBPassRate - exp.armAPassRate) * 100;
                      const deltaTone: StatusBadgeTone =
                        deltaPct > 0.05
                          ? "pass"
                          : deltaPct < -0.05
                            ? "fail"
                            : "neutral";
                      const deltaFormatted = `${deltaPct >= 0 ? "+" : ""}${deltaPct.toFixed(1)}%p`;

                      return (
                        <div key={exp.id} className="hairline-row stack-sm">
                          <div className="row-between">
                            <div className="row-inline minw-0">
                              <strong>{exp.name}</strong>
                              <StatusBadge tone={deltaTone} mono>
                                {`Δ ${deltaFormatted}`}
                              </StatusBadge>
                            </div>
                            {onOpenExperiment && (
                              <button
                                type="button"
                                className="btn btn-sm"
                                onClick={() => onOpenExperiment(exp.id)}
                              >
                                <span>타임라인</span>
                              </button>
                            )}
                          </div>

                          <div className="row-between type-micro mono muted">
                            <span>
                              {`A(${labelA}) ${formatPassRatePct(exp.armAPassRate)} vs B(${labelB}) ${formatPassRatePct(exp.armBPassRate)}`}
                            </span>
                            <span>{`${exp.runner}/${exp.model}`}</span>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>
            </div>
          )}
        </div>
      )}
    </div>
  );
};
