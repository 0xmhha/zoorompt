import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type {
  CaseDTO,
  PlaygroundRunResponseDTO,
  ScenarioDTO,
} from "../../api/schemas";
import {
  DEMO_EXPERIMENTS,
  DEMO_PROJECTS,
  DEMO_VERSIONS,
} from "../../state/demoFixtures";
import {
  EditorPlaygroundView,
  type EditorPlaygroundViewProps,
} from "../EditorPlaygroundView";
import {
  ABLabComparePane,
  type PlaygroundAdvancedDomain,
} from "../playground/ABLabComparePane";
import {
  ColabOutputStage,
  type ColabOutputSize,
  type ColabOutputStageProps,
  type ColabOutputTab,
  resolveRunStatusBadge,
} from "./ColabOutputStage";
import { EditorToolbar } from "./EditorToolbar";

const SAMPLE_CASES: CaseDTO[] = [
  {
    id: "c333333333333333333333333333333333333333333333333333333333333333",
    name: "revenue-csv-summary",
    message: "월별 매출 CSV를 요약하고 SVG 차트를 생성해줘.",
    scenarioId: null,
    createdAt: "2026-12-22T13:40:00Z",
  },
];

const SAMPLE_SCENARIOS: ScenarioDTO[] = [
  {
    id: "01JF9Z0003SCN0000000000001",
    name: "followup-missing-column",
    turns: [
      { role: "user", content: "누락 컬럼 CSV 입력을 검증해줘." },
      { role: "user", content: "오류 메시지를 JSON으로도 반환해줘." },
    ],
    createdAt: "2026-12-22T13:42:00Z",
  },
];

const SAMPLE_RUN: PlaygroundRunResponseDTO = {
  ok: true,
  runId: "01JF9Z0005RUN0000000000001",
  runKind: "exploratory",
  status: "passed",
  envFailureReason: "",
  finalReply: "표준 라이브러리만으로 SVG 매출 차트를 생성했습니다.",
  costUsd: 0.0142,
  tokensIn: 412,
  tokensOut: 198,
  durationMs: 1240,
  contextCaptureStatus: "full",
  steps: [
    {
      stepSeq: 1,
      turnSeq: 1,
      kind: "skill_invoked",
      title: "sample-chart-skill",
      summary: "Loaded SKILL.md directives",
      detailBlob: "",
      promptRef: "SKILL.md#L1-L12",
      durationMs: 45,
      tokens: 120,
      isError: false,
    },
    {
      stepSeq: 2,
      turnSeq: 1,
      kind: "final_answer",
      title: "Emit inline SVG report",
      summary: "Returned self-contained SVG summary",
      detailBlob: "",
      promptRef: "SKILL.md#L14-L18",
      durationMs: 1195,
      tokens: 292,
      isError: false,
    },
  ],
};

function buildColabProps(
  overrides: Partial<ColabOutputStageProps> = {},
): ColabOutputStageProps {
  return {
    selectedRunner: "claudecode",
    selectedModel: "claude-sonnet-4-6",
    selectedEffort: "high",
    dataClassLabel: "local-only",
    externalDisabled: false,
    hasUnsavedChanges: false,
    testInput: "샘플 CSV를 검증해줘",
    selectedScenarioId: "",
    runCostCap: "0.25",
    runBusy: false,
    runError: null,
    effectiveLastRun: SAMPLE_RUN,
    smartSuggestion: {
      label: "CSV 데이터 요약 & 차트 요청",
      message: "월별 매출 CSV를 분석해줘",
    },
    casesWithMessage: SAMPLE_CASES,
    scenarios: SAMPLE_SCENARIOS,
    conversationTurns: [{ role: "user", content: "샘플 CSV를 검증해줘" }],
    scenarioName: "multi-turn-scenario-1",
    scenarioSavedNotice: null,
    quickNoteCategory: "insight",
    quickNoteTitle: "",
    quickNoteBody: "",
    quickNoteBusy: false,
    quickNoteFeedback: null,
    onTestInputChange: vi.fn(),
    onSelectScenarioId: vi.fn(),
    onRunCostCapChange: vi.fn(),
    onRun: vi.fn(),
    onInspectRun: vi.fn(async () => {}),
    onOpenAgentCenter: vi.fn(),
    onOptimizeFromRun: vi.fn(),
    onJumpToABCompare: vi.fn(),
    onClearConversationTurns: vi.fn(),
    onScenarioNameChange: vi.fn(),
    onSaveMultiTurnScenario: vi.fn(),
    onQuickNoteCategoryChange: vi.fn(),
    onQuickNoteTitleChange: vi.fn(),
    onQuickNoteBodyChange: vi.fn(),
    onPrefillQuickNoteFromRun: vi.fn(),
    onSubmitQuickPlaybookNote: vi.fn(),
    ...overrides,
  };
}

