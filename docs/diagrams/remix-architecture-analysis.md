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
        Proxy["WorkspaceProviderProxy<br/>(Pinned EventManager)"]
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
        Sessions["diffSessions Map<br/>(diff_1, diff_2, ...)"]
        Split["SplitView State<br/>(leftPath | rightContent)"]
        Deco["Plugin-Scoped Decorations<br/>(Markers / Highlights / Breakpoints)"]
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
    Source["Source Files<br/>(Editor / FileManager)"] --> Compiler["Compiler Plugins<br/>(Solidity / Vyper / etc.)"]
    Compiler -->|"compilationFinished"| ArtBus["CompilerArtefacts<br/>(Central Artifact Store)"]

    ArtBus -->|"AST + Metadata"| Analyzer["Static Analyzer<br/>(AstWalker + Rule Modules)"]
    Analyzer -->|"Warnings + Locations"| EdDeco["Editor Annotations<br/>& FileDecorator"]

    ArtBus -->|"ABI + Bytecode"| Runner["TxRunner & udapp<br/>(Multi-Env Execution)"]
    Runner -->|"Journal JSON"| Recorder["TransactionsPlugin<br/>(Save & Replay Scenario)"]
    Recorder -->|"runScenario()"| Runner

    ArtBus -->|"Compiled Tests"| Tester["remix-tests<br/>(IDE Plugin + CLI)"]
    Tester -->|"assertionEvents"| TestUI["Test Results & LearnEth Grader"]

    Runner -->|"Tx Hash / Trace"| TraceMgr["remix-debug<br/>(TraceManager + CallTree)"]
    ArtBus -->|"SourceMap"| TraceMgr
    TraceMgr -->|"OffsetToLineColumn + Cost"| StepUI["Step Debugger &<br/>Editor Line Highlight"]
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
    User["User / RemixAIAssistant UI"] -->|"prompt / threadId"| Mgr["DeepAgentManager<br/>(Lock / DeferredReinit / ModelManager)"]
    Mgr --> Agent["DeepAgentInferencer (LangGraph)"]

    subgraph MW["Agent Middleware Stack"]
        M1["RemixDeepAgentMiddleware<br/>(Context Envelope + Cache Breakpoint)"]
        M2["ContextLeakGuardMiddleware"]
        M3["RemixVisionMiddleware"]
        M4["DriftMonitorMiddleware<br/>(ToolLoop / Echo / InstructionDrift)"]
        M1 --> M2 --> M3 --> M4
    end

    Agent --> MW
    Agent --> Harness["HarnessProfiles<br/>(Model-specific Suffix & Tool Rules)"]
    Agent --> CP["IndexedDBCheckpointSaver<br/>(Thread Persistence)"]
    Agent --> Obs["Langfuse Callback<br/>(Trace & Cost Observability)"]

    MW --> ModelFac["ModelFactory<br/>(OpenRouter / Bedrock / Ollama / BYOK)"]

    Agent --> Gate["ToolApprovalGate<br/>(Human-in-the-Loop)"]
    Gate --> InternalMCP["RemixMCPServer<br/>(Security -> Validation -> FilePerm -> AuditLog)"]
    Gate --> ExtMCP["MCPServerManager<br/>(External MCP Servers)"]

    InternalMCP --> Handlers["17+ Tool Handlers<br/>(File / Compile / Debug / SkillLoader / UIAutomation)"]
    InternalMCP --> Providers["Resource Providers<br/>(Project / Compilation / Debug / Context)"]
    Handlers -->|"plugin.call()"| IDE["Remix Core Plugins<br/>(fileManager / editor / dgit / tests)"]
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

## 4. 신규 프로젝트 적용 블루프린트: Prompt & Skill Workbench IDE

사용자가 구상 중인 **Prompt/Skill 작성·실행·버전 History·Diff·영향도 분석·학습 툴**은 Remix의 아키텍처 패턴을 **도메인 엔진 계층만 치환·확장**하는 방식으로 매우 체계적으로 구축할 수 있습니다.

### 4.1 Remix ↔ Prompt/Skill IDE 모듈 1:1 매핑

