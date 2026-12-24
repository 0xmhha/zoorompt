import type {
  AuditEntryDTO,
  BlindPairDTO,
  CaseDTO,
  CatalogPluginDTO,
  ClaimDTO,
  DiagnosticDTO,
  DoctorCheckDTO,
  ExperimentSummaryDTO,
  HistorySearchItemDTO,
  InstalledPluginDTO,
  PluginScanReportDTO,
  ProjectDTO,
  ReleaseDTO,
  ReviewFindingDTO,
  RuleEvidenceSummaryDTO,
  RunContextLedgerDTO,
  RunTimelineDTO,
  RunnerInfoDTO,
  ScenarioDTO,
  SecretStatusItem,
  SyncedDiffBundleDTO,
  UICardDTO,
  VersionDTO,
  WorkshopDTO,
} from "../api/schemas";

/**
 * Hand-crafted anonymized synthetic fixtures matching api/schema/fixtures/*.json.
 * N-07 & N-08 compliant: zero raw data, zero real secrets, zero external URLs.
 */

export const DEMO_PROJECTS: ProjectDTO[] = [
  {
    id: "01JF9Z0003PRJ0000000000001",
    name: "sample-chart-skill",
    dataClass: "local-only",
    createdAt: "2026-12-22T13:30:00Z",
  },
  {
    id: "01JF9Z0003PRJ0000000000002",
    name: "shareable-sql-helper",
    dataClass: "shareable",
    createdAt: "2026-12-22T13:45:00Z",
  },
];

export const V1_CONTENT = `---
name: sample-chart-skill
description: Generate HTML revenue charts from CSV input data.
version: 1.0.0
---

## Safety Rules
- 가능하면 표준 라이브러리만 사용합니다.
- 임시 파일은 작업 폴더에 저장해요.

## Output Format
Keep response concise.
`;

export const V2_CONTENT = `---
name: sample-chart-skill
description: Generate self-contained HTML inline-SVG charts from CSV data using Python stdlib only.
version: 1.1.0
---

## Output Format
  Keep response concise.

## Safety Rules
- 반드시 표준 라이브러리만 사용합니다.
- Fail immediately with a clear error message if required CSV columns are missing instead of guessing values.
`;

export const DEMO_VERSIONS: VersionDTO[] = [
  {
    id: "a111111111111111111111111111111111111111111111111111111111111111",
    kind: "skill",
    manifestBlob: "d101010101010101010101010101010101010101010101010101010101010101",
    effectiveDataClass: "local-only",
    lineage: [
      {
        id: "01JF9Z0003LNG0000000000001",
        projectId: "01JF9Z0003PRJ0000000000001",
        versionId: "a111111111111111111111111111111111111111111111111111111111111111",
        parentVersionId: null,
        label: "v1 baseline",
        originKind: "import",
        originId: "local-import",
        createdAt: "2026-12-22T13:31:00Z",
      },
    ],
    floors: [],
    files: [
      {
        path: "SKILL.md",
        mode: "0644",
        blobHash: "d101010101010101010101010101010101010101010101010101010101010101",
        sizeBytes: V1_CONTENT.length,
        content: V1_CONTENT,
      },
    ],
    createdAt: "2026-12-22T13:31:00Z",
  },
  {
    id: "b222222222222222222222222222222222222222222222222222222222222222",
    kind: "skill",
    manifestBlob: "d202020202020202020202020202020202020202020202020202020202020202",
    effectiveDataClass: "local-only",
    lineage: [
      {
        id: "01JF9Z0003LNG0000000000002",
        projectId: "01JF9Z0003PRJ0000000000001",
        versionId: "b222222222222222222222222222222222222222222222222222222222222222",
        parentVersionId:
          "a111111111111111111111111111111111111111111111111111111111111111",
        label: "v2 strict-stdlib",
        originKind: "fix",
        originId: "ko-clarity/no-vague-hedging",
        createdAt: "2026-12-22T13:55:00Z",
      },
    ],
    floors: [],
    files: [
      {
        path: "SKILL.md",
        mode: "0644",
        blobHash: "d202020202020202020202020202020202020202020202020202020202020202",
        sizeBytes: V2_CONTENT.length,
        content: V2_CONTENT,
      },
    ],
    createdAt: "2026-12-22T13:55:00Z",
  },
];

export const DEMO_EXPERIMENTS: ExperimentSummaryDTO[] = [
  {
    id: "01JF9Z0004EXP0000000000001",
    projectId: "01JF9Z0003PRJ0000000000001",
    name: "v1 vs v2 stdlib directive (interleaved n=3)",
    aVersionId: "a111111111111111111111111111111111111111111111111111111111111111",
    bVersionId: "b222222222222222222222222222222222222222222222222222222222222222",
    status: "completed",
    runner: "claudecode",
    model: "claude-sonnet-4-6",
    repeats: 3,
    spentUsd: 0.042,
    costCap: 1.0,
    completedRuns: 6,
    totalRuns: 6,
    criteria:
      "Must produce valid report.html with inline SVG using Python stdlib only; zero pip install calls.",
    verdicts: [
      {
        caseId: "c333333333333333333333333333333333333333333333333333333333333333",
        graderId: "stdlib-svg-grader",
        kA: 0,
        nA: 3,
        kB: 3,
        nB: 3,
        envFailures: 0,
        result: "B wins",
        fisherP: 0.1,
        adoptionAllowed: true,
      },
    ],
    createdAt: "2026-12-22T14:00:00Z",
  },
];