function buildEditorPlaygroundProps(
  overrides: Partial<EditorPlaygroundViewProps> = {},
): EditorPlaygroundViewProps {
  return {
    mode: "editor",
    project: DEMO_PROJECTS[0],
    versions: DEMO_VERSIONS,
    activeVersion: DEMO_VERSIONS[1],
    activeFilePath: "SKILL.md",
    jumpTarget: null,
    diagnostics: [],
    cases: SAMPLE_CASES,
    scenarios: SAMPLE_SCENARIOS,
    experiments: DEMO_EXPERIMENTS,
    installedPlugins: [],
    selectedRunner: "claudecode",
    selectedModel: "claude-sonnet-4-6",
    selectedMode: "harness",
    selectedEffort: "high",
    offlineMode: false,
    latestPlaygroundRun: null,
    onModeChange: vi.fn(),
    onSelectFile: vi.fn(),
    onOpenCreateProject: vi.fn(),
    onOpenImportVersion: vi.fn(),
    onLoadSampleProject: vi.fn(async () => {}),
    onOpenAgentCenter: vi.fn(),
    onOpenTutorials: vi.fn(),
    onSaveChildVersion: vi.fn(async () => DEMO_VERSIONS[1]),
    onPromptChanged: vi.fn(),
    onInvokeEditorPlugin: vi.fn(async () => null),
    onCreateCase: vi.fn(async () => {}),
    onSaveScenario: vi.fn(async () => {}),
    onLaunchPlayground: vi.fn(async () => SAMPLE_RUN),
    onInspectRun: vi.fn(async () => {}),
    onEstimateExperiment: vi.fn(async () => null),
    onCreateExperiment: vi.fn(async () => {}),
    onStartExperiment: vi.fn(async () => {}),
    onResumeExperiment: vi.fn(async () => {}),
    onCancelExperiment: vi.fn(async () => {}),
    onOptimizeVersion: vi.fn(async () => null),
    onQuickCompare: vi.fn(async () => null),
    onNavigateToExperiment: vi.fn(),
    onQuickSavePlaybookNote: vi.fn(async () => {}),
    ...overrides,
  };
}

