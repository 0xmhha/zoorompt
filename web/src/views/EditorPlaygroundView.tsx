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
import { IconAgent, IconSparkles } from "../components/Icons";
import type {
  EffortLevel,
  PromptJumpTarget,
  RunnerHarnessMode,
  UIExperienceMode,
} from "../state/workspaceReducer";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";
import { applyLSPTextEdits } from "../utils/textEdits";
import {
  ColabOutputStage,
  type ColabConversationTurn,
  type ColabOutputSize,
  type ColabOutputTab,
} from "./editor/ColabOutputStage";
import { EditorToolbar } from "./editor/EditorToolbar";
import { ABLabComparePane } from "./playground/ABLabComparePane";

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
      label: "CSV 데이터 요약 & 차트 요청",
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
      label: "JSON 구조 출력 검증",
      message:
        "이 지침의 출력 형식과 제약 조건을 모두 지켜 간단한 샘플 입력에 대한 JSON 결과를 생성해줘.",
    };
  }
  return {
    label: "핵심 규칙 예시 실행",
    message: "이 지침의 핵심 규칙을 적용해 간단한 예시 결과를 보여줘",
  };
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
  const [versionLabel, setVersionLabel] = useState("v2-edit");
  const [saveBusy, setSaveBusy] = useState(false);
  const [sampleBusy, setSampleBusy] = useState(false);
  const [diagnosticsOpen, setDiagnosticsOpen] = useState(
    () => diagnostics.length > 0,
  );

  // Built-in AI Optimize state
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

  // Colab Output Stage & Immediate Run state
  const [testInput, setTestInput] = useState("");
  const [selectedScenarioId, setSelectedScenarioId] = useState<string>("");
  const [runCostCap, setRunCostCap] = useState("0.25");
  const [runBusy, setRunBusy] = useState(false);
  const [runError, setRunError] = useState<string | null>(null);
  const [runResult, setRunResult] =
    useState<PlaygroundRunResponseDTO | null>(null);
  const [colabSize, setColabSize] = useState<ColabOutputSize>(() =>
    latestPlaygroundRun ? "expanded" : "compact",
  );
  const [colabTab, setColabTab] = useState<ColabOutputTab>("output");
  const [conversationTurns, setConversationTurns] = useState<
    ColabConversationTurn[]
  >([]);
  const [scenarioName, setScenarioName] = useState("multi-turn-scenario-1");
  const [scenarioSavedNotice, setScenarioSavedNotice] = useState<string | null>(
    null,
  );

  // Quick Save to Playbook state
  const [quickNoteCategory, setQuickNoteCategory] =
    useState<PlaybookNoteCategory>("insight");
  const [quickNoteTitle, setQuickNoteTitle] = useState("");
  const [quickNoteBody, setQuickNoteBody] = useState("");
  const [quickNoteBusy, setQuickNoteBusy] = useState(false);
  const [quickNoteFeedback, setQuickNoteFeedback] = useState<string | null>(
    null,
  );

  // Playground Quick A/B Compare state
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

  // Formal Multi-Case Experiment Builder state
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
  const prevDiagCountRef = useRef<number>(diagnostics.length);

  const currentFilePath = useMemo(() => {
    if (activeFilePath && activeFilePath in draftFiles) return activeFilePath;
    return Object.keys(draftFiles)[0] ?? "SKILL.md";
  }, [activeFilePath, draftFiles]);

  const currentDoc = draftFiles[currentFilePath] ?? "";
  const effectiveLastRun = runResult ?? latestPlaygroundRun;

  // Auto-open diagnostics strip when diagnostics appear
  useEffect(() => {
    if (diagnostics.length > 0 && prevDiagCountRef.current === 0) {
      setDiagnosticsOpen(true);
    }
    prevDiagCountRef.current = diagnostics.length;
  }, [diagnostics.length]);

  // Sync parent-supplied latestPlaygroundRun whenever a newer run arrives
  useEffect(() => {
    if (latestPlaygroundRun) {
      setRunResult(latestPlaygroundRun);
      setColabSize((prev) => (prev === "fullscreen" ? "fullscreen" : "expanded"));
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

  // Scroll Quick Compare card into view when navigated via post-save CTA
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

  // Sync CM6 content when switching file or active version
  useEffect(() => {
    const view = viewRef.current;
    if (view && view.state.doc.toString() !== currentDoc) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: currentDoc },
      });
    }
  }, [currentDoc, currentFilePath, activeVersion?.id]);

  // Mount CodeMirror 6 Markdown Editor in Editor mode WITH strict CSP style nonce (N-03)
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

  const expPower = useMemo(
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

  const effectiveOptimizeRunId =
    optimizeAttachedRunId ?? effectiveLastRun?.runId ?? undefined;
  const effectiveOptimizeExpId = experiments[0]?.id ?? undefined;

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

  const handleInvokePluginFromToolbar = (
    installId: string,
    method: "linter/check" | "formatter/format",
  ) => {
    void onInvokeEditorPlugin(installId, method, fileEntries).then((res) => {
      if (method !== "formatter/format") {
        setDiagnosticsOpen(true);
        return;
      }
      const edits = Array.isArray(res?.edits)
        ? (res.edits as {
            file?: string;
            range: {
              start: { line: number; character: number };
              end: { line: number; character: number };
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
    });
  };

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
            "수정된 내용을 새 버전으로 저장하지 못해 실행을 중단했습니다. Save Version 상태를 확인해 주세요.",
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
        setColabTab("output");
        setColabSize((prev) =>
          prev === "fullscreen" ? "fullscreen" : "expanded",
        );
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
      setOptimizeError("개선 목표를 입력하거나 프리셋을 선택해 주세요.");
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
      setQcError("A/B 비교에는 최소 2개의 버전이 필요합니다.");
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

  const handlePrefillQuickNoteFromRun = (run: PlaygroundRunResponseDTO) => {
    const replyPreview = (run.finalReply || "(응답 없음)").slice(0, 280);
    setQuickNoteCategory(run.status === "passed" ? "insight" : "pitfall");
    setQuickNoteTitle(
      `${selectedModel} 실행 관찰 (${run.status} · ${run.durationMs}ms)`,
    );
    setQuickNoteBody(
      `실행 ID: ${run.runId.slice(0, 8)} (${selectedRunner}/${selectedModel})\n토큰: ${run.tokensIn}/${run.tokensOut}, 비용: $${run.costUsd.toFixed(4)}\n\n관찰 내용:\n${replyPreview}`,
    );
    setQuickNoteFeedback(null);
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
    } catch (err) {
      setQuickNoteFeedback(
        err instanceof Error ? err.message : "플레이북 저장에 실패했습니다.",
      );
    } finally {
      setQuickNoteBusy(false);
    }
  };

  const handleSaveMultiTurnScenario = () => {
    const userTurns = conversationTurns.filter((t) => t.role === "user");
    const turnsToSave =
      userTurns.length > 0
        ? userTurns
        : [{ role: "user", content: testInput.trim() }];
    if (turnsToSave.length === 0 || !turnsToSave[0].content) return;
    void onSaveScenario(
      scenarioName.trim() || "scenario",
      turnsToSave,
      effectiveLastRun?.runId,
    ).then(() => {
      setScenarioSavedNotice(
        `시나리오 '${scenarioName.trim() || "scenario"}'를 저장했습니다.`,
      );
    });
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
              <span className="zone-header-badge" data-zone={mode}>
                {mode === "playground" ? "A/B Lab" : "Editor"}
              </span>
            </div>
            <h2 className="type-title">
              로컬 프롬프트 &amp; 스킬 워크벤치 시작하기
            </h2>
            <p className="prose">
              <strong>Editor</strong>에서 프롬프트나 스킬을 작성하고 바로 실행해
              결과를 확인한 뒤, AI 개선과 <strong>A/B 비교 실험</strong>,{" "}
              <strong>Timeline 디버깅</strong>까지 이어갈 수 있습니다. 모든
              데이터는 로컬 SQLite에 Append-Only로 안전하게 보관됩니다.
            </p>

            <div className="row-inline">
              <button
                type="button"
                className="btn btn-primary"
                disabled={sampleBusy}
                onClick={() => {
                  setSampleBusy(true);
                  void onLoadSampleProject().finally(() =>
                    setSampleBusy(false),
                  );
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
        </div>
      </div>
    );
  }

  // ==================== MODE 1: EDITOR ====================
  if (mode === "editor") {
    return (
      <div className="main-stage" data-testid="editor-studio-view">
        <div className="editor-colab-workspace">
          <EditorToolbar
            projectName={project.name}
            filePaths={Object.keys(draftFiles)}
            currentFilePath={currentFilePath}
            activeVersionId={activeVersion?.id}
            hasUnsavedChanges={hasUnsavedChanges}
            diagnosticsCount={diagnostics.length}
            diagnosticsOpen={diagnosticsOpen}
            activeLinters={activeLinters}
            optimizeOpen={optimizeOpen}
            versionsCount={versions.length}
            versionLabel={versionLabel}
            saveBusy={saveBusy}
            onSelectFile={onSelectFile}
            onAddFile={(path) => {
              setDraftFiles((prev) => ({ ...prev, [path]: prev[path] ?? "" }));
              onSelectFile(path);
            }}
            onToggleDiagnostics={() => setDiagnosticsOpen((v) => !v)}
            onInvokePlugin={handleInvokePluginFromToolbar}
            onToggleOptimize={() => setOptimizeOpen((v) => !v)}
            onJumpToABCompare={handleJumpToPlaygroundCompare}
            onOpenImportVersion={onOpenImportVersion}
            onVersionLabelChange={setVersionLabel}
            onSaveVersion={() => void handleSaveAllFiles()}
          />

          <div className="editor-colab-body">
            <div
              className="editor-colab-canvas-wrap"
              data-output-size={colabSize}
            >
          {/* Toggleable Static Diagnostics & Candidate Fixes Drawer */}
          {diagnosticsOpen && (
            <section
              className="ui-card stack-sm editor-diagnostics-strip"
              data-testid="editor-diagnostics-panel"
            >
              <div className="row-between">
                <strong className="type-heading">
                  정적 진단 &amp; 후보 수정 ({diagnostics.length})
                </strong>
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => setDiagnosticsOpen(false)}
                >
                  <span>닫기</span>
                </button>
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
                          <strong className="mono type-micro">{d.code}</strong>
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
          )}

          {/* Full-Width CodeMirror 6 Authoring Canvas */}
          <div className="sandbox-frame-wrap editor-cm-wrap">
            <div
              className="sandbox-frame-head"
              title="일반 프롬프트는 시스템 지침으로 자동 주입되며, 스킬은 상단 YAML frontmatter(--- name / description ---)를 사용합니다."
            >
              <span>{currentFilePath} · Append-Only Immutable</span>
              <span>{currentDoc.split("\n").length} lines</span>
            </div>
            <div
              ref={editorHostRef}
              className="cm-host editor-cm-host"
              data-testid="cm6-editor"
            />
          </div>

          {/* Collapsible AI Optimize Diff Panel */}
          {optimizeOpen && (
            <section
              className="ui-card stack-md optimize-panel"
              data-testid="optimize-panel"
              aria-label="AI 개선안 생성 패널"
            >
              <div className="row-between">
                <div className="row-inline">
                  <IconSparkles size={15} />
                  <h3 className="type-heading">AI 프롬프트·스킬 개선</h3>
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

              <textarea
                id="optimize-goal-input"
                className="textarea-control"
                aria-label="구체적인 개선 목표"
                placeholder="예: 모호한 지시를 구체적인 단계로 나누고, 실패 시 JSON 오류 형식을 강제하도록 개선해 주세요."
                value={optimizeGoal}
                onChange={(e) => {
                  setOptimizeGoal(e.target.value);
                  if (optimizeError) setOptimizeError(null);
                }}
              />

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
                    <span>최근 실행 트레이스/가이드 근거 포함</span>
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
                    {optimizeBusy ? "AI 개선안 생성 중..." : "AI 개선안 생성"}
                  </span>
                </button>
              </div>

              {optimizeBusy && (
                <div className="skeleton-stack" aria-busy="true">
                  <div className="type-micro muted">
                    {selectedRunner}/{selectedModel} 모델이 실행 근거를 분석 중...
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
                    <strong className="type-heading">생성된 AI 개선안</strong>
                    <span className="type-micro mono muted">
                      {optimizeResult.runner}/{optimizeResult.model} ·{" "}
                      {optimizeResult.latencyMs}ms · {optimizeResult.targetFile}
                    </span>
                  </div>

                  {optimizeResult.securityFindings.length > 0 && (
                    <div className="banner-notice fail stack-sm" role="alert">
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
                    <span className="type-micro muted">요약</span>
                    <p className="prose">{optimizeResult.summary}</p>
                    <span className="type-micro muted">개선 근거</span>
                    <p className="prose">{optimizeResult.rationale}</p>
                  </div>

                  {optimizeResult.expectedImprovements.length > 0 && (
                    <div className="stack-xs">
                      <span className="type-micro muted">기대 효과</span>
                      {optimizeResult.expectedImprovements.map((imp, idx) => (
                        <div key={idx} className="type-micro secondary">
                          • {imp}
                        </div>
                      ))}
                    </div>
                  )}

                  <div className="stack-xs">
                    <div className="row-between">
                      <span className="type-micro muted">
                        Unified Diff ({optimizeResult.targetFile})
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
                        onChange={(e) => setOptimizeSaveLabel(e.target.value)}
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
                            ? "저장 중..."
                            : "개선안 새 버전으로 저장"}
                        </span>
                      </button>
                    </div>

                    {optimizeSaved && (
                      <button
                        type="button"
                        className="btn btn-primary"
                        onClick={handleJumpToPlaygroundCompare}
                      >
                        <span>A/B 비교 →</span>
                      </button>
                    )}
                  </div>

                  {optimizeSaved && (
                    <div className="banner-notice pass">
                      새 불변 버전이 저장되었습니다. A/B 비교 실험실에서 두
                      버전을 바로 검증할 수 있습니다.
                    </div>
                  )}
                </div>
              )}
            </section>
          )}

          </div>

          {/* Google Colab-Inspired Generous Execution & Output Stage */}
          <ColabOutputStage
            selectedRunner={selectedRunner}
            selectedModel={selectedModel}
            selectedEffort={selectedEffort}
            dataClassLabel={project.dataClass}
            externalDisabled={externalDisabled}
            hasUnsavedChanges={hasUnsavedChanges}
            testInput={testInput}
            selectedScenarioId={selectedScenarioId}
            runCostCap={runCostCap}
            runBusy={runBusy}
            runError={runError}
            effectiveLastRun={effectiveLastRun}
            smartSuggestion={smartSuggestion}
            casesWithMessage={casesWithMessage}
            scenarios={scenarios}
            conversationTurns={conversationTurns}
            scenarioName={scenarioName}
            scenarioSavedNotice={scenarioSavedNotice}
            quickNoteCategory={quickNoteCategory}
            quickNoteTitle={quickNoteTitle}
            quickNoteBody={quickNoteBody}
            quickNoteBusy={quickNoteBusy}
            quickNoteFeedback={quickNoteFeedback}
            outputSize={colabSize}
            activeTab={colabTab}
            onOutputSizeChange={setColabSize}
            onActiveTabChange={setColabTab}
            onTestInputChange={setTestInput}
            onSelectScenarioId={setSelectedScenarioId}
            onRunCostCapChange={setRunCostCap}
            onRun={() => void handleEditorImmediateRun()}
            onInspectRun={onInspectRun}
            onOpenAgentCenter={onOpenAgentCenter}
            onOptimizeFromRun={handleOpenOptimizeFromRun}
            onJumpToABCompare={handleJumpToPlaygroundCompare}
            onClearConversationTurns={() => setConversationTurns([])}
            onScenarioNameChange={setScenarioName}
            onSaveMultiTurnScenario={handleSaveMultiTurnScenario}
            onQuickNoteCategoryChange={setQuickNoteCategory}
            onQuickNoteTitleChange={setQuickNoteTitle}
            onQuickNoteBodyChange={setQuickNoteBody}
            onPrefillQuickNoteFromRun={handlePrefillQuickNoteFromRun}
            onSubmitQuickPlaybookNote={
              onQuickSavePlaybookNote
                ? (e) => void handleSubmitQuickPlaybookNote(e)
                : undefined
            }
          />
          </div>
        </div>
      </div>
    );
  }

  // ==================== MODE 2: PLAYGROUND (A/B Lab) ====================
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
    <ABLabComparePane
      project={project}
      versions={versions}
      cases={cases}
      casesWithMessage={casesWithMessage}
      scenarios={scenarios}
      experiments={experiments}
      selectedRunner={selectedRunner}
      selectedModel={selectedModel}
      selectedMode={selectedMode}
      selectedEffort={selectedEffort}
      externalDisabled={externalDisabled}
      quickCompareRef={quickCompareRef}
      qcAVersionId={qcAVersionId}
      qcBVersionId={qcBVersionId}
      qcPrompt={qcPrompt}
      qcCriteria={qcCriteria}
      qcRepeats={qcRepeats}
      qcCostCap={qcCostCap}
      qcBusy={qcBusy}
      qcError={qcError}
      qcLastResult={qcLastResult}
      qcPower={qcPower}
      canStartQuickAB={canStartQuickAB}
      onQcAVersionChange={setQcAVersionId}
      onQcBVersionChange={setQcBVersionId}
      onQcPromptChange={setQcPrompt}
      onQcCriteriaChange={setQcCriteria}
      onQcRepeatsChange={setQcRepeats}
      onQcCostCapChange={setQcCostCap}
      onLaunchQuickCompare={(e) => void handleLaunchQuickCompare(e)}
      resumeCapByExp={resumeCapByExp}
      onResumeCapChange={(expId, cap) =>
        setResumeCapByExp((prev) => ({ ...prev, [expId]: cap }))
      }
      onStartExperiment={onStartExperiment}
      onResumeExperiment={onResumeExperiment}
      onCancelExperiment={onCancelExperiment}
      onNavigateToExperiment={onNavigateToExperiment}
      onCreateCase={onCreateCase}
      onSaveScenario={onSaveScenario}
      onReplayScenarioInEditor={(scenarioId) => {
        setSelectedScenarioId(scenarioId);
        onModeChange("editor");
      }}
      expName={expName}
      expAId={expAId}
      expBId={expBId}
      expRepeats={expRepeats}
      expCostCap={expCostCap}
      expCriteria={expCriteria}
      expError={expError}
      expPower={expPower}
      estimateResult={estimateResult}
      estimateBusy={estimateBusy}
      onExpNameChange={setExpName}
      onExpAIdChange={setExpAId}
      onExpBIdChange={setExpBId}
      onExpRepeatsChange={setExpRepeats}
      onExpCostCapChange={setExpCostCap}
      onExpCriteriaChange={setExpCriteria}
      onRunEstimate={() => {
        setEstimateBusy(true);
        void onEstimateExperiment({
          aVersionId: expAId,
          bVersionId: expBId,
          runsPerCase: expRepeats,
        })
          .then((est) => setEstimateResult(est))
          .finally(() => setEstimateBusy(false));
      }}
      onCreateExperimentSubmit={(e) => void handleCreateExperimentSubmit(e)}
      onBackToEditor={() => onModeChange("editor")}
      onRequestNewVersionInEditor={() => {
        setOptimizeOpen(true);
        onModeChange("editor");
      }}
      onOpenAgentCenter={onOpenAgentCenter}
    />
  );
};