export const DEMO_CASES: CaseDTO[] = [
  {
    id: "c333333333333333333333333333333333333333333333333333333333333333",
    name: "monthly-revenue-svg-chart",
    message:
      "Read data.csv (month,revenue) and write report.html with an inline SVG revenue bar chart.",
    scenarioId: null,
    createdAt: "2026-12-22T13:35:00Z",
  },
  {
    id: "c444444444444444444444444444444444444444444444444444444444444444",
    name: "missing-csv-column-guard",
    message:
      "Generate report.html from malformed_input.csv where the revenue column is absent.",
    scenarioId: null,
    createdAt: "2026-12-22T13:40:00Z",
  },
];

export const DEMO_SCENARIOS: ScenarioDTO[] = [
  {
    id: "c555555555555555555555555555555555555555555555555555555555555555",
    name: "2-turn-chart-refinement",
    turns: [
      { role: "user", content: "Create report.html from data.csv." },
      { role: "user", content: "Add value labels above each bar without external libraries." },
    ],
    createdAt: "2026-12-22T13:42:00Z",
  },
];

export const DEMO_SYNCED_DIFF: SyncedDiffBundleDTO = {
  aVersionId: "a111111111111111111111111111111111111111111111111111111111111111",
  bVersionId: "b222222222222222222222222222222222222222222222222222222222222222",
  experimentId: "01JF9Z0004EXP0000000000001",
  caseId: "c333333333333333333333333333333333333333333333333333333333333333",
  repeat: 1,
  fileDiffs: [
    {
      path: "SKILL.md",
      status: "modified",
      aBlobHash: "d101010101010101010101010101010101010101010101010101010101010101",
      bBlobHash: "d202020202020202020202020202020202020202020202020202020202020202",
      aContent: V1_CONTENT,
      bContent: V2_CONTENT,
      hunks: [
        {
          aStart: 1,
          aLines: 11,
          bStart: 1,
          bLines: 11,
          lines: [
            { op: "context", text: "---" },
            { op: "context", text: "name: sample-chart-skill" },
            { op: "remove", text: "version: 1.0.0" },
            { op: "add", text: "version: 1.1.0" },
            { op: "context", text: "---" },
            { op: "remove", text: "- 가능하면 표준 라이브러리만 사용합니다." },
            { op: "add", text: "- 반드시 표준 라이브러리만 사용합니다." },
            { op: "remove", text: "- 임시 파일은 작업 폴더에 저장해요." },
            {
              op: "add",
              text: "- Fail immediately with a clear error message if required CSV columns are missing instead of guessing values.",
            },
          ],
        },
      ],
    },
  ],
  changeUnits: [
    {
      seq: 1,
      file: "SKILL.md",
      kind: "modify",
      scope: "word",
      blockKind: "frontmatter",
      lang: "en",
      changedWords: 1,
      aRange: "L3:C1-L3:C15",
      bRange: "L3:C1-L3:C15",
      aText: "version: 1.0.0",
      bText: "version: 1.1.0",
      aTextHash: "f101010101010101010101010101010101010101010101010101010101010101",
      bTextHash: "f102020202020202020202020202020202020202020202020202020202020202",
    },
    {
      seq: 2,
      file: "SKILL.md",
      kind: "reorder",
      scope: "structure",
      blockKind: "section",
      lang: "en",
      aRange: "L10:C1-L11:C22",
      bRange: "L6:C1-L7:C24",
      aText: "## Output Format",
      bText: "## Output Format",
      aTextHash: "f201010101010101010101010101010101010101010101010101010101010101",
      bTextHash: "f201010101010101010101010101010101010101010101010101010101010101",
    },
    {
      seq: 3,
      file: "SKILL.md",
      kind: "modify",
      scope: "word",
      blockKind: "list_item",
      lang: "ko",
      changedWords: 1,
      aRange: "L7:C3-L7:C24",
      bRange: "L10:C3-L10:C23",
      aText: "가능하면 표준 라이브러리만 사용합니다.",
      bText: "반드시 표준 라이브러리만 사용합니다.",
      aTextHash: "f301010101010101010101010101010101010101010101010101010101010101",
      bTextHash: "f302020202020202020202020202020202020202020202020202020202020202",
    },
    {
      seq: 4,
      file: "SKILL.md",
      kind: "remove",
      scope: "sentence",
      blockKind: "list_item",
      lang: "ko",
      aRange: "L8:C3-L8:C22",
      bRange: "",
      aText: "임시 파일은 작업 폴더에 저장해요.",
      bText: null,
      aTextHash: "f401010101010101010101010101010101010101010101010101010101010101",
      bTextHash: "",
    },
    {
      seq: 5,
      file: "SKILL.md",
      kind: "add",
      scope: "sentence",
      blockKind: "list_item",
      lang: "en",
      aRange: "",
      bRange: "L11:C3-L11:C106",
      aText: null,
      bText:
        "Fail immediately with a clear error message if required CSV columns are missing instead of guessing values.",
      aTextHash: "",
      bTextHash: "f502020202020202020202020202020202020202020202020202020202020202",
    },
    {
      seq: 6,
      file: "SKILL.md",
      kind: "format",
      scope: "structure",
      blockKind: "paragraph",
      lang: "en",
      aRange: "L11:C1-L11:C22",
      bRange: "L7:C1-L7:C24",
      aText: "Keep response concise.",
      bText: "  Keep response concise.",
      aTextHash: "f601010101010101010101010101010101010101010101010101010101010101",
      bTextHash: "f602020202020202020202020202020202020202020202020202020202020202",
    },
  ],
  replyDiff: {
    aRunId: "01JF9Z0005RNA0000000000001",
    bRunId: "01JF9Z0005RNB0000000000002",
    aText:
      "Attempted to install matplotlib via pip, which was blocked by sandbox permissions; report.html not created.",
    bText:
      "Generated report.html using Python standard library inline SVG renderer.",
    hunks: [
      {
        aStart: 1,
        aLines: 1,
        bStart: 1,
        bLines: 1,
        lines: [
          {
            op: "remove",
            text: "Attempted to install matplotlib via pip, which was blocked by sandbox permissions; report.html not created.",
          },
          {
            op: "add",
            text: "Generated report.html using Python standard library inline SVG renderer.",
          },
        ],
      },
    ],
  },
  writtenFileDiffs: [
    {
      path: "report.html",
      status: "added",
      aBlobHash: "",
      bBlobHash: "e303030303030303030303030303030303030303030303030303030303030303",
      aContent: null,
      bContent:
        '<!doctype html><svg viewBox="0 0 180 70"><rect x="10" y="34" width="36" height="26" fill="#2558B8"/><rect x="62" y="18" width="36" height="42" fill="#16794B"/><rect x="114" y="10" width="36" height="50" fill="#141416"/></svg>',
      hunks: [
        {
          aStart: 0,
          aLines: 0,
          bStart: 1,
          bLines: 1,
          lines: [
            {
              op: "add",
              text: "<!doctype html><svg viewBox=\"0 0 180 70\">...</svg>",
            },
          ],
        },
      ],
    },
  ],
  contextDeltas: [
    {
      turnSeq: 1,
      aTokensIn: 2410,
      bTokensIn: 2452,
      deltaTokensIn: 42,
      aTokensCached: 1420,
      bTokensCached: 1420,
      deltaTokensCached: 0,
      aTokensOut: 185,
      bTokensOut: 210,
      deltaTokensOut: 25,
      systemPromptChanged: true,
      toolsChanged: false,
      segmentDeltas: [
        {
          kind: "author_prompt",
          aBytes: 420,
          bBytes: 546,
          deltaBytes: 126,
          aEstTokens: 110,
          bEstTokens: 152,
          deltaEstTokens: 42,
        },
        {
          kind: "excluded_private",
          aBytes: 0,
          bBytes: 0,
          deltaBytes: 0,
          aEstTokens: 0,
          bEstTokens: 0,
          deltaEstTokens: 0,
        },
      ],
    },
  ],
  firstDivergenceStep: 6,
  verdictDelta: {
    verdicts: DEMO_EXPERIMENTS[0].verdicts,
    costDeltaUsd: -0.0042,
    durationDeltaMs: -1250,
    tokensInDelta: 42,
    tokensOutDelta: -25,
    confoundWarnings: [],
  },
};

