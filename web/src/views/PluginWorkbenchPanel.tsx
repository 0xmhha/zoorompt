import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  UICardDTOSchema,
  type CandidateFixDTO,
  type DiagnosticDTO,
  type ExperimentSummaryDTO,
  type InstalledPluginDTO,
  type PluginQuickActionDTO,
  type ProjectDTO,
  type TextEditDTO,
  type UICardDTO,
  type VersionDTO,
} from "../api/schemas";
import { DeclarativeUICards } from "../components/DeclarativeUICards";
import { HelpTip } from "../components/HelpTip";
import { IconPalette, PluginIcon, ThemeSwatches } from "../components/Icons";
import { applyLSPTextEdits } from "../utils/textEdits";
import { DEFAULT_THEME_ID } from "../utils/themeEngine";

export interface PluginWorkbenchPanelProps {
  plugin: InstalledPluginDTO;
  project: ProjectDTO | null;
  activeVersion: VersionDTO | null;
  activeFilePath: string;
  experiments: ExperimentSummaryDTO[];
  activeExperimentId: string | null;
  onInvokePlugin: (
    installId: string,
    method: string,
    params: unknown,
  ) => Promise<Record<string, unknown> | null>;
  onImportGuidePack?: (installId: string) => Promise<void>;
  onTogglePluginStatus: (
    installId: string,
    action: "disable" | "reenable",
  ) => Promise<void>;
  onApplyCandidateFix?: (
    fix: CandidateFixDTO,
    originId: string,
  ) => Promise<void>;
  onApplyFormattedContent?: (
    filePath: string,
    formattedText: string,
    label: string,
  ) => Promise<void>;
  onInsertSnippetText?: (
    snippetTitle: string,
    snippetBody: string,
  ) => Promise<void>;
  onJumpToLine?: (file: string, line: number) => void;
  onOpenPluginManager: () => void;
  activeThemeId?: string;
  onApplyTheme?: (themeId: string) => void;
}

interface ParsedThemePreview {
  name: string;
  author: string;
  version: string;
  appearance: string;
  description: string;
  previewSwatches: string[];
  lightTokenCount: number;
  darkTokenCount: number;
}

interface ParsedSnippet {
  id: string;
  title: string;
  prefix?: string;
  description?: string;
  tags: string[];
  targetModels: string[];
  body: string;
}

interface ParsedGuideEntry {
  layer: string;
  title: string;
  sourceUrl: string;
  fetchedAt: string;
  quote: string;
  text: string;
  hash: string;
}

interface ParsedLensClaim {
  text: string;
  citedRuns: string[];
}

interface ParsedStorageSnapshot {
  remoteRef: string;
  createdAt: string;
  manifestHash: string;
  sizeBytes: number;
}

const SAMPLE_REDACT_TEXT =
  "고객 문의: alice@example.com / 연락처 010-1234-5678 / 식별번호 900101-1234567";

function deriveFallbackQuickActions(
  plugin: InstalledPluginDTO,
): PluginQuickActionDTO[] {
  const actions: PluginQuickActionDTO[] = [];
  const seen = new Set<string>();
  const push = (act: PluginQuickActionDTO) => {
    if (seen.has(act.method)) return;
    seen.add(act.method);
    actions.push({ ...act, primary: actions.length === 0 });
  };

  for (const ep of plugin.extensionPoints) {
    switch (ep) {
      case "linter":
        push({
          id: "linter-check",
          label: "현재 프롬프트 정적 검사 (Run Lint)",
          description:
            "열려 있는 프롬프트 파일을 검사하고 진단 및 원클릭 수정안을 확인합니다.",
          method: "linter/check",
          inputMode: "active_files",
          primary: true,
        });
        break;
      case "formatter":
        push({
          id: "formatter-format",
          label: "포맷 정리 미리보기 (Format Preview)",
          description:
            "원본을 덮어쓰지 않고 정규화된 포맷 결과와 새 버전 저장 후보를 생성합니다.",
          method: "formatter/format",
          inputMode: "active_file_text",
          primary: true,
        });
        break;
      case "reviewer":
        push({
          id: "reviewer-review",
          label: "가이드 근거 리뷰 실행 (Review Prompt)",
          description:
            "활성 프롬프트 파일을 기준으로 리뷰 진단과 수정안을 생성합니다.",
          method: "reviewer/review",
          inputMode: "active_files",
          primary: true,
        });
        break;
      case "snippet":
        push({
          id: "snippet-list",
          label: "스니펫 목록 불러오기 (Browse Snippets)",
          description: "재사용 가능한 프롬프트·제약 블록 목록을 조회합니다.",
          method: "snippet/list",
          inputMode: "none",
          primary: true,
        });
        push({
          id: "snippet-expand",
          label: "스니펫 변수 치환 확장 (Expand Snippet)",
          description: "선택한 스니펫 ID에 변수를 채워 즉시 확장합니다.",
          method: "snippet/expand",
          inputMode: "text_input",
          primary: false,
        });
        break;
      case "guidePack":
        push({
          id: "guidepack-export",
          label: "가이드팩 항목 미리보기 (Preview Guide Pack)",
          description: "계층별 프롬프트 엔지니어링 가이드 항목을 불러옵니다.",
          method: "guidePack/export",
          inputMode: "none",
          primary: true,
        });
        break;
      case "grader":
        push({
          id: "grader-grade",
          label: "실험 채점 테스트 (Run Grader)",
          description: "선택된 실험을 대상으로 채점기를 실행합니다.",
          method: "grader/grade",
          inputMode: "active_experiment",
          primary: true,
        });
        break;
      case "lens":
        push({
          id: "lens-analyse",
          label: "A/B 실험 비교 분석 (Analyse Experiment)",
          description: "선택된 A/B 실험 결과를 비교 분석합니다.",
          method: "lens/analyse",
          inputMode: "active_experiment",
          primary: true,
        });
        break;
      case "redactor":
        push({
          id: "redactor-redact",
          label: "민감정보 마스킹 미리보기 (Preview Redaction)",
          description: "이메일·전화번호·식별번호 마스킹 결과를 로컬에서 확인합니다.",
          method: "redactor/redact",
          inputMode: "text_input",
          primary: true,
        });
        break;
      case "storage":
        push({
          id: "storage-list",
          label: "암호화 백업 스냅샷 조회 (List Snapshots)",
          description: "보관된 암호화 백업 스냅샷 목록을 조회합니다.",
          method: "storage/list",
          inputMode: "none",
          primary: true,
        });
        break;
      case "theme":
        push({
          id: "theme-get-tokens",
          label: "테마 팔레트 미리보기 (Preview Theme)",
          description:
            "플러그인이 제공하는 Light/Dark 색상 토큰과 프리뷰 팔레트를 안전하게 불러옵니다.",
          method: "theme/getTokens",
          inputMode: "none",
          primary: true,
        });
        break;
      default:
        break;
    }
  }
  return actions;
}

function severityMeta(severity: number): {
  label: string;
  badgeClass: string;
  cardSeverity: "error" | "warn" | "info";
} {
  switch (severity) {
    case 1:
      return { label: "error", badgeClass: "badge-mono fail", cardSeverity: "error" };
    case 2:
      return { label: "warning", badgeClass: "badge-mono warn", cardSeverity: "warn" };
    case 4:
      return { label: "hint", badgeClass: "badge-mono", cardSeverity: "info" };
    default:
      return { label: "info", badgeClass: "badge-mono", cardSeverity: "info" };
  }
}

