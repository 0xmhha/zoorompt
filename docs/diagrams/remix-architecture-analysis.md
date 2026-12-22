# Remix 프로젝트 아키텍처 심층 분석 및 Prompt/Skill IDE 적용 블루프린트

> **분석 대상**: `references/` 하위 Remix 생태계 전체 (`remix-project` 모노레포 및 9개 연관 레포지토리)
> **목적**: Remix의 마이크로커널 플러그인 아키텍처, 워크스페이스/Git/Diff, 실행/테스트/디버깅 파이프라인, AI/MCP/Skill 런타임, 인터랙티브 교육 구조를 모듈 단위로 해부하고, 이를 **Prompt & Skill 작성·실행·버전 Diff·영향도 분석·학습 IDE** 설계에 그대로 적용할 수 있는 수준의 아키텍처 레퍼런스 제공

---

## 1. Executive Summary: 왜 Remix 아키텍처인가?

Remix는 표면적으로 Solidity 스마트 컨트랙트 IDE이지만, 실제 코드베이스를 분석해 보면 본질적으로 **도메인 독립적인 확장형 웹/데스크톱 워크벤치(Workbench) 플랫폼**입니다. 특히 최신 Remix v2.7+ 코드는 이미 **LangGraph 기반 AI Agent, MCP 서버/클라이언트, Skill 로더(`SKILL.md`), Drift 모니터링, 다중 Diff 세션, XState v5 부팅 라이프사이클**까지 내장하고 있어, 구상 중인 **Prompt/Skill IDE**와 구조적으로 매우 높은 동형성(Isomorphism)을 가집니다.

### Remix 생태계 레포지토리 지도

| 레포지토리 | 역할 | 핵심 적용 포인트 |
|---|---|---|
| `remix-project` | 메인 Nx 모노레포 (Web IDE, Electron Desktop, 19+ 코어 라이브러리, 60+ UI 패키지) | 마이크로커널 플러그인 엔진, 가상 FS/Git/Diff, 실행·테스트·디버거, AI/MCP 코어 |
| `remix-plugins-directory` | 외부 서드파티 플러그인 메타데이터 레지스트리 (`profile.json` → `metadata.json`) | 선언적 플러그인 매니페스트 및 동적 마켓플레이스 구조 |
| `remix-workshops` | Git 기반 인터랙티브 교육 커리큘럼 (`config.yml` + 단계별 실습/테스트/정답) | 프롬프트/스킬 학습 코스 및 버전별 실습 패키지 구조 |
| `remix-ai-plugin` | Claude/ChatGPT 외부 AI 클라이언트용 MCP & OpenAPI 브리지 서버 | 외부 Agent Client 연동, Dry-run(simulate) vs Destructive 권한 분리 |
| `remix-claude-plugins` | Claude Code용 플러그인 패키지 (`agents/`, `commands/`, `hooks/`, `skills/`, `.mcp.json`) | Skill/Agent/Command/Hook 패키징 규격 레퍼런스 |
| `remix-ide` / `remix-desktop` | 공식 문서(ReadTheDocs) 및 데스크톱 배포 메타 레포 | 문서화 체계 및 웹/데스크톱 이중 배포 전략 |
| `slither-mcp`, `thegraph-mcp-server`, `web-search-mcp` | 도메인 특화 외부 MCP 서버군 | 프롬프트 실행 시 외부 툴/평가기(Evaluator)를 MCP로 플러그화하는 패턴 |

---

## 2. 전체 시스템 계층 및 Monorepo 모듈 구조

`remix-project`는 **Nx Monorepo**로 구성되어 있으며, **UI 표현 계층(`libs/remix-ui/*`)**, **플러그인 오케스트레이션 계층(`apps/remix-ide`)**, **도메인 엔진 라이브러리(`libs/remix-*`)**, **런타임 어댑터(`remixdesktop`, `remixd`)**가 엄격하게 분리되어 있습니다.

### Diagram 1: Remix 5-Layer 전체 시스템 아키텍처

```mermaid
flowchart TB
    subgraph L1["Layer 1: Presentation Shell & Host Panels (React 18 + Bootstrap 5)"]
        UIApp["RemixApp Shell (remix-ui/app)"]
        TopBar["Topbar & StatusBar"]
        VIcons["VerticalIcons (Activity Bar)"]
        SPanel["SidePanel (Left Host)"]
        MPanel["MainPanel / Editor / Tabs"]
        RPanel["RightSidePanel (AI / Pinned)"]
        Term["Terminal & BottomBar"]
        Modals["Overlay / Popup / Explorer Modals"]
    end

    subgraph L2["Layer 2: Microkernel Plugin Engine & Lifecycle Bus"]
        Engine["RemixEngine (@remixproject/engine)"]
        AppMgr["RemixAppManager (Registry / Loader / AuthZ)"]
        Lifecycle["AppLifecycle (XState v5) + EventGuard"]
        Perm["PermissionHandlerPlugin (Permanent & Session ACL)"]
        API["@remix-api (Typed Method & Event Contracts)"]
        Layout["Layout Plugin (Panel Geometry & Mode State)"]
    end

    subgraph L3["Layer 3: Core IDE Services (Native Plugins)"]
        FM["FileManager (Unified FS API)"]
        Ed["Editor Plugin (Monaco + Multi-Diff + SplitView)"]
        DGit["DGitProvider (isomorphic-git)"]
        Artefacts["CompilerArtefacts (Central Artifact Bus)"]
        Search["Search / Ripgrep / FileDecorator"]
        Walk["WalkthroughService (driver.js) & NudgePlugin"]
    end

    subgraph L4["Layer 4: Domain Engines & Extension Plugins (Internal / Iframe / MCP)"]
        Comp["Compilers (remix-solidity, vyper, circom, noir)"]
        Exec["Execution & Scenario Recorder (udapp, txRunner, simulator)"]
        Test["Unit Testing (remix-tests)"]
        Debug["Step Debugger (remix-debug: Trace + CallTree + Breakpoints)"]
        Analyze["Static Analyzer (remix-analyzer + remix-astwalker)"]
        AI["AI & MCP Core (remix-ai-core: DeepAgent + RemixMCPServer + Skills)"]
        Edu["Education Plugin (apps/learneth via Iframe/Webview IPC)"]
    end

    subgraph L5["Layer 5: Storage, Transport & Runtime Adapters"]
        Proxy["WorkspaceProviderProxy (Pinned EventManager)"]
        IDB["IndexedDB / LightningFS (Browser Local)"]
        Cloud["CloudWorkspaceFileProvider"]
        Remixd["remixd (WebSocket Local FS Daemon)"]
        Electron["remixdesktop (Electron Main Engine + IPC Bridge)"]
        LLM["LLM Transports (OpenRouter / Bedrock / Ollama / Custom Keys)"]
    end

    L1 <-->|"PluginViewWrapper / HostPlugin.addView()"| L2
    L2 <-->|"call() / emit() / on() + QueueTimeout"| L3
    L2 <-->|"Native / Iframe / WS / Electron IPC"| L4
    L3 -->|"Artifact & File Events"| L4
    FM --> Proxy
    DGit --> IDB
    DGit --> Electron
    Proxy --> IDB
    Proxy --> Cloud
    FM --> Remixd
    FM --> Electron
    AI --> LLM
```