describe("ColabOutputStage (S2-Editor-Playground)", () => {
  it("defaults to compact when idle and auto-expands to expanded when a run result is present", () => {
    const idleHtml = renderToStaticMarkup(
      <ColabOutputStage {...buildColabProps({ effectiveLastRun: null })} />,
    );
    expect(idleHtml).toContain('data-testid="colab-output-stage"');
    expect(idleHtml).toContain('data-size="compact"');
    expect(idleHtml).toContain(">IDLE</span>");
    expect(idleHtml).not.toContain('style="');

    const activeHtml = renderToStaticMarkup(
      <ColabOutputStage {...buildColabProps({ effectiveLastRun: SAMPLE_RUN })} />,
    );
    expect(activeHtml).toContain('data-size="expanded"');
    expect(activeHtml).toContain(">PASS</span>");
    expect(activeHtml).not.toContain('style="');
  });

  it("renders compact, expanded, and fullscreen viewport modes via data-size with crisp size switcher buttons and zero inline style=", () => {
    const sizes: ColabOutputSize[] = ["compact", "expanded", "fullscreen"];

    for (const size of sizes) {
      const html = renderToStaticMarkup(
        <ColabOutputStage {...buildColabProps({ outputSize: size })} />,
      );

      expect(html).toContain(`data-size="${size}"`);
      expect(html).toContain('data-testid="colab-size-compact"');
      expect(html).toContain('data-testid="colab-size-expanded"');
      expect(html).toContain('data-testid="colab-size-fullscreen"');
      expect(html).toContain('data-testid="editor-run-console"');
      expect(html).toContain('data-testid="editor-run-result"');
      expect(html).toContain('data-testid="editor-test-input"');
      expect(html).toContain('data-testid="editor-run-btn"');
      expect(html).not.toContain('style="');
    }
  });

  it("renders Colab runtime pill (tokens, ms, $cost), grouped quick-input select, and UnderlineTabs across output/trace/followup", () => {
    const tabs: ColabOutputTab[] = ["output", "trace", "followup"];

    for (const tab of tabs) {
      const html = renderToStaticMarkup(
        <ColabOutputStage {...buildColabProps({ activeTab: tab })} />,
      );

      // Runtime pill metrics & actions
      expect(html).toContain("claudecode / claude-sonnet-4-6 · high");
      expect(html).toContain("412/198 tok");
      expect(html).toContain("1240ms");
      expect(html).toContain("$0.0142");
      expect(html).toContain('data-testid="colab-copy-btn"');
      expect(html).toContain('data-testid="colab-inspector-btn"');

      // Grouped Quick Input / Scenario <select>
      expect(html).toContain('label="추천 프롬프트"');
      expect(html).toContain('label="저장된 케이스"');
      expect(html).toContain('label="멀티턴 시나리오"');

      // UnderlineTabs
      expect(html).toContain('class="atom-underline-tabs"');
      expect(html).toContain("실행 결과");
      expect(html).toContain("스텝 트레이스 (2)");
      expect(html).toContain("멀티턴 &amp; 메모");

      if (tab === "output") {
        expect(html).toContain('class="code-block colab-reply-pre"');
        expect(html).toContain(SAMPLE_RUN.finalReply);
        expect(html).toContain("이 결과로 AI 개선");
        expect(html).toContain("A/B 비교");
        expect(html).toContain("플레이북 저장");
      }
      if (tab === "trace") {
        expect(html).toContain("#1 sample-chart-skill");
        expect(html).toContain("#2 Emit inline SVG report");
      }
      if (tab === "followup") {
        expect(html).toContain("멀티턴 시나리오로 저장");
        expect(html).toContain("플레이북 빠른 메모");
      }

      expect(html).not.toContain('style="');
    }
  });

  it("maps run statuses accurately via resolveRunStatusBadge", () => {
    expect(resolveRunStatusBadge("passed")).toEqual({
      label: "PASS",
      tone: "pass",
    });
    expect(resolveRunStatusBadge("env_failed")).toEqual({
      label: "ENV_FAIL",
      tone: "warn",
    });
    expect(resolveRunStatusBadge("failed")).toEqual({
      label: "FAIL",
      tone: "fail",
    });
    expect(resolveRunStatusBadge("cancelled")).toEqual({
      label: "CANCELLED",
      tone: "neutral",
    });
  });
});

