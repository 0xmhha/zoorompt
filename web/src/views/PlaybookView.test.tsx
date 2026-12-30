import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  ProjectDTO,
  ProjectPlaybookDTO,
  VersionDTO,
} from "../api/schemas";
import {
  categoryToBadgeTone,
  claimStatusToBadgeTone,
  filterPlaybookNotes,
  formatConciseTimestamp,
  guideLayerToBadgeTone,
  parseNoteTags,
  PlaybookView,
  type PlaybookViewProps,
} from "./PlaybookView";

const SAMPLE_PROJECT: ProjectDTO = {
  id: "01ARZ3NDEKTSV4RRFFQ69G5FAV",
  name: "sql-skill-lab",
  dataClass: "shareable",
  createdAt: "2026-12-30T01:00:00Z",
};

const V1_ID =
  "1111111111111111111111111111111111111111111111111111111111111111";
const V2_ID =
  "2222222222222222222222222222222222222222222222222222222222222222";
const EXP_ID = "01JF9Z0004EXP0000000000001";
const RUN_ID = "01JF9Z0005RUN0000000000001";

const SAMPLE_ACTIVE_VERSION: VersionDTO = {
  id: V2_ID,
  createdAt: "2026-12-30T02:30:00Z",
  kind: "skill",
  manifestBlob:
    "8888888888888888888888888888888888888888888888888888888888888888",
  effectiveDataClass: "shareable",
  floors: [],
  files: [
    {
      path: "SKILL.md",
      mode: "0644",
      blobHash:
        "3333333333333333333333333333333333333333333333333333333333333333",
      sizeBytes: 34,
      content: "# SQL Skill\nReturn valid SQL only.",
    },
  ],
  lineage: [
    {
      id: "01JF9Z0002LIN0000000000002",
      projectId: SAMPLE_PROJECT.id,
      versionId: V2_ID,
      parentVersionId: V1_ID,
      originKind: "fix",
      originId: "",
      label: "v2-strict-schema",
      createdAt: "2026-12-30T02:30:00Z",
    },
  ],
};

const SAMPLE_PLAYBOOK: ProjectPlaybookDTO = {
  projectId: SAMPLE_PROJECT.id,
  notes: [
    {
      id: "01JF9Z0010NOTE000000000001",
      projectId: SAMPLE_PROJECT.id,
      versionId: V2_ID,
      experimentId: EXP_ID,
      runId: RUN_ID,
      category: "rule",
      title: "Explicit JSON schema eliminates markdown fences",
      body: "Placing the JSON schema at the bottom of SKILL.md raised pass rate to 100%.",
      tags: ["json", "schema"],
      createdAt: "2026-12-30T04:15:00Z",
    },
    {
      id: "01JF9Z0010NOTE000000000002",
      projectId: SAMPLE_PROJECT.id,
      versionId: V1_ID,
      category: "pitfall",
      title: "Polite hedging increases token count by 28%",
      body: "Avoid conversational filler before system constraints.",
      tags: ["token-economy"],
      createdAt: "2026-12-30T03:10:00Z",
    },
    {
      id: "01JF9Z0010NOTE000000000003",
      projectId: SAMPLE_PROJECT.id,
      category: "insight",
      title: "Few-shot edge cases anchor null-handling",
      body: "Two compact null-column examples outperform a 10-line prose warning.",
      tags: ["few-shot"],
      createdAt: "2026-12-30T02:05:00Z",
    },
    {
      id: "01JF9Z0010NOTE000000000004",
      projectId: SAMPLE_PROJECT.id,
      category: "todo",
      title: "Benchmark Haiku latency on 3-turn scenario",
      body: "Run multi-turn latency sweep next.",
      tags: ["latency"],
      createdAt: "2026-12-30T01:45:00Z",
    },
  ],
  claims: [
    {
      id: "01JF9Z0020CLM0000000000001",
      analysisId: "01JF9Z0021ANL0000000000001",
      experimentId: EXP_ID,
      text: "Bottom-anchored output contract improves strict JSON compliance.",
      citedRuns: [RUN_ID],
      status: "verified",
      followupExperimentId: null,
      effectiveClass: "shareable",
      model: "claude-sonnet-4-6",
      events: [],
      createdAt: "2026-12-30T04:00:00Z",
    },
    {
      id: "01JF9Z0020CLM0000000000002",
      analysisId: "01JF9Z0021ANL0000000000001",
      experimentId: EXP_ID,
      text: "Verbose persona preamble improves SQL join accuracy.",
      citedRuns: [RUN_ID],
      status: "refuted",
      followupExperimentId: null,
      effectiveClass: "shareable",
      events: [],
      createdAt: "2026-12-30T03:30:00Z",
    },
  ],
  guides: [
    {
      hash: "4444444444444444444444444444444444444444444444444444444444444444",
      layer: "model",
      sourceUrl: "https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering",
      fetchedAt: "2026-12-30T01:00:00Z",
      quote: "Use XML tags to separate instructions from variable input.",
      textBlob:
        "5555555555555555555555555555555555555555555555555555555555555555",
    },
    {
      hash: "6666666666666666666666666666666666666666666666666666666666666666",
      layer: "vendor",
      sourceUrl: "javascript:alert(1)",
      fetchedAt: "2026-12-30T01:00:00Z",
      quote: "Prefer deterministic schema constraints over soft hints.",
      textBlob:
        "7777777777777777777777777777777777777777777777777777777777777777",
    },
  ],
  versions: [
    {
      id: V1_ID,
      label: "v1-baseline",
      parentVersionId: null,
      originKind: "import",
      createdAt: "2026-12-30T01:10:00Z",
    },
    {
      id: V2_ID,
      label: "v2-strict-schema",
      parentVersionId: V1_ID,
      originKind: "fix",
      createdAt: "2026-12-30T02:30:00Z",
    },
  ],
  experiments: [
    {
      id: EXP_ID,
      name: "schema-anchor-ab",
      status: "completed",
      aVersionId: V1_ID,
      bVersionId: V2_ID,
      runner: "claudecode",
      model: "sonnet",
      armAPassRate: 0.6,
      armBPassRate: 1.0,
      armARuns: 5,
      armBRuns: 5,
      createdAt: "2026-12-30T03:50:00Z",
    },
  ],
};