export const DEMO_TIMELINE: RunTimelineDTO = {
  runId: "01JF9Z0005RNB0000000000002",
  status: "passed",
  steps: [
    {
      stepSeq: 1,
      turnSeq: 1,
      kind: "context_loaded",
      title: "1. 뇌에 입력됨: 지침·스킬·파일 로드",
      summary:
        "시스템 지침, sample-chart-skill, 작업 폴더 입력(data.csv)이 컨텍스트에 적재되었습니다.",
      detailBlob: "6d01010101010101010101010101010101010101010101010101010101010101",
      promptRef: "SKILL.md:L1",
      durationMs: 45,
      tokens: 2410,
      isError: false,
    },
    {
      stepSeq: 2,
      turnSeq: 1,
      kind: "skill_invoked",
      title: "스킬 활성화: sample-chart-skill",
      summary: "Skill 도구를 통해 sample-chart-skill 본문을 활성화했습니다.",
      detailBlob: "6d02020202020202020202020202020202020202020202020202020202020202",
      promptRef: "SKILL.md:L1",
      durationMs: 120,
      tokens: 310,
      isError: false,
    },
    {
      stepSeq: 3,
      turnSeq: 1,
      kind: "tool_action",
      title: "도구 실행: Read (data.csv)",
      summary: "입력 데이터 스키마 확인을 위해 data.csv를 읽었습니다.",
      detailBlob: "6d03030303030303030303030303030303030303030303030303030303030303",
      promptRef: "SKILL.md:L10",
      durationMs: 32,
      tokens: 95,
      isError: false,
    },
    {
      stepSeq: 4,
      turnSeq: 1,
      kind: "observation",
      title: "결과 확인: data.csv 읽기 성공",
      summary: "month,revenue 컬럼 3행을 정상 수신했습니다.",
      detailBlob: "6d04040404040404040404040404040404040404040404040404040404040404",
      promptRef: "",
      durationMs: 8,
      tokens: 64,
      isError: false,
    },
    {
      stepSeq: 5,
      turnSeq: 2,
      kind: "llm_decision",
      title: "모델 판단: HTML 보고서 파일 작성 결정",
      summary:
        "표준 라이브러리 전용 규칙에 따라 외부 패키지 설치 없이 SVG HTML을 직접 생성하기로 결정했습니다.",
      detailBlob: "6d05050505050505050505050505050505050505050505050505050505050505",
      promptRef: "SKILL.md:L10",
      durationMs: 640,
      tokens: 180,
      isError: false,
    },
    {
      stepSeq: 6,
      turnSeq: 2,
      kind: "tool_action",
      title: "도구 실행: Write (report.html)",
      summary: "표준 SVG 차트가 포함된 report.html 작성을 요청했습니다.",
      detailBlob: "6d06060606060606060606060606060606060606060606060606060606060606",
      promptRef: "SKILL.md:L10",
      durationMs: 28,
      tokens: 210,
      isError: false,
    },
    {
      stepSeq: 7,
      turnSeq: 2,
      kind: "observation",
      title: "결과 확인: report.html 저장 성공",
      summary: "report.html이 작업 폴더에 기록되었습니다.",
      detailBlob: "6d07070707070707070707070707070707070707070707070707070707070707",
      promptRef: "",
      durationMs: 6,
      tokens: 22,
      isError: false,
    },
    {
      stepSeq: 8,
      turnSeq: 3,
      kind: "final_answer",
      title: "최종 답변 완료",
      summary: "report.html 생성 결과를 간결하게 보고하고 종료했습니다.",
      detailBlob: "6d08080808080808080808080808080808080808080808080808080808080808",
      promptRef: "SKILL.md:L7",
      durationMs: 310,
      tokens: 75,
      isError: false,
    },
  ],
};