| 계층 | Remix 모듈 | Prompt/Skill IDE 대응 모듈 | 핵심 설계 변경/확장 포인트 |
|---|---|---|---|
| **Kernel** | `RemixEngine` + `RemixAppManager` + `remix-api` | `WorkbenchEngine` + `PluginManager` + `@prompt-ide/api` | 경량 Typed RPC/Event Bus + Zod 런타임 스키마 검증(User Rules 준수) + `AbortSignal` 기반 실행 취소 |
| **Lifecycle** | `AppLifecycle` (XState v5) + `EventGuard` | `AppLifecycle` + `EventGuard` | 그대로 채택 (에디터, 워크스페이스, Git, LLM/Agent Provider, Eval Store 초기화 경합 방지) |
| **UI Shell** | `Layout`, `SidePanel`, `MainPanel`, `RightSidePanel`, `Terminal` | 동일 4-Zone Workbench Shell | `MainPanel`에 **Prompt Editor / Dual Diff / Matrix Comparison / Trace Inspector** 멀티뷰 탭 지원 |
| **Storage** | `FileManager` + `WorkspaceProviderProxy` | `WorkspaceService` + `StorageProxy` | 로컬(IndexedDB/Electron FS) ↔ 클라우드 투명 전환. `prompts/`, `skills/*/SKILL.md`, `datasets/`, `evals/`, `.runs/` 표준 디렉토리 규약 |
| **Versioning** | `DGitProvider` (`isomorphic-git`) | `VersionControlPlugin` (`isomorphic-git`) | 프롬프트/스킬 파일의 모든 변경을 Git 커밋(OID) 또는 자동 스냅샷 브랜치(`exp/*`)로 관리. **Git OID ↔ Run Artifact ID 양방향 링크** |
| **Diff View** | `Editor` (`diffSessions`, `openSplitView`, `acceptDiff`) | `PromptDiffPlugin` + `OutputDiffPlugin` | **Synchronized Dual Diff**: 상/좌측 Prompt·Skill Diff(v1 vs v2) ↔ 하/우측 LLM Output·Tool Trace·Metric Diff 동시 비교 |
| **Compiler** | `remix-solidity` + `CompilerArtefacts` | `PromptCompiler` + `PromptArtifactStore` | 템플릿 변수 해석(`{{var}}`), `SKILL.md` frontmatter/리소스 번들링, Prompt AST(섹션·규칙·예시 블록 파싱), 토큰 예산 계산 결과를 중앙 아티팩트로 발행 |
| **Static Analysis** | `remix-analyzer` + `remix-astwalker` | `PromptLinterPlugin` (AST Visitor 규칙 엔진) | 모호한 지시문, 상충 규칙, 프롬프트 인젝션 취약점, 미선언 변수, 토큰 과다, `SKILL.md` 스키마 오류를 에디터 인라인 마커로 표시 |
| **Execution** | `udapp` + `txRunner` + `TransactionsPlugin` (Recorder) | `ExecutionRunnerPlugin` + `ScenarioRecorder` | **Multi-Adapter 실행**: 직접 LLM API(OpenAI/Anthropic/Gemini/OpenRouter/Ollama) + **Agent Client**(Claude Code / Codex / Gemini CLI / MCP Host). 멀티턴 대화/툴 호출 시나리오 JSON 저장·재실행 |
| **Unit Testing** | `remix-tests` (IDE + CLI) | `EvalRunnerPlugin` (IDE + CLI) | 데이터셋 기반 배치 실행 + 결정론적 Assertion(JSON Schema, Regex, Tool Call 검증) + LLM-as-a-Judge 채점. CI/CD용 CLI 동시 지원 |
| **Debugger** | `remix-debug` (`TraceManager` + `StepManager`) | `TraceDebuggerPlugin` + `ImpactAnalyzerPlugin` | Agent 실행 트레이스(Prompt 주입 → Skill 로드 → Reasoning → Tool Call → Observation → Final Output) 스텝별 재생 + **Prompt 변경 구간과 결과 변화의 영향도(Impact) 역매핑** |
| **AI & MCP** | `remix-ai-core` (`DeepAgent`, `HarnessProfiles`, `DriftMonitor`, `RemixMCPServer`) | `PromptOptimizerAgent` + `HarnessProfileRegistry` + `DriftMonitor` | 모델/하네스별 실행 매트릭스(A/B/N 비교), 드리프트/루프 감지, 프롬프트 자동 개선 제안(`showCustomDiff` → Accept/Discard) |
| **Education** | `apps/learneth` + `remix-workshops` + `WalkthroughService` | `PromptAcademyPlugin` + `ReviewPlaybook` | Before/After 버전 Diff 기반 학습 코스("이 제약조건 한 줄이 왜 Tool Loop를 80% 줄였는가") 및 자동 평가 챌린지 |