function isRecord(val: unknown): val is Record<string, unknown> {
  return typeof val === "object" && val !== null && !Array.isArray(val);
}

function extractUICards(raw: unknown): UICardDTO[] {
  if (!Array.isArray(raw)) return [];
  const cards: UICardDTO[] = [];
  for (const item of raw) {
    const parsed = UICardDTOSchema.safeParse(item);
    if (parsed.success) {
      cards.push(parsed.data);
    }
  }
  return cards;
}

function extractDiagnostics(raw: unknown): DiagnosticDTO[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is DiagnosticDTO =>
      isRecord(item) &&
      typeof item.file === "string" &&
      typeof item.message === "string" &&
      isRecord(item.range),
  );
}

function extractTextEdits(raw: unknown): TextEditDTO[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is TextEditDTO =>
      isRecord(item) &&
      typeof item.file === "string" &&
      typeof item.newText === "string" &&
      isRecord(item.range),
  );
}

function extractCandidateFixes(raw: unknown): CandidateFixDTO[] {
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is CandidateFixDTO =>
      isRecord(item) &&
      typeof item.title === "string" &&
      Array.isArray(item.edits),
  );
}

function extractSnippets(raw: unknown): ParsedSnippet[] {
  if (!Array.isArray(raw)) return [];
  const out: ParsedSnippet[] = [];
  for (const item of raw) {
    if (!isRecord(item) || typeof item.body !== "string") continue;
    out.push({
      id: typeof item.id === "string" ? item.id : `snippet-${out.length + 1}`,
      title: typeof item.title === "string" ? item.title : "Untitled Snippet",
      prefix: typeof item.prefix === "string" ? item.prefix : undefined,
      description:
        typeof item.description === "string" ? item.description : undefined,
      tags: Array.isArray(item.tags)
        ? item.tags.filter((t): t is string => typeof t === "string")
        : [],
      targetModels: Array.isArray(item.targetModels)
        ? item.targetModels.filter((m): m is string => typeof m === "string")
        : [],
      body: item.body,
    });
  }
  return out;
}

function extractGuideEntries(raw: unknown): ParsedGuideEntry[] {
  if (!Array.isArray(raw)) return [];
  const out: ParsedGuideEntry[] = [];
  for (const item of raw) {
    if (!isRecord(item)) continue;
    out.push({
      layer: typeof item.layer === "string" ? item.layer : "common",
      title: typeof item.title === "string" ? item.title : "Guide Entry",
      sourceUrl: typeof item.sourceUrl === "string" ? item.sourceUrl : "",
      fetchedAt: typeof item.fetchedAt === "string" ? item.fetchedAt : "",
      quote: typeof item.quote === "string" ? item.quote : "",
      text: typeof item.text === "string" ? item.text : "",
      hash: typeof item.hash === "string" ? item.hash : "",
    });
  }
  return out;
}

function extractClaims(raw: unknown): ParsedLensClaim[] {
  if (!Array.isArray(raw)) return [];
  const out: ParsedLensClaim[] = [];
  for (const item of raw) {
    if (!isRecord(item) || typeof item.text !== "string") continue;
    out.push({
      text: item.text,
      citedRuns: Array.isArray(item.citedRuns)
        ? item.citedRuns.filter((r): r is string => typeof r === "string")
        : [],
    });
  }
  return out;
}

function extractSnapshots(raw: unknown): ParsedStorageSnapshot[] {
  if (!Array.isArray(raw)) return [];
  const out: ParsedStorageSnapshot[] = [];
  for (const item of raw) {
    if (!isRecord(item) || typeof item.remoteRef !== "string") continue;
    out.push({
      remoteRef: item.remoteRef,
      createdAt: typeof item.createdAt === "string" ? item.createdAt : "",
      manifestHash:
        typeof item.manifestHash === "string" ? item.manifestHash : "",
      sizeBytes: typeof item.sizeBytes === "number" ? item.sizeBytes : 0,
    });
  }
  return out;
}

