import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
} from "../api/schemas";
import {
  DEMO_CASES,
  DEMO_EXPERIMENTS,
  DEMO_SCENARIOS,
  DEMO_VERSIONS,
} from "../state/demoFixtures";
import type { NavDestination } from "../state/workspaceReducer";
import {
  getExplorerConfig,
  HISTORY_PREVIEW_LIMIT,
  resolveExperimentVerdictTone,
  resolveHistoryBadgeTone,
  SecondaryExplorer,
  type SecondaryExplorerProps,
} from "./SecondaryExplorer";

const TWO_EXPERIMENTS: ExperimentSummaryDTO[] = [
  ...DEMO_EXPERIMENTS,
  {
    ...DEMO_EXPERIMENTS[0],
    id: "01JF9Z0004EXP0000000000002",
    name: "v1 vs v2 missing-column fail-fast check",
  },
];

const TWENTY_HISTORY_ITEMS: HistorySearchItemDTO[] = Array.from(
  { length: 20 },
  (_, index) => ({
    changeUnitSeq: index + 1,
    file: "SKILL.md",
    kind: index % 2 === 0 ? "modify" : "add",
    scope: index % 2 === 0 ? "word" : "sentence",
    aText: index % 2 === 0 ? `before-entry-${index + 1}` : null,
    bText: `history-entry-marker-${String(index + 1).padStart(2, "0")}`,
    experimentId: "01JF9Z0004EXP0000000000001",
    verdict: "B wins",
    model: "claude-sonnet-4-6",
    createdAt: "2026-12-22T14:00:35Z",
  }),
);

function buildProps(
  activeNav: NavDestination,
  overrides: Partial<SecondaryExplorerProps> = {},
): SecondaryExplorerProps {
  return {
    activeNav,
    hasActiveProject: true,
    loading: false,
    versions: DEMO_VERSIONS,
    activeVersionId: DEMO_VERSIONS[1].id,
    compareVersionId: DEMO_VERSIONS[0].id,
    activeFilePath: "SKILL.md",
    cases: DEMO_CASES,
    scenarios: DEMO_SCENARIOS,
    experiments: TWO_EXPERIMENTS,
    activeExperimentId: TWO_EXPERIMENTS[0].id,
    historyItems: TWENTY_HISTORY_ITEMS,
    historySearching: false,
    onClose: vi.fn(),
    onOpenImportVersion: vi.fn(),
    onSelectVersion: vi.fn(),
    onSelectCompareVersion: vi.fn(),
    onSelectFile: vi.fn(),
    onSelectCase: vi.fn(),
    onSelectScenario: vi.fn(),
    onSelectExperiment: vi.fn(),
    onOpenHistoryHit: vi.fn(),
    onSearchHistory: vi.fn(),
    ...overrides,
  };
}

function renderExplorer(
  activeNav: NavDestination,
  overrides: Partial<SecondaryExplorerProps> = {},
): string {
  return renderToStaticMarkup(
    React.createElement(SecondaryExplorer, buildProps(activeNav, overrides)),
  );
}

describe("getExplorerConfig (CS-UNIT-05)", () => {
  it("resolves exact contextual tab matrix for editor, playground, timeline, playbook", () => {
    expect(HISTORY_PREVIEW_LIMIT).toBe(6);

    expect(getExplorerConfig("editor")).toEqual({
      title: "Editor · 파일 및 버전",
      footerHint: "편집 및 버전 관리 항목만 표시됩니다",
      showFiles: true,
      showVersionLineage: true,
      showVersionImport: true,
      showCompareBase: false,
      showCompareBaseCompact: false,
      showCasesScenarios: false,
      showExperiments: false,
      showChangeHistory: false,
    });

    expect(getExplorerConfig("playground")).toEqual({
      title: "A/B Lab · 테스트 & 실험",
      showFiles: false,
      showVersionLineage: true,
      showVersionImport: false,
      showCompareBase: true,
      showCompareBaseCompact: false,
      showCasesScenarios: true,
      showExperiments: true,
      showChangeHistory: false,
    });

    expect(getExplorerConfig("timeline")).toEqual({
      title: "Timeline · 실험 & 변경 이력",
      showFiles: false,
      showVersionLineage: false,
      showVersionImport: false,
      showCompareBase: false,
      showCompareBaseCompact: true,
      showCasesScenarios: false,
      showExperiments: true,
      showChangeHistory: true,
    });

    expect(getExplorerConfig("playbook")).toEqual({
      title: "Playbook · 근거 실험 & 이력",
      footerHint: "Playbook 근거 빠른 탐색",
      showFiles: false,
      showVersionLineage: false,
      showVersionImport: false,
      showCompareBase: false,
      showCompareBaseCompact: false,
      showCasesScenarios: false,
      showExperiments: true,
      showChangeHistory: true,
    });
  });

  it("returns all-false fallback config for utility navs", () => {
    const utilityNavs: NavDestination[] = [
      "plugins",
      "plugin_panel",
      "publish",
      "tutorials",
      "settings",
    ];
    for (const nav of utilityNavs) {
      expect(getExplorerConfig(nav)).toEqual({
        title: "",
        showFiles: false,
        showVersionLineage: false,
        showVersionImport: false,
        showCompareBase: false,
        showCompareBaseCompact: false,
        showCasesScenarios: false,
        showExperiments: false,
        showChangeHistory: false,
      });
    }
  });
});

