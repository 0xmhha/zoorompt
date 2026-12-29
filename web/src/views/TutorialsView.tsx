import React, { useEffect, useMemo, useRef, useState } from "react";
import { MergeView } from "@codemirror/merge";
import { EditorState } from "@codemirror/state";
import {
  EditorView,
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
import type { ZooromptClient } from "../api/client";
import type {
  DataClass,
  StepCheckResultDTO,
  WorkshopDTO,
  WorkshopStepDTO,
} from "../api/schemas";
import { AcademyHubPanel } from "../components/AcademyHubPanel";
import { ArenaHubPanel } from "../components/ArenaHubPanel";
import { HelpTip } from "../components/HelpTip";
import {
  IconAcademy,
  IconHelp,
  IconSparkles,
  IconTrophy,
} from "../components/Icons";
import type { NavDestination } from "../state/workspaceReducer";
import { getCodeMirrorCSPExtensions } from "../utils/cspNonce";

export interface TutorialsViewProps {
  client?: ZooromptClient;
  workshops: WorkshopDTO[];
  projectDataClass: DataClass;
  activeExperimentId: string | null;
  onNavigateZone: (nav: NavDestination) => void;
  onImportWorkshop: (input: {
    localPath?: string;
    gitUrl?: string;
    commitSha?: string;
  }) => Promise<WorkshopDTO | null>;
  onCheckStep: (
    workshopId: string,
    stepId: string,
    content: string,
    approveTools: boolean,
  ) => Promise<StepCheckResultDTO | null>;
  onExportExperimentStep: (experimentId: string, title: string) => Promise<void>;
}

const ONBOARDING_TOUR_STEPS: {
  id: number;
  zone: NavDestination;
  shortcut: string;
  title: string;
  summary: string;
}[] = [
  {
    id: 1,
    zone: "editor",
    shortcut: "⌘1",
    title: "1. Editor: 프롬프트·스킬 작성, 즉시 테스트 실행 & AI 최적화",
    summary:
      "프롬프트나 SKILL.md를 작성·편집하고 바로 옆 즉시 테스트 실행 콘솔에서 '▶ 지금 실행'으로 실제 AI 응답과 실행 트레이스를 확인합니다. 미저장 수정도 자동 저장 후 실행되며, 실행 결과를 근거로 AI 최적화(v1→v2) 개선안을 즉시 생성할 수 있습니다.",
  },
  {
    id: 2,
    zone: "playground",
    shortcut: "⌘2",
    title: "2. Playground: v1 vs v2 A/B 비교 테스트 & 디버깅 실험실",
    summary:
      "Arm A(기준)와 Arm B(개선안)를 선택해 동일한 테스트 프롬프트로 1-Click A/B 비교 실험을 실행하고, 재사용 가능한 테스트 케이스·채점기·멀티턴 시나리오를 관리하며 Timeline 심층 디버깅으로 바로 이동합니다.",
  },
  {
    id: 3,
    zone: "timeline",
    shortcut: "⌘3",
    title: "3. Synced Diff, 행동 분기 타임라인 & 블라인드 투표 (Timeline)",
    summary:
      "한/영 Change Units 구조화 Diff, Arm A vs B 행동 분기점(First Divergence), 9-세그먼트 Context Ledger, Fisher 통계 판정 및 서버 마스킹 Blind Vote로 승자를 검증합니다.",
  },
  {
    id: 4,
    zone: "plugins",
    shortcut: "⌘4",
    title: "4. 플러그인 3단계 보안 가드 & 왼쪽 레일 확장 (Plugins)",
    summary:
      "플러그인을 정적 보안 스캔·권한 승인·tree_sha256 무결성 검증 후 활성화하면 왼쪽 내비게이션 레일에 전용 아이콘과 에메랄드 활성 표시가 추가됩니다.",
  },
  {
    id: 5,
    zone: "publish",
    shortcut: "⌘5",
    title: "5. 멀티 벤더 패키징 & 안전한 로컬 설치 (Publish)",
    summary:
      "검증된 스킬을 Claude Code, Codex, Antigravity 규격 번들로 빌드하고, shareable 전용 GitHub 배포 및 원상복구(Undo) 명령 미리보기 후 로컬 클라이언트에 반영합니다.",
  },
  {
    id: 6,
    zone: "tutorials",
    shortcut: "⌘6",
    title: "6. 내장 인터랙티브 실습 & 핵심 옵션 가이드 (Tutorials)",
    summary:
      "Common · Claude Code · Antigravity 3종 내장 워크숍을 바로 편집·채점하며 익히고, 핵심 옵션 & 용어 가이드에서 각 설정이 실행 결과를 어떻게 바꾸는지 확인합니다.",
  },
];

type GlossaryCategory = "all" | "execution" | "diff_eval" | "security";

interface GlossaryItem {
  id: string;
  category: Exclude<GlossaryCategory, "all">;
  categoryLabel: string;
  term: string;
  subtitle: string;
  description: string;
  impact: string;
  zone: NavDestination;
  zoneLabel: string;
}

const WORKBENCH_GLOSSARY_ITEMS: GlossaryItem[] = [
  {
    id: "harness-vs-controlled",
    category: "execution",
    categoryLabel: "실행·모델",
    term: "harness vs controlled mode",
    subtitle: "실제 에이전트 환경 vs 순수 프롬프트 격리 측정",
    description:
      "controlled 모드는 로컬 CLI 기본 프롬프트·도구·플러그인 개입을 차단하고 순수 API 호출로 프롬프트 문구 차이만 격리 측정합니다. harness 모드는 격리 슬롯(slot-k)에서 실제 Claude Code / Antigravity CLI와 도구 루프를 그대로 구동합니다.",
    impact:
      "문구 인과관계만 깨끗하게 보려면 controlled를, SKILL.md 발동 여부와 실제 도구 호출(Read/Grep 등) 안전성을 검증하려면 harness를 선택하세요.",
    zone: "playground",
    zoneLabel: "Playground에서 보기",
  },
  {
    id: "effort-level",
    category: "execution",
    categoryLabel: "실행·모델",
    term: "effort (low / medium / high)",
    subtitle: "추론 깊이 vs 응답 속도·토큰 비용 조절",
    description:
      "모델이 답변을 내기 전 내부 추론(Thinking / Reasoning)에 투자할 예산 수준입니다. Claude Opus/Sonnet 및 Antigravity Neon/Hydrogen 러너에 --effort 플래그로 전달됩니다.",
    impact:
      "high로 올리면 복합 설계·근본 원인 디버깅 정확도가 높아지지만 지연시간과 비용이 증가합니다. 반복 회귀 실험(Repeats ≥ 5)이나 정형 출력 작업은 low~medium이 효율적입니다.",
    zone: "playground",
    zoneLabel: "실행 옵션 열기",
  },
  {
    id: "data-class",
    category: "security",
    categoryLabel: "보안·플러그인",
    term: "local-only / redacted / shareable",
    subtitle: "3단계 데이터 유출 방지 등급 (Egress Gate)",
    description:
      "프로젝트와 버전의 민감도 등급입니다. local-only는 로컬 머신 외부 반출을 원천 차단하고, redacted는 민감정보 마스킹 후 제한적 전송을 허용하며, shareable만 외부 GitHub 배포·정적 HTML 리포트·튜토리얼 내보내기를 허용합니다.",
    impact:
      "등급을 local-only로 두면 실수로 클라우드 백업·GitHub PR·외부 API로 사내 프롬프트가 유출되는 것을 서버 보안 송출 게이트가 자동 차단합니다.",
    zone: "settings",
    zoneLabel: "보안 설정 보기",
  },
  {
    id: "change-units",
    category: "diff_eval",
    categoryLabel: "비교·판정",
    term: "Change Units",
    subtitle: "문장·단어·블록 단위 한/영 구조화 Diff",
    description:
      "단순 줄(line) 비교 대신 3-pass 한/영 분석기로 v1↔v2 변경을 추가(add)·삭제(remove)·수정(modify)·순서변경(reorder)·서식(format) 단위로 분해한 의미 단위입니다.",
    impact:
      "Substantive 필터를 켜면 줄바꿈·공백 노이즈가 사라지고 실제 모델 행동 변화를 일으킨 핵심 문장 수정만 골라 타임라인과 연결해 볼 수 있습니다.",
    zone: "timeline",
    zoneLabel: "Synced Diff 열기",
  },
  {
    id: "decision-timeline",
    category: "diff_eval",
    categoryLabel: "비교·판정",
    term: "Decision Timeline & Divergence",
    subtitle: "Arm A vs Arm B 행동 분기점(First Divergence) 디버깅",
    description:
      "두 프롬프트 버전(Arm A, Arm B)의 실행 과정을 턴·스텝 단위로 나란히 정렬해 어느 시점(도구 선택, 스킬 호출, 추론 결정)에서 처음 다른 행동을 했는지 시각화합니다.",
    impact:
      "최종 답변만 보고 왜 실패했는지 추측할 필요 없이, 처음 갈라진 스텝에서 원인 Change Unit으로 즉시 점프하여 버그 유발 문장을 찾아냅니다.",
    zone: "timeline",
    zoneLabel: "Decision Timeline 열기",
  },
  {
    id: "context-ledger",
    category: "execution",
    categoryLabel: "실행·모델",
    term: "Context Ledger",
    subtitle: "턴별 컨텍스트 9-세그먼트 토큰 분해",
    description:
      "매 턴 모델에 실제 전송된 컨텍스트를 harness_system, author_prompt, skill_body, tool_definitions, tool_results, excluded_private 등 9개 세그먼트로 정밀 분해합니다.",
    impact:
      "내 프롬프트보다 도구 결과나 불필요한 스킬 본문이 컨텍스트 창과 캐시 토큰을 얼마나 잠식하는지 한눈에 파악하고 다이어트할 수 있습니다.",
    zone: "timeline",
    zoneLabel: "Context 탭 보기",
  },
  {
    id: "verdict-fisher",
    category: "diff_eval",
    categoryLabel: "비교·판정",
    term: "Fisher 통계 판정 & p-value",
    subtitle: "우연한 운을 배제하는 통계적 승자 판정 기준",
    description:
      "단 1회 실행의 우연한 성공에 속지 않도록 다회차 반복 통과율(kA/nA vs kB/nB)과 양측 Fisher 정확 검정 p-value를 계산해 A wins, B wins, Tie, Hold, Tie unstable을 판정합니다.",
    impact:
      "네트워크/CLI 장애(env_failed)는 프롬프트 실패율에서 엄격히 분리되며, 통계적 근거가 부족하면 adoptionAllowed가 보류(hold)되어 성급한 프로덕션 배포를 막아줍니다.",
    zone: "timeline",
    zoneLabel: "Verdict Matrix 보기",
  },
  {
    id: "blind-vote",
    category: "diff_eval",
    categoryLabel: "비교·판정",
    term: "Blind Vote",
    subtitle: "버전 라벨을 숨긴 편향 없는 블라인드 쌍대 평가",
    description:
      "서버가 Arm A/B 및 버전 ID를 완전히 마스킹하고 좌/우 순서를 무작위로 섞어 응답과 산출물만 제시하는 사람 평가 모드입니다.",
    impact:
      "'내가 방금 고친 v2가 더 좋겠지'라는 확증 편향을 원천 제거하여 문체·설득력·코드 깔끔함을 객관적으로 투표할 수 있습니다.",
    zone: "timeline",
    zoneLabel: "Timeline에서 투표",
  },
  {
    id: "plugin-guard-rail",
    category: "security",
    categoryLabel: "보안·플러그인",
    term: "Plugin Guard & Left Rail",
    subtitle: "3단계 보안 스캔 후 왼쪽 메뉴에 전용 아이콘 추가",
    description:
      "모든 플러그인(Linter, Formatter, Reviewer, Grader, Redactor 등)은 ① 정적 AST/위험 패턴 스캔 → ② 최소 권한(네트워크/파일/비용 상한) 승인 → ③ 실행 직전 tree_sha256 해시 검증을 통과해야만 동작합니다.",
    impact:
      "승인·활성화된 플러그인은 VS Code/Remix처럼 왼쪽 내비게이션 레일에 에메랄드 활성 점과 함께 아이콘이 추가되어 1클릭 Quick Action으로 즉시 실행할 수 있습니다.",
    zone: "plugins",
    zoneLabel: "Plugins 관리 열기",
  },
];

function resolveWorkshopBadges(w: WorkshopDTO): {
  primaryBadge: string;
  badgeTone: "common" | "claude" | "agy";
  subLabel: string;
} {
  const idLower = w.workshopId.toLowerCase();
  const nameLower = w.name.toLowerCase();
  const modelsJoined = w.steps
    .map((s) => s.targetModel.toLowerCase())
    .join(" ");

  if (
    idLower.includes("claude") ||
    nameLower.includes("claude") ||
    modelsJoined.includes("claude")
  ) {
    return {
      primaryBadge: "Claude Code",
      badgeTone: "claude",
      subLabel: "Vendor · Opus / Sonnet",
    };
  }
  if (
    idLower.includes("antigravity") ||
    nameLower.includes("antigravity") ||
    modelsJoined.includes("antigravity") ||
    modelsJoined.includes("agy")
  ) {
    return {
      primaryBadge: "Antigravity",
      badgeTone: "agy",
      subLabel: "Model · Neon / Hydrogen",
    };
  }
  if (
    idLower.includes("quickstart") ||
    w.layerTags.includes("common") ||
    w.steps.some((s) => s.layer === "common")
  ) {
    return {
      primaryBadge: "Common",
      badgeTone: "common",
      subLabel: "공통 기초 · 모든 모델",
    };
  }
  if (w.layerTags.includes("vendor")) {
    return {
      primaryBadge: "Claude Code",
      badgeTone: "claude",
      subLabel: "Vendor Layer",
    };
  }
  return {
    primaryBadge: "Common",
    badgeTone: "common",
    subLabel: w.layerTags.join(" · ") || "Interactive",
  };
}

function extractLeadingTrackNumber(name: string): number | null {
  const match = /^\s*(\d+)\s*[.)\-:]/.exec(name);
  if (!match) return null;
  const parsed = Number.parseInt(match[1], 10);
  return Number.isFinite(parsed) ? parsed : null;
}

