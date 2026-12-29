import React, { useEffect, useMemo, useRef, useState } from "react";
import { EditorState, type Extension, type Range } from "@codemirror/state";
import {
  Decoration,
  type DecorationSet,
  EditorView,
  ViewPlugin,
  type ViewUpdate,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
} from "@codemirror/view";
import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { markdown } from "@codemirror/lang-markdown";
import {
  defaultHighlightStyle,
  syntaxHighlighting,
} from "@codemirror/language";
import type { GraderSpecInput } from "../api/client";
import type {
  CandidateFixDTO,
  CaseDTO,
  DiagnosticDTO,
  EstimateResultDTO,
  ExperimentSummaryDTO,
  InstalledPluginDTO,
  OptimizeVersionResponseDTO,
  PlaybookNoteCategory,
  PlaygroundRunResponseDTO,
  ProjectDTO,
  QuickCompareResponseDTO,
  ScenarioDTO,
  VersionDTO,
} from "../api/schemas";
import { HelpTip } from "../components/HelpTip";
import { IconAgent, IconPlaybook, IconSparkles } from "../components/Icons";
import type {
  EffortLevel,
  PromptJumpTarget,
  RunnerHarnessMode,
  UIExperienceMode,
} from "../state/workspaceReducer";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";
import { applyLSPTextEdits } from "../utils/textEdits";

export interface EditorPlaygroundViewProps {
  mode: "editor" | "playground";
  project: ProjectDTO | null;
  versions: VersionDTO[];
  activeVersion: VersionDTO | null;
  activeFilePath: string;
  jumpTarget: PromptJumpTarget | null;
  diagnostics: DiagnosticDTO[];
  cases: CaseDTO[];
  scenarios: ScenarioDTO[];
  experiments: ExperimentSummaryDTO[];
  installedPlugins: InstalledPluginDTO[];
  selectedRunner: string;
  selectedModel: string;
  selectedMode: RunnerHarnessMode;
  selectedEffort: EffortLevel;
  offlineMode: boolean;
  preloadedPlaygroundPrompt?: string;
  preloadedScenarioId?: string | null;
  uiMode?: UIExperienceMode;
  latestPlaygroundRun?: PlaygroundRunResponseDTO | null;
  onModeChange: (mode: "editor" | "playground") => void;
  onSelectFile: (path: string) => void;
  onOpenCreateProject: () => void;
  onOpenImportVersion: () => void;
  onLoadSampleProject: () => Promise<void>;
  onOpenAgentCenter?: () => void;
  onOpenTutorials?: () => void;
  onSaveChildVersion: (
    label: string,
    files: { path: string; content: string }[],
    originKind: "edit" | "fix" | "suggestion",
    originId?: string,
  ) => Promise<VersionDTO | null | void>;
  onPromptChanged: (file: string, content: string) => void;
  onInvokeEditorPlugin: (
    installId: string,
    method: "linter/check" | "formatter/format",
    files: { path: string; content: string }[],
  ) => Promise<Record<string, unknown> | null>;
  onCreateCase: (input: {
    name?: string;
    message?: string;
    scenarioId?: string;
    graders?: GraderSpecInput[];
    files?: { path: string; content: string }[];
    evalFolder?: string;
  }) => Promise<void>;
  onSaveScenario: (
    name: string,
    turns: { role: string; content: string }[],
    runId?: string,
  ) => Promise<void>;
  onLaunchPlayground: (params: {
    versionId?: string;
    message?: string;
    scenarioId?: string;
    turns?: { userMessage: string }[];
    costCap: number;
    confirmProvider: true;
  }) => Promise<PlaygroundRunResponseDTO | null>;
  onInspectRun: (runId: string) => Promise<void>;
  onEstimateExperiment: (params: {
    aVersionId: string;
    bVersionId: string;
    runsPerCase: number;
  }) => Promise<EstimateResultDTO | null>;
  onCreateExperiment: (params: {
    name: string;
    aVersionId: string;
    bVersionId: string;
    repeats: number;
    costCap: number;
    criteria: string;
  }) => Promise<void>;
  onStartExperiment: (expId: string) => Promise<void>;
  onResumeExperiment: (expId: string, newCostCap: number) => Promise<void>;
  onCancelExperiment: (expId: string) => Promise<void>;
  onOptimizeVersion?: (input: {
    goal: string;
    targetFile: string;
    runId?: string;
    experimentId?: string;
    includeGuides?: boolean;
  }) => Promise<OptimizeVersionResponseDTO | null>;
  onQuickCompare?: (input: {
    aVersionId: string;
    bVersionId: string;
    promptMessage: string;
    criteria: string;
    repeats: number;
    costCap: number;
  }) => Promise<QuickCompareResponseDTO | null>;
  onNavigateToExperiment?: (experimentId: string) => void;
  onQuickSavePlaybookNote?: (input: {
    category: PlaybookNoteCategory;
    title: string;
    body: string;
    versionId?: string;
    runId?: string;
  }) => Promise<void>;
}

const OPTIMIZE_GOAL_PRESETS = [
  "모호한 표현 제거",
  "출력 형식(JSON/MD) 고정",
  "도구 호출·제약 강화",
  "최근 실행 실패 원인 수정",
] as const;

const QUICK_COMPARE_REPEAT_OPTIONS: { value: number; label: string }[] = [
  { value: 1, label: "1회 빠른 비교" },
  { value: 2, label: "2회" },
  { value: 3, label: "3회" },
  { value: 5, label: "5회 통계 검증" },
];

const QUICK_NOTE_CATEGORIES: { id: PlaybookNoteCategory; label: string }[] = [
  { id: "insight", label: "인사이트" },
  { id: "pitfall", label: "실패 패턴/함정" },
  { id: "rule", label: "검증된 규칙" },
  { id: "todo", label: "다음 개선 아이디어" },
];

const DEFAULT_QC_PROMPT =
  "주어진 작업 요구사항을 정확히 수행하고 핵심 결과를 구조화해 답변해 주세요.";

const frontmatterFenceLineDeco = Decoration.line({
  class: "cm-frontmatter-line cm-frontmatter-fence",
});
const frontmatterBodyLineDeco = Decoration.line({
  class: "cm-frontmatter-line",
});
const frontmatterKeyMarkDeco = Decoration.mark({
  class: "cm-frontmatter-key",
});

function buildFrontmatterDecorations(doc: EditorState["doc"]): DecorationSet {
  if (doc.lines < 2) return Decoration.none;
  const firstLine = doc.line(1);
  if (!/^---\s*$/.test(firstLine.text)) return Decoration.none;

  const maxScanLines = Math.min(doc.lines, 60);
  let closingLineNo = -1;
  for (let lineNo = 2; lineNo <= maxScanLines; lineNo += 1) {
    if (/^(---|\.\.\.)\s*$/.test(doc.line(lineNo).text)) {
      closingLineNo = lineNo;
      break;
    }
  }
  if (closingLineNo < 2) return Decoration.none;

  const ranges: Range<Decoration>[] = [
    frontmatterFenceLineDeco.range(firstLine.from),
  ];
  for (let lineNo = 2; lineNo < closingLineNo; lineNo += 1) {
    const line = doc.line(lineNo);
    ranges.push(frontmatterBodyLineDeco.range(line.from));
    const keyMatch = /^(\s*[A-Za-z0-9_-]+\s*:)/.exec(line.text);
    if (keyMatch && keyMatch[1].length > 0) {
      ranges.push(
        frontmatterKeyMarkDeco.range(
          line.from,
          line.from + keyMatch[1].length,
        ),
      );
    }
  }
  const endLine = doc.line(closingLineNo);
  ranges.push(frontmatterFenceLineDeco.range(endLine.from));
  return Decoration.set(ranges, true);
}

const frontmatterViewPlugin = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet;
    constructor(view: EditorView) {
      this.decorations = buildFrontmatterDecorations(view.state.doc);
    }
    update(update: ViewUpdate) {
      if (update.docChanged) {
        this.decorations = buildFrontmatterDecorations(update.state.doc);
      }
    }
  },
  {
    decorations: (v) => v.decorations,
  },
);

const frontmatterBaseTheme = EditorView.baseTheme({
  ".cm-line.cm-frontmatter-line": {
    color: "var(--text-secondary)",
    backgroundColor: "var(--bg-canvas)",
  },
  ".cm-line.cm-frontmatter-fence": {
    color: "var(--text-muted)",
  },
  ".cm-line.cm-frontmatter-line span": {
    textDecoration: "none",
    fontWeight: "400",
  },
  ".cm-frontmatter-key": {
    color: "var(--accent-focus)",
    fontWeight: "500",
  },
});

/**
 * Markdown + YAML frontmatter extensions for SKILL.md & prompt authoring.
 * Disables CommonMark SetextHeading (`text\n---`) so YAML frontmatter blocks
 * never render as giant bold underlined H2 headings, and styles lines between
 * opening `---` (line 1) and closing `---` as subtle frontmatter metadata.
 */
export function getSkillMarkdownExtensions(): Extension[] {
  return [
    markdown({ extensions: { remove: ["SetextHeading"] } }),
    frontmatterViewPlugin,
    frontmatterBaseTheme,
  ];
}

/**
 * INF-05 Fisher exact minimum achievable two-sided p-value when arm A gets 0/n and arm B gets n/n.
 * P = 2 / C(2n, n). Used to advise authors on statistical power before starting an experiment.
 */
export function computeFisherPowerEstimate(repeats: number): {
  minPValue: number;
  poweredFor05: boolean;
  estimatedRuns: number;
  estimatedCostUsd: number;
} {
  const n = Math.max(1, Math.min(20, Math.floor(repeats)));
  let comb = 1;
  for (let i = 1; i <= n; i++) {
    comb = (comb * (n + i)) / i;
  }
  const minPValue = Math.min(1, 2 / comb);
  return {
    minPValue: Number(minPValue.toFixed(4)),
    poweredFor05: minPValue < 0.05,
    estimatedRuns: n * 2,
    estimatedCostUsd: Number((n * 2 * 0.007).toFixed(4)),
  };
}

function buildFilesMap(version: VersionDTO | null): Record<string, string> {
  const map: Record<string, string> = {};
  if (version?.files && version.files.length > 0) {
    for (const f of version.files) {
      map[f.path] = f.content ?? "";
    }
  } else {
    map["SKILL.md"] = "";
  }
  return map;
}

function versionDisplayLabel(version: VersionDTO, index: number): string {
  return version.lineage[0]?.label || `v${index + 1}`;
}

function resolveVersionLabel(versions: VersionDTO[], versionId: string): string {
  const idx = versions.findIndex((v) => v.id === versionId);
  if (idx >= 0) {
    return `${versionDisplayLabel(versions[idx], idx)} (${versionId.slice(0, 6)})`;
  }
  return versionId.slice(0, 8);
}

function summarizeVersionFiles(version: VersionDTO | undefined): string {
  if (!version) return "버전 없음";
  const count = version.files?.length ?? 0;
  const firstPath = version.files?.[0]?.path;
  const origin = version.lineage[0]?.originKind ?? version.kind;
  if (count === 0) return `${origin} · ${version.id.slice(0, 8)}`;
  return `${count} file${count > 1 ? "s" : ""} (${firstPath}${count > 1 ? ` +${count - 1}` : ""}) · ${origin}`;
}

function buildSmartSuggestion(docText: string): {
  label: string;
  message: string;
} {
  const lower = docText.toLowerCase();
  if (
    lower.includes("csv") ||
    lower.includes("chart") ||
    lower.includes("차트") ||
    lower.includes("그래프") ||
    lower.includes("table") ||
    lower.includes("매출")
  ) {
    return {
      label: "추천: CSV 데이터 요약 & 차트 요청",
      message:
        "월별 매출 CSV(1월 120, 2월 145, 3월 138, 4월 190)를 분석하고 핵심 인사이트와 차트 생성 방법을 제시해줘.",
    };
  }
  if (
    lower.includes("json") ||
    lower.includes("schema") ||
    lower.includes("api")
  ) {
    return {
      label: "추천: JSON 구조 출력 검증",
      message:
        "이 지침의 출력 형식과 제약 조건을 모두 지켜 간단한 샘플 입력에 대한 JSON 결과를 생성해줘.",
    };
  }
  return {
    label: "추천: 핵심 규칙 예시 실행",
    message: "이 지침의 핵심 규칙을 적용해 간단한 예시 결과를 보여줘",
  };
}

function formatRunStatusBadge(status: PlaygroundRunResponseDTO["status"]): {
  label: string;
  tone: "pass" | "warn" | "fail";
} {
  if (status === "passed") return { label: "PASS", tone: "pass" };
  if (status === "env_failed") return { label: "ENV_FAIL", tone: "warn" };
  return { label: "FAIL", tone: "fail" };
}

function formatExperimentStatusTone(
  status: ExperimentSummaryDTO["status"],
): "pass" | "warn" | "fail" | "" {
  if (status === "completed") return "pass";
  if (status === "running" || status === "paused_cost_cap") return "warn";
  if (status === "cancelled") return "fail";
  return "";
}

