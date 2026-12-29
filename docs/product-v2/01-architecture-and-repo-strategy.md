# 01. Architecture Assessment, Surgical Modularization & Multi-Repository Security Strategy

> **Document Role**: Principal Architecture & Security Strategy Blueprint for `zoorompt` v2  
> **Language**: Bilingual Korean + English Technical Architecture Specification  
> **Grounding**: Verified directly against the live `zoorompt` codebase (`cmd/zoorompt`, `internal/*`, `migrations/*`, `api/schema/*`, `web/src/*`, `examples/plugins/*`, `go.mod`) and existing architectural decisions (`docs/specs/00-decisions.md` `D-01`–`D-21`, `docs/architecture/01-hld-modules-and-infra.md`).  
> **Governance**: Does not mutate `docs/specs/00-decisions.md`; new v2 architectural decisions remain proposals until formally approved by the author.

---

## 1. Executive Verdict — 리팩토링 필요성 판정

### 최종 판정: **전면 아키텍처 리팩토링 불필요 (NO Full Rewrite Required)**

현행 `zoorompt` 코어 아키텍처는 **프로덕션 수준의 보안 불변식, 엄격한 계층 격리, 순수 Go 단일 바이너리 구조, Go↔TypeScript 스키마 계약**을 이미 일관되게 달성하고 있다. v2 기능 확장(위치 민감도 디버깅, Theme 플러그인, Google Drive 플러그인, Opt-In 커뮤니티 기여, AI 아카데미 & 레벨 테스트 아레나)을 위해 코어를 재작성하는 것은 비용 대비 리스크가 크며 불필요하다.

권장 전략은 **"현행 5계층 Go 코어·보안 불변식 100% 보존 + 대형 파일 8건의 점진적·선택적 분할(Surgical Modularization) + 민감 클라우드 통제 평면의 3-Repo 보안 경계 분리"**이다.

### 1.1 검증된 코드베이스 정량 지표 (Verified Codebase Scorecard)

| 영역 / 불변식 (Domain / Invariant) | 실측 지표 (Verified Metric) | 아키텍처 판정 |
|---|---|---|
| **Go Internal 패키지 토폴로지** | **19개 `internal/*` 패키지** + `cmd/zoorompt` + `migrations` | 엄격한 5계층 비순환 DAG (`L0`–`L4`), 순환 의존성 0건 |
| **Go 코어 규모 & 테스트 밀도** | **68,403 LOC** (비테스트 96개 파일) / **30,955 LOC** (테스트 37개 파일) | 테스트 대 구현 비율 **45.3%**, 핵심 격리 경계 테스트 구비 |
| **Web SPA 규모** | **30,124 LOC** (`web/src/` 38개 파일; 테스트 2개 1,015 LOC 포함) | React 19 + Vite + CodeMirror 6 + Zod `.strict()` 단일 번들 |
| **Go↔TS 와이어 계약** | `api/schema/contract.json` + 골든 픽스처 13종 | 양방향 `DisallowUnknownFields()` / Zod `.strict()` 정합성 확보 |
| **Append-Only 불변성 (`N-04`, `D-18`)** | **40개 테이블** (`001_initial` 39 + `002_rule_evidence` 1), **SQL `UPDATE` 문 0건** | SQLite `BEFORE UPDATE` 차단 트리거 전수 적용, Postgres `SELECT`/`INSERT` 전용 RLS |
| **Postgres 클라우드 격리 (`F-27`, `D-19`)** | **39개 RLS 활성화 동기화 테이블** (`audit` 로컬 전용 제외) | `migrations/postgres/003_rls_policies.sql`에서 소유자 전용 `SELECT`/`INSERT` 정책 강제 |
| **순수 Go 단일 바이너리 (`N-06`, `D-03`)** | **`CGO_ENABLED=0`**, `import "C"` **0건** | 외부 C 라이브러리 의존성 없이 `//go:embed all:dist` 단일 바이너리 배포 |
| **단일 Egress 게이트 (`N-02`, `D-10a`–`D-12`)** | 비테스트 Go 코드 내 raw **`http.DefaultClient` 0건** | 모든 외부 통신이 `internal/egress` 또는 `NewLoopbackHTTPClient` 경유 |
| **로컬 웹 보안 (`N-03`, `N-10`, `D-18`)** | 엄격한 **CSP + 요청별 128-bit `nonce`**, 아티팩트 `sandbox; default-src 'none'` | `#code`→`HttpOnly; SameSite=Strict` 교환, Zero CORS, 원격 폰트/CDN 0건 |
| **플러그인 생태계 기반 (`F-28`–`F-49`)** | **레퍼런스 플러그인 9종** (`examples/plugins/`, 무의존 Python 3) | Stdio JSON-RPC 2.0 + 3-Layer Security Guard + `tree_sha256` 사전 검증 |

> **구조적 강점 요약**: 특히 `internal/runners`가 `internal/review`, `internal/plugins`, `internal/engine`, `internal/api`를 절대 import하지 못하도록 컴파일 타임·테스트(`internal/runners/runners_test.go`, `internal/review/isolation_test.go`)로 강제한 경계와, 모든 아웃바운드 요청을 `internal/egress`로 집결시킨 단일 게이트 구조는 v2에서도 **절대 훼손해서는 안 되는 핵심 자산**이다.

---

## 2. Current Codebase Architecture Analysis

### 2.1 5-Tier Go DAG + Web SPA + Stdio Plugin Host + Single Egress Gate