export function sortWorkshopsAscending(
  workshops: readonly WorkshopDTO[],
): WorkshopDTO[] {
  const toneRank: Record<"common" | "claude" | "agy", number> = {
    common: 0,
    claude: 1,
    agy: 2,
  };
  return [...workshops].sort((a, b) => {
    const numA = extractLeadingTrackNumber(a.name);
    const numB = extractLeadingTrackNumber(b.name);
    if (numA !== null && numB !== null && numA !== numB) {
      return numA - numB;
    }
    if (numA !== null && numB === null) return -1;
    if (numA === null && numB !== null) return 1;

    const rankA = toneRank[resolveWorkshopBadges(a).badgeTone];
    const rankB = toneRank[resolveWorkshopBadges(b).badgeTone];
    if (rankA !== rankB) return rankA - rankB;

    return a.name.localeCompare(b.name, "ko");
  });
}

function resolveStepClientChip(step: WorkshopStepDTO): {
  label: string;
  tone: "" | "warn" | "pass";
} {
  const target = step.targetModel.toLowerCase();
  if (target.includes("antigravity") || target.includes("agy")) {
    return { label: "Antigravity", tone: "pass" };
  }
  if (target.includes("claude") || target.includes("anthropic")) {
    return { label: "Claude Code", tone: "warn" };
  }
  if (
    target.includes("codex") ||
    target.includes("openai") ||
    target.includes("gpt")
  ) {
    return { label: "OpenAI / Codex", tone: "" };
  }
  return { label: "Common", tone: "" };
}