### Monorepo 모듈 분류 및 핵심 책임

#### A. Applications (`apps/`)

| 앱 경로 | 호스팅 방식 | 핵심 책임 |
|---|---|---|
| `remix-project/apps/remix-ide/src/app.ts` | Main Web SPA | `RemixEngine`, `RemixAppManager`, 모든 코어/호스트/도메인 플러그인 조립 및 부팅 오케스트레이션 |
| `remix-project/apps/remixdesktop/src/engine.ts` | Electron Main + Renderer | 네이티브 OS FS(`fsPlugin`), 네이티브 Git(`isoGitPlugin`), 터미널(`xterm`), `ripgrep` 등을 Electron Engine IPC로 제공 |
| `remix-project/apps/learneth/src/remix-client.ts` | Local Iframe/Webview Plugin | 인터랙티브 교육 UI. `PluginClient`를 통해 IDE 파일 로드, 테스트 실행, 정답 표시를 원격 제어 |
| `apps/solidity-compiler`, `vyper`, `circuit-compiler`, `noir-compiler`, `solhint`, `doc-gen`, `doc-viewer`, `contract-verification`, `debugger` | Local Iframe Plugin / Standalone | `loadLocalPlugins`로 자동 로드되는 독립 번들 플러그인 (`profile.json` + `index.html`) |
| `apps/remix-ide-e2e` | Nightwatch E2E Suite | 그룹 태그(`#group1`~) 기반 병렬 E2E 테스트 |

#### B. Core Libraries (`libs/`)

| 라이브러리 | 핵심 파일 | 역할 및 재사용 가능한 아키텍처 패턴 |
|---|---|---|
| `remix-project/libs/remix-api/src/lib/remix-api.ts` | `ICustomRemixApi`, `plugins/*-api.ts` | 모든 플러그인 간 RPC 메서드·이벤트 타입 계약의 단일 진실 공급원(SSOT) |
| `remix-project/libs/remix-lib/src/state-machine/app-lifecycle.ts` | `Registry`, `AppLifecycle`, `EventGuard`, `EventManager`, `Storage` | 전역 Service Locator(`Registry`), XState v5 부팅 상태 머신, 조건 조합기(`all`/`any`/`sequence`) |
| `remix-project/libs/remix-core-plugin/src/lib/compiler-artefacts.ts` | `CompilerArtefacts`, `OffsetToLineColumnConverter`, `CompilerImports` | 컴파일 결과물 중앙 저장소, 바이트 오프셋 ↔ 라인/컬럼 변환기, 외부 URI import 해석 |
| `remix-project/libs/remix-git/src/isogit.ts` | `isogit.ts` | 브라우저(IndexedDB)와 데스크톱(Node FS) 양쪽에서 동작하는 `isomorphic-git` 래퍼 |
| `remix-project/libs/remix-ai-core/src/index.ts` | `DeepAgentInferencer`, `RemixMCPServer`, `DriftMonitorMiddleware`, `harnessProfiles` | LangGraph 에이전트 런타임, MCP 서버/클라이언트, 모델 하네스 프로파일, 드리프트 감시, 체크포인트 저장소 |
| `remix-project/libs/remix-debug/src/debugger/debugger.ts` | `Debugger`, `TraceManager`, `BreakpointManager`, `DebuggerStepManager` | 실행 트레이스 캐시, 스텝 이동, 브레이크포인트, 실행 스텝 ↔ 소스 위치 역매핑 |
| `remix-project/libs/remix-tests/src/testRunner.ts` | `testRunner.ts`, `assertionEvents.ts` | IDE 플러그인과 CLI 양쪽에서 실행 가능한 테스트 러너 및 단언 이벤트 스트림 |
| `remix-project/libs/remix-analyzer/src/solidity-analyzer/index.ts` & `remix-astwalker` | `staticAnalysisRunner`, `AstWalker` | AST 순회 기반 플러그형 정적 분석 규칙 프레임워크 (`visit()` + `report()`) |
| `remix-ui/*` (60+ 서브패키지) | `remix-project/libs/remix-ui/app/src/lib/remix-app/remix-app.tsx`, `remix-project/libs/remix-ui/editor/src/lib/remix-ui-editor.tsx` | 도메인 로직과 분리된 순수 React UI 컴포넌트 패키지 (Editor, Git, Workspace, Terminal, Debugger, AI Assistant 등) |
| `remixd` | WebSocket Daemon | 브라우저 IDE가 로컬 파일시스템/CLI 툴에 접근하도록 중계하는 로컬 데몬 |

---

## 3. 핵심 아키텍처 심층 분석 (모듈별 상세 분해)

### 3.1 마이크로커널 플러그인 엔진 & IPC 아키텍처

Remix의 모든 기능—심지어 에디터, 파일 매니저, 레이아웃, 알림, 테마까지—은 동일한 **플러그인 추상화(`@remixproject/engine`)** 위에서 동작합니다. 플러그인 간 직접 참조를 금지하고, **메서드 호출(`call(target, method, ...args)`)**과 **이벤트 구독(`on(target, event, cb)` / `emit(event, ...args)`)**으로만 통신합니다.

#### 핵심 구성 요소
1. **Declarative Plugin Profile (`Profile`)**:
   - 모든 플러그인은 `name`, `methods` (노출 RPC 화이트리스트), `events` (발행 이벤트), `location` (`sidePanel` | `mainPanel` | `rightSidePanel` | `none`), `canActivate` (활성화 가능한 대상 플러그인 목록), `permission` (권한 검사 필요 여부)을 선언합니다.
   - 예: `remix-plugins-directory/plugins/learneth/profile.json`