`zoorompt`는 로컬 머신(`127.0.0.1`) 위에서 실행되는 단일 Go 프로세스를 중심으로 **5계층 비순환 Go DAG (`L0`–`L4`)**, **내장 정적 React SPA**, **격리된 Stdio JSON-RPC 2.0 플러그인 호스트**, 그리고 **단일 아웃바운드 Egress Gate**가 결합된 구조를 취한다.

```mermaid
flowchart TD
    subgraph Client["L5: Local Presentation & CLI (127.0.0.1 Only)"]
        SPA["Embedded Web SPA (web/src -> web/dist)\nReact 19 · CodeMirror 6 · Zod · OKLCH Tokens\nCSP: default-src 'self' + per-request nonce"]
        CLI["Terminal CLI\nzoorompt serve | run | review | analyse | plugin | publish | backup | sync | doctor"]
    end

    subgraph L4["L4: Transport, Composition Root & Static Embed"]
        Main["cmd/zoorompt (3,739 LOC)\nDI Container · Lifecycle · Panic Stop"]
        API["internal/api (12,054 LOC)\nREST + WS Hub · #code->HttpOnly · Zero CORS"]
        WebUI["internal/webui (16 LOC)\n//go:embed all:dist"]
    end

    subgraph L3["L3: Product Workflow Orchestrators"]
        Engine["internal/engine (3,481 LOC)\nA/B Interleave · Slot Pool · Playground"]
        Publish["internal/publish (3,621 LOC)\nCross-Vendor Packager · GitHub PR · Live Check"]
        Tutorial["internal/tutorial (3,996 LOC)\nCommit-Pinned Workshops · Learner Grading"]
    end

    subgraph L2["L2: Pure Domain Services & Subprocess Hosts"]
        Diff["internal/diff (3,965 LOC)\nManifest SHA-256 · 3-Pass Change Units"]
        Trace["internal/trace (3,676 LOC)\nTraceSteps · BehaviourEvents · Divergence"]
        Capture["internal/capture (2,137 LOC)\n127.0.0.1 Proxy · Outbound Key Swap · 9-Seg Ledger"]
        Runners["internal/runners (7,171 LOC)\nClaudeCode · ClaudeAPI · Ollama · OpenAI · Antigravity"]
        Grade["internal/grade (3,150 LOC)\n5 Graders · 9-4 & Fisher Exact Test"]
        Review["internal/review (1,443 LOC)\nZero-Tool Cited Reviewer · 3-Layer Guides"]
        Analyse["internal/analyse (2,541 LOC)\nVersioned Lenses · Claims · Rule Evidence"]
        Plugins["internal/plugins (5,263 LOC)\nStdio JSON-RPC 2.0 · 3-Layer Guard · tree_sha256"]
        Backup["internal/backup (2,624 LOC)\nVACUUM INTO · tar/zstd · age · Drive OAuth"]
        Sync["internal/sync (3,124 LOC)\n39-Table RLS Check · Postgres + S3 Hash Sync"]
    end

    subgraph L1["L1: Persistence, Mandatory Egress Gate & OS Isolation"]
        Store["internal/store (4,463 LOC)\nSQLite WAL · 40 Append-Only Tables · CAS Blobs"]
        Egress["internal/egress (776 LOC)\nSINGLE Outbound Gate · DataClass Policy · INF-15 Scan"]
        Secrets["internal/secrets (201 LOC)\nTyped Slots · Redacted Value Wrapper"]
        OSX["internal/osx (953 LOC)\nlogin.keychain-db (-i stdin) · 0700/0600 · Sandbox"]
    end

    subgraph L0["L0: Schema Migrations (Zero Internal Imports)"]
        Mig["migrations/{sqlite,postgres} (1,086 SQL LOC)\n40 Tables · 40 BEFORE UPDATE Triggers · 39 RLS Policies"]
    end

    subgraph Ext["Out-of-Process Trust Boundaries"]
        PlugProc["Plugin Child Processes (9 Reference + Community)\nEmpty cmd.Env · Class-Split ZOOROMPT_DATA_DIR"]
        External["External Endpoints (LLM APIs · GitHub · Drive · Cloud Sync)\nTLS 1.2+ · Redirects Refused"]
        Loopback["Loopback Local Models (Ollama 127.0.0.0/8, ::1)\nDial-Time IP Verification (D-10d)"]
    end

    SPA -->|"HTTP + WS 127.0.0.1"| API
    CLI --> Main
    Main --> API
    API --> WebUI
    API --> L3 & L2 & L1
    Engine --> Runners & Capture & Trace & Grade & Plugins & Store & Egress & OSX
    Publish --> Diff & Store & Egress & Secrets & OSX
    Tutorial --> Diff & Engine & Grade & Store & Egress & OSX
    Runners --> Capture & Trace & Egress & Secrets & OSX
    Capture --> Egress & Secrets & Store
    Grade --> Egress & Plugins & Store
    Review --> Egress & Plugins & Store
    Analyse --> Diff & Grade & Egress & Plugins & Store
    Plugins --> Egress & Store & OSX
    Backup --> Plugins & Store & Egress & Secrets & OSX
    Sync --> Store & Egress & Secrets
    Egress --> Store
    Store --> OSX & Mig
    Secrets --> OSX

    Plugins <-->|"Stdio Content-Length JSON-RPC 2.0"| PlugProc
    Egress -->|"Authorized & Audited HTTPS"| External
    Egress -->|"Dial-Time Loopback Only"| Loopback
```

### 2.2 Remix IDE 모티프 정합성 분석 (Remix IDE Motif Alignment)

