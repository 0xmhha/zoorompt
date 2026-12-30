import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  ChangeUnitDTO,
  DivergenceReportDTO,
  ExperimentDetailDTO,
  RunDetailDTO,
  RunTimelineDTO,
  SyncedDiffBundleDTO,
} from "../api/schemas";
import { DEMO_EXPERIMENTS, DEMO_SYNCED_DIFF } from "../state/demoFixtures";
import {
  filterChangeUnits,
  SyncedDiffTimelineView,
  type SyncedDiffTimelineViewProps,
} from "./SyncedDiffTimelineView";

const SAMPLE_UNITS: ChangeUnitDTO[] = [
  {
    seq: 1,
    file: "SKILL.md",
    kind: "modify",
    scope: "word",
    aRange: "L3:C1-L3:C15",
    bRange: "L3:C1-L3:C15",
    aText: "version: 1.0.0",
    bText: "version: 1.1.0",
    aTextHash:
      "1111111111111111111111111111111111111111111111111111111111111111",
    bTextHash:
      "2222222222222222222222222222222222222222222222222222222222222222",
  },
  {
    seq: 2,
    file: "SKILL.md",
    kind: "reorder",
    scope: "structure",
    aRange: "L10:C1-L11:C22",
    bRange: "L6:C1-L7:C24",
    aText: "## Output Format",
    bText: "## Output Format",
    aTextHash:
      "3333333333333333333333333333333333333333333333333333333333333333",
    bTextHash:
      "3333333333333333333333333333333333333333333333333333333333333333",
  },
  {
    seq: 3,
    file: "SKILL.md",
    kind: "add",
    scope: "sentence",
    aRange: "",
    bRange: "L11:C1-L11:C90",
    aText: null,
    bText: "Fail immediately if required CSV columns are missing.",
    aTextHash: "",
    bTextHash:
      "4444444444444444444444444444444444444444444444444444444444444444",
  },
  {
    seq: 4,
    file: "SKILL.md",
    kind: "remove",
    scope: "structure",
    aRange: "L14:C1-L16:C10",
    bRange: "",
    aText: "## Deprecated Notes",
    bText: null,
    aTextHash:
      "5555555555555555555555555555555555555555555555555555555555555555",
    bTextHash: "",
  },
  {
    seq: 5,
    file: "SKILL.md",
    kind: "format",
    scope: "word",
    aRange: "L7:C1-L7:C20",
    bRange: "L7:C1-L7:C22",
    aText: "Keep response concise.",
    bText: "  Keep response concise.",
    aTextHash:
      "6666666666666666666666666666666666666666666666666666666666666666",
    bTextHash:
      "7777777777777777777777777777777777777777777777777777777777777777",
  },
];

const SAMPLE_RUN_DETAIL: RunDetailDTO = {
  id: "01JF9Z0005RUN0000000000001",
  runKind: "experiment",
  experimentId: "01JF9Z0004EXP0000000000001",
  projectId: "01JF9Z0003PRJ0000000000001",
  versionId: "b222222222222222222222222222222222222222222222222222222222222222",
  environmentId:
    "e111111111111111111111111111111111111111111111111111111111111111",
  caseId: "c333333333333333333333333333333333333333333333333333333333333333",
  scenarioId: null,
  arm: "B",
  repeat: 1,
  slot: 0,
  order: 1,
  status: "passed",
  envFailureReason: "",
  contextCaptureStatus: "full",
  systemPromptHash:
    "8888888888888888888888888888888888888888888888888888888888888888",
  toolsHash:
    "9999999999999999999999999999999999999999999999999999999999999999",
  answeredModels: ["claude-sonnet-4-6"],
  costUsd: 0.0072,
  costSource: "reported",
  tokensIn: 1240,
  tokensOut: 410,
  durationMs: 1850,
  startedAt: "2026-12-22T14:00:10Z",
  graderResults: [
    {
      graderId: "stdlib-svg-grader",
      result: "pass",
      reason: "Inline SVG generated with zero external imports.",
    },
  ],
  behaviourEvents: [
    {
      seq: 1,
      kind: "file_write",
      subject: "report.html",
      detailHash: "",
      isError: false,
    },
  ],
  artifacts: [],
};