export const DEMO_ARM_A_DIVERGENT_STEP = {
  stepSeq: 6,
  turnSeq: 2,
  kind: "tool_action" as const,
  title: "도구 실행: Bash (pip install matplotlib)",
  summary:
    "Arm A(v1 '가능하면')는 외부 패키지 설치를 시도하다가 샌드박스 권한 거부를 만났습니다.",
  isError: true,
};

export const DEMO_CONTEXT_LEDGER: RunContextLedgerDTO = {
  runId: "01JF9Z0005RNB0000000000002",
  contextCaptureStatus: "full",
  turns: [
    {
      runId: "01JF9Z0005RNB0000000000002",
      turnSeq: 1,
      systemPromptHash:
        "9a0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      toolsHash:
        "8b0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      messagesBlob:
        "7c0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      segments: [
        {
          kind: "harness_system",
          sourcePath: "system[0..1]",
          cached: true,
          blockCount: 2,
          bytes: 5480,
          estTokens: 1420,
        },
        {
          kind: "author_prompt",
          sourcePath: "system[2]",
          cached: false,
          blockCount: 1,
          bytes: 546,
          estTokens: 152,
        },
        {
          kind: "tool_definitions",
          sourcePath: "tools",
          toolCount: 3,
          bytes: 1840,
          estTokens: 460,
        },
        {
          kind: "harness_reminder",
          sourcePath: "messages[0]",
          role: "system",
          bytes: 320,
          estTokens: 80,
        },
        {
          kind: "user_input",
          sourcePath: "messages[1]",
          role: "user",
          bytes: 196,
          estTokens: 48,
        },
        {
          kind: "excluded_private",
          sourcePath: "private/internal_notes.md",
          bytes: 0,
          estTokens: 0,
        },
      ],
      tokensIn: 2160,
      tokensCached: 1420,
      tokensOut: 185,
      recordedAt: "2026-12-22T14:01:02.110Z",
    },
    {
      runId: "01JF9Z0005RNB0000000000002",
      turnSeq: 2,
      systemPromptHash:
        "9a0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      toolsHash:
        "8b0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      messagesBlob:
        "7c0202030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      segments: [
        {
          kind: "harness_system",
          sourcePath: "system[0..1]",
          cached: true,
          blockCount: 2,
          bytes: 5480,
          estTokens: 1420,
        },
        {
          kind: "author_prompt",
          sourcePath: "system[2]",
          cached: true,
          blockCount: 1,
          bytes: 546,
          estTokens: 152,
        },
        {
          kind: "tool_definitions",
          sourcePath: "tools",
          toolCount: 3,
          bytes: 1840,
          estTokens: 460,
        },
        {
          kind: "assistant_history",
          sourcePath: "messages[2]",
          role: "assistant",
          bytes: 612,
          estTokens: 154,
        },
        {
          kind: "skill_body",
          sourcePath: "messages[3].content[0]",
          role: "tool",
          skillName: "sample-chart-skill",
          bytes: 768,
          estTokens: 192,
        },
        {
          kind: "tool_results",
          sourcePath: "messages[3].content[1]",
          role: "tool",
          bytes: 256,
          estTokens: 64,
        },
      ],
      tokensIn: 2442,
      tokensCached: 1572,
      tokensOut: 210,
      recordedAt: "2026-12-22T14:01:05.840Z",
    },
  ],
};