`zoorompt`의 현재 워크벤치 아키텍처는 **Remix IDE의 "좌측 통합 레일 + 단계별 파이프라인 + 플러그인 워크벤치 패널"** 패러다임과 구조적으로 강하게 맞물려 있다.

| Remix IDE 워크플로우 단계 | `zoorompt` 대응 계층 및 뷰 | 현재 구현 성숙도 및 v2 확장 포인트 |
|---|---|---|
| **1. Author / Compile (작성·정적 진단)** | `Editor` (`⌘1`) + `internal/diff` + `linter`/`formatter`/`snippet` 플러그인 | CodeMirror 6 + 불변 버전 저장 + 0원 정적 진단 완료. **v2 확장**: 문장/단어 단위 외 **구조적 배치(Placement/Position) 분석기** 통합. |
| **2. Deploy / Run (즉시 실행·실험)** | `Editor Immediate Run` + `Playground` (`⌘2`) + `internal/engine` + `internal/runners` | 슬롯 격리 + 1-Click `v1` vs `v2` A/B 실행 + Fisher 검정 완료. **v2 확장**: 위치 변위 자동 Ablation 실험 프리셋 연동. |
| **3. Debug / Inspect (심층 디버깅)** | `Timeline & Synced Diff` (`⌘3`) + `RightInspector` + `internal/trace` + `internal/capture` | 6종 TraceStep, 9-Segment Context Ledger, 첫 분기점(First Divergence) 완료. **v2 확장**: 배치 위치별 민감도 히트맵(Position Impact Heatmap) 및 Playbook 자동 연결. |
| **4. Plugin Extension (플러그인 확장)** | `Plugins Manager` (`⌘4`) + Left Rail 동적 아이콘 + `PluginWorkbenchPanel.tsx` + `internal/plugins` | 9종 레퍼런스 플러그인, 3-Layer Guard, 선언적 `uiCards` 완료. **v2 확장**: `theme` 선언적 토큰 확장점, 호스트 중개형 `storage-gdrive` 플러그인. |

### 2.3 Go 패키지별 규모 및 책임 분포

| Layer | Package | Src Files | Src LOC | Test Files | Test LOC | 핵심 책임 |
|---|---|---:|---:|---:|---:|---|
| L0 | `migrations` | 1 (+6 SQL) | 9 (+1,086) | 0 | 0 | SQLite/Postgres 스키마 SSOT 및 불변성 트리거/RLS |
| L1 | `internal/osx` | 7 | 953 | 1 | 323 | macOS Keychain(`-i` stdin), `0700`/`0600`, `ContainPath`, 샌드박스 |
| L1 | `internal/secrets` | 1 | 201 | 1 | 82 | 타입별 시크릿 슬롯 및 로그 마스킹 래퍼 (`N-08`) |
| L1 | `internal/store` | 7 | 4,463 | 3 | 1,582 | 40개 Append-Only DAO, CAS Blobs, `DataClass` 엄격 전파 |
| L1 | `internal/egress` | 3 | 776 | 1 | 687 | 단일 아웃바운드 정책 게이트, 루프백 검증, `INF-15` 시크릿 스캐너 |
| L2 | `internal/diff` | 5 | 3,965 | 3 | 1,419 | 매니페스트 SHA-256, 3-Pass 한/영 Change Units, Synced Diff |
| L2 | `internal/trace` | 5 | 3,676 | 1 | 1,095 | 스트림 정규화, 9종 행동 이벤트, CleanedTrace, 분기점 탐지 |
| L2 | `internal/capture` | 2 | 2,137 | 2 | 1,475 | `127.0.0.1` 캡처 프록시, 아웃바운드 키 치환(`D-18`), 9-Seg 원장 |
| L2 | `internal/runners` | 10 | 7,171 | 1 | 2,548 | ClaudeCode/API, Ollama, OpenAI, Codex, Antigravity, Fake 러너 |
| L2 | `internal/grade` | 4 | 3,150 | 2 | 1,575 | 5종 채점기, 프롬프트 인젝션 방어 Judge, 9-4 & Fisher 판정 |
| L2 | `internal/review` | 2 | 1,443 | 2 | 1,378 | Zero-Tool 고립 리뷰어, 3계층 가이드 인용 검증 (`F-18`) |
| L2 | `internal/analyse` | 4 | 2,541 | 1 | 1,673 | 버전화 렌즈, 멀티모델 분석, Claim 검증, `rule_evidence` |
| L2 | `internal/plugins` | 9 | 5,263 | 6 | 3,040 | Stdio JSON-RPC 호스트, 3-Layer Guard, `tree_sha256`, `uiCards` |
| L2 | `internal/backup` | 4 | 2,624 | 1 | 1,865 | `VACUUM INTO` + `tar/zstd` + `age`, Tar-Slip 복원 검증, Drive OAuth |
| L2 | `internal/sync` | 5 | 3,124 | 1 | 1,313 | 39-Table RLS 검증, Postgres + S3 콘텐츠 해시 동기화 |
| L3 | `internal/engine` | 4 | 3,481 | 2 | 1,457 | A/B 인터리브 스케줄러, 슬롯 풀, 비용 상한, 플레이그라운드 |
| L3 | `internal/publish` | 3 | 3,621 | 1 | 1,780 | 벤더별 번들 패키징, `shareable` 전용 GitHub PR/Release, 라이브 점검 |
| L3 | `internal/tutorial` | 5 | 3,996 | 3 | 2,082 | 커밋 고정 Git 워크숍, 학습자 격리 채점, 실험→스텝 내보내기 |
| L4 | `internal/webui` | 1 | 16 | 0 | 0 | `//go:embed all:dist` 정적 SPA 자산 임베드 |
| L4 | `internal/api` | 11 | 12,054 | 4 | 4,406 | REST/WS 서버, `#code` 인증, CSP/Nonce, DTO & 계약 검증 |
| L4 | `cmd/zoorompt` | 3 | 3,739 | 1 | 1,175 | 엔트리포인트, DI 와이어링, CLI 서브커맨드, `doctor` |