const SAMPLE_EXPERIMENT_DETAIL: ExperimentDetailDTO = {
  experiment: DEMO_EXPERIMENTS[0],
  effectiveClass: "shareable",
  envFailures: 0,
  cases: [],
  events: [],
  runs: [
    {
      id: SAMPLE_RUN_DETAIL.id,
      runKind: SAMPLE_RUN_DETAIL.runKind,
      experimentId: SAMPLE_RUN_DETAIL.experimentId,
      projectId: SAMPLE_RUN_DETAIL.projectId,
      versionId: SAMPLE_RUN_DETAIL.versionId,
      environmentId: SAMPLE_RUN_DETAIL.environmentId,
      caseId: SAMPLE_RUN_DETAIL.caseId,
      scenarioId: SAMPLE_RUN_DETAIL.scenarioId,
      arm: SAMPLE_RUN_DETAIL.arm,
      repeat: SAMPLE_RUN_DETAIL.repeat,
      slot: SAMPLE_RUN_DETAIL.slot,
      order: SAMPLE_RUN_DETAIL.order,
      status: SAMPLE_RUN_DETAIL.status,
      envFailureReason: SAMPLE_RUN_DETAIL.envFailureReason,
      contextCaptureStatus: SAMPLE_RUN_DETAIL.contextCaptureStatus,
      systemPromptHash: SAMPLE_RUN_DETAIL.systemPromptHash,
      toolsHash: SAMPLE_RUN_DETAIL.toolsHash,
      answeredModels: SAMPLE_RUN_DETAIL.answeredModels,
      costUsd: SAMPLE_RUN_DETAIL.costUsd,
      costSource: SAMPLE_RUN_DETAIL.costSource,
      tokensIn: SAMPLE_RUN_DETAIL.tokensIn,
      tokensOut: SAMPLE_RUN_DETAIL.tokensOut,
      durationMs: SAMPLE_RUN_DETAIL.durationMs,
      startedAt: SAMPLE_RUN_DETAIL.startedAt,
    },
  ],
  verdicts: DEMO_EXPERIMENTS[0].verdicts,
  confoundWarnings: [],
};

const SAMPLE_DIVERGENCE: DivergenceReportDTO = {
  armARunId: "01JF9Z0005RUN0000000000000",
  armBRunId: "01JF9Z0005RUN0000000000001",
  hasDivergence: true,
  firstDivergenceTurn: 1,
  firstDivergenceStep: 2,
  armAAction: "pip install matplotlib",
  armBAction: "python3 -c inline svg",
  linkedChangeUnitSeqs: [3],
  alignedSteps: [
    {
      index: 0,
      turnSeq: 1,
      armA: {
        stepSeq: 1,
        turnSeq: 1,
        kind: "context_loaded",
        title: "Load SKILL.md",
        summary: "Skill context loaded",
        detailBlob: "",
        promptRef: "SKILL.md#L1",
        durationMs: 25,
        tokens: 320,
        isError: false,
      },
      armB: {
        stepSeq: 1,
        turnSeq: 1,
        kind: "context_loaded",
        title: "Load SKILL.md",
        summary: "Skill context loaded",
        detailBlob: "",
        promptRef: "SKILL.md#L1",
        durationMs: 24,
        tokens: 336,
        isError: false,
      },
      matches: true,
      isDivergence: false,
    },
    {
      index: 1,
      turnSeq: 1,
      armA: {
        stepSeq: 2,
        turnSeq: 1,
        kind: "tool_action",
        title: "bash: pip install matplotlib",
        summary: "Attempted external package install",
        detailBlob: "",
        promptRef: "SKILL.md#L7",
        durationMs: 910,
        tokens: 210,
        isError: true,
      },
      armB: {
        stepSeq: 2,
        turnSeq: 1,
        kind: "tool_action",
        title: "bash: python3 stdlib svg",
        summary: "Generated report.html using Python stdlib",
        detailBlob: "",
        promptRef: "SKILL.md#L10",
        durationMs: 420,
        tokens: 195,
        isError: false,
      },
      matches: false,
      isDivergence: true,
    },
  ],
};

const SAMPLE_TIMELINE: RunTimelineDTO = {
  runId: SAMPLE_RUN_DETAIL.id,
  status: "passed",
  steps: [SAMPLE_DIVERGENCE.alignedSteps[0].armB!],
};

const SAMPLE_BUNDLE: SyncedDiffBundleDTO = {
  ...DEMO_SYNCED_DIFF,
  replyDiff: {
    aRunId: "01JF9Z0005RUN0000000000000",
    bRunId: "01JF9Z0005RUN0000000000001",
    aText: "Failed while installing matplotlib.",
    bText: "Wrote self-contained report.html with inline SVG.",
    hunks: [],
  },
  writtenFileDiffs: [
    {
      path: "report.html",
      status: "added",
      aBlobHash: "",
      bBlobHash:
        "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
      aContent: null,
      bContent: "<svg viewBox='0 0 100 40'><rect width='80' height='20'/></svg>",
      hunks: [],
    },
  ],
};