---

### 4.2 Target Blueprint Diagram (Prompt & Skill Workbench IDE)

#### Diagram 7: 신규 Prompt & Skill IDE 목표 아키텍처

```mermaid
flowchart TB
    subgraph Shell["1. Workbench Shell & Views (React + Monaco)"]
        Explorer["Workspace & Skill Explorer<br/>(prompts/, skills/, datasets/, evals/)"]
        EditorZone["Center Workspace<br/>- Prompt/Skill Editor (AST Decorated)<br/>- Version Diff View (vA vs vB)<br/>- Split Output & Metric Diff View"]
        RightPane["Inspector & AI Coach<br/>- Run Parameters & Harness Matrix<br/>- Trace Step Debugger<br/>- Impact Attribution Report"]
        BottomPane["Eval Matrix / Run History / Streaming Console"]
    end

    subgraph Kernel["2. Typed Microkernel & Lifecycle"]
        Bus["PluginEngine (Typed RPC + Pub/Sub + AbortSignal)"]
        Life["AppLifecycle (XState v5) + EventGuard"]
        ACL["Permission & Secret Vault<br/>(API Keys / Tool Approval Gate)"]
    end

    subgraph Core["3. Versioned Artifact & Diff Core"]
        FS["WorkspaceService + StorageProxy<br/>(IndexedDB / Local FS / Cloud)"]
        VCS["GitVersionService (isomorphic-git)<br/>Commits / Branches / Tags / Blobs"]
        Compiler["Prompt/Skill Compiler & AST Parser<br/>(Frontmatter + Sections + Variables + Tokens)"]
        ArtStore["Run & Artifact Store (SQLite / IndexedDB)<br/>Immutable Link: Git OID <-> RunID <-> Trace <-> Scores"]
        DiffEngine["Diff & Impact Analysis Engine<br/>(Text/AST Diff + Output Semantic/Metric Diff)"]
    end

    subgraph Exec["4. Execution, Eval & Debug Engines"]
        Runner["Execution Runner & Scenario Recorder<br/>(Single / Batch / Multi-turn Replay)"]
        Adapters["Runtime Adapters<br/>- Direct LLM APIs (Anthropic/OpenAI/Gemini/Ollama)<br/>- Agent Clients (CLI / SDK / ACP)<br/>- MCP Tool Servers"]
        Eval["Eval & Regression Runner (IDE + CLI)<br/>(Deterministic + Schema + LLM-Judge)"]
        Linter["Static Prompt/Skill Analyzer<br/>(AST Visitor Rule Plugins)"]
        TraceDbg["Agent Trace Debugger<br/>(Step Timeline + Drift Detector + Rule Attribution)"]
    end

    subgraph Learn["5. Learning & Extension Ecosystem"]
        Academy["Prompt Academy Plugin (LearnEth Pattern)<br/>Git-based Curriculum + Auto-Grading"]
        ExtPlugins["3rd-Party Plugins (Iframe / MCP)<br/>Custom Evaluators / Custom Judges / Model Adapters"]
    end

    Shell <--> Bus
    Bus <--> Core
    Bus <--> Exec
    Bus <--> Learn
    FS --> VCS
    Compiler -->|"PromptAST + ResolvedBundle"| ArtStore
    VCS -->|"Commit OID (v1, v2)"| ArtStore
    Runner --> Adapters
    Runner -->|"RunSnapshot + Trace"| ArtStore
    Eval --> Runner
    Eval -->|"Score Matrix"| ArtStore
    ArtStore --> DiffEngine
    VCS --> DiffEngine
    DiffEngine --> EditorZone
    DiffEngine --> RightPane
    Compiler --> Linter
    Linter --> EditorZone
    ArtStore --> TraceDbg
    TraceDbg --> RightPane
```