export const EditorPlaygroundView: React.FC<EditorPlaygroundViewProps> = ({
  mode,
  project,
  versions,
  activeVersion,
  activeFilePath,
  jumpTarget,
  diagnostics,
  cases,
  scenarios,
  experiments,
  installedPlugins,
  selectedRunner,
  selectedModel,
  selectedMode,
  selectedEffort,
  offlineMode,
  preloadedPlaygroundPrompt,
  preloadedScenarioId,
  uiMode = "guided",
  latestPlaygroundRun = null,
  onModeChange,
  onSelectFile,
  onOpenCreateProject,
  onOpenImportVersion,
  onLoadSampleProject,
  onOpenAgentCenter,
  onOpenTutorials,
  onSaveChildVersion,
  onPromptChanged,
  onInvokeEditorPlugin,
  onCreateCase,
  onSaveScenario,
  onLaunchPlayground,
  onInspectRun,
  onEstimateExperiment,
  onCreateExperiment,
  onStartExperiment,
  onResumeExperiment,
  onCancelExperiment,
  onOptimizeVersion,
  onQuickCompare,
  onNavigateToExperiment,
  onQuickSavePlaybookNote,
}) => {
  const [draftFiles, setDraftFiles] = useState<Record<string, string>>(() =>
    buildFilesMap(activeVersion),
  );
  const [newFileName, setNewFileName] = useState("");
  const [versionLabel, setVersionLabel] = useState("v2-edit");
  const [saveBusy, setSaveBusy] = useState(false);
  const [sampleBusy, setSampleBusy] = useState(false);

  // Built-in AI Optimize (v1 -> v2) state
  const [optimizeOpen, setOptimizeOpen] = useState(false);
  const [optimizeGoal, setOptimizeGoal] = useState<string>(
    OPTIMIZE_GOAL_PRESETS[0],
  );
  const [optimizeIncludeEvidence, setOptimizeIncludeEvidence] = useState(true);
  const [optimizeAttachedRunId, setOptimizeAttachedRunId] = useState<
    string | null
  >(null);
  const [optimizeBusy, setOptimizeBusy] = useState(false);
  const [optimizeError, setOptimizeError] = useState<string | null>(null);
  const [optimizeResult, setOptimizeResult] =
    useState<OptimizeVersionResponseDTO | null>(null);
  const [optimizeSaveLabel, setOptimizeSaveLabel] = useState("v2-ai-opt");
  const [optimizeSaveBusy, setOptimizeSaveBusy] = useState(false);
  const [optimizeSaved, setOptimizeSaved] = useState(false);

  // Editor Immediate Test Run Console state (F-38, F-39)
  const [testInput, setTestInput] = useState("");
  const [selectedScenarioId, setSelectedScenarioId] = useState<string>("");
  const [runCostCap, setRunCostCap] = useState("0.25");
  const [runBusy, setRunBusy] = useState(false);
  const [runError, setRunError] = useState<string | null>(null);
  const [runResult, setRunResult] =
    useState<PlaygroundRunResponseDTO | null>(null);
  const [conversationTurns, setConversationTurns] = useState<
    { role: "user" | "assistant"; content: string }[]
  >([]);
  const [scenarioName, setScenarioName] = useState("multi-turn-scenario-1");
  const [scenarioSavedNotice, setScenarioSavedNotice] = useState<string | null>(
    null,
  );

  // Quick Save to Playbook inline form inside Editor Test Run result
  const [quickNoteOpen, setQuickNoteOpen] = useState(false);
  const [quickNoteCategory, setQuickNoteCategory] =
    useState<PlaybookNoteCategory>("insight");
  const [quickNoteTitle, setQuickNoteTitle] = useState("");
  const [quickNoteBody, setQuickNoteBody] = useState("");
  const [quickNoteBusy, setQuickNoteBusy] = useState(false);
  const [quickNoteFeedback, setQuickNoteFeedback] = useState<string | null>(
    null,
  );

  // Playground Quick A/B Compare (v1 vs v2) state
  const [qcAVersionId, setQcAVersionId] = useState("");
  const [qcBVersionId, setQcBVersionId] = useState("");
  const [qcPrompt, setQcPrompt] = useState(DEFAULT_QC_PROMPT);
  const [qcCriteria, setQcCriteria] = useState(
    "프롬프트의 모든 제약과 출력 형식을 지키고 누락 없이 정확한 결과를 반환해야 함",
  );
  const [qcRepeats, setQcRepeats] = useState<number>(2);
  const [qcCostCap, setQcCostCap] = useState("1.00");
  const [qcBusy, setQcBusy] = useState(false);
  const [qcError, setQcError] = useState<string | null>(null);
  const [qcLastResult, setQcLastResult] =
    useState<QuickCompareResponseDTO | null>(null);
  const [scrollCompareNonce, setScrollCompareNonce] = useState(0);

  // Cases, Graders & Eval Folder Importer state (F-04)
  const [newCaseName, setNewCaseName] = useState("");
  const [newCaseMessage, setNewCaseMessage] = useState("");
  const [newCaseScenarioId, setNewCaseScenarioId] = useState("");
  const [newCaseFilePath, setNewCaseFilePath] = useState("");
  const [newCaseFileContent, setNewCaseFileContent] = useState("");
  const [graders, setGraders] = useState<GraderSpecInput[]>([]);
  const [graderId, setGraderId] = useState("check-output");
  const [graderKind, setGraderKind] =
    useState<GraderSpecInput["kind"]>("regex");
  const [graderParam, setGraderParam] = useState("");
  const [evalFolder, setEvalFolder] = useState("");
  const [caseBusy, setCaseBusy] = useState(false);

  // Formal Multi-Case Experiment Builder, Estimate & Controls state (F-09, N-05, INF-05)
  const [expName, setExpName] = useState("A/B directive check");
  const [expAId, setExpAId] = useState(versions[0]?.id ?? "");
  const [expBId, setExpBId] = useState(
    versions[versions.length - 1]?.id ?? "",
  );
  const [expRepeats, setExpRepeats] = useState(4);
  const [expCostCap, setExpCostCap] = useState("0.50");
  const [expCriteria, setExpCriteria] = useState("");
  const [expError, setExpError] = useState<string | null>(null);
  const [estimateResult, setEstimateResult] =
    useState<EstimateResultDTO | null>(null);
  const [estimateBusy, setEstimateBusy] = useState(false);
  const [resumeCapByExp, setResumeCapByExp] = useState<Record<string, string>>(
    {},
  );

  const editorHostRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const lintDebounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const quickCompareRef = useRef<HTMLElement | null>(null);

  const currentFilePath = useMemo(() => {
    if (activeFilePath && activeFilePath in draftFiles) return activeFilePath;
    return Object.keys(draftFiles)[0] ?? "SKILL.md";
  }, [activeFilePath, draftFiles]);

  const currentDoc = draftFiles[currentFilePath] ?? "";

  const effectiveLastRun = runResult ?? latestPlaygroundRun;

  // Sync parent-supplied latestPlaygroundRun whenever a newer run arrives
  useEffect(() => {
    if (latestPlaygroundRun) {
      setRunResult(latestPlaygroundRun);
    }
  }, [latestPlaygroundRun]);

  // Reset per-project ephemeral state when switching projects
  useEffect(() => {
    setOptimizeResult(null);
    setOptimizeError(null);
    setOptimizeSaved(false);
    setOptimizeAttachedRunId(null);
    setQcLastResult(null);
    setQcError(null);
    setRunError(null);
    setQuickNoteOpen(false);
    setQuickNoteFeedback(null);
    setConversationTurns([]);
    setScenarioSavedNotice(null);
  }, [project?.id]);

  // Sync draftFiles when activeVersion changes
  useEffect(() => {
    const nextMap = buildFilesMap(activeVersion);
    setDraftFiles(nextMap);
    const nextIdx = versions.length + 1;
    setVersionLabel(`v${nextIdx}-edit`);
    setOptimizeSaveLabel(`v${nextIdx}-ai-opt`);
  }, [activeVersion?.id, versions.length]);

  // Sync expAId / expBId and Quick Compare Arm A / B whenever versions hydrate or change
  useEffect(() => {
    if (versions.length === 0) {
      setExpAId("");
      setExpBId("");
      setQcAVersionId("");
      setQcBVersionId("");
      return;
    }
    setExpAId((prev) =>
      prev && versions.some((v) => v.id === prev) ? prev : versions[0].id,
    );
    setExpBId((prev) =>
      prev && versions.some((v) => v.id === prev)
        ? prev
        : versions[versions.length - 1].id,
    );

    if (versions.length >= 2) {
      const prevVer = versions[versions.length - 2].id;
      const latestVer = versions[versions.length - 1].id;
      setQcAVersionId((prev) =>
        prev && versions.some((v) => v.id === prev) ? prev : prevVer,
      );
      setQcBVersionId((prev) =>
        prev && versions.some((v) => v.id === prev) && prev !== prevVer
          ? prev
          : latestVer,
      );
    } else {
      setQcAVersionId(versions[0].id);
      setQcBVersionId(versions[0].id);
    }
  }, [versions]);

  // Seed Quick Compare test prompt from first case if untouched
  useEffect(() => {
    const firstMsg = cases.find((c) => c.message && c.message.trim())?.message;
    if (firstMsg) {
      setQcPrompt((prev) => (prev === DEFAULT_QC_PROMPT ? firstMsg : prev));
    }
  }, [cases]);

  // Scroll Quick Compare card into view when navigated via workflow strip or post-save CTA
  useEffect(() => {
    if (mode === "playground" && scrollCompareNonce > 0) {
      quickCompareRef.current?.scrollIntoView({
        behavior: "smooth",
        block: "start",
      });
    }
  }, [mode, scrollCompareNonce]);

  // Sync preloaded prompt or scenario clicked from Explorer
  useEffect(() => {
    if (preloadedPlaygroundPrompt !== undefined) {
      setTestInput(preloadedPlaygroundPrompt);
      if (preloadedPlaygroundPrompt.trim()) {
        setQcPrompt(preloadedPlaygroundPrompt);
      }
    }
  }, [preloadedPlaygroundPrompt]);

  useEffect(() => {
    if (preloadedScenarioId) {
      setSelectedScenarioId(preloadedScenarioId);
    }
  }, [preloadedScenarioId]);

  const onDocChangeRef = useRef<(text: string) => void>(() => {});
  onDocChangeRef.current = (text: string) => {
    setDraftFiles((prev) => ({ ...prev, [currentFilePath]: text }));
    if (lintDebounceRef.current) clearTimeout(lintDebounceRef.current);
    if (project) {
      lintDebounceRef.current = setTimeout(() => {
        onPromptChanged(currentFilePath, text);
      }, 450);
    }
  };

  useEffect(() => {
    return () => {
      if (lintDebounceRef.current) clearTimeout(lintDebounceRef.current);
    };
  }, []);

  // Sync CM6 content when switching file tab or active version
  useEffect(() => {
    const view = viewRef.current;
    if (view && view.state.doc.toString() !== currentDoc) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: currentDoc },
      });
    }
  }, [currentDoc, currentFilePath, activeVersion?.id]);

  // Mount real CodeMirror 6 Markdown Editor ONLY in Editor mode WITH strict CSP style nonce (N-03)
  useEffect(() => {
    if (mode !== "editor") return;
    const container = editorHostRef.current;
    if (!container) return;

    const state = EditorState.create({
      doc: currentDoc,
      extensions: [
        ...getCodeMirrorCSPExtensions(),
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightActiveLine(),
        history(),
        ...getSkillMarkdownExtensions(),
        syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
        keymap.of([...defaultKeymap, ...historyKeymap]),
        EditorView.lineWrapping,
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            onDocChangeRef.current(update.state.doc.toString());
          }
        }),
      ],
    });

    const view = new EditorView({ state, parent: container });
    viewRef.current = view;

    return () => {
      view.destroy();
      viewRef.current = null;
    };
    // Mount cleanly per editor mode activation and project switch
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mode, project?.id]);

  // Jump directly to line when Inspector "Jump to promptRef" fires
  useEffect(() => {
    if (!jumpTarget || !viewRef.current) return;
    const view = viewRef.current;
    const lineNum = Math.max(
      1,
      Math.min(view.state.doc.lines, jumpTarget.line ?? 1),
    );
    const lineInfo = view.state.doc.line(lineNum);
    view.dispatch({
      selection: { anchor: lineInfo.from, head: lineInfo.to },
      effects: EditorView.scrollIntoView(lineInfo.from, { y: "center" }),
    });
    view.focus();
  }, [jumpTarget]);

  const power = useMemo(
    () => computeFisherPowerEstimate(expRepeats),
    [expRepeats],
  );
  const qcPower = useMemo(
    () => computeFisherPowerEstimate(qcRepeats),
    [qcRepeats],
  );
  const externalDisabled = offlineMode && selectedRunner !== "ollama";

  const initialFilesMap = useMemo(
    () => buildFilesMap(activeVersion),
    [activeVersion],
  );
  const hasUnsavedChanges = useMemo(() => {
    const keysA = Object.keys(initialFilesMap);
    const keysB = Object.keys(draftFiles);
    if (keysA.length !== keysB.length) return true;
    return keysB.some((k) => draftFiles[k] !== initialFilesMap[k]);
  }, [draftFiles, initialFilesMap]);

  const activeLinters = useMemo(
    () =>
      installedPlugins.filter(
        (p) =>
          p.status === "approved" &&
          (p.extensionPoints.includes("linter") ||
            p.extensionPoints.includes("formatter")),
      ),
    [installedPlugins],
  );

  const fileEntries = useMemo(
    () =>
      Object.entries(draftFiles).map(([path, content]) => ({
        path,
        content,
      })),
    [draftFiles],
  );

  const smartSuggestion = useMemo(
    () => buildSmartSuggestion(currentDoc),
    [currentDoc],
  );

  const casesWithMessage = useMemo(
    () => cases.filter((c) => Boolean(c.message && c.message.trim())),
    [cases],
  );

  const activeWorkflowStep: 1 | 2 | 3 | 4 = useMemo(() => {
    if (mode === "editor") {
      return optimizeOpen ? 2 : 1;
    }
    if (experiments.length > 0 && qcLastResult) {
      return 4;
    }
    return 3;
  }, [mode, optimizeOpen, experiments.length, qcLastResult]);

  const effectiveOptimizeRunId =
    optimizeAttachedRunId ?? effectiveLastRun?.runId ?? undefined;
  const effectiveOptimizeExpId = experiments[0]?.id ?? undefined;

  const qcAVersion = useMemo(
    () => versions.find((v) => v.id === qcAVersionId),
    [versions, qcAVersionId],
  );
  const qcBVersion = useMemo(
    () => versions.find((v) => v.id === qcBVersionId),
    [versions, qcBVersionId],
  );

  const handleSaveAllFiles = async (): Promise<VersionDTO | null> => {
    if (!project) return null;
    setSaveBusy(true);
    try {
      const saved = await onSaveChildVersion(
        versionLabel.trim() || `v${versions.length + 1}-edit`,
        fileEntries,
        "edit",
      );
      return saved ?? null;
    } finally {
      setSaveBusy(false);
    }
  };

  // Unmistakable Immediate Run in Editor: auto-saves unsaved edits first, then runs immediately!
  const handleEditorImmediateRun = async () => {
    if (!project || runBusy || externalDisabled) return;
    const trimmedMsg = testInput.trim();
    if (!selectedScenarioId && !trimmedMsg) return;

    setRunBusy(true);
    setRunError(null);
    setQuickNoteFeedback(null);
    setScenarioSavedNotice(null);

    try {
      let targetVersionId = activeVersion?.id;

      if (hasUnsavedChanges || !activeVersion) {
        const autoLabel =
          versionLabel.trim() || `v${versions.length + 1}-run`;
        const saved = await onSaveChildVersion(autoLabel, fileEntries, "edit");
        if (saved && saved.id) {
          targetVersionId = saved.id;
        } else if (!activeVersion) {
          setRunError(
            "새 버전 저장이 완료되지 않아 실행을 중단했습니다. 보안/등급 확인 또는 저장 상태를 확인해 주세요.",
          );
          return;
        } else if (hasUnsavedChanges) {
          setRunError(
            "수정된 내용을 새 버전으로 저장하지 못해 실행을 중단했습니다. 먼저 Save Version 상태를 확인해 주세요.",
          );
          return;
        }
      }

      if (!targetVersionId) {
        setRunError("실행할 버전을 찾을 수 없습니다.");
        return;
      }

      const cap = Number.parseFloat(runCostCap) || 0.25;
      const priorUserTurns = conversationTurns
        .filter((t) => t.role === "user")
        .map((t) => ({ userMessage: t.content }));

      const params: {
        versionId?: string;
        message?: string;
        scenarioId?: string;
        turns?: { userMessage: string }[];
        costCap: number;
        confirmProvider: true;
      } = selectedScenarioId
        ? {
            versionId: targetVersionId,
            scenarioId: selectedScenarioId,
            costCap: cap,
            confirmProvider: true,
          }
        : priorUserTurns.length > 0
          ? {
              versionId: targetVersionId,
              turns: [...priorUserTurns, { userMessage: trimmedMsg }],
              costCap: cap,
              confirmProvider: true,
            }
          : {
              versionId: targetVersionId,
              message: trimmedMsg,
              costCap: cap,
              confirmProvider: true,
            };

      const res = await onLaunchPlayground(params);
      if (res) {
        setRunResult(res);
        if (!selectedScenarioId && trimmedMsg) {
          setConversationTurns((prev) => [
            ...prev,
            { role: "user", content: trimmedMsg },
            { role: "assistant", content: res.finalReply || `(${res.status})` },
          ]);
          setTestInput("");
        }
      }
    } finally {
      setRunBusy(false);
    }
  };

  const handleRunOptimize = async () => {
    if (!onOptimizeVersion || !activeVersion) return;
    const goal = optimizeGoal.trim();
    if (!goal) {
      setOptimizeError("개선 목표를 입력하거나 프리셋 칩을 선택해 주세요.");
      return;
    }
    setOptimizeBusy(true);
    setOptimizeError(null);
    setOptimizeSaved(false);
    try {
      const res = await onOptimizeVersion({
        goal,
        targetFile: currentFilePath,
        runId: optimizeIncludeEvidence ? effectiveOptimizeRunId : undefined,
        experimentId: optimizeIncludeEvidence
          ? effectiveOptimizeExpId
          : undefined,
        includeGuides: optimizeIncludeEvidence,
      });
      if (res) {
        setOptimizeResult(res);
      } else {
        setOptimizeError(
          "AI 개선안을 생성하지 못했습니다. 선택된 AI 에이전트 연결 상태와 권한을 확인해 주세요.",
        );
      }
    } catch (err) {
      setOptimizeError(
        err instanceof Error
          ? err.message
          : "AI 개선안 생성 중 오류가 발생했습니다.",
      );
    } finally {
      setOptimizeBusy(false);
    }
  };

  const handleSaveOptimizedVersion = async () => {
    if (!project || !optimizeResult) return;
    const targetPath = optimizeResult.targetFile || currentFilePath;
    const updatedMap = {
      ...draftFiles,
      [targetPath]: optimizeResult.proposedContent,
    };
    setDraftFiles(updatedMap);
    if (
      targetPath === currentFilePath &&
      viewRef.current &&
      viewRef.current.state.doc.toString() !== optimizeResult.proposedContent
    ) {
      viewRef.current.dispatch({
        changes: {
          from: 0,
          to: viewRef.current.state.doc.length,
          insert: optimizeResult.proposedContent,
        },
      });
    }

    setOptimizeSaveBusy(true);
    setOptimizeError(null);
    try {
      await onSaveChildVersion(
        optimizeSaveLabel.trim() || `v${versions.length + 1}-ai-opt`,
        Object.entries(updatedMap).map(([path, content]) => ({
          path,
          content,
        })),
        "suggestion",
      );
      setOptimizeSaved(true);
    } catch (err) {
      setOptimizeError(
        err instanceof Error
          ? err.message
          : "개선안 버전 저장 중 오류가 발생했습니다.",
      );
    } finally {
      setOptimizeSaveBusy(false);
    }
  };

  const handleJumpToPlaygroundCompare = () => {
    if (versions.length >= 2) {
      setQcAVersionId(versions[versions.length - 2].id);
      setQcBVersionId(versions[versions.length - 1].id);
    }
    onModeChange("playground");
    setScrollCompareNonce((n) => n + 1);
  };

  const handleLaunchQuickCompare = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!onQuickCompare) return;
    if (versions.length < 2) {
      setQcError(
        "A/B 비교를 하려면 최소 2개의 버전이 필요합니다. Editor에서 v2를 먼저 만들어 주세요.",
      );
      return;
    }
    if (!qcAVersionId || !qcBVersionId || qcAVersionId === qcBVersionId) {
      setQcError("Arm A와 Arm B에 서로 다른 두 버전을 선택해 주세요.");
      return;
    }
    if (!qcPrompt.trim()) {
      setQcError("테스트 프롬프트를 입력해 주세요.");
      return;
    }
    if (!qcCriteria.trim()) {
      setQcError("성공 기준(Criteria)을 입력해 주세요.");
      return;
    }
    setQcBusy(true);
    setQcError(null);
    try {
      const res = await onQuickCompare({
        aVersionId: qcAVersionId,
        bVersionId: qcBVersionId,
        promptMessage: qcPrompt.trim(),
        criteria: qcCriteria.trim(),
        repeats: qcRepeats,
        costCap: Number.parseFloat(qcCostCap) || 1.0,
      });
      if (res) {
        setQcLastResult(res);
        if (onNavigateToExperiment) {
          onNavigateToExperiment(res.experimentId);
        }
      }
    } catch (err) {
      setQcError(
        err instanceof Error
          ? err.message
          : "A/B 비교 실험 시작 중 오류가 발생했습니다.",
      );
    } finally {
      setQcBusy(false);
    }
  };

  const handleOpenOptimizeFromRun = (run: PlaygroundRunResponseDTO) => {
    setOptimizeAttachedRunId(run.runId);
    setOptimizeIncludeEvidence(true);
    setOptimizeGoal(
      run.status !== "passed"
        ? "최근 실행 실패 원인 수정"
        : "최근 실행 결과를 바탕으로 출력 정확도와 지시 준수율 개선",
    );
    setOptimizeResult(null);
    setOptimizeError(null);
    setOptimizeSaved(false);
    setOptimizeOpen(true);
    onModeChange("editor");
  };

  const handleOpenQuickNoteFromRun = (run: PlaygroundRunResponseDTO) => {
    const replyPreview = (run.finalReply || "(응답 없음)").slice(0, 280);
    setQuickNoteCategory(run.status === "passed" ? "insight" : "pitfall");
    setQuickNoteTitle(
      `${selectedModel} 실행 관찰 (${run.status} · ${run.durationMs}ms)`,
    );
    setQuickNoteBody(
      `실행 ID: ${run.runId.slice(0, 8)} (${selectedRunner}/${selectedModel})\n토큰: ${run.tokensIn}/${run.tokensOut}, 비용: $${run.costUsd.toFixed(4)}\n\n관찰 내용:\n${replyPreview}`,
    );
    setQuickNoteFeedback(null);
    setQuickNoteOpen(true);
  };

  const handleSubmitQuickPlaybookNote = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!onQuickSavePlaybookNote || !effectiveLastRun) return;
    if (!quickNoteTitle.trim() || !quickNoteBody.trim()) return;
    setQuickNoteBusy(true);
    setQuickNoteFeedback(null);
    try {
      await onQuickSavePlaybookNote({
        category: quickNoteCategory,
        title: quickNoteTitle.trim(),
        body: quickNoteBody.trim(),
        versionId: activeVersion?.id,
        runId: effectiveLastRun.runId,
      });
      setQuickNoteFeedback("플레이북에 Append-Only로 저장했습니다.");
      setQuickNoteOpen(false);
    } catch (err) {
      setQuickNoteFeedback(
        err instanceof Error ? err.message : "플레이북 저장에 실패했습니다.",
      );
    } finally {
      setQuickNoteBusy(false);
    }
  };

  const handleApplyCandidateFix = async (
    fix: CandidateFixDTO,
    originId?: string,
  ) => {
    const updatedMap = { ...draftFiles };
    const editsByFile = new Map<string, typeof fix.edits>();
    for (const edit of fix.edits) {
      const f = edit.file || currentFilePath;
      const list = editsByFile.get(f) ?? [];
      list.push(edit);
      editsByFile.set(f, list);
    }
    for (const [file, edits] of editsByFile.entries()) {
      const base = updatedMap[file] ?? "";
      updatedMap[file] = applyLSPTextEdits(base, edits);
    }
    setDraftFiles(updatedMap);
    const updatedCurrent = updatedMap[currentFilePath] ?? "";
    if (
      viewRef.current &&
      viewRef.current.state.doc.toString() !== updatedCurrent
    ) {
      viewRef.current.dispatch({
        changes: {
          from: 0,
          to: viewRef.current.state.doc.length,
          insert: updatedCurrent,
        },
      });
    }
    await onSaveChildVersion(
      `fix: ${fix.title.slice(0, 32)}`,
      Object.entries(updatedMap).map(([path, content]) => ({ path, content })),
      "fix",
      originId,
    );
  };

  const handleAddGrader = () => {
    const cleanId = graderId.trim();
    if (!cleanId) return;
    let config: Record<string, unknown> = {};
    switch (graderKind) {
      case "regex":
        config = { pattern: graderParam.trim() || ".*" };
        break;
      case "file":
        config = { path: graderParam.trim() || "report.html", mustExist: true };
        break;
      case "behaviour":
        config = { forbidKind: graderParam.trim() || "install_attempt" };
        break;
      case "llm":
        config = {
          rubric: graderParam.trim() || "Output fulfills prompt constraints.",
        };
        break;
      case "plugin":
        config = { pluginId: graderParam.trim() };
        break;
    }
    setGraders((prev) => [
      ...prev.filter((g) => g.id !== cleanId),
      { id: cleanId, kind: graderKind, config },
    ]);
    setGraderId(`grader-${graders.length + 2}`);
    setGraderParam("");
  };

  const handleCreateExperimentSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!expCriteria.trim()) {
      setExpError(
        "CRITERIA_REQUIRED: Evaluation criteria must be locked before creating an experiment.",
      );
      return;
    }
    if (!expAId || !expBId) {
      setExpError("Select both Arm A and Arm B versions.");
      return;
    }
    setExpError(null);
    await onCreateExperiment({
      name: expName.trim() || "Untitled A/B Experiment",
      aVersionId: expAId,
      bVersionId: expBId,
      repeats: expRepeats,
      costCap: Number.parseFloat(expCostCap) || 0.5,
      criteria: expCriteria.trim(),
    });
  };

  if (!project) {
    return (
      <div className="main-stage" data-testid="editor-empty-state">
        <div className="stage-scroll stack-md">
          <div className="empty-state-box">
            <div className="row-inline">
              <span
                className="badge-mono editor-role-badge"
                data-zone={mode}
              >
                {mode === "playground" ? "Playground" : "Editor"}
              </span>
            </div>
            <h2 className="type-title">
              로컬 프롬프트 &amp; 스킬 워크벤치 시작하기
            </h2>
            <p className="prose">
              <strong>Editor</strong>에서 프롬프트나 스킬을 작성하고 바로
              실행해 결과를 확인한 뒤, AI 최적화(v1→v2)와{" "}
              <strong>Playground A/B 비교 실험</strong>,{" "}
              <strong>Timeline 디버깅</strong>까지 한 번에 이어갈 수 있습니다.
              모든 데이터는 로컬 SQLite에 Append-Only로 안전하게 보관됩니다.
            </p>

            <div className="row-inline">
              <button
                type="button"
                className="btn btn-primary"
                disabled={sampleBusy}
                onClick={() => {
                  setSampleBusy(true);
                  void onLoadSampleProject().finally(() => setSampleBusy(false));
                }}
              >
                <IconSparkles size={14} />
                <span>
                  {sampleBusy
                    ? "샘플 프로젝트 생성 중..."
                    : "샘플 스킬로 바로 체험하기"}
                </span>
              </button>
              <button
                type="button"
                className="btn"
                onClick={onOpenCreateProject}
              >
                <span>+ 새 프로젝트 만들기</span>
              </button>
              {onOpenTutorials && (
                <button
                  type="button"
                  className="btn"
                  onClick={onOpenTutorials}
                >
                  <span>인터랙티브 튜토리얼 열기</span>
                </button>
              )}
              {onOpenAgentCenter && (
                <button
                  type="button"
                  className="btn"
                  onClick={onOpenAgentCenter}
                >
                  <IconAgent size={14} />
                  <span>AI Agent 연결 설정</span>
                </button>
              )}
            </div>
          </div>

          <div className="ui-card stack-sm">
            <h3 className="type-heading">권장 4단계 프롬프트 개선 루프</h3>
            <div className="row-inline">
              <span className="badge-mono">① Editor 작성·실행</span>
              <span className="muted">→</span>
              <span className="badge-mono">② AI 최적화 (v1→v2)</span>
              <span className="muted">→</span>
              <span className="badge-mono">③ Playground A/B 비교</span>
              <span className="muted">→</span>
              <span className="badge-mono">④ Timeline 디버깅 &amp; Playbook</span>
            </div>
            <p className="type-micro muted">
              Claude Code, Antigravity, Ollama 등 로컬/API AI 에이전트를 연결해
              실제 실행 근거로 프롬프트를 개선하세요.
            </p>
          </div>
        </div>
      </div>
    );
  }

  // Reusable compact 4-step workflow bar shared cleanly across Editor & Playground
  const workflowBar = (
    <nav
      className="filter-bar workflow-strip"
      aria-label="프롬프트 개선 4단계 워크플로"
      data-testid="guided-workflow-strip"
    >
      <div className="filter-group">
        <button
          type="button"
          className={`filter-chip workflow-step${
            activeWorkflowStep === 1 ? " active" : ""
          }${effectiveLastRun ? " done" : ""}`}
          onClick={() => {
            setOptimizeOpen(false);
            onModeChange("editor");
          }}
        >
          ① Editor 작성·실행
        </button>
        <span className="type-micro muted" aria-hidden="true">
          →
        </span>
        <button
          type="button"
          className={`filter-chip workflow-step${
            activeWorkflowStep === 2 ? " active" : ""
          }${versions.length >= 2 ? " done" : ""}`}
          onClick={() => {
            setOptimizeOpen(true);
            onModeChange("editor");
          }}
        >
          ② AI 최적화 (v1→v2)
        </button>
        <span className="type-micro muted" aria-hidden="true">
          →
        </span>
        <button
          type="button"
          className={`filter-chip workflow-step${
            activeWorkflowStep === 3 ? " active" : ""
          }${experiments.length >= 1 ? " done" : ""}`}
          onClick={handleJumpToPlaygroundCompare}
        >
          ③ Playground A/B 비교
        </button>
        <span className="type-micro muted" aria-hidden="true">
          →
        </span>
        <button
          type="button"
          className={`filter-chip workflow-step${
            activeWorkflowStep === 4 ? " active" : ""
          }`}
          onClick={() => {
            if (experiments.length > 0 && onNavigateToExperiment) {
              onNavigateToExperiment(experiments[0].id);
            } else {
              handleJumpToPlaygroundCompare();
            }
          }}
        >
          ④ Timeline 디버깅 &amp; Playbook
        </button>
      </div>

      <div className="row-inline">
        {mode === "editor" && versions.length >= 2 && (
          <button
            type="button"
            className="btn btn-sm"
            data-testid="editor-goto-playground-btn"
            onClick={handleJumpToPlaygroundCompare}
          >
            <span>A/B 비교 실험실 (Playground) →</span>
          </button>
        )}
      </div>
    </nav>
  );

  // Formal Multi-Case Experiment Builder + Server Cost Estimator (used in Playground Section 3)
  const formalExperimentBuilder = (
    <div className="stack-sm">
      <div className="row-between">
        <span className="type-micro muted">
          저장된 전체 케이스({cases.length}개) 대상 다중 케이스 실험 생성 및 비용 추정
        </span>
        <span className="row-inline type-micro mono muted">
          <span>
            {selectedRunner} · {selectedMode} · {selectedEffort}
          </span>
          <HelpTip
            title="Harness vs Controlled 실행 모드"
            body="Harness 모드는 실제 코딩 에이전트 CLI(도구·시스템 프롬프트 포함) 그대로 실행하고, Controlled 모드는 API 직접 호출로 환경 변수를 엄격히 통제해 순수 프롬프트 차이를 비교합니다."
            impact="동일 실험의 Arm A와 B는 항상 같은 모드로 인터리빙 실행되어 공정성을 유지합니다."
            align="right"
          />
        </span>
      </div>

      <form
        className="stack-sm"
        onSubmit={(e) => void handleCreateExperimentSubmit(e)}
      >
        <input
          type="text"
          className="input-control"
          placeholder="Experiment name"
          value={expName}
          onChange={(e) => setExpName(e.target.value)}
        />
        <div className="ab-arm-pair">
          <select
            aria-label="Arm A version"
            className="select-control mono"
            value={expAId}
            onChange={(e) => setExpAId(e.target.value)}
          >
            {versions.map((v, i) => (
              <option key={v.id} value={v.id}>
                Arm A: {versionDisplayLabel(v, i)}
              </option>
            ))}
          </select>
          <select
            aria-label="Arm B version"
            className="select-control mono"
            value={expBId}
            onChange={(e) => setExpBId(e.target.value)}
          >
            {versions.map((v, i) => (
              <option key={v.id} value={v.id}>
                Arm B: {versionDisplayLabel(v, i)}
              </option>
            ))}
          </select>
        </div>

        <div className="row-inline">
          <label className="row-inline type-micro mono">
            <span>Repeats (n/arm):</span>
            <HelpTip
              title="반복 횟수 (Repeats) & Fisher 검정력"
              body="각 테스트 케이스를 Arm A/B마다 몇 번씩 반복 실행할지 지정합니다. LLM 응답은 비결정적이므로 반복 횟수가 높을수록 우연에 의한 승패를 걸러냅니다."
              impact="Fisher 정확 검정에서 p < 0.05에 도달하려면 최소 n ≥ 4가 필요하며, 반복 횟수에 비례해 실행 시간과 비용이 증가합니다."
            />
            <input
              type="number"
              min={1}
              max={20}
              className="select-control select-compact mono editor-cost-input"
              value={expRepeats}
              onChange={(e) =>
                setExpRepeats(Number.parseInt(e.target.value, 10) || 1)
              }
            />
          </label>
          <label className="row-inline type-micro mono">
            <span>Cap ($):</span>
            <HelpTip
              title="비용 상한 (Cost Cap)"
              body="실험 중 누적 모델 호출 비용이 지정된 달러($)에 도달하면 즉시 paused_cost_cap 상태로 안전하게 일시 정지합니다."
              impact="예상치 못한 토큰 폭주를 방지하며, 필요 시 Resume 버튼으로 상한을 높여 이어서 실행할 수 있습니다."
            />
            <input
              type="text"
              className="select-control select-compact mono editor-cost-input"
              value={expCostCap}
              onChange={(e) => setExpCostCap(e.target.value)}
            />
          </label>
          <button
            type="button"
            className="btn btn-sm"
            disabled={estimateBusy || !expAId || !expBId}
            onClick={() => {
              setEstimateBusy(true);
              void onEstimateExperiment({
                aVersionId: expAId,
                bVersionId: expBId,
                runsPerCase: expRepeats,
              })
                .then((est) => setEstimateResult(est))
                .finally(() => setEstimateBusy(false));
            }}
          >
            <span>
              {estimateBusy
                ? "비용 추정 중..."
                : "서버 비용 추정 (Estimate Cost)"}
            </span>
          </button>
        </div>

        {estimateResult ? (
          <div className="stack-sm">
            <div
              className={`banner-notice ${
                estimateResult.powerAtRequestedRepeats >= 0.8
                  ? "pass"
                  : "warn"
              }`}
            >
              <span className="mono">
                Server Estimate ({estimateResult.estimateSource}):{" "}
                {estimateResult.totalRuns} runs · $
                {estimateResult.totalEstimateUsd.toFixed(4)} total ($
                {estimateResult.perRunEstimateUsd.toFixed(4)}/run) · power{" "}
                {(estimateResult.powerAtRequestedRepeats * 100).toFixed(0)}%
                (rec n≥{estimateResult.recommendedRepeats})
              </span>
            </div>
            {estimateResult.authModeConfound && (
              <div className="banner-notice fail">
                <strong>인증 모드 혼란 변수 경고 (Auth-Mode Confound)</strong>:{" "}
                {estimateResult.authModeConfoundWarning}
              </div>
            )}
          </div>
        ) : (
          <div
            className={`banner-notice ${power.poweredFor05 ? "pass" : "warn"}`}
          >
            <span className="mono">
              Fisher 검정력 (Statistical Power): n={expRepeats}/arm (
              {power.estimatedRuns} runs/case) · min Fisher p ={" "}
              {power.minPValue}
              {power.poweredFor05
                ? " (p < 0.05 도달 가능)"
                : " (통계 검증은 n ≥ 4 권장)"}
            </span>
          </div>
        )}

        <div className="row-inline">
          <span className="type-micro muted">평가 성공 기준 (Criteria)</span>
          <HelpTip
            title="사전 잠금 성공 기준 (Criteria)"
            body="실험을 시작하기 전에 '어떤 조건을 만족해야 B 버전을 채택할지' 미리 선언합니다. 시작 시 불변으로 잠겨 사후 끼워맞추기(HARKing)를 방지합니다."
            impact="비어 있으면 실험을 생성할 수 없으며, 실험 리포트와 플레이북의 판정 근거로 영구 기록됩니다."
            align="left"
          />
        </div>
        <textarea
          className="textarea-control"
          aria-label="Mandatory locked evaluation criteria"
          placeholder="Required criteria (locked immutable on start, e.g. B wins on all target cases with zero regression)..."
          value={expCriteria}
          onChange={(e) => setExpCriteria(e.target.value)}
        />
        {expError && <div className="banner-notice fail">{expError}</div>}

        <button
          type="submit"
          className="btn btn-primary"
          disabled={
            externalDisabled || versions.length < 2 || cases.length === 0
          }
          title={
            externalDisabled
              ? "External runners disabled in Local / Keyless mode (switch to Ollama or add key in Settings)"
              : versions.length < 2
                ? "Create at least 2 versions before creating an A/B experiment"
                : cases.length === 0
                  ? "Add at least 1 test case first"
                  : "Create controlled experiment draft"
          }
        >
          <span>Create Controlled Experiment</span>
        </button>
      </form>
    </div>
  );

  // ==================== MODE 1: EDITOR (⌘1) ====================
  if (mode === "editor") {
    const canExecuteNow =
      !runBusy &&
      !externalDisabled &&
      (Boolean(selectedScenarioId) || Boolean(testInput.trim()));

    const runButtonLabel = runBusy
      ? `실행 중... (${selectedRunner} · ${selectedModel})`
      : hasUnsavedChanges || !activeVersion
        ? `▶ 현재 내용 저장 후 바로 실행 (${selectedRunner} · ${selectedModel})`
        : `▶ 지금 실행 (${selectedRunner} · ${selectedModel})`;

    const runStatusBadge = effectiveLastRun
      ? formatRunStatusBadge(effectiveLastRun.status)
      : null;

    return (
      <div className="main-stage" data-testid="editor-studio-view">
        {workflowBar}

        {/* Compact Editor Header */}
        <div className="stage-header editor-studio-header">
          <div className="stage-header-group minw-0">
            <span
              className="badge-mono editor-role-badge"
              data-zone="editor"
            >
              Editor · 프롬프트/스킬 작성 &amp; 즉시 실행
            </span>
            <h2 className="type-heading editor-title-truncate">
              {project.name} / {currentFilePath}
            </h2>
            {hasUnsavedChanges ? (
              <span
                className="editor-dirty-badge"
                data-testid="editor-dirty-badge"
              >
                <span className="dot dot-warn" />
                <span>미저장 수정됨</span>
              </span>
            ) : (
              <span className="type-micro mono muted">
                {activeVersion?.id.slice(0, 8) ?? "new"} · 저장됨
              </span>
            )}
          </div>

          <div className="stage-header-group editor-toolbar-actions">
            <button
              type="button"
              className={`btn btn-sm${optimizeOpen ? " btn-primary" : ""}`}
              data-testid="toggle-optimize-panel-btn"
              onClick={() => setOptimizeOpen((v) => !v)}
            >
              <IconSparkles size={13} />
              <span>✨ AI로 개선안 생성 (v1 → v2)</span>
            </button>
            <button
              type="button"
              className="btn btn-sm"
              onClick={onOpenImportVersion}
            >
              <span>Import</span>
            </button>
            <input
              type="text"
              className="input-control select-compact mono editor-version-label-input"
              aria-label="New immutable version label"
              value={versionLabel}
              onChange={(e) => setVersionLabel(e.target.value)}
              placeholder="v2-edit"
            />
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={saveBusy}
              onClick={() => void handleSaveAllFiles()}
            >
              {hasUnsavedChanges && <span className="dot dot-warn" />}
              <span>{saveBusy ? "Saving..." : "Save Version"}</span>
            </button>
          </div>
        </div>

        {/* 2-Column Split Studio: Authoring (Left) + Immediate Test Run Console (Right) */}
        <div className="stage-scroll">
          <div className="editor-studio-grid">
            {/* LEFT COLUMN: Prompt / Skill Authoring */}
            <div className="editor-author-col stack-md minw-0">
              {/* File tabs + Add File + Installed Linter/Formatter quick buttons */}
              <div className="row-between editor-filebar">
                <div className="row-inline minw-0">
                  {Object.keys(draftFiles).map((path) => (
                    <button
                      key={path}
                      type="button"
                      className={`filter-chip mono${currentFilePath === path ? " active" : ""}`}
                      onClick={() => onSelectFile(path)}
                    >
                      {path}
                    </button>
                  ))}
                  <input
                    type="text"
                    className="input-control select-compact mono editor-add-file-input"
                    aria-label="Add relative file path"
                    placeholder="+ prompt.md"
                    value={newFileName}
                    onChange={(e) => setNewFileName(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={!newFileName.trim()}
                    onClick={() => {
                      const p = newFileName.trim().replace(/^\/+/, "");
                      if (!p || p.includes("..") || p.startsWith("private/"))
                        return;
                      setDraftFiles((prev) => ({ ...prev, [p]: prev[p] ?? "" }));
                      onSelectFile(p);
                      setNewFileName("");
                    }}
                  >
                    <span>+ Add File</span>
                  </button>
                </div>

                {activeLinters.length > 0 && (
                  <div className="row-inline">
                    <HelpTip
                      title="플러그인 린터 / 포매터"
                      body="승인된 로컬 플러그인을 실행해 프롬프트 구조·모호한 표현·금지 패턴을 정적 검사(Lint)하거나 문서를 일관된 서식으로 정리(Format)합니다."
                      impact="결정론적 검사로 LLM 비용이 들지 않으며, 제안된 수정은 검토 후 새 불변 버전으로 저장할 수 있습니다."
                      align="right"
                    />
                    {activeLinters.map((plg) => (
                      <React.Fragment key={plg.installId}>
                        {plg.extensionPoints.includes("linter") && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() =>
                              void onInvokeEditorPlugin(
                                plg.installId,
                                "linter/check",
                                fileEntries,
                              )
                            }
                          >
                            <span>Lint: {plg.name}</span>
                          </button>
                        )}
                        {plg.extensionPoints.includes("formatter") && (
                          <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() =>
                              void onInvokeEditorPlugin(
                                plg.installId,
                                "formatter/format",
                                fileEntries,
                              ).then((res) => {
                                const edits = Array.isArray(res?.edits)
                                  ? (res.edits as {
                                      file?: string;
                                      range: {
                                        start: {
                                          line: number;
                                          character: number;
                                        };
                                        end: {
                                          line: number;
                                          character: number;
                                        };
                                      };
                                      newText: string;
                                    }[])
                                  : [];
                                if (edits.length > 0) {
                                  setDraftFiles((prev) => ({
                                    ...prev,
                                    [currentFilePath]: applyLSPTextEdits(
                                      prev[currentFilePath] ?? "",
                                      edits,
                                    ),
                                  }));
                                }
                              })
                            }
                          >
                            <span>Format: {plg.name}</span>
                          </button>
                        )}
                      </React.Fragment>
                    ))}
                  </div>
                )}
              </div>

              {/* Authoring Format Hint */}
              <div className="editor-author-hint type-micro">
                <span>
                  일반 프롬프트는 그대로 작성하면 시스템 지침으로 자동 주입됩니다.
                  Claude/Antigravity 스킬은 상단에{" "}
                  <span className="mono">--- name / description ---</span>{" "}
                  frontmatter를 사용하세요.
                </span>
              </div>

              {/* CodeMirror 6 Host */}
              <div className="sandbox-frame-wrap editor-cm-wrap">
                <div className="sandbox-frame-head">
                  <span>
                    {currentFilePath} · CodeMirror 6 · Append-Only Immutable
                  </span>
                  <span>{currentDoc.split("\n").length} lines</span>
                </div>
                <div
                  ref={editorHostRef}
                  className="cm-host editor-cm-host"
                  data-testid="cm6-editor"
                />
              </div>

              {/* Collapsible AI Optimize (v1 -> v2) Diff Panel */}
              {optimizeOpen && (
                <section
                  className="ui-card stack-md optimize-panel"
                  data-testid="optimize-panel"
                  aria-label="AI 프롬프트 개선안 생성 패널"
                >
                  <div className="row-between">
                    <div className="row-inline">
                      <IconSparkles size={15} />
                      <h3 className="type-heading">
                        AI 프롬프트·스킬 최적화 (v1 → v2)
                      </h3>
                      <HelpTip
                        title="AI 최적화 (v1 → v2)"
                        body="현재 편집 중인 프롬프트 파일과 최근 실행 트레이스·실험 결과·공식 가이드를 근거로 AI 에이전트가 개선안을 제안합니다."
                        impact="원본 버전은 절대 수정되지 않으며, 자동 보안 스캔과 Unified Diff를 검토한 뒤 원클릭으로 새 버전(v2)을 저장합니다."
                        align="left"
                      />
                    </div>

                    <div className="row-inline">
                      <span className="mode-chip">
                        <IconAgent size={12} />
                        <strong>{selectedRunner}</strong>
                        <span>{selectedModel}</span>
                      </span>
                      {onOpenAgentCenter && (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={onOpenAgentCenter}
                        >
                          <span>변경</span>
                        </button>
                      )}
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() => setOptimizeOpen(false)}
                      >
                        <span>닫기</span>
                      </button>
                    </div>
                  </div>

                  {/* Quick-Goal Preset Chips */}
                  <div className="stack-xs">
                    <span className="type-micro muted">
                      빠른 개선 목표 프리셋 (대상 파일:{" "}
                      <span className="mono">{currentFilePath}</span>)
                    </span>
                    <div className="filter-group">
                      {OPTIMIZE_GOAL_PRESETS.map((preset) => (
                        <button
                          key={preset}
                          type="button"
                          className={`filter-chip${optimizeGoal === preset ? " active" : ""}`}
                          onClick={() => {
                            setOptimizeGoal(preset);
                            if (optimizeError) setOptimizeError(null);
                          }}
                        >
                          {preset}
                        </button>
                      ))}
                    </div>
                  </div>

                  <div className="stack-xs">
                    <label
                      htmlFor="optimize-goal-input"
                      className="type-micro muted"
                    >
                      구체적인 개선 목표
                    </label>
                    <textarea
                      id="optimize-goal-input"
                      className="textarea-control"
                      placeholder="예: 모호한 지시를 구체적인 단계로 나누고, 실패 시 JSON 오류 형식을 강제하도록 개선해 주세요."
                      value={optimizeGoal}
                      onChange={(e) => {
                        setOptimizeGoal(e.target.value);
                        if (optimizeError) setOptimizeError(null);
                      }}
                    />
                  </div>

                  <div className="row-between">
                    <div className="row-inline">
                      <label className="row-inline type-micro">
                        <input
                          type="checkbox"
                          checked={optimizeIncludeEvidence}
                          onChange={(e) =>
                            setOptimizeIncludeEvidence(e.target.checked)
                          }
                        />
                        <span>최근 실행 트레이스/가이드 근거 함께 전달</span>
                      </label>
                      {optimizeIncludeEvidence && effectiveOptimizeRunId && (
                        <span className="badge-mono">
                          run {effectiveOptimizeRunId.slice(0, 8)}
                        </span>
                      )}
                      {optimizeIncludeEvidence && effectiveOptimizeExpId && (
                        <span className="badge-mono">
                          exp {effectiveOptimizeExpId.slice(0, 8)}
                        </span>
                      )}
                      {optimizeAttachedRunId && (
                        <button
                          type="button"
                          className="btn btn-sm btn-ghost"
                          onClick={() => setOptimizeAttachedRunId(null)}
                        >
                          <span>첨부 해제</span>
                        </button>
                      )}
                    </div>

                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={
                        optimizeBusy ||
                        externalDisabled ||
                        !onOptimizeVersion ||
                        !activeVersion ||
                        !optimizeGoal.trim()
                      }
                      onClick={() => void handleRunOptimize()}
                    >
                      <IconSparkles size={13} />
                      <span>
                        {optimizeBusy
                          ? "AI 개선안 생성 중..."
                          : "AI 개선안 생성"}
                      </span>
                    </button>
                  </div>

                  {optimizeBusy && (
                    <div className="skeleton-stack" aria-busy="true">
                      <div className="type-micro muted">
                        {selectedRunner}/{selectedModel} 모델이 프롬프트와 실행
                        근거를 분석하고 있습니다...
                      </div>
                      <div className="skeleton-bar skeleton-bar-short" />
                      <div className="skeleton-bar" />
                      <div className="skeleton-bar skeleton-bar-med" />
                    </div>
                  )}

                  {optimizeError && (
                    <div className="banner-notice fail">{optimizeError}</div>
                  )}

                  {optimizeResult && !optimizeBusy && (
                    <div
                      className="stack-md hairline-row"
                      data-testid="optimize-result"
                    >
                      <div className="row-between">
                        <strong className="type-heading">
                          생성된 AI 개선안
                        </strong>
                        <span className="type-micro mono muted">
                          {optimizeResult.runner}/{optimizeResult.model} ·{" "}
                          {optimizeResult.latencyMs}ms ·{" "}
                          {optimizeResult.targetFile}
                        </span>
                      </div>

                      {optimizeResult.securityFindings.length > 0 && (
                        <div
                          className="banner-notice fail stack-sm"
                          role="alert"
                        >
                          <strong>
                            프롬프트 보안 스캔 경고 (
                            {optimizeResult.securityFindings.length}건)
                          </strong>
                          {optimizeResult.securityFindings.map((sf, idx) => (
                            <div key={idx} className="type-micro mono">
                              [{sf.severity}] {sf.rule} ({sf.file}:L{sf.line}) —{" "}
                              {sf.detail}
                            </div>
                          ))}
                        </div>
                      )}

                      <div className="stack-xs">
                        <span className="type-micro muted">요약 (Summary)</span>
                        <p className="prose">{optimizeResult.summary}</p>
                        <span className="type-micro muted">
                          개선 근거 (Rationale)
                        </span>
                        <p className="prose">{optimizeResult.rationale}</p>
                      </div>

                      {optimizeResult.expectedImprovements.length > 0 && (
                        <div className="stack-xs">
                          <span className="type-micro muted">기대 효과</span>
                          {optimizeResult.expectedImprovements.map(
                            (imp, idx) => (
                              <div key={idx} className="type-micro secondary">
                                • {imp}
                              </div>
                            ),
                          )}
                        </div>
                      )}

                      <div className="stack-xs">
                        <div className="row-between">
                          <span className="type-micro muted">
                            Unified Diff 미리보기 ({optimizeResult.targetFile})
                          </span>
                          <span className="type-micro mono muted">
                            {optimizeResult.diffLines.length} lines
                          </span>
                        </div>
                        <div
                          className="code-block optimize-diff-lines"
                          data-testid="optimize-diff-viewer"
                        >
                          {optimizeResult.diffLines.length > 0 ? (
                            optimizeResult.diffLines.map((line, idx) => {
                              const cls =
                                line.op === "add"
                                  ? "diff-add"
                                  : line.op === "remove"
                                    ? "diff-remove"
                                    : "diff-context";
                              const prefix =
                                line.op === "add"
                                  ? "+ "
                                  : line.op === "remove"
                                    ? "- "
                                    : "  ";
                              return (
                                <div key={idx} className={`diff-line ${cls}`}>
                                  {prefix}
                                  {line.text}
                                </div>
                              );
                            })
                          ) : (
                            <div className="diff-line diff-context">
                              {optimizeResult.proposedContent}
                            </div>
                          )}
                        </div>
                      </div>

                      <div className="row-between">
                        <div className="row-inline">
                          <input
                            type="text"
                            className="input-control select-compact mono editor-version-label-input"
                            aria-label="새 개선 버전 라벨"
                            value={optimizeSaveLabel}
                            onChange={(e) =>
                              setOptimizeSaveLabel(e.target.value)
                            }
                            placeholder="v2-ai-opt"
                          />
                          <button
                            type="button"
                            className="btn btn-primary"
                            disabled={optimizeSaveBusy}
                            onClick={() => void handleSaveOptimizedVersion()}
                          >
                            <span>
                              {optimizeSaveBusy
                                ? "새 버전 저장 중..."
                                : "이 개선안으로 새 버전(v2) 저장"}
                            </span>
                          </button>
                        </div>

                        {optimizeSaved && (
                          <button
                            type="button"
                            className="btn btn-primary"
                            onClick={handleJumpToPlaygroundCompare}
                          >
                            <span>
                              Playground에서 v1 vs v2 A/B 비교하기 →
                            </span>
                          </button>
                        )}
                      </div>

                      {optimizeSaved && (
                        <div className="banner-notice pass">
                          새 불변 버전이 저장되었습니다! 바로{" "}
                          <strong>Playground A/B 비교 실험실</strong>에서 v1 vs
                          v2를 비교해 보세요.
                        </div>
                      )}
                    </div>
                  )}
                </section>
              )}

              {/* Compact Inline Diagnostics & Candidate Fixes Strip */}
              <section className="ui-card stack-sm editor-diagnostics-strip">
                <div className="row-between">
                  <h3 className="type-heading">
                    정적 진단 &amp; 후보 수정 ({diagnostics.length})
                  </h3>
                  <span className="type-micro muted">
                    비용 0원 정적 검사 · 수정 적용 시 새 불변 버전 생성
                  </span>
                </div>

                {diagnostics.length === 0 ? (
                  <p className="type-micro muted">
                    구조적 오류나 린터 경고가 없습니다.
                  </p>
                ) : (
                  <div>
                    {diagnostics.map((d, idx) => (
                      <div
                        key={`${d.code}-${idx}`}
                        className="hairline-row stack-xs"
                      >
                        <div className="row-between">
                          <span className="row-inline">
                            <span
                              className={`dot ${d.severity === 1 ? "dot-fail" : "dot-warn"}`}
                            />
                            <strong className="mono type-micro">
                              {d.code}
                            </strong>
                            <span className="type-micro mono muted">
                              {d.file}:L{d.range.start.line + 1}:C
                              {d.range.start.character + 1}
                            </span>
                          </span>
                          {d.data?.evidence && (
                            <span className="type-micro mono secondary">
                              evidence: {d.data.evidence.level}
                            </span>
                          )}
                        </div>
                        <p className="type-micro secondary">{d.message}</p>
                        {d.data?.candidateFixes?.map((fix, fIdx) => (
                          <div key={fIdx} className="stack-xs">
                            {fix.securityFindings &&
                              fix.securityFindings.length > 0 && (
                                <div className="banner-notice fail">
                                  Security scan flagged{" "}
                                  {fix.securityFindings.length} finding(s):{" "}
                                  {fix.securityFindings
                                    .map((sf) => sf.rule)
                                    .join(", ")}
                                </div>
                              )}
                            <div className="row-between">
                              <span className="type-micro secondary">
                                {fix.title} — {fix.rationale}
                              </span>
                              <button
                                type="button"
                                className="btn btn-sm"
                                onClick={() =>
                                  void handleApplyCandidateFix(fix, d.code)
                                }
                              >
                                <span>후보 버전으로 적용</span>
                              </button>
                            </div>
                          </div>
                        ))}
                      </div>
                    ))}
                  </div>
                )}
              </section>
            </div>

            {/* RIGHT COLUMN: Immediate Test Run Console */}
            <aside
              className="editor-run-console stack-md minw-0"
              data-testid="editor-run-console"
              aria-label="즉시 테스트 실행 콘솔"
            >
              {/* Console Header */}
              <div className="editor-run-console-head row-between">
                <div className="row-inline minw-0">
                  <h3 className="type-heading">즉시 테스트 실행</h3>
                  <HelpTip
                    title="Editor 즉시 실행"
                    body="작성 중인 프롬프트나 스킬을 깨끗한 격리 슬롯(slot-k)에서 바로 실행해 AI 응답과 스킬 발동·도구 호출 트레이스를 확인합니다."
                    impact="미저장 수정이 있으면 새 불변 버전으로 자동 저장한 뒤 즉시 실행하며, 공식 A/B 판정 통계(Verdict)에는 영향을 주지 않습니다."
                    align="left"
                  />
                </div>
                <div className="row-inline">
                  <span className="mode-chip">
                    <IconAgent size={12} />
                    <strong>{selectedRunner}</strong>
                    <span>· {selectedModel}</span>
                  </span>
                  {onOpenAgentCenter && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={onOpenAgentCenter}
                    >
                      <span>변경</span>
                    </button>
                  )}
                </div>
              </div>

              {/* Step 1: Test User Input */}
              <div className="stack-xs">
                <div className="row-between">
                  <label
                    htmlFor="editor-test-input"
                    className="type-micro muted"
                  >
                    1. 테스트 입력 (User Message)
                  </label>
                  <span className="type-micro mono muted">⌘Enter 실행</span>
                </div>

                {scenarios.length > 0 && (
                  <select
                    aria-label="저장된 시나리오 선택 (선택사항)"
                    className="select-control select-compact mono"
                    value={selectedScenarioId}
                    onChange={(e) => setSelectedScenarioId(e.target.value)}
                  >
                    <option value="">직접 테스트 메시지 입력</option>
                    {scenarios.map((sc) => (
                      <option key={sc.id} value={sc.id}>
                        시나리오 리플레이: {sc.name} ({sc.turns.length}턴)
                      </option>
                    ))}
                  </select>
                )}

                {!selectedScenarioId && (
                  <>
                    <textarea
                      id="editor-test-input"
                      data-testid="editor-test-input"
                      className="textarea-control editor-test-textarea"
                      placeholder="이 프롬프트/스킬에게 시켜볼 테스트 요청을 입력하세요... (⌘Enter로 바로 실행)"
                      value={testInput}
                      onChange={(e) => setTestInput(e.target.value)}
                      onKeyDown={(e) => {
                        if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
                          e.preventDefault();
                          void handleEditorImmediateRun();
                        }
                      }}
                    />

                    {/* Quick-fill suggestion & saved case chips */}
                    <div
                      className="quick-fill-chips"
                      aria-label="빠른 테스트 입력 채우기"
                    >
                      <button
                        type="button"
                        className="filter-chip quick-fill-chip"
                        onClick={() => {
                          setSelectedScenarioId("");
                          setTestInput(smartSuggestion.message);
                        }}
                      >
                        ✨ {smartSuggestion.label}
                      </button>
                      {casesWithMessage.slice(0, 4).map((c) => (
                        <button
                          key={c.id}
                          type="button"
                          className="filter-chip quick-fill-chip mono"
                          title={c.message ?? ""}
                          onClick={() => {
                            setSelectedScenarioId("");
                            setTestInput(c.message ?? "");
                          }}
                        >
                          케이스: {c.name}
                        </button>
                      ))}
                    </div>
                  </>
                )}
              </div>

              {/* Step 2: UNMISTAKABLE Primary Run CTA (NO hidden blocking checkbox!) */}
              <div className="stack-xs">
                <button
                  type="button"
                  className="btn btn-primary editor-run-cta"
                  data-testid="editor-run-btn"
                  disabled={!canExecuteNow}
                  onClick={() => void handleEditorImmediateRun()}
                >
                  {runBusy && (
                    <span className="editor-run-spinner" aria-hidden="true" />
                  )}
                  <span>{runButtonLabel}</span>
                </button>

                {!selectedScenarioId && !testInput.trim() && !externalDisabled && (
                  <p className="type-micro muted">
                    위 입력창에 테스트 메시지를 입력하거나 추천 칩을 클릭하면 바로
                    실행할 수 있습니다.
                  </p>
                )}

                {externalDisabled && (
                  <div className="banner-notice warn">
                    Local / Keyless 모드입니다. Ollama로 전환하거나{" "}
                    <strong>에이전트 변경</strong>에서 인증을 설정해 주세요.
                  </div>
                )}

                {runError && (
                  <div className="banner-notice fail">{runError}</div>
                )}

                {/* Subtle compact footer row: cost cap + isolated slot + data class */}
                <div className="editor-run-meta row-between type-micro muted">
                  <label className="row-inline mono">
                    <span>상한 $</span>
                    <input
                      type="text"
                      aria-label="즉시 실행 비용 상한 (USD)"
                      className="select-control select-compact mono editor-cost-input"
                      value={runCostCap}
                      onChange={(e) => setRunCostCap(e.target.value)}
                    />
                    <HelpTip
                      title="즉시 테스트 실행 비용 상한"
                      body="단일 테스트 실행에서 허용되는 최대 예상 비용($)입니다. 클릭 시 선택된 AI 에이전트로 격리 실행이 시작됩니다."
                      impact="상한을 초과하는 호출을 사전에 차단하며, 실행 이력은 로컬에 Append-Only로 기록됩니다."
                      align="left"
                    />
                  </label>
                  <span className="mono">
                    격리 슬롯에서 실행 · 데이터 등급: {project.dataClass}
                  </span>
                </div>
              </div>

              {/* Step 3: Live Execution Result & Next-Step Actions */}
              <div
                className="editor-run-result stack-sm"
                data-testid="editor-run-result"
              >
                <div className="row-between">
                  <span className="type-micro muted">
                    2. 실행 결과 &amp; 트레이스
                  </span>
                  {effectiveLastRun && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() => void onInspectRun(effectiveLastRun.runId)}
                    >
                      <span>우측 Context/Artifacts 보기</span>
                    </button>
                  )}
                </div>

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
                    <p className="type-micro secondary">
                      위 입력창에 테스트 메시지를 넣고{" "}
                      <strong>&apos;▶ 지금 실행&apos;</strong>을 누르면, 실제 AI
                      에이전트의 응답과 스킬 활성화·도구 호출 트레이스가 바로
                      여기에 표시됩니다.
                    </p>
                    <p className="type-micro muted">
                      수정 중인 프롬프트도 별도로 저장 버튼을 누르지 않고 한 번에
                      자동 저장 후 실행됩니다.
                    </p>
                    <p className="type-micro muted">
                      실행이 끝나면 결과 기반으로 AI 개선안(v2)을 만들거나
                      Playground A/B 비교로 이어갈 수 있습니다.
                    </p>
                  </div>
                ) : (
                  <div className="ui-card stack-sm">
                    {/* Status Header */}
                    <div className="row-between type-micro mono">
                      <span
                        className={`badge-mono ${runStatusBadge?.tone ?? ""}`}
                      >
                        {runStatusBadge?.label} ·{" "}
                        {effectiveLastRun.runId.slice(0, 8)}
                      </span>
                      <span className="muted">
                        {selectedRunner}/{selectedModel} ·{" "}
                        {effectiveLastRun.tokensIn}/{effectiveLastRun.tokensOut}{" "}
                        tok · {effectiveLastRun.durationMs}ms · $
                        {effectiveLastRun.costUsd.toFixed(4)}
                      </span>
                    </div>

                    {effectiveLastRun.envFailureReason && (
                      <div className="banner-notice warn">
                        환경 오류: {effectiveLastRun.envFailureReason}
                      </div>
                    )}

                    {/* Agent Reply */}
                    <div className="stack-xs">
                      <span className="type-micro muted">
                        AI 최종 응답 (Agent Reply)
                      </span>
                      <pre className="code-block editor-reply-box">
                        {effectiveLastRun.finalReply || "(응답 없음)"}
                      </pre>
                    </div>

                    {/* Trace Steps */}
                    <div className="stack-xs">
                      <span className="type-micro muted">
                        실행 트레이스 요약 ({effectiveLastRun.steps.length} steps)
                      </span>
                      {effectiveLastRun.steps.length === 0 ? (
                        <span className="type-micro muted">
                          세부 도구/스킬 호출 스텝이 기록되지 않았습니다.
                        </span>
                      ) : (
                        <div className="editor-trace-list">
                          {effectiveLastRun.steps.map((st) => (
                            <button
                              key={st.stepSeq}
                              type="button"
                              className="editor-trace-step-btn"
                              onClick={() =>
                                void onInspectRun(effectiveLastRun.runId)
                              }
                            >
                              <div className="row-between">
                                <span className="row-inline minw-0">
                                  <span
                                    className={`badge-mono${st.isError ? " fail" : ""}`}
                                  >
                                    {st.kind}
                                  </span>
                                  <strong className="type-micro">
                                    #{st.stepSeq} {st.title}
                                  </strong>
                                </span>
                                <span className="mono type-micro muted">
                                  T{st.turnSeq} · {st.durationMs}ms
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

                    {/* 3 Immediate Next-Step CTAs */}
                    <div className="editor-next-ctas">
                      <button
                        type="button"
                        className="btn btn-sm btn-primary"
                        onClick={() =>
                          handleOpenOptimizeFromRun(effectiveLastRun)
                        }
                      >
                        <IconSparkles size={12} />
                        <span>✨ 이 결과로 AI 개선안 만들기</span>
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm"
                        onClick={handleJumpToPlaygroundCompare}
                      >
                        <span>⚖️ Playground에서 A/B 비교</span>
                      </button>
                      {onQuickSavePlaybookNote && (
                        <button
                          type="button"
                          className="btn btn-sm"
                          onClick={() =>
                            handleOpenQuickNoteFromRun(effectiveLastRun)
                          }
                        >
                          <IconPlaybook size={12} />
                          <span>📌 플레이북에 저장</span>
                        </button>
                      )}
                    </div>

                    {quickNoteFeedback && (
                      <div className="banner-notice pass">
                        {quickNoteFeedback}
                      </div>
                    )}

                    {/* Quick Save to Playbook Inline Form */}
                    {quickNoteOpen && onQuickSavePlaybookNote && (
                      <form
                        className="ui-card stack-sm"
                        onSubmit={(e) => void handleSubmitQuickPlaybookNote(e)}
                      >
                        <div className="row-between">
                          <strong className="type-micro">
                            플레이북에 빠른 인사이트 기록
                          </strong>
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost"
                            onClick={() => setQuickNoteOpen(false)}
                          >
                            <span>닫기</span>
                          </button>
                        </div>
                        <div className="filter-group">
                          {QUICK_NOTE_CATEGORIES.map((cat) => (
                            <button
                              key={cat.id}
                              type="button"
                              className={`filter-chip${
                                quickNoteCategory === cat.id ? " active" : ""
                              }`}
                              onClick={() => setQuickNoteCategory(cat.id)}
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
                          onChange={(e) => setQuickNoteTitle(e.target.value)}
                          placeholder="관찰한 핵심 인사이트 제목"
                        />
                        <textarea
                          className="textarea-control"
                          aria-label="빠른 플레이북 노트 내용"
                          value={quickNoteBody}
                          onChange={(e) => setQuickNoteBody(e.target.value)}
                          placeholder="재현 조건과 다음 개선 아이디어를 기록하세요..."
                        />
                        <div className="row-between">
                          <span className="type-micro mono muted">
                            run {effectiveLastRun.runId.slice(0, 8)}에 연결
                          </span>
                          <button
                            type="submit"
                            className="btn btn-sm btn-primary"
                            disabled={
                              quickNoteBusy ||
                              !quickNoteTitle.trim() ||
                              !quickNoteBody.trim()
                            }
                          >
                            <span>
                              {quickNoteBusy ? "저장 중..." : "플레이북에 저장"}
                            </span>
                          </button>
                        </div>
                      </form>
                    )}

                    {/* Multi-Turn Follow-up & Save as Scenario */}
                    <div className="hairline-row stack-xs">
                      <div className="row-between">
                        <span className="type-micro muted">
                          이어서 대화 (Multi-Turn · {conversationTurns.length}{" "}
                          msgs)
                        </span>
                        {conversationTurns.length > 0 && (
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost"
                            onClick={() => setConversationTurns([])}
                          >
                            <span>대화 초기화</span>
                          </button>
                        )}
                      </div>
                      {conversationTurns.length > 0 ? (
                        <div className="editor-turns-preview">
                          {conversationTurns.map((t, idx) => (
                            <div key={idx} className="editor-turn-row">
                              <span className="badge-mono">{t.role}</span>
                              <span className="type-micro secondary editor-turn-text">
                                {t.content}
                              </span>
                            </div>
                          ))}
                        </div>
                      ) : (
                        <span className="type-micro muted">
                          위 입력창에 후속 질문을 넣고 다시 실행하면 멀티턴
                          대화가 이어집니다.
                        </span>
                      )}

                      <div className="row-inline">
                        <input
                          type="text"
                          className="input-control select-compact mono editor-scenario-input"
                          aria-label="멀티턴 시나리오 이름"
                          value={scenarioName}
                          onChange={(e) => setScenarioName(e.target.value)}
                          placeholder="multi-turn-scenario-1"
                        />
                        <button
                          type="button"
                          className="btn btn-sm"
                          disabled={
                            conversationTurns.filter((t) => t.role === "user")
                              .length === 0 && !testInput.trim()
                          }
                          onClick={() => {
                            const userTurns = conversationTurns.filter(
                              (t) => t.role === "user",
                            );
                            const turnsToSave =
                              userTurns.length > 0
                                ? userTurns
                                : [{ role: "user", content: testInput.trim() }];
                            void onSaveScenario(
                              scenarioName.trim() || "scenario",
                              turnsToSave,
                              effectiveLastRun?.runId,
                            ).then(() => {
                              setScenarioSavedNotice(
                                `시나리오 '${scenarioName.trim() || "scenario"}'를 저장했습니다.`,
                              );
                            });
                          }}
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
                  </div>
                )}
              </div>
            </aside>
          </div>
        </div>
      </div>
    );
  }

  // ==================== MODE 2: PLAYGROUND (⌘2) — A/B 비교 테스트 & 디버깅 실험실 ====================
  const canStartQuickAB =
    !qcBusy &&
    !externalDisabled &&
    Boolean(onQuickCompare) &&
    versions.length >= 2 &&
    Boolean(qcAVersionId) &&
    Boolean(qcBVersionId) &&
    qcAVersionId !== qcBVersionId &&
    Boolean(qcPrompt.trim()) &&
    Boolean(qcCriteria.trim());

  return (
    <div className="main-stage" data-testid="playground-ab-lab">
      {workflowBar}

      {/* Playground A/B Lab Header */}
      <div className="stage-header ab-lab-header">
        <div className="stage-header-group minw-0">
          <span
            className="badge-mono editor-role-badge"
            data-zone="playground"
          >
            Playground · A/B 실험실
          </span>
          <h2 className="type-heading">
            Playground · A/B 비교 테스트 &amp; 디버깅 실험실
          </h2>
          <HelpTip
            title="Playground vs Editor vs Timeline"
            body="Editor(⌘1)는 프롬프트·스킬을 작성하고 즉시 단독 테스트 실행하는 공간입니다. Playground(⌘2)는 두 버전(v1 vs v2)을 동일한 입력으로 A/B 비교 실험하고 테스트 케이스·시나리오를 관리하는 실험실입니다."
            impact="비교 실험을 시작하면 Timeline(⌘3)에서 Synced Diff, 첫 행동 분기점(First Divergence), 9-세그먼트 Context Ledger 및 통계 판정을 심층 디버깅할 수 있습니다."
            align="left"
          />
          <span className="type-micro mono muted">
            {project.name} · {versions.length} versions · {experiments.length}{" "}
            experiments
          </span>
        </div>

        <div className="stage-header-group">
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => onModeChange("editor")}
          >
            <span>← Editor에서 프롬프트 수정/단독 실행</span>
          </button>
        </div>
      </div>

      <div className="stage-scroll stack-md">
        {/* Guiding Banner when < 2 versions */}
        {versions.length < 2 && (
          <section
            className="ui-card stack-sm ab-need-v2-banner"
            data-testid="playground-need-v2-banner"
          >
            <div className="row-between">
              <div className="stack-xs">
                <strong className="type-heading">
                  A/B 비교를 하려면 최소 2개의 버전(v1, v2)이 필요합니다
                </strong>
                <p className="prose">
                  Editor에서 프롬프트를 수정하거나{" "}
                  <strong>&apos;✨ AI로 개선안 생성&apos;</strong>으로 v2를
                  먼저 만들어 주세요.
                </p>
              </div>
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => {
                  setOptimizeOpen(true);
                  onModeChange("editor");
                }}
              >
                <IconSparkles size={13} />
                <span>Editor로 이동해서 v2 만들기 →</span>
              </button>
            </div>
          </section>
        )}

        {/* SECTION 1: 1-Click v1 vs v2 A/B Compare Runner */}
        <section
          ref={quickCompareRef}
          className="ui-card stack-md quick-compare-card"
          data-testid="playground-ab-runner"
          aria-label="1-Click v1 vs v2 A/B 비교 실행기"
        >
          <div className="row-between">
            <div className="row-inline">
              <IconSparkles size={15} />
              <h3 className="type-heading">
                1-Click v1 vs v2 A/B 비교 실행기
              </h3>
              <HelpTip
                title="1-Click A/B 비교 실행"
                body="Arm A(기준 버전)와 Arm B(후보 버전)에 동일한 테스트 프롬프트를 인터리빙 실행해 통과율·응답 차이·행동 분기점을 한 번에 비교합니다."
                impact="실행 즉시 A/B 실험이 생성·시작되며 Timeline 심층 디버깅 화면으로 자동 이동합니다."
                align="left"
              />
            </div>

            <div className="row-inline">
              <span className="mode-chip">
                <IconAgent size={12} />
                <strong>{selectedRunner}</strong>
                <span>
                  · {selectedModel} · {selectedMode}
                </span>
              </span>
              {onOpenAgentCenter && (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={onOpenAgentCenter}
                >
                  <span>변경</span>
                </button>
              )}
            </div>
          </div>

          <form
            className="stack-md"
            onSubmit={(e) => void handleLaunchQuickCompare(e)}
          >
            {/* Side-by-Side Arm A vs Arm B Selectors */}
            <div className="ab-arm-pair">
              <div className="ab-arm-box stack-xs">
                <div className="row-between">
                  <span className="badge-mono">Arm A (Base)</span>
                  <span className="type-micro mono muted">
                    {summarizeVersionFiles(qcAVersion)}
                  </span>
                </div>
                <select
                  aria-label="Arm A (Base) version"
                  className="select-control mono"
                  value={qcAVersionId}
                  onChange={(e) => setQcAVersionId(e.target.value)}
                >
                  {versions.map((v, i) => (
                    <option key={v.id} value={v.id}>
                      {versionDisplayLabel(v, i)} ({v.id.slice(0, 6)})
                    </option>
                  ))}
                </select>
              </div>

              <div className="ab-arm-box stack-xs">
                <div className="row-between">
                  <span className="badge-mono pass">Arm B (Candidate)</span>
                  <span className="type-micro mono muted">
                    {summarizeVersionFiles(qcBVersion)}
                  </span>
                </div>
                <select
                  aria-label="Arm B (Candidate) version"
                  className="select-control mono"
                  value={qcBVersionId}
                  onChange={(e) => setQcBVersionId(e.target.value)}
                >
                  {versions.map((v, i) => (
                    <option key={v.id} value={v.id}>
                      {versionDisplayLabel(v, i)} ({v.id.slice(0, 6)})
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {/* Test Prompt + Success Criteria */}
            <div className="split-2">
              <div className="stack-xs minw-0">
                <label htmlFor="qc-prompt-input" className="type-micro muted">
                  테스트 프롬프트 (Arm A / B 동일 입력)
                </label>
                <textarea
                  id="qc-prompt-input"
                  className="textarea-control"
                  value={qcPrompt}
                  onChange={(e) => setQcPrompt(e.target.value)}
                  placeholder="Arm A와 Arm B에 동일하게 실행할 사용자 요청..."
                />
                {casesWithMessage.length > 0 && (
                  <div
                    className="quick-fill-chips"
                    aria-label="저장된 케이스로 프롬프트 채우기"
                  >
                    {casesWithMessage.slice(0, 5).map((c) => (
                      <button
                        key={c.id}
                        type="button"
                        className="filter-chip quick-fill-chip mono"
                        title={c.message ?? ""}
                        onClick={() => setQcPrompt(c.message ?? "")}
                      >
                        케이스: {c.name}
                      </button>
                    ))}
                  </div>
                )}
              </div>

              <div className="stack-xs minw-0">
                <div className="row-inline">
                  <label
                    htmlFor="qc-criteria-input"
                    className="type-micro muted"
                  >
                    성공 기준 (Criteria)
                  </label>
                  <HelpTip
                    title="비교 성공 기준 (Criteria)"
                    body="두 버전 중 어느 쪽이 더 나은지 판단할 사전 잠금 기준입니다. 실험 시작 시 불변으로 기록되어 객관적인 판정 기준이 됩니다."
                    impact="실험 결과 리포트 및 플레이북 승률 기록에 기준이 함께 남습니다."
                    align="left"
                  />
                </div>
                <textarea
                  id="qc-criteria-input"
                  className="textarea-control"
                  value={qcCriteria}
                  onChange={(e) => setQcCriteria(e.target.value)}
                  placeholder="예: 출력 형식을 지키고 누락 없이 정확한 결과를 반환해야 함"
                />
              </div>
            </div>

            {/* Repeats + Fisher Power + Cost Cap */}
            <div className="row-between">
              <div className="row-inline">
                <span className="type-micro mono muted">반복:</span>
                <div
                  className="filter-group"
                  role="radiogroup"
                  aria-label="A/B 비교 반복 횟수"
                >
                  {QUICK_COMPARE_REPEAT_OPTIONS.map((opt) => (
                    <button
                      key={opt.value}
                      type="button"
                      role="radio"
                      aria-checked={qcRepeats === opt.value}
                      className={`filter-chip mono${qcRepeats === opt.value ? " active" : ""}`}
                      onClick={() => setQcRepeats(opt.value)}
                    >
                      {opt.label}
                    </button>
                  ))}
                </div>
                <span
                  className={`badge-mono ${qcPower.poweredFor05 ? "pass" : "warn"}`}
                >
                  총 {qcPower.estimatedRuns} runs · Fisher min p ={" "}
                  {qcPower.minPValue}
                </span>
              </div>

              <label className="row-inline type-micro mono">
                <span>비용 상한 ($):</span>
                <HelpTip
                  title="비교 실험 비용 상한 (Cost Cap)"
                  body="누적 비용이 상한을 넘으면 즉시 paused_cost_cap 상태로 일시 정지해 과금을 방지합니다."
                  impact="필요 시 아래 실험 목록에서 상한을 높여 Resume 할 수 있습니다."
                  align="right"
                />
                <input
                  type="text"
                  className="select-control select-compact mono editor-cost-input"
                  value={qcCostCap}
                  onChange={(e) => setQcCostCap(e.target.value)}
                />
              </label>
            </div>

            {qcError && <div className="banner-notice fail">{qcError}</div>}
            {qcLastResult && (
              <div className="banner-notice pass row-between">
                <span>
                  비교 실험 시작됨 ({qcLastResult.experimentId.slice(0, 8)} ·{" "}
                  {qcLastResult.status} · n={qcLastResult.repeats})
                </span>
                {onNavigateToExperiment && (
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() =>
                      onNavigateToExperiment(qcLastResult.experimentId)
                    }
                  >
                    <span>🔍 타임라인 &amp; Diff 열기 →</span>
                  </button>
                )}
              </div>
            )}

            {/* UNMISTAKABLE Primary CTA — NO confusing extra checkbox lock! */}
            <div className="stack-xs">
              <button
                type="submit"
                className="btn btn-primary editor-run-cta"
                data-testid="playground-start-ab-btn"
                disabled={!canStartQuickAB}
              >
                <span>
                  {qcBusy
                    ? `A/B 비교 실험 생성 및 시작 중... (${selectedRunner} · ${selectedModel})`
                    : "▶ A/B 비교 실험 시작 (Arm A vs Arm B) → 타임라인 디버깅"}
                </span>
              </button>
              <div className="row-between type-micro muted">
                <span className="mono">
                  실행 확인: {selectedRunner}/{selectedModel} ({selectedMode}) ·
                  총 {qcPower.estimatedRuns}회 격리 실행 · 비용 상한 $
                  {qcCostCap}
                </span>
                {externalDisabled && (
                  <span className="mono">
                    Local / Keyless 모드에서는 Ollama 또는 API 키 설정 필요
                  </span>
                )}
              </div>
            </div>
          </form>
        </section>

        {/* SECTION 2: A/B Experiments List & Comparison Debugging */}
        <section
          className="stack-sm"
          data-testid="playground-experiments-list"
          aria-label="A/B 실험 목록 및 비교 결과 디버깅"
        >
          <div className="row-between">
            <h3 className="type-heading">
              A/B 실험 목록 &amp; 비교 결과 디버깅 ({experiments.length})
            </h3>
            <span className="type-micro muted">
              실험을 열어 Synced Diff, 행동 분기점, Context Ledger, Blind Vote를
              확인하세요.
            </span>
          </div>

          {experiments.length === 0 ? (
            <div className="empty-state-box">
              <p className="prose">
                아직 실행된 A/B 실험이 없습니다. 위 1-Click 비교 실행기에서 Arm
                A와 Arm B를 선택해 첫 비교 실험을 시작해 보세요.
              </p>
            </div>
          ) : (
            <div className="ab-experiment-grid">
              {experiments.map((exp) => {
                const nextCap =
                  resumeCapByExp[exp.id] ??
                  String(Number((exp.costCap * 2 || 1).toFixed(2)));
                const statusTone = formatExperimentStatusTone(exp.status);
                return (
                  <article
                    key={exp.id}
                    className="ui-card ab-experiment-card stack-sm"
                  >
                    <div className="row-between">
                      <strong className="type-heading">{exp.name}</strong>
                      <span className={`badge-mono ${statusTone}`}>
                        {exp.status} · {exp.completedRuns}/{exp.totalRuns}
                      </span>
                    </div>

                    <div className="row-between type-micro mono muted">
                      <span>
                        A: {resolveVersionLabel(versions, exp.aVersionId)} vs B:{" "}
                        {resolveVersionLabel(versions, exp.bVersionId)}
                      </span>
                      <span>
                        {exp.runner}/{exp.model} · n={exp.repeats}
                      </span>
                    </div>

                    <div className="row-between type-micro mono muted">
                      <span>
                        비용: ${exp.spentUsd.toFixed(4)} / $
                        {exp.costCap.toFixed(2)}
                      </span>
                      {exp.verdicts.length > 0 && (
                        <span className="row-inline">
                          {exp.verdicts.slice(0, 2).map((v) => (
                            <span
                              key={`${v.caseId}:${v.graderId}`}
                              className={`badge-mono ${
                                v.result === "B wins" || v.result === "A wins"
                                  ? "pass"
                                  : v.result === "Hold" ||
                                      v.result === "Tie, unstable"
                                    ? "warn"
                                    : ""
                              }`}
                            >
                              {v.result} (p={v.fisherP.toFixed(3)})
                            </span>
                          ))}
                        </span>
                      )}
                    </div>

                    <div className="row-between">
                      <div className="row-inline">
                        {(exp.status === "draft" || exp.status === "ready") && (
                          <button
                            type="button"
                            className="btn btn-sm btn-primary"
                            disabled={externalDisabled}
                            onClick={() => void onStartExperiment(exp.id)}
                          >
                            <span>▶ Start</span>
                          </button>
                        )}
                        {exp.status === "paused_cost_cap" && (
                          <>
                            <input
                              type="text"
                              className="input-control select-compact mono editor-cost-input"
                              aria-label="New cost cap USD"
                              value={nextCap}
                              onChange={(e) =>
                                setResumeCapByExp((prev) => ({
                                  ...prev,
                                  [exp.id]: e.target.value,
                                }))
                              }
                            />
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              onClick={() =>
                                void onResumeExperiment(
                                  exp.id,
                                  Number.parseFloat(nextCap) || exp.costCap + 1,
                                )
                              }
                            >
                              <span>Resume (상한 상향)</span>
                            </button>
                          </>
                        )}
                        {(exp.status === "running" ||
                          exp.status === "paused_cost_cap") && (
                          <button
                            type="button"
                            className="btn btn-sm btn-danger"
                            onClick={() => void onCancelExperiment(exp.id)}
                          >
                            <span>Cancel</span>
                          </button>
                        )}
                      </div>

                      {onNavigateToExperiment && (
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          onClick={() => onNavigateToExperiment(exp.id)}
                        >
                          <span>🔍 타임라인 &amp; Diff 심층 디버깅 열기 →</span>
                        </button>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* SECTION 3: Test Cases, Multi-Turn Scenarios & Advanced Experiment Builder */}
        <section
          className="split-2 ab-section-split"
          aria-label="테스트 케이스, 멀티턴 시나리오 및 고급 실험 빌더"
        >
          {/* Left: Reusable Test Cases & Deterministic Graders */}
          <div className="ui-card stack-md minw-0">
            <div className="row-between">
              <h3 className="type-heading">
                테스트 케이스 &amp; 채점기 ({cases.length})
              </h3>
              <span className="type-micro muted">불변 테스트 케이스</span>
            </div>

            {cases.length > 0 && (
              <div className="stack-xs">
                {cases.map((c) => (
                  <div key={c.id} className="hairline-row row-between">
                    <div className="stack-xs minw-0">
                      <strong className="type-micro mono">{c.name}</strong>
                      {c.message && (
                        <span className="type-micro muted editor-turn-text">
                          {c.message}
                        </span>
                      )}
                    </div>
                    {c.message && (
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() => setQcPrompt(c.message ?? "")}
                      >
                        <span>A/B에 채우기</span>
                      </button>
                    )}
                  </div>
                ))}
              </div>
            )}

            <form
              className="stack-sm"
              onSubmit={(e) => {
                e.preventDefault();
                if (!newCaseName.trim()) return;
                if (!newCaseMessage.trim() && !newCaseScenarioId) return;
                setCaseBusy(true);
                void onCreateCase({
                  name: newCaseName.trim(),
                  message: newCaseScenarioId
                    ? undefined
                    : newCaseMessage.trim(),
                  scenarioId: newCaseScenarioId || undefined,
                  files: newCaseFilePath.trim()
                    ? [
                        {
                          path: newCaseFilePath.trim(),
                          content: newCaseFileContent,
                        },
                      ]
                    : undefined,
                  graders: graders.length > 0 ? graders : undefined,
                })
                  .then(() => {
                    setNewCaseName("");
                    setNewCaseMessage("");
                    setNewCaseScenarioId("");
                    setNewCaseFilePath("");
                    setNewCaseFileContent("");
                    setGraders([]);
                  })
                  .finally(() => setCaseBusy(false));
              }}
            >
              <input
                type="text"
                className="input-control"
                placeholder="Case name (e.g. empty-csv-edge)"
                value={newCaseName}
                onChange={(e) => setNewCaseName(e.target.value)}
              />
              {scenarios.length > 0 && (
                <select
                  aria-label="Bind case to multi-turn scenario (optional)"
                  className="select-control mono"
                  value={newCaseScenarioId}
                  onChange={(e) => setNewCaseScenarioId(e.target.value)}
                >
                  <option value="">Single-turn user message</option>
                  {scenarios.map((sc) => (
                    <option key={sc.id} value={sc.id}>
                      Scenario: {sc.name} ({sc.turns.length}T)
                    </option>
                  ))}
                </select>
              )}
              {!newCaseScenarioId && (
                <textarea
                  className="textarea-control"
                  placeholder="User input message for isolated test case..."
                  value={newCaseMessage}
                  onChange={(e) => setNewCaseMessage(e.target.value)}
                />
              )}

              <div className="row-inline">
                <input
                  type="text"
                  className="input-control select-compact mono editor-add-file-input"
                  placeholder="Optional input file (e.g. data.csv)"
                  value={newCaseFilePath}
                  onChange={(e) => setNewCaseFilePath(e.target.value)}
                />
                {newCaseFilePath.trim() && (
                  <input
                    type="text"
                    className="input-control select-compact mono editor-add-file-input"
                    placeholder="File contents"
                    value={newCaseFileContent}
                    onChange={(e) => setNewCaseFileContent(e.target.value)}
                  />
                )}
              </div>

              {/* 5-Kind Grader Builder */}
              <div className="ui-card stack-xs">
                <span className="type-micro muted">
                  Case Graders ({graders.length} attached)
                </span>
                <div className="row-inline">
                  <input
                    type="text"
                    className="input-control select-compact mono editor-grader-input"
                    placeholder="grader id"
                    value={graderId}
                    onChange={(e) => setGraderId(e.target.value)}
                  />
                  <select
                    aria-label="Grader kind"
                    className="select-control select-compact mono"
                    value={graderKind}
                    onChange={(e) =>
                      setGraderKind(e.target.value as GraderSpecInput["kind"])
                    }
                  >
                    <option value="regex">regex</option>
                    <option value="file">file</option>
                    <option value="behaviour">behaviour</option>
                    <option value="llm">llm</option>
                    <option value="plugin">plugin</option>
                  </select>
                  <input
                    type="text"
                    className="input-control select-compact mono editor-grader-input"
                    placeholder={
                      graderKind === "regex"
                        ? "pattern"
                        : graderKind === "file"
                          ? "report.html"
                          : graderKind === "behaviour"
                            ? "install_attempt"
                            : graderKind === "llm"
                              ? "rubric"
                              : "pluginId"
                    }
                    value={graderParam}
                    onChange={(e) => setGraderParam(e.target.value)}
                  />
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={handleAddGrader}
                  >
                    <span>+ Grader</span>
                  </button>
                </div>
                {graders.map((g) => (
                  <div key={g.id} className="row-between type-micro mono">
                    <span>
                      {g.id} ({g.kind})
                    </span>
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() =>
                        setGraders((prev) => prev.filter((x) => x.id !== g.id))
                      }
                    >
                      <span>×</span>
                    </button>
                  </div>
                ))}
              </div>

              <button type="submit" className="btn btn-sm" disabled={caseBusy}>
                <span>
                  {caseBusy ? "추가 중..." : "불변 테스트 케이스 추가"}
                </span>
              </button>
            </form>

            {/* Claude Plugin Eval Folder Importer */}
            <div className="hairline-row stack-xs">
              <span className="type-micro muted">
                Import <span className="mono">claude plugin eval</span> Folder
              </span>
              <div className="row-inline">
                <input
                  type="text"
                  className="input-control select-compact mono editor-scenario-input"
                  placeholder="/path/to/eval-suite"
                  value={evalFolder}
                  onChange={(e) => setEvalFolder(e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={!evalFolder.trim() || caseBusy}
                  onClick={() => {
                    setCaseBusy(true);
                    void onCreateCase({ evalFolder: evalFolder.trim() })
                      .then(() => setEvalFolder(""))
                      .finally(() => setCaseBusy(false));
                  }}
                >
                  <span>Import Eval Folder</span>
                </button>
              </div>
            </div>
          </div>

          {/* Right: Multi-Turn Scenarios & Advanced Multi-Case Experiment Builder */}
          <div className="stack-md minw-0">
            <div className="ui-card stack-sm">
              <div className="row-between">
                <h3 className="type-heading">
                  멀티턴 시나리오 ({scenarios.length})
                </h3>
                <span className="type-micro muted">멀티턴 대화 시나리오</span>
              </div>

              {scenarios.length === 0 ? (
                <p className="type-micro muted">
                  Editor 즉시 실행 콘솔에서 대화를 이어간 뒤 &apos;멀티턴
                  시나리오로 저장&apos;하면 여기에 누적되어 A/B 케이스에 연결할 수
                  있습니다.
                </p>
              ) : (
                <div className="stack-xs">
                  {scenarios.map((sc) => (
                    <div key={sc.id} className="hairline-row row-between">
                      <div className="stack-xs minw-0">
                        <strong className="type-micro mono">
                          {sc.name} ({sc.turns.length}턴)
                        </strong>
                        <span className="type-micro muted editor-turn-text">
                          {sc.turns[0]?.content ?? ""}
                        </span>
                      </div>
                      <button
                        type="button"
                        className="btn btn-sm btn-ghost"
                        onClick={() => {
                          setSelectedScenarioId(sc.id);
                          onModeChange("editor");
                        }}
                      >
                        <span>Editor에서 리플레이</span>
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {uiMode === "guided" ? (
              <details
                className="details-disclosure"
                data-testid="guided-advanced-disclosure"
              >
                <summary className="details-summary">
                  <span>고급 다중 케이스 실험 빌더 &amp; 비용 추정기</span>
                  <span className="type-micro mono muted">펼치기</span>
                </summary>
                <div className="details-body">{formalExperimentBuilder}</div>
              </details>
            ) : (
              <div className="ui-card stack-sm">
                <h3 className="type-heading">
                  고급 다중 케이스 실험 빌더 &amp; 비용 추정기
                </h3>
                {formalExperimentBuilder}
              </div>
            )}
          </div>
        </section>
      </div>
    </div>
  );
};