---

## 3. 8 Surgical Maintainability Hotspots — 선택적 분할 후보

전체 아키텍처는 견고하지만, 비테스트 Go + Web 코드의 약 20%(**19,754 LOC**)가 **8개의 대형 파일**에 집중되어 있다. 이를 당장 일괄 리팩토링(Big-Bang Rewrite)하기보다는, **v2 기능을 해당 영역에 추가하는 시점에 맞춰 파일 단위로 점진 분할(Opportunistic Surgical Split)**하는 것이 가장 안전하다.

| # | 대상 파일 (Exact Path) | 실측 LOC | 비대화 원인 (Root Cause) | v2 트리거 시점 및 선택적 분할 계획 (Incremental Split Plan) |
|---|---|---:|---|---|
| **1** | `web/src/views/EditorPlaygroundView.tsx` | **3,310** | Welcome + CodeMirror Editor + Immediate Run Console + Playground A/B Runner + Test Case/Scenario 빌더가 단일 컴포넌트에 혼재 | **v2 UX 개선 및 위치 민감도 UI 추가 시 분할**: `WelcomeView.tsx`, `EditorStudioView.tsx`, `ImmediateRunConsole.tsx`, `PlaygroundABView.tsx`, `CaseScenarioBuilder.tsx`로 5분할 (상태는 기존 `workspaceReducer` 유지) |
| **2** | `web/src/styles/layout.css` | **3,022** | 셸 레이아웃, 에디터, 타임라인, 플러그인, 모달, 튜토리얼, 반응형 스타일이 단일 CSS 파일에 누적 | **v2 Semantic Zone Color & Theme 시스템 도입 시 분할**: `styles/shell.css`, `styles/editor-playground.css`, `styles/timeline-diff.css`, `styles/views.css`, `styles/modals.css`, `styles/zones.css`로 모듈화 (`main.tsx` 정적 import, Vite 단일 번들 유지) |
| **3** | `web/src/App.tsx` | **2,792** | WS 이벤트 핸들러, 모든 API 액션 핸들러, 단축키 바인딩, 모달 오케스트레이션, 셸 레이아웃이 집중 | **v2 Context-Aware Auto-Collapse & Theme 상태 추가 시 분할**: 커스텀 훅 `hooks/useWorkbenchActions.ts`, `hooks/useRealtimeStream.ts`, `hooks/useKeyboardShortcuts.ts`, `hooks/useThemeManager.ts`로 추출 |
| **4** | `web/src/api/schemas.ts` | **2,289** | 전체 REST/WS 도메인 Zod 스키마가 단일 파일에 집약 | **v2 Contract 확장(Theme, Placement, Academy, Contribution) 시 분할**: `schemas/core.ts`, `schemas/experiments.ts`, `schemas/plugins.ts`, `schemas/publish-tutorial.ts`, `schemas/index.ts` 배럴 재export (기존 import 경로 100% 호환) |
| **5** | `internal/plugins/host.go` | **2,198** | 프로세스 스폰/재시작, JSON-RPC 프레이밍, 리버스 RPC ACL, 레이트 리미터, `uiCards`/이벤트 디스패치가 단일 파일에 집중 | **v2 `theme` 확장점 & 호스트 중개 `storage-gdrive` 도입 시 분할**: `host_lifecycle.go`, `host_rpc.go`, `host_reverse_rpc.go`, `host_theme.go` (동일 `package plugins` 내 파일 분리, 공개 API 변경 0건) |
| **6** | `internal/api/handlers_extensions.go` | **2,184** | Plugins, Publish, Tutorials, Backup, Sync, Review, Analyse 핸들러가 하나의 확장 파일에 집중 | **v2 API 라우트(Theme, Academy, Level Test, Contribution) 추가 시 분할**: 도메인별 `handlers_plugins.go`, `handlers_publish.go`, `handlers_tutorials.go`, `handlers_backup_sync.go`, `handlers_academy.go`로 분리 |
| **7** | `internal/api/dto.go` | **2,175** | 전체 API 요청/응답 DTO와 변환 헬퍼가 단일 파일에 집중 | **v2 DTO 추가 시 분할**: `dto_projects.go`, `dto_experiments.go`, `dto_plugins.go`, `dto_tutorials.go`, `dto_v2.go`로 동일 `package api` 내 분리 |
| **8** | `web/src/views/PluginWorkbenchPanel.tsx` | **1,784** | 9종 플러그인 타입별 UI(Linter, Formatter, Reviewer, Snippet, GuidePack, Grader, Lens, Redactor, Storage)가 조건 분기로 집약 | **v2 Theme Plugin / Google Drive Plugin 패널 추가 시 분할**: `views/plugins/panels/` 디렉터리에 확장점별 서브패널(`ThemePluginPanel.tsx`, `StoragePluginPanel.tsx`, `LinterPanel.tsx` 등) 레지스트리 맵 도입 |

### 3.1 `go.mod` 정비 메모 (`go mod tidy`)