function createProps(
  overrides: Partial<SyncedDiffTimelineViewProps> = {},
): SyncedDiffTimelineViewProps {
  return {
    projectId: "01JF9Z0003PRJ0000000000001",
    activeVersionId: SAMPLE_BUNDLE.bVersionId,
    activeFilePath: "SKILL.md",
    projectDataClass: "shareable",
    effectiveDataClass: "shareable",
    activeExperimentId: "01JF9Z0004EXP0000000000001",
    experimentDetail: SAMPLE_EXPERIMENT_DETAIL,
    bundle: SAMPLE_BUNDLE,
    timeline: SAMPLE_TIMELINE,
    divergence: SAMPLE_DIVERGENCE,
    activeRunDetail: SAMPLE_RUN_DETAIL,
    activeRunId: SAMPLE_RUN_DETAIL.id,
    loading: false,
    error: null,
    selectedChangeUnitSeq: null,
    selectedStep: null,
    onSelectChangeUnit: vi.fn(),
    onSelectStep: vi.fn(),
    onSelectRun: vi.fn(),
    onOpenBlindVote: vi.fn(),
    onExportExperiment: vi.fn(async () => {}),
    onQuickOptimizeFromExperiment: vi.fn(),
    onSaveFindingToPlaybook: vi.fn(),
    onOpenPlaygroundCompare: vi.fn(),
    ...overrides,
  };
}

describe("filterChangeUnits (INF-10 noise filter modes)", () => {
  it("filters change units accurately across all 5 filter modes", () => {
    expect(filterChangeUnits(SAMPLE_UNITS, "all").map((u) => u.seq)).toEqual([
      1, 2, 3, 4, 5,
    ]);

    expect(
      filterChangeUnits(SAMPLE_UNITS, "substantive").map((u) => u.seq),
    ).toEqual([1, 3, 4]);

    expect(
      filterChangeUnits(SAMPLE_UNITS, "word_sentence").map((u) => u.seq),
    ).toEqual([1, 3]);

    expect(
      filterChangeUnits(SAMPLE_UNITS, "structure").map((u) => u.seq),
    ).toEqual([2, 4]);

    expect(
      filterChangeUnits(SAMPLE_UNITS, "hide_format").map((u) => u.seq),
    ).toEqual([1, 2, 3, 4]);
  });
});