2. **Queue Timeout 차등 정책 (`remix-project/apps/remix-ide/src/remixEngine.js`)**:
   - 플러그인 간 RPC는 직렬 큐를 타며, 작업 특성에 따라 타임아웃을 플러그인별로 차등 설정합니다.
   - 기본값 `10초`, Git(`dgitApi`/`isogit`) `4분`, 파일 시스템(`fileManager`/`filePanel`) `20분`, 장시간 에이전트 실행(`remixAI`) `120분` (실제 stall은 에이전트 내부 `InactivityTimeoutManager`가 감지).
   - **시사점**: Prompt/Skill IDE에서도 단순 파일 읽기와 멀티스텝 LLM Agent 실행의 RPC 타임아웃 및 취소(AbortSignal) 정책을 반드시 분리해야 합니다.
3. **4가지 플러그인 호스팅 토폴로지**:
   - **Native In-Process (`Plugin` / `ViewPlugin`)**: 메인 번들에 포함. UI가 있으면 `HostPlugin`(`sidePanel` 등)에 `addView()`로 마운트.
   - **Sandboxed Iframe (`IframePlugin`)**: `remix-plugins-directory`의 원격 URL 또는 `plugins/<name>/index.html` 로컬 번들을 `<iframe>`으로 격리 실행하고 `postMessage`로 RPC 통신.
   - **WebSocket (`WebsocketPlugin`)**: `remixd`처럼 로컬 프로세스와 WebSocket으로 통신.
   - **Electron IPC (`ElectronPlugin`)**: `remix-project/apps/remixdesktop/src/engine.ts`가 별도의 `Engine`을 Main 프로세스에 띄우고, Renderer의 프록시 플러그인(`apps/remix-ide/src/app/plugins/electron/*`)과 `ipcMain.handle`로 브리지.
4. **권한 모델 및 보안 경계 (`remix-project/apps/remix-ide/src/remixAppManager.ts#L169-L300`, `remix-project/apps/remix-ide/src/app/plugins/permission-handler-plugin.tsx`)**:
   - `requiredModules`: 사용자가 비활성화할 수 없는 시스템 필수 모듈.
   - `isNative(name)`: 내장 신뢰 플러그인은 권한 팝업을 생략.
   - `sensitiveCalls`: `fileManager.writeFile`, `web3Provider.sendAsync` 같은 민감 호출은 외부 플러그인 요청 시 `localStorage` 영구 저장이 아니라 **세션 단위(`sessionPermissions`)**로만 승인하며 매 세션 사용자 동의를 요구.
   - URL 쿼리파라미터 기반 자동 호출(`?call=plugin//method`)은 `urlCallAllowlist.ts`로 화이트리스트 통제.

#### Diagram 2: 플러그인 호출, 권한 검증 및 Host Panel 마운트 시퀀스

```mermaid
sequenceDiagram
    participant Caller as External/Iframe Plugin
    participant Engine as RemixEngine
    participant Mgr as RemixAppManager
    participant Perm as PermissionHandlerPlugin
    participant Target as Target Plugin (e.g. fileManager)
    participant Host as HostPanel (SidePanel / MainPanel)

    Note over Caller,Host: 1. Plugin Activation & View Mounting
    Mgr->>Engine: activatePlugin("myPlugin")
    Engine->>Caller: onActivation()
    opt ViewPlugin or IframePlugin with location
        Engine->>Host: addView(profile, viewElement)
        Host->>Host: register PluginRecord & emit focusChanged
    end

    Note over Caller,Target: 2. Cross-Plugin RPC Call with Authorization
    Caller->>Engine: call("fileManager", "writeFile", path, content)
    Engine->>Mgr: canCall(from="myPlugin", to="fileManager", method="writeFile")
    alt isNative(from) || partnerPlugins[from]
        Mgr-->>Engine: true (bypass prompt)
    else External Plugin
        Mgr->>Perm: askPermission(fromProfile, toProfile, method, isSensitive=true)
        Perm->>Perm: Check sessionPermissions (if sensitive) or localStorage
        opt Not yet granted
            Perm-->>Perm: Show PermissionHandlerDialog to User
        end
        Perm-->>Mgr: boolean (allow / deny)
    end
    alt Allowed
        Engine->>Target: execute writeFile(path, content) [with queueTimeout]
        Target-->>Engine: result
        Target->>Engine: emit("fileSaved", path)
        Engine-->>Caller: resolve(result)
    else Denied
        Engine-->>Caller: reject(PermissionDeniedError)
    end
```

---

### 3.2 결정론적 부팅과 XState v5 라이프사이클 관리

플러그인이 100개 이상으로 늘어나면 가장 흔히 발생하는 버그가 **초기화 경합(Race Condition)**입니다 (예: 에디터 마운트 전에 파일 열기 시도, 워크스페이스 초기화 전에 컨텍스트 메뉴 등록 시도). Remix는 이를 **`remix-project/libs/remix-lib/src/state-machine/app-lifecycle.ts`**(XState v5)와 **`remix-project/libs/remix-lib/src/state-machine/event-guard.ts`**의 이중 구조로 해결합니다.

- **Phase 기반 부팅**: `CORE_PLUGINS` → `SERVICE_PLUGINS` → `UI_PLUGINS` → `TOOL_PLUGINS` 순으로 단계적 활성화 (`remix-project/apps/remix-ide/src/app.ts#L773-L945`).
- **EventGuard 조합기(Combinator)**: `all('EDITOR_MOUNTED', 'WORKSPACE_INITIALIZED')`, `any(...)`, `sequence(...)`를 선언적으로 등록. 조건이 이미 만족된 뒤에 `when()`을 호출해도 `firedEvents` 히스토리를 조회해 즉시 콜백을 실행하므로 "이벤트를 놓치는(missed event)" 버그가 원천 차단됩니다.
- **상태 복원 (`PluginLoader`)**: 마지막 활성 플러그인 목록을 `localStorage` 또는 URL `?activate=...`에서 복원하되, 일회성/무거운 플러그인(`donotAutoReload`)은 자동 재활성화에서 제외합니다.

#### Diagram 3: AppLifecycle 상태 전이 및 EventGuard 오케스트레이션

```mermaid
stateDiagram-v2
    [*] --> idle
    idle --> booting : BOOT
    booting --> activating : PLUGINS_REGISTERED (Native + Iframe Directory)

    state activating {
        [*] --> core : txRunner, layout, notification, editor
        core --> services : corePluginsReady (fileManager, permissionhandler, theme, cache)
        services --> ui : servicePluginsReady (mainPanel, sidePanel, rightSidePanel, tabs, topbar)
        ui --> tools : uiPluginsReady (terminal, filePanel, remixAI, dgit, solidity)
    }

    activating --> ready : EventGuard all("EDITOR_MOUNTED", "WORKSPACE_INITIALIZED") -> APP_LOADED

    note right of activating
        EventGuard Combinators:
        - when("WORKSPACE_INITIALIZED") -> registerContextMenuItems()
        - when("EDITOR_MOUNTED") -> activate workspace plugins & preload formatter
        - when(all("WORKSPACE_PLUGINS_ACTIVATED", "WORKSPACE_INITIALIZED")) -> restore pinned panel & run URL calls
    end note
```