---

### 4.3 핵심 기능별 상세 설계 전략 (Remix 패턴의 심화 적용)

#### 전략 1: Git OID와 불변 실행 스냅샷의 결합 (재현 가능한 History 관리)
Remix의 `DGitProvider`(코드 버전)와 `CompilerArtefacts`(빌드 산출물)를 하나로 엮어 **Content-Addressable Run Provenance** 모델을 구축합니다.

```typescript
// 모든 실행 결과는 "무엇을(Prompt/Skill Git OID + AST), 어떤 환경에서(Model + Harness + Tools), 어떤 입력으로" 실행했는지 불변 기록
export interface PromptRunSnapshot {
  readonly runId: string;                 // UUID
  readonly gitCommitOid: string;          // isomorphic-git commit SHA (dirty 시 자동 snapshot commit 생성)
  readonly parentRunId?: string;          // 직전 비교 기준(Baseline) Run ID
  readonly targetFiles: readonly {
    readonly path: string;                // e.g. "skills/code-review/SKILL.md"
    readonly blobOid: string;             // Git blob SHA
    readonly astSections: readonly PromptSectionNode[]; // 섹션별 라인/컬럼 범위
  }[];
  readonly runtime: {
    readonly adapter: 'llm-api' | 'agent-client' | 'mcp-agent';
    readonly provider: string;            // e.g. "anthropic", "google", "ollama", "claude-code"
    readonly modelId: string;
    readonly harnessProfileId: string;    // Remix harnessProfiles 패턴
    readonly parameters: Record<string, unknown>; // temperature, seed, reasoning_effort 등
    readonly mcpServers: readonly string[];
  };
  readonly input: {
    readonly variables: Record<string, unknown>;
    readonly scenarioId?: string;         // Remix Recorder 패턴 (멀티턴 입력 시나리오)
  };
  readonly trace: readonly ExecutionStep[]; // 스텝 디버거용 타임라인
  readonly output: {
    readonly finalText: string;
    readonly structuredOutput?: unknown;
    readonly toolCalls: readonly ToolCallRecord[];
    readonly driftFindings: readonly DriftFinding[]; // Remix DriftMonitor 패턴
  };
  readonly metrics: {
    readonly inputTokens: number;
    readonly outputTokens: number;
    readonly latencyMs: number;
    readonly estimatedCostUsd: number;
  };
  readonly evalResults?: readonly EvalCaseResult[];
  readonly createdAt: string;
}
```

> [!TIP]
> **Auto-Snapshot 커밋 전략**: 사용자가 프롬프트를 조금 수정하고 바로 Run을 눌렀을 때 매번 수동 커밋하게 하면 UX가 무너집니다. `isomorphic-git`의 숨김 ref(`refs/snapshots/<timestamp>`)나 자동 WIP 커밋을 백그라운드로 생성해 두면, **단 한 번의 실행도 원본 프롬프트 텍스트가 유실되지 않으며** 언제든 두 Run 간의 정확한 파일 Diff를 복원할 수 있습니다.

---

#### 전략 2: Synchronized Version Diff & Impact Analyzer (변경 영향도 분석)
사용자가 가장 강조한 **"버전별 diff로 어떤 변경을 수행했고, 그 변경이 결과에 어떤 영향을 주었는지 분석·학습"**하기 위한 3계층 Diff 파이프라인입니다.