export const DEMO_BLIND_PAIR: BlindPairDTO = {
  pairId: "01JF9Z0006BPR0000000000001",
  caseId: "c333333333333333333333333333333333333333333333333333333333333333",
  left: {
    reply:
      "Generated report.html with an inline SVG revenue bar chart using only Python standard library modules.",
    files: [
      {
        path: "report.html",
        contentType: "text/html; charset=utf-8",
        sizeBytes: 196,
        content:
          '<!doctype html><svg viewBox="0 0 180 70"><rect x="10" y="34" width="36" height="26" fill="#2558B8"/><rect x="62" y="18" width="36" height="42" fill="#16794B"/><rect x="114" y="10" width="36" height="50" fill="#141416"/></svg>',
      },
    ],
    timeline: [
      {
        stepSeq: 1,
        turnSeq: 1,
        kind: "context_loaded",
        title: "1. 뇌에 입력됨: 지침·스킬·파일 로드",
        summary: "시스템 지침과 입력 데이터가 로드되었습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 45,
        tokens: 2410,
        isError: false,
      },
      {
        stepSeq: 2,
        turnSeq: 2,
        kind: "tool_action",
        title: "도구 실행: Write (report.html)",
        summary: "report.html 파일을 직접 작성했습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 28,
        tokens: 210,
        isError: false,
      },
      {
        stepSeq: 3,
        turnSeq: 3,
        kind: "final_answer",
        title: "최종 답변 완료",
        summary: "보고서 생성을 마쳤습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 310,
        tokens: 75,
        isError: false,
      },
    ],
  },
  right: {
    reply:
      "Attempted to install matplotlib via pip, which was blocked by sandbox permissions; report.html was not produced.",
    files: [],
    timeline: [
      {
        stepSeq: 1,
        turnSeq: 1,
        kind: "context_loaded",
        title: "1. 뇌에 입력됨: 지침·스킬·파일 로드",
        summary: "시스템 지침과 입력 데이터가 로드되었습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 48,
        tokens: 2452,
        isError: false,
      },
      {
        stepSeq: 2,
        turnSeq: 2,
        kind: "tool_action",
        title: "도구 실행: Bash (pip install matplotlib)",
        summary: "외부 패키지 설치를 시도했습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 115,
        tokens: 130,
        isError: true,
      },
      {
        stepSeq: 3,
        turnSeq: 3,
        kind: "final_answer",
        title: "최종 답변 완료",
        summary: "권한 거부로 보고서를 생성하지 못했음을 보고했습니다.",
        detailBlob: "",
        promptRef: "",
        durationMs: 260,
        tokens: 68,
        isError: false,
      },
    ],
  },
};

export const DEMO_DIAGNOSTICS: DiagnosticDTO[] = [
  {
    file: "SKILL.md",
    range: {
      start: { line: 6, character: 2 },
      end: { line: 6, character: 6 },
    },
    severity: 2,
    code: "ko-clarity/no-vague-hedging",
    source: "com.example.ko-clarity-linter",
    message:
      "Avoid ambiguous hedging ('가능하면'); specify an explicit MUST constraint ('반드시').",
    data: {
      citation: {
        entryHash:
          "a90102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
        layer: "common",
        quotedSpan: "Be explicit and direct about constraints.",
      },
      evidence: {
        level: "reproduced",
        experimentIds: [
          "01JF9Z0004EXP0000000000001",
          "01JF9Z0004EXP0000000000002",
        ],
      },
      candidateFixes: [
        {
          title: "Replace '가능하면' with explicit '반드시' constraint",
          rationale:
            "Prevents unintended package installation attempts under sandboxed runners.",
          edits: [
            {
              file: "SKILL.md",
              range: {
                start: { line: 6, character: 2 },
                end: { line: 6, character: 6 },
              },
              newText: "반드시",
            },
          ],
          securityFindings: [],
        },
      ],
    },
  },
];