---

### 3.3 UI 쉘 & Host Panel 아키텍처

UI 레이어는 React 18로 작성되지만, **상태와 제어권은 Plugin 시스템이 소유**하고 React는 플러그인이 `dispatch`로 밀어 넣는 상태를 렌더링하는 구조를 취합니다.

1. **`AbstractPanel` (`remix-project/apps/remix-ide/src/app/components/panel.ts`)**:
   - `HostPlugin`을 상속하여 `addView(profile, view)`, `removeView(profile)`, `showContent(name)`, `currentFocus()`를 표준화.
   - `SidePanel`, `RightSidePanel`, `MainPanel`, `HiddenPanel`, `PopupPanel`, `OverlayPanel`이 모두 이 패턴을 공유.
2. **`PluginViewWrapper` 브리지**:
   - 예: `remix-project/apps/remix-ide/src/app/editor/editor.js#L114-L162`, `remix-project/apps/remix-ide/src/app/plugins/skills-explorer-modal.tsx#L49-L125`.
   - 클래스 기반 Plugin 인스턴스가 `setDispatch()`를 받아 React 컴포넌트 트리에 상태를 푸시(`renderComponent()` → `updateComponent(state)`). 이를 통해 **비-React 코드(엔진/IPC/워커)와 React UI의 결합도를 최소화**합니다.
3. **`Layout` 플러그인 (`remix-project/apps/remix-ide/src/app/panels/layout.ts`)**:
   - 에디터 vs 메인 패널(`home`, `quick-dapp-v2` 등) 전환, 플러그인별 최적 패널 너비(`enhanced: { dgit: true, solidity: { width: 320 } }`), 전체화면 AI 모드(`showAIChatMaximized` / `restoreFromAIChatMaximized`)를 중앙 관리.
   - AI 에이전트가 현재 UI 상태를 파악할 수 있도록 직렬화 가능한 스냅샷(`getLayoutState()`)을 노출.

---

### 3.4 가상 파일시스템, 워크스페이스 프록시 & 버전관리/Diff 아키텍처

사용자가 구상 중인 **버전별 히스토리 관리와 Diff 비교 기능**에 가장 직접적인 레퍼런스가 되는 핵심 계층입니다.

1. **통합 파일 매니저 (`FileManager`, `remix-project/apps/remix-ide/src/app/files/fileManager.ts`)**:
   - 경로 prefix를 해석해 4개 백엔드 Provider(`browser`, `workspace`, `localhost`/`remixd`, `electron`)로 투명하게 라우팅.
   - `limitPluginScope()`로 외부 플러그인의 루트 탈출을 차단.
   - `fileManager.diff(change: commitChange)`로 Git 커밋 변경사항을 에디터 Diff 모드로 즉시 연결.
2. **투명 스토리지 전환 (`WorkspaceProviderProxy`, `remix-project/apps/remix-ide/src/app/files/workspaceProviderProxy.ts`)**:
   - **매우 뛰어난 설계 패턴**: `fileProviders.workspace` 슬롯에 JS `Proxy`를 영구 배치하고, `EventManager`를 로컬 프로바이더에 고정(pin)합니다.
   - 로컬(IndexedDB) ↔ 클라우드 워크스페이스 전환 시 내부 위임자(`_cloudProvider`)만 교체하므로, `fileManager`·`dgit`·React 구독자들이 **리스너를 재등록할 필요 없고 핫스왑 경합이 전혀 발생하지 않습니다**.
3. **브라우저 내장 Git 엔진 (`DGitProvider` + `remix-git`, `remix-project/apps/remix-ide/src/app/files/dgitProvider.ts`, `remix-project/libs/remix-git/src/isogit.ts`)**:
   - 웹 환경에서는 `isomorphic-git` + `IndexedDBStorage`(`window.remixFileSystemCallback`)로 서버 없이 완전한 Git 버전 관리(`init`, `add`, `commit`, `branch`, `checkout`, `log`, `readblob`, `resolveref`, `getCommitChanges`, `compareBranches`) 수행.
   - 데스크톱(Electron) 환경에서는 동일한 API를 `isogit` Electron 플러그인으로 위임.
   - GitHub API(`Octokit`) 연동으로 원격 커밋 페이징(`remotecommits`), push/pull/clone 지원.
4. **에디터 다중 Diff 세션 & Split View (`Editor`, `remix-project/apps/remix-ide/src/app/editor/editor.js#L549-L706`)**:
   - **다중 Diff 세션 관리**: `diffSessions[diffId]`에 `{ originalPath, modifiedPath, originalContent, modifiedContent, filePath, source, createdAt }`를 관리하여 여러 파일/버전의 Diff를 동시에 추적하고 전환(`setActiveDiff`, `getDiffSessions`, `closeDiffSession`).
   - **Diff 출처 구분 (`diffSource`)**: Git 커밋 비교뿐 아니라 AI가 제안한 수정(`source: 'ai'`)과 이미 적용된 수정(`'ai-applied'`)을 구분하여, 상단 액션 바에서 **Accept(`acceptDiff` → `customDiffAccepted`) / Discard(`discardDiff` → `customDiffRejected`)** 워크플로우 제공.
   - **Split View (`openSplitView`)**: 서로 다른 두 파일을 나란히 표시(프롬프트 vs 실행 결과 나란히 보기에 직결).
   - **코드 데코레이션 & 마커**: 플러그인별로 스코프가 격리된 `highlight`, `addAnnotation`, `addLineText`, `addErrorMarker`, `clearDecorationsByPlugin` API 제공.

#### Diagram 4: Workspace Storage Proxy + Git Versioning + Editor Multi-Diff 데이터 흐름