현재 루트 `go.mod`의 21개 `require` 항목 전체가 `// indirect`로 표기되어 있다(`filippo.io/age`, `github.com/coder/websocket`, `github.com/jackc/pgx/v5`, `github.com/oklog/ulid/v2`, `gopkg.in/yaml.v3`, `modernc.org/sqlite` 등 실제 직접 import 모듈 포함). 기능 변경 없는 독립 유지보수 커밋으로 **`go mod tidy`**를 1회 실행하여 직접 의존성 블록과 간접(`// indirect`) 블록을 명확히 분리하고, CI에 `go mod tidy` 드리프트 검사를 추가할 것을 권장한다.

### 3.2 v2 핵심 확장점 기술 통합 메모: CSP-Safe `theme` Plugin Extension Point

`internal/plugins/guard.go`의 `validExtensionPoints`는 현재 10종(`linter`, `reviewer`, `formatter`, `snippet`, `guidePack`, `grader`, `lens`, `storage`, `redactor`, `tutorialPack`)을 허용한다. v2에서 **`theme`** 확장점을 추가할 때 `N-10` / `RT-10` 보안을 유지하기 위한 핵심 규칙은 다음과 같다.

1. **Zero Raw CSS Injection**: 테마 플러그인은 임의의 `.css` 문자열, `<style>` 태그, `@import`, `url(...)`을 절대 반환하지 않는다. 오직 **선언적 JSON 토큰 매니페스트(`theme.json`)**만 허용한다.
2. **Zero-Process / Zero-Capability Execution**: `theme` 전용 플러그인은 `permissions.network.allowed == false`, `llmCalls.allowed == false`, `files.read/write == []`, `events == []`를 강제하여 별도 백그라운드 실행 권한 없이 정적 매니페스트 + `tree_sha256` 무결성 잠금만으로 로드할 수 있다.
3. **Allow-Listed CSS Custom Property Application**: 호스트 백엔드가 토큰 키(화이트리스트된 `--bg-*`, `--text-*`, `--border-*`, `--zone-*`, `--action-primary-*` 등)와 값 정규식(`oklch(...)` / `#RRGGBB` / `rgba(...)`, 세미콜론·`url(`·`expression(` 원천 차단) 및 **APCA/WCAG 대비 바닥값**을 검증한 뒤, 프런트엔드가 `document.documentElement.style.setProperty(...)` 또는 요청별 CSP nonce가 부여된 호스트 관리 `<style>`에 안전하게 주입한다.
4. **Security Token Immutability**: `--state-privacy-bg`, `--state-privacy-fg`, `--state-fail`, `--state-warn`, `--state-pass` 등 보안·신뢰 상태 토큰은 테마 플러그인이 덮어쓰지 못하도록 호스트에서 강제 제외(immutable)한다.

---

## 4. Monorepo & Multi-Repository Security Separation Strategy

### 4.1 OSS 단일 모노레포 유지 평가 (Why Keep Go Core + Web SPA in One OSS Monorepo)

v2에서 기능이 확장되더라도 **로컬 워크벤치 코어(Go + Web SPA + 계약 스키마 + 공식 플러그인 SDK + 레퍼런스 아카데미)**는 하나의 공개 오픈소스 모노레포(`zoorompt`)에 유지하는 것이 압도적으로 유리하다.

- **단일 CGO-Free 바이너리 (`N-06`, `D-03`, `D-21`)**: `internal/webui/dist/`의 `//go:embed all:dist` 빌드 파이프라인과 `diff -rq web/dist internal/webui/dist` CI 검증이 단일 커밋에서 원자적으로 보장된다.
- **Go↔TypeScript 계약 무결성 (`D-20`)**: `api/schema/contract.json`과 13종 골든 픽스처가 한 저장소에 공존하므로 API 변경 시 백엔드(`DisallowUnknownFields`)와 프런트엔드(`Zod .strict()`)가 동시에 테스트되어 와이어 드리프트가 원천 차단된다.
- **투명성 & 보안 감사 용이성**: 로컬 퍼스트 도구의 핵심 신뢰 자산은 "내 데이터가 외부로 새지 않는다"는 검증 가능성이다. 코어, 프록시, Egress 게이트, Web UI가 단일 OSS 저장소에 있어야 누구나 단일 `git tag` 기준으로 바이너리를 재현·감사할 수 있다.

#### 권장 v2 OSS 모노레포 디렉터리 진화 구조 (Incremental Workspace Layout)

기존 Go 모듈 경로(`github.com/0xmhha/zoorompt`)와 `internal/` 구조를 깨지 않으면서 v2 산출물을 수용하는 점진적 레이아웃:

```text
zoorompt/                              # Repo 1: Public OSS Monorepo (100% Offline-Capable)
├── cmd/zoorompt/                      # 단일 Go 바이너리 엔트리포인트 (현행 유지)
├── internal/                          # 19개 Go 내부 패키지 5계층 DAG (현행 유지)
├── migrations/                        # SQLite & Postgres Append-Only 스키마 (현행 유지)
├── apps/
│   ├── web/                           # 현행 web/에서 점진 이관 (빌드 결과는 internal/webui/dist/ 동기화)
│   └── desktop-electron/              # [선택] D-03 얇은 Electron 래퍼 (Go 바이너리 자식 프로세스 실행, 바인딩 0)
├── packages/
│   ├── contract/                      # api/schema/contract.json + 골든 픽스처 SSOT
│   └── plugin-sdk/                    # Stdio JSON-RPC 2.0 SDK (Python / TS / Go) + Theme Manifest Validator
├── plugins/                           # 공식 1st-Party 플러그인 (현행 examples/plugins/ 승격 포함)
│   ├── linter-python/                 # 기존 9종 레퍼런스 플러그인
│   ├── storage-gdrive/                # v2 호스트 중개형 암호화 Google Drive 백업 플러그인
│   └── theme-*/                       # v2 선언적 OKLCH 테마 플러그인 (예: theme-swiss-editorial, theme-high-contrast)
└── academies/                         # v2 선언적 커밋 고정 교육 커리큘럼 & 프롬프트 레벨 테스트 팩
    ├── anthropic-claude/
    ├── openai-codex/
    ├── google-gemini-antigravity/
    └── challenges/                    # AI 코딩 테스트형 프롬프트 레벨 테스트 스위트
```