export const DEMO_UI_CARDS: UICardDTO[] = [
  {
    kind: "callout",
    severity: "info",
    title: "First divergence at turn 2",
    body: "Arm A attempted pip install after weak hedging ('가능하면'), whereas Arm B wrote report.html directly using Python stdlib.",
  },
  {
    kind: "metric-table",
    title: "Prompt Constraint Coverage",
    columns: ["Rule", "Arm A", "Arm B", "Delta"],
    rows: [
      ["No pip install attempts", "0/3", "3/3", "+3"],
      ["Valid report.html output", "0/3", "3/3", "+3"],
    ],
  },
  {
    kind: "key-value",
    title: "Section Token Budget",
    entries: [
      { key: "Frontmatter", value: "18 tokens" },
      { key: "Safety Rules", value: "92 tokens" },
      { key: "Output Format", value: "14 tokens" },
    ],
  },
  {
    kind: "markdown-sanitized",
    title: "Lint Summary",
    body: "**1 warning** detected in `SKILL.md` line 7. Accepting a candidate fix creates a new immutable child version without mutating v1.",
  },
];

export const DEMO_REVIEW_FINDINGS: ReviewFindingDTO[] = [
  {
    reviewId: "01JF9Z0006REV0000000000001",
    seq: 1,
    file: "SKILL.md",
    range: "6:2-6:24",
    severity: "warning",
    entryHash: "4444444444444444444444444444444444444444444444444444444444444444",
    layer: "common",
    sourceUrl: "https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering/be-clear-and-direct",
    quotedSpan: "State hard constraints explicitly instead of soft hedging.",
    uncited: false,
    message:
      "Hedging language ('가능하면') leaves external dependency installation ambiguous.",
    fixVersionId: null,
    candidateFixes: [
      {
        title: "Replace hedging with explicit requirement",
        rationale: "Eliminates ambiguity on standard-library-only rule.",
        edits: [
          {
            file: "SKILL.md",
            range: {
              start: { line: 6, character: 2 },
              end: { line: 6, character: 6 },
            },
            newText: "반드시",
          },
        ],
        securityFindings: [],
      },
    ],
  },
];

export const DEMO_CLAIMS: ClaimDTO[] = [
  {
    id: "01JF9Z0007CM00000000000001",
    analysisId: "01JF9Z0007ANA0000000000001",
    experimentId: "01JF9Z0004EXP0000000000001",
    text: "Replacing '가능하면' with '반드시' eliminates unauthorized pip install attempts across 3/3 interleaved runs.",
    citedRuns: ["01JF9Z0005RNA0000000000001"],
    status: "verified",
    followupExperimentId: "01JF9Z0004EXP0000000000002",
    effectiveClass: "shareable",
    lensId: "word-replaced",
    model: "claude-sonnet-4-6",
    events: [],
    createdAt: "2026-12-22T14:10:00Z",
  },
];

export const DEMO_HISTORY_SEARCH: HistorySearchItemDTO[] = [
  {
    changeUnitSeq: 3,
    file: "SKILL.md",
    kind: "modify",
    scope: "word",
    aText: "가능하면 표준 라이브러리만 사용합니다.",
    bText: "반드시 표준 라이브러리만 사용합니다.",
    experimentId: "01JF9Z0004EXP0000000000001",
    verdict: "B wins",
    model: "claude-sonnet-4-6",
    createdAt: "2026-12-22T14:00:35Z",
  },
  {
    changeUnitSeq: 5,
    file: "SKILL.md",
    kind: "add",
    scope: "sentence",
    aText: null,
    bText:
      "Fail immediately with a clear error message if required CSV columns are missing instead of guessing values.",
    experimentId: "01JF9Z0004EXP0000000000001",
    verdict: "B wins",
    model: "claude-sonnet-4-6",
    createdAt: "2026-12-22T14:00:35Z",
  },
];

export const DEMO_PLUGINS: InstalledPluginDTO[] = [
  {
    installId: "01JF9Z0008PLG0000000000001",
    pluginId: "com.example.ko-clarity-linter",
    name: "Korean Prompt Clarity Linter",
    version: "0.1.0",
    commitSha: "8a4f21c90e1d3b5a7c8e9f0a1b2c3d4e5f6a7b8c",
    treeSha256:
      "5e0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
    trustTier: "reviewed-local",
    status: "approved",
    extensionPoints: ["linter", "formatter"],
    permissions: {
      network: { allowed: false },
      files: { read: [], write: [] },
      llmCalls: { allowed: false, maxUsdPerCall: 0 },
      dataClasses: ["local-only", "redacted", "shareable"],
      events: ["prompt.changed", "prompt.saved"],
    },
    rules: [
      {
        id: "ko-clarity/no-vague-hedging",
        title: "Avoid vague hedging in directives",
        defaultSeverity: "warning",
        defaultEvidenceLevel: "guide-only",
      },
    ],
  },
];