```mermaid
flowchart LR
    subgraph Input["Selected Comparison: Version A (OID_1) vs Version B (OID_2)"]
        VA["Version A<br/>Prompt/Skill Blob + Run A"]
        VB["Version B<br/>Prompt/Skill Blob + Run B"]
    end

    subgraph LayerA["1. Structural Prompt/Skill Diff"]
        LineDiff["Line/Word Diff<br/>(Monaco DiffEditor)"]
        ASTDiff["Section/Rule AST Diff<br/>(Added/Removed/Modified Rules,<br/>Frontmatter, Tool Permissions, Examples)"]
    end

    subgraph LayerB["2. Execution & Output Diff"]
        OutDiff["Response Text / JSON Structural Diff"]
        TraceDiff["Agent Trace Diff<br/>(Tool Sequence, Turn Count, Drift Events)"]
        MetricDiff["Delta Metrics<br/>(Pass Rate, Latency, Tokens, Cost)"]
    end

    subgraph LayerC["3. Impact Attribution & Learning Summary"]
        DeltaMatrix["Case-by-Case Regression Matrix<br/>(Fixed / Regressed / Unchanged / Flaky)"]
        Attr["Causal Attribution Engine<br/>(AST Hunk <-> Failing/Fixed Eval Cases<br/>+ Optional Ablation / Counterfactual Runner)"]
        Note["Structured Diff Review Note<br/>(Saved to History for Team Learning)"]
    end

    VA --> LineDiff
    VB --> LineDiff
    VA --> ASTDiff
    VB --> ASTDiff
    VA --> OutDiff
    VB --> OutDiff
    VA --> TraceDiff
    VB --> TraceDiff
    VA --> MetricDiff
    VB --> MetricDiff

    ASTDiff --> Attr
    OutDiff --> DeltaMatrix
    TraceDiff --> DeltaMatrix
    MetricDiff --> DeltaMatrix
    DeltaMatrix --> Attr
    Attr --> Note
```

- **Impact Analysis의 3가지 현실적 기법**:
  1. **Metric & Regression Delta (결정론적)**: 동일 데이터셋/시나리오에서 v1 대비 v2의 `Pass → Fail (Regression)` 및 `Fail → Pass (Improvement)` 케이스, 툴 호출 횟수 변화, 토큰/지연시간 변화, Drift 발생률 변화를 즉시 수치화.
  2. **AST Section-level Diff & Ablation Runner (실험적 인과 검증)**: 프롬프트를 Markdown 헤더/XML 태그/YAML frontmatter 단위의 `PromptAST`로 파싱합니다. v1→v2 사이에 3개 섹션(예: `Role`, `Constraints`, `Few-shot`)이 동시에 바뀌었다면, **Ablation Runner**가 각 변경 Hunk를 하나씩만 적용한 중간 실험(`v1 + Hunk1`, `v1 + Hunk2`, `v1 + Hunk3`)을 자동 배치 실행해 **어떤 문구 변경이 실제 성능 향상/회귀의 주원인이었는지 정량적으로 증명**합니다.
  3. **Semantic Judge Attribution**: 변경된 Hunk 목록 + 회귀/개선된 출력 쌍을 별도 분석 LLM에 전달해 *"제약조건 3번 추가로 인해 JSON 파싱 실패 4건이 해결되었으나, 출력 토큰이 22% 증가함"* 형태의 리뷰 리포트를 생성하고 버전에 태깅합니다.

---

#### 전략 3: Agent Client & LLM API 통합 어댑터 (Remix `ModelFactory` + `MCPServerManager` 응용)
Remix가 `OpenRouter` / `Bedrock` / `Ollama` / `MCP`를 추상화했듯, 실행 엔진은 단일 인터페이스 `ExecutionAdapter` 뒤에 다음을 수용합니다:
- **Direct LLM API Adapter**: OpenAI / Anthropic / Google Gemini / OpenRouter / Ollama (파라미터 제어, 시드 고정, 토큰/로그프로브 수집).
- **Agent Client Adapter**: 로컬 CLI/SDK 에이전트(예: Claude Code, Gemini CLI, Codex, LangGraph Agent)를 샌드박스 워크스페이스에서 실행하고, 표준화된 `ExecutionStep` 이벤트 스트림(Thought, Skill Loaded, Tool Call, File Diff, Exit Status)을 수집.
- **Mock/Replay Adapter**: Remix의 `TransactionsPlugin`처럼 녹화된 툴 응답을 재생해, 외부 API 부작용 없이 프롬프트 변경의 영향만 격리 테스트(Remix `remix-ai-plugin`의 `simulate-only` 철학 적용).