export const PluginWorkbenchPanel: React.FC<PluginWorkbenchPanelProps> = ({
  plugin,
  project,
  activeVersion,
  activeFilePath,
  experiments,
  activeExperimentId,
  onInvokePlugin,
  onImportGuidePack,
  onTogglePluginStatus,
  onApplyCandidateFix,
  onApplyFormattedContent,
  onInsertSnippetText,
  onJumpToLine,
  onOpenPluginManager,
  activeThemeId,
  onApplyTheme,
}) => {
  const quickActions = useMemo(() => {
    if (plugin.ui?.quickActions && plugin.ui.quickActions.length > 0) {
      return plugin.ui.quickActions;
    }
    return deriveFallbackQuickActions(plugin);
  }, [plugin]);

  const activeFileObj = useMemo(() => {
    if (!activeVersion?.files || activeVersion.files.length === 0) return null;
    return (
      activeVersion.files.find((f) => f.path === activeFilePath) ??
      activeVersion.files[0]
    );
  }, [activeVersion, activeFilePath]);

  const effectiveFilePath = activeFileObj?.path ?? activeFilePath ?? "SKILL.md";
  const activeFileContent = activeFileObj?.content ?? "";

  const isThemePlugin = plugin.extensionPoints.includes("theme");
  const isGuidePack = plugin.extensionPoints.includes("guidePack");
  const isRedactor =
    plugin.extensionPoints.includes("redactor") ||
    quickActions.some((a) => a.method === "redactor/redact");
  const isSnippet =
    plugin.extensionPoints.includes("snippet") ||
    quickActions.some((a) => a.method === "snippet/expand");
  const needsExperimentPicker = quickActions.some(
    (a) => a.inputMode === "active_experiment",
  );
  const needsTextInput =
    isRedactor ||
    quickActions.some(
      (a) => a.inputMode === "text_input" && a.method !== "snippet/expand",
    );

  const [selectedExpId, setSelectedExpId] = useState<string>(
    activeExperimentId ?? experiments[0]?.id ?? "",
  );
  const [textInput, setTextInput] = useState<string>(() =>
    activeFileContent.trim()
      ? activeFileContent
      : isRedactor
        ? SAMPLE_REDACT_TEXT
        : "",
  );
  const [snippetIdInput, setSnippetIdInput] = useState("no-package-install");
  const [snippetVarsInput, setSnippetVarsInput] = useState("{}");

  const [busyActionId, setBusyActionId] = useState<string | null>(null);
  const [statusBusy, setStatusBusy] = useState(false);
  const [importBusy, setImportBusy] = useState(false);
  const [applyBusyKey, setApplyBusyKey] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const [lastMethod, setLastMethod] = useState<string | null>(null);
  const [lastParams, setLastParams] = useState<unknown>(null);
  const [lastInputTextSnapshot, setLastInputTextSnapshot] = useState<string>("");
  const [lastResult, setLastResult] = useState<Record<string, unknown> | null>(
    null,
  );
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [noticeMessage, setNoticeMessage] = useState<string | null>(null);
  const [themePreviewLoading, setThemePreviewLoading] = useState(false);

  const onInvokePluginRef = useRef(onInvokePlugin);
  onInvokePluginRef.current = onInvokePlugin;

  // Raw JSON-RPC developer runner state
  const [devMethod, setDevMethod] = useState(
    quickActions[0]?.method ?? (isThemePlugin ? "theme/getTokens" : "linter/check"),
  );
  const [devParamsText, setDevParamsText] = useState("{}");
  const [devBusy, setDevBusy] = useState(false);

  // Reset transient state when switching between installed plugin panels in the left rail
  useEffect(() => {
    setLastResult(null);
    setLastMethod(null);
    setLastParams(null);
    setErrorMessage(null);
    setNoticeMessage(null);
    setDevMethod(
      quickActions[0]?.method ??
        (isThemePlugin ? "theme/getTokens" : "linter/check"),
    );
    setDevParamsText("{}");
    setTextInput(
      activeFileContent.trim()
        ? activeFileContent
        : isRedactor
          ? SAMPLE_REDACT_TEXT
          : "",
    );
  }, [plugin.installId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Auto-load Theme Preview Card when opening an approved theme plugin panel
  useEffect(() => {
    if (!isThemePlugin || plugin.status !== "approved") {
      setThemePreviewLoading(false);
      return;
    }
    let cancelled = false;
    setThemePreviewLoading(true);
    void onInvokePluginRef
      .current(plugin.installId, "theme/getTokens", {})
      .then((res) => {
        if (cancelled || !res) return;
        setLastMethod("theme/getTokens");
        setLastParams({});
        setLastResult(res);
        setDevMethod("theme/getTokens");
        setDevParamsText("{}");
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setErrorMessage(
          err instanceof Error
            ? err.message
            : "테마 토큰 미리보기를 불러오지 못했습니다.",
        );
      })
      .finally(() => {
        if (!cancelled) setThemePreviewLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [plugin.installId, plugin.status, isThemePlugin]);

  // Keep selected experiment synchronized when activeExperimentId changes
  useEffect(() => {
    if (activeExperimentId) {
      setSelectedExpId(activeExperimentId);
    } else if (experiments.length > 0 && !experiments.some((e) => e.id === selectedExpId)) {
      setSelectedExpId(experiments[0].id);
    }
  }, [activeExperimentId, experiments, selectedExpId]);

  const resolvedExperiment = useMemo(
    () =>
      experiments.find((e) => e.id === selectedExpId) ?? experiments[0] ?? null,
    [experiments, selectedExpId],
  );

  const buildParamsForAction = (
    action: PluginQuickActionDTO,
    overrides?: { snippetId?: string },
  ): { params: unknown; textSnapshot?: string } => {
    const filesPayload =
      activeVersion?.files && activeVersion.files.length > 0
        ? activeVersion.files.map((f) => ({
            path: f.path,
            text: f.content ?? "",
          }))
        : [{ path: effectiveFilePath, text: activeFileContent }];

    switch (action.method) {
      case "linter/check":
        return {
          params: {
            projectId: project?.id ?? "",
            versionId: activeVersion?.id ?? "",
            files: filesPayload,
          },
        };

      case "formatter/format":
        return {
          params: {
            versionId: activeVersion?.id ?? "",
            files: activeFileObj
              ? [{ path: activeFileObj.path, text: activeFileObj.content ?? "" }]
              : filesPayload,
          },
        };

      case "reviewer/review":
        return {
          params: {
            versionId: activeVersion?.id ?? "",
            files: (activeVersion?.files ?? []).map((f) => ({
              path: f.path,
              blobHash: f.blobHash,
            })),
            guideSet: { id: "", targetModel: "default", entries: [] },
            reviewerModel: "default",
            effort: "medium",
          },
        };

      case "redactor/redact": {
        const candidateText =
          textInput.trim().length > 0
            ? textInput
            : activeFileContent.trim().length > 0
              ? activeFileContent
              : SAMPLE_REDACT_TEXT;
        return {
          params: {
            contentType: "text/markdown",
            text: candidateText,
          },
          textSnapshot: candidateText,
        };
      }

      case "snippet/list":
      case "guidePack/export":
      case "storage/list":
      case "theme/getTokens":
        return { params: {} };

      case "snippet/expand": {
        let vars: Record<string, string> = {};
        if (snippetVarsInput.trim()) {
          const parsed = JSON.parse(snippetVarsInput) as unknown;
          if (isRecord(parsed)) {
            for (const [k, v] of Object.entries(parsed)) {
              if (v !== undefined && v !== null) {
                vars[k] = String(v);
              }
            }
          }
        }
        return {
          params: {
            snippetId:
              overrides?.snippetId?.trim() ||
              snippetIdInput.trim() ||
              "no-package-install",
            variables: vars,
          },
        };
      }

      case "grader/grade":
        return {
          params: {
            runId: "",
            caseId: resolvedExperiment?.verdicts?.[0]?.caseId ?? "",
            graderConfig: {
              experimentId: resolvedExperiment?.id ?? "",
            },
            artifacts: {
              replyBlob: "",
              cleanedTraceBlob: "",
              writtenFiles: [],
            },
            behaviourEvents: [],
          },
        };

      case "lens/analyse":
        return {
          params: {
            experimentId: resolvedExperiment?.id ?? "",
            lensName: plugin.name,
            lensVersion: plugin.version,
            analyserModel: resolvedExperiment?.model ?? "default",
            effort: "medium",
            changeUnits: [],
            verdicts: resolvedExperiment?.verdicts ?? [],
            runRefs: [],
          },
        };

      default:
        switch (action.inputMode) {
          case "active_files":
            return {
              params: {
                projectId: project?.id ?? "",
                versionId: activeVersion?.id ?? "",
                files: filesPayload,
              },
            };
          case "active_file_text":
            return {
              params: {
                file: effectiveFilePath,
                text: activeFileContent,
              },
              textSnapshot: activeFileContent,
            };
          case "text_input":
            return {
              params: { text: textInput },
              textSnapshot: textInput,
            };
          case "active_experiment":
            return {
              params: { experimentId: resolvedExperiment?.id ?? "" },
            };
          default:
            return { params: {} };
        }
    }
  };

  const runQuickAction = async (
    action: PluginQuickActionDTO,
    overrides?: { snippetId?: string },
  ) => {
    setErrorMessage(null);
    setNoticeMessage(null);
    let built: { params: unknown; textSnapshot?: string };
    try {
      built = buildParamsForAction(action, overrides);
    } catch (err) {
      setErrorMessage(
        `입력 파라미터 형식 오류: ${err instanceof Error ? err.message : "JSON 구문을 확인해주세요."}`,
      );
      return;
    }

    setBusyActionId(action.id);
    setLastMethod(action.method);
    setLastParams(built.params);
    if (built.textSnapshot !== undefined) {
      setLastInputTextSnapshot(built.textSnapshot);
    }
    try {
      const res = await onInvokePlugin(
        plugin.installId,
        action.method,
        built.params,
      );
      setLastResult(res);
      setDevMethod(action.method);
      setDevParamsText(JSON.stringify(built.params, null, 2));
    } catch (err) {
      setErrorMessage(
        err instanceof Error ? err.message : "플러그인 실행 중 오류가 발생했습니다.",
      );
    } finally {
      setBusyActionId(null);
    }
  };

  const handleDevInvoke = async (e: React.FormEvent) => {
    e.preventDefault();
    setErrorMessage(null);
    setNoticeMessage(null);
    let parsed: unknown = {};
    try {
      parsed = devParamsText.trim() ? JSON.parse(devParamsText) : {};
    } catch (err) {
      setErrorMessage(
        `Raw JSON 파라미터 오류: ${err instanceof Error ? err.message : "invalid JSON"}`,
      );
      return;
    }
    setDevBusy(true);
    setLastMethod(devMethod.trim());
    setLastParams(parsed);
    try {
      const res = await onInvokePlugin(
        plugin.installId,
        devMethod.trim(),
        parsed,
      );
      setLastResult(res);
    } catch (err) {
      setErrorMessage(
        err instanceof Error ? err.message : "Raw JSON-RPC 호출 실패",
      );
    } finally {
      setDevBusy(false);
    }
  };

  const handleCopyText = (key: string, text: string) => {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(text).then(() => {
        setCopiedKey(key);
        setTimeout(() => {
          setCopiedKey((prev) => (prev === key ? null : prev));
        }, 1600);
      });
    }
  };

  const handleApplyFix = async (fix: CandidateFixDTO, key: string) => {
    if (!onApplyCandidateFix) return;
    setApplyBusyKey(key);
    setErrorMessage(null);
    try {
      await onApplyCandidateFix(fix, plugin.pluginId);
      setNoticeMessage(`수정안 '${fix.title}'을(를) 새 불변 버전으로 저장했습니다.`);
    } catch (err) {
      setErrorMessage(
        err instanceof Error ? err.message : "수정안 적용에 실패했습니다.",
      );
    } finally {
      setApplyBusyKey(null);
    }
  };

  const handleApplyFormat = async (
    filePath: string,
    formattedText: string,
  ) => {
    if (!onApplyFormattedContent) return;
    setApplyBusyKey("format-apply");
    setErrorMessage(null);
    try {
      await onApplyFormattedContent(
        filePath,
        formattedText,
        `format: ${plugin.ui?.sidebarLabel ?? plugin.name}`,
      );
      setNoticeMessage(`'${filePath}' 포맷 결과를 새 불변 버전으로 저장했습니다.`);
    } catch (err) {
      setErrorMessage(
        err instanceof Error ? err.message : "포맷 버전 저장에 실패했습니다.",
      );
    } finally {
      setApplyBusyKey(null);
    }
  };

  const handleInsertSnippet = async (
    title: string,
    body: string,
    key: string,
  ) => {
    if (!onInsertSnippetText) return;
    setApplyBusyKey(key);
    setErrorMessage(null);
    try {
      await onInsertSnippetText(title, body);
      setNoticeMessage(`스니펫 '${title}'을(를) 프롬프트 끝에 삽입하고 새 버전으로 저장했습니다.`);
    } catch (err) {
      setErrorMessage(
        err instanceof Error ? err.message : "스니펫 삽입에 실패했습니다.",
      );
    } finally {
      setApplyBusyKey(null);
    }
  };

  // Parsed rich result projections
  const parsedSummary =
    lastResult && typeof lastResult.summary === "string"
      ? lastResult.summary
      : null;
  const parsedCostUsd =
    lastResult && typeof lastResult.costUsd === "number"
      ? lastResult.costUsd
      : null;
  const parsedUICards = useMemo(
    () => (lastResult ? extractUICards(lastResult.uiCards) : []),
    [lastResult],
  );
  const hasDiagnosticsField =
    lastResult !== null && Array.isArray(lastResult.diagnostics);
  const parsedDiagnostics = useMemo(
    () => (lastResult ? extractDiagnostics(lastResult.diagnostics) : []),
    [lastResult],
  );
  const hasEditsField = lastResult !== null && Array.isArray(lastResult.edits);
  const parsedEdits = useMemo(
    () => (lastResult ? extractTextEdits(lastResult.edits) : []),
    [lastResult],
  );
  const parsedFormattedText = useMemo(() => {
    if (!lastResult) return null;
    if (typeof lastResult.formatted === "string") {
      return { file: effectiveFilePath, text: lastResult.formatted };
    }
    if (parsedEdits.length > 0) {
      const targetFile = parsedEdits[0].file || effectiveFilePath;
      const baseContent =
        activeVersion?.files?.find((f) => f.path === targetFile)?.content ??
        activeFileContent;
      const matchingEdits = parsedEdits.filter((e) => e.file === targetFile);
      return {
        file: targetFile,
        text: applyLSPTextEdits(baseContent, matchingEdits),
      };
    }
    return null;
  }, [lastResult, parsedEdits, activeVersion, effectiveFilePath, activeFileContent]);

  const parsedSnippets = useMemo(
    () => (lastResult ? extractSnippets(lastResult.snippets) : []),
    [lastResult],
  );
  const parsedGuideEntries = useMemo(
    () => (lastResult ? extractGuideEntries(lastResult.entries) : []),
    [lastResult],
  );
  const parsedRedactedText =
    lastResult && typeof lastResult.redactedText === "string"
      ? lastResult.redactedText
      : null;
  const parsedExpandedText =
    lastResult &&
    parsedRedactedText === null &&
    typeof lastResult.text === "string"
      ? lastResult.text
      : null;
  const parsedGraderVerdict =
    lastResult &&
    typeof lastResult.result === "string" &&
    typeof lastResult.reason === "string"
      ? {
          result: lastResult.result,
          reason: lastResult.reason,
          metrics: isRecord(lastResult.metrics) ? lastResult.metrics : null,
          judgeModel:
            typeof lastResult.judgeModel === "string"
              ? lastResult.judgeModel
              : null,
        }
      : null;
  const parsedClaims = useMemo(
    () => (lastResult ? extractClaims(lastResult.claims) : []),
    [lastResult],
  );
  const parsedSuggestedEdits = useMemo(
    () => (lastResult ? extractCandidateFixes(lastResult.suggestedEdits) : []),
    [lastResult],
  );
  const parsedSnapshots = useMemo(
    () => (lastResult ? extractSnapshots(lastResult.snapshots) : []),
    [lastResult],
  );
  const parsedThemePreview = useMemo<ParsedThemePreview | null>(() => {
    if (!lastResult) return null;
    const looksLikeTheme =
      isThemePlugin ||
      lastMethod === "theme/getTokens" ||
      isRecord(lastResult.lightTokens) ||
      isRecord(lastResult.darkTokens) ||
      Array.isArray(lastResult.previewSwatches);
    if (!looksLikeTheme) return null;

    const rawAppearance =
      typeof lastResult.appearance === "string"
        ? lastResult.appearance.toLowerCase()
        : "both";
    const appearanceLabel =
      rawAppearance === "both"
        ? "light & dark"
        : rawAppearance === "light" || rawAppearance === "dark"
          ? rawAppearance
          : "light & dark";

    const swatches = Array.isArray(lastResult.previewSwatches)
      ? lastResult.previewSwatches.filter(
          (s): s is string => typeof s === "string",
        )
      : [];

    return {
      name:
        typeof lastResult.name === "string" && lastResult.name.trim()
          ? lastResult.name
          : plugin.name,
      author:
        typeof lastResult.author === "string" && lastResult.author.trim()
          ? lastResult.author
          : "zoorompt",
      version:
        typeof lastResult.version === "string" && lastResult.version.trim()
          ? lastResult.version
          : plugin.version,
      appearance: appearanceLabel,
      description:
        typeof lastResult.description === "string" &&
        lastResult.description.trim()
          ? lastResult.description
          : (plugin.ui?.summary ?? ""),
      previewSwatches: swatches,
      lightTokenCount: isRecord(lastResult.lightTokens)
        ? Object.keys(lastResult.lightTokens).length
        : 0,
      darkTokenCount: isRecord(lastResult.darkTokens)
        ? Object.keys(lastResult.darkTokens).length
        : 0,
    };
  }, [lastResult, lastMethod, isThemePlugin, plugin]);

  const pluginThemeId = `plugin:${plugin.installId}`;
  const isThisThemeApplied = activeThemeId === pluginThemeId;
  const isDefaultThemeApplied =
    !activeThemeId || activeThemeId === DEFAULT_THEME_ID;

  const isApproved = plugin.status === "approved";

  return (
    <div
      className="main-stage plugin-workbench-panel"
      data-testid="plugin-workbench-panel"
      data-plugin-id={plugin.pluginId}
    >
      {/* 1. Header Bar */}
      <div className="stage-header">
        <div className="stage-header-group minw-0">
          <span className="plugin-header-icon">
            <PluginIcon icon={plugin.ui?.sidebarIcon} size={20} />
          </span>
          <div className="minw-0">
            <div className="row-inline">
              <h2 className="type-heading">{plugin.name}</h2>
              <span className="badge-mono">v{plugin.version}</span>
              <span className="badge-mono">{plugin.trustTier}</span>
              {plugin.ui?.category && (
                <span className="badge-mono">{plugin.ui.category}</span>
              )}
              <HelpTip
                title="플러그인 워크벤치 패널"
                body="설치 후 승인된 플러그인은 왼쪽 네비게이션 레일에 전용 아이콘으로 추가됩니다. 복잡한 JSON 입력 없이 현재 열려 있는 프롬프트·실험을 대상으로 원클릭 실행하고 결과를 즉시 새 버전으로 반영할 수 있습니다."
                impact="모든 플러그인은 호스트 외부 격리 프로세스(stdio)로 실행되며 실행 직전 tree_sha256 무결성이 검증됩니다."
                align="left"
              />
            </div>
          </div>
        </div>

        <div className="row-inline">
          {plugin.status !== "revoked" && (
            <button
              type="button"
              role="switch"
              aria-checked={isApproved}
              className={`toggle-switch btn btn-sm${isApproved ? " is-on" : ""}`}
              disabled={statusBusy}
              onClick={() => {
                setStatusBusy(true);
                void onTogglePluginStatus(
                  plugin.installId,
                  isApproved ? "disable" : "reenable",
                ).finally(() => setStatusBusy(false));
              }}
            >
              <span
                className={`dot ${isApproved ? "dot-pass" : "dot-warn"}`}
                aria-hidden="true"
              />
              <span>{isApproved ? "ON · 활성" : "OFF · 비활성"}</span>
            </button>
          )}
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={onOpenPluginManager}
          >
            <span>플러그인 관리로 이동</span>
          </button>
        </div>
      </div>

      <div className="stage-scroll stack-md">
        {/* 2. Overview & Context Binding Strip */}
        <section className="ui-card plugin-overview-card">
          {plugin.ui?.summary ? (
            <p className="prose">{plugin.ui.summary}</p>
          ) : (
            <p className="prose">
              확장 포인트{" "}
              <span className="mono">{plugin.extensionPoints.join(", ")}</span>
              을(를) 제공하는 격리 플러그인입니다.
            </p>
          )}

          {plugin.ui?.whereUsed && plugin.ui.whereUsed.length > 0 && (
            <div className="row-inline">
              <span className="type-micro muted">적용 위치 (Where Used):</span>
              {plugin.ui.whereUsed.map((loc) => (
                <span key={loc} className="badge-mono">
                  {loc}
                </span>
              ))}
            </div>
          )}

          <div className="plugin-context-strip hairline-row row-between">
            <div className="row-inline">
              <span
                className={`dot ${project && activeVersion ? "dot-pass" : "dot-warn"}`}
                aria-hidden="true"
              />
              {project && activeVersion ? (
                <span className="type-micro">
                  현재 연결된 대상:{" "}
                  <strong className="mono">{project.name}</strong> /{" "}
                  <strong className="mono">{effectiveFilePath}</strong>{" "}
                  <span className="mono muted">
                    (v{activeVersion.id.slice(0, 8)})
                  </span>
                </span>
              ) : project ? (
                <span className="type-micro secondary">
                  현재 연결된 프로젝트:{" "}
                  <strong className="mono">{project.name}</strong> — 저장된
                  프롬프트 버전이 없습니다. 에디터에서 첫 버전을 저장하면 바로
                  검사할 수 있습니다.
                </span>
              ) : (
                <span className="type-micro secondary">
                  연결된 프로젝트가 없습니다. 상단에서 프로젝트를 선택하거나 새
                  프로젝트를 생성해 주세요.
                </span>
              )}
            </div>
            <span className="mono type-micro muted">
              sha256:{plugin.treeSha256.slice(0, 10)}
            </span>
          </div>
        </section>

        {!isApproved && (
          <div className="banner-notice warn">
            이 플러그인은 현재 <strong className="mono">{plugin.status}</strong>{" "}
            상태입니다. 상단의 ON/OFF 스위치로 다시 활성화하면 즉시 실행할 수
            있습니다.
          </div>
        )}

        {/* 3. One-Click Interactive Action Controls */}
        <section className="ui-card stack-sm">
          <div className="row-between">
            <h3 className="type-heading">원클릭 실행 (Quick Actions)</h3>
            <span className="type-micro muted">
              현재 프로젝트·파일·실험 컨텍스트를 자동으로 전달합니다
            </span>
          </div>

          {/* Optional context inputs for Experiment / Text / Snippet */}
          {needsExperimentPicker && (
            <div className="stack-sm">
              <label className="type-micro secondary" htmlFor="plugin-exp-select">
                대상 A/B 실험 선택
              </label>
              {experiments.length > 0 ? (
                <select
                  id="plugin-exp-select"
                  aria-label="대상 A/B 실험 선택"
                  className="select-control mono"
                  value={resolvedExperiment?.id ?? ""}
                  onChange={(e) => setSelectedExpId(e.target.value)}
                >
                  {experiments.map((exp) => (
                    <option key={exp.id} value={exp.id}>
                      {exp.name} ({exp.status} · {exp.completedRuns}/{exp.totalRuns}{" "}
                      runs · {exp.id.slice(0, 8)})
                    </option>
                  ))}
                </select>
              ) : (
                <div className="banner-notice">
                  아직 실행된 A/B 실험이 없습니다. Playground 또는 Timeline에서
                  실험을 생성한 뒤 다시 실행해 보세요.
                </div>
              )}
            </div>
          )}

          {needsTextInput && (
            <div className="stack-sm">
              <div className="row-between">
                <label className="type-micro secondary" htmlFor="plugin-text-input">
                  {isRedactor
                    ? "마스킹 점검할 텍스트 (현재 프롬프트 또는 샘플)"
                    : "입력 텍스트"}
                </label>
                <div className="row-inline">
                  {activeFileContent.trim().length > 0 && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() => setTextInput(activeFileContent)}
                    >
                      <span>현재 프롬프트 불러오기</span>
                    </button>
                  )}
                  {isRedactor && (
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() => setTextInput(SAMPLE_REDACT_TEXT)}
                    >
                      <span>샘플 PII 텍스트 넣기</span>
                    </button>
                  )}
                </div>
              </div>
              <textarea
                id="plugin-text-input"
                className="textarea-control"
                aria-label="플러그인 입력 텍스트"
                placeholder="검사하거나 변환할 텍스트를 입력하세요..."
                value={textInput}
                onChange={(e) => setTextInput(e.target.value)}
              />
            </div>
          )}

          {isSnippet && (
            <div className="split-2">
              <div className="stack-sm">
                <label className="type-micro secondary" htmlFor="plugin-snippet-id">
                  스니펫 ID (확장 실행용)
                </label>
                <input
                  id="plugin-snippet-id"
                  type="text"
                  className="input-control mono"
                  value={snippetIdInput}
                  onChange={(e) => setSnippetIdInput(e.target.value)}
                  placeholder="no-package-install"
                />
              </div>
              <div className="stack-sm">
                <label className="type-micro secondary" htmlFor="plugin-snippet-vars">
                  변수 치환 JSON (선택)
                </label>
                <input
                  id="plugin-snippet-vars"
                  type="text"
                  className="input-control mono"
                  value={snippetVarsInput}
                  onChange={(e) => setSnippetVarsInput(e.target.value)}
                  placeholder='{"manager":"pip install"}'
                />
              </div>
            </div>
          )}

          {/* Action buttons */}
          <div className="row-inline">
            {quickActions.map((act) => {
              const isRunning = busyActionId === act.id;
              return (
                <button
                  key={act.id}
                  type="button"
                  className={`btn${act.primary ? " btn-primary" : ""}`}
                  disabled={!isApproved || busyActionId !== null}
                  title={act.description}
                  onClick={() => void runQuickAction(act)}
                >
                  <span>{isRunning ? "실행 중..." : act.label}</span>
                </button>
              );
            })}

            {isGuidePack && onImportGuidePack && (
              <button
                type="button"
                className="btn btn-primary"
                disabled={!isApproved || importBusy}
                onClick={() => {
                  setImportBusy(true);
                  setErrorMessage(null);
                  void onImportGuidePack(plugin.installId)
                    .then(() => {
                      setNoticeMessage(
                        "가이드 팩 항목을 프로젝트 가이드 라이브러리로 가져왔습니다.",
                      );
                    })
                    .catch((err: unknown) => {
                      setErrorMessage(
                        err instanceof Error
                          ? err.message
                          : "가이드 팩 가져오기에 실패했습니다.",
                      );
                    })
                    .finally(() => setImportBusy(false));
                }}
              >
                <span>
                  {importBusy
                    ? "가져오는 중..."
                    : "이 가이드 팩을 프로젝트에 가져오기 (Import Guides)"}
                </span>
              </button>
            )}
          </div>

          {quickActions.length > 0 && (
            <div className="stack-sm">
              {quickActions.map((act) => (
                <div key={`desc-${act.id}`} className="type-micro muted">
                  <span className="mono">{act.method}</span> — {act.description}
                </div>
              ))}
            </div>
          )}
        </section>

        {errorMessage && (
          <div className="banner-notice fail" role="alert">
            {errorMessage}
          </div>
        )}
        {noticeMessage && (
          <div className="banner-notice pass" role="status">
            {noticeMessage}
          </div>
        )}

        {themePreviewLoading && (
          <div className="banner-notice" role="status">
            테마 토큰 및 프리뷰 팔레트를 안전하게 불러오는 중입니다...
          </div>
        )}

        {/* 4. Rich Human-Readable Result Renderer */}
        {lastResult && (
          <section
            className="stack-md"
            data-testid="plugin-rich-results"
            aria-label="플러그인 실행 결과"
          >
            {/* Theme Plugin Preview Card (CSP-safe SVG Swatches, zero inline styles) */}
            {parsedThemePreview && (
              <article
                className={`ui-card theme-card${isThisThemeApplied ? " active" : ""} stack-sm`}
                data-testid="plugin-theme-preview-card"
              >
                <div className="theme-card-head row-between">
                  <div className="row-inline minw-0">
                    <IconPalette size={16} />
                    <strong className="type-heading">
                      {parsedThemePreview.name}
                    </strong>
                    <span className="badge-mono">
                      v{parsedThemePreview.version}
                    </span>
                    <span className="badge-mono">
                      {parsedThemePreview.appearance}
                    </span>
                  </div>
                  <span className="mono type-micro muted">
                    by {parsedThemePreview.author}
                  </span>
                </div>

                {parsedThemePreview.description && (
                  <p className="prose">{parsedThemePreview.description}</p>
                )}

                <div className="theme-card-meta row-between">
                  <ThemeSwatches
                    swatches={parsedThemePreview.previewSwatches}
                    size={16}
                    label={`${parsedThemePreview.name} color palette`}
                  />
                  <span className="mono type-micro muted">
                    Light: {parsedThemePreview.lightTokenCount} tokens · Dark:{" "}
                    {parsedThemePreview.darkTokenCount} tokens · Privacy Tokens
                    Locked
                  </span>
                </div>

                <div className="theme-card-actions row-inline">
                  <button
                    type="button"
                    className={`btn${isThisThemeApplied ? " btn-secondary" : " btn-primary"}`}
                    disabled={!isApproved || isThisThemeApplied || !onApplyTheme}
                    aria-pressed={isThisThemeApplied}
                    onClick={() => onApplyTheme?.(pluginThemeId)}
                  >
                    <span>
                      {isThisThemeApplied
                        ? "현재 적용 중 ✓"
                        : "이 테마 워크벤치에 적용 (Apply Theme)"}
                    </span>
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    disabled={isDefaultThemeApplied || !onApplyTheme}
                    onClick={() => onApplyTheme?.(DEFAULT_THEME_ID)}
                  >
                    <span>기본 테마 복원 (Archival Stone)</span>
                  </button>
                </div>
              </article>
            )}

            {parsedSummary && (
              <div className="banner-notice pass row-between">
                <span>{parsedSummary}</span>
                {parsedCostUsd !== null && (
                  <span className="mono type-micro">
                    cost ${parsedCostUsd.toFixed(4)}
                  </span>
                )}
              </div>
            )}

            {/* Declarative UI Cards */}
            {parsedUICards.length > 0 && (
              <div className="stack-sm">
                <h3 className="type-heading">요약 카드 (UI Cards)</h3>
                <DeclarativeUICards cards={parsedUICards} />
              </div>
            )}

            {/* Linter / Reviewer Diagnostics */}
            {hasDiagnosticsField && (
              <div className="stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">
                    진단 결과 ({parsedDiagnostics.length}건)
                  </h3>
                  <span className="type-micro mono muted">{lastMethod}</span>
                </div>

                {parsedDiagnostics.length === 0 ? (
                  <div className="banner-notice pass">
                    문제가 발견되지 않았습니다. 현재 프롬프트가 규칙을 모두
                    통과했습니다.
                  </div>
                ) : (
                  <div className="stack-sm">
                    {parsedDiagnostics.map((diag, idx) => {
                      const sev = severityMeta(diag.severity);
                      const line1 = diag.range.start.line + 1;
                      const fixes = diag.data?.candidateFixes ?? [];
                      const citation = diag.data?.citation;

                      return (
                        <article
                          key={`${diag.code}-${idx}`}
                          className="ui-card"
                          data-severity={sev.cardSeverity}
                        >
                          <div className="row-between">
                            <div className="row-inline">
                              <span className={sev.badgeClass}>{sev.label}</span>
                              <span className="mono type-micro">{diag.code}</span>
                              <span className="badge-mono">
                                {diag.file}:L{line1}
                              </span>
                            </div>
                            {onJumpToLine && (
                              <button
                                type="button"
                                className="btn btn-sm"
                                onClick={() => onJumpToLine(diag.file, line1)}
                              >
                                <span>에디터로 이동</span>
                              </button>
                            )}
                          </div>

                          <p className="prose">{diag.message}</p>

                          {citation && (
                            <div className="type-micro muted">
                              {citation.uncited ? (
                                <span>근거: uncited (가이드 미인용)</span>
                              ) : (
                                <span>
                                  인용 근거 ({citation.layer ?? "guide"}):{" "}
                                  {citation.quotedSpan ?? citation.entryHash ?? ""}
                                </span>
                              )}
                            </div>
                          )}

                          {fixes.length > 0 && (
                            <div className="stack-sm hairline-row">
                              {fixes.map((fix, fIdx) => {
                                const key = `diag-${idx}-fix-${fIdx}`;
                                return (
                                  <div key={key} className="row-between">
                                    <div>
                                      <strong className="type-micro">
                                        수정 제안: {fix.title}
                                      </strong>
                                      {fix.rationale && (
                                        <p className="type-micro secondary">
                                          {fix.rationale}
                                        </p>
                                      )}
                                    </div>
                                    {onApplyCandidateFix && (
                                      <button
                                        type="button"
                                        className="btn btn-sm btn-primary"
                                        disabled={applyBusyKey !== null}
                                        onClick={() =>
                                          void handleApplyFix(fix, key)
                                        }
                                      >
                                        <span>
                                          {applyBusyKey === key
                                            ? "적용 중..."
                                            : "수정안 적용 (새 버전 저장)"}
                                        </span>
                                      </button>
                                    )}
                                  </div>
                                );
                              })}
                            </div>
                          )}
                        </article>
                      );
                    })}
                  </div>
                )}
              </div>
            )}

            {/* Formatter Preview & Apply */}
            {(hasEditsField || parsedFormattedText !== null) && (
              <div className="ui-card stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">포맷 정리 결과 미리보기</h3>
                  {parsedFormattedText && (
                    <span className="badge-mono">
                      {parsedFormattedText.file}
                    </span>
                  )}
                </div>

                {parsedFormattedText ? (
                  <>
                    <pre className="code-block">{parsedFormattedText.text}</pre>
                    <div className="row-inline">
                      {onApplyFormattedContent && (
                        <button
                          type="button"
                          className="btn btn-primary"
                          disabled={applyBusyKey !== null}
                          onClick={() =>
                            void handleApplyFormat(
                              parsedFormattedText.file,
                              parsedFormattedText.text,
                            )
                          }
                        >
                          <span>
                            {applyBusyKey === "format-apply"
                              ? "저장 중..."
                              : "포맷 결과로 새 버전 저장"}
                          </span>
                        </button>
                      )}
                      <button
                        type="button"
                        className="btn"
                        onClick={() =>
                          handleCopyText(
                            "formatted",
                            parsedFormattedText.text,
                          )
                        }
                      >
                        <span>
                          {copiedKey === "formatted" ? "복사됨 ✓" : "결과 복사"}
                        </span>
                      </button>
                    </div>
                  </>
                ) : (
                  <div className="banner-notice pass">
                    이미 포맷이 깔끔하게 정리되어 있어 변경 사항이 없습니다.
                  </div>
                )}
              </div>
            )}

            {/* Snippets Library */}
            {parsedSnippets.length > 0 && (
              <div className="stack-sm">
                <h3 className="type-heading">
                  스니펫 목록 ({parsedSnippets.length}개)
                </h3>
                <div className="stack-sm">
                  {parsedSnippets.map((snip) => {
                    const insertKey = `snip-${snip.id}`;
                    const expandAction = quickActions.find(
                      (a) => a.method === "snippet/expand",
                    );
                    return (
                      <article key={snip.id} className="ui-card stack-sm">
                        <div className="row-between">
                          <div className="row-inline">
                            <strong className="type-heading">
                              {snip.title}
                            </strong>
                            {snip.prefix && (
                              <span className="badge-mono">{snip.prefix}</span>
                            )}
                            <span className="mono type-micro muted">
                              {snip.id}
                            </span>
                          </div>
                          <div className="row-inline">
                            {snip.tags.map((tag) => (
                              <span key={tag} className="badge-mono">
                                #{tag}
                              </span>
                            ))}
                          </div>
                        </div>

                        {snip.description && (
                          <p className="prose">{snip.description}</p>
                        )}

                        <pre className="code-block">{snip.body}</pre>

                        <div className="row-inline">
                          {onInsertSnippetText && (
                            <button
                              type="button"
                              className="btn btn-sm btn-primary"
                              disabled={applyBusyKey !== null}
                              onClick={() =>
                                void handleInsertSnippet(
                                  snip.title,
                                  snip.body,
                                  insertKey,
                                )
                              }
                            >
                              <span>
                                {applyBusyKey === insertKey
                                  ? "삽입 중..."
                                  : "현재 프롬프트 끝에 삽입 (새 버전 저장)"}
                              </span>
                            </button>
                          )}
                          {expandAction && (
                            <button
                              type="button"
                              className="btn btn-sm"
                              disabled={busyActionId !== null}
                              onClick={() => {
                                setSnippetIdInput(snip.id);
                                void runQuickAction(expandAction, {
                                  snippetId: snip.id,
                                });
                              }}
                            >
                              <span>변수 치환 확장</span>
                            </button>
                          )}
                          <button
                            type="button"
                            className="btn btn-sm btn-ghost"
                            onClick={() => handleCopyText(insertKey, snip.body)}
                          >
                            <span>
                              {copiedKey === insertKey ? "복사됨 ✓" : "복사"}
                            </span>
                          </button>
                        </div>
                      </article>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Expanded Snippet / Generic Text Result */}
            {parsedExpandedText !== null && (
              <div className="ui-card stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">확장된 텍스트 결과</h3>
                  <span className="mono type-micro muted">{lastMethod}</span>
                </div>
                <pre className="code-block">{parsedExpandedText}</pre>
                <div className="row-inline">
                  {onInsertSnippetText && (
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      disabled={applyBusyKey !== null}
                      onClick={() =>
                        void handleInsertSnippet(
                          snippetIdInput || "Expanded Snippet",
                          parsedExpandedText,
                          "expanded-snippet",
                        )
                      }
                    >
                      <span>
                        {applyBusyKey === "expanded-snippet"
                          ? "삽입 중..."
                          : "현재 프롬프트 끝에 삽입 (새 버전 저장)"}
                      </span>
                    </button>
                  )}
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() =>
                      handleCopyText("expanded-text", parsedExpandedText)
                    }
                  >
                    <span>
                      {copiedKey === "expanded-text" ? "복사됨 ✓" : "복사"}
                    </span>
                  </button>
                </div>
              </div>
            )}

            {/* Redactor Before vs Redacted Comparison */}
            {parsedRedactedText !== null && (
              <div className="ui-card stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">민감정보 마스킹 결과 비교</h3>
                  <div className="row-inline">
                    {typeof lastResult.replacements === "number" && (
                      <span className="badge-mono pass">
                        {lastResult.replacements}건 마스킹됨
                      </span>
                    )}
                    {typeof lastResult.rulesVersion === "string" && (
                      <span className="badge-mono">
                        rules v{lastResult.rulesVersion}
                      </span>
                    )}
                  </div>
                </div>
                <div className="split-2">
                  <div className="stack-sm">
                    <span className="type-micro muted">원본 텍스트 (Before)</span>
                    <pre className="code-block">
                      {lastInputTextSnapshot || textInput}
                    </pre>
                  </div>
                  <div className="stack-sm">
                    <span className="type-micro muted">
                      마스킹 결과 (Redacted)
                    </span>
                    <pre className="code-block">{parsedRedactedText}</pre>
                  </div>
                </div>
                <div className="row-inline">
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() =>
                      handleCopyText("redacted-text", parsedRedactedText)
                    }
                  >
                    <span>
                      {copiedKey === "redacted-text"
                        ? "복사됨 ✓"
                        : "마스킹된 텍스트 복사"}
                    </span>
                  </button>
                </div>
              </div>
            )}

            {/* Guide Pack Entries */}
            {parsedGuideEntries.length > 0 && (
              <div className="stack-sm">
                <div className="row-between">
                  <h3 className="type-heading">
                    가이드 팩 항목 ({parsedGuideEntries.length}건)
                  </h3>
                  {typeof lastResult.packVersion === "string" && (
                    <span className="badge-mono">
                      pack v{lastResult.packVersion}
                    </span>
                  )}
                </div>
                <div className="stack-sm">
                  {parsedGuideEntries.map((entry, idx) => (
                    <article key={`${entry.hash}-${idx}`} className="ui-card stack-sm">
                      <div className="row-between">
                        <div className="row-inline">
                          <span className="badge-mono">{entry.layer}</span>
                          <strong className="type-heading">{entry.title}</strong>
                        </div>
                        {entry.fetchedAt && (
                          <span className="mono type-micro muted">
                            {entry.fetchedAt.slice(0, 10)}
                          </span>
                        )}
                      </div>
                      {entry.quote && (
                        <div className="banner-notice">“{entry.quote}”</div>
                      )}
                      {entry.text && <p className="prose">{entry.text}</p>}
                      {entry.sourceUrl && (
                        <div className="mono type-micro muted">
                          source: {entry.sourceUrl}
                        </div>
                      )}
                    </article>
                  ))}
                </div>
              </div>
            )}

            {/* Grader Result */}
            {parsedGraderVerdict && (
              <div
                className="ui-card stack-sm"
                data-severity={
                  parsedGraderVerdict.result === "pass"
                    ? "success"
                    : parsedGraderVerdict.result === "fail"
                      ? "error"
                      : "warn"
                }
              >
                <div className="row-between">
                  <h3 className="type-heading">채점 결과 (Grader Verdict)</h3>
                  <span
                    className={`badge-mono ${
                      parsedGraderVerdict.result === "pass"
                        ? "pass"
                        : parsedGraderVerdict.result === "fail"
                          ? "fail"
                          : "warn"
                    }`}
                  >
                    {parsedGraderVerdict.result}
                  </span>
                </div>
                <p className="prose">{parsedGraderVerdict.reason}</p>
                {parsedGraderVerdict.metrics && (
                  <dl className="kv-grid dl-reset">
                    {Object.entries(parsedGraderVerdict.metrics).map(([k, v]) => (
                      <React.Fragment key={k}>
                        <dt className="kv-key">{k}</dt>
                        <dd className="kv-val mono dd-reset">{String(v)}</dd>
                      </React.Fragment>
                    ))}
                  </dl>
                )}
              </div>
            )}

            {/* Lens Claims & Suggested Edits */}
            {parsedClaims.length > 0 && (
              <div className="ui-card stack-sm">
                <h3 className="type-heading">
                  도출된 근거 주장 ({parsedClaims.length}건)
                </h3>
                {parsedClaims.map((claim, idx) => (
                  <div key={idx} className="hairline-row stack-sm">
                    <p className="prose">{claim.text}</p>
                    {claim.citedRuns.length > 0 && (
                      <div className="row-inline">
                        <span className="type-micro muted">인용 실행:</span>
                        {claim.citedRuns.map((runId) => (
                          <span key={runId} className="badge-mono">
                            {runId.slice(0, 10)}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}

            {parsedSuggestedEdits.length > 0 && (
              <div className="ui-card stack-sm">
                <h3 className="type-heading">
                  제안된 개선 패치 ({parsedSuggestedEdits.length}건)
                </h3>
                {parsedSuggestedEdits.map((fix, idx) => {
                  const key = `suggested-${idx}`;
                  return (
                    <div key={key} className="hairline-row row-between">
                      <div>
                        <strong className="type-micro">{fix.title}</strong>
                        {fix.rationale && (
                          <p className="type-micro secondary">{fix.rationale}</p>
                        )}
                      </div>
                      {onApplyCandidateFix && (
                        <button
                          type="button"
                          className="btn btn-sm btn-primary"
                          disabled={applyBusyKey !== null}
                          onClick={() => void handleApplyFix(fix, key)}
                        >
                          <span>
                            {applyBusyKey === key
                              ? "적용 중..."
                              : "수정안 적용 (새 버전 저장)"}
                          </span>
                        </button>
                      )}
                    </div>
                  );
                })}
              </div>
            )}

            {/* Storage Snapshots */}
            {parsedSnapshots.length > 0 && (
              <div className="ui-card stack-sm">
                <h3 className="type-heading">
                  암호화 백업 스냅샷 ({parsedSnapshots.length}건)
                </h3>
                <table className="hairline-table">
                  <thead>
                    <tr>
                      <th>Remote Ref</th>
                      <th>Created</th>
                      <th>Manifest Hash</th>
                      <th>Size</th>
                    </tr>
                  </thead>
                  <tbody>
                    {parsedSnapshots.map((snap, idx) => (
                      <tr key={`${snap.remoteRef}-${idx}`}>
                        <td className="mono type-micro">{snap.remoteRef}</td>
                        <td className="mono type-micro">{snap.createdAt}</td>
                        <td className="mono type-micro">
                          {snap.manifestHash.slice(0, 14)}
                        </td>
                        <td className="mono type-micro tnum">
                          {snap.sizeBytes.toLocaleString()} B
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        )}

        {/* 5. Collapsible Developer: Raw JSON-RPC & Output */}
        <details className="plugin-dev-details ui-card">
          <summary className="type-micro mono">
            Developer: Raw JSON-RPC &amp; Output
            {lastMethod ? ` (last: ${lastMethod})` : ""}
          </summary>

          <div className="stack-sm mt-6">
            {lastResult && (
              <div className="stack-sm">
                <div className="type-micro muted">
                  Last Response ({lastMethod})
                </div>
                <pre className="code-block">
                  {JSON.stringify(lastResult, null, 2)}
                </pre>
              </div>
            )}

            {lastParams !== null && (
              <div className="stack-sm">
                <div className="type-micro muted">Last Request Params</div>
                <pre className="code-block">
                  {JSON.stringify(lastParams, null, 2)}
                </pre>
              </div>
            )}

            <form
              className="stack-sm hairline-row"
              onSubmit={(e) => void handleDevInvoke(e)}
            >
              <div className="type-micro secondary">
                수동 JSON-RPC 메서드 호출
              </div>
              <div className="row-inline">
                <input
                  type="text"
                  className="input-control mono"
                  aria-label="Raw JSON-RPC method"
                  value={devMethod}
                  onChange={(e) => setDevMethod(e.target.value)}
                  placeholder="linter/check"
                />
                <button
                  type="submit"
                  className="btn btn-sm"
                  disabled={!isApproved || devBusy || !devMethod.trim()}
                >
                  <span>{devBusy ? "Invoking..." : "Send Raw RPC"}</span>
                </button>
              </div>
              <textarea
                className="textarea-control"
                aria-label="Raw JSON-RPC params"
                value={devParamsText}
                onChange={(e) => setDevParamsText(e.target.value)}
              />
            </form>
          </div>
        </details>
      </div>
    </div>
  );
};