function createProps(
  overrides: Partial<PlaybookViewProps> = {},
): PlaybookViewProps {
  return {
    project: SAMPLE_PROJECT,
    activeVersion: SAMPLE_ACTIVE_VERSION,
    activeFilePath: "SKILL.md",
    activeExperimentId: EXP_ID,
    activeRunId: RUN_ID,
    playbook: SAMPLE_PLAYBOOK,
    loading: false,
    explorerOpen: false,
    onToggleExplorer: vi.fn(),
    onRefresh: vi.fn(async () => {}),
    onAddNote: vi.fn(async () => {}),
    onOpenVersion: vi.fn(),
    onOpenExperiment: vi.fn(),
    onOpenCreateProject: vi.fn(),
    onLoadSampleProject: vi.fn(async () => {}),
    ...overrides,
  };
}

describe("Stage 2 S2-Playbook — PlaybookView", () => {
  it("renders Rose UnderlineTabs with playbook-tab-knowledge, playbook-tab-recommendations, and playbook-tab-evidence plus exact badges", () => {
    const html = renderToStaticMarkup(<PlaybookView {...createProps()} />);

    expect(html).toContain('data-testid="playbook-view"');
    expect(html).toContain('data-testid="playbook-mode-tabs"');
    expect(html).toContain('data-zone="playbook"');
    expect(html).toContain('class="atom-underline-tabs"');
    expect(html).toContain('data-accent="rose"');

    // Tab 1: 노트 & 규칙 (notes.length = 4)
    expect(html).toContain('data-testid="playbook-tab-knowledge"');
    expect(html).toContain("노트 &amp; 규칙");
    expect(html).toContain(
      'data-testid="playbook-tab-knowledge"><span>노트 &amp; 규칙</span><span class="atom-underline-tab-badge">4</span>',
    );

    // Tab 2: AI 추천
    expect(html).toContain('data-testid="playbook-tab-recommendations"');
    expect(html).toContain(">AI 추천</span>");

    // Tab 3: 가이드 & 클레임 (guides.length + claims.length = 2 + 2 = 4)
    expect(html).toContain('data-testid="playbook-tab-evidence"');
    expect(html).toContain(
      'data-testid="playbook-tab-evidence"><span>가이드 &amp; 클레임</span><span class="atom-underline-tab-badge">4</span>',
    );

    // Preserved contextual sidebar button
    expect(html).toContain('data-testid="playbook-open-sidebar-btn"');

    // Zero standalone HelpTip ? clutter and zero inline styles (N-10)
    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toContain("style=");
  });

  it("renders crisp 1-line toolbar, closed composer by default, and breathable .playbook-v2-grid note cards with StatusBadge tones and version/experiment pills", () => {
    const html = renderToStaticMarkup(<PlaybookView {...createProps()} />);

    // 1-line toolbar with search input, category <select>, and prominent + 새 노트 기록 CTA
    expect(html).toContain('data-testid="playbook-notes-toolbar"');
    expect(html).toContain('data-testid="playbook-search-input"');
    expect(html).toContain('data-testid="playbook-category-filter"');
    expect(html).toContain('data-testid="playbook-toggle-compose-btn"');
    expect(html).toContain("+ 새 노트 기록");
    expect(html).toContain('aria-expanded="false"');

    // Composer drawer stays collapsed on resting view
    expect(html).not.toContain('data-testid="playbook-compose-drawer"');
    expect(html).not.toContain("playbook-compose-drawer");

    // Breathable 2-column grid (.playbook-v2-grid) with StatusBadge tones
    expect(html).toContain('class="playbook-v2-grid"');
    expect(html).toContain('data-testid="playbook-notes-grid"');
    expect(html).toContain("Explicit JSON schema eliminates markdown fences");
    expect(html).toContain("Polite hedging increases token count by 28%");
    expect(html).toContain("Few-shot edge cases anchor null-handling");
    expect(html).toContain("Benchmark Haiku latency on 3-turn scenario");

    // Semantic StatusBadge tones across all 4 categories
    expect(html).toContain('data-tone="pass"');
    expect(html).toContain('data-tone="fail"');
    expect(html).toContain('data-tone="info"');
    expect(html).toContain('data-tone="warn"');

    // Concise timestamps & compact clickable version / experiment / run pills
    expect(html).toContain("2026.12.30 04:15");
    expect(html).toContain(
      'data-testid="playbook-note-version-01JF9Z0010NOTE000000000001"',
    );
    expect(html).toContain("↗ v2-strict-schema");
    expect(html).toContain(
      'data-testid="playbook-note-experiment-01JF9Z0010NOTE000000000001"',
    );
    expect(html).toContain("⚡ schema-anchor-ab");
    expect(html).toContain("run:01JF9Z");
    expect(html).toContain("#json");
    expect(html).toContain("#schema");

    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toContain("style=");
  });

  it("discloses .playbook-compose-drawer with category, title, body, tags, and context link when composer is opened", () => {
    const html = renderToStaticMarkup(
      <PlaybookView {...createProps({ defaultComposeOpen: true })} />,
    );

    expect(html).toContain('data-testid="playbook-toggle-compose-btn"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('class="playbook-compose-drawer"');
    expect(html).toContain('data-testid="playbook-compose-drawer"');
    expect(html).toContain('data-testid="playbook-compose-cat-insight"');
    expect(html).toContain('data-testid="playbook-compose-cat-pitfall"');
    expect(html).toContain('data-testid="playbook-compose-cat-rule"');
    expect(html).toContain('data-testid="playbook-compose-cat-todo"');
    expect(html).toContain('data-testid="playbook-compose-title"');
    expect(html).toContain('data-testid="playbook-compose-body"');
    expect(html).toContain('data-testid="playbook-compose-tags"');
    expect(html).toContain('data-testid="playbook-compose-link-context"');
    expect(html).toContain('data-testid="playbook-submit-note-btn"');
    expect(html).toContain('data-testid="playbook-cancel-compose-btn"');
    expect(html).toContain("버전(v2-strict-schema)");
    expect(html).toContain("실험(schema-anchor-ab)");

    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toContain("style=");
  });

  it("renders Tab 3 (가이드 & 클레임) with compact sub-filter (전체 / 클레임 / 가이드 / 버전·실험 요약) and safe URL handling", () => {
    const allHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          initialMode: "evidence",
          initialEvidenceFilter: "all",
        })}
      />,
    );

    expect(allHtml).toContain('data-testid="playbook-evidence-subfilter"');
    expect(allHtml).toContain("전체 (7)");
    expect(allHtml).toContain("클레임 (2)");
    expect(allHtml).toContain("가이드 (2)");
    expect(allHtml).toContain("버전·실험 요약 (3)");
    expect(allHtml).toContain('data-testid="playbook-claims-section"');
    expect(allHtml).toContain('data-testid="playbook-guides-section"');
    expect(allHtml).toContain('data-testid="playbook-summaries-grid"');
    expect(allHtml).toContain('data-testid="playbook-versions-summary"');
    expect(allHtml).toContain('data-testid="playbook-experiments-summary"');
    expect(allHtml).toContain("Δ +40.0%p");

    // Safe https URL renders an anchor, unsafe javascript: URL renders plain text only
    expect(allHtml).toContain(
      'href="https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering"',
    );
    expect(allHtml).not.toContain('href="javascript:alert(1)"');
    expect(allHtml).toContain("<span>javascript:alert(1)</span>");
    expect(allHtml).not.toContain("help-tip-trigger");
    expect(allHtml).not.toContain("style=");

    // Sub-filter isolation: claims only
    const claimsOnlyHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          initialMode: "evidence",
          initialEvidenceFilter: "claims",
        })}
      />,
    );
    expect(claimsOnlyHtml).toContain('data-testid="playbook-claims-section"');
    expect(claimsOnlyHtml).not.toContain('data-testid="playbook-guides-section"');
    expect(claimsOnlyHtml).not.toContain('data-testid="playbook-summaries-grid"');

    // Sub-filter isolation: guides only
    const guidesOnlyHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          initialMode: "evidence",
          initialEvidenceFilter: "guides",
        })}
      />,
    );
    expect(guidesOnlyHtml).toContain('data-testid="playbook-guides-section"');
    expect(guidesOnlyHtml).not.toContain('data-testid="playbook-claims-section"');
    expect(guidesOnlyHtml).not.toContain('data-testid="playbook-summaries-grid"');

    // Sub-filter isolation: summaries only
    const summariesOnlyHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          initialMode: "evidence",
          initialEvidenceFilter: "summaries",
        })}
      />,
    );
    expect(summariesOnlyHtml).toContain('data-testid="playbook-summaries-grid"');
    expect(summariesOnlyHtml).not.toContain(
      'data-testid="playbook-claims-section"',
    );
    expect(summariesOnlyHtml).not.toContain(
      'data-testid="playbook-guides-section"',
    );
  });

  it("renders empty project state cleanly and keeps Tab 2 (AI 추천) reachable with or without a project", () => {
    const emptyHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          project: null,
          activeVersion: null,
          playbook: null,
        })}
      />,
    );

    expect(emptyHtml).toContain('data-testid="playbook-empty-state"');
    expect(emptyHtml).toContain('data-testid="playbook-mode-tabs"');
    expect(emptyHtml).toContain("+ 새 프로젝트 만들기");
    expect(emptyHtml).toContain("샘플 스킬로 바로 체험하기");
    expect(emptyHtml).toContain("AI 추천 패턴 보기");
    expect(emptyHtml).not.toContain("help-tip-trigger");
    expect(emptyHtml).not.toContain("style=");

    const recsHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          project: null,
          activeVersion: null,
          playbook: null,
          initialMode: "recommendations",
        })}
      />,
    );
    expect(recsHtml).toContain('data-testid="playbook-view"');
    expect(recsHtml).toContain('data-testid="recommendations-panel"');
    expect(recsHtml).not.toContain("style=");
  });

  it("filters notes deterministically by category and search query and maps semantic badge tones", () => {
    expect(categoryToBadgeTone("insight")).toBe("info");
    expect(categoryToBadgeTone("pitfall")).toBe("fail");
    expect(categoryToBadgeTone("rule")).toBe("pass");
    expect(categoryToBadgeTone("todo")).toBe("warn");

    expect(claimStatusToBadgeTone("verified")).toBe("pass");
    expect(claimStatusToBadgeTone("refuted")).toBe("fail");
    expect(claimStatusToBadgeTone("hypothesis")).toBe("warn");

    expect(guideLayerToBadgeTone("model")).toBe("pass");
    expect(guideLayerToBadgeTone("vendor")).toBe("warn");
    expect(guideLayerToBadgeTone("common")).toBe("info");
    expect(guideLayerToBadgeTone("custom")).toBe("neutral");

    expect(parseNoteTags(" json, schema , json , ")).toEqual(["json", "schema"]);
    expect(formatConciseTimestamp("2026-12-30T04:15:00Z")).toBe(
      "2026.12.30 04:15",
    );

    const rulesOnly = filterPlaybookNotes(SAMPLE_PLAYBOOK.notes, "rule", "");
    expect(rulesOnly).toHaveLength(1);
    expect(rulesOnly[0]?.id).toBe("01JF9Z0010NOTE000000000001");

    const byTag = filterPlaybookNotes(
      SAMPLE_PLAYBOOK.notes,
      "all",
      "token-economy",
    );
    expect(byTag).toHaveLength(1);
    expect(byTag[0]?.category).toBe("pitfall");

    const filteredHtml = renderToStaticMarkup(
      <PlaybookView
        {...createProps({
          initialFilterCategory: "rule",
          initialSearchQuery: "nonexistent-needle",
        })}
      />,
    );
    expect(filteredHtml).toContain('data-testid="playbook-reset-filter-btn"');
    expect(filteredHtml).toContain(
      "선택한 필터 또는 검색어와 일치하는 노트가 없습니다.",
    );
    expect(filteredHtml).not.toContain("help-tip-trigger");
    expect(filteredHtml).not.toContain("style=");
  });

  it("enforces N-10 strict CSP and zero standalone HelpTip imports in PlaybookView.tsx source", () => {
    const here = dirname(fileURLToPath(import.meta.url));
    const source = readFileSync(resolve(here, "PlaybookView.tsx"), "utf8");

    expect(source).not.toMatch(/\bstyle\s*=/);
    expect(source).not.toContain("HelpTip");
    expect(source).not.toContain("help-tip-trigger");
  });
});