describe("SecondaryExplorer SSR contextual rendering (CS-UNIT-05)", () => {
  it("editor tab renders ONLY Files + Version Lineage (+ Import) + footer hint", () => {
    const html = renderExplorer("editor");

    expect(html).toContain('data-testid="secondary-explorer"');
    expect(html).toContain('data-explorer-nav="editor"');
    expect(html).toContain('data-testid="explorer-context-title"');
    expect(html).toContain("Editor · 파일 및 버전");
    expect(html).toContain('data-testid="explorer-close-btn"');
    expect(html).toContain('data-testid="explorer-section-files"');
    expect(html).toContain('data-testid="explorer-section-lineage"');
    expect(html).toContain("+ Import");
    expect(html).toContain('data-testid="explorer-footer-hint"');
    expect(html).toContain("편집 및 버전 관리 항목만 표시됩니다");

    expect(html).not.toContain("Compare Base");
    expect(html).not.toContain('data-testid="explorer-section-compare-compact"');
    expect(html).not.toContain('data-testid="explorer-section-cases"');
    expect(html).not.toContain('data-testid="explorer-section-experiments"');
    expect(html).not.toContain('data-testid="explorer-section-history"');
    expect(html).not.toContain('style="');
  });

  it("playground tab renders Version Lineage (with Compare Base, no + Import) + Cases & Scenarios + Experiments", () => {
    const html = renderExplorer("playground");

    expect(html).toContain('data-explorer-nav="playground"');
    expect(html).toContain("A/B Lab · 테스트 &amp; 실험");
    expect(html).toContain('data-testid="explorer-section-lineage"');
    expect(html).toContain("Compare Base (v1)");
    expect(html).toContain('data-testid="explorer-section-cases"');
    expect(html).toContain('data-testid="explorer-section-experiments"');

    expect(html).not.toContain('data-testid="explorer-section-files"');
    expect(html).not.toContain("+ Import");
    expect(html).not.toContain('data-testid="explorer-section-compare-compact"');
    expect(html).not.toContain('data-testid="explorer-section-history"');
    expect(html).not.toContain('data-testid="explorer-footer-hint"');
    expect(html).not.toContain('style="');
  });

  it("timeline tab renders compact Compare Base + Experiments + bounded 6-row Change History with 더 보기 (14건)", () => {
    const html = renderExplorer("timeline");

    expect(html).toContain('data-explorer-nav="timeline"');
    expect(html).toContain("Timeline · 실험 &amp; 변경 이력");
    expect(html).toContain('data-testid="explorer-section-compare-compact"');
    expect(html).toContain("COMPARE BASE (v1 → v2)");
    expect(html).toContain("v2 strict-stdlib");
    expect(html).toContain('data-testid="explorer-section-experiments"');
    expect(html).toContain('data-testid="explorer-section-history"');
    expect(html).toContain('data-testid="explorer-history-toggle"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('data-testid="explorer-history-more-btn"');
    expect(html).toContain("더 보기 (14건)");

    const historyRowMatches = html.match(/data-testid="explorer-history-row"/g) ?? [];
    expect(historyRowMatches).toHaveLength(HISTORY_PREVIEW_LIMIT);
    expect(html).toContain("history-entry-marker-01");
    expect(html).toContain("history-entry-marker-06");
    expect(html).not.toContain("history-entry-marker-07");
    expect(html).not.toContain("history-entry-marker-20");

    expect(html).not.toContain('data-testid="explorer-section-files"');
    expect(html).not.toContain('data-testid="explorer-section-cases"');
    expect(html).not.toContain('data-testid="explorer-section-lineage"');
    expect(html).not.toContain('data-testid="explorer-footer-hint"');
    expect(html).not.toContain('style="');
  });

  it("playbook tab renders ONLY Experiments + Change History + Playbook footer hint", () => {
    const html = renderExplorer("playbook");

    expect(html).toContain('data-explorer-nav="playbook"');
    expect(html).toContain("Playbook · 근거 실험 &amp; 이력");
    expect(html).toContain('data-testid="explorer-section-experiments"');
    expect(html).toContain('data-testid="explorer-section-history"');
    expect(html).toContain('data-testid="explorer-footer-hint"');
    expect(html).toContain("Playbook 근거 빠른 탐색");

    const historyRowMatches = html.match(/data-testid="explorer-history-row"/g) ?? [];
    expect(historyRowMatches).toHaveLength(HISTORY_PREVIEW_LIMIT);

    expect(html).not.toContain('data-testid="explorer-section-files"');
    expect(html).not.toContain('data-testid="explorer-section-lineage"');
    expect(html).not.toContain('data-testid="explorer-section-compare-compact"');
    expect(html).not.toContain('data-testid="explorer-section-cases"');
    expect(html).not.toContain('style="');
  });

  it("handles edge cases: single version on timeline, <=6 history items, omitted onClose", () => {
    const html = renderExplorer("timeline", {
      versions: [DEMO_VERSIONS[0]],
      historyItems: TWENTY_HISTORY_ITEMS.slice(0, 4),
      onClose: undefined,
    });

    expect(html).toContain("비교할 버전이 2개 이상 필요합니다.");
    expect(html).not.toContain('data-testid="explorer-history-more-btn"');
    expect(html).not.toContain('data-testid="explorer-close-btn"');
    expect(html).not.toContain('style="');
  });

  it("contains zero inline style= attributes across all 4 contextual tabs (N-10 CSP)", () => {
    const tabs: NavDestination[] = [
      "editor",
      "playground",
      "timeline",
      "playbook",
    ];
    for (const tab of tabs) {
      const html = renderExplorer(tab);
      expect(html).not.toContain('style="');
    }
  });
});

describe("Atomic SecondaryExplorer Stage 1 polish (P0-UNIT-03)", () => {
  it("renders file icon card and 2-line hierarchical Version Lineage cards with accentBar in editor & playground", () => {
    const editorHtml = renderExplorer("editor");

    expect(editorHtml).toContain('viewBox="0 0 16 16"');
    expect(editorHtml).toContain("SKILL.md");
    expect(editorHtml).toContain("has-accent-bar");
    expect(editorHtml).toContain("is-multiline");
    expect(editorHtml).toContain("v1 baseline");
    expect(editorHtml).toContain("v1 · import");
    expect(editorHtml).toContain("↳ v2 strict-stdlib");
    expect(editorHtml).toContain("v2 · fix");
    expect(editorHtml).toContain('aria-current="true"');

    const playgroundHtml = renderExplorer("playground");
    expect(playgroundHtml).toContain("has-accent-bar");
    expect(playgroundHtml).toContain("is-multiline");
    expect(playgroundHtml).toContain('data-tone="info"');
    expect(playgroundHtml).toContain("v2·fix");
    expect(playgroundHtml).toContain(">case<");
    expect(playgroundHtml).toContain(">2T<");
  });

  it("renders 2-row non-truncated ExplorerCompareCompact on timeline (no single-row squeeze)", () => {
    const timelineHtml = renderExplorer("timeline");

    expect(timelineHtml).toContain('class="explorer-compare-stack"');
    expect(timelineHtml).toContain(
      'class="select-control select-compact mono explorer-compare-select"',
    );
    expect(timelineHtml).toContain('aria-label="Compare baseline version"');
    expect(timelineHtml).toContain("v1 baseline (a11111)");
    expect(timelineHtml).toContain('class="explorer-compare-target-row"');
    expect(timelineHtml).toContain(
      'class="explorer-compare-target mono" title="v2 strict-stdlib"',
    );
    expect(timelineHtml).not.toContain('class="explorer-compare-compact"');
  });

  it("collapses 상세 필터 by default and progressively discloses model filter & Include tutorials with zero feature loss", () => {
    const collapsedHtml = renderExplorer("timeline");

    expect(collapsedHtml).toContain(
      'data-testid="explorer-history-adv-filter-toggle"',
    );
    expect(collapsedHtml).toContain("상세 필터");
    expect(collapsedHtml).toContain('aria-expanded="false"');
    expect(collapsedHtml).not.toContain('data-testid="explorer-history-adv-box"');
    expect(collapsedHtml).not.toContain('aria-label="Filter by model"');
    expect(collapsedHtml).not.toContain("Include tutorials");
    expect(collapsedHtml).not.toContain(
      'data-testid="explorer-history-adv-active-dot"',
    );

    const activeCollapsedHtml = renderExplorer("timeline", {
      initialHistoryModelFilter: "claude-sonnet-4-6",
    });
    expect(activeCollapsedHtml).toContain(
      'data-testid="explorer-history-adv-active-dot"',
    );

    const expandedHtml = renderExplorer("timeline", {
      defaultAdvFiltersOpen: true,
    });
    expect(expandedHtml).toContain('data-testid="explorer-history-adv-box"');
    expect(expandedHtml).toContain('aria-label="Filter by model"');
    expect(expandedHtml).toContain("Include tutorials");
    expect(expandedHtml).not.toContain('style="');
  });

  it("maps semantic StatusBadge tones for experiment verdicts and history change kinds", () => {
    expect(resolveExperimentVerdictTone("B wins")).toBe("pass");
    expect(resolveExperimentVerdictTone("A wins")).toBe("pass");
    expect(resolveExperimentVerdictTone("passed")).toBe("pass");
    expect(resolveExperimentVerdictTone("completed")).toBe("pass");
    expect(resolveExperimentVerdictTone("Tie")).toBe("neutral");
    expect(resolveExperimentVerdictTone("draft")).toBe("warn");
    expect(resolveExperimentVerdictTone("running")).toBe("warn");
    expect(resolveExperimentVerdictTone("paused")).toBe("warn");
    expect(resolveExperimentVerdictTone("failed")).toBe("fail");
    expect(resolveExperimentVerdictTone("loss")).toBe("fail");
    expect(resolveExperimentVerdictTone("error")).toBe("fail");

    expect(resolveHistoryBadgeTone("add")).toBe("pass");
    expect(resolveHistoryBadgeTone("modify")).toBe("info");
    expect(resolveHistoryBadgeTone("remove")).toBe("fail");
    expect(resolveHistoryBadgeTone("reorder")).toBe("warn");
    expect(resolveHistoryBadgeTone("format")).toBe("neutral");
    expect(resolveHistoryBadgeTone("Tie")).toBe("neutral");

    const richExperiments: ExperimentSummaryDTO[] = [
      DEMO_EXPERIMENTS[0], // "B wins" -> pass
      {
        ...DEMO_EXPERIMENTS[0],
        id: "01JF9Z0004EXP0000000000010",
        name: "draft-exp",
        status: "running",
        verdicts: [],
      },
      {
        ...DEMO_EXPERIMENTS[0],
        id: "01JF9Z0004EXP0000000000011",
        name: "tie-exp",
        verdicts: [{ ...DEMO_EXPERIMENTS[0].verdicts[0], result: "Tie" }],
      },
      {
        ...DEMO_EXPERIMENTS[0],
        id: "01JF9Z0004EXP0000000000012",
        name: "cancelled-exp",
        status: "cancelled",
        verdicts: [],
      },
    ];

    const mixedHistory: HistorySearchItemDTO[] = [
      { ...TWENTY_HISTORY_ITEMS[0], kind: "modify", bText: "mod-item" },
      { ...TWENTY_HISTORY_ITEMS[1], kind: "add", bText: "add-item" },
      { ...TWENTY_HISTORY_ITEMS[2], kind: "remove", bText: "rem-item" },
      { ...TWENTY_HISTORY_ITEMS[3], kind: "reorder", bText: "reo-item" },
      { ...TWENTY_HISTORY_ITEMS[4], kind: "format", bText: "fmt-item" },
    ];

    const html = renderExplorer("timeline", {
      experiments: richExperiments,
      historyItems: mixedHistory,
    });

    expect(html).toContain('data-tone="pass"');
    expect(html).toContain('data-tone="info"');
    expect(html).toContain('data-tone="warn"');
    expect(html).toContain('data-tone="fail"');
    expect(html).toContain('data-tone="neutral"');
    expect(html).toContain(">modify<");
    expect(html).toContain(">add<");
    expect(html).toContain(">remove<");
    expect(html).toContain(">reorder<");
    expect(html).toContain(">format<");
    expect(html).not.toContain('style="');
  });
});