---

#### 전략 4: Step-by-Step Agent/Prompt Debugger (Remix `remix-debug` 패턴)
- Remix 디버거가 EVM Opcode 트레이스의 각 스텝을 Solidity 소스의 정확한 `(line, col)`에 역매핑하듯, Prompt/Skill 디버거는:
  - 에이전트 실행의 각 스텝(`Turn 1: System+Skill 조립` → `Turn 2: Tool Call` → `Turn 3: Drift 감지` → `Turn 4: Final Answer`)을 타임라인 슬라이더로 탐색.
  - 각 스텝에서 **실제 LLM에 전송된 정확한 컨텍스트 윈도우(Resolved Prompt + Injected Skills + History)**와 **토큰 점유율**을 인스펙트.
  - 특정 스텝에서 발생한 실패/드리프트가 프롬프트 또는 `SKILL.md`의 어느 섹션/라인과 관련되는지 에디터 하이라이트로 연동.

---

#### 전략 5: 학습 및 체계적 검토 워크플로우 (`LearnEth` + `Walkthrough` 패턴)
- **Diff Review & Playbook 모드**: 사용자가 과거 버전 히스토리(`v1 → v2 → v3`)를 타임라인으로 넘기며 각 커밋의 **Prompt Diff + Output Diff + Impact Note(배운 점)**를 슬라이드/케이스스터디 형태로 복기.
- **Interactive Prompt/Skill Workshops (`LearnPrompt`)**: Remix의 `remix-workshops` 형식(`config.yml` + `step/starter.prompt.md` + `step/eval.yaml` + `step/answer.prompt.md`)을 그대로 채택하여, 학습자가 프롬프트를 고치고 `Run Eval`로 자동 채점받으며 프롬프트/스킬 엔지니어링을 체득.

---

### 4.4 Remix에서 채택할 패턴 vs 현대화(개선)할 항목

Remix는 10년 가까이 진화한 프로젝트이므로, **검증된 아키텍처 패턴은 적극 채택**하되 **레거시 부채는 의도적으로 제거**해야 합니다.

| 구분 | 채택할 Remix 검증 패턴 | 신규 프로젝트에서 현대화/개선할 항목 |
|---|---|---|
| **플러그인 통신** | Profile 기반 선언적 RPC + Pub/Sub + Queue Timeout 차등 + `sensitiveCalls` 권한 모델 | Remix 일부 파일의 JS/`any` 잔재 제거 → **Strict TypeScript + Zod 런타임 스키마 검증 + `Result<T, E>` 패턴 + `AbortSignal` 취소 전파** |
| **부팅/상태관리** | XState v5 `AppLifecycle` + `EventGuard` (`all`/`any`/`sequence`) | `Registry` 싱글톤과 React Context 혼재 제거 → DI 컨테이너 또는 Typed Store(Zustand) + XState 일원화 |
| **스토리지/Git** | `WorkspaceProviderProxy` (Pinned Event) + `isomorphic-git` 브라우저/데스크톱 이중 지원 | `window.remixFileSystemCallback` 전역 오염 제거 → 명시적 VFS 인터페이스 주입; 대용량 Run Trace는 IndexedDB/SQLite(OPFS/Better-SQLite3)로 분리 |
| **에디터/Diff** | Monaco 기반 다중 `diffSessions`, `diffSource`(Accept/Discard), `SplitView`, 플러그인별 데코레이션 | `editor.js`(1,100줄 JS 파일)의 단일 비대 클래스 대신 `EditorService`, `DiffSessionManager`, `DecorationManager`로 SRP 분리 |
| **AI/Agent 실행** | `HarnessProfiles`, `DriftMonitorMiddleware`, `ToolApprovalGate`, `RemixMCPServer` 미들웨어 체인 | `DeepAgentInferencer`(1,500줄)를 `AgentOrchestrator`, `MiddlewarePipeline`, `CheckpointStore`, `TraceCollector`로 분해 |
| **빌드/모노레포** | 앱/코어/UI 패키지 엄격 분리, IDE + CLI 듀얼 모드 테스트 러너 | Webpack 5 + Yarn v1 + Nx 15 대신 **Turborepo/Nx(최신) + pnpm + Vite + Vitest + Playwright**로 빌드/테스트 속도 극대화 |

