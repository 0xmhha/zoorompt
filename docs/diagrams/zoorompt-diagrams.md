# zoorompt 아키텍처 및 상세 설계 다이어그램 문서 (v2 — 6단계 IDE 라이프사이클 `a`~`f` 반영)

> **기준 스펙**: `zoorompt/docs/specs/` ([00-decisions.md](../specs/00-decisions.md), [01-requirements.md](../specs/01-requirements.md), [02-design.md](../specs/02-design.md), [03-plan.md](../specs/03-plan.md), [04-plugin-api.md](../specs/04-plugin-api.md))
> **적용 범위**: 확정 결정 `D-01`–`D-18` (Spikes A–E 실측 완료) · 기능 `F-01`–`F-49` · 비기능/보안 `N-01`–`N-12` · Go 18개 내부 패키지 · 39개 순수 Append-only 테이블
> **비교 및 상세 문서**: 아키텍처 심층 해설은 [zoorompt-architecture.md](zoorompt-architecture.md), 동일 체계의 Remix 다이어그램은 [remix-diagrams.md](remix-diagrams.md), 6축(`a`~`f`) 상세 대조표는 [remix-vs-zoorompt-comparison.md](remix-vs-zoorompt-comparison.md)를 참고하세요.
> **Use Case 작성 규칙**: 모든 유스케이스는 **케이스별 개별 다이어그램(`UC-01`~`UC-09`)**으로 분리하여 액터·포함(`include`)·확장(`extend`) 관계를 명확히 표현합니다.

---

## 목차