```mermaid
flowchart LR
    subgraph Storage["Storage Abstraction"]
        Proxy["WorkspaceProviderProxy (Pinned EventManager)"]
        IDB["IndexedDB / LightningFS"]
        Cloud["CloudWorkspaceProvider"]
        LocalFS["Electron FS / remixd"]
        Proxy -->|"Local Mode"| IDB
        Proxy -->|"Cloud Mode"| Cloud
    end

    subgraph CoreFS["Core File & Version Services"]
        FM["FileManager Plugin"]
        DGit["DGitProvider (isomorphic-git)"]
        GitUI["GitPlugin (SidePanel UI)"]
        FM --> Proxy
        FM --> LocalFS
        DGit --> IDB
        DGit --> LocalFS
        GitUI -->|"commit / branch / compareBranches"| DGit
    end

    subgraph EditorDiff["Editor & Multi-Diff Engine (Monaco)"]
        EdPlugin["Editor Plugin"]
        Sessions["diffSessions Map (diff_1, diff_2, ...)"]
        Split["SplitView State (leftPath | rightContent)"]
        Deco["Plugin-Scoped Decorations (Markers / Highlights / Breakpoints)"]
        EdUI["Monaco Editor / DiffEditor UI"]

        EdPlugin --> Sessions
        EdPlugin --> Split
        EdPlugin --> Deco
        Sessions --> EdUI
        Split --> EdUI
    end

    AI["AI Agent (showCustomDiff)"] -->|"source='ai' (Accept/Discard)"| EdPlugin
    GitUI -->|"commitChange (readblob OID A vs OID B)"| FM
    FM -->|"openDiff(change)"| EdPlugin
    EdPlugin -->|"customDiffAccepted -> open() & save"| FM
```

---

### 3.5 실행, 아티팩트, 레코더, 테스트, 정적분석 & 스텝 디버거 파이프라인

Remix가 단순 에디터를 넘어 **검증·디버깅·분석 워크벤치**로 기능하게 만드는 핵심은 **"Artifact Bus + Trace Recorder + Source Reverse-Mapping"** 구조입니다.

1. **중앙 아티팩트 버스 (`CompilerArtefacts`, `remix-project/libs/remix-core-plugin/src/lib/compiler-artefacts.ts`)**:
   - 여러 컴파일러(`solidity`, `vyper`, `hardhat`, `foundry` 등)가 발행하는 `compilationFinished` 이벤트를 한 곳에서 구독해 정규화된 `CompilerAbstract` 객체로 캐싱하고 `compilationSaved`를 재발행.
   - 하위 소비자(배포, 분석기, 디버거, 테스트, AI)는 특정 컴파일러에 결합되지 않고 `CompilerArtefacts`만 조회.
2. **실행 & 시나리오 레코더 (`udapp`, `remix-project/apps/remix-ide/src/app/udapp/run-tab.tsx`, `remix-project/apps/remix-ide/src/app/udapp/udappTransactions.tsx`, `remix-project/apps/remix-ide/src/app/plugins/txRunnerPlugin.ts`)**:
   - 실행 탭을 5개의 마이크로 플러그인으로 수평 분해: `udappEnv`(실행 환경 선택), `udappDeploy`(배포), `udappDeployedContracts`(인스턴스 상태), `udappTransactions`(히스토리 & 레코더), `txRunner`(실제 실행 엔진).
   - **Scenario Recording & Replay**: 모든 실행을 `RecorderData.journal` JSON 시나리오 파일로 저장하고, `runScenario(scenarioPath)`로 동일한 시퀀스를 재실행하여 회귀 테스트 가능.
3. **플러그형 정적 분석기 (`remix-analyzer`, `remix-project/libs/remix-analyzer/src/solidity-analyzer/index.ts`)**:
   - `AstWalker.walkFull()`이 단일 AST 패스로 모든 활성 분석 모듈의 `visit(node)`를 호출하고, 순회 종료 후 각 모듈의 `report(compilationResult)`를 수집하는 **Visitor + Rule Registry 패턴**.
   - 개별 규칙 내부 예외가 전체 분석 파이프라인을 중단시키지 않도록 모듈 단위 `try/catch` 격리.
4. **듀얼 모드 단위 테스트 러너 (`remix-tests`, `remix-project/libs/remix-tests/src/testRunner.ts`)**:
   - 동일한 코어 라이브러리를 IDE 플러그인(`solidityUnitTesting`)과 CLI로 동시 제공.
   - `assertionEvents`를 통해 각 단언(assertion)의 통과/실패를 스트리밍 보고 → `learneth` 같은 교육 플러그인도 `call('solidityUnitTesting', 'testFromPath', path)` 한 줄로 자동 채점에 재사용.
5. **스텝 디버거 & 소스 역매핑 (`remix-debug`, `remix-project/libs/remix-debug/src/debugger/debugger.ts`)**:
   - `TraceManager` + `TraceCache`: 전체 실행 트레이스를 메모리에 인덱싱.
   - `CallTree` + `OffsetToLineColumnConverter`: 특정 실행 스텝(`vmTraceIndex`)을 원본 소스 파일의 `(line, column)` 및 해당 라인의 실행 비용(`lineGasCost`)으로 역매핑.
   - `BreakpointManager` + `DebuggerStepManager`: 스텝 전진/후진, 브레이크포인트 점프 시 `newSourceLocation` 이벤트를 발행해 에디터의 정확한 라인을 하이라이트.

#### Diagram 5: 컴파일·실행·레코딩·분석·디버깅 통합 파이프라인

```mermaid
flowchart LR
    Source["Source Files (Editor / FileManager)"] --> Compiler["Compiler Plugins (Solidity / Vyper / etc.)"]
    Compiler -->|"compilationFinished"| ArtBus["CompilerArtefacts (Central Artifact Store)"]

    ArtBus -->|"AST + Metadata"| Analyzer["Static Analyzer (AstWalker + Rule Modules)"]
    Analyzer -->|"Warnings + Locations"| EdDeco["Editor Annotations & FileDecorator"]

    ArtBus -->|"ABI + Bytecode"| Runner["TxRunner & udapp (Multi-Env Execution)"]
    Runner -->|"Journal JSON"| Recorder["TransactionsPlugin (Save & Replay Scenario)"]
    Recorder -->|"runScenario()"| Runner

    ArtBus -->|"Compiled Tests"| Tester["remix-tests (IDE Plugin + CLI)"]
    Tester -->|"assertionEvents"| TestUI["Test Results & LearnEth Grader"]

    Runner -->|"Tx Hash / Trace"| TraceMgr["remix-debug (TraceManager + CallTree)"]
    ArtBus -->|"SourceMap"| TraceMgr
    TraceMgr -->|"OffsetToLineColumn + Cost"| StepUI["Step Debugger & Editor Line Highlight"]
```

---

### 3.6 AI Agent, MCP 서버, Skill 로더 및 드리프트 모니터링 아키텍처

최신 `remix-ai-core`는 **Prompt/Skill IDE를 만들 때 사실상 교과서적인 LLM/Agent 런타임 구조**를 구현해 놓았습니다.

