# Remix 프로젝트 아키텍처 및 상세 설계 다이어그램 문서

> **분석 기반**: `remix-project` Nx 모노레포(v2.7.0-dev) 및 9개 연관 레포지토리 상세 분석 ([remix-architecture-analysis.md](remix-architecture-analysis.md))
> **비교 문서**: `zoorompt`와 1:1 비교할 수 있도록 [zoorompt-diagrams.md](zoorompt-diagrams.md)와 **동일한 목차 및 Level 체계(Level 1~3 Architecture, Module, State, Use Case, Sequence)**로 작성했습니다. 종합 대조표는 [remix-vs-zoorompt-comparison.md](remix-vs-zoorompt-comparison.md)를 참고하세요.

---

## 목차

1. [아키텍처 다이어그램 (Level 1 → Level 2 → Level 3)](#1-아키텍처-다이어그램-level-1--level-2--level-3)
2. [모듈 상세 다이어그램 (서브시스템별 분해)](#2-모듈-상세-다이어그램-서브시스템별-분해)
3. [상태 다이어그램 (State Diagrams)](#3-상태-다이어그램-state-diagrams)
4. [유스케이스 다이어그램 (Use Case Diagram)](#4-유스케이스-다이어그램-use-case-diagram)
5. [시퀀스 다이어그램 (Sequence Diagrams)](#5-시퀀스-다이어그램-sequence-diagrams)

---

## 1. 아키텍처 다이어그램 (Level 1 → Level 2 → Level 3)

### Level 1: System Context (시스템 컨텍스트 및 외부 생태계)

```mermaid
flowchart TB
    Dev["컨트랙트 개발자 (Solidity / Vyper / Circom / Noir 개발·테스트·디버깅)"]
    PlugAuthor["플러그인 개발자 (Iframe / MCP / 로컬 플러그인 제작)"]
    Learner["학습자 / 교육자 (LearnEth 워크샵 및 가이드 투어)"]
    ExtAI["외부 AI 클라이언트 (Claude Code / ChatGPT - remix-ai-plugin, remix-claude-plugins)"]

    Remix["Remix Web3 플랫폼 (웹 IDE + Electron 데스크톱 앱)"]

    subgraph ExternalServices["외부 서비스 및 런타임"]
        PlugDir["remix-plugins-directory (GitHub 메타데이터 레지스트리)"]
        Workshops["remix-workshops (Git 기반 교육 커리큘럼)"]
        Chains["EVM / L2 네트워크 및 지갑 (MetaMask, WalletConnect, Hardhat, Foundry, Remix VM)"]
        StorageExt["원격 코드/저장소 (GitHub, IPFS, Swarm, S3 Cloud Workspace, Sourcify/Etherscan)"]
        LLMProviders["AI 백엔드 및 MCP (OpenRouter, Bedrock, Ollama, 외부 MCP 서버, Langfuse)"]
        LocalDaemon["로컬 OS 데몬 (remixd WebSocket 또는 Electron Main 프로세스)"]
    end

    Dev -->|"브라우저 / 데스크톱 UI"| Remix
    PlugAuthor -->|"profile.json PR 등록"| PlugDir
    Learner -->|"인터랙티브 튜토리얼 실행"| Remix
    ExtAI -->|"MCP / OpenAPI 브리지"| Remix

    Remix -->|"플러그인 카탈로그 로드"| PlugDir
    Remix -->|"워크샵 코스 임포트"| Workshops
    Remix -->|"배포·트랜잭션·트레이스 조회"| Chains
    Remix -->|"Git/Gist/Import/Cloud 동기화"| StorageExt
    Remix -->|"DeepAgent / MCP 도구 호출"| LLMProviders
    Remix -->|"로컬 파일시스템·CLI 연동"| LocalDaemon
```

---

### Level 2: Container & Hosting Topology (호스팅 경계 및 4가지 플러그인 토폴로지)

Remix는 브라우저(또는 Electron Renderer) 안에서 **마이크로커널 엔진(`RemixEngine`)**이 모든 UI 패널과 4가지 형태의 플러그인(Native, Iframe, WebSocket, Electron IPC)을 통합 중계하는 구조입니다.

```mermaid
flowchart TB
    subgraph BrowserShell["Browser / Electron Renderer (apps/remix-ide)"]
        ReactShell["React 18 UI 쉘 (RemixApp, Layout, HostPanels: Side/Main/Right/Terminal/Overlay)"]
        Kernel["마이크로커널 버스 (RemixEngine + RemixAppManager + AppLifecycle XState v5 + PermissionHandler)"]
        NativePlugins["내장 Native / ViewPlugin (FileManager, Editor Monaco, DGit, CompilerArtefacts, udapp, Debugger, RemixAI)"]
    end

    subgraph IframeSandbox["Sandboxed Iframe 컨테이너 (postMessage RPC)"]
        LocalIframes["로컬 번들 Iframe 플러그인 (learneth, vyper, solhint, doc-gen, circuit-compiler 등)"]
        RemoteIframes["원격 Iframe 플러그인 (remix-plugins-directory 경유 서드파티)"]
    end

    subgraph DesktopHost["Electron Main 프로세스 (apps/remixdesktop/src/engine.ts)"]
        ElecEngine["별도 Electron Engine (fsPlugin, isoGitPlugin, xterm, ripgrep, slither, foundry, hardhat)"]
    end

    subgraph LocalWS["로컬 데몬 (libs/remixd)"]
        RemixdWS["remixd WebSocket 서버 (로컬 폴더 공유 및 CLI 브리지)"]
    end

    subgraph BrowserStorage["브라우저 저장소"]
        IDB["IndexedDB / LightningFS (로컬 워크스페이스, isomorphic-git, LangGraph 체크포인트)"]
        LocalSt["localStorage (설정, 활성 플러그인 목록, 권한 캐시)"]
    end

    ReactShell <-->|"PluginViewWrapper / HostPlugin.addView()"| Kernel
    Kernel <-->|"인프로세스 call() / emit() + 차등 queueTimeout"| NativePlugins
    Kernel <-->|"IframePlugin postMessage + 권한 팝업"| LocalIframes
    Kernel <-->|"IframePlugin postMessage + sensitiveCalls 세션 권한"| RemoteIframes
    Kernel <-->|"Electron IPC (ipcMain.handle)"| ElecEngine
    Kernel <-->|"WebsocketPlugin"| RemixdWS
    NativePlugins --> IDB
    NativePlugins --> LocalSt
```

---

### Level 3: Component / Monorepo Module Map (`apps/` & `libs/`)

```mermaid
flowchart TB
    subgraph L1["1. Presentation & UI Component Libraries (libs/remix-ui/* 60+ 패키지)"]
        UIApp["remix-ui/app (최상위 쉘)"]
        UIEd["remix-ui/editor (Monaco + Diff + Providers)"]
        UIPanel["remix-ui/panel, tabs, workspace, terminal, git, debugger-ui, run-tab, remix-ai-assistant"]
    end

    subgraph L2["2. Microkernel & API Contracts"]
        EngineMod["RemixEngine & RemixAppManager (apps/remix-ide/src)"]
        RemixAPI["libs/remix-api (ICustomRemixApi 타입 계약)"]
        RemixLib["libs/remix-lib (Registry, AppLifecycle XState v5, EventGuard, Storage)"]
    end

    subgraph L3["3. Core IDE Services"]
        FSMod["FileManager + WorkspaceProviderProxy + DGitProvider (libs/remix-git)"]
        EdMod["Editor Plugin (diffSessions, SplitView, Decorations, Breakpoints)"]
        CorePlug["libs/remix-core-plugin (CompilerArtefacts, OffsetToLineColumnConverter, CompilerImports)"]
    end

    subgraph L4["4. Domain Engines"]
        SolComp["libs/remix-solidity & 컴파일러 앱 (vyper, circom, noir)"]
        RunRec["udapp 5개 마이크로 플러그인 + txRunner + libs/remix-simulator"]
        Analyzer["libs/remix-analyzer + libs/remix-astwalker"]
        UnitTest["libs/remix-tests (IDE 플러그인 + CLI 듀얼)"]
        Debugger["libs/remix-debug (TraceManager, CallTree, BreakpointManager, StepManager)"]
        AICore["libs/remix-ai-core (DeepAgentInferencer, HarnessProfiles, DriftMonitor, RemixMCPServer)"]
        LearnMod["apps/learneth + WalkthroughService (driver.js)"]
    end

    L1 <--> L2
    L2 <--> L3
    L2 <--> L4
    L3 --> L4
```

---

## 2. 모듈 상세 다이어그램 (서브시스템별 분해)

### Module Level A: 마이크로커널 권한 & 패널 호스팅 모듈 (`RemixEngine`, `RemixAppManager`, `Layout`)

```mermaid
flowchart LR
    CallReq["플러그인 RPC 호출: call(target, method, args)"] --> Timeout["RemixEngine.setPluginOption() 차등 큐 타임아웃 (기본 10s / git 4m / file 20m / remixAI 120m)"]
    Timeout --> AuthZ{"RemixAppManager.canCall()"}
    AuthZ -->|"isNative(from) 또는 partnerPlugins"| Exec["대상 메서드 실행"]
    AuthZ -->|"외부 Iframe 플러그인"| Sens{"sensitiveCalls 여부? (writeFile, sendAsync 등)"}
    Sens -->|"민감 호출"| SessPerm["PermissionHandlerPlugin: sessionPermissions (세션 단위 매번 동의)"]
    Sens -->|"일반 호출"| LocalPerm["PermissionHandlerPlugin: localStorage 영구 권한 캐시"]
    SessPerm -->|"승인"| Exec
    LocalPerm -->|"승인"| Exec
    SessPerm -->|"거부"| Reject["PermissionDenied 오류"]
    LocalPerm -->|"거부"| Reject

    subgraph UIHost["HostPanel & Layout 조율"]
        Layout["Layout Plugin (enhanced/maximized 너비 프리셋, AI 전체화면 모드)"]
        Panels["AbstractPanel 하위 호스트 (SidePanel, MainPanel, RightSidePanel, Overlay, Popup)"]
        Layout <-->|"focusChanged / switchApp / openDiff"| Panels
    end
```

---

### Module Level B: 가상 파일시스템 프록시, `isomorphic-git` 및 Monaco 다중 Diff 모듈

```mermaid
flowchart LR
    subgraph StorageAdapters["스토리지 어댑터 계층"]
        Proxy["WorkspaceProviderProxy (JS Proxy + 고정 EventManager)"]
        IDB["IndexedDB / LightningFS (로컬 워크스페이스)"]
        CloudWS["CloudWorkspaceFileProvider"]
        LocalAdp["RemixDProvider (WS) / ElectronProvider (IPC)"]
        Proxy -->|"로컬 모드"| IDB
        Proxy -->|"클라우드 모드 (객체 참조 불변)"| CloudWS
    end

    subgraph VersionDiff["파일 · Git · 에디터 다중 Diff"]
        FM["FileManager Plugin (limitPluginScope, openDiff)"]
        DGit["DGitProvider (웹: isomorphic-git / 데스크톱: isogit 위임)"]
        Ed["Editor Plugin (diffSessions Map, diffSource, openSplitView, Plugin-Scoped Decorations)"]
        Monaco["Monaco Editor / DiffEditor + Providers (CodeAction, QuickFix, Hover, Completion)"]

        FM --> Proxy
        FM --> LocalAdp
        DGit --> IDB
        DGit --> LocalAdp
        DGit -->|"commitChange (readblob OID A vs B)"| FM
        FM -->|"openDiff(change)"| Ed
        Ed --> Monaco
    end

    AI["RemixAI (showCustomDiff)"] -->|"diffSource='ai' (Accept / Discard)"| Ed
    Ed -->|"customDiffAccepted -> open() & save"| FM
```

---

### Module Level C: 컴파일 → 아티팩트 버스 → 실행/레코더 → 분석/테스트/스텝 디버거 파이프라인

```mermaid
flowchart LR
    Src["소스 파일 (Editor / FileManager)"] --> Comp["컴파일러 플러그인 (Solidity / Vyper / Foundry / Hardhat)"]
    Comp -->|"compilationFinished"| Bus["CompilerArtefacts (중앙 정규화 아티팩트 버스)"]

    Bus -->|"AST"| Static["remix-analyzer (AstWalker 단일 패스 visit() -> report())"]
    Static -->|"경고·위치"| Deco["Editor 어노테이션 & FileDecorator"]

    Bus -->|"ABI + Bytecode"| Udapp["udapp (Env / Deploy / Contracts / txRunner)"]
    Udapp -->|"Journal JSON"| Rec["TransactionsPlugin (시나리오 저장 & runScenario() 재실행)"]
    Rec -->|"재실행"| Udapp

    Bus -->|"테스트 아티팩트"| Test["remix-tests (IDE + CLI, assertionEvents 스트림)"]
    Test -->|"채점 결과"| TestUI["TestTab & LearnEth 자동 채점기"]

    Udapp -->|"Tx Hash / Trace"| Dbg["remix-debug (TraceManager + CallTree + BreakpointManager)"]
    Bus -->|"SourceMap"| Dbg
    Dbg -->|"OffsetToLineColumn + lineGasCost"| Highlight["에디터 라인 하이라이트 & 스텝 인스펙터"]
```

---

### Module Level D: AI DeepAgent · 미들웨어 · `RemixMCPServer` · Skill 로더 모듈 (`libs/remix-ai-core`)

```mermaid
flowchart TB
    UI["RemixAIAssistant UI"] --> DAMgr["DeepAgentManager (동시 초기화 락 enablePromise, 실행 중 deferredReinit)"]
    DAMgr --> Agent["DeepAgentInferencer (LangGraph createDeepAgent)"]

    subgraph Middleware["Agent Middleware 스택"]
        MW1["RemixDeepAgentMiddleware (컨텍스트 봉투 정리 + 캐시 브레이크포인트)"]
        MW2["ContextLeakGuardMiddleware (컨텍스트 유출 방지)"]
        MW3["RemixVisionMiddleware (스크린샷 첨부)"]
        MW4["DriftMonitorMiddleware (observe/act: ToolLoopGuard, Echo재시도, RepeatTracker, 규칙 리마인더)"]
        MW1 --> MW2 --> MW3 --> MW4
    end

    Agent --> Middleware
    Agent --> Harness["HarnessProfiles (카탈로그 기반 transport:modelId 프롬프트 접미사 & 툴 오버라이드)"]
    Agent --> Checkpt["IndexedDBCheckpointSaver (대화 스레드 브라우저 영속화)"]
    Agent --> Langfuse["Langfuse 콜백 (트레이스·토큰 관측성)"]
    Middleware --> Models["ModelFactory (OpenRouter / Bedrock / Ollama / BYOK)"]

    Agent --> Gate["ToolApprovalGate (Human-in-the-Loop 승인)"]
    Gate --> MCPInt["RemixMCPServer (Security -> Validation -> FilePermission -> AuditLog)"]
    Gate --> MCPExt["MCPServerManager (외부 MCP 서버, waitForServersReady)"]

    MCPInt --> Tools["17+ 도구 핸들러 (File, Compile, Debug, SkillLoader skills/name/SKILL.md, UIAutomation)"]
    MCPInt --> Res["Resource Providers (Project, Compilation, Deployment, Debugging, Context)"]
    Tools -->|"plugin.call()"| CoreIDE["Remix 코어 플러그인 (fileManager, editor, dgit, tests)"]
```

---

### Module Level E: 인터랙티브 교육 & 가이드 투어 모듈 (`apps/learneth`, `remix-workshops`, `WalkthroughService`)

```mermaid
flowchart LR
    Repo["remix-workshops Git 저장소 (config.yml + 스텝별 README / 시작코드 / 테스트 / 정답)"] --> Learn["apps/learneth (독립 Iframe 앱 + Redux 모델)"]
    Learn -->|"PluginClient postMessage IPC"| Kernel["RemixEngine"]
    Kernel -->|"ensureLearnethWorkspace"| FP["filePanel (워크샵 전용 워크스페이스 격리 생성)"]
    Kernel -->|"setFile / switchFile"| FM["fileManager (실습 파일·정답 파일 로드)"]
    Kernel -->|"testFromPath"| UT["solidityUnitTesting (자동 채점 및 오류 반환)"]

    AdminAPI["Walkthrough API (audience 규칙)"] --> Walk["WalkthroughService (driver.js)"]
    Walk -->|"스텝 전 pre_action: {plugin, method, args}"| Kernel
```

---

## 3. 상태 다이어그램 (State Diagrams)

### State 1: `AppLifecycle` XState v5 부팅 & `EventGuard` 조율 (`libs/remix-lib`)

```mermaid
stateDiagram-v2
    [*] --> idle
    idle --> booting : BOOT
    booting --> activating : PLUGINS_REGISTERED (Native + Directory + Local Iframes)

    state activating {
        [*] --> core : txRunner, layout, notification, editor
        core --> services : corePluginsReady (fileManager, permissionhandler, theme, cache)
        services --> ui : servicePluginsReady (mainPanel, sidePanel, rightSidePanel, tabs, topbar)
        ui --> tools : uiPluginsReady (terminal, filePanel, remixAI, dgit, solidity)
    }

    activating --> ready : EventGuard all(EDITOR_MOUNTED, WORKSPACE_INITIALIZED) -> APP_LOADED

    note right of activating
        EventGuard 조합기:
        - when(WORKSPACE_INITIALIZED) -> registerContextMenuItems()
        - when(EDITOR_MOUNTED) -> 워크스페이스 플러그인 활성화 & 포매터 프리로드
        - when(all(WORKSPACE_PLUGINS_ACTIVATED, WORKSPACE_INITIALIZED)) -> 핀 패널 복원 & URL allowlist 호출
    end note
```

### State 2: Editor 다중 Diff 세션 수명주기 (`apps/remix-ide/src/app/editor/editor.js`)

```mermaid
stateDiagram-v2
    [*] --> NormalEditing : 파일 열기 (fileManager.openFile)
    NormalEditing --> DiffActive : openDiff(git commitChange) 또는 showCustomDiff(source='ai')
    DiffActive --> DiffActive : 다중 diffSessions 전환 (setActiveDiff)

    DiffActive --> Accepting : acceptDiff() 클릭
    Accepting --> NormalEditing : modifiedContent 적용 -> emit(customDiffAccepted) -> closeDiffSession()

    DiffActive --> Discarding : discardDiff() 클릭
    Discarding --> NormalEditing : originalContent 복원 -> emit(customDiffRejected) -> closeDiffSession()

    DiffActive --> NormalEditing : closeDiffSession() (남은 세션 없으면 Diff 종료)
```

---

## 4. 유스케이스 다이어그램 (케이스별 개별 다이어그램 UC-R1 ~ UC-R6, 축 `a`~`f` 대응)

> **규칙 준수**: 각 유스케이스를 케이스별 개별 다이어그램으로 분리하여 `zoorompt-diagrams.md`의 `UC-01`~`UC-09` 및 비교 축 `a`~`f`와 1:1 대조할 수 있도록 구성했습니다.

### UC-R1: Solidity 컨트랙트 작성, 정적 분석 및 다중 Diff 검토 (축 `a`)

```mermaid
flowchart LR
    Dev(["컨트랙트 개발자"])
    AI(["RemixAI Assistant"])

    UC_Main(("UC-R1: 컨트랙트 작성 및 버전 Diff 검토"))
    INC_Edit(("Monaco 에디터 작성 및 포매팅 (Editor, CodeFormat)"))
    INC_Static(("AST 정적 분석 및 보안 경고 표시 (remix-analyzer, Solhint)"))
    EXT_GitDiff(("isomorphic-git 커밋·브랜치 비교 Diff (DGitProvider)"))
    EXT_AIDiff(("AI 수정 제안 showCustomDiff -> Accept/Discard"))

    Dev --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Edit
    UC_Main -.->|"<<include>>"| INC_Static
    EXT_GitDiff -.->|"<<extend>> (버전 변경 비교 시)"| UC_Main
    EXT_AIDiff -.->|"<<extend>> (AI 코드 수정 요청 시)"| UC_Main
    EXT_AIDiff --> AI
```

### UC-R2: Solidity 컴파일 및 로컬 EVM 시뮬레이터(Remix VM) 배포·테스트 (축 `b`)

```mermaid
flowchart LR
    Dev(["컨트랙트 개발자"])
    Sim(["Remix VM / EVM 시뮬레이터"])

    UC_Main(("UC-R2: 컴파일 및 로컬 시뮬레이터 배포·테스트"))
    INC_Comp(("Solidity/Vyper 컴파일 및 외부 Import 해석 (CompilerImports)"))
    INC_Art(("CompilerArtefacts 중앙 아티팩트 캐싱 (ABI, Bytecode, SourceMap)"))
    INC_Deploy(("Remix VM 환경 선택 및 컨트랙트 배포 (udappEnv, udappDeploy)"))
    EXT_Unit(("Solidity 단위 테스트 자동 실행 (remix-tests)"))

    Dev --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Comp
    UC_Main -.->|"<<include>>"| INC_Art
    UC_Main -.->|"<<include>>"| INC_Deploy
    EXT_Unit -.->|"<<extend>> (테스트 스위트 검증 시)"| UC_Main
    INC_Deploy --> Sim
    EXT_Unit --> Sim
```

### UC-R3: 배포된 컨트랙트 트랜잭션 실행, 시나리오 녹화 및 스텝 디버깅 (축 `c`)

```mermaid
flowchart LR
    Dev(["컨트랙트 개발자"])
    Sim(["Remix VM / RPC 노드"])

    UC_Main(("UC-R3: 트랜잭션 실행·시나리오 재생 및 스텝 디버깅"))
    INC_Tx(("함수 호출 트랜잭션 전송 및 상태 변화 확인 (udapp, txRunner)"))
    INC_Trace(("Opcode 트레이스 로드 및 CallTree 구축 (remix-debug)"))
    INC_SrcMap(("OffsetToLineColumn 역매핑 + 라인별 Gas 하이라이트"))
    EXT_Rec(("트랜잭션 시나리오 JSON 녹화 및 runScenario() 재실행"))
    EXT_BP(("브레이크포인트 설정 및 점프 탐색 (BreakpointManager)"))

    Dev --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Tx
    UC_Main -.->|"<<include>>"| INC_Trace
    UC_Main -.->|"<<include>>"| INC_SrcMap
    EXT_Rec -.->|"<<extend>> (반복 시나리오 회귀 테스트 시)"| INC_Tx
    EXT_BP -.->|"<<extend>> (특정 소스 라인 중단 시)"| INC_Trace
    INC_Tx --> Sim
```

### UC-R4: 외부 플러그인 설치, 권한 승인 및 MCP/Skill 연동 (축 `d`)

```mermaid
flowchart LR
    Dev(["컨트랙트 개발자"])
    PlugDev(["플러그인 개발자"])
    Dir(["remix-plugins-directory / MCP 서버"])

    UC_Main(("UC-R4: 플러그인 설치 및 권한 기반 API 연동"))
    INC_Load(("Plugin Manager에서 Iframe/로컬/MCP 플러그인 활성화"))
    INC_Mount(("HostPanel(SidePanel/MainPanel)에 뷰 마운트"))
    INC_Perm(("PermissionHandler 권한 확인 (sensitiveCalls는 세션 동의)"))
    EXT_Skill(("SkillsExplorerModal / load_skill로 skills/name/SKILL.md 로드"))
    EXT_Reg(("profile.json 메타데이터 디렉토리 등록"))

    Dev --> UC_Main
    PlugDev --> EXT_Reg
    UC_Main -.->|"<<include>>"| INC_Load
    UC_Main -.->|"<<include>>"| INC_Mount
    UC_Main -.->|"<<include>>"| INC_Perm
    EXT_Skill -.->|"<<extend>> (AI 스킬 확장 시)"| UC_Main
    INC_Load --> Dir
    EXT_Reg --> Dir
```

### UC-R5: MetaMask 연동 실 테스트넷/메인넷 배포, 컨트랙트 검증 및 실운영 테스트 (축 `e`)

```mermaid
flowchart LR
    Dev(["컨트랙트 개발자"])
    Wallet(["MetaMask / WalletConnect 지갑"])
    Chain(["이더리움 메인넷 / L2 테스트넷"])
    Verifier(["Sourcify / Etherscan / Blockscout"])

    UC_Main(("UC-R5: 실 네트워크 배포·검증 및 배포 컨트랙트 상호작용"))
    INC_PreCheck(("PreDeployChecks 사전 안전성 점검"))
    INC_Sign(("지갑 연결 및 트랜잭션 서명·브로드캐스트 (Injected Provider)"))
    INC_Interact(("배포된 컨트랙트 주소 기반 실 호출/상태 조회 (udappDeployedContracts)"))
    EXT_Verify(("소스코드·메타데이터 컨트랙트 검증 (contract-verification)"))
    EXT_Sim(("트랜잭션 사전 시뮬레이션 (TransactionSimulator / remix-ai-plugin)"))

    Dev --> UC_Main
    UC_Main -.->|"<<include>>"| INC_PreCheck
    UC_Main -.->|"<<include>>"| INC_Sign
    UC_Main -.->|"<<include>>"| INC_Interact
    EXT_Verify -.->|"<<extend>> (배포 후 공개 검증 시)"| UC_Main
    EXT_Sim -.->|"<<extend>> (실 서명 전 드라이런 시)"| INC_Sign
    INC_Sign --> Wallet
    Wallet --> Chain
    INC_Interact --> Chain
    EXT_Verify --> Verifier
```

### UC-R6: LearnEth 인터랙티브 튜토리얼 및 Walkthrough 가이드 학습 (축 `f`)

```mermaid
flowchart LR
    Learner(["학습자 (Learner)"])
    WorkRepo(["remix-workshops Git 저장소"])

    UC_Main(("UC-R6: 인터랙티브 Solidity 튜토리얼 및 투어 학습"))
    INC_WS(("워크샵 전용 워크스페이스 격리 생성 (ensureLearnethWorkspace)"))
    INC_Load(("스텝별 README 및 시작 코드 에디터 로드 (fileManager)"))
    INC_Grade(("solidityUnitTesting.testFromPath 자동 채점 및 오류 피드백"))
    EXT_Ans(("정답 코드 에디터 로드 (showAnswer)"))
    EXT_Tour(("WalkthroughService driver.js + pre_action UI 투어 실행"))

    Learner --> UC_Main
    UC_Main -.->|"<<include>>"| INC_WS
    UC_Main -.->|"<<include>>"| INC_Load
    UC_Main -.->|"<<include>>"| INC_Grade
    EXT_Ans -.->|"<<extend>> (정답 확인 요청 시)"| UC_Main
    EXT_Tour -.->|"<<extend>> (인터페이스 온보딩 시)"| UC_Main
    INC_Load --> WorkRepo
```

---

## 5. 시퀀스 다이어그램 (Sequence Diagrams)

### Sequence 1: 외부 플러그인 활성화, 뷰 마운트 및 권한 검증 (`RemixAppManager`)

```mermaid
sequenceDiagram
    participant Plug as 외부 Iframe 플러그인
    participant Eng as RemixEngine
    participant Mgr as RemixAppManager
    participant Perm as PermissionHandlerPlugin
    participant Target as 대상 플러그인 (fileManager)
    participant Panel as HostPanel (SidePanel)

    Mgr->>Eng: activatePlugin("myPlugin")
    Eng->>Plug: onActivation() (iframe postMessage handshake)
    Eng->>Panel: addView(profile, iframeEl)

    Plug->>Eng: call("fileManager", "writeFile", path, content)
    Eng->>Mgr: canCall(from="myPlugin", to="fileManager", method="writeFile")
    Mgr->>Perm: askPermission(from, to, method, isSensitive=true)
    Perm->>Perm: sessionPermissions 확인 -> 미승인 시 사용자 모달 표시
    Perm-->>Mgr: allow (true)
    Eng->>Target: writeFile 실행 (queueTimeout: 20m)
    Target->>Eng: emit("fileSaved", path)
    Eng-->>Plug: 결과 반환
```

### Sequence 2: 컴파일 → 실행 → 스텝 디버거 소스 역매핑 (`CompilerArtefacts` + `remix-debug`)

```mermaid
sequenceDiagram
    participant Ed as Editor Plugin
    participant Comp as Solidity Compiler
    participant Art as CompilerArtefacts
    participant Udapp as udapp / txRunner
    participant Dbg as remix-debug (Debugger)

    Comp->>Art: emit("compilationFinished", file, source, data)
    Art->>Art: CompilerAbstract 캐시 저장
    Art->>Udapp: emit("compilationSaved")

    Udapp->>Udapp: 트랜잭션 실행 (Remix VM / RPC) -> txHash
    Udapp->>Dbg: debug(txHash)
    Dbg->>Dbg: TraceManager 트레이스 로드 + CallTree 구축
    Dbg->>Art: compilationResult(contractAddress) 조회

    loop 사용자가 스텝 이동 또는 브레이크포인트 점프
        Dbg->>Dbg: vmTraceIndex -> SourceLocation + OffsetToLineColumn + lineGasCost 계산
        Dbg->>Ed: trigger("newSourceLocation", lineColumnPos)
        Ed->>Ed: 해당 소스 파일 라인 실시간 하이라이트
    end
```

### Sequence 3: DeepAgent 실행, DriftMonitor, ToolApprovalGate 및 `RemixMCPServer`

```mermaid
sequenceDiagram
    participant User as 사용자 (RemixAIAssistant)
    participant Agent as DeepAgentInferencer
    participant Drift as DriftMonitorMiddleware
    participant LLM as ModelFactory (LLM)
    participant Gate as ToolApprovalGate
    participant MCP as RemixMCPServer
    participant FM as fileManager / editor

    User->>Agent: 프롬프트 전송 (threadId, HarnessProfile 적용)
    Agent->>Drift: wrapModelCall (캐시 브레이크포인트 + 드리프트 감시)
    Drift->>LLM: 모델 요청
    LLM-->>Drift: tool_call (예: file_write)
    Drift->>Drift: ToolLoopGuard 검사 (루프 시 act 모드 개입)
    Drift-->>Agent: tool_call 전달

    Agent->>Gate: 승인 요청 (민감 쓰기 도구)
    Gate-->>User: UI 승인 확인
    User-->>Gate: 승인
    Gate->>MCP: executeTool("file_write", args)
    MCP->>MCP: Security -> Validation -> FilePermission -> AuditLog
    MCP->>FM: call("fileManager", "writeFile") / showCustomDiff(source="ai")
    FM-->>MCP: 결과 반환
    MCP-->>Agent: ToolResult
    Agent-->>User: 스트리밍 최종 응답 + IndexedDB 체크포인트 저장
```

### Sequence 4: LearnEth Iframe 교육 플러그인 자동 채점 루프 (`apps/learneth`)

```mermaid
sequenceDiagram
    participant Learner as 학습자
    participant Learn as LearnEth (Iframe Plugin)
    participant FP as filePanel
    participant FM as fileManager
    participant UT as solidityUnitTesting

    Learner->>Learn: 워크샵 스텝 선택
    Learn->>FP: ensureLearnethWorkspace("Learneth Basics")
    Learn->>FM: setFile(step/starter.sol) & switchFile()
    Learner->>FM: 에디터에서 코드 작성

    Learner->>Learn: "Check Answer" 클릭
    Learn->>FM: setFile(step/test.sol, 테스트 코드)
    Learn->>UT: call("solidityUnitTesting", "testFromPath", path)
    UT-->>Learn: { totalFailing, errors }
    alt totalFailing == 0
        Learn-->>Learner: 통과 표시 및 다음 스텝 안내
    else 실패
        Learn-->>Learner: 오류 목록 표시 (또는 "Show Answer"로 정답 파일 로드)
    end
```