> **이관 원칙**: `web/` → `apps/web/` 및 `api/schema/` → `packages/contract/` 이동은 v2.1 마일스톤에서 CI(`web-ci`, `Makefile`, `contract_test.go`)와 함께 단일 PR로 깔끔하게 전환하거나, 초기 v2 개발 중에는 기존 경로를 유지하고 신규 디렉터리(`packages/plugin-sdk`, `plugins/theme-*`, `academies/`)만 추가하여 머지 충돌을 최소화한다.

---

### 4.2 3-Repository Security Boundary Architecture (민감 데이터·클라우드 통제 평면 엄격 분리)

v2 로드맵에 **Opt-In 커뮤니티 결과 기여**, **집계 벤치마크 추천**, **암호화 실행 증명(Blockchain/Attestation) 기반 어뷰징 방지**, **CoffeeWithMe 후원 연동**, **서명된 공식 플러그인/아카데미 카탈로그**가 추가되면, **절대로 공개 OSS 저장소에 들어가서는 안 되는 민감 자산**(수집 파이프라인 내부 안티-시빌 휴리스틱, PII 재검역 규칙, 서명/KMS 키 인프라, 웹훅 시크릿 검증 로직, 운영 DB IaC)이 발생한다.

따라서 전체 제품 생태계를 **엄격한 3-Repository 보안 경계**로 분리한다.

| 저장소 (Repository) | 공개 여부 | 소유 책임 (Owned Assets & Planes) | 절대 포함 금지 항목 (Strict Exclusions) |
|---|---|---|---|
| **Repo 1: `zoorompt`** *(Public OSS Monorepo)* | **Public OSS** | 로컬 Go 코어(`cmd/`, `internal/`), Web SPA(`apps/web`), 선택적 `apps/desktop-electron`, `packages/contract`, `packages/plugin-sdk`, 공식 `plugins/`, 공개 `academies/`. **네트워크 0 상태에서도 100% 동작(`INF-14`).** | 운영 클라우드 비밀키, PII 격리 데이터, 안티-시빌 내부 탐지 임계치, 결제/후원 웹훅 시크릿, 원시 사용자 데이터(`N-07`) |
| **Repo 2: `zoorompt-cloud-private`** *(Private Cloud Control Plane)* | **Private** | ① Opt-In 기여 수집 API (`default: OFF` 클라이언트만 opt-in 전송)<br/>② 서버측 이중 PII 재마스킹(Re-Scrubbing) 및 격리 검역(Quarantine) 파이프라인<br/>③ 안티-시빌(Anti-Sybil)·스팸·조작 탐지 휴리스틱 및 레이트 리미팅<br/>④ 커뮤니티 벤치마크 집계·모델별 프롬프트 패턴 추천 랭킹 엔진<br/>⑤ 미래형 실행 증명(Cryptographic Proof-of-Execution / Blockchain Attestation) KMS·서명자 오케스트레이션<br/>⑥ CoffeeWithMe 후원 웹훅 검증 및 선택적 서포터 배지 발급<br/>⑦ 클라우드 Postgres / S3 / RLS IaC 및 보안 대응 런북 | 로컬 사용자의 `local-only` 원시 프롬프트/트레이스 (클라이언트 `internal/egress`가 원천 차단) |
| **Repo 3: `zoorompt-registry`** *(Public Signed Catalog)* | **Public Read-Only (Signed)** | 커밋 SHA(40-hex) 고정 공식/커뮤니티 플러그인, 테마 팩, 아카데미 커리큘럼, 프롬프트 레벨 테스트 챌린지 카탈로그. **Ed25519 매니페스트 서명(`publisher` + `signature`, `D-06` 예약 필드 활용)**, 공개키 투명성 로그, 서명된 폐기 목록(Revocation List, `F-49` Layer 2 연동). | 실행 바이너리 호스팅(소스 커밋 참조 전용), 비공개 서명 개인키, 사용자 텔레메트리 |

#### 3-Repository Trust Boundaries & Zero Mandatory Cloud Dependency