1. **에이전트 런타임 오케스트레이션 (`DeepAgentManager` & `DeepAgentInferencer`)**:
   - `remix-project/apps/remix-ide/src/app/plugins/remixAI/DeepAgentManager.ts`: 동시 초기화 락(`enablePromise`), 실행 중 재초기화 지연(`deferredReinit` — 진행 중인 에이전트 실행을 끊지 않고 완료 후 리빌드), 실패 후 자동 복구(`ensureReady`).
   - `remix-project/libs/remix-ai-core/src/inferencers/deepagent/DeepAgentInferencer.ts`: LangGraph `createDeepAgent` 기반.
     - **브라우저 영속 체크포인트**: `IndexedDBCheckpointSaver`로 대화 스레드/에이전트 상태를 브라우저에 저장.
     - **파일시스템 바인딩**: `RemixFilesystemBackend`로 에이전트의 파일 읽기/쓰기를 `fileManager`에 연결.
     - **Human-in-the-Loop**: `ToolApprovalGate`로 파괴적/민감 툴 호출 시 사용자 승인 게이트 적용.
     - **관측성(Observability)**: `Langfuse` 콜백 핸들러 통합.
2. **모델 하네스 프로파일 (`harnessProfiles.ts`, `remix-project/libs/remix-ai-core/src/inferencers/deepagent/harnessProfiles.ts`)**:
   - **핵심 교훈**: "모든 모델에 동일한 시스템 프롬프트와 동일한 툴 셋을 던지면 약한 모델이나 특정 패밀리에서 실패한다."
   - 클라이언트 코드에 모델 ID를 하드코딩하지 않고, 카탈로그(`transport:modelId`)로부터 `systemPromptSuffix`, `excludedTools`, `toolDescriptionOverrides`, `generalPurposeSubagent` 설정을 동적 해석(`resolveHarnessProfile` + `applyHarnessToolRules`).
3. **실행 중 드리프트 감시 미들웨어 (`DriftMonitorMiddleware`, `remix-project/libs/remix-ai-core/src/inferencers/deepagent/driftMonitorMiddleware.ts`)**:
   - LLM 호출 스택 최내부(`wrapModelCall`)에 위치하여 **관찰 모드(`observe`)**와 **개입 모드(`act`)**를 전환.
   - 감지기: `ToolLoopGuard`(반복 툴 호출 감지/중단), `detectEcho`(입력 메아리 응답 재시도), `RepeatTracker`(동일 답변 반복), `detectInstructionDrift`(규칙 이탈), `detectContextLeak`(`ContextLeakGuardMiddleware`).
   - 주기적 규칙 리마인더(`REMIND_EVERY_TURNS`) 및 요약 후 리마인더 주입 — 단, 스레드 영구 기록을 오염시키지 않고 요청 시점에만 임시 주입.
4. **양방향 MCP 아키텍처 (`RemixMCPServer` & `MCPServerManager`)**:
   - **IDE → Agent 방향 (`remix-project/libs/remix-ai-core/src/remix-mcp-server/RemixMCPServer.ts`)**: IDE의 17개 영역(File, Compile, Deploy, Debug, Analysis, Tutorials, Skills, UIAutomation 등)을 MCP Tool(`RemixToolRegistry`)과 Resource(`RemixResourceProviderRegistry`)로 노출. 모든 호출은 `SecurityMiddleware` → `ValidationMiddleware` → `FilePermissionMiddleware` → `AuditLog` 파이프라인을 통과.
   - **Agent → External Tools 방향 (`remix-project/apps/remix-ide/src/app/plugins/remixAI/MCPServerManager.ts`)**: 외부 MCP 서버 동적 추가/제거, 권한 기반 기본 서버 활성화(`PermissionsApiService`), 에이전트 시작 전 `waitForServersReady()` 동기화.
   - **External AI Client → Remix (`remix-ai-plugin/README.md`, `remix-claude-plugins/plugins/remix/.claude-plugin/plugin.json`)**: Claude/ChatGPT가 MCP 또는 OpenAPI Action으로 Remix 기능을 호출하되, `ENABLE_TRANSACT=false` 시뮬레이션 전용 빌드와 `readOnlyHint`/`destructiveHint` 힌트로 안전 경계를 강제.
5. **Skill 패키징 및 로더 (`remix-project/apps/remix-ide/src/app/plugins/skills-explorer-modal.tsx`, `remix-project/libs/remix-ai-core/src/remix-mcp-server/handlers/SkillLoaderHandler.ts`)**:
   - Skill 표준 디렉토리 규약: `skills/{name}/SKILL.md` (YAML frontmatter에 `name`, `description`) + 보조 `resources/*`.
   - UI(`SkillsExplorerModalPlugin`)와 AI 툴(`load_skill` MCP 핸들러) 양쪽에서 동일한 Skill 규격을 로드해 워크스페이스 파일로 배치.

#### Diagram 6: AI Agent + Middleware Stack + MCP + Skill 아키텍처

```mermaid
flowchart TB
    User["User / RemixAIAssistant UI"] -->|"prompt / threadId"| Mgr["DeepAgentManager (Lock / DeferredReinit / ModelManager)"]
    Mgr --> Agent["DeepAgentInferencer (LangGraph)"]

    subgraph MW["Agent Middleware Stack"]
        M1["RemixDeepAgentMiddleware (Context Envelope + Cache Breakpoint)"]
        M2["ContextLeakGuardMiddleware"]
        M3["RemixVisionMiddleware"]
        M4["DriftMonitorMiddleware (ToolLoop / Echo / InstructionDrift)"]
        M1 --> M2 --> M3 --> M4
    end

    Agent --> MW
    Agent --> Harness["HarnessProfiles (Model-specific Suffix & Tool Rules)"]
    Agent --> CP["IndexedDBCheckpointSaver (Thread Persistence)"]
    Agent --> Obs["Langfuse Callback (Trace & Cost Observability)"]

    MW --> ModelFac["ModelFactory (OpenRouter / Bedrock / Ollama / BYOK)"]

    Agent --> Gate["ToolApprovalGate (Human-in-the-Loop)"]
    Gate --> InternalMCP["RemixMCPServer (Security -> Validation -> FilePerm -> AuditLog)"]
    Gate --> ExtMCP["MCPServerManager (External MCP Servers)"]

    InternalMCP --> Handlers["17+ Tool Handlers (File / Compile / Debug / SkillLoader / UIAutomation)"]
    InternalMCP --> Providers["Resource Providers (Project / Compilation / Debug / Context)"]
    Handlers -->|"plugin.call()"| IDE["Remix Core Plugins (fileManager / editor / dgit / tests)"]
```

---

### 3.7 인터랙티브 교육 & 가이드 아키텍처

1. **선언적 워크샵 패키지 (`remix-workshops`, `remix-workshops/Basics/config.yml`)**:
   - Git 저장소 자체가 커리큘럼 DB. 코스별 `config.yml`(id, name, level, tags, ordered `steps`)과 각 스텝 폴더(`README.md`, 시작 코드, 테스트 파일, 정답 파일)로 구성.