describe("EditorToolbar & ABLabComparePane Atomic Views", () => {
  it("renders crisp 1-line EditorToolbar without v1->v2 clutter or inline style=", () => {
    const html = renderToStaticMarkup(
      <EditorToolbar
        projectName="sample-chart-skill"
        filePaths={["SKILL.md", "rules.md"]}
        currentFilePath="SKILL.md"
        activeVersionId={DEMO_VERSIONS[1].id}
        hasUnsavedChanges={true}
        diagnosticsCount={2}
        diagnosticsOpen={false}
        activeLinters={[]}
        optimizeOpen={false}
        versionsCount={2}
        versionLabel="v3-edit"
        saveBusy={false}
        onSelectFile={vi.fn()}
        onAddFile={vi.fn()}
        onToggleDiagnostics={vi.fn()}
        onInvokePlugin={vi.fn()}
        onToggleOptimize={vi.fn()}
        onJumpToABCompare={vi.fn()}
        onOpenImportVersion={vi.fn()}
        onVersionLabelChange={vi.fn()}
        onSaveVersion={vi.fn()}
      />,
    );

    expect(html).toContain('data-testid="editor-toolbar"');
    expect(html).toContain('data-testid="editor-file-select"');
    expect(html).toContain('data-testid="editor-add-file-toggle"');
    expect(html).toContain("미저장 수정됨");
    expect(html).toContain("진단 (2)");
    expect(html).toContain('data-testid="toggle-optimize-panel-btn"');
    expect(html).toContain(">AI 개선<");
    expect(html).toContain(">Save Version<");
    expect(html).not.toContain("v1 → v2");
    expect(html).not.toContain("v1→v2");
    expect(html).not.toContain('style="');
  });

  it("renders ABLabComparePane advanced tab showing only one active builder domain at a time with zero inline style=", () => {
    const domains: PlaygroundAdvancedDomain[] = [
      "case",
      "scenario",
      "eval-import",
      "formal-builder",
    ];

    for (const domain of domains) {
      const html = renderToStaticMarkup(
        <ABLabComparePane
          project={DEMO_PROJECTS[0]}
          versions={DEMO_VERSIONS}
          cases={SAMPLE_CASES}
          casesWithMessage={SAMPLE_CASES}
          scenarios={SAMPLE_SCENARIOS}
          experiments={DEMO_EXPERIMENTS}
          selectedRunner="claudecode"
          selectedModel="claude-sonnet-4-6"
          selectedMode="harness"
          selectedEffort="high"
          externalDisabled={false}
          initialPlaygroundTab="advanced"
          initialAdvancedDomain={domain}
          qcAVersionId={DEMO_VERSIONS[0].id}
          qcBVersionId={DEMO_VERSIONS[1].id}
          qcPrompt="테스트"
          qcCriteria="기준"
          qcRepeats={2}
          qcCostCap="1.00"
          qcBusy={false}
          qcError={null}
          qcLastResult={null}
          qcPower={{
            minPValue: 0.3333,
            poweredFor05: false,
            estimatedRuns: 4,
            estimatedCostUsd: 0.028,
          }}
          canStartQuickAB={true}
          onQcAVersionChange={vi.fn()}
          onQcBVersionChange={vi.fn()}
          onQcPromptChange={vi.fn()}
          onQcCriteriaChange={vi.fn()}
          onQcRepeatsChange={vi.fn()}
          onQcCostCapChange={vi.fn()}
          onLaunchQuickCompare={vi.fn()}
          resumeCapByExp={{}}
          onResumeCapChange={vi.fn()}
          onStartExperiment={vi.fn(async () => {})}
          onResumeExperiment={vi.fn(async () => {})}
          onCancelExperiment={vi.fn(async () => {})}
          onNavigateToExperiment={vi.fn()}
          onCreateCase={vi.fn(async () => {})}
          onSaveScenario={vi.fn(async () => {})}
          onReplayScenarioInEditor={vi.fn()}
          expName="Formal check"
          expAId={DEMO_VERSIONS[0].id}
          expBId={DEMO_VERSIONS[1].id}
          expRepeats={4}
          expCostCap="0.50"
          expCriteria="No regression"
          expError={null}
          expPower={{
            minPValue: 0.0286,
            poweredFor05: true,
            estimatedRuns: 8,
            estimatedCostUsd: 0.056,
          }}
          estimateResult={null}
          estimateBusy={false}
          onExpNameChange={vi.fn()}
          onExpAIdChange={vi.fn()}
          onExpBIdChange={vi.fn()}
          onExpRepeatsChange={vi.fn()}
          onExpCostCapChange={vi.fn()}
          onExpCriteriaChange={vi.fn()}
          onRunEstimate={vi.fn()}
          onCreateExperimentSubmit={vi.fn()}
          onBackToEditor={vi.fn()}
          onRequestNewVersionInEditor={vi.fn()}
        />,
      );

      expect(html).toContain('data-testid="playground-mode-tabs"');
      expect(html).toContain('data-testid="guided-advanced-disclosure"');
      expect(html).toContain(`data-testid="ab-panel-${domain}"`);

      for (const other of domains) {
        if (other !== domain) {
          expect(html).not.toContain(`data-testid="ab-panel-${other}"`);
        }
      }
      expect(html).not.toContain('style="');
    }
  });
});