function renderInlineMarkdown(
  text: string,
  keyPrefix: string,
): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const pattern = /(`[^`]+`|\*\*[^*]+\*\*)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let partIdx = 0;

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith("`") && token.endsWith("`") && token.length >= 2) {
      nodes.push(
        <code
          key={`${keyPrefix}-code-${partIdx}`}
          className="md-inline-code"
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (
      token.startsWith("**") &&
      token.endsWith("**") &&
      token.length >= 4
    ) {
      nodes.push(
        <strong key={`${keyPrefix}-bold-${partIdx}`}>
          {renderInlineMarkdown(token.slice(2, -2), `${keyPrefix}-b-${partIdx}`)}
        </strong>,
      );
    } else {
      nodes.push(token);
    }
    partIdx += 1;
    lastIndex = match.index + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }

  return nodes;
}

export function renderSafeMarkdown(content: string): React.ReactNode {
  const lines = content.replace(/\r\n/g, "\n").split("\n");
  const blocks: React.ReactNode[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (trimmed === "") {
      i += 1;
      continue;
    }

    // Fenced code blocks ```
    if (trimmed.startsWith("```")) {
      const codeLines: string[] = [];
      i += 1;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i += 1;
      }
      if (i < lines.length && lines[i].trim().startsWith("```")) {
        i += 1;
      }
      blocks.push(
        <pre key={`code-${blocks.length}`} className="md-code-block">
          <code>{codeLines.join("\n")}</code>
        </pre>,
      );
      continue;
    }

    // Headings (# / ## / ###)
    const h3Match = /^###+\s+(.+)$/.exec(trimmed);
    if (h3Match) {
      const key = `h3-${blocks.length}`;
      blocks.push(
        <h5 key={key} className="md-h3">
          {renderInlineMarkdown(h3Match[1], key)}
        </h5>,
      );
      i += 1;
      continue;
    }
    const h2Match = /^##\s+(.+)$/.exec(trimmed);
    if (h2Match) {
      const key = `h2-${blocks.length}`;
      blocks.push(
        <h4 key={key} className="md-h2">
          {renderInlineMarkdown(h2Match[1], key)}
        </h4>,
      );
      i += 1;
      continue;
    }
    const h1Match = /^#\s+(.+)$/.exec(trimmed);
    if (h1Match) {
      const key = `h1-${blocks.length}`;
      blocks.push(
        <h4 key={key} className="md-h1">
          {renderInlineMarkdown(h1Match[1], key)}
        </h4>,
      );
      i += 1;
      continue;
    }

    // Unordered list (- / *)
    if (/^\s*[-*]\s+.+$/.test(line)) {
      const items: string[] = [];
      while (i < lines.length) {
        const ulMatch = /^\s*[-*]\s+(.+)$/.exec(lines[i]);
        if (!ulMatch) break;
        items.push(ulMatch[1]);
        i += 1;
      }
      const listKey = `ul-${blocks.length}`;
      blocks.push(
        <ul key={listKey} className="md-list">
          {items.map((item, idx) => (
            <li key={`${listKey}-${idx}`}>
              {renderInlineMarkdown(item, `${listKey}-${idx}`)}
            </li>
          ))}
        </ul>,
      );
      continue;
    }

    // Ordered list (1. / 2. ...)
    if (/^\s*\d+\.\s+.+$/.test(line)) {
      const items: string[] = [];
      while (i < lines.length) {
        const olMatch = /^\s*\d+\.\s+(.+)$/.exec(lines[i]);
        if (!olMatch) break;
        items.push(olMatch[1]);
        i += 1;
      }
      const listKey = `ol-${blocks.length}`;
      blocks.push(
        <ol key={listKey} className="md-list">
          {items.map((item, idx) => (
            <li key={`${listKey}-${idx}`}>
              {renderInlineMarkdown(item, `${listKey}-${idx}`)}
            </li>
          ))}
        </ol>,
      );
      continue;
    }

    // Paragraph (coalesce consecutive plain lines)
    const paraLines: string[] = [];
    while (i < lines.length) {
      const next = lines[i];
      const nextTrimmed = next.trim();
      if (
        nextTrimmed === "" ||
        nextTrimmed.startsWith("```") ||
        /^#{1,6}\s+/.test(nextTrimmed) ||
        /^\s*[-*]\s+/.test(next) ||
        /^\s*\d+\.\s+/.test(next)
      ) {
        break;
      }
      paraLines.push(nextTrimmed);
      i += 1;
    }
    if (paraLines.length > 0) {
      const pKey = `p-${blocks.length}`;
      blocks.push(
        <p key={pKey} className="prose">
          {renderInlineMarkdown(paraLines.join(" "), pKey)}
        </p>,
      );
    }
  }

  return <div className="md-prose">{blocks}</div>;
}