2. **Iframe 기반 교육 플러그인 (`apps/learneth`, `remix-project/apps/learneth/src/remix-client.ts`, `remix-project/apps/learneth/src/redux/models/remixide.ts`)**:
   - IDE 코어와 완전히 독립된 React/Redux 앱이 `PluginClient`로 연결되어 다음 학습 루프를 자동 실행:
     `워크스페이스 격리 생성(ensureLearnethWorkspace)` → `실습 파일 로드(fileManager.setFile & switchFile)` → `사용자 수정` → `자동 채점(solidityUnitTesting.testFromPath)` → `오류 피드백 또는 정답 보기(showAnswer)`.
3. **컨텍스트 가이드 투어 (`WalkthroughService`, `remix-project/WALKTHROUGH_API.md`)**:
   - `driver.js` 기반 단계별 UI 하이라이트 + 각 스텝 실행 전 특정 플러그인 메서드를 자동 호출하는 `pre_action: { plugin, method, args }` 메커니즘.

---

## 4. zoorompt 프로젝트 적용 블루프린트 (정식 스펙 정합안)

> **정합성 기준**: 이 섹션은 [`docs/specs/`](../specs/README.md)(확정 `D-01`–`D-18`, `F-01`–`F-49`, `N-01`–`N-12`), [`zoorompt-architecture.md`](zoorompt-architecture.md), 및 [`zoorompt-diagrams.md`](zoorompt-diagrams.md)를 단일 진실 공급원(SSOT)으로 삼아, Remix의 검증된 IDE 패턴을 **`zoorompt`의 Go 18개 패키지 코어 + React(Vite + CodeMirror 6 + typed reducers + Zod + pnpm, `D-11`) + OS 프로세스 격리 + 39테이블 순수 Append-only(`D-18`) + CISO 방어 아키텍처**에 맞춰 선별 매핑합니다.

### 4.1 Remix ↔ zoorompt 모듈 1:1 매핑

| 계층 | Remix 원본 모듈 | zoorompt 대응 모듈 (`docs/specs/`) | 핵심 채택 및 의도적 아키텍처 전환 |
|---|---|---|---|
| **코어 런타임** | 브라우저 JS `RemixEngine` + 선택적 Electron | **단일 CGO-free Go 바이너리 (`cmd/zoorompt`, 18개 `internal/*`)** + `127.0.0.1` API 전용 React UI (`D-03`, `N-06`) | CLI 에이전트 자식 프로세스 격리, 캡처 프록시, 프로세스 그룹 제어에 Go가 최적 |
| **UI 쉘 & 에디터** | React 18 + Monaco + XState v5 `AppLifecycle` | **Vite + React + CodeMirror 6(`@codemirror/merge`) + typed reducers + Zod + pnpm (`D-11`)** + 엄격 CSP + Opaque `<iframe sandbox>` (`N-10`) | `go:embed` 경량화, `default-src 'self'` CSP 충돌 제거, LLM HTML 산출물 Stored XSS 차단 |
| **작성·검증·Diff** | `DGitProvider` + `remix-solidity` + `Editor` `diffSessions` | **`internal/diff`** (Manifest SHA-256 `F-01`, 3-Pass Change Unit `F-02`, Phase 1 임포트 구조 검증 `F-37`, 동기화 v1↔v2 Prompt & 결과/컨텍스트 Diff `F-14`) + Phase 3 토큰/호환성 `linter` | 1바이트·줄바꿈 차이를 불변 해시로 기록하고, 모든 수정 제안은 보안 스캔 후 Candidate-Only(`F-33`, `N-11`)로만 생성 |
| **빠른 실행 & A/B 실험** | `Remix VM` + `udapp` + `TransactionsPlugin` | **`internal/engine` + `internal/runners`** (신뢰 코어 `F-32`: Claude Code/API Ph1, Ollama Ph4, OpenAI/Codex/Agy Ph7) + Playground `exploratory`(`F-38`, `D-13`) + `scenario` 재생(`F-39`) + 정식 교차 A/B(`F-09`) | 탐색(`exploratory`)·학습(`tutorial`) 실행과 정식 실험(`experiment`)의 Verdict 오염 원천 차단 |
| **세션 컨텍스트 관리** | `RemixDeepAgentMiddleware` 컨텍스트 봉투 | **`internal/capture` 하드닝 프록시 + `run_context_turn` 원장 (`F-06`, `F-47`, `D-18`)** | 턴별 `system`, `tools`, `messages`, 스킬, 토큰 비중을 헤더 없이 기록하고 실제 API 키는 프록시에서만 아웃바운드 주입 |
| **시각 디버거** | `remix-debug` (`TraceManager` + `SourceMap`) | **`internal/trace` (6종 `trace_step` + 9종 `behaviour_event`) + 5살도 이해하는 시각 의사결정 타임라인 & A/B 최초 분기점 디버거 (`F-12`, `F-40`)** | 평문 노드-화살표 플로우 + 클릭 상세 드로어 + 프롬프트 Change Unit 하이라이트 |
| **평가 & 판정** | `remix-tests` (IDE + CLI) | **`internal/grade`** (`file`/`regex`/`behaviour`/논스-격리 무도구 `llm`/`plugin`, 9-4 규칙, 양측 Fisher 검정, 블라인드 투표 `F-04`, `F-11`, `F-13`) | 환경 실패(`env_failed`) 분모 분리 및 LLM Judge 프롬프트 인젝션 방어 (`N-11`) |
| **가이드·리뷰·분석** | `remix-analyzer` + `harnessProfiles` + `DeepAgent` | **`internal/review`** (3계층 가이드, 격리 무도구 리뷰, `uncited` 검증 `F-16`–`F-19`) + **`internal/analyse`** (데이터 기반 `lens`, Loopback 전용 `local-only`, `claim`, `F-20`–`F-24`) | 런타임 `DriftMonitor` `act` 개입은 실험 오염 방지를 위해 의도적 비채택 |
| **플러그인 & 보안** | Iframe/Native 플러그인 + `remix-plugins-directory` | **`internal/plugins` (stdio JSON-RPC 2.0)** + 커밋 고정 카탈로그 & 무원격 선언적 `uiCards[]`(`F-41`) + **3계층 보안 가드 & 리뷰(`F-49`, `D-17`)** | Install Guard 정적 스캔, Trust Tiers, 스폰 전 `tree_sha256` 검증(`-32008`), Data-Class 재시작(`D-10e`), Zero-Secret `host/requestLlmCall`, `cleanedTraceBlob` 전용 이벤트 |
| **배포 & 실클라이언트** | MetaMask 배포 + Sourcify 검증 | **`internal/publish` (`F-42`–`F-44`, `D-14`)**: 크로스벤더 패키징 → `shareable` 전용 GitHub PR/Tag/Release → 기본 읽기전용 확인 + 옵트인 설치/Undo/스모크 테스트 | `slot-k` 실험 환경과 실사용 Agent Client의 물리적 분리 유지 |
| **인터랙티브 교육** | `apps/learneth` + `remix-workshops` + `WalkthroughService` | **`internal/tutorial` (`F-45`, `F-46`, `D-15`)**: 모델별 선언적 Git 워크샵(`run_kind = tutorial`, 비신뢰 데이터 격리) + `shareable` 실험의 워크샵 내보내기 | 플러그인 자동 설치·`mcp_servers` 금지, `allowedTools` 승인 및 비용 상한(`N-05`) 강제 |
| **저장소·백업·동기화** | IndexedDB + Gist/Cloud Proxy | **39개 순수 Append-only SQLite/Postgres + Content Blobs (`internal/store`, `D-18`)** + **단일 `internal/egress` 관문** + `age` 백업(`internal/backup`, Tar-Slip 방어) + RLS 동기화(`internal/sync`) | `shareable < redacted < local-only` 래티스(`D-10f`), Fail-Closed `redactor`(`D-12`), 전수 `audit` |