describe("SyncedDiffTimelineView (S2-Timeline UX & N-10 Strict CSP)", () => {
  it("renders concise empty state with UnderlineTabs (timeline-tab-placement), primary CTAs, zero HelpTip clutter, and zero inline style=", () => {
    const html = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          bundle: null,
          activeExperimentId: null,
          experimentDetail: null,
        })}
      />,
    );

    expect(html).toContain('data-testid="synced-diff-empty"');
    expect(html).toContain('data-testid="timeline-primary-tabs"');
    expect(html).toContain('data-zone="timeline"');
    expect(html).toContain('role="tablist"');
    expect(html).toContain('data-accent="teal"');
    expect(html).toContain("Overview");
    expect(html).toContain('data-testid="timeline-tab-placement"');
    expect(html).toContain("Placement Debugger");
    expect(html).toContain("Diff &amp; Timeline");
    expect(html).toContain('data-testid="empty-open-playground-compare"');
    expect(html).toContain('data-testid="empty-open-placement-debugger"');

    // Verbose 3-card glossary and old title removed
    expect(html).not.toContain("glossary-grid");
    expect(html).not.toContain("Synced v1 ↔ v2 Diff");
    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toMatch(/\bstyle=/i);
  });

  it("renders loaded bundle with 4 primary UnderlineTabs, full-width MergeView (closed spine drawer by default), compact export select, zero help-tip-trigger, and zero inline style=", () => {
    const html = renderToStaticMarkup(
      <SyncedDiffTimelineView {...createProps()} />,
    );

    // Header & reduced visual noise
    expect(html).toContain('data-testid="synced-diff-timeline-view"');
    expect(html).toContain("Diff &amp; Timeline");
    expect(html).not.toContain("Synced v1 ↔ v2 Diff");
    expect(html).toContain('data-testid="timeline-version-pair-chip"');
    expect(html).toContain("a11111 → b22222");
    expect(html).toContain('data-testid="timeline-verdict-badge"');
    expect(html).toContain("B wins");

    // Primary actions & compact Export select
    expect(html).toContain('data-testid="timeline-quick-optimize-btn"');
    expect(html).toContain('data-testid="timeline-save-playbook-btn"');
    expect(html).toContain('data-testid="timeline-export-select"');
    expect(html).toContain('value="csv"');
    expect(html).toContain('value="json"');
    expect(html).toContain('value="html"');
    expect(html).toContain('data-testid="timeline-blind-vote-btn"');

    // 4 primary UnderlineTabs
    expect(html).toContain('data-testid="timeline-primary-tabs"');
    expect(html).toContain('data-zone="timeline"');
    expect(html).toContain('data-accent="teal"');
    expect(html).toContain("Synced Diff");
    expect(html).toContain("Execution Timeline");
    expect(html).toContain("Verdicts &amp; Runs");
    expect(html).toContain('data-testid="timeline-tab-placement"');

    // Synced Diff workspace: MergeView full width by default (spine drawer closed)
    expect(html).toContain('data-testid="timeline-toggle-spine-btn"');
    expect(html).toContain('aria-expanded="false"');
    expect(html).toContain('data-spine-open="false"');
    expect(html).toContain('data-testid="cm6-merge-view"');
    expect(html).not.toContain('data-testid="timeline-spine-drawer"');

    // Zero standalone HelpTip ? triggers & zero inline style=
    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toMatch(/\bstyle=/i);
  });

  it("auto-opens Change-Unit Spine drawer (.timeline-spine-drawer) when a change unit is selected and respects local-only HTML export gate", () => {
    const html = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          selectedChangeUnitSeq: 3,
          projectDataClass: "local-only",
          effectiveDataClass: "local-only",
        })}
      />,
    );

    expect(html).toContain('data-testid="timeline-toggle-spine-btn"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('data-spine-open="true"');
    expect(html).toContain('class="timeline-spine-drawer"');
    expect(html).toContain('data-testid="timeline-spine-drawer"');
    expect(html).toContain('data-testid="timeline-spine-unit-3"');
    expect(html).toMatch(/<option value="html" disabled=""/);
    expect(html).not.toContain("help-tip-trigger");
    expect(html).not.toMatch(/\bstyle=/i);
  });

  it("preserves Execution Timeline, Verdicts & Runs (Verdicts, Runs, Output SandboxedArtifactFrame, Context), and Placement Debugger tabs with zero feature loss and zero inline style=", () => {
    const timelineHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({ initialPrimaryTab: "timeline" })}
      />,
    );
    expect(timelineHtml).toContain('data-testid="dual-lane-timeline"');
    expect(timelineHtml).toContain('data-testid="timeline-jump-causal-unit-btn"');
    expect(timelineHtml).toContain("Jump to Matched Change Unit (#3)");
    expect(timelineHtml).not.toContain("help-tip-trigger");
    expect(timelineHtml).not.toMatch(/\bstyle=/i);

    const verdictsHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          initialPrimaryTab: "inspect",
          initialInspectSection: "verdicts",
        })}
      />,
    );
    expect(verdictsHtml).toContain('data-testid="timeline-inspect-subtabs"');
    expect(verdictsHtml).toContain("Case × Grader Verdict Matrix (Fisher Exact)");
    expect(verdictsHtml).toContain("stdlib-svg-grader");
    expect(verdictsHtml).not.toContain("help-tip-trigger");
    expect(verdictsHtml).not.toMatch(/\bstyle=/i);

    const runsHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          initialPrimaryTab: "inspect",
          initialInspectSection: "runs",
        })}
      />,
    );
    expect(runsHtml).toContain("Experiment Runs (1)");
    expect(runsHtml).toContain("Run Grader Results &amp; Behaviour Events");
    expect(runsHtml).toContain("file_write: report.html");
    expect(runsHtml).not.toContain("help-tip-trigger");
    expect(runsHtml).not.toMatch(/\bstyle=/i);

    const outputHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          initialPrimaryTab: "inspect",
          initialInspectSection: "output",
        })}
      />,
    );
    expect(outputHtml).toContain("Arm A Reply");
    expect(outputHtml).toContain("Arm B Reply");
    expect(outputHtml).toContain('data-testid="sandboxed-artifact-frame"');
    expect(outputHtml).not.toContain("help-tip-trigger");
    expect(outputHtml).not.toMatch(/\bstyle=/i);

    const contextHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          initialPrimaryTab: "inspect",
          initialInspectSection: "context",
        })}
      />,
    );
    expect(contextHtml).toContain("Per-Turn Outbound Context Deltas");
    expect(contextHtml).not.toContain("help-tip-trigger");
    expect(contextHtml).not.toMatch(/\bstyle=/i);

    const placementHtml = renderToStaticMarkup(
      <SyncedDiffTimelineView
        {...createProps({
          initialPrimaryTab: "placement",
        })}
      />,
    );
    expect(placementHtml).not.toMatch(/\bstyle=/i);
  });
});