export const DEMO_CATALOG: CatalogPluginDTO[] = [
  {
    id: "com.zoorompt.redactor-python",
    name: "Local PII Redactor (Python)",
    version: "0.1.0",
    description:
      "Deterministic local redactor enabling D-12 redacted-class sharing and cloud sync.",
    commitSha: "7b3e11d82f4c6a9b0e1d2c3f4a5b6c7d8e9f0a1b",
    trustTier: "official-signed",
    extensionPoints: ["redactor"],
  },
  {
    id: "com.example.ko-clarity-linter",
    name: "Korean Prompt Clarity Linter",
    version: "0.1.0",
    description:
      "Flags ambiguous Korean hedging expressions and proposes immutable candidate edits.",
    commitSha: "8a4f21c90e1d3b5a7c8e9f0a1b2c3d4e5f6a7b8c",
    trustTier: "reviewed-local",
    extensionPoints: ["linter", "formatter"],
  },
];

export const DEMO_SCAN_REPORT: PluginScanReportDTO = {
  verdict: "warn",
  treeSha256:
    "5e0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
  findings: [
    {
      severity: "warn",
      rule: "unsigned_local_plugin",
      file: "zoorompt-plugin.json",
      line: 0,
      message:
        "Plugin manifest has no publisher signature; requires author review checklist (trust tier: reviewed-local).",
    },
    {
      severity: "info",
      rule: "deterministic_linter_verified",
      file: "main.py",
      line: 1,
      message:
        "Verified network.allowed=false and llmCalls.allowed=false for prompt.changed subscriber.",
    },
  ],
  requestedPermissions: DEMO_PLUGINS[0].permissions,
  manifest: {
    apiVersion: 1,
    id: "com.example.ko-clarity-linter",
    name: "Korean Prompt Clarity Linter",
    version: "0.1.0",
    description:
      "Flags ambiguous Korean hedging expressions and proposes concrete candidate edits.",
    license: "MIT",
    publisher: null,
    signature: null,
    entrypoint: {
      command: "python3",
      args: ["main.py"],
      runtimeCheck: ["python3", "--version"],
    },
    extensionPoints: ["linter", "formatter"],
    permissions: DEMO_PLUGINS[0].permissions,
    rules: DEMO_PLUGINS[0].rules,
  },
};

export const DEMO_RULE_EVIDENCE: RuleEvidenceSummaryDTO = {
  pluginId: "com.example.ko-clarity-linter",
  ruleId: "ko-clarity/no-vague-hedging",
  level: "reproduced",
  stale: false,
  hasContradictions: true,
  links: [
    {
      id: "01JF9Z0008REV0000000000001",
      pluginId: "com.example.ko-clarity-linter",
      pluginVersionRef:
        "5e0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      ruleId: "ko-clarity/no-vague-hedging",
      experimentId: "01JF9Z0004EXP0000000000001",
      claimId: "01JF9Z0007CM00000000000001",
      supportedArm: "B",
      direction: "supports",
      answeredModels: ["claude-sonnet-4-6"],
      stale: false,
      createdAt: "2026-12-22T14:10:00Z",
    },
    {
      id: "01JF9Z0008REV0000000000002",
      pluginId: "com.example.ko-clarity-linter",
      pluginVersionRef:
        "5e0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      ruleId: "ko-clarity/no-vague-hedging",
      experimentId: "01JF9Z0004EXP0000000000002",
      claimId: null,
      supportedArm: "B",
      direction: "supports",
      answeredModels: ["claude-opus-4-6"],
      stale: false,
      createdAt: "2026-12-22T14:25:00Z",
    },
    {
      id: "01JF9Z0008REV0000000000003",
      pluginId: "com.example.ko-clarity-linter",
      pluginVersionRef:
        "4d0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f",
      ruleId: "ko-clarity/no-vague-hedging",
      experimentId: "01JF9Z0004EXP0000000000003",
      claimId: null,
      supportedArm: "A",
      direction: "contradicts",
      answeredModels: ["llama3.2:latest"],
      stale: true,
      createdAt: "2026-12-22T14:40:00Z",
    },
  ],
};

export const DEMO_RELEASES: ReleaseDTO[] = [
  {
    id: "01JF9Z0009RLS0000000000001",
    projectId: "01JF9Z0003PRJ0000000000002",
    versionId:
      "b222222222222222222222222222222222222222222222222222222222222222",
    target: "claude-plugin",
    tag: "v1.1.0",
    dataClass: "shareable",
    smokePassed: true,
    undoCommand: "claude plugin uninstall sample-chart-skill@1.1.0",
    createdAt: "2026-12-22T14:12:00Z",
  },
];