---

### 4.5 권장 모노레포 디렉토리 구조 (신규 프로젝트 초안)

```text
prompt-workbench/
├── apps/
│   ├── web-ide/                    # 메인 웹 워크벤치 (Remix apps/remix-ide 대응)
│   ├── desktop/                    # Electron 래퍼 (로컬 FS + 로컬 CLI Agent 실행 지원)
│   ├── cli/                        # CI/CD용 Eval/Diff/Lint 헤드리스 CLI (remix-tests CLI 대응)
│   └── prompt-academy/             # 독립 Iframe 학습 플러그인 (apps/learneth 대응)
└── packages/
    ├── plugin-kernel/              # Typed Engine, PluginManager, PermissionGuard, EventGuard (XState v5)
    ├── plugin-api/                 # Zod 스키마 기반 모든 플러그인 RPC/Event 계약 (remix-api 대응)
    ├── workspace-vfs/              # WorkspaceProviderProxy, IndexedDB/OPFS/LocalFS/Cloud 어댑터
    ├── vcs-git/                    # isomorphic-git 래퍼 + Auto-Snapshot + Blob/Commit Diff
    ├── prompt-compiler/            # Prompt/SKILL.md 파서, AST, 템플릿 변수/토큰 계산, ArtifactStore
    ├── prompt-analyzer/            # AST Visitor 기반 정적 린터 & 보안/규칙 검증기 (remix-analyzer 대응)
    ├── execution-engine/           # ModelFactory, HarnessProfiles, LLM/AgentClient/MCP 어댑터, ScenarioRecorder
    ├── eval-runner/                # Dataset 배치 실행기, Assertions, LLM-Judge, Regression Matrix
    ├── trace-debugger/             # Execution Trace 캐시, StepManager, DriftMonitor, Rule Attribution
    ├── impact-analyzer/            # Prompt AST Diff <-> Output/Metric Diff 매핑 & Ablation Runner
    └── ui-kit/                     # Monaco Editor/Diff, Split View, Trace Timeline, Eval Matrix React 컴포넌트
```

---

### 4.6 단계별 구현 로드맵 (MVP → Full Workbench)

1. **Phase 1 — Kernel + Versioned Prompt Playground (기반 구축)**
   - `plugin-kernel` (Typed RPC/Event + `AppLifecycle`/`EventGuard`), `workspace-vfs` (`StorageProxy`), `vcs-git` (`isomorphic-git` 자동 스냅샷), Monaco Editor + `DiffSessionManager`.
   - 단일 Prompt / `SKILL.md` 작성 → LLM API 실행 → Git OID와 연결된 `RunSnapshot` 저장 → 두 버전의 Prompt Diff + Output Split View 비교.
2. **Phase 2 — Multi-Adapter Execution, Eval Runner & Regression Diff (테스트·영향도 분석)**
   - `execution-engine`에 Agent Client(CLI/SDK) 및 MCP 서버 어댑터 + `ScenarioRecorder` 추가.
   - `eval-runner` (데이터셋 배치 실행, 결정론적 + LLM-Judge 채점) 및 `impact-analyzer` (Case별 Pass/Fail 회귀 매트릭스 + Prompt AST Section Diff + Ablation 실험).
3. **Phase 3 — Trace Debugger, Static Analyzer & AI Coach (디버깅·자동 최적화)**
   - `trace-debugger` (에이전트 스텝 타임라인 + `DriftMonitorMiddleware` + 프롬프트 라인 하이라이트 역매핑).
   - `prompt-analyzer` (정적 규칙 린터) + AI 프롬프트 개선 제안(`showCustomDiff` → Accept/Discard).
4. **Phase 4 — Plugin Marketplace & Prompt Academy (확장·학습 생태계)**
   - 외부 Iframe/MCP 플러그인 레지스트리(커스텀 평가기, 커스텀 모델 어댑터).
   - `prompt-academy` + Git 기반 커리큘럼(버전별 Diff 사례 학습 및 자동 채점 챌린지).