```mermaid
flowchart TD
    subgraph Machine["User Local Machine (100% Offline-Capable · Zero Mandatory Cloud)"]
        subgraph Repo1["Repo 1: zoorompt (Public OSS Binary + Embedded Web SPA)"]
            Core["Local Workbench Core\nSQLite WAL (40 Append-Only Tables) · CAS Blobs\nmacOS login.keychain-db (N-08)"]
            Guard["3-Layer Plugin Guard (F-49)\nLayer 1 Static Scan · Layer 2 Ed25519/Revocation · Layer 3 tree_sha256"]
            EgressGate["internal/egress (SINGLE Mandatory Gate)\nlocal-only: HARD BLOCK to Cloud\nredacted: Fail-Closed Redactor + INF-15 Scan\nOpt-In Contribution: default = OFF"]
        end
        LocalData[("Local Data Folder (0700, Outside Git)\nlocal-only / redacted / shareable")]
        Core --- LocalData
        Core --> Guard
        Core --> EgressGate
    end

    subgraph Repo3["Repo 3: zoorompt-registry (Public Signed Catalog · Optional Read-Only)"]
        Catalog["Signed catalog.json\nCommit-Pinned Plugins · Theme Packs\nAcademies · Level-Test Challenges"]
        Sig["Ed25519 Signatures + Public Key Log\nSigned Revocation List"]
        Catalog --- Sig
    end

    subgraph Repo2["Repo 2: zoorompt-cloud-private (Private Cloud Trust Plane · 100% Optional)"]
        Ingest["Opt-In Contribution Ingest API\nStrict Schema + Rate Limit"]
        Scrub["Server-Side PII Re-Scrubbing\n& Quarantine Queue"]
        AntiSybil["Anti-Sybil & Manipulation\nDetection Engine"]
        Rank["Community Benchmark Aggregation\n& Recommendation Engine"]
        Attest["Cryptographic Proof-of-Execution\n& Blockchain Attestation KMS/Signer"]
        Sponsor["CoffeeWithMe Webhook Verifier\n(Passive Link from Client · Zero Tracking)"]
        CloudDB[("Cloud Postgres (39 RLS Tables)\n& Aggregated Benchmark Store")]

        Ingest --> Scrub --> AntiSybil --> Rank --> CloudDB
        AntiSybil --> Attest
        Sponsor --> CloudDB
    end

    Guard -.->|"Optional Pull (Verify Ed25519 + 40-hex SHA)"| Catalog
    EgressGate -.->|"Explicit User Opt-In ONLY (shareable / redacted)\nNEVER local-only"| Ingest
    Rank -.->|"Optional Read-Only Aggregated Benchmarks"| EgressGate
    Core -.->|"Plain External Browser Link Only\n(Zero In-App Scripts/Trackers)"| Sponsor
```

**핵심 보안 불변식 (Non-Negotiable Separation Guarantees)**:
1. **Zero Mandatory Cloud Dependency (`INF-14`)**: Repo 2(`zoorompt-cloud-private`)와 Repo 3(`zoorompt-registry`)이 완전히 오프라인이거나 미설정이어도 Repo 1(`zoorompt`)의 Editor, Playground, Timeline, Playbook, 로컬 플러그인, 로컬 백업, 내장 워크숍은 100% 정상 동작한다.
2. **Strict Data-Class One-Way Valve**: `local-only` 데이터는 Repo 2의 어떤 엔드포인트로도 절대 송신되지 않는다(`internal/egress` 정책 계층에서 거부). Opt-In 기여는 **기본값 `OFF`**이며, 사용자가 항목 단위로 동의하고 `INF-15` 시크릿 스캔 및 (필요 시) `redactor` 통과 후 미리보기 확인을 마친 `shareable`/`redacted` 산출물만 송신된다.
3. **Zero-Tracking Sponsorship**: CoffeeWithMe 연동은 클라이언트 UI에 외부 스크립트·픽셀·iframe을 일절 로드하지 않으며(`CSP: default-src 'self'`), 일반 외부 링크 이동과 Repo 2의 비동기 웹훅 검증으로 완전히 격리한다.

---

### 4.3 Google Drive Plugin Security Architecture (`N-08` & `D-10b` 보존 설계)

#### 아키텍처 충돌 지점 (The Core Tension)
현행 코드에는 `internal/backup/drive.go`에 Google Drive v3 업로드 및 OAuth2 `drive.file` 리프레시 로직이 코어에 내장되어 있다. v2 비전은 Google Drive 연동을 **선택적 플러그인(`plugins/storage-gdrive`)**으로 제공하길 원하지만, 이를 단순한 네트워크 허용 서드파티 플러그인으로 구현하면 두 가지 핵심 결정이 정면 충돌한다.
- **`D-10e` 충돌**: `local-only` 데이터를 다루는 플러그인은 **네트워크 권한을 가질 수 없다**.
- **`N-08` 충돌**: 플러그인 프로세스는 OAuth `refresh_token`, `client_secret`, API 키를 환경변수·디스크·메모리로 절대 전달받아서는 안 된다.

#### 해결 아키텍처: **호스트 암호화 + 호스트 중개 OAuth 스토리지 플러그인 (Host-Encrypted, Host-Brokered Storage Plugin)**

```mermaid
sequenceDiagram
    autonumber
    participant User as Author (UI / CLI)
    participant Backup as Host: internal/backup<br/>(VACUUM INTO + age)
    participant Keychain as Host: internal/secrets<br/>(login.keychain-db)
    participant Egress as Host: internal/egress<br/>(TLS 1.2+ · Redirect Refused)
    participant Plugin as Plugin: storage-gdrive<br/>(Stdio JSON-RPC · Zero Secrets)
    participant GDrive as Google Drive API v3<br/>(scope: drive.file)

    User->>Backup: Trigger Encrypted Backup to Google Drive
    Backup->>Keychain: Fetch non-synced age public recipient (N-08)
    Backup->>Backup: VACUUM INTO -> tar/zstd -> filippo.io/age Encrypt (D-10b)<br/>Verify AgeHeaderPrefix ("age-encryption.org/v1\n")
    Note over Backup,Plugin: Plaintext NEVER leaves Host.<br/>Only opaque .age ciphertext digest & metadata cross RPC.
    Backup->>Plugin: storage/prepareUpload {archiveSha256, sizeBytes, targetFolderId}
    Plugin-->>Backup: UploadPlan {provider: "gdrive", endpoint, multipartMeta, scope: "drive.file"}
    Backup->>Egress: Authorize(PurposeBackup, DataClassEncryptedCiphertext, endpoint)
    Egress->>Keychain: Load DriveOAuthConfig (refresh_token/client_secret stays in Host)
    Egress->>GDrive: (If expired) Refresh OAuth2 access_token via oauth2.googleapis.com
    Egress->>GDrive: Multipart Upload of .age Ciphertext Stream (Redirects Refused)
    GDrive-->>Egress: 200 OK {fileId, md5Checksum, size}
    Egress-->>Backup: Audited UploadReceipt (logged in local audit table)
    Backup->>Plugin: storage/finalizeReceipt {fileId, archiveSha256}
    Plugin-->>User: Declarative uiCards (Backup Status, Remote ID, Restore Checksum)
```