---

### 4.2 zoorompt 목표 아키텍처 요약 (Diagram 7)

전체 Level 1–3 다이어그램, 35개 테이블 ERD, 상태 4종, 케이스별 개별 유즈케이스(`UC-01`–`UC-09`), 시퀀스 8종은 [`zoorompt-diagrams.md`](zoorompt-diagrams.md)를 참고하세요.

```mermaid
flowchart TB
    subgraph Shell["1. React Workbench UI (Vite + CodeMirror 6 + Zod + CSP + Opaque iframe sandbox, D-11, N-10)"]
        EditorZone["프롬프트·스킬 에디터 & 동기화 v1-v2 Diff 스튜디오 (F-03, F-14, F-37)"]
        DebugZone["Playground · 5살도 이해하는 시각 의사결정 디버거 · 컨텍스트 인스펙터 (F-38, F-40, F-47)"]
        LifeZone["판정·블라인드 투표 · GitHub 릴리스 · 모델별 튜토리얼 · 선언적 uiCards (F-13, F-41..F-46)"]
    end

    subgraph Gate["2. 로컬 API 보안 경계 (127.0.0.1, 1회용 #code 교환, Host/Origin/Sec-Fetch-Site, No CORS)"]
        API["internal/api (REST + WS)"]
    end

    subgraph GoCore["3. 단일 CGO-free Go 바이너리 (18개 internal 패키지)"]
        Workflow["diff · engine · trace · grade · review · analyse · publish · tutorial"]
        Runtime["runners (신뢰 코어) · capture (컨텍스트 원장 + 키 주입) · plugins (Install Guard + tree_sha256 + stdio)"]
        Infra["store (39 순수 Append-only SQLite/PG + Blobs) · egress (단일 관문) · backup (age) · sync (RLS) · secrets · osx"]
    end

    subgraph Isolated["4. 격리 실행 프로세스 & 실클라이언트 경계"]
        RunProc["Slot-k 격리 CLI/API 러너 (빈 env, 더미 키) & 로컬 Loopback Ollama"]
        PlugProc["외부 stdio 플러그인 (rlimit, sandbox-exec, state/data_class, Zero-Secret)"]
        LiveClient["실사용 로컬 Agent Client (F-44, slot-k와 완전 분리)"]
    end

    Shell <--> API <--> Workflow
    Workflow <--> Runtime
    Workflow --> Infra
    Runtime --> Infra
    Runtime --> RunProc
    Runtime <--> PlugProc
    Workflow -.->|"읽기전용 확인 / 옵트인 설치"| LiveClient
```

---

### 4.3 단계별 구현 로드맵 연계 (`03-plan.md` Phase 0–7 정합)

세부 패키지, 테스트 기준("Done when"), Spike A–F 검증 계획은 [`docs/specs/03-plan.md`](../specs/03-plan.md)에 정의되어 있습니다:

- **Phase 0**: Empirical Spikes A–E (`--bare` 번들 스킬, Capture Proxy OAuth/API키 및 더미 키 주입, 비동기화 Keychain argv 누출, CLI 멀티턴 `stream-json` 입력) + Go 모듈·`N-07` pre-commit 가드.
- **Phase 1**: Go 코어 엔진, 임포트 구조 검증(`F-37`), 고정 슬롯 격리, 하드닝 Capture Proxy 컨텍스트 원장(`F-47`), Claude Code/API 러너, 39테이블 순수 Append-only 저장소(`D-18`), 1회용 인증·엄격 CSP API/CLI.
- **Phase 2**: `D-11` React UI(Vite + CodeMirror 6 + typed reducers + Zod + pnpm), 동기화 v1↔v2 Diff(`F-14`), Playground(`F-38`), 시나리오 재생(`F-39`), 시각 의사결정 타임라인 & 분기점 디버거(`F-40`), 컨텍스트 인스펙터(`F-47`), 블라인드 투표, Export.
- **Phase 3**: 계층 가이드·격리 리뷰, stdio 플러그인 호스트 + 3계층 보안 가드(`F-49`), 커밋 고정 카탈로그 & 무원격 선언적 `uiCards[]`(`F-41`), Python 린터·토큰/호환성 린터 등 참조 플러그인.
- **Phase 4**: 로컬 Loopback Ollama 프로바이더(`F-48`), 다관점 Lens 분석·Claim·보안 스캔 제안, 문장 히스토리 검색, `redactor`(`D-12`), `F-34` 근거 규칙.
- **Phase 5**: Spike F(타깃 패키지 레이아웃 검증) + `VACUUM INTO`·`zstd`·`age` 증분 백업 및 Tar-Slip 방어 복원 테스트 + 크로스벤더 패키징·`shareable` 전용 GitHub 릴리스(`F-42`, `F-43`).
- **Phase 6**: `internal/egress` 경유 Postgres RLS 전수 검사 기반 클라우드 동기화 + S3(`F-27`).
- **Phase 7**: OpenAI/ChatGPT API(`F-48`), Codex, Antigravity 러너, `storage` 백업 플러그인, 실 Agent Client 읽기전용/옵트인 설치·스모크 테스트(`F-44`), 모델별 인터랙티브 튜토리얼(`F-45`, `F-46`), 얇은 Electron 쉘(`D-03`).