describe("EditorPlaygroundView Decluttered Integration (S2-Editor-Playground)", () => {
  it("renders mode=editor with editor-studio-view, colab-output-stage, ZERO guided-workflow-strip, ZERO stepper numbers, and ZERO inline style=", () => {
    const html = renderToStaticMarkup(
      <EditorPlaygroundView
        {...buildEditorPlaygroundProps({
          mode: "editor",
          latestPlaygroundRun: SAMPLE_RUN,
        })}
      />,
    );

    expect(html).toContain('data-testid="editor-studio-view"');
    expect(html).toContain("editor-colab-workspace");
    expect(html).toContain('data-testid="cm6-editor"');
    expect(html).toContain('data-testid="colab-output-stage"');
    expect(html).toContain('data-size="expanded"');

    // Ruthless decluttering invariants
    expect(html).not.toContain("guided-workflow-strip");
    expect(html).not.toContain("① Editor 작성·실행");
    expect(html).not.toContain("①");
    expect(html).not.toContain("②");
    expect(html).not.toContain("③");
    expect(html).not.toContain("④");
    expect(html).not.toContain("일반 프롬프트는 그대로 작성하면");
    expect(html).not.toContain('style="');
  });

  it("renders mode=playground with playground-ab-lab, UnderlineTabs, ab-experiment-grid-v2, ZERO guided-workflow-strip, and ZERO inline style=", () => {
    const html = renderToStaticMarkup(
      <EditorPlaygroundView
        {...buildEditorPlaygroundProps({
          mode: "playground",
        })}
      />,
    );

    expect(html).toContain('data-testid="playground-ab-lab"');
    expect(html).toContain('data-testid="playground-mode-tabs"');
    expect(html).toContain('data-testid="playground-ab-runner"');
    expect(html).toContain('data-testid="playground-start-ab-btn"');
    expect(html).toContain('data-testid="playground-experiments-list"');
    expect(html).toContain("ab-experiment-grid-v2");

    // Ruthless decluttering invariants
    expect(html).not.toContain("guided-workflow-strip");
    expect(html).not.toContain("① Editor 작성·실행");
    expect(html).not.toContain("①");
    expect(html).not.toContain("②");
    expect(html).not.toContain("③");
    expect(html).not.toContain("④");
    expect(html).not.toContain('style="');
  });

  it("renders empty project state without 4-step workflow card or inline style=", () => {
    const html = renderToStaticMarkup(
      <EditorPlaygroundView
        {...buildEditorPlaygroundProps({
          project: null,
        })}
      />,
    );

    expect(html).toContain('data-testid="editor-empty-state"');
    expect(html).not.toContain("guided-workflow-strip");
    expect(html).not.toContain("① Editor 작성·실행");
    expect(html).not.toContain("①");
    expect(html).not.toContain('style="');
  });
});