1. [아키텍처 다이어그램 (Level 1 → Level 2 → Level 3)](#1-아키텍처-다이어그램-level-1--level-2--level-3)
2. [모듈 상세 다이어그램 (Module A~G & 39개 Append-only 테이블 ERD)](#2-모듈-상세-다이어그램-module-ag--39개-append-only-테이블-erd)
3. [상태 다이어그램 (State Diagrams)](#3-상태-다이어그램-state-diagrams)
4. [유스케이스 다이어그램 (케이스별 개별 다이어그램 UC-01 ~ UC-09)](#4-유스케이스-다이어그램-케이스별-개별-다이어그램-uc-01--uc-09)
5. [시퀀스 다이어그램 (Sequence Diagrams)](#5-시퀀스-다이어그램-sequence-diagrams)

---

## 1. 아키텍처 다이어그램 (Level 1 → Level 2 → Level 3)

### Level 1: System Context (시스템 컨텍스트 및 외부 생태계)

작성(`a`) → 실행(`b`) → 디버깅(`c`) → 플러그인(`d`) → GitHub 배포·실 Agent Client 설치(`e`) → 교육 튜토리얼(`f`) 전 주기를 포괄하는 최상위 컨텍스트입니다.

```mermaid
flowchart TB
    Author["작성자 - Author (작성·컴파일·실험·디버깅·GitHub 배포)"]
    PluginDev["플러그인 개발자 - Plugin Author (확장 플러그인·워크샵 팩 제작)"]
    Learner["학습자 / 팀원 - Learner (인터랙티브 튜토리얼 학습)"]
    Reader["열람자 - Reader (향후 클라우드 공유 실험 조회)"]

    System["zoorompt (단일 CGO-free Go 코어 + API 전용 React 워크벤치)"]

    subgraph LocalEnv["로컬 머신 자원 (macOS 우선, D-08)"]
        IsoCLIs["격리 테스트용 CLI (slot-k: Claude Code / 추후 Codex, Antigravity)"]
        LiveClient["실사용 로컬 Agent Client (설치·스모크 테스트용, slot-k와 완전 분리 - F-44)"]
        LocalLLM["로컬 Loopback 모델 (Ollama / OpenAI 호환, 127.0.0.0/8 · ::1 - D-10d, F-48)"]
        Keychain["macOS 비동기화 로컬 로그인 Keychain (N-08, D-10b)"]
        LocalFS["로컬 데이터 폴더 (SQLite 39 Append-only 테이블 + Blobs, 0700)"]
    end

    subgraph ExternalNet["외부 네트워크 서비스 (internal/egress 단일 관문 통제)"]
        LLMAPI["외부 모델 API (Claude API / 추후 OpenAI·ChatGPT API, F-48)"]
        GitHub["GitHub (릴리스 PR/Tag/Release 배포 F-43, 플러그인·워크샵·가이드 원본)"]
        BackupCloud["암호화 백업 타깃 (iCloud Drive / Google Drive / storage 플러그인 - 로컬 age 암호화)"]
        CloudDB["클라우드 동기화 (Supabase Postgres RLS + S3 - D-07)"]
    end

    Author -->|"HTTP + WS (127.0.0.1, Token)"| System
    PluginDev -->|"로컬 폴더 / 40-hex 커밋 고정 Git 설치"| System
    Learner -->|"튜토리얼 워크스페이스 실습"| System
    Reader -.->|"향후 공유 뷰 조회"| CloudDB

    System -->|"slot-k 격리 자식 프로세스"| IsoCLIs
    System -->|"릴리스 설치 및 스모크 테스트 (F-44)"| LiveClient
    System -->|"Loopback 전용 호출 (D-10d)"| LocalLLM
    System -->|"비밀키·GitHub 토큰 조회"| Keychain
    System -->|"Append-only 영속화"| LocalFS

    IsoCLIs -->|"Capture Proxy 경유"| LLMAPI
    System -->|"egress.Send (Data Class + Audit)"| LLMAPI
    System -->|"릴리스 배포 (local-only 차단) / 워크샵·플러그인 가져오기"| GitHub
    System -->|"age + zstd 암호화 아카이브"| BackupCloud
    System -->|"local-only 제외, RLS 검사 후 동기화"| CloudDB
```

---

### Level 2: Container & Process Architecture (프로세스 격리 및 보안 경계)

`slot-k` 격리 실험 환경과 실제 사용자의 로컬 Agent Client(`F-44`)가 프로세스·홈 디렉토리 레벨에서 완전히 분리되는 구조입니다.

```mermaid
flowchart TB
    subgraph UIContainer["UI 컨테이너 (브라우저 또는 추후 Electron 쉘 - D-03, D-11)"]
        ReactUI["React Workbench UI (CodeMirror 6, 동기화 Diff, 시각 의사결정 디버거, 컨텍스트 인스펙터, 선언적 uiCards F-41)"]
        SandboxIframe["Opaque iframe sandbox (HTML/SVG 산출물 격리 미리보기, allow-same-origin 금지, N-10)"]
    end

    subgraph SecurityBoundary["로컬 API 보안 경계 (N-03, N-10, D-18)"]
        HTTPWS["127.0.0.1:랜덤포트 REST+WS (1회용 #code 교환, Host/Origin/Sec-Fetch-Site, No CORS, 엄격 CSP default-src 'self')"]
    end

    subgraph GoBinary["zoorompt 단일 CGO-free Go 바이너리 (N-06, 18개 internal 패키지)"]
        CoreAPI["API & 보안 UI 번들 서빙 (internal/api)"]
        DiffMod["임포트 검증 & 동기화 Diff 코어 (internal/diff: F-01, F-02, F-14, F-37 Ph1)"]
        Orchestrator["실험·플레이그라운드·시각 디버깅·분석 코어 (engine, trace, grade, review, analyse)"]
        PubTut["배포 & 교육 코어 (publish [D-14], tutorial [D-15])"]
        CoreRunners["신뢰 코어 러너 (internal/runners - F-32, F-48)"]
        CaptureProxy["하드닝 Capture Proxy (127.0.0.1, 턴별 컨텍스트 원장 F-47, 아웃바운드 키 주입 D-18)"]
        PluginMgr["플러그인 호스트 + Install Guard (정적 스캔, 스폰 전 tree_sha256 검증 F-49, Data Class 재시작)"]
        EgressGate["단일 네트워크 관문 (internal/egress - Send / Authorize / Loopback Dial Hook / Redactor / Audit)"]
        StorageLayer["영속성·백업·동기화 (store, backup, sync, secrets, osx)"]
    end

    subgraph ChildRunners["격리 실행 자식 프로세스 (experiment / exploratory / tutorial)"]
        SlotK["Slot-k 환경 (빈 env, 더미 키 D-18, 고정 slot-k/home·work, --no-session-persistence)"]
    end

    subgraph RealClient["실사용 Agent Client 환경 (F-44, slot-k와 완전 격리)"]
        LiveAgent["로컬 실제 Claude Code / Codex / Antigravity (릴리스 설치 & 스모크 테스트)"]
    end

    subgraph ChildPlugins["격리 플러그인 자식 프로세스 (플러그인당 1개, Data Class 바인딩)"]
        PluginProc["외부 플러그인 (언어 무관, Content-Length stdio, rlimit, sandbox-exec, state/data_class)"]
    end

    subgraph Persistence["로컬 저장소 (~/Library/Application Support/zoorompt, 0700)"]
        SQLite["zoorompt.db (순수 Append-only 39테이블, D-18, modernc.org/sqlite)"]
        Blobs["blobs/xx/sha256 (원자적 저장)"]
    end

    ReactUI --> SandboxIframe
    ReactUI <-->|"인증 쿠키/Bearer + WS 2초 인증"| HTTPWS
    HTTPWS <--> CoreAPI
    CoreAPI <--> DiffMod
    CoreAPI <--> Orchestrator
    CoreAPI <--> PubTut
    CoreAPI <--> PluginMgr

    Orchestrator --> CoreRunners
    PubTut -->|"튜토리얼 채점 실행"| CoreRunners
    PubTut -->|"GitHub 릴리스 배포"| EgressGate
    PubTut -->|"설치 및 스모크 체크"| LiveAgent

    CoreRunners -->|"egress.Authorize"| EgressGate
    CoreRunners --> SlotK
    SlotK -->|"ANTHROPIC_BASE_URL (Run별 비밀 경로)"| CaptureProxy
    CaptureProxy -->|"실제 키 Keychain 주입 후 검증 호스트 전달"| EgressGate
    CaptureProxy -->|"run_context_turn + system/tools Blob"| StorageLayer
    PluginMgr <-->|"JSON-RPC 2.0 stdio"| PluginProc
    PluginMgr -->|"host/requestLlmCall"| EgressGate
    EgressGate -->|"redacted 필요 시 로컬 redactor 실행"| PluginMgr

    Orchestrator --> StorageLayer
    PubTut --> StorageLayer
    StorageLayer --> SQLite
    StorageLayer --> Blobs
    StorageLayer -->|"Drive API / RLS 검사 포함 클라우드 동기화"| EgressGate
```

---

### Level 3: Component / Internal Package Architecture (Go 18개 내부 패키지 맵)

> **표기 참고 (inferred)**: `03-plan.md` §1은 내부 패키지 목록만 정의하며, 아래 다이어그램의 **패키지 간 의존성 화살표는 아키텍처 추론(inferred, 스펙 미정의)**입니다. `internal/publish`와 `internal/tutorial`은 각각 `D-14`, `D-15`로 확정된 패키지이며, 토큰 예산·크로스하네스 호환성 검사는 Phase 3 `linter` 플러그인으로 제공합니다.

```mermaid
flowchart TB
    Entry["cmd/zoorompt (진입점: CLI + 서버 기동 + 웹 번들)"]

    subgraph L1["1. Interface Layer"]
        api["internal/api (REST, WS, 1회용 인증·CSP·샌드박스 아티팩트 N-10, 블라인드 마스킹 F-13)"]
    end

    subgraph L2["2. Authoring, Workflow & Lifecycle Layer"]
        diff["internal/diff (매니페스트 SHA-256, 임포트 구조 검증 F-37 Ph1, 3-Pass Change Unit, 동기화 Diff F-14)"]
        engine["internal/engine (정식 A/B 실험 & Playground[D-13], 슬롯 풀, 시나리오 재생 F-09, F-38, F-39)"]
        review["internal/review (계층 가이드 조합, 격리 무도구 리뷰, 인용 검증, 프로젝트별 캐시 F-16..F-19)"]
        analyse["internal/analyse (버전별 렌즈, 분석 실행, Claim 검증, 보안 스캔 후보 제안 F-20..F-24)"]
        publish["internal/publish (D-14: 패키징, shareable 전용 GitHub 릴리스, 읽기전용/옵트인 실클라이언트 검사 F-42..F-44)"]
        tutorial["internal/tutorial (D-15: 모델별 선언적 Git 워크샵, 격리 학습 채점, 플레이북 내보내기 F-45, F-46)"]
    end

    subgraph L3["3. Execution, Context, Debugging & Extension Layer"]
        runners["internal/runners (Core Runner: ClaudeCode, ClaudeAPI, Ollama Ph4, OpenAI/Codex/Agy Ph7, F-48)"]
        capture["internal/capture (127.0.0.1 하드닝 프록시: 턴별 컨텍스트 원장 F-47 + 아웃바운드 키 주입 D-18)"]
        trace["internal/trace (6종 trace_step 시각 타임라인, 9종 behaviour_event, cleaned_trace, 분기점 디버거 F-12, F-40)"]
        grade["internal/grade (file/regex/behaviour/반인젝션 llm/plugin 채점, 9-4 규칙, Fisher 검정)"]
        plugins["internal/plugins (stdio JSON-RPC, Install Guard & tree_sha256 F-49, 무원격 uiCards[], Data Class 재시작, redactor)"]
    end

    subgraph L4["4. Persistence, Security & OS Layer"]
        store["internal/store (순수 Append-only SQLite/Postgres 39테이블 D-18 + Content-Addressed Blobs)"]
        egress["internal/egress (단일 네트워크 관문: Send/Authorize + Loopback 훅 + Redactor + Audit)"]
        backup["internal/backup (VACUUM INTO + tar/zstd + age 암호화 + Tar-Slip 방어 복원 검증)"]
        sync["internal/sync (egress 경유 Postgres RLS 검사 + S3 Content-Hash 동기화)"]
        secrets["internal/secrets (비동기화 로컬 Keychain 래퍼)"]
        osx["internal/osx (OS 인터페이스: darwin 구현 - Keychain, 원격마운트 감지, 경로 격리, sandbox-exec)"]
    end

    Entry --> api
    Entry --> engine
    Entry --> store

    api --> diff
    api --> engine
    api --> review
    api --> analyse
    api --> publish
    api --> tutorial
    api --> plugins
    api --> backup
    api --> sync
    api --> store

    engine --> runners
    engine --> trace
    engine --> grade
    engine --> egress
    engine --> store
    engine --> plugins

    tutorial --> diff
    tutorial --> engine
    tutorial --> grade
    tutorial --> plugins
    tutorial --> store

    publish --> diff
    publish --> egress
    publish --> secrets
    publish --> store
    publish --> osx

    runners --> capture
    runners --> egress
    runners --> osx
    capture --> egress
    capture --> secrets
    capture --> store
    grade --> plugins
    grade --> egress
    review --> runners
    review --> plugins
    review --> egress
    review --> store
    analyse --> plugins
    analyse --> egress
    analyse --> store
    diff --> store

    plugins --> egress
    plugins --> store
    plugins --> osx
    backup --> store
    backup --> secrets
    backup --> egress
    backup --> plugins
    backup --> osx
    sync --> store
    sync --> secrets
    sync --> egress
    egress --> plugins
    egress --> store
    egress --> secrets
    secrets --> osx
```

---

## 2. 모듈 상세 다이어그램 (Module A~G & 39개 Append-only 테이블 ERD)

### Module Level A: 임포트 구조 검증 · Phase 3 린터 · 3-Pass Change Unit 모듈 (`diff` + `linter`, 축 `a`)

```mermaid
flowchart LR
    Input["프롬프트 파일 또는 스킬/플러그인 폴더"] --> Filter["제외 필터 (.git/, .DS_Store, private/ 차단 및 리포트)"]
    Filter --> Hash["Manifest SHA-256 (바이트 원형 보존, F-01)"]
    Hash --> ImportCheck["Phase 1 임포트 구조 검증 (internal/diff, F-37: SKILL.md frontmatter, 누락 리소스 참조, private/ 리포트)"]
    ImportCheck -->|"Phase 3 확장"| LintCheck["Phase 3 내장/샘플 Linter 플러그인 (토큰 예산 추정, 크로스하네스 호환성 - F-29/F-30/F-37)"]
    LintCheck -->|"LSP Diagnostic"| EditorUI["에디터 인라인 진단"]

    VersionA["버전 A"] --> Pass1
    VersionB["버전 B"] --> Pass1
    subgraph ThreePass["3-Pass Change Unit 파서 (F-02)"]
        Pass1["Pass 1: Markdown Block 정렬 (reorder / format)"]
        Pass2["Pass 2: 한/영 문장 분리 및 sentence 해싱"]
        Pass3["Pass 3: Word Diff (<=3단어 word / 초과 sentence modify)"]
        Pass1 --> Pass2 --> Pass3
    end
    Pass3 --> Units["change_unit & sentence 역색인 (F-24)"]
```

---

### Module Level B: 실행 · 시나리오 재생 · 분기점 디버깅 · 판정 모듈 (`engine` + `runners` + `capture` + `trace` + `grade`, 축 `b`, `c`)

```mermaid
flowchart TB
    Mode{"실행 모드?"}
    Mode -->|"Playground 빠른 시도 (F-38, D-13)"| ExpRun["run_kind = exploratory (Criteria 불필요, Verdict 제외)"]
    Mode -->|"정식 A/B 실험 (F-09)"| FormalRun["run_kind = experiment (Criteria 불변 고정, Fingerprint 계산, (i+r)%2 교차)"]
    Mode -->|"멀티턴 시나리오 재생 (F-39)"| ScenRun["scenario JSON (Mock 도구는 ClaudeAPI/controlled 전용 + Fingerprint mock 플래그; CLI 멀티턴은 Spike E)"]

    ExpRun --> SlotPool
    FormalRun --> SlotPool
    ScenRun --> SlotPool

    SlotPool["고정 Slot-k 풀 (slot-k/home & slot-k/work 초기화)"] --> Auth["egress.Authorize + audit"]
    Auth --> Runner["Runner 실행 (빈 env, 더미 키 D-18, --no-session-persistence)"]
    Runner -->|"Run별 비밀 경로"| Cap["하드닝 Capture Proxy (헤더 미저장, 실제 키 아웃바운드 주입, egress 경유 -> run_context_turn F-47)"]
    Runner --> Collect["수집 및 격리 검증 (system/init Allow-list, answered_models, private/ 미열람 삭제)"]

    Collect -->|"격리/환경 위반"| EnvFail["status = env_failed (분모 제외)"]
    Collect -->|"정상"| Norm["6종 trace_step (시각 의사결정 타임라인) + 9종 behaviour_event + cleaned_trace 생성"]

    Norm --> DivDbg["시각 의사결정 흐름 & 분기점 디버거 (F-40: 5살도 이해하는 노드 플로우 + A/B 최초 분기 <-> Change Unit 연동)"]
    Norm --> Graders["Grader 실행 (file / regex / behaviour / 논스-격리 무도구 llm-judge N-11 / plugin)"]
    Graders -->|"experiment만"| Verdict["9-4 규칙 + 양측 Fisher 정확검정 p-value"]
```

---

### Module Level C: Egress & Data-Class 라우팅 모듈 (`internal/egress`, `D-10a`~`D-10f`, `D-12`)

```mermaid
flowchart TB
    Call["외부 전송 / 프로세스 스폰 요청 (egress.Send 또는 egress.Authorize)"] --> Derive["호스트 주도 컨텍스트 결정 (유효 class = max(projects, version_floor), Purpose 강제)"]
    Derive --> ClassBranch{"유효 Data Class?"}

    ClassBranch -->|"shareable"| AllowDirect["허용 (비용/권한 확인 + audit 기록)"]

    ClassBranch -->|"local-only"| LocalDest{"목적지 / 용도?"}
    LocalDest -->|"run (작성자 시작)"| AllowRun["허용 (비용·프로바이더 확인)"]
    LocalDest -->|"judge (동일 provider+auth_mode 또는 Loopback)"| AllowJudge["허용 (cleanedTrace만; 타 auth_mode는 사전 승인)"]
    LocalDest -->|"review (작성자 시작, 이벤트 불가)"| AllowReview["허용 (prompt + guideSet만)"]
    LocalDest -->|"analyse / suggestion"| LoopbackCheck["Loopback Dial Hook (127.0.0.0/8, ::1, 리다이렉트 거부 - D-10d)"]
    LocalDest -->|"backup (age 암호화 아카이브)"| BackupRule["허용 (비동기화 로그인 키체인 + 복구코드 + 원격타깃 동의 - D-10b)"]
    LocalDest -->|"cloud / github / 외부 analyse / 네트워크 플러그인"| DenyLocal["거부 (DENY + audit 기록)"]

    ClassBranch -->|"redacted (D-12)"| RedactDest{"local-only 허용 목적지인가?"}
    RedactDest -->|"예 (run, 동일 judge, 작성자 review, loopback analyse, age backup, 비동기 로컬 export)"| AllowUnredacted["비-redacted 원본 전송 (실험 측정 무결성 유지)"]
    RedactDest -->|"아니오 (cloud, 외부 analyse, 타 프로바이더 judge, 네트워크/동기화 플러그인, 공유 export)"| RedactorCheck{"redactor 플러그인 성공?"}
    RedactDest -->|"github 릴리스 (D-14)"| DenyRedactGH["거부: github 릴리스는 shareable 전용 (redaction 시 해시 변경 -> 근거 무효화)"]
    RedactorCheck -->|"성공"| SendRedacted["redactor 출력만 전송 (새 해시 + audit)"]
    RedactorCheck -->|"미설치 / 오류 / 타임아웃 / 미지원 타입"| FailClosed["Fail-Closed 거부 (-32007 + audit)"]
```

---

### Module Level D: 플러그인 호스트 · 3계층 보안 가드 · 카탈로그 · 선언적 UI 모듈 (`internal/plugins`, 축 `d`, `F-49`)

```mermaid
flowchart LR
    Catalog["커밋 고정 플러그인 카탈로그 (F-41, 40-hex SHA)"] --> Guard["Install Guard (D-10e 불변식, 경로/심링크/sh -c 차단, 정적 위험 스캔 -> Risk Report & plugin_review F-49)"]
    Guard --> ProcMgr["프로세스 관리자 (스폰 전 tree_sha256 검증 -32008, Trust Tier, rlimit, Data Class 재시작, 크래시 격리)"]
    ProcMgr --> Framing["JSON-RPC 2.0 Content-Length 프레이머 (stdout 전용, 손상 시 즉시 종료)"]

    Framing <--> Dispatch["디스패처 (실행 중 run 차단, cleanedTraceBlob 전용 run.completed, redacted 선행, 차등 타임아웃)"]
    Framing <--> RevRPC["역방향 프록시 (Blob 범위 제한 -32003, 호스트 파생 requestLlmCall -32006, 속도제한 -32009)"]

    subgraph ExtPoints["외부 stdio Extension Points (F-30 + D-12 + 예약 tutorialPack)"]
        E1["linter (2s) & formatter (5s, 보안 스캔 Candidate Fix F-33)"]
        E2["reviewer (180s) & guidePack (5s) & snippet (5s)"]
        E3["grader (60s) & lens (180s, cleanedTraceBlob 전용)"]
        E4["redactor (Phase 4, 5s, Fail-Closed) & storage (120s, 평문 local-only 금지, age+D-10b 동의)"]
        E5["tutorialPack (이름만 예약, Phase 7 미구현, D-15)"]
    end

    Dispatch --> ExtPoints
    ExtPoints -->|"선택적 uiCards[] JSON (F-41: 스크립트·원격 이미지 전면 차단 + CSP default-src 'self')"| HostUI["호스트 UI 선언적 렌더러 (metric-table / callout / key-value / markdown-sanitized)"]
```

---

### Module Level E: 크로스벤더 패키징 · GitHub 릴리스 · 실 Agent Client 검증/옵트인 설치 (`internal/publish`, 축 `e`, `D-14`)

```mermaid
flowchart LR
    Verified["채택된 shareable prompt_version (9-4 판정 통과)"] --> Packager["크로스벤더 패키저 (F-42)"]

    subgraph Targets["타깃별 표준 번들 생성"]
        T1["Claude Code (.claude-plugin/plugin.json, marketplace.json, skills/, agents/, commands/, hooks/)"]
        T2["Codex (.agents/skills/name/SKILL.md + resources/)"]
        T3["Antigravity (.antigravity-plugin/plugin.json, SKILL.md) [unverified]"]
    end

    Packager --> Targets
    Targets --> Validate["타깃 CLI 포맷 검증 (claude plugin validate 등)"]
    Validate --> Prov["shareable 전용 근거 증명서 (비공개 실험은 익명 건수만 표기)"]
    Prov --> EgressGH["egress.Send(github:owner/repo) (shareable 전용 D-14, max(version, cited) 검사, Keychain 토큰)"]
    EgressGH -->|"작성자 승인 후 PR / Tag / Release"| GitHub["GitHub 저장소 (release + audit 기록, F-43)"]

    GitHub --> ReadCheck["기본: 실 로컬 Agent Client 읽기 전용 상태 확인 (F-44)"]
    ReadCheck -->|"옵트인: 명령·경로 미리보기 + 명시적 확인 + 이전상태·Undo 기록"| LiveInstall["실 클라이언트 설치 & 비파괴 스모크 테스트 (slot-k와 완전 격리)"]
```

---

### Module Level F: 인터랙티브 튜토리얼 & 워크샵 모듈 (`internal/tutorial`, 축 `f`)

```mermaid
flowchart LR
    Source["선언적 Git 워크샵 (config.yml + README / starter / cases+graders / hints / verified answer)"] --> Loader["워크샵 로더 (F-45)"]
    AuthorExp["작성자의 검증된 A/B 실험 + Claim"] -->|"실험 -> 튜토리얼 내보내기 (F-46)"| Source

    Loader --> TutWS["격리 튜토리얼 프로젝트 (run_kind = tutorial, 정식 실험과 분리)"]
    TutWS --> Edit["학습자 프롬프트/스킬 수정"]
    Edit --> PreCheck["임포트 구조 검증 (internal/diff) & Linter"]
    PreCheck --> GradeLoop["internal/engine + internal/grade (자동 채점)"]
    GradeLoop -->|"실패"| Feedback["오류 피드백 + 단계별 힌트 + 정답 Diff 미리보기"]
    GradeLoop -->|"통과"| Progress["tutorial_progress 저장 및 다음 스텝 해금"]
```

---

### Module Level G: 39개 순수 Append-only 테이블 ERD (`02-design.md` §11, `D-18`)

> **스키마 구분**: `02-design.md` §11의 확정 스키마는 **39개 순수 Append-only 테이블**입니다(`D-01`–`D-15` 32테이블 + `run_context_turn`[`F-47`], `trace_step`[`F-40`], `plugin_review`[`F-49`] + `D-18` 순수 Append-only 계보·상태 이벤트 4테이블 `version_lineage`, `experiment_event`, `claim_event`, `plugin_event`). 코어 행 `UPDATE`는 0건이며 SQL 예약어(`"case"`, `"order"`) 이중 인용 및 Postgres 복합 PK 호환(`verdict.grader_id = ""`)을 적용합니다.

#### G-1. 프로젝트 · 버전 · 계보 · 시나리오 · Data-Class Floor 영역 (12개 테이블)

```mermaid
erDiagram
    project {
        text id PK
        text name
        text data_class "shareable | redacted | local-only"
        timestamp created_at
    }
    project_prompt {
        text project_id FK
        text version_id FK
        timestamp added_at
    }
    project_case {
        text project_id FK
        text case_id FK
        timestamp added_at
    }
    prompt_version {
        text id PK "manifest sha256 (순수 콘텐츠, D-18)"
        text kind "file | skill | plugin"
        text manifest_blob
        timestamp created_at
    }
    version_lineage {
        text id PK "ULID (D-18 Append-only 계보·라벨)"
        text project_id FK
        text version_id FK
        text parent_version_id FK
        text label
        text origin_kind "import | edit | suggestion | fix | tutorial"
        text origin_id
        timestamp created_at
    }
    version_floor {
        text version_id FK
        text data_class "suggestion 하한선 (D-10f)"
        text source_kind "claim | review"
        text source_id
        timestamp added_at
    }
    change {
        text id PK
        text a_version FK
        text b_version FK
        timestamp created_at
    }
    change_unit {
        text change_id FK
        int seq
        text kind "add | remove | modify | reorder | format"
        text scope "word | sentence | structure"
        text file
        text a_range
        text b_range
        text a_text_hash FK
        text b_text_hash FK
    }
    sentence {
        text text_hash PK
        text text_blob
        text lang
    }
    case {
        text id PK
        text suite
        text message_blob "scenario_id와 둘 중 하나만"
        text scenario_id FK "nullable (F-39)"
        text inputs_manifest
        text graders_blob
    }
    project_scenario {
        text project_id FK
        text scenario_id FK
        timestamp added_at
    }
    scenario {
        text id PK "content hash (F-39)"
        text name
        text turns_blob
        text inputs_manifest
        text mock_tools_blob
        timestamp created_at
    }

    project ||--o{ project_prompt : "소속"
    prompt_version ||--o{ project_prompt : "멤버십"
    project ||--o{ project_case : "소속"
    case ||--o{ project_case : "멤버십"
    project ||--o{ project_scenario : "소속"
    scenario ||--o{ project_scenario : "멤버십"
    scenario ||--o{ case : "정식 실험용 case로 감쌈"
    prompt_version ||--o{ version_lineage : "계보·부모·라벨 연결"
    project ||--o{ version_lineage : "프로젝트 계보"
    prompt_version ||--o{ version_floor : "하한선"
    prompt_version ||--o{ change : "arm A / B"
    change ||--o{ change_unit : "분해"
    sentence ||--o{ change_unit : "문장 해시 참조"
```

#### G-2. 실험 · 실행(정식/탐색/튜토리얼) · 컨텍스트 원장 · 시각 타임라인 · 판정 영역 (12개 테이블)

```mermaid
erDiagram
    environment {
        text id PK "fingerprint sha256"
        text runner
        text runner_version
        text mode "harness | controlled"
        text auth_mode "oauth | api_key | api_key_helper"
        text model
        text effort
        text tools
        text settings_hash
        text allow_list_hash
        text os
    }
    experiment {
        text id PK
        text project_id FK
        text change_id FK
        text environment_id FK
        text criteria_blob
        int runs_per_case
        real cost_cap
        timestamp created_at
    }
    experiment_event {
        text id PK "ULID (D-18 Append-only 상태 전이)"
        text experiment_id FK
        text status "draft | ready | running | paused_cost_cap | completed | cancelled"
        real cost_cap "nullable (비용 상한 상향 재개 시 기록)"
        text reason
        timestamp at
    }
    experiment_case {
        text experiment_id FK
        text case_id FK
        bool is_target
    }
    run {
        text id PK
        text run_kind "experiment | exploratory | tutorial"
        text experiment_id FK "exploratory/tutorial은 null"
        text project_id FK "exploratory/tutorial 필수"
        text version_id FK "exploratory/tutorial 필수"
        text environment_id FK "exploratory/tutorial 필수"
        text case_id FK
        text scenario_id FK
        text arm "A | B | null"
        int repeat
        int slot
        int order
        text status "passed | failed | env_failed | cancelled"
        text env_failure_reason
        text context_capture_status "full | partial | unknown"
        text system_prompt_hash
        text tools_hash
        text answered_models
        real cost_usd
        text cost_source
        int tokens_in
        int tokens_out
        int duration_ms
        timestamp started_at
    }
    run_artifact {
        text run_id FK
        text kind "trace | cleaned_trace | reply | stderr | file | system_prompt | tools_schema | context_payload | loaded_list"
        text path
        text blob
    }
    run_context_turn {
        text run_id PK,FK
        int turn_seq PK
        text system_prompt_hash
        text tools_hash
        text messages_blob
        text segments_json
        int tokens_in
        int tokens_cached
        int tokens_out
        timestamp recorded_at
    }
    trace_step {
        text run_id PK,FK
        int step_seq PK
        int turn_seq
        text kind "context_loaded | llm_decision | skill_invoked | tool_action | observation | final_answer"
        text title
        text summary
        text detail_blob
        text prompt_ref
        int duration_ms
        int tokens
        bool is_error
    }
    grader_result {
        text run_id FK
        text grader_id
        text result "pass | fail | error"
        text reason
        text judge_model
        text judge_effort
    }
    behaviour_event {
        text run_id FK
        int seq
        text kind "9종 행동 이벤트"
        text subject
        text detail_hash
        bool is_error
    }
    verdict {
        text experiment_id PK,FK
        text case_id PK,FK
        text grader_id PK "case 전체 판정은 빈 문자열"
        int k_a
        int n_a
        int k_b
        int n_b
        int env_failures
        text result
        real fisher_p
    }
    vote {
        text id PK "ULID"
        text experiment_id FK
        text case_id FK
        int pair
        text shown_first
        text choice
        text voter
        timestamp at
    }

    environment ||--o{ experiment : "고정 환경"
    experiment ||--o{ experiment_event : "상태 전이 로그"
    experiment ||--o{ experiment_case : "대상 케이스"
    experiment ||--o{ run : "정식 실험 실행"
    run ||--o{ run_artifact : "산출물"
    run ||--o{ run_context_turn : "턴별 컨텍스트 원장"
    run ||--o{ trace_step : "시각 의사결정 타임라인"
    run ||--o{ grader_result : "채점"
    run ||--o{ behaviour_event : "행동 이벤트"
    experiment ||--o{ verdict : "통계 판정"
    experiment ||--o{ vote : "블라인드 투표"
```

#### G-3. 가이드 · 리뷰 · 분석 · Claim · 플러그인 보안 · 배포 · 튜토리얼 · 감사 영역 (15개 테이블)

```mermaid
erDiagram
    guide_entry {
        text hash PK
        text layer
        text source_url
        timestamp fetched_at
        text quote
        text text_blob
    }
    guide_set {
        text id PK
        text target_model
        text entry_hashes
    }
    review {
        text id PK
        text project_id FK
        text version_id FK
        text guide_set_id FK
        text model
        text effort
        text output_blob
        real cost_usd
    }
    review_finding {
        text review_id FK
        int seq
        text range
        text severity
        text entry_hash "검증 실패 시 uncited"
        text fix_version_id FK
    }
    lens {
        text name PK
        text version PK
        text definition_blob
    }
    analysis {
        text id PK
        text experiment_id FK
        text lens FK
        text lens_version FK
        text model
        text effort
        text output_blob
        real cost_usd
    }
    claim {
        text id PK
        text analysis_id FK
        text text
        text cited_runs
        timestamp created_at
    }
    claim_event {
        text id PK "ULID (D-18 Append-only 검증 전이)"
        text claim_id FK
        text status "hypothesis | verified | refuted"
        text followup_experiment_id FK
        text rule_blob
        timestamp at
    }
    plugin {
        text install_id PK "ULID (D-18 업그레이드 Append-only)"
        text plugin_id
        text source
        text commit "40-hex SHA"
        text tree_sha256 "스폰 전 무결성 검증 해시"
        text manifest_blob
        timestamp installed_at
    }
    plugin_event {
        text id PK "ULID (D-18 권한·수명주기 로그)"
        text install_id FK
        text plugin_id
        text action "approved | upgraded | disabled | quarantined | reenabled | revoked"
        text granted_permissions
        text trust_tier "core | verified | reviewed-local | unverified"
        text reason
        timestamp at
    }
    plugin_review {
        text id PK "ULID (F-49, D-17)"
        text plugin_id FK
        text commit
        text tree_sha256
        text scan_report_blob
        text checklist_blob
        text reviewer
        text verdict "pass | warn | block"
        text trust_tier
        text signature
        timestamp reviewed_at
    }
    release {
        text id PK
        text project_id FK
        text version_id FK
        text target_format "claude-plugin | codex-skill | agy-plugin"
        text repo_url
        text git_ref
        text commit_sha
        text provenance_blob
        timestamp published_at
    }
    deployment_smoke_test {
        text id PK
        text release_id FK
        text client_name
        text client_version
        text prior_state
        text undo_command
        text status "passed | failed"
        text log_blob
        timestamp tested_at
    }
    tutorial_progress {
        text id PK "ULID (Append-only 시도 기록)"
        text workshop_id
        text step_id
        text version_id FK
        text run_id FK
        text status "in_progress | passed | failed"
        timestamp recorded_at
    }
    audit {
        text id PK "ULID (로컬 전용, 클라우드 미동기화)"
        int seq
        timestamp at
        text actor
        text action
        text target
        text destination
        text data_class
        text outcome
    }

    guide_entry }o--o{ guide_set : "계층 조합"
    guide_set ||--o{ review : "리뷰 기준"
    review ||--o{ review_finding : "지적 사항"
    lens ||--o{ analysis : "관점 적용"
    analysis ||--o{ claim : "가설 도출"
    claim ||--o{ claim_event : "검증 상태 로그"
    plugin ||--o{ plugin_event : "수명주기·권한 로그"
    plugin ||--o{ plugin_review : "보안 스캔·리뷰 기록"
    release ||--o{ deployment_smoke_test : "실 클라이언트 스모크 테스트"
```

---

## 3. 상태 다이어그램 (State Diagrams)

### State 1: Experiment (정식 A/B 실험) 상태 전이 (`F-09`)

> **표기 참고 (inferred)**: `02-design.md` §11은 `experiment.status` 컬럼만 정의하고 상태 Enum 값은 고정하지 않았습니다. 아래 상태(`Draft`, `ValidationFailed`, `Ready`, `PausedCostCap`, `Cancelling`, `GradingVerdict`, `Completed`, `Cancelled`)는 `F-09`·§6 동작에서 **추론된 상태 모델(inferred, 스펙 미정의)**입니다.

```mermaid
stateDiagram-v2
    [*] --> Draft : 실험 생성 (Change A/B + Env + Cases)
    Draft --> ValidationFailed : Criteria 미입력 또는 controlled API키 누락 (D-09)
    ValidationFailed --> Draft : 조건 보완
    Draft --> Ready : Criteria 확정 (이후 불변) + 비용 추정 승인

    Ready --> Running : 실행 시작 (A/B 교차 슬롯 배정)
    Running --> PausedCostCap : 다음 쌍 실행 시 cost_cap 초과 예상
    PausedCostCap --> Running : 상한 증액 승인
    PausedCostCap --> Cancelled : 중단 선택

    Running --> Cancelling : 사용자 취소 요청
    Cancelling --> Cancelled : 프로세스 그룹 종료 + 수집분 보존

    Running --> GradingVerdict : 전체 Run 완료
    GradingVerdict --> Completed : 9-4 판정 + Fisher p 저장

    Completed --> [*]
    Cancelled --> [*]
```

### State 2: Run (단일 실행) 격리 및 판정 상태 전이 (`F-05`~`F-12`, `F-38`)

```mermaid
stateDiagram-v2
    [*] --> Prepared : Slot-k 초기화 + 입력 복사 (private/ 거부) + egress.Authorize
    Prepared --> Running : 자식 프로세스 스폰 (빈 env, Capture Proxy 연결)
    Running --> Cancelled : 취소 (프로세스 그룹 종료)
    Running --> Collected : 종료 -> 아티팩트 이동 + private/ 즉시 삭제

    Collected --> IsolationCheck : Fingerprint / system-init Allow-list / answered_models / API 오류 검사
    IsolationCheck --> EnvFailed : 격리 위반·모델 불일치·타임아웃·허용명령 거부 (분모 제외)
    IsolationCheck --> Grading : 격리 통과 -> behaviour_event + cleanedTraceBlob 생성

    Grading --> ExploratoryDone : run_kind == exploratory (Verdict 미반영)
    Grading --> Passed : experiment/tutorial 모든 필수 Grader 통과
    Grading --> Failed : 1개 이상 Grader 실패

    ExploratoryDone --> [*]
    Passed --> [*]
    Failed --> [*]
    EnvFailed --> [*]
    Cancelled --> [*]
```

### State 3: Plugin 보안 스캔, 무결성 검증 & Data-Class 격리 상태 전이 (`F-49`, `D-10e`, `D-17`)

```mermaid
stateDiagram-v2
    [*] --> Scanning : 설치 요청 (로컬 폴더 또는 40-hex 커밋 고정 Git)
    Scanning --> Blocked : Install Guard 차단 (D-10e 위반, 경로 탈출, sh -c, 악성 지표)
    Scanning --> PendingReview : Risk Report + tree_sha256 생성
    PendingReview --> Stopped : 작성자 리뷰·권한 승인 (plugin_review 기록)
    PendingReview --> Blocked : 작성자 거부

    Stopped --> IntegrityCheck : 요청/이벤트 수신 (target data_class)
    IntegrityCheck --> Quarantined : tree_sha256 불일치 (-32008) 또는 Revoked
    IntegrityCheck --> Spawning : 무결성 통과 -> clean env + rlimit + state/data_class + sandbox-exec
    Spawning --> Initializing : initialize 전송 (5s)
    Initializing --> Ready : initialize 성공 + initialized
    Initializing --> CrashBackoff : 초기화 실패 / 타임아웃

    Ready --> Ready : 동일 data_class 처리 (차등 타임아웃 + 속도제한 + $/progress + $/cancelRequest)
    Ready --> SwitchingClass : 다른 data_class 요청 도착 (D-10e)
    SwitchingClass --> IntegrityCheck : shutdown(3s) -> exit -> 새 data_class 재시작

    Ready --> CrashBackoff : 비정상 종료 또는 stdout 프레이밍 손상
    CrashBackoff --> IntegrityCheck : 지수 백오프 (1s -> 2s -> 4s)
    CrashBackoff --> Quarantined : 60초 내 3회 크래시
    Quarantined --> Stopped : 작성자 수동 재활성화

    Ready --> Revoked : 보안 권고 또는 작성자 폐기
    Stopped --> Revoked : 보안 권고 또는 작성자 폐기
    Ready --> Stopping : 비활성화 / 앱 종료
    Stopping --> Stopped : shutdown -> exit (SIGTERM -> SIGKILL)
```

### State 4: Claim 근거 상태 (`F-22`), Data-Class 래티스 (`D-10f`), 릴리스 배포 (`F-42`~`F-44`)

```mermaid
stateDiagram-v2
    state "Claim 검증 상태 (F-22)" as ClaimState {
        [*] --> Hypothesis : Analysis에서 도출
        Hypothesis --> Verified : 후속 실험 Verdict 지지
        Hypothesis --> Refuted : 후속 실험 Verdict 반증
    }

    state "객체 Data Class 단방향 래티스 (D-10f)" as ClassLattice {
        [*] --> Shareable
        Shareable --> Redacted : redacted 프로젝트 임포트 (확인) 또는 suggestion version_floor 추가 (자동)
        Redacted --> LocalOnly : local-only 프로젝트 임포트 (확인) 또는 suggestion version_floor 추가 (자동)
        Shareable --> LocalOnly : local-only 프로젝트 임포트 (확인) 또는 suggestion version_floor 추가 (자동)
    }

    state "Release & Live Agent 배포 상태 (F-42..F-44, D-14, inferred)" as ReleaseState {
        [*] --> Packaging : 크로스벤더 번들 빌드 & CLI 포맷 검증
        Packaging --> BlockedEgress : local-only 또는 redacted (shareable 전용, D-14)
        Packaging --> AwaitingApproval : shareable 전용 Provenance 확인 & 작성자 승인 대기
        AwaitingApproval --> PublishedGitHub : GitHub 새 브랜치 PR / 병합 커밋 Tag·Release (release 기록)
        PublishedGitHub --> LiveReadCheck : 기본 읽기 전용 설치 상태 확인 (F-44)
        LiveReadCheck --> LiveInstalled : 작성자 옵트인 설치 승인 (이전상태·Undo 기록, slot-k 격리)
        LiveInstalled --> SmokePassed : 스모크 테스트 통과
        LiveInstalled --> SmokeFailed : 스모크 테스트 실패 (Undo 안내)
    }
```

---

## 4. 유스케이스 다이어그램 (케이스별 개별 다이어그램 UC-01 ~ UC-09)

> **규칙 준수**: 각 유스케이스를 개별 다이어그램으로 분리하여 Primary Actor, Secondary/System Actor, 필수 포함(`<<include>>`), 선택/예외 확장(`<<extend>>`)을 명확히 표현합니다.

### UC-01: 프롬프트/스킬 작성, 임포트 구조 검증 및 불변 버전 저장 (축 `a` — `F-01`, `F-02`, `F-03`, `F-37`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    LinterSys(["결정론적 Linter 플러그인 (Ph3 토큰·호환성 포함)"])

    UC_Main(("UC-01: 프롬프트/스킬 작성 및 버전 저장"))
    INC_ImportCheck(("임포트 구조 검증: frontmatter·누락 참조·private/ (F-37 Ph1)"))
    INC_Hash(("Manifest SHA-256 생성 (F-01)"))
    INC_Units(("3-Pass Change Unit 분해 및 문장 해싱 (F-02)"))
    EXT_Lint(("실시간 LSP 린트·토큰 예산·호환성 진단 표시 (F-29, F-37 Ph3)"))
    EXT_ClassUp(("교차 프로젝트 Data Class 상승 확인 (D-10f)"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_ImportCheck
    UC_Main -.->|"<<include>>"| INC_Hash
    UC_Main -.->|"<<include>>"| INC_Units
    EXT_Lint -.->|"<<extend>> (편집 중 prompt.changed)"| UC_Main
    EXT_ClassUp -.->|"<<extend>> (타 프로젝트 동일 바이트 등급 상승 시)"| INC_Hash
    EXT_Lint --> LinterSys
```

### UC-02: 인터랙티브 Playground 빠른 실행, 컨텍스트 기록 및 멀티턴 시나리오 재생 (축 `b`, `c` — `F-38`, `F-39`, `F-47`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    RunnerSys(["신뢰 코어 Runner & Capture Proxy"])

    UC_Main(("UC-02: Playground 빠른 실행 및 시나리오 재생"))
    INC_Slot(("Slot-k 격리 실행 (run_kind = exploratory)"))
    INC_Egress(("egress.Authorize 비용·프로바이더 확인"))
    INC_Trace(("실시간 스트리밍 트레이스 · 턴별 컨텍스트 원장 기록 (F-47)"))
    EXT_Record(("멀티턴 시나리오 JSON으로 저장 (F-39)"))
    EXT_Mock(("Mock 도구 응답 기반 결정론적 재생"))
    EXT_Promote(("정식 A/B 실험 케이스로 승격"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Egress
    UC_Main -.->|"<<include>>"| INC_Slot
    UC_Main -.->|"<<include>>"| INC_Trace
    EXT_Record -.->|"<<extend>> (대화 저장 선택 시)"| UC_Main
    EXT_Mock -.->|"<<extend>> (외부 부작용 차단 재현 시)"| UC_Main
    EXT_Promote -.->|"<<extend>> (정식 검증 전환 시)"| UC_Main
    INC_Slot --> RunnerSys
```

### UC-03: 통제 A/B 실험 실행, 컨텍스트 캡처 및 격리 검증·판정 (축 `b`, `c` — `F-04`~`F-12`, `F-32`, `F-35`, `F-36`, `F-47`, `F-48`, `D-09`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    RunnerSys(["Claude Code / API / Ollama / OpenAI / Codex / Agy Runner (F-48)"])
    JudgeSys(["Grader (file/regex/behaviour/반인젝션 llm/plugin)"])

    UC_Main(("UC-03: 통제 A/B 실험 실행 및 판정"))
    INC_Criteria(("사전 Criteria 고정 및 Fingerprint 검증 (F-08, F-09)"))
    INC_Interleave(("동일 Slot-k A/B 교차 실행 및 턴별 컨텍스트 원장·아티팩트 수집 (F-06, F-10, F-47)"))
    INC_Iso(("system/init Allow-list 및 answered_models 검사 (F-05, F-07)"))
    INC_Verdict(("9-4 규칙 + 양측 Fisher 정확검정 산출 (F-11)"))
    EXT_EnvFail(("환경 실패 분리 - 분모 제외 (F-12)"))
    EXT_CostPause(("cost_cap 초과 시 일시정지 및 증액 확인"))
    EXT_Cancel(("프로세스 그룹 강제 취소 및 수집분 보존"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Criteria
    UC_Main -.->|"<<include>>"| INC_Interleave
    UC_Main -.->|"<<include>>"| INC_Iso
    UC_Main -.->|"<<include>>"| INC_Verdict
    EXT_EnvFail -.->|"<<extend>> (격리 위반 / 모델 불일치 / 허용명령 거부)"| INC_Iso
    EXT_CostPause -.->|"<<extend>> (예산 초과 예상 시)"| INC_Interleave
    EXT_Cancel -.->|"<<extend>> (작성자 취소 시)"| INC_Interleave
    INC_Interleave --> RunnerSys
    INC_Verdict --> JudgeSys
```

### UC-04: 동기화 v1↔v2 Diff · 시각 의사결정 디버거 · 컨텍스트 감사 및 블라인드 투표 (축 `c` — `F-13`, `F-14`, `F-15`, `F-24`, `F-40`, `F-47`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])

    UC_Main(("UC-04: 동기화 v1-v2 Diff · 시각 디버깅 및 컨텍스트 감사"))
    INC_Diff(("프롬프트/스킬 Diff + 응답/JSON/파일 동기화 Diff (F-14)"))
    INC_Div(("5살도 이해하는 시각 의사결정 타임라인 + A/B 최초 분기점 (F-40)"))
    INC_Ctx(("세션별 LLM Context 적재 원장 조회 및 v1-v2 컨텍스트 Diff (F-47)"))
    EXT_Hist(("특정 문장/단어의 과거 전체 실험 히스토리 검색 (F-24)"))
    EXT_Blind(("서버 마스킹 블라인드 쌍대 투표 수행 (F-13)"))
    EXT_Export(("실험 결과 CSV / JSON 내보내기 (F-15, D-12)"))
    EXT_Confound(("교차 auth_mode 교란 경고 및 동일 키 재실행 (D-09)"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Diff
    UC_Main -.->|"<<include>>"| INC_Div
    UC_Main -.->|"<<include>>"| INC_Ctx
    EXT_Hist -.->|"<<extend>> (문장 클릭 / 검색 시)"| INC_Diff
    EXT_Blind -.->|"<<extend>> (정성 평가 필요 시)"| UC_Main
    EXT_Export -.->|"<<extend>> (리포트 추출 시)"| UC_Main
    EXT_Confound -.->|"<<extend>> (harness vs controlled auth_mode 상이 시)"| UC_Main
```

### UC-05: 계층 가이드 격리 리뷰 및 다관점 Lens / Claim 분석 (축 `a`, `c` — `F-16`~`F-23`, `F-48`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    RevLLM(["Reviewer 모델 (독립 무도구 세션 F-18)"])
    AnaLLM(["Analyser 모델 (local-only는 Loopback Ollama 전용 D-10a, F-48)"])

    UC_Main(("UC-05: 가이드 리뷰 및 다관점 Lens·Claim 분석"))
    INC_Guide(("타깃 모델별 3계층 가이드 조합 (common/vendor/model, F-16)"))
    INC_Cite(("인용 검증 및 실패 시 uncited 강등 (F-17)"))
    INC_Lens(("버전별 Lens 분석 실행 및 Claim 가설 생성 (F-20, F-21, F-22)"))
    EXT_Cache(("동일 키 프로젝트별 리뷰 캐시 즉시 반환 - 모델 호출 0회 (F-19)"))
    EXT_ClaimLink(("후속 실험 연결 -> Claim verified / refuted 전이"))
    EXT_Suggest(("보안 스캔된 후보 버전 제안 생성 + version_floor 부여 (F-23, N-11)"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Guide
    UC_Main -.->|"<<include>>"| INC_Cite
    UC_Main -.->|"<<include>>"| INC_Lens
    EXT_Cache -.->|"<<extend>> (캐시 적중 시)"| INC_Guide
    EXT_ClaimLink -.->|"<<extend>> (후속 실험 완료 시)"| INC_Lens
    EXT_Suggest -.->|"<<extend>> (개선안 생성 시 - 자동 채택 금지)"| UC_Main
    INC_Cite --> RevLLM
    INC_Lens --> AnaLLM
```

### UC-06: 플러그인 보안 스캔·리뷰, 안전 설치 및 Candidate Fix 적용 (축 `d` — `F-28`~`F-34`, `F-41`, `F-49`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    PluginDev(["플러그인 개발자"])
    PlugProc(["외부 stdio 플러그인 프로세스"])

    UC_Main(("UC-06: 플러그인 보안 리뷰·설치·실행 및 Candidate Fix 적용"))
    INC_Pin(("로컬 폴더 또는 40-hex SHA 고정 Git 검증 (F-28)"))
    INC_Guard(("Install Guard 정적 스캔·Trust Tier 리뷰·tree_sha256 잠금 (F-49, D-10e)"))
    INC_IsoProc(("무결성 검증(-32008) + Data Class별 프로세스·이벤트 격리 + 선언적 UI 카드 (F-29~F-31, F-41)"))
    EXT_CandFix(("보안 스캔된 Candidate Fix Diff -> 새 불변 버전 생성 (F-33, N-11)"))
    EXT_Upgrade(("권한 확장 또는 해시 변경 업그레이드 시 재스캔·재승인"))
    EXT_Quarantine(("해시 변조 / 프레이밍 손상 / 3회 크래시 시 플러그인 격리"))

    Author --> UC_Main
    PluginDev -->|"카탈로그 등록 및 테스트"| UC_Main
    UC_Main -.->|"<<include>>"| INC_Pin
    UC_Main -.->|"<<include>>"| INC_Guard
    UC_Main -.->|"<<include>>"| INC_IsoProc
    EXT_CandFix -.->|"<<extend>> (Formatter/Reviewer 수정안 수락 시)"| UC_Main
    EXT_Upgrade -.->|"<<extend>> (새 커밋 권한 확대 시)"| INC_Guard
    EXT_Quarantine -.->|"<<extend>> (변조 / 반복 장애 시)"| INC_IsoProc
    INC_IsoProc --> PlugProc
```

### UC-07: GitHub 릴리스 배포(`shareable` 전용) 및 실 Agent Client 검증/옵트인 설치 (축 `e` — `F-42`~`F-44`, `D-14`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    GitHub(["GitHub 저장소"])
    LiveAgent(["실 로컬 Agent Client (Claude Code / Codex / Agy)"])

    UC_Main(("UC-07: 검증된 shareable 프롬프트/스킬 GitHub 배포 및 실 클라이언트 검증"))
    INC_Pkg(("타깃 포맷 패키징 및 CLI 포맷 검증 (F-42)"))
    INC_Prov(("shareable 전용 근거 증명서 & egress 검사 (local-only/redacted 거부, D-14)"))
    INC_Push(("Keychain GitHub 토큰으로 PR / Tag / Release 푸시 (F-43)"))
    EXT_ReadCheck(("기본: 실 로컬 Agent Client 읽기 전용 상태 확인 (F-44)"))
    EXT_Install(("옵트인: 명령·경로 미리보기 + 명시적 확인 + Undo 기록 + 스모크 테스트 (slot-k 격리)"))

    Author --> UC_Main
    UC_Main -.->|"<<include>>"| INC_Pkg
    UC_Main -.->|"<<include>>"| INC_Prov
    UC_Main -.->|"<<include>>"| INC_Push
    EXT_ReadCheck -.->|"<<extend>> (배포 후 설치 상태 확인 시)"| UC_Main
    EXT_Install -.->|"<<extend>> (작성자 옵트인 설치 승인 시)"| EXT_ReadCheck
    INC_Push --> GitHub
    EXT_ReadCheck --> LiveAgent
    EXT_Install --> LiveAgent
```

### UC-08: 인터랙티브 프롬프트 튜토리얼 학습 및 워크샵 제작 (축 `f` — `F-45`, `F-46`, `D-15`)

```mermaid
flowchart LR
    Learner(["학습자 / 팀원 (Learner)"])
    Author(["작성자 (Author)"])
    WorkRepo(["Git 워크샵 저장소"])

    UC_Main(("UC-08: 인터랙티브 프롬프트 튜토리얼 수행"))
    INC_Load(("격리 튜토리얼 워크스페이스에 starter 로드 (run_kind = tutorial)"))
    INC_Grade(("프리플라이트 컴파일 및 Grader 자동 채점 (F-45)"))
    INC_Prog(("tutorial_progress 기록 및 다음 스텝 안내"))
    EXT_Answer(("검증된 정답 및 A/B 개선 근거 Diff 확인"))
    EXT_ExportTut(("자신의 검증된 A/B 실험을 워크샵 스텝으로 내보내기 (F-46)"))
    EXT_Tour(("가이드 UI Walkthrough 투어 실행 (F-46)"))

    Learner --> UC_Main
    Author --> EXT_ExportTut
    UC_Main -.->|"<<include>>"| INC_Load
    UC_Main -.->|"<<include>>"| INC_Grade
    UC_Main -.->|"<<include>>"| INC_Prog
    EXT_Answer -.->|"<<extend>> (힌트/정답 보기 요청 시)"| UC_Main
    EXT_Tour -.->|"<<extend>> (초기 온보딩 시)"| UC_Main
    INC_Load --> WorkRepo
    EXT_ExportTut --> WorkRepo
```

### UC-09: 암호화 증분 백업·복원 검증 및 RLS 클라우드 동기화 (`F-25`, `F-26`, `F-27`, `D-10b`, `D-12`)

```mermaid
flowchart LR
    Author(["작성자 (Author)"])
    Reader(["열람자 (Reader - 향후)"])
    BackupTarget(["iCloud / Google Drive / 로컬 디스크"])
    CloudDB(["Supabase Postgres (RLS) + S3"])

    UC_Main(("UC-09: 암호화 백업·복원 검증 및 클라우드 동기화"))
    INC_Snap(("VACUUM INTO 스냅샷 + zstd + age 로컬 암호화 (F-26)"))
    INC_Verify(("임시 폴더 복원 테스트: 행 수·Blob 해시 검증"))
    EXT_RemoteConsent(("local-only 포함 원격 타깃 동의 및 복구코드 확인 (D-10b)"))
    EXT_CloudSync(("Postgres RLS 전수 검사 + local-only 제외 동기화 (F-27)"))
    EXT_CloudRead(("공유된 실험 결과 읽기 전용 열람"))

    Author --> UC_Main
    Reader -.-> EXT_CloudRead
    UC_Main -.->|"<<include>>"| INC_Snap
    UC_Main -.->|"<<include>>"| INC_Verify
    EXT_RemoteConsent -.->|"<<extend>> (원격/동기화 타깃 사용 시)"| INC_Snap
    EXT_CloudSync -.->|"<<extend>> (클라우드 동기화 활성화 시)"| UC_Main
    INC_Snap --> BackupTarget
    EXT_CloudSync --> CloudDB
    EXT_CloudRead --> CloudDB
```

---

## 5. 시퀀스 다이어그램 (Sequence Diagrams)

### Sequence 1: 로컬 서버 기동, 1회용 인증 교환 & Anti-XSS 보안 핸드셰이크 (`N-03`, `N-10`, `D-18`)

```mermaid
sequenceDiagram
    participant Bin as zoorompt Go 바이너리
    participant FS as Data Dir (0700)
    participant Browser as React UI (Browser / Electron)
    participant API as internal/api (127.0.0.1:port)

    Bin->>FS: git rev-parse 검사 (git 내부면 즉시 거부, N-07)
    Bin->>Bin: 256-bit 세션 비밀키 + 1회용 30초 code 생성 + 127.0.0.1:랜덤포트 바인딩
    Bin->>FS: session.json 기록 (mode 0600, Electron용)
    Bin->>Browser: http://127.0.0.1:{port}/#code={oneTimeCode} 오픈
    Browser->>Browser: fragment에서 code 추출 -> URL hash 즉시 제거

    Browser->>API: POST /api/auth/exchange (Host, Origin, Sec-Fetch-Site 엄격 검증)
    API->>API: 1회용 code 즉시 소비 + 엄격 CSP / nosniff / no-store 헤더 (CORS 없음)
    API-->>Browser: Set-Cookie (HttpOnly, SameSite=Strict) + 1회용 WS ticket

    Browser->>API: WebSocket 연결 -> 2초 내 첫 메시지로 WS ticket 전송
    alt 유효
        API-->>Browser: auth_ok
    else 누락 / 오류 / 2초 초과
        API--xBrowser: 소켓 즉시 종료
    end
    Note over Browser: LLM HTML/SVG 산출물은 opaque iframe sandbox(no allow-same-origin)로만 미리보기
```

### Sequence 2: 임포트 구조 검증 → 통제 A/B 실험 → 컨텍스트 원장 & 시각 의사결정 디버깅 (`F-05`–`F-12`, `F-37`, `F-40`, `F-47`, `N-11`)

```mermaid
sequenceDiagram
    participant Author as 작성자
    participant Diff as internal/diff
    participant Eng as internal/engine
    participant Egress as internal/egress
    participant Run as ClaudeCodeRunner
    participant Cap as Capture Proxy (127.0.0.1)
    participant CLI as claude -p (Slot-k)
    participant Trace as trace & grade
    participant Store as Store

    Author->>Diff: 프롬프트/스킬 임포트 & 구조 검증 (LLM 호출 0회, F-37 Ph1)
    Diff-->>Author: Manifest SHA-256 + Change Units (frontmatter·참조·private/ OK)

    Author->>Eng: 정식 A/B 실험 시작 (Criteria, Env, Cases, CostCap)
    Eng->>Store: experiment 저장 (Criteria 이후 불변)

    loop Case i, Repeat r (A/B 교차: (i+r)%2, 동일 Slot-k)
        Eng->>Egress: egress.Authorize(purpose="run", class) -> audit 기록
        Eng->>Run: Prepare(slot-k 초기화, private/ 거부, 비밀경로 + 더미 키 D-18)
        Run->>CLI: 스폰 (빈 env, 더미 키, --no-session-persistence, --strict-mcp-config)
        loop 멀티턴 API 호출 (turn_seq = 1..T)
            CLI->>Cap: POST /{runSecret}/v1/messages (ANTHROPIC_BASE_URL)
            Cap->>Cap: 비밀경로 상수시간 검증 + 헤더 미저장 + Keychain 실제 키 아웃바운드 주입
            Cap->>Store: run_context_turn + system_prompt + tools_schema 기록 (F-47)
            Cap->>Egress: egress.Send(검증 업스트림 호스트, 리다이렉트 거부)
            Egress-->>Cap: 스트리밍 응답 패스스루
            Cap-->>CLI: 스트리밍 응답 반환
        end
        CLI-->>Run: stream-json 종료 -> 수집 (private/ 미열람 삭제)

        Eng->>Trace: 격리 검사 (system/init Allow-list, answered_models, Fingerprint)
        alt 격리/환경 위반
            Trace->>Store: run.status = env_failed (분모 제외)
        else 통과
            Trace->>Store: 6종 trace_step (F-40) + 9종 behaviour_event + cleaned_trace 저장
            Trace->>Trace: Graders 실행 (LLM Judge는 논스 격리 + 무도구 + cleaned_trace, N-11)
            Trace->>Store: grader_result + run(passed/failed) 저장
        end
    end

    Eng->>Trace: 9-4 판정 + Fisher p + Arm A/B 최초 분기점 계산 (F-40)
    Trace->>Store: verdict 저장
    Eng-->>Author: 판정 + 동기화 v1-v2 Diff · 시각 의사결정 다이어그램 · 컨텍스트 원장 표시
```

### Sequence 3: 격리된 Guide Review 및 Citation 검증 (`F-16`~`F-19`)

```mermaid
sequenceDiagram
    participant Author as 작성자
    participant Rev as internal/review
    participant Store as Store
    participant Egress as internal/egress
    participant API as ClaudeAPIRunner (controlled, no tools)

    Author->>Rev: 리뷰 요청 (version_id, target_model, reviewer_model, effort)
    Rev->>Store: common + vendor/* + model/* -> guide_set 조합 & 캐시 조회
    alt 캐시 적중 (F-19)
        Store-->>Rev: 저장된 review 반환 (모델 호출 0회)
    else 캐시 미스
        Rev->>Egress: egress.Send(purpose="review", author_initiated=true) -> audit
        Rev->>API: 독립 세션 호출 (prompt + guide_set만, run 테이블 접근 불가 F-18)
        API-->>Rev: findings[]
        Rev->>Rev: entry_hash 존재 + quotedSpan 원문 일치 검증 (실패 시 uncited, F-17)
        Rev->>Store: review + review_finding 저장
    end
    Rev-->>Author: 인용 검증 완료된 리뷰 표시
```

### Sequence 4: 플러그인 보안 스캔·무결성 검증, Data-Class 재시작, 선언적 UI & Candidate Fix (`F-28`–`F-33`, `F-41`, `F-49`)

```mermaid
sequenceDiagram
    participant Author as 작성자 (UI)
    participant API as internal/api
    participant PHost as internal/plugins (Install Guard)
    participant Redact as redactor 플러그인 (로컬)
    participant Plug as Plugin 자식 프로세스
    participant Egress as internal/egress
    participant Store as Store

    Author->>API: reviewer/formatter/lens 실행 요청
    API->>PHost: 플러그인 호출 (유효 class 계산)
    PHost->>PHost: revocation 확인 + 스폰 전 tree_sha256 무결성 재검증 (불일치 시 -32008 격리, F-49)
    opt redacted 데이터 & 플러그인 network=true 또는 동기화 쓰기 보유 (D-12)
        PHost->>Redact: redactor/redact 실행 (실패·미설치 시 -32007 Fail-Closed 중단)
        Redact-->>PHost: redacted 출력 반환 + audit 기록
    end
    alt 프로세스 class != 요청 class (D-10e)
        PHost->>Plug: shutdown -> exit -> state/{data_class}로 재스폰 (rlimit, sandbox-exec)
        PHost->>Plug: initialize -> initialized
    end
    PHost->>Plug: Content-Length JSON-RPC 요청
    opt host/requestLlmCall (속도제한 적용)
        Plug->>PHost: host/requestLlmCall(provider, model, effort, messages)
        PHost->>Egress: 호스트 파생 class·purpose 검증 + Keychain 주입 + audit
        Egress-->>Plug: LLM 응답
    end
    Plug-->>PHost: ZooromptDiagnostic[] + candidateFixes[] + uiCards[]
    PHost->>PHost: candidateFixes 정적 보안 스캔 (N-11)
    PHost-->>API: 결과 반환
    API-->>Author: 선언적 UI 카드 렌더링(CSP default-src 'self') + Candidate Diff 미리보기 (F-33)
    Author->>API: Candidate Fix 수락 요청 (POST /api/versions)
    API->>Store: 새 불변 prompt_version(parent_id=A) 저장
    Store-->>API: version B 반환
    API-->>Author: 새 버전 생성 완료 + 1클릭 "A/B 실험 시작" 제안
```

### Sequence 5: 암호화 증분 백업 (storage 플러그인 포함) 및 Tar-Slip 방어 복원 검증 (`F-26`, `D-10b`, `N-12`)

```mermaid
sequenceDiagram
    participant Author as 작성자 / 스케줄러
    participant Bkp as internal/backup
    participant SQLite as zoorompt.db
    participant KC as 비동기화 로그인 Keychain
    participant Egress as internal/egress / osx
    participant Target as iCloud / Google Drive / storage 플러그인
    participant Verify as Restore Verifier

    Bkp->>Author: local-only 포함 원격 타깃 동의 및 복구코드 확인 (D-10b)
    Bkp->>SQLite: VACUUM INTO 임시 스냅샷
    Bkp->>Bkp: 증분 Blob 선별 -> tar + zstd
    Bkp->>KC: age X25519 공개키 조회 -> 로컬 암호화
    Bkp->>Egress: Drive API는 egress.Send / 폴더·storage는 osx + audit 기록
    Egress->>Target: 암호화 아카이브 복사 (또는 storage/push)
    Bkp->>Verify: 임시 폴더 복호화 -> Tar-Slip·심링크 차단 (N-12) + 행 수·Blob SHA-256 검증
    Verify-->>Author: verified / unverified 결과 기록
```

### Sequence 6: Egress 경유 RLS 검사 기반 클라우드 동기화 (`F-27`, `D-07`, `D-12`)

```mermaid
sequenceDiagram
    participant Sync as internal/sync
    participant KC as 비동기화 로그인 Keychain
    participant Egress as internal/egress
    participant Store as Local SQLite + Blobs
    participant Redact as redactor 플러그인 (Phase 4+)
    participant PG as Supabase Postgres
    participant S3 as S3 Object Storage

    Sync->>KC: Postgres URL 및 S3 자격증명 조회 (N-08)
    Sync->>Egress: egress.Send(dest="cloud", preflight RLS check) + audit
    Egress->>PG: pg_class.relrowsecurity 전수 검사 (동기화 38테이블, audit 제외)
    PG-->>Egress: RLS 검사 결과
    alt 1개 테이블이라도 RLS 비활성
        Note over Sync,Egress: 즉시 중단 (행·Blob 0건 전송, audit에 차단 기록)
    else 전 테이블 RLS 활성 확인
        Sync->>Store: 미동기화 행·Blob 조회 -> local-only 전량 제외
        opt redacted 데이터 존재 (D-12)
            Sync->>Redact: redactor/redact (실패/미설치 시 Fail-Closed -32007)
            Redact-->>Sync: redacted 출력 (새 해시) + audit
        end
        Sync->>Egress: egress.Send(dest="cloud", payload) + audit
        Egress->>S3: 누락 Blob 해시 Push / Pull
        Egress->>PG: 누락 Row ID Push / Pull
    end
```

### Sequence 7: `shareable` 전용 GitHub 릴리스 배포 & 실 로컬 Agent Client 검증/옵트인 설치 (축 `e` — `F-42`~`F-44`, `D-14`)

```mermaid
sequenceDiagram
    participant Author as 작성자
    participant Pub as internal/publish
    participant Diff as internal/diff
    participant Egress as internal/egress
    participant KC as Keychain (GitHub Token)
    participant GH as GitHub 저장소
    participant Live as 실 로컬 Agent Client (slot-k와 분리)
    participant Store as Store

    Author->>Pub: 채택된 prompt_version 릴리스 요청 (타깃: Claude Code / Codex / Agy)
    Pub->>Diff: 매니페스트 조회 & 타깃 포맷 패키징 (.claude-plugin / .agents/skills 등) & CLI 포맷 검증 (F-42)
    Pub->>Store: shareable Verdict·Claims만 선별 -> provenance_blob 생성 (비공개 실험은 익명 건수만)
    Pub->>Egress: egress.Send(dest="github:owner/repo", max(version, cited))
    alt 유효 class != shareable (local-only 또는 redacted, D-14)
        Egress--xAuthor: 배포 거부 + audit 기록
    else shareable 확인
        Pub->>Author: 릴리스 diff, 근거 요약, 대상 repo/tag 최종 승인 요청
        Author-->>Pub: 승인
        Pub->>KC: GitHub 토큰 조회 (URL·argv·로그 미노출, N-08)
        Pub->>Egress: egress.Send(dest="github:owner/repo", push PR/Tag/Release) + audit
        Egress->>GH: 새 브랜치 + PR, 또는 병합 커밋에 Tag / Release (force push 금지, F-43)
        GH-->>Egress: commit_sha 반환
        Egress-->>Pub: commit_sha 반환
        Pub->>Store: release + audit 레코드 저장
    end

    Pub->>Live: 기본: 읽기 전용 설치 상태 확인 (설치 여부·현재 버전, F-44)
    opt 작성자 옵트인 설치 요청 (이벤트/배치 불가)
        Pub->>Author: 정확한 실행 명령·대상 경로 미리보기 및 명시적 확인 요청
        Author-->>Pub: 확인
        Pub->>Store: 이전 상태(prior_state) 및 undo_command 기록
        Pub->>Live: claude plugin install / agy plugin install 실행 + 비파괴 스모크 체크
        Live-->>Pub: 실행 로그 및 정상 로드 여부
        Pub->>Store: deployment_smoke_test 저장 (slot-k 테스트 환경 미오염)
    end
```

### Sequence 8: 인터랙티브 프롬프트 튜토리얼 자동 채점 루프 (축 `f` — `F-45`, `F-46`, `D-15`)

```mermaid
sequenceDiagram
    participant Learner as 학습자
    participant Tut as internal/tutorial
    participant Diff as internal/diff
    participant Eng as internal/engine (run_kind=tutorial)
    participant Grade as internal/grade
    participant Store as Store

    Learner->>Tut: 워크샵 및 스텝 선택 (config.yml)
    Tut->>Store: 격리 튜토리얼 프로젝트에 starter prompt/skill 로드
    Tut-->>Learner: README 지침 + 에디터에 starter 표시

    Learner->>Tut: 프롬프트 수정 후 "Check Step" 클릭
    Tut->>Diff: 임포트 구조 검증 (frontmatter·참조)
    Tut->>Eng: 격리 slot-k 실행 (run_kind = tutorial, 정식 A/B와 분리)
    Eng->>Grade: 스텝 Grader 실행
    Grade-->>Tut: pass / fail + 상세 피드백

    alt 통과
        Tut->>Store: tutorial_progress(passed) 기록
        Tut-->>Learner: 통과 배지 + 검증된 정답과 A/B 비교 요약 표시
    else 실패
        Tut->>Store: tutorial_progress(failed) 기록
        Tut-->>Learner: 실패 사유 + 힌트 제공 (요청 시 정답 Diff 표시)
    end
```