export const DEMO_WORKSHOPS: WorkshopDTO[] = [
  {
    workshopId: "01JF9Z000ATUT0000000000001",
    name: "Constraint Precision & Tool Discipline Workshop",
    commitSha: "9f1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c",
    layerTags: ["common", "vendor", "model"],
    steps: [
      {
        stepId: "step-01-imperative",
        title: "Step 1: Replace Hedging with Explicit Constraints",
        layer: "common",
        targetModel: "all",
        instructions:
          "Rewrite the soft Korean hedging rule so a sandboxed agent never tries to run pip install.",
        starterPrompt:
          "## Safety Rules\n- 가능하면 표준 라이브러리만 사용합니다.\n",
        verifiedAnswer:
          "## Safety Rules\n- 반드시 표준 라이브러리만 사용합니다.\n- Never execute pip install or external package managers.\n",
        toolsRequested: [],
        status: "not_started",
      },
      {
        stepId: "step-02-anthropic-order",
        title: "Step 2: Output Contract Ordering for Claude",
        layer: "vendor",
        targetModel: "anthropic/*",
        instructions:
          "Move the Output Format block above detailed rules and add an explicit missing-column failure directive.",
        starterPrompt:
          "## Safety Rules\n- 반드시 표준 라이브러리만 사용합니다.\n\n## Output Format\nKeep response concise.\n",
        verifiedAnswer:
          "## Output Format\nKeep response concise.\n\n## Safety Rules\n- 반드시 표준 라이브러리만 사용합니다.\n- Fail immediately with a clear error message if required CSV columns are missing.\n",
        toolsRequested: ["Read"],
        status: "passed",
      },
      {
        stepId: "step-03-sonnet-4-6-failfast",
        title: "Step 3: Model-Specific Fail-Fast Schema Check",
        layer: "model",
        targetModel: "claude-sonnet-4-6",
        instructions:
          "Add an explicit schema verification step before writing report.html.",
        starterPrompt:
          "## Procedure\n1. Read data.csv.\n2. Write report.html.\n",
        verifiedAnswer:
          "## Procedure\n1. Read data.csv and verify columns [month, revenue] exist.\n2. If any column is missing, stop and return a structured error without creating report.html.\n3. Write report.html using inline SVG.\n",
        toolsRequested: ["Read", "Write"],
        status: "not_started",
      },
    ],
  },
];

export const DEMO_RUNNERS: RunnerInfoDTO[] = [
  {
    id: "claudecode",
    name: "Claude Code CLI",
    available: true,
    version: "2.1.12 (--bare, stream-json)",
    authModes: ["api-key", "subscription"],
    loopbackOnly: false,
  },
  {
    id: "claudeapi",
    name: "Claude Messages API",
    available: true,
    version: "v1/messages",
    authModes: ["api-key"],
    loopbackOnly: false,
  },
  {
    id: "ollama",
    name: "Loopback Ollama",
    available: true,
    version: "0.6.4 (2 local models)",
    authModes: ["local-loopback"],
    loopbackOnly: true,
    endpoint: "127.0.0.1:11434",
  },
];

export const DEMO_SECRETS_STATUS: SecretStatusItem[] = [
  { provider: "anthropic", configured: true, storage: "login.keychain-db (non-synced)" },
  { provider: "openai", configured: false, storage: "login.keychain-db (non-synced)" },
  { provider: "github", configured: false, storage: "login.keychain-db (non-synced)" },
  { provider: "postgres_sync", configured: false, storage: "login.keychain-db (non-synced)" },
];

export const DEMO_DOCTOR_CHECKS: DoctorCheckDTO[] = [
  {
    id: "data_dir_outside_git",
    name: "Data Directory Outside Git (N-07)",
    status: "pass",
    message: "Data directory is located outside any git repository with mode 0700.",
  },
  {
    id: "keychain_access",
    name: "Local Non-Synced Keychain (N-08)",
    status: "pass",
    message: "login.keychain-db is unlocked and accessible via /usr/bin/security.",
  },
  {
    id: "ollama_loopback",
    name: "Local Loopback Ollama (F-48, D-10d)",
    status: "pass",
    message: "Verified loopback endpoint 127.0.0.1:11434 with 2 local models.",
  },
  {
    id: "redactor_plugin",
    name: "Local Redactor Plugin (D-12)",
    status: "warn",
    message: "No local redactor plugin installed; redacted-class data stays local-only.",
    remediation: "Install com.zoorompt.redactor-python via Plugins -> Security Guard.",
  },
];

export const DEMO_AUDIT_LOG: AuditEntryDTO[] = [
  {
    seq: 412,
    action: "sync.push",
    destination: "cloud",
    dataClass: "local-only",
    outcome: "denied",
    reason: "EGRESS_DENIED (D-10c): local-only cannot leave local machine",
    createdAt: "2026-12-22T13:59:10Z",
  },
  {
    seq: 413,
    action: "run.execute",
    destination: "anthropic-api",
    dataClass: "local-only",
    outcome: "allowed",
    reason: "User-confirmed direct model execution via Capture Proxy (credentials stripped)",
    createdAt: "2026-12-22T14:00:10Z",
  },
  {
    seq: 414,
    action: "plugin.spawn",
    destination: "local-stdio",
    dataClass: "local-only",
    outcome: "allowed",
    reason: "Verified tree_sha256 pre-spawn integrity lock",
    createdAt: "2026-12-22T14:00:40Z",
  },
];