| 보안 속성 | 구현 메커니즘 | 보존되는 불변식 |
|---|---|---|
| **평문 노출 0 (`D-10b`, `D-10e`)** | 호스트(`internal/backup`)가 `VACUUM INTO` + `tar/zstd` + `filippo.io/age` 암호화를 완료하고 `AgeHeaderPrefix`를 검증한 **암호문(Ciphertext)만** 취급. 복호화 개인키는 비동기 `login.keychain-db`와 복구 코드에만 존재. | `D-10b`, `D-10e`, `N-02` |
| **토큰 격리 (`N-08`)** | `DriveOAuthConfig`(`accessToken`, `refreshToken`, `clientSecret`)는 호스트 Keychain에만 저장. `storage-gdrive` 플러그인은 업로드 메타데이터/폴더 구조·UI 카드(`uiCards`)·복원 목록 매핑만 수행하며, 실제 HTTPS 전송 및 Bearer 헤더 주입은 **호스트 `internal/egress`가 대리 수행(Host-Brokered)**한다. | `N-08`, `D-10e`, `F-49` |
| **최소 권한 OAuth 범위** | Google OAuth 범위는 `zoorompt`가 생성한 암호화 백업 파일에만 접근 가능한 **`https://www.googleapis.com/auth/drive.file`**로 엄격히 제한(`internal/backup/drive.go` 준용). | 최소 권한 원칙 |
| **네트워크·리다이렉트 차단** | 모든 업로드/토큰 갱신은 HTTPS TLS 1.2+ 강제, HTTP 리다이렉트 거부(`ErrDriveRedirectRefused`), 로컬 `audit` 테이블 기록. 플러그인 프로세스 자체의 `permissions.network.allowed`는 **`false`**로 유지 가능! | `N-02`, `D-10e` |

---

## 5. Summary of Architectural Readiness for v2 Pillars

| v2 전략 축 (v2 Pillar) | 현행 코어 기반 | 필요한 작업 유형 | 비고 |
|---|---|---|---|
| **1. Placement/Position Impact Debugging** | `internal/diff/changeunits.go` (3-Pass 단어/문장 Diff) | **Additive Module** (`internal/diff/placement.go` + `internal/analyse/position.go`) | 기존 `change_unit` 보존, 위치 변위(`move`/상·중·하 구간 이동) 및 섹션별 Ablation 감도 추가 |
| **2. Remix-Style Workbench + Theme Plugins** | `UnifiedNavRail` + `PluginWorkbenchPanel` + `internal/plugins` | **Additive Extension Point** (`"theme"` in `guard.go` + JSON 토큰 검증) | CSP `default-src 'self'` & nonce 100% 유지, raw CSS 금지 |
| **3. Local-First + Google Drive Plugin** | `internal/backup/drive.go` + `examples/plugins/storage-python` | **Host-Brokered Bridge** (`plugins/storage-gdrive`) | 호스트 `age` 선암호화 + 호스트 OAuth 대리 전송으로 `N-08`/`D-10b`/`D-10e` 완벽 보존 |
| **4. Opt-In Contribution (`default: OFF`)** | `internal/egress` + `INF-15` scanner + `redactor` | **New Egress Purpose** (`PurposeContribute`, default OFF) + Repo 2 Ingest | `local-only` 하드 블록, 전송 전 페이로드 미리보기 필수 |
| **5. CoffeeWithMe Sponsorship** | `DESIGN.md` 무추적 로컬 UI | **Passive External Link** + Repo 2 Webhook | 외부 스크립트·트래커 0, `CSP` 변경 0 |
| **6. Community Benchmarks & Recommendations** | `rule_evidence` (`002_rule_evidence.sql`) + `claim` | **Read-Only Feed Adapter** (Repo 2 → Local) | 로컬 실험 근거와 커뮤니티 집계 근거를 시각적으로 명확히 구분 |
| **7. Cryptographic Proof-of-Execution (Future)** | Content-Addressed SHA-256 (`prompt_version`, `run`, `blobs`) | **Signed Attestation Envelope** (Repo 2 KMS + 선택적 온체인 앵커링) | 기존 불변 해시 체인이 그대로 증명 기반(substrate)으로 작동 |
| **8. AI Client Education Hub & 9. Level Test Arena** | `internal/tutorial` + `internal/grade` (`run_kind = tutorial`) | **Curricula Pack (`academies/`) + Challenge Scorer** | 기존 `D-15` 격리 실행·`mcp_servers` 차단·`N-05` 비용 상한 그대로 재사용 |