export const TutorialsView: React.FC<TutorialsViewProps> = ({
  client,
  workshops,
  projectDataClass,
  activeExperimentId,
  onNavigateZone,
  onImportWorkshop,
  onCheckStep,
  onExportExperimentStep,
}) => {
  const [tutorialsMode, setTutorialsMode] = useState<
    "workshops" | "academy" | "arena"
  >("workshops");
  const sortedWorkshops = useMemo(
    () => sortWorkshopsAscending(workshops),
    [workshops],
  );

  const [selectedWorkshopId, setSelectedWorkshopId] = useState(
    () => sortWorkshopsAscending(workshops)[0]?.workshopId ?? "",
  );
  const [layerFilter, setLayerFilter] = useState<
    "all" | "common" | "vendor" | "model"
  >("all");
  const [selectedStepId, setSelectedStepId] = useState(
    () => sortWorkshopsAscending(workshops)[0]?.steps[0]?.stepId ?? "",
  );
  const [starterDraft, setStarterDraft] = useState(
    () => sortWorkshopsAscending(workshops)[0]?.steps[0]?.starterPrompt ?? "",
  );
  const [editorResetNonce, setEditorResetNonce] = useState(0);
  const [showAnswerDiff, setShowAnswerDiff] = useState(false);
  const [revealedHintsCount, setRevealedHintsCount] = useState(0);
  const [approveTools, setApproveTools] = useState(false);
  const [checkBusy, setCheckBusy] = useState(false);
  const [checkResult, setCheckResult] = useState<StepCheckResultDTO | null>(
    null,
  );
  const [localStepStatuses, setLocalStepStatuses] = useState<
    Record<string, WorkshopStepDTO["status"]>
  >({});

  // Interactive Workbench Glossary state
  const [glossaryOpen, setGlossaryOpen] = useState(false);
  const [glossaryCategory, setGlossaryCategory] =
    useState<GlossaryCategory>("all");

  // Import & Export state
  const [importPath, setImportPath] = useState("");
  const [importCommit, setImportCommit] = useState("");
  const [importBusy, setImportBusy] = useState(false);
  const [exportTitle, setExportTitle] = useState("Case Study: Prompt Improvement");
  const [exportBusy, setExportBusy] = useState(false);

  // Guided Onboarding UI Tour state (F-46)
  const [tourOpen, setTourOpen] = useState(false);
  const [tourStepIdx, setTourStepIdx] = useState(0);

  const editorHostRef = useRef<HTMLDivElement | null>(null);
  const editorViewRef = useRef<EditorView | null>(null);
  const mergeHostRef = useRef<HTMLDivElement | null>(null);
  const mergeViewRef = useRef<MergeView | null>(null);

  const activeWorkshop =
    sortedWorkshops.find((w) => w.workshopId === selectedWorkshopId) ??
    sortedWorkshops[0];

  const filteredSteps = useMemo(() => {
    const allSteps = activeWorkshop?.steps ?? [];
    if (layerFilter === "all") return allSteps;
    return allSteps.filter((s) => s.layer === layerFilter);
  }, [activeWorkshop, layerFilter]);

  const currentStep =
    filteredSteps.find((s) => s.stepId === selectedStepId) ?? filteredSteps[0];

  // 1. Auto-select Built-in Workshop #1 & first step whenever workshops arrive from /api/tutorials
  useEffect(() => {
    if (sortedWorkshops.length === 0) return;
    const found = sortedWorkshops.find(
      (w) => w.workshopId === selectedWorkshopId,
    );
    if (!selectedWorkshopId || !found) {
      const firstWs = sortedWorkshops[0];
      setSelectedWorkshopId(firstWs.workshopId);
      if (
        layerFilter !== "all" &&
        !firstWs.steps.some((s) => s.layer === layerFilter)
      ) {
        setLayerFilter("all");
      }
      if (firstWs.steps.length > 0) {
        setSelectedStepId(firstWs.steps[0].stepId);
        setStarterDraft(firstWs.steps[0].starterPrompt);
      }
    }
  }, [sortedWorkshops, selectedWorkshopId, layerFilter]);

  // Ensure selectedStepId stays valid when switching workshops or layer filters
  useEffect(() => {
    if (!activeWorkshop) return;
    if (
      filteredSteps.length === 0 &&
      layerFilter !== "all" &&
      activeWorkshop.steps.length > 0
    ) {
      setLayerFilter("all");
      return;
    }
    if (
      filteredSteps.length > 0 &&
      (!selectedStepId || !filteredSteps.some((s) => s.stepId === selectedStepId))
    ) {
      setSelectedStepId(filteredSteps[0].stepId);
    }
  }, [activeWorkshop, filteredSteps, layerFilter, selectedStepId]);

  // Sync draft & reset transient check state whenever active workshop or step changes
  useEffect(() => {
    if (!currentStep) {
      setStarterDraft("");
      return;
    }
    setStarterDraft(currentStep.starterPrompt);
    setShowAnswerDiff(false);
    setRevealedHintsCount(0);
    setCheckResult(null);
    setApproveTools(false);
  }, [activeWorkshop?.workshopId, currentStep?.stepId, currentStep?.starterPrompt]);

  const onDraftChangeRef = useRef<(v: string) => void>(() => {});
  onDraftChangeRef.current = (v: string) => setStarterDraft(v);

  // Mount real CodeMirror 6 editor with CSP style nonce (N-03) and preloaded starter prompt
  useEffect(() => {
    const container = editorHostRef.current;
    if (tutorialsMode !== "workshops" || !container || !currentStep) return;

    const state = EditorState.create({
      doc: currentStep.starterPrompt,
      extensions: [
        ...getCodeMirrorCSPExtensions(),
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightActiveLine(),
        history(),
        markdown({ extensions: { remove: ["SetextHeading"] } }),
        syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
        keymap.of([...defaultKeymap, ...historyKeymap]),
        EditorView.lineWrapping,
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            onDraftChangeRef.current(update.state.doc.toString());
          }
        }),
      ],
    });
    const view = new EditorView({ state, parent: container });
    editorViewRef.current = view;

    return () => {
      view.destroy();
      editorViewRef.current = null;
    };
  }, [
    tutorialsMode,
    activeWorkshop?.workshopId,
    currentStep?.stepId,
    currentStep?.starterPrompt,
    editorResetNonce,
  ]);

  // Mount real CodeMirror 6 MergeView for Verified Answer Diff with CSP style nonce (N-03)
  useEffect(() => {
    const container = mergeHostRef.current;
    if (
      tutorialsMode !== "workshops" ||
      !container ||
      !showAnswerDiff ||
      !currentStep
    ) {
      return;
    }

    const commonExtensions = [
      ...getCodeMirrorCSPExtensions(),
      lineNumbers(),
      markdown({ extensions: { remove: ["SetextHeading"] } }),
      syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
      EditorView.editable.of(false),
      EditorState.readOnly.of(true),
      EditorView.lineWrapping,
    ];
    const mv = new MergeView({
      parent: container,
      a: {
        doc: starterDraft,
        extensions: commonExtensions,
      },
      b: {
        doc: currentStep.verifiedAnswer,
        extensions: commonExtensions,
      },
      highlightChanges: true,
      gutter: true,
    });
    mergeViewRef.current = mv;

    return () => {
      mv.destroy();
      mergeViewRef.current = null;
    };
  }, [tutorialsMode, showAnswerDiff, starterDraft, currentStep]);

  const getEffectiveStepStatus = (
    workshopId: string,
    step: WorkshopStepDTO,
  ): WorkshopStepDTO["status"] => {
    return localStepStatuses[`${workshopId}:${step.stepId}`] ?? step.status;
  };

  const handleSelectWorkshopCard = (ws: WorkshopDTO) => {
    setSelectedWorkshopId(ws.workshopId);
    setLayerFilter("all");
    if (ws.steps.length > 0) {
      setSelectedStepId(ws.steps[0].stepId);
    }
  };

  const handleResetStarter = () => {
    if (!currentStep) return;
    setStarterDraft(currentStep.starterPrompt);
    setCheckResult(null);
    setEditorResetNonce((n) => n + 1);
  };

  const handleRunGradedCheck = async () => {
    if (!activeWorkshop || !currentStep) return;
    setCheckBusy(true);
    try {
      const res = await onCheckStep(
        activeWorkshop.workshopId,
        currentStep.stepId,
        starterDraft,
        approveTools,
      );
      if (res) {
        setCheckResult(res);
        setLocalStepStatuses((prev) => ({
          ...prev,
          [`${activeWorkshop.workshopId}:${currentStep.stepId}`]: res.passed
            ? "passed"
            : "failed",
        }));
      }
    } finally {
      setCheckBusy(false);
    }
  };

  const visibleGlossaryItems = useMemo(() => {
    if (glossaryCategory === "all") return WORKBENCH_GLOSSARY_ITEMS;
    return WORKBENCH_GLOSSARY_ITEMS.filter(
      (item) => item.category === glossaryCategory,
    );
  }, [glossaryCategory]);

  const stepHints = currentStep?.hints ?? [];
  const activeTourStep = ONBOARDING_TOUR_STEPS[tourStepIdx];

  return (
    <div className="main-stage" data-testid="tutorials-view">
      <div className="stage-header">
        <div className="stage-header-group">
          <span className="badge-mono" data-zone="tutorials">
            Tutorials
          </span>
          <h2 className="type-heading">
            인터랙티브 실습 워크숍 &amp; 옵션 가이드 (Tutorials)
          </h2>
          <HelpTip
            align="left"
            title="격리 실습 슬롯 & 결정론적 채점"
            body="내장 워크숍의 스타터 프롬프트를 에디터에서 직접 고치고 채점 버튼을 누르면, 격리된 슬롯에서 즉시 정적 구조 검사와 정규식 채점기가 실행되어 통과 여부를 알려줍니다."
            impact="모든 실습은 run_kind=tutorial로 격리 기록되므로 실제 프로젝트의 공식 실험 통계(Verdict)를 오염시키지 않습니다."
          />
          <span className="type-micro mono muted">
            격리 규칙: private/ 차단 · mcp_servers 차단 · 플러그인 자동설치 없음
          </span>
        </div>

        <div className="stage-header-group">
          <button
            type="button"
            className={`btn btn-sm${glossaryOpen ? " btn-primary" : ""}`}
            aria-expanded={glossaryOpen}
            onClick={() => setGlossaryOpen((v) => !v)}
            data-testid="toggle-workbench-glossary"
          >
            <IconHelp size={13} />
            <span>
              {glossaryOpen
                ? "핵심 옵션 & 용어 가이드 닫기"
                : "핵심 옵션 & 용어 가이드 (9)"}
            </span>
          </button>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              setTourStepIdx(0);
              setTourOpen((v) => !v);
            }}
          >
            <IconSparkles size={13} />
            <span>{tourOpen ? "화면 투어 닫기" : "6단계 화면 투어"}</span>
          </button>
        </div>
      </div>

      {/* Top-Level Tutorials Mode Tabs (Workshops vs F-57 AI Client Academies vs F-58 Arena) */}
      <div
        className="tutorials-mode-tabs"
        role="tablist"
        aria-label="Tutorials 학습 모드 전환"
        data-testid="tutorials-mode-tabs"
      >
        <button
          type="button"
          role="tab"
          aria-selected={tutorialsMode === "workshops"}
          className={`filter-chip${tutorialsMode === "workshops" ? " active" : ""}`}
          onClick={() => setTutorialsMode("workshops")}
          data-testid="tutorials-tab-workshops"
        >
          <span>인터랙티브 워크숍 (Workshops)</span>
          <span className="badge-mono">{sortedWorkshops.length}</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tutorialsMode === "academy"}
          className={`filter-chip${tutorialsMode === "academy" ? " active" : ""}`}
          onClick={() => setTutorialsMode("academy")}
          data-testid="tutorials-tab-academy"
        >
          <IconAcademy size={14} />
          <span>AI Client Academies (Anthropic · OpenAI · Google)</span>
          <span className="badge-mono pass">3사 공식 · 9개 모듈</span>
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tutorialsMode === "arena"}
          className={`filter-chip${tutorialsMode === "arena" ? " active" : ""}`}
          onClick={() => setTutorialsMode("arena")}
          data-testid="tutorials-tab-arena"
        >
          <IconTrophy size={14} />
          <span>Prompt Level Test 아레나</span>
          <span className="badge-mono">5 Tiers · 10 Challenges</span>
        </button>
      </div>

      {/* Guided Onboarding UI Tour Overlay (F-46) */}
      {tourOpen && activeTourStep && (
        <div className="stage-header" data-testid="onboarding-ui-tour">
          <div className="tour-banner">
            <div className="row-between">
              <strong className="type-heading">
                화면 가이드 ({tourStepIdx + 1}/{ONBOARDING_TOUR_STEPS.length}):{" "}
                {activeTourStep.title} ({activeTourStep.shortcut})
              </strong>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                onClick={() => setTourOpen(false)}
              >
                <span>닫기</span>
              </button>
            </div>
            <p className="prose">{activeTourStep.summary}</p>
            <div className="row-between">
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={tourStepIdx === 0}
                  onClick={() => setTourStepIdx((i) => Math.max(0, i - 1))}
                >
                  <span>이전</span>
                </button>
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={tourStepIdx >= ONBOARDING_TOUR_STEPS.length - 1}
                  onClick={() =>
                    setTourStepIdx((i) =>
                      Math.min(ONBOARDING_TOUR_STEPS.length - 1, i + 1),
                    )
                  }
                >
                  <span>다음 단계</span>
                </button>
              </div>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => onNavigateZone(activeTourStep.zone)}
              >
                <span>해당 화면 열기 ({activeTourStep.shortcut})</span>
              </button>
            </div>
          </div>
        </div>
      )}

      <div className="stage-scroll stack-md">
        {/* Interactive "핵심 옵션 & 용어 가이드 (Workbench Glossary)" Panel */}
        {glossaryOpen && (
          <section
            className="ui-card stack-md"
            data-testid="workbench-glossary-panel"
          >
            <div className="row-between">
              <div className="stack-sm">
                <h3 className="type-heading">
                  핵심 옵션 &amp; 용어 가이드 (Workbench Glossary)
                </h3>
                <p className="prose">
                  zoorompt의 각 실행 옵션과 분석 지표가 실제로 무엇을 바꾸는지 한눈에
                  확인하고 해당 화면으로 바로 이동할 수 있습니다.
                </p>
              </div>
              <div className="filter-group" role="group" aria-label="용어 카테고리 필터">
                {(
                  [
                    ["all", "전체 (9)"],
                    ["execution", "실행·모델 (3)"],
                    ["diff_eval", "비교·판정 (4)"],
                    ["security", "보안·플러그인 (2)"],
                  ] as const
                ).map(([cat, label]) => (
                  <button
                    key={cat}
                    type="button"
                    className={`filter-chip${
                      glossaryCategory === cat ? " active" : ""
                    }`}
                    onClick={() => setGlossaryCategory(cat)}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>

            <div className="glossary-grid">
              {visibleGlossaryItems.map((item) => (
                <article key={item.id} className="glossary-card">
                  <div className="row-between">
                    <span className="badge-mono">{item.categoryLabel}</span>
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={() => onNavigateZone(item.zone)}
                    >
                      <span>{item.zoneLabel} →</span>
                    </button>
                  </div>
                  <strong className="type-heading mono">{item.term}</strong>
                  <span className="type-micro secondary">{item.subtitle}</span>
                  <p className="type-micro secondary">{item.description}</p>
                  <div className="help-tip-impact">
                    <span className="help-tip-impact-label">옵션 변경 영향:</span>{" "}
                    {item.impact}
                  </div>
                </article>
              ))}
            </div>
          </section>
        )}

        {/* AI Client Academy Hub (F-57) & Prompt Level Test Arena (F-58) */}
        {tutorialsMode === "academy" ? (
          <AcademyHubPanel
            client={client}
            renderLessonMarkdown={renderSafeMarkdown}
          />
        ) : tutorialsMode === "arena" ? (
          <ArenaHubPanel client={client} />
        ) : (
          <>
        {/* Built-in & Imported Workshop Visual Selector Cards */}
        <section className="stack-sm">
          <div className="row-between">
            <div className="row-inline">
              <h3 className="type-heading">
                실습 워크숍 선택 ({sortedWorkshops.length})
              </h3>
              <span className="type-micro muted">
                카드를 클릭하면 첫 번째 단계의 스타터 프롬프트가 에디터에 바로 로드됩니다.
              </span>
            </div>
            <div className="filter-group" role="group" aria-label="스텝 레이어 필터">
              <span className="type-micro muted">Layer 필터:</span>
              {(["all", "common", "vendor", "model"] as const).map((layer) => (
                <button
                  key={layer}
                  type="button"
                  className={`filter-chip mono${
                    layerFilter === layer ? " active" : ""
                  }`}
                  onClick={() => setLayerFilter(layer)}
                >
                  {layer}
                </button>
              ))}
            </div>
          </div>

          {sortedWorkshops.length > 0 ? (
            <div className="workshop-card-grid" data-testid="workshop-card-grid">
              {sortedWorkshops.map((w) => {
                const isSelected = activeWorkshop?.workshopId === w.workshopId;
                const badgeInfo = resolveWorkshopBadges(w);
                const passedSteps = w.steps.filter(
                  (st) => getEffectiveStepStatus(w.workshopId, st) === "passed",
                ).length;
                const totalSteps = w.steps.length;
                const allDone = totalSteps > 0 && passedSteps === totalSteps;

                return (
                  <button
                    key={w.workshopId}
                    type="button"
                    className={`workshop-card${isSelected ? " active" : ""}`}
                    aria-pressed={isSelected}
                    onClick={() => handleSelectWorkshopCard(w)}
                    data-testid={`workshop-card-${w.workshopId}`}
                  >
                    <div className="row-between">
                      <span
                        className={`badge-mono${
                          badgeInfo.badgeTone === "claude"
                            ? " warn"
                            : badgeInfo.badgeTone === "agy"
                              ? " pass"
                              : ""
                        }`}
                      >
                        {badgeInfo.primaryBadge}
                      </span>
                      <span className="mono type-micro muted">
                        {totalSteps} steps
                      </span>
                    </div>

                    <strong className="type-heading">{w.name}</strong>

                    <div className="row-between">
                      <span className="type-micro muted">{badgeInfo.subLabel}</span>
                      <span className="row-inline mono type-micro">
                        {w.steps.map((st) => {
                          const stStatus = getEffectiveStepStatus(
                            w.workshopId,
                            st,
                          );
                          return (
                            <span
                              key={st.stepId}
                              className={`dot ${
                                stStatus === "passed"
                                  ? "dot-pass"
                                  : stStatus === "failed"
                                    ? "dot-warn"
                                    : "dot-muted"
                              }`}
                            />
                          );
                        })}
                        <span className={allDone ? "badge-mono pass" : "muted"}>
                          {passedSteps}/{totalSteps} 완료
                        </span>
                      </span>
                    </div>
                  </button>
                );
              })}
            </div>
          ) : (
            <div className="empty-state-box">
              <p className="prose">
                내장 워크숍을 불러오는 중이거나 등록된 워크숍이 없습니다. 아래에서
                로컬 폴더 또는 40자리 커밋 고정 Git 워크숍을 가져올 수 있습니다.
              </p>
            </div>
          )}
        </section>

        {/* Workshop Step Selector & Active Interactive Step */}
        <div className="tutorial-step-split">
          <section className="stack-sm">
            <div className="row-between">
              <h3 className="type-heading">
                실습 단계 목록 ({filteredSteps.length})
              </h3>
              {activeWorkshop && (
                <span className="type-micro mono muted">
                  {activeWorkshop.commitSha
                    ? activeWorkshop.commitSha.slice(0, 10)
                    : "built-in"}
                </span>
              )}
            </div>

            {filteredSteps.length === 0 ? (
              <div className="empty-state-box">
                <p className="prose">
                  현재 선택한 레이어 필터에 해당하는 실습 단계가 없습니다.
                </p>
              </div>
            ) : (
              <div className="flat-list">
                {filteredSteps.map((step, idx) => {
                  const effStatus = activeWorkshop
                    ? getEffectiveStepStatus(activeWorkshop.workshopId, step)
                    : step.status;
                  const clientChip = resolveStepClientChip(step);
                  return (
                    <button
                      key={step.stepId}
                      type="button"
                      className={`flat-row tutorial-step-item${
                        currentStep?.stepId === step.stepId ? " active" : ""
                      }`}
                      onClick={() => setSelectedStepId(step.stepId)}
                    >
                      <span className="stack-xs minw-0">
                        <span className="tutorial-step-title">
                          <span className="mono type-micro muted">
                            {idx + 1}.{" "}
                          </span>
                          <span>{step.title}</span>
                        </span>
                        <span className="row-inline type-micro">
                          <span
                            className={`badge-mono${
                              clientChip.tone ? ` ${clientChip.tone}` : ""
                            }`}
                          >
                            {clientChip.label}
                          </span>
                          {effStatus === "passed" && (
                            <span className="badge-mono pass">통과 ✓</span>
                          )}
                          {effStatus === "failed" && (
                            <span className="badge-mono warn">재시도</span>
                          )}
                        </span>
                      </span>
                    </button>
                  );
                })}
              </div>
            )}

            {/* Quick Tip Box when Glossary is closed */}
            {!glossaryOpen && (
              <div className="ui-card stack-sm">
                <div className="row-between">
                  <strong className="type-micro">
                    옵션이 헷갈리나요? (harness / effort / Fisher Verdict)
                  </strong>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => setGlossaryOpen(true)}
                  >
                    <span>용어 가이드 열기</span>
                  </button>
                </div>
                <p className="type-micro secondary">
                  우측 상단 또는 위 버튼을 누르면 zoorompt의 9가지 핵심 옵션과 판정
                  기준이 무엇을 바꾸는지 쉬운 한국어 설명으로 확인할 수 있습니다.
                </p>
              </div>
            )}

            {/* Collapsible Custom Git / Local Workshop Loader */}
            <details className="details-disclosure">
              <summary className="details-summary">
                <span>외부 워크숍 가져오기 (로컬 폴더 / 40-hex 커밋 고정 Git)</span>
                <span className="mono type-micro muted">Import</span>
              </summary>
              <div className="details-body stack-sm">
                <input
                  type="text"
                  className="input-control"
                  placeholder="로컬 워크숍 폴더 경로 또는 Git URL"
                  value={importPath}
                  onChange={(e) => setImportPath(e.target.value)}
                />
                <input
                  type="text"
                  className="input-control mono"
                  placeholder="40자리 커밋 SHA (Git URL 사용 시 필수)"
                  value={importCommit}
                  onChange={(e) => setImportCommit(e.target.value)}
                />
                <button
                  type="button"
                  className="btn btn-sm"
                  disabled={!importPath.trim() || importBusy}
                  onClick={() => {
                    const trimmed = importPath.trim();
                    if (!trimmed) return;
                    setImportBusy(true);
                    const isGit =
                      trimmed.includes("://") || trimmed.startsWith("git@");
                    void onImportWorkshop({
                      localPath: isGit ? undefined : trimmed,
                      gitUrl: isGit ? trimmed : undefined,
                      commitSha: importCommit.trim() || undefined,
                    })
                      .then((ws) => {
                        if (ws) {
                          setSelectedWorkshopId(ws.workshopId);
                          setLayerFilter("all");
                          if (ws.steps.length > 0) {
                            setSelectedStepId(ws.steps[0].stepId);
                          }
                          setImportPath("");
                          setImportCommit("");
                        }
                      })
                      .finally(() => setImportBusy(false));
                  }}
                >
                  <span>
                    {importBusy ? "가져오는 중..." : "격리 워크숍 가져오기 (Import)"}
                  </span>
                </button>
              </div>
            </details>
          </section>

          {/* CodeMirror 6 Starter Editor, Hints, Real Server Graded Check & MergeView Answer Diff */}
          {currentStep && (
            <section className="stack-sm">
              <div className="row-between">
                <h3 className="type-heading">{currentStep.title}</h3>
                <span className="mono type-micro muted">
                  {resolveStepClientChip(currentStep).label} ·{" "}
                  {currentStep.targetModel}
                </span>
              </div>
              {renderSafeMarkdown(currentStep.instructions)}

              {/* Progressive Hints Disclosure */}
              {stepHints.length > 0 && (
                <div className="ui-card stack-sm">
                  <div className="row-between">
                    <span className="type-micro muted">
                      단계별 힌트 ({revealedHintsCount}/{stepHints.length} 열림)
                    </span>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={revealedHintsCount >= stepHints.length}
                      onClick={() => setRevealedHintsCount((c) => c + 1)}
                    >
                      <span>다음 힌트 보기 (Reveal Next Hint)</span>
                    </button>
                  </div>
                  {stepHints.slice(0, revealedHintsCount).map((hint, idx) => (
                    <p key={idx} className="prose">
                      {hint}
                    </p>
                  ))}
                </div>
              )}

              <div className="sandbox-frame-wrap">
                <div className="sandbox-frame-head">
                  <span>
                    실습 프롬프트 에디터 (CodeMirror 6 · run_kind = tutorial)
                  </span>
                  <div className="row-inline">
                    <span>{starterDraft.split("\n").length} lines</span>
                    <button
                      type="button"
                      className="btn btn-sm btn-ghost"
                      onClick={handleResetStarter}
                    >
                      <span>초기화</span>
                    </button>
                  </div>
                </div>
                <div
                  ref={editorHostRef}
                  className="cm-host"
                  data-testid="tutorial-cm6-editor"
                />
              </div>

              {currentStep.toolsRequested.length > 0 && (
                <label className="row-inline type-micro">
                  <input
                    type="checkbox"
                    checked={approveTools}
                    onChange={(e) => setApproveTools(e.target.checked)}
                  />
                  <span>
                    실습 스텝 도구 사용 명시적 승인:{" "}
                    <span className="mono">
                      {currentStep.toolsRequested.join(", ")}
                    </span>
                  </span>
                </label>
              )}

              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-primary"
                  disabled={
                    checkBusy ||
                    (currentStep.toolsRequested.length > 0 && !approveTools)
                  }
                  onClick={() => void handleRunGradedCheck()}
                >
                  <span>
                    {checkBusy
                      ? "격리 슬롯에서 채점 중..."
                      : "답안 채점하기 (Check Solution)"}
                  </span>
                </button>
                <button
                  type="button"
                  className="btn"
                  onClick={() => setShowAnswerDiff((v) => !v)}
                >
                  <span>
                    {showAnswerDiff
                      ? "모범 답안 비교 숨기기"
                      : "모범 답안과 나란히 비교 (Answer Diff)"}
                  </span>
                </button>
              </div>

              {/* REAL Server StepCheckResult Breakdown */}
              {checkResult && (
                <div
                  className="ui-card stack-sm"
                  data-severity={checkResult.passed ? "success" : "warn"}
                  data-testid="tutorial-check-result"
                >
                  <div className="row-between">
                    <strong>
                      채점 결과:{" "}
                      {checkResult.passed
                        ? "통과 (PASSED)"
                        : "보완 필요 (NEEDS REVISION)"}{" "}
                      ({checkResult.status})
                    </strong>
                    <span className="mono type-micro muted">
                      cost ${checkResult.totalCostUsd.toFixed(4)}
                    </span>
                  </div>

                  {checkResult.feedback.length > 0 && (
                    <div className="stack-sm">
                      {checkResult.feedback.map((fb, idx) => (
                        <p key={idx} className="prose">
                          {fb}
                        </p>
                      ))}
                    </div>
                  )}

                  {checkResult.diagnostics.length > 0 && (
                    <div className="stack-sm">
                      <span className="type-micro muted">
                        구조 진단 ({checkResult.diagnostics.length})
                      </span>
                      {checkResult.diagnostics.map((d, idx) => (
                        <div key={idx} className="mono type-micro">
                          [{d.severity}] {d.code} ({d.file}:{d.line}): {d.message}
                        </div>
                      ))}
                    </div>
                  )}

                  {checkResult.caseResults.map((cr, idx) => (
                    <div key={idx} className="hairline-row stack-sm">
                      <div className="row-between mono type-micro">
                        <strong>
                          Case {cr.caseId.slice(0, 14)} ({cr.runKind})
                        </strong>
                        <span
                          className={`badge-mono ${cr.passed ? "pass" : "fail"}`}
                        >
                          {cr.status}
                        </span>
                      </div>
                      {cr.graderResults.map((gr, gIdx) => (
                        <div key={gIdx} className="row-between type-micro mono">
                          <span>
                            {gr.graderId}: {gr.reason}
                          </span>
                          <span
                            className={`badge-mono ${
                              gr.result === "pass" ? "pass" : "fail"
                            }`}
                          >
                            {gr.result}
                          </span>
                        </div>
                      ))}
                    </div>
                  ))}
                </div>
              )}

              {/* Real CodeMirror 6 MergeView Verified Answer Diff */}
              {showAnswerDiff && (
                <div className="sandbox-frame-wrap">
                  <div className="sandbox-frame-head">
                    <span>
                      모범 답안 비교 (내 작성 답안 ↔ 검증된 모범 답안)
                    </span>
                    <span>@codemirror/merge</span>
                  </div>
                  <div
                    ref={mergeHostRef}
                    className="cm-host cm-merge-host"
                    data-testid="tutorial-answer-merge-view"
                  />
                </div>
              )}
            </section>
          )}
        </div>

        {/* Export Shareable Experiment to Tutorial Step */}
        <section className="hairline-row stack-sm">
          <div className="row-inline">
            <h3 className="type-heading">
              검증된 실험을 새 튜토리얼 스텝으로 내보내기
            </h3>
            <HelpTip
              align="left"
              title="실험 → 실습 스텝 변환"
              body="실제 A/B 실험에서 승자가 검증된 프롬프트 개선 사례를 팀원 온보딩용 실습 스텝으로 추출합니다."
              impact="민감 데이터 보호를 위해 프로젝트 데이터 등급이 shareable인 경우에만 활성화됩니다."
            />
          </div>
          {projectDataClass !== "shareable" ? (
            <div className="banner-notice warn">
              현재 프로젝트 데이터 등급은{" "}
              <span className="mono">{projectDataClass}</span> 입니다.{" "}
              <span className="mono">shareable</span> 등급 프로젝트의 실험만 재사용
              가능한 학습 워크숍으로 내보낼 수 있습니다.
            </div>
          ) : null}
          <div className="row-inline">
            <input
              type="text"
              className="input-control"
              value={exportTitle}
              onChange={(e) => setExportTitle(e.target.value)}
              placeholder="내보낼 튜토리얼 스텝 제목"
            />
            <button
              type="button"
              className="btn"
              disabled={
                exportBusy ||
                projectDataClass !== "shareable" ||
                !activeExperimentId
              }
              onClick={() => {
                if (!activeExperimentId) return;
                setExportBusy(true);
                void onExportExperimentStep(
                  activeExperimentId,
                  exportTitle.trim() || "Exported Step",
                ).finally(() => setExportBusy(false));
              }}
            >
              <span>
                {exportBusy ? "내보내는 중..." : "실험을 튜토리얼 스텝으로 내보내기"}
              </span>
            </button>
          </div>
        </section>

        {/* Collapsible Education Hub: Live AI Client Academies & Prompt Level Test Arena (F-58) */}
        <details
          className="details-disclosure card-subtle academy-roadmap-box"
          data-testid="academy-roadmap-box"
        >
          <summary className="details-summary">
            <span className="row-inline">
              <IconAcademy size={15} />
              <strong>
                Education Hub · AI Client Academies &amp; Prompt Level Test Arena (LIVE)
              </strong>
            </span>
            <span className="badge-mono pass">Academies &amp; Arena Live</span>
          </summary>
          <div className="details-body split-2">
            <article className="glossary-card">
              <div className="row-between">
                <span className="badge-mono pass">LIVE · $0 Keyless</span>
                <span className="type-micro mono muted">
                  Anthropic · OpenAI · Google (9 Modules)
                </span>
              </div>
              <strong className="type-heading">
                AI Client Academies (Anthropic · OpenAI · Google 공식 아카데미 실습)
              </strong>
              <p className="type-micro secondary">
                Anthropic, OpenAI, Google 3사의 공식 프롬프트 엔지니어링·에이전트
                스킬 아카데미 9개 모듈을 API 키 없이 $0 로컬 결정론적 채점기로
                직접 풀며 체득합니다. 모든 모듈에는 F-16 공식 출처 링크와 SHA-256
                인용 해시가 고정되어 있습니다.
              </p>
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  onClick={() => setTutorialsMode("academy")}
                  data-testid="roadmap-open-academy-btn"
                >
                  <IconAcademy size={13} />
                  <span>AI Client Academies 열기 →</span>
                </button>
              </div>
            </article>

            <article className="glossary-card">
              <div className="row-between">
                <span className="badge-mono pass">LIVE · 5 Tiers</span>
                <span className="type-micro mono muted">
                  Bronze–Master · 10 Challenges
                </span>
              </div>
              <strong className="type-heading">
                Prompt Level Test (알고리즘 코딩테스트형 프롬프트 레벨 테스트)
              </strong>
              <p className="type-micro secondary">
                주어진 공개 샘플·비공개 Sealed Holdout·Adversarial Canary·토큰
                예산 제약을 모두 통과하는 프롬프트를 설계하고, Accuracy ·
                Consistency · Token Economy 1000점 만점과 영수증 해시로 레벨을
                검증합니다.
              </p>
              <div className="row-inline">
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  onClick={() => setTutorialsMode("arena")}
                  data-testid="roadmap-open-arena-btn"
                >
                  <IconTrophy size={13} />
                  <span>Prompt Level Test 아레나 열기 →</span>
                </button>
              </div>
            </article>
          </div>
        </details>
          </>
        )}
      </div>
    </div>
  );
};
