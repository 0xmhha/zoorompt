# zoorompt 아키텍처 심층 설계 문서

> **기준 스펙**: `docs/specs/` ([00-decisions.md](../specs/00-decisions.md), [01-requirements.md](../specs/01-requirements.md), [02-design.md](../specs/02-design.md), [03-plan.md](../specs/03-plan.md), [04-plugin-api.md](../specs/04-plugin-api.md), [05-api-contract.md](../specs/05-api-contract.md), [06-security-matrix-and-redteam.md](../specs/06-security-matrix-and-redteam.md))
> **적용 범위**: 확정 결정 `D-01`–`D-18` (Phase 0 Spikes A–E 실측 완료, `Q-03` 종료, `Q-04` Phase 4 전 확정) · 유즈케이스 `UC-01`–`UC-09` · 기능 `F-01`–`F-49` · 비기능/보안 `N-01`–`N-12`
> **연관 문서**: [zoorompt-diagrams.md](zoorompt-diagrams.md) · [remix-architecture-analysis.md](remix-architecture-analysis.md) · [remix-diagrams.md](remix-diagrams.md) · [remix-vs-zoorompt-comparison.md](remix-vs-zoorompt-comparison.md)
> **목적**: Remix IDE의 6단계 개발자 워크벤치(`a` 작성 → `b` 실행 → `c` 디버깅 → `d` 플러그인 → `e` 배포/실검증 → `f` 교육) 구조를 계승하되, **비결정론적 LLM 프롬프트·스킬의 과학적 인과 측정**과 **로컬 기밀 보호·CISO 심층 방어**를 만족하는 `zoorompt`의 전체 시스템 아키텍처와 18개 내부 모듈의 설계 원리를 문서화합니다.

---

## 1. Executive Summary: 왜 이 아키텍처인가?

LLM은 동일한 의미라도 문장 순서, 표현, 포맷, 줄바꿈, 숨은 시스템 프롬프트, 번들 스킬, 작업 경로(`cwd`)와 세션 컨텍스트 누적에 따라 결과가 달라집니다(`R1`–`R11`). 반면 스마트 컨트랙트 IDE인 Remix는 결정론적 EVM과 브라우저 인프로세스 플러그인을 전제로 합니다.

따라서 `zoorompt`는 Remix의 완성된 IDE 라이프사이클 UX를 선별 채택하되, 런타임·격리·영속성·보안 계층을 **로컬 우선 단일 CGO-free Go 바이너리 + API 전용 React 워크벤치 + OS 자식 프로세스 격리 + 단일 Egress 관문**으로 재설계했습니다(`D-03`, `D-06`, `D-07`, `D-10a`–`D-15`).

### 5대 아키텍처 불변 원칙

| 원칙 | 핵심 메커니즘 | 근거 스펙 |
|---|---|---|
| **1. 실험 격리와 과학적 인과성** | Run당 새 OS 자식 프로세스, 빈 `env`, 고정 `slot-k/home·work`, `--no-session-persistence`, `system/init` Allow-list & `answered_models` 검증, `(i+r)%2` A/B 교차, 탐색(`exploratory`)·학습(`tutorial`)과 정식 실험(`experiment`)의 Verdict 완전 분리 | `R1`, `R2`, `D-04`, `D-09`, `D-13`, `F-05`–`F-12` |
| **2. 불변 원시 자산과 단방향 기밀 래티스** | **39개 순수 Append-only 테이블**(`D-18`, 코어 행 `UPDATE` 0건, SQLite + Postgres 이중 방언)과 Content-Addressed Blobs. 글로벌 콘텐츠 해시 ID에 프로젝트 멤버십과 `version_floor`를 결합해 `shareable < redacted < local-only` 유효 등급을 동적 산출 | `R6`, `R9`, `D-07`, `D-10f`, `D-18`, `N-04` |
| **3. Zero-Secret & 단일 Egress 관문** | 모든 비밀키는 비동기화 로컬 로그인 Keychain(`N-08`). 프록시 전달·LLM 호출·플러그인 대리 호출·GitHub 배포·Drive API·클라우드 RLS 검사까지 예외 없이 `internal/egress` 통과 및 전수 `audit` 기록 | `D-10a`–`D-10e`, `D-12`, `N-01`, `N-02`, `N-08` |
| **4. Candidate-Only 무오염 워크플로우** | 린터·포매터·리뷰어·렌즈 분석 제안 어느 것도 원본 프롬프트를 인플레이스로 덮어쓰지 않고, 정적 보안 스캔(`N-11`) 후 새 불변 `prompt_version` 후보로 생성해 A/B 실험으로 검증 | `R11`, `F-23`, `F-33`, `N-11` |
| **5. 6단계 IDE 라이프사이클 + CISO 심층 방어** | 작성·검증(`a`), 빠른 실행·컨텍스트 원장(`b`), 시각 의사결정 디버거·동기화 Diff(`c`), 3계층 보안 가드 플러그인(`d`), `shareable` 전용 GitHub 배포·옵트인 실검증(`e`), 모델별 워크샵(`f`)을 1회용 인증·엄격 CSP·샌드박스 iframe·논스-격리 추론으로 방어 | `D-11`, `D-14`, `D-15`, `F-37`–`F-49`, `N-10`–`N-12` |

### 프로젝트 문서 및 저장소 지도

| 경로 | 역할 | 핵심 내용 |
|---|---|---|
| `docs/specs/00-decisions.md` | 의사결정 로그 (SSOT) | 승인 결정 `D-01`–`D-18` (전원 승인, 미결 없음) |
| `docs/specs/01-requirements.md` | 요구사항 및 유즈케이스 명세 | 액터 4종, `UC-01`–`UC-09`, `F-01`–`F-49`, `N-01`–`N-12`, 추적성 매트릭스 |
| `docs/specs/02-design.md` | 핵심 상세 설계 | 18개 Go 패키지, 로컬/UI 보안, 격리 러너, 컨텍스트 원장, 39테이블(Append-only), Egress·위협 모델, §18 UI/UX |
| `docs/specs/03-plan.md` | 단계별 구현 계획 | Phase 0–7 로드맵, Empirical Spikes A–F, TDD·이중 SQL CI 가드레일 |
| `docs/specs/04-plugin-api.md` | 플러그인 프로토콜 명세 | 매니페스트, 3계층 보안 가드, JSON-RPC 2.0 stdio, Extension Point, `uiCards[]` |
| `docs/specs/05-api-contract.md` | HTTP/WS API 계약 | 1회용 `#code` 교환, 71개 REST/10개 WS 스키마, 블라인드 마스킹, Go↔TS Zod 단일 스키마 (`D-11`) |
| `docs/specs/06-security-matrix-and-redteam.md` | 보안 진리표 & 레드팀 | 24행 `egress` 전수 진리표 + `RT-01`–`RT-12` CISO 레드팀 검증 시나리오 |
| `docs/specs/07-ast-xbar-and-logic-audit.md` | AST · X-bar 논리 검증 | 전 문서 AST 파싱, X-bar Theory 8대 투사(`XP`) 정형화 및 논리 오류 10건(`LE-01`–`LE-10`) 감사 |
| `docs/specs/08-features-and-ux-spec.md` | 비전 · 기능 · UX 명세 | 제품 비전·목적, `F-01`–`F-49`/`N-01`–`N-12`·UX 전수 명세, 미언급 추론 기능(`INF-01`–`INF-16`) 제안표 |
| `docs/specs/09-ui-ux-design-and-benchmarks.md` | UI/UX 벤치마크 & 최종 프리뷰 | Remix·VS Code·LangSmith·DevTools·Promptfoo 벤치마킹, 최종 6종 프리뷰 & 인터랙티브 프로토타입 (`PRODUCT.md`, `DESIGN.md`) |
| `docs/specs/10-senior-design-craft-review.md` | 시니어 UI/UX 크래프트 기준 | 10대 영역 42항목 크래프트 체크리스트(OKLCH·APCA·모노크롬 CTA), 확정 `C-2` 발자국 브랜드 & 6+1 축소/확장 쉘 규격 |
| `testdata/fixtures/` | 익명 수작업 골든 픽스처 (`N-07`) | 한/영 Change Unit, 트레이스 타임라인, 컨텍스트 세그먼트, 레드팀 보안 픽스처 |
| `docs/diagrams/zoorompt-diagrams.md` | 시각 다이어그램 총괄 | Level 1–3, Module A–G(39테이블 ERD), State 4종, `UC-01`–`UC-09`, Sequence 8종 |
| `cmd/zoorompt/`, `internal/*` | 단일 CGO-free Go 코어 | CLI + 로컬 HTTP/WS 서버 + 18개 도메인·인프라 패키지 + 임베디드 웹 번들 |
| `migrations/{sqlite,postgres}/` | 이중 방언 SQL 마이그레이션 | SQLite(`modernc.org/sqlite`)와 Postgres(`jackc/pgx`) 동일 스키마 CI 검증 |
| `web/`, `desktop/` | 로컬 웹 UI 및 얇은 Electron 쉘 | Vite + React + CodeMirror 6 + typed reducers + Zod + pnpm (`D-11`), 무바인딩 API 전용 |
| `examples/plugins/` | 참조 플러그인 모음 | Python 린터(`F-29`), 토큰/호환성 린터(`F-37`), `redactor`, `storage` 등 Conformance 검증용 |

---

## 2. 전체 시스템 계층 및 18개 Go 내부 패키지 구조

`zoorompt`는 **단일 CGO-free Go 바이너리(`N-06`)** 내부에 18개 `internal/` 패키지를 수직 계층화하고, 외부 에이전트 CLI와 외부 플러그인을 모두 **OS 자식 프로세스 경계 밖**으로 밀어내는 구조를 취합니다.

### Diagram 1: zoorompt 5-Layer 전체 시스템 아키텍처

```mermaid
flowchart TB
    subgraph L1["Layer 1: Presentation Workbench & Sandboxed UI (React + Vite + CodeMirror 6, D-03, D-11)"]
        EdUI["Prompt/Skill Editor & Synchronized v1-v2 Diff Studio (F-03, F-14, F-37)"]
        DbgUI["Playground · Visual Decision Timeline Debugger · Context Inspector (F-38, F-40, F-47)"]
        RevUI["Verdicts · Blind Vote · Layered Guides · Lens/Claims · Search (F-11..F-24)"]
        ExtUI["Declarative Plugin uiCards[] · GitHub Release · Tutorials (F-41..F-46)"]
        ArtFrame["Opaque iframe sandbox (HTML/SVG 산출물 격리 미리보기, N-10)"]
    end

    subgraph L2["Layer 2: Local API Security Boundary (127.0.0.1:random, N-03, N-10, D-18)"]
        APIGate["internal/api (REST + WS, 1회용 #code 교환, Host/Origin/Sec-Fetch-Site, 엄격 CSP default-src 'self', No CORS)"]
    end

    subgraph L3["Layer 3: Authoring, Workflow & Lifecycle Orchestration (Go Core)"]
        DiffPkg["internal/diff (Manifest SHA-256, 임포트 검증 F-37, 3-Pass Change Unit, 동기화 Diff)"]
        EngPkg["internal/engine (정식 A/B 실험 & Playground[D-13], 교차 스케줄러, 슬롯 풀, 시나리오 재생, 비용 상한)"]
        RevPkg["internal/review (3계층 가이드 조합, 격리 무도구 리뷰, 인용 검증, 프로젝트별 캐시)"]
        AnaPkg["internal/analyse (버전별 Lens, Loopback local-only 분석, Claim, 보안 스캔 제안)"]
        PubPkg["internal/publish (D-14: 크로스벤더 패키징, shareable 전용 GitHub 릴리스, 읽기전용/옵트인 실클라이언트 검사)"]
        TutPkg["internal/tutorial (D-15: 모델별 비신뢰 Git 워크샵, 격리 자동 채점, 플레이북 내보내기)"]
    end

    subgraph L4["Layer 4: Execution, Context Capture, Trace, Grading & Plugin Runtime"]
        RunPkg["internal/runners (신뢰 코어 Runner: ClaudeCode, ClaudeAPI, Ollama Ph4, OpenAI/Codex/Agy Ph7)"]
        CapPkg["internal/capture (127.0.0.1 하드닝 프록시: 턴별 컨텍스트 원장 F-47, 아웃바운드 키 주입 D-18)"]
        TrPkg["internal/trace (6종 trace_step 시각 타임라인, 9종 behaviour_event, cleaned_trace, 분기점 탐지)"]
        GrdPkg["internal/grade (file/regex/behaviour/논스-격리 무도구 llm/plugin 채점, 9-4 규칙, Fisher 검정)"]
        PlgPkg["internal/plugins (stdio JSON-RPC, Install Guard & tree_sha256 F-49, Data-Class 재시작, redactor)"]
    end

    subgraph L5["Layer 5: Persistence, Single Egress Gate, Backup, Sync & OS Abstraction"]
        StrPkg["internal/store (순수 Append-only 39테이블 SQLite/Postgres D-18 + Content-Addressed Blobs)"]
        EgrPkg["internal/egress (단일 네트워크 관문: Send/Authorize, Loopback Dial Hook, Redactor, Audit)"]
        BkpPkg["internal/backup (VACUUM INTO + zstd + 로컬 age 암호화 + Tar-Slip 방어 복원 검증)"]
        SynPkg["internal/sync (egress 경유 Postgres RLS 전수 검사 + S3 Content-Hash 동기화)"]
        SecPkg["internal/secrets (비동기화 로컬 로그인 Keychain) & internal/osx (darwin 격리·마운트·경로 인터페이스)"]
    end

    subgraph ExternalProc["Isolated Subprocesses & External Boundaries"]
        SlotProc["Slot-k CLI 자식 프로세스 (빈 env, 더미 키, --no-session-persistence)"]
        PlugProc["외부 stdio 플러그인 프로세스 (rlimit, sandbox-exec, state/data_class)"]
        LiveCli["실사용 로컬 Agent Client (F-44, slot-k와 물리 분리)"]
        NetExt["외부 LLM API · Loopback Ollama · GitHub · iCloud/Drive · Supabase PG+S3"]
    end

    L1 --> ArtFrame
    L1 <-->|"HTTP + WS (2s auth)"| L2
    L2 <--> L3
    L3 <--> L4
    L3 --> L5
    L4 --> L5
    RunPkg --> SlotProc
    SlotProc -->|"ANTHROPIC_BASE_URL"| CapPkg
    CapPkg --> EgrPkg
    PlgPkg <-->|"Content-Length stdio"| PlugProc
    PubPkg -.->|"읽기전용 확인 / 옵트인 설치"| LiveCli
    EgrPkg --> NetExt
```

### 모듈 분류 및 핵심 책임

#### A. 진입점, UI, 배포 쉘 및 데이터 저장 구조

| 구성 요소 | 기술/규격 | 핵심 책임 |
|---|---|---|
| `cmd/zoorompt/` | CGO-free Go 단일 바이너리 (`CGO_ENABLED=0`, `N-06`) | CLI 서브커맨드(`import`, `run`, `status`, `verdict`, `context`), 로컬 HTTP/WS 서버 기동, `go:embed` 정적 웹 번들 서빙, `git rev-parse` 데이터 폴더 거부 검사(`N-07`) |
| `web/` | Vite + React + CodeMirror 6(`@codemirror/merge`) + typed reducers + Zod + pnpm (`D-11`) | API 전용 워크벤치 UI. 쉘 종속 바인딩 없음(`D-03`). 단일 OpenAPI/JSON Schema 원천 + Go↔TS 계약 골든 테스트로 REST/WS 타입 일치 보장 |
| `desktop/` (Phase 7) | 얇은 Electron 래퍼 (`D-03`) | `zoorompt` Go 바이너리를 자식 프로세스로 실행하고 `<data>/session.json`(0600)을 직접 읽어 `http://127.0.0.1:{port}` 로드(URL fragment 불필요) |
| 로컬 데이터 폴더 | `~/Library/Application Support/zoorompt/` (`0700`) | `zoorompt.db`, `blobs/<2hex>/<sha256>`, `runs/slot-k/`, `runs/<run_id>/`, `plugins/<id>/state/<data_class>/`, `logs/`, `session.json`(`0600`). 절대 git 저장소 내부 배치 금지(`N-07`) |

#### B. 18개 Go 내부 패키지 (`internal/*`) 책임 매트릭스

| 계층 | 패키지 | 핵심 책임 | 주요 소유 테이블 / 산출물 | 도입 Phase |
|---|---|---|---|---|
| **Interface** | `internal/api` | `127.0.0.1` REST+WS, 1회용 인증 교환, `Host`/`Origin`/`Sec-Fetch-Site`·CSP 헤더, 서버 마스킹 블라인드 투표(`F-13`), Export(`F-15`), 샌드박스 아티팩트 서빙 | `vote`, `session.json` | 1, 2 |
| **Workflow** | `internal/diff` | 바이트 원형 Manifest SHA-256(`F-01`), Phase 1 임포트 구조 검증(`F-37`), 3-Pass Change Unit(`F-02`), 동기화 v1↔v2 비교 번들(`F-14`) | `prompt_version`, `change`, `change_unit`, `sentence` | 1, 2 |
| **Workflow** | `internal/engine` | 정식 A/B 실험(`F-09`)·Playground(`F-38`, `D-13`)·시나리오 재생(`F-39`), `(i+r)%2` 교차, `slot-k` 풀, 비용 상한, 프로세스 그룹 취소 | `environment`, `experiment`, `experiment_case`, `scenario`, `run` | 1, 2 |
| **Workflow** | `internal/review` | 3계층 가이드 조합(`F-16`), 격리 무도구 리뷰 세션(`F-18`), 원문 인용 검증(`uncited`, `F-17`), 프로젝트별 캐시(`F-19`) | `guide_entry`, `guide_set`, `review`, `review_finding` | 3 |
| **Workflow** | `internal/analyse` | 버전별 데이터 기반 `lens`(`F-20`), Loopback 전용 `local-only` 분석(`F-21`), `claim` 검증(`F-22`), 보안 스캔 후보 제안(`F-23`) | `lens`, `analysis`, `claim`, `version_floor` | 4 |
| **Workflow** | `internal/publish` | 크로스벤더 패키징(`F-42`), `shareable` 전용 GitHub PR/Tag/Release(`F-43`), 실 Agent Client 읽기전용 확인 및 옵트인 설치/스모크 테스트(`F-44`, `D-14`) | `release`, `deployment_smoke_test` | 5, 7 |
| **Workflow** | `internal/tutorial` | 40-hex 커밋 고정 모델별 Git 워크샵 로더(`F-45`), 비신뢰 워크샵 가드, 격리 자동 채점(`run_kind=tutorial`), `shareable` 실험 플레이북 내보내기(`F-46`, `D-15`) | `tutorial_progress` | 7 |
| **Execution** | `internal/runners` | 신뢰 코어 `Runner` 인터페이스(`F-32`): Claude Code/API(Ph1), 로컬 Loopback Ollama(Ph4, `F-48`), OpenAI/ChatGPT·Codex·Antigravity(Ph7, `F-36`, `F-48`) | `run_artifact` (raw trace, reply, files, loaded_list) | 1, 4, 7 |
| **Execution** | `internal/capture` | `127.0.0.1` 스트리밍 프록시: 256-bit 경로 비밀키, 아웃바운드 실제 키 주입(`D-18`), `egress` 경유, 턴별 세션 컨텍스트 원장 기록(`F-06`, `F-47`) | `run_context_turn`, `run_artifact` (`system_prompt`, `tools_schema`, `context_payload`) | 1 |
| **Execution** | `internal/trace` | `cleaned_trace` 생성, **6종 `trace_step`**(시각 의사결정 타임라인), **9종 `behaviour_event`**, `env_failed` 판정, Arm A/B 최초 분기점 탐지(`F-12`, `F-40`) | `trace_step`, `behaviour_event`, `run_artifact` (`cleaned_trace`) | 1, 2 |
| **Execution** | `internal/grade` | `claude plugin eval` 임포트(`F-04`), 5종 Grader(논스-격리 무도구 `llm` 포함, `N-11`), 9-4 규칙, 양측 Fisher 정확검정(`F-11`) | `case`, `grader_result`, `verdict` | 1 |
| **Extension** | `internal/plugins` | stdio JSON-RPC 2.0 호스트, 3계층 보안 가드(Install Guard·Trust Tiers·스폰 전 `tree_sha256`, `F-49`), Data-Class 재시작(`D-10e`), `redactor`(`D-12`), `uiCards[]`(`F-41`) | `plugin`, `plugin_event`, `plugin_review` | 3, 4 |
| **Infra** | `internal/store` | 39테이블 순수 Append-only SQLite + Postgres 저장소(`D-18`), 원자적 Blob 저장소(`blobs/<2hex>/<sha256>`), 동적 유효 Data Class 산출(`D-10f`) | `project`, `project_prompt`, `project_case`, `project_scenario`, `version_lineage`, `*_event`, 전체 영속 계층 | 1 |
| **Infra** | `internal/egress` | **단일 네트워크 관문**: `egress.Send` + `egress.Authorize`, `D-10a`–`D-10d`/`D-12`/`D-14` 규칙 테이블, Loopback Dial Hook, `redactor` 연계, 전수 감사 로그 | `audit` | 1 |
| **Infra** | `internal/backup` | `VACUUM INTO` 스냅샷, 증분 Blob, `tar`+`zstd`+로컬 `age` 암호화, iCloud/Drive/`storage` 플러그인, `D-10b` 동의, Tar-Slip 방어 필수 복원 테스트(`F-26`, `N-12`) | 암호화 아카이브, 복원 검증 기록 | 5 |
| **Infra** | `internal/sync` | `egress` 경유 Postgres `pg_class.relrowsecurity` 전수 검사(38테이블, `audit` 제외), `local-only` 전량 배제, `redacted` Fail-Closed 동기화 + S3 Blob(`F-27`, `D-07`) | 원격 Postgres & S3 | 6 |
| **Infra** | `internal/secrets` | 비동기화 로컬 로그인 Keychain(`login.keychain-db`) 래퍼 — API 키, GitHub 토큰, 클라우드·Drive 자격증명, `age` 개인키(`N-08`, `D-10b`, Spike D) | OS Keychain | 1 |
| **Infra** | `internal/osx` | OS 추상화 인터페이스(`darwin` 우선, `D-08`): Keychain, 원격 마운트(`MNT_LOCAL==0`)·클라우드 폴더·심링크 감지, `0700`/`0600`, 정규 경로 격리(`N-12`), `sandbox-exec` | OS 어댑터 계층 | 1 |

---

## 3. 핵심 서브시스템 심층 설계 (모듈별 상세 분해)

### 3.1 로컬 API 보안 경계, UI 쉘 & 부팅 라이프사이클 (`internal/api`, `web/`)

브라우저로 로컬 데몬에 접속하는 아키텍처는 **DNS 리바인딩, 타 탭 CSRF, URL/argv 토큰 탈취, LLM 출력물 기반 Stored XSS**에 노출되기 쉽습니다. `zoorompt`는 이를 코어 HTTP 계층에서 차단합니다(`N-03`, `N-10`, `D-11`, `D-18`):

1. **엄격 바인딩과 1회용 인증 교환 (`D-18`)**:
   - 서버는 `127.0.0.1:<random>`에만 바인딩합니다(`0.0.0.0` 및 `localhost` 금지).
   - 브라우저 실행 시 장기 세션 토큰을 URL/argv에 직접 노출하지 않고, 30초 TTL의 1회용 `#code`를 `POST /api/auth/exchange`로 교환해 `HttpOnly; SameSite=Strict` 세션 쿠키(또는 단기 메모리 토큰)와 1회용 WebSocket 티켓을 발급한 뒤 즉시 fragment를 제거합니다. Electron 쉘(Phase 7)은 `session.json`(`0600`)을 직접 읽습니다.
2. **요청·헤더 불변 검증**:
   - 모든 HTTP 요청에서 `Host == 127.0.0.1:{port}`, `Origin == http://127.0.0.1:{port}`(존재 시), 상태 변경 요청의 `Sec-Fetch-Site == same-origin`을 강제하며, CORS 헤더는 절대 전송하지 않습니다.
   - 모든 응답에 `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`을 강제하여 브라우저가 `internal/egress`를 우회해 외부 리소스(원격 이미지 등)를 요청하는 경로를 차단합니다(`N-01`, `F-41`).
3. **비신뢰 LLM 산출물의 샌드박스 렌더링 (`N-10`)**:
   - LLM 응답, 트레이스, 컨텍스트 페이로드는 순수 텍스트 또는 허용 목록 기반 정제 Markdown으로만 렌더링합니다.
   - 에이전트가 생성한 `output.html`/SVG 등의 파일 미리보기는 반드시 `allow-same-origin`과 `allow-scripts`가 제거된 불투명 `<iframe sandbox>`에서만 표시하며, 원본 다운로드 엔드포인트는 `Content-Disposition: attachment`를 부여합니다.
4. **프론트엔드 스택 (`D-11`)**:
   - 마크다운·`SKILL.md` 편집에 최적화된 **CodeMirror 6 + `@codemirror/merge`**(`MergeView`, `unifiedMergeView`)를 채택해 `go:embed` 바이너리 크기(`N-06`)와 `default-src 'self'` CSP 호환성을 동시에 확보합니다.
   - UI 상태는 판별 유니온 기반 **typed reducer**를 기본으로 하며(복잡한 단일 라이프사이클이 생길 때만 국소적으로 XState v5 검토), HTTP/WS 경계는 단일 OpenAPI/JSON Schema 원천 + **Zod** + Go↔TS 계약 골든 테스트로 검증합니다.

#### Diagram 2: 로컬 서버 보안 핸드셰이크, UI 부팅 및 샌드박스 아티팩트 렌더링 시퀀스

```mermaid
sequenceDiagram
    participant Bin as zoorompt Go 바이너리
    participant API as internal/api (127.0.0.1:port)
    participant UI as React Workbench UI (CodeMirror 6)
    participant Frame as Opaque iframe sandbox

    Bin->>Bin: git rev-parse 거부 확인(N-07) + 256-bit 비밀키 + 1회용 30s code 생성
    Bin->>UI: http://127.0.0.1:{port}/#code={oneTimeCode} 오픈 (Electron은 session.json 직독)
    UI->>UI: fragment 추출 -> history.replaceState로 URL 즉시 제거

    UI->>API: POST /api/auth/exchange (Host / Origin / Sec-Fetch-Site 엄격 검증)
    API->>API: 1회용 code 즉시 소비 + 엄격 CSP / nosniff / no-store 헤더
    API-->>UI: Set-Cookie (HttpOnly, SameSite=Strict) + 1회용 WS ticket

    UI->>API: WebSocket 연결 -> 2초 내 WS ticket 전송
    API-->>UI: auth_ok (실시간 스트리밍 활성화)

    UI->>API: GET /api/runs/{id}/artifacts/output.html
    API-->>UI: Blob 응답 (nosniff, attachment / sandbox용 콘텐츠)
    UI->>Frame: srcdoc 격리 렌더링 (allow-same-origin 금지 -> 쿠키·API 접근 원천 차단)
```

---

### 3.2 프롬프트 버전, 구조 검증, 3-Pass Change Unit & 동기화 v1↔v2 Diff (`internal/diff`)

프롬프트 엔지니어링에서 공백·줄바꿈·문장 순서 한 줄의 변화는 코드의 로직 변경과 동일한 실험 변수입니다(`R11`).

1. **원형 바이트 콘텐츠 주소화 (`F-01`)**:
   - `prompt_version.id`는 정렬된 파일 목록 `path\tmode\tsha256(raw_bytes)` 매니페스트의 SHA-256입니다. 줄바꿈(CRLF/LF)을 정규화하지 않으므로 1바이트 차이도 새 버전 ID를 얻습니다.
   - 임포트 시 정규 심링크 검증(`N-12`)으로 경로 탈출을 차단하고 `.git/`, `.DS_Store`, 모든 `private` 폴더를 제외·리포트합니다.
2. **역할 분리된 프리플라이트 검증 (`F-37`)**:
   - **Phase 1 코어 임포트 검증(`internal/diff`)**: LLM 호출 0회로 `SKILL.md` YAML frontmatter(`name`, `description`), 상대 참조 파일 존재 여부, `private/` 제외 내역을 즉시 진단합니다.
   - **Phase 3 확장 `linter` 플러그인(`F-29`/`F-30`)**: 섹션별 토큰 예산 추정과 크로스하네스 호환성 검사를 LSP 진단으로 제공하여 코어와 플러그인의 역할 중복을 없앴습니다.
3. **3-Pass Change Unit 분해 (`F-02`)**:
   - **Pass 1 (Blocks)**: Markdown 블록(frontmatter, 헤딩, 문단, 리스트, 테이블, 코드 블록)을 공백 정규화 해시 LCS로 정렬해 `reorder`와 `format`을 분류합니다.
   - **Pass 2 (Sentences)**: 변경된 블록 내부를 한/영 문장 경계(`. ? ! 다. 요.` 및 리스트 개행)로 분리·정렬하고 `sentence` 테이블에 해싱해 크로스 실험 히스토리 검색(`F-24`)을 지원합니다.
   - **Pass 3 (Words)**: 정렬된 문장 쌍에서 변경 단어가 3개 이하이면 `word` 범위, 초과이면 `sentence` 범위 `modify`로 기록합니다.
4. **동기화 v1↔v2 Prompt/Skill & 결과 Diff 번들 (`F-14`)**:
   - 두 버전 `(A, B)`를 선택하면 `internal/diff`가 프롬프트/스킬 Change Unit Diff, 최종 응답 텍스트/JSON Diff, 생성 파일 Diff, 시각 의사결정 타임라인 최초 분기점(`F-40`), 턴별 컨텍스트 Diff(`F-47`), 통과율·토큰·비용 델타를 단일 비교 번들로 동기화해 제공합니다.

#### Diagram 3: 버전 해싱 · 구조 검증 · 3-Pass Change Unit · 동기화 Diff 파이프라인

```mermaid
flowchart LR
    Src["프롬프트 파일 / 스킬·플러그인 폴더"] --> Clean["정규 경로 검증 & 제외 (.git, .DS_Store, private/ 심링크 포함 차단 N-12)"]
    Clean --> Hash["Manifest SHA-256 (원형 바이트 보존 F-01) + Blob 원자 저장"]
    Hash --> PreCheck["Phase 1 임포트 구조 검증 (F-37: frontmatter, 누락 참조, private/)"]
    PreCheck -.->|"Phase 3 확장"| TokLint["Linter 플러그인 (토큰 예산 · 크로스하네스 호환성 LSP 진단)"]

    VA["Version A (v1)"] --> P1
    VB["Version B (v2)"] --> P1
    subgraph ThreePass["3-Pass Change Unit 파서 (F-02)"]
        P1["Pass 1: Markdown Block LCS -> reorder / format"]
        P2["Pass 2: 한/영 문장 분리 -> sentence 역색인 (F-24)"]
        P3["Pass 3: Word Diff (<=3단어 word / 초과 sentence modify)"]
        P1 --> P2 --> P3
    end

    P3 --> SyncView["동기화 v1-v2 Diff 번들 (F-14)"]
    RunDiff["응답/JSON/파일 Diff + trace_step 분기점(F-40) + run_context_turn Diff(F-47) + Verdict 델타"] --> SyncView
```

---

### 3.3 격리 실행 엔진, 고정 슬롯, 하드닝 Capture Proxy & 세션 컨텍스트 원장 (`engine`, `runners`, `capture`)

이 계층은 `zoorompt`가 일반 프롬프트 플레이그라운드와 결정적으로 갈리는 **과학적 실험 격리 엔진**입니다.

1. **3가지 `run_kind`와 Verdict 완전 격리 (`D-13`, `F-38`, `F-45`)**:
   - `run` 테이블은 `experiment` | `exploratory` | `tutorial` 세 종류를 함께 수용하되 DB `CHECK` 제약으로 비실험 실행(`experiment_id IS NULL`)이 반드시 자체 `project_id`, `version_id`, `environment_id`를 갖도록 강제합니다(`D-10f`, `F-08`).
   - Verdict 계산(`internal/grade`)은 오직 `run_kind = 'experiment'`만 읽으며, Playground 빠른 시도(`exploratory`)나 학습 실행(`tutorial`), 그리고 `mock` 플래그가 붙은 시나리오 실행(`F-39`)은 절대 정식 무모킹 Verdict에 혼입되지 않습니다.
2. **환경 통제 및 고정 `slot-k` 풀 (`F-05`–`F-09`, `D-04`, `D-09`)**:
   - 동시성 `N`만큼 고정 슬롯 `<data>/runs/slot-k/{home,work}`를 운영합니다. 동일 `(case i, repeat r)`의 Arm A와 Arm B는 `(i+r)%2` 교차 순서로 **반드시 같은 슬롯**을 순차 사용해 `cwd` 경로 차이를 0으로 만듭니다.
   - `ClaudeCodeRunner`는 빈 `env` 맵에서 시작하며 `--setting-sources ""`, `--strict-mcp-config`, `--no-session-persistence`, `--permission-mode dontAsk`를 적용합니다. `controlled` 모드는 `--bare`와 `ANTHROPIC_API_KEY`/`apiKeyHelper`를 필수 강제하며 키가 없으면 즉시 실패합니다(`D-09`, 번들 스킬 유입 방지).
   - 실행 종료 후 `system/init`(로드된 스킬·플러그인·도구·MCP·`memory_paths`·`cwd`), `answered_models`, `environment` Fingerprint를 검사해 하나라도 어긋나면 `env_failed`로 격리합니다.
3. **멀티턴 `scenario`와 `case` 래핑 (`F-39`)**:
   - `case`는 `CHECK` 제약으로 `message_blob`과 `scenario_id` 중 정확히 하나만 가집니다. `scenario`를 정식 실험에서 쓰려면 `case`가 이를 감싸며, 유효 등급은 `max(case projects, scenario class)`로 산출되어 래핑으로 등급이 낮아질 수 없습니다.
   - Mock 도구 응답 재생은 `ClaudeAPIRunner`/`controlled` 전용이며 Fingerprint에 `mock` 플래그가 포함됩니다. CLI 무모킹 멀티턴은 Phase 0 Spike E로 검증합니다.
4. **하드닝 Capture Proxy & 세션별 LLM Context 원장 (`F-06`, `F-47`, `N-10`, `D-18`)**:
   - CLI `harness` 모드(및 Spike C 확인 시 `controlled` 모드)는 `ANTHROPIC_BASE_URL`을 `127.0.0.1` 내장 `internal/capture`로 향하게 합니다.
   - **보안 하드닝**: Run당 256-bit 상수시간 검증 경로 비밀키, 고정 검증 업스트림 호스트(오픈 프록시/SSRF/리다이렉트 차단), `internal/egress` 경유 전달, `Authorization`/`x-api-key`/`Cookie` 헤더 영구 미저장. `D-18`에 따라 API 키 실행 시 자식 CLI에는 1회용 더미 토큰만 넘기고 프록시가 Keychain 실제 키를 아웃바운드 주입하여, 프롬프트 인젝션된 Bash 명령(`env`)에 의한 API 키 탈취를 차단합니다(Spike B/C 검증).
   - **턴별 컨텍스트 원장 (`run_context_turn`, `F-47`)**: 매 API 턴(`turn_seq = 1..T`)마다 실제 전송된 `system_prompt`·`tools_schema` 해시, 정제된 `messages_blob`, 컨텍스트 조각별 메타데이터 `segments_json`(시스템 지침, 주입 스킬, 사용자 입력, 첨부 파일, 이전 응답, 도구 출력, 조각별 토큰, 캐시 적중, `private/` 제외 내역)을 기록합니다. Direct API 러너(Claude API, Ollama, OpenAI)는 아웃바운드 요청을 직접 `run_context_turn`에 기록합니다.
5. **다중 벤더 러너 & 로컬 Loopback 프로바이더 (`F-35`, `F-36`, `F-48`, `D-05`, `D-16`)**:
   - **Phase 1**: `ClaudeCodeRunner`, `ClaudeAPIRunner`.
   - **Phase 4 (`D-16`)**: `OllamaRunner`(OpenAI 호환 로컬 프로바이더) — `egress`의 다이얼 시점 Loopback 검증(`127.0.0.0/8`, `::1`, 리다이렉트 거부, `D-10d`)을 강제하여 `local-only` 분석(`D-10a`)의 실제 실행 경로를 확보합니다.
   - **Phase 7**: `OpenAIRunner`(ChatGPT/OpenAI API `controlled` 모드), `CodexRunner`(`ReportsModel=false`, `ReportsCost=false`, `workdir-skills`), `AntigravityRunner`(`ReplaceSystemPrompt=false`, `home-install`).

#### Diagram 4: 격리 슬롯 · Capture Proxy 컨텍스트 원장 · 교차 A/B 실험 아키텍처

```mermaid
flowchart TB
    Spec["Experiment / Playground / Tutorial Spec (Criteria 불변, Cost Cap, Fingerprint)"] --> Mode{"run_kind (D-13)"}
    Mode -->|"experiment"| Interleave["(i+r)%2 A/B 교차 스케줄러"]
    Mode -->|"exploratory / tutorial"| Direct["단일/시나리오 스케줄러 (Verdict 영구 제외)"]

    Interleave --> Slot["고정 Slot-k 풀 (slot-k/home & slot-k/work 초기화, private/ 거부)"]
    Direct --> Slot
    Slot --> Auth["egress.Authorize + audit"]
    Auth --> Child["격리 Runner 자식 프로세스 (빈 env, 더미 키 D-18, --strict-mcp-config, --no-session-persistence)"]

    Child -->|"Run별 256-bit 비밀 경로"| Proxy["internal/capture (헤더 미저장, Keychain 키 아웃바운드 주입, SSRF·리다이렉트 차단)"]
    Proxy -->|"매 턴 저장 (F-47)"| Ledger["run_context_turn + system_prompt + tools_schema + messages_blob"]
    Proxy -->|"egress.Send"| Upstream["검증된 LLM Provider API (또는 Loopback Ollama F-48)"]

    Child -->|"종료 후 수집 (private/ 미열람 삭제)"| Verify["무결성 검사 (Fingerprint / system-init Allow-list / answered_models)"]
    Verify -->|"위반"| EnvFail["status = env_failed (분모 제외)"]
    Verify -->|"통과"| Next["internal/trace & internal/grade"]
```

---

### 3.4 시각 의사결정 흐름 디버거, 행동 이벤트, 반인젝션 채점 & 통계 판정 (`trace`, `grade`)

원시 JSON 트레이스는 엔지니어도 해독이 어렵습니다. `internal/trace`와 `internal/grade`는 이를 **직관적 디버깅 모델**과 **엄격한 통계 판정**으로 변환합니다.

1. **3중 트레이스 정규화 (`F-12`, `F-40`)**:
   - **`cleaned_trace` Blob**: `system/init`, `stderr`, 로컬 절대 경로를 제거한 정제 트레이스. 외부 플러그인(`grader`, `lens`, `event/run.completed`)과 LLM Judge(`D-10a`)는 오직 이 정제본만 볼 수 있습니다.
   - **6종 `trace_step` — 5살도 이해하는 시계열 시각 의사결정 다이어그램 (`F-40`)**:
     `context_loaded`(무엇을 읽었는가, `run_context_turn` 연결) → `llm_decision`(모델이 무엇을 하기로 결정했는가) → `skill_invoked`(어떤 스킬/규칙을 적용했는가) → `tool_action`(어떤 도구를 실행했는가) → `observation`(도구 결과·파일·오류) → `final_answer`(최종 답변·합불 배지).
     각 노드는 쉬운 아이콘과 평문 요약으로 표시되고, 클릭 시 상세 드로어에서 해당 턴의 컨텍스트·도구 입출력·비용·연관 프롬프트 `change_unit`을 즉시 하이라이트합니다. 또한 Arm A와 Arm B의 스텝을 병렬 정렬해 **최초 분기점(First Divergence Point)**을 자동 표시합니다.
   - **9종 `behaviour_event` (`F-12`)**: `tool_call`, `tool_result`, `command`, `file_read`, `file_write`, `permission_denied`, `install_attempt`, `network_attempt`, `skill_load`. 환경 실패(`env_failed`)는 판정 분모에서 분리 집계합니다.
2. **5종 Grader & 프롬프트 인젝션 방어 (`F-04`, `N-11`)**:
   - 결정론적 Grader(`file`, `regex`, `behaviour`)를 우선 사용하고, `llm` Judge는 **도구 없는(zero-tool) 세션**에서 요청마다 생성되는 랜덤 논스 구분자(nonce-delimited data block)로 비신뢰 응답·정제 트레이스를 감싸 JSON Schema 제약 출력만 허용합니다(`N-11`).
3. **9-4 규칙, Fisher 검정 & 블라인드 투표 (`F-11`, `F-13`)**:
   - 유효 Run(`n_A`, `n_B`) 기준 9-4 규칙(`Tie`, `Hold`, `Tie, unstable`, `B wins`, `A wins`)과 양측 Fisher 정확검정 `p`-value를 소표본 주의(`R-04`)와 함께 표기합니다.
   - 정성 평가는 `internal/api`가 Arm 이름과 버전 ID를 서버에서 완전히 마스킹하고 `shown_first`를 무작위화한 블라인드 쌍대 투표(`F-13`)로 수행합니다.

#### Diagram 5: 트레이스 정규화 · 시각 의사결정 디버거 · 반인젝션 채점 · 9-4 판정 파이프라인

```mermaid
flowchart LR
    Raw["Raw Trace + Reply + Written Files"] --> Clean["cleaned_trace 생성 (system/init·stderr·로컬 경로 제거)"]
    Raw --> Steps["6종 trace_step 생성 (context_loaded -> llm_decision -> skill_invoked -> tool_action -> observation -> final_answer)"]
    Raw --> Evts["9종 behaviour_event 추출 & env_failed 분류"]

    Steps --> VisualUI["5살도 이해하는 시각 의사결정 타임라인 + A/B 최초 분기점 <-> Change Unit 링크 (F-40)"]
    Clean --> Judges["5종 Grader (file / regex / behaviour / 논스-격리 무도구 LLM Judge N-11 / plugin)"]
    Evts --> Judges
    Judges -->|"experiment만 (exploratory/tutorial 제외)"| Stat["9-4 규칙 + 양측 Fisher p-value (env_failed 분모 제외, F-11)"]
    Stat --> Decision["채택 가이드 표시 (최종 결정은 작성자) + 서버 마스킹 블라인드 투표 (F-13)"]
```

---

### 3.5 계층 가이드 격리 리뷰, 다관점 Lens 분석 & Claim 검증 루프 (`review`, `analyse`)

1. **계층 가이드 & 세션 완전 격리 (`F-16`–`F-19`, `R3`–`R5`)**:
   - 가이드는 `common`, `vendor/<vendor>`, `model/<model>` 3계층으로 저장되며 각 항목은 출처 URL·수집일·원문 인용(`quote`)·SHA-256 해시를 가집니다. 타깃 모델 선택 시 불변 `guide_set`이 조합됩니다.
   - 리뷰는 테스트 러너와 완전히 분리된 무도구 `controlled` 세션으로 실행되며, 아키텍처 테스트가 `internal/runners`의 `review` 테이블 접근 금지를 검증합니다(`F-18`).
   - 모든 지적 사항은 `entry_hash` 존재와 `quotedSpan` 원문 일치를 코어가 검증해 불일치 시 `uncited`로 강등합니다(`F-17`). 캐시는 `(project_id, version_id, guide_set_id, model, effort, lens_version)` 단위로 프로젝트 간 메타데이터 유출을 막습니다(`F-19`).
2. **다관점 Lens 분석, Claim 검증 & 보안 스캔 제안 (`F-20`–`F-24`, `F-34`, `N-11`)**:
   - `lens`는 코드 수정 없이 추가 가능한 버전 관리 데이터 레코드입니다(`F-20`).
   - `local-only` 실험 분석은 `D-10a`/`D-10d`에 따라 다이얼 시점 Loopback 검증을 통과한 로컬 Ollama 모델(`F-48`)로만 실행됩니다.
   - 도출된 `claim`은 인용 `cited_runs`를 기록하며, 후속 실험 Verdict에 따라 `hypothesis → verified | refuted`로 전이됩니다(`F-22`).
   - AI가 생성한 `suggestedEdits`는 정적 보안 스캔(`N-11`: 위험 셸 명령·외부 유출 URL·권한 확대 탐지)을 거쳐 새 후보 버전 + `version_floor`(`D-10f`)로만 저장됩니다(`F-23`). 린트 규칙 근거 수준(`F-34`, `Q-04`)은 호스트가 실험 결과로부터 직접 산출합니다.

---

### 3.6 플러그인 런타임, 3계층 보안 가드 & 선언적 UI (`internal/plugins`)

외부 플러그인은 가장 강력한 확장점이자 가장 위험한 공격 표면입니다(`PM-5`). `zoorompt`는 Remix의 브라우저 Iframe/런타임 팝업 모델을 **OS 프로세스 격리 + 3계층 보안 가드**로 대체했습니다(`04-plugin-api.md`, `F-28`–`F-34`, `F-41`, `F-49`, `D-06`, `D-10e`, `D-17`):

1. **Layer 1 — Install Guard (설치 전 정적 보안 스캐너)**:
   - 설치 출처는 로컬 폴더 또는 **40-hex 커밋 SHA 고정 Git URL**만 허용합니다(브랜치·태그 거부, `D-06`).
   - 매니페스트 불변식(`prompt.changed` 린터·`redactor`는 네트워크/LLM 금지, `local-only` 선언 시 네트워크 및 동기화 폴더 쓰기 금지, `storage`는 평문 `local-only` 금지)을 설치 시점 차단합니다.
   - 엔트리포인트 경로 탈출(`..`/심링크)과 셸 래퍼(`sh -c`/`eval`)를 차단하고, 비허가 네트워크 호출·민감 경로(`~/.ssh`, `~/.aws`, `~/.claude`, `security` CLI)·난독화 패턴을 스캔해 **Risk Report**와 디렉토리 전체 **`tree_sha256`**를 산출합니다.
2. **Layer 2 — Trust Tiers & Security Review (`plugin_review`)**:
   - 신뢰 등급을 `core`(컴파일 내장 러너), `verified`(향후 서명 레지스트리 `publisher`/`signature`), `reviewed-local`(작성자 보안 체크리스트 승인 및 `tree_sha256` 잠금), `unverified`(기본 차단)로 구분하고, 보안 권고/폐기(revocation) 시 즉시 스폰을 차단합니다.
3. **Layer 3 — Runtime Guard & Protocol Isolation**:
   - **스폰 전 무결성 재검증**: 실행 직전 `tree_sha256`를 재계산해 설치 후 파일 변조(TOCTOU) 감지 시 `-32008 IntegrityCheckFailed`로 차단·격리합니다.
   - **Data-Class별 단일 프로세스 재시작 (`D-10e`)**: 요청의 `data_class`가 바뀌면 `shutdown(3s) → exit` 후 `ZOOROMPT_DATA_DIR=.../state/<data_class>`와 빈 `env`, `rlimit`(CPU/RAM/FD), macOS `sandbox-exec`(`R-03`)로 재스폰합니다.
   - **Fail-Fast JSON-RPC 2.0 (`Content-Length`)**: `stdout`은 프로토콜 전용, 16 MiB 상한, 손상 시 즉시 종료 및 60초 3회 크래시 격리. Extension Point별 차등 타임아웃(`linter 2s`, `redactor 5s`, `grader 60s`, `reviewer/lens 180s`, `storage 120s`) + `$/progress` + `$/cancelRequest`.
   - **Zero-Secret & 정제 데이터 경계**: 역방향 RPC는 `host/readBlob`(활성 요청 참조 해시 외 `-32003` 차단), `host/requestLlmCall`(호스트가 `data_class`·`purpose` 직접 파생, 활성 요청 외 `-32006`, 속도제한 `-32009`), `host/log` 3종만 허용합니다. `event/run.completed`·`grader`·`lens`는 오직 `cleanedTraceBlob`만 수신합니다.
   - **선언적 UI 카드 (`F-41`)**: 플러그인은 JS/HTML을 UI에 주입할 수 없으며, 호스트가 렌더링하는 무스크립트·무원격리소스 JSON 스키마(`uiCards[]`: `metric-table`, `callout`, `key-value`, `markdown-sanitized`)만 반환합니다.

#### Diagram 6: 3계층 플러그인 보안 가드, Data-Class 프로세스 격리 & 역방향 RPC 아키텍처

```mermaid
flowchart LR
    Cat["로컬 폴더 / 40-hex 커밋 고정 Git 카탈로그 (F-28, F-41)"] --> G1["1. Install Guard (D-10e 불변식, 경로·심링크·sh -c 차단, 정적 위험 스캔 -> Risk Report)"]
    G1 --> G2["2. Trust Tiers & plugin_review (core / verified / reviewed-local / unverified + tree_sha256 잠금 F-49)"]
    G2 --> G3["3. Runtime Guard (스폰 전 tree_sha256 검증 -32008, rlimit, sandbox-exec, Data-Class 재시작 D-10e)"]

    G3 --> Host["JSON-RPC 2.0 Content-Length Host (차등 타임아웃, cleanedTraceBlob 전용 run.completed, redacted 시 redactor 선행)"]
    Host <-->|"stdin / stdout (16MiB fail-fast)"| Proc["격리 외부 플러그인 자식 프로세스 (state/data_class)"]
    Proc -->|"host/readBlob (-32003) · host/requestLlmCall (-32006/-32009)"| Egress["internal/egress (호스트 파생 class·purpose + Keychain + audit)"]
    Host -->|"보안 스캔 Candidate Fix (N-11) & 무원격 uiCards[] (CSP default-src 'self')"| UI["React Workbench UI"]
```

---

### 3.7 39테이블 순수 Append-only 데이터 모델, Egress 단일 관문, 백업, 클라우드 동기화 & CISO 방어 (`store`, `egress`, `backup`, `sync`)

1. **39개 순수 Append-only 데이터 모델 (`02-design.md` §11, `D-18`, 상세 ERD는 [zoorompt-diagrams.md](zoorompt-diagrams.md#module-level-g-39개-순수-append-only-테이블-erd-02-designmd-11-d-18))**:
   - **영역 1 — 프로젝트 · 버전 · 계보 · 시나리오 (12테이블)**: `project`, `project_prompt`, `project_case`, `project_scenario`, `prompt_version`, `version_lineage`(`D-18`), `version_floor`, `change`, `change_unit`, `sentence`, `case`, `scenario`.
   - **영역 2 — 실험 · 실행 · 컨텍스트 원장 · 시각 타임라인 · 판정 (12테이블)**: `environment`, `experiment`, `experiment_event`(`D-18`), `experiment_case`, `run`, `run_artifact`, `run_context_turn`(`F-47`), `trace_step`(`F-40`), `grader_result`, `behaviour_event`, `verdict`, `vote`.
   - **영역 3 — 가이드 · 리뷰 · 분석 · 보안 · 배포 · 교육 · 감사 (15테이블)**: `guide_entry`, `guide_set`, `review`, `review_finding`, `lens`, `analysis`, `claim`, `claim_event`(`D-18`), `plugin`, `plugin_event`(`D-18`), `plugin_review`(`F-49`), `release`, `deployment_smoke_test`, `tutorial_progress`, `audit`(로컬 전용).
   - **SQL 이중 방언 이식성 (`D-07`, `D-18`)**: 코어 행 `UPDATE`는 0건으로 Phase 6 클라우드 동기화가 무충돌입니다. SQLite와 Postgres 마이그레이션에서 예약어(`"case"`, `"order"`)를 이중 인용하고, `verdict.grader_id`는 케이스 판정 시 `NULL` 대신 빈 문자열(`""`)을 사용합니다.
2. **단일 Egress 관문과 목적지별 규칙 (`D-10a`–`D-10f`, `D-12`, `D-14`)**:
   - 모든 Go 아웃바운드 통신(Capture Proxy, LLM API, `host/requestLlmCall`, Drive API, GitHub 배포, 클라우드 RLS 검사 및 동기화)이 `internal/egress`의 단일 규칙 테이블을 통과합니다.
   - `local-only`는 작성자 시작 `run`/동일 `provider+auth_mode` `judge`/작성자 시작 `review`/Loopback `analyse`/로컬 `age` 암호화 백업만 허용되며 `cloud`와 `github`는 영구 거부됩니다.
   - `redacted`는 `local-only` 허용 목적지에는 원본(실험 측정 무결성 유지, `F-06`)을 보내고, `shareable` 전용 확장 목적지(클라우드, 외부 분석, 타 프로바이더 judge, 네트워크/동기화 플러그인, 공유 내보내기)에는 로컬 `redactor` 성공 출력만 전송하며 실패·미설치 시 Fail-Closed(`-32007`) 차단합니다. 단, **`github:<owner/repo>` 릴리스는 `shareable` 전용(`D-14`)**으로 `redacted`를 허용하지 않습니다(redaction 시 해시가 변경되어 검증 근거가 무효화되기 때문).
3. **암호화 증분 백업 (`internal/backup`, `F-26`, `D-10b`, `N-12`)**:
   - `VACUUM INTO` 일관 스냅샷 + 해시 기준 증분 Blob → `tar` + `zstd` → 비동기화 로컬 로그인 Keychain의 `age` X25519 키(+ 작성자 확인 복구코드)로 로컬 암호화 후 iCloud Drive / Google Drive / `storage` 플러그인에 복사합니다.
   - 심링크 해석 및 `MNT_LOCAL==0` 검사로 원격/동기화 경로를 탐지해 `local-only` 포함 시 명시적 동의를 받으며, 복원 테스트 시 정규 경로 검증으로 Tar-Slip(`../`)·심링크 탈출을 차단합니다.
4. **클라우드 동기화 (`internal/sync`, `F-27`, `D-07`)**:
   - Keychain에서 Postgres/S3 자격증명을 로드한 뒤 **`internal/egress`를 경유해** 동기화 대상 38개 테이블(`audit` 제외) 전체의 `pg_class.relrowsecurity`를 사전 검사합니다. 1개 테이블이라도 RLS가 비활성이면 0바이트 전송으로 즉시 중단합니다.
5. **CISO 심층 방어 요약 (`N-01`–`N-12`)**:
   - 토큰/인증 탈취(1회용 `#code` + `HttpOnly; SameSite=Strict` + `Host`/`Origin`/`Sec-Fetch-Site` + Capture Proxy 키 주입), Stored XSS(엄격 CSP + Opaque `<iframe sandbox>`), 프롬프트 인젝션(논스-격리 무도구 추론 + 후보 수정 정적 스캔), 공급망/플러그인 악성코드(40-hex 고정 + Install Guard + `tree_sha256` 재검증 + `cleanedTraceBlob` 전용 이벤트), 경로 탈출/Tar-Slip(정규 심링크 격리)을 전 계층에 걸쳐 다중 방어합니다.

---

### 3.8 크로스벤더 배포, 실 Agent Client 검증 & 모델별 튜토리얼 (`publish`, `tutorial`)

1. **크로스벤더 패키징, `shareable` 전용 GitHub 릴리스 & 실 클라이언트 검증 (`internal/publish`, `F-42`–`F-44`, `D-14`)**:
   - 채택된 `prompt_version`을 Claude Code(`.claude-plugin` + `marketplace.json`), Codex(`.agents/skills`), Antigravity(`.antigravity-plugin`) 레이아웃으로 패키징합니다(Codex 검증기·Antigravity 레이아웃은 Phase 5 전 Spike F에서 실측 검증).
   - GitHub 배포는 `egress`가 `max(version, 모든 인용 객체) == shareable`을 확인한 뒤 Keychain 토큰(URL/argv/로그 미노출)으로 새 브랜치+PR 또는 병합 커밋 Tag/Release만 생성합니다(기본 브랜치 직접 push·force push 금지).
   - 로컬 실 Agent Client 연동은 **기본 읽기 전용 설치 상태 확인**이며, 옵트인 설치 시 명령·대상 경로 미리보기, 명시적 확인(이벤트/배치 불가), 이전 상태(`prior_state`)·`undo_command` 기록, 비파괴 스모크 테스트(`deployment_smoke_test`)를 수행하되 `slot-k` 실험 환경과 물리적으로 분리 유지합니다.
2. **모델별 인터랙티브 튜토리얼 & 플레이북 (`internal/tutorial`, `F-45`, `F-46`, `D-15`)**:
   - `config.yml`(`common`/`vendor`/`model` 태그, 순서별 `steps[]`: `README.md`, `starter`, `cases/graders`, `hints`, `answer`)로 구성된 40-hex 커밋 고정 Git 또는 로컬 워크샵을 **비신뢰 데이터**로 로드합니다.
   - 보안 가드: `private/` 경로 거부, 플러그인 자동 설치 금지(비코드 Grader 및 이미 승인·설치된 `plugin` Grader만 허용), `mcp_servers` 선언 금지, `allowedTools`는 학습자 명시적 승인 필수, 비용 상한(`N-05`) 적용.
   - `run_kind = tutorial`로 `slot-k`와 `internal/grade`를 재사용해 자동 채점·정답 Diff 해설을 제공하며, 작성자의 `shareable` 검증 실험을 워크샵 스텝으로 내보내(`F-46`) 팀 학습 자산으로 순환시킵니다.

---

## 4. 의사결정 레지스트리, 리스크 검증 게이트 및 구현 로드맵

### 4.1 아키텍처 결정 현황 (`00-decisions.md` 기준)

| 구분 | ID | 핵심 내용 |
|---|---|---|
| **승인 완료** | `D-01`–`D-08` | 프로젝트명 `zoorompt`, Go 코어 + API 전용 React UI(추후 Electron), `harness`/`controlled` 이중 모드, Claude 우선 벤더 중립 인터페이스, 40-hex 커밋 고정 플러그인, Postgres+S3 클라우드, macOS 우선 `internal/osx` |
| **승인 완료** | `D-09`–`D-10f`, `D-12` | `controlled` API 키 및 `auth_mode` 강제, 목적별 `local-only` 규칙, 로컬 `age` 암호화 전체 스냅샷 백업, 다이얼 시점 Loopback 검증, 플러그인 `D-10e` 불변식, 글로벌 콘텐츠 ID + 멤버십 + `version_floor` 래티스, 목적지별 Fail-Closed `redactor` |
| **승인 완료** | `D-11`, `D-13`–`D-15` | Phase 2 UI 스택(Vite, CodeMirror 6, typed reducers, Zod 단일 스키마, pnpm), `run_kind = exploratory` 격리, `shareable` 전용 `internal/publish` 및 옵트인 실설치, 비신뢰 데이터 기반 `internal/tutorial` (`tutorialPack` 이름 예약) |
| **승인 완료** | `D-16`–`D-18` | Phase 4 Loopback Ollama + Phase 7 OpenAI 러너(`D-16`), 3계층 플러그인 보안 가드 & Trust Tiers(`D-17`), 1회용 `#code` 인증·Opaque iframe·Capture Proxy 아웃바운드 키 주입·순수 Append-only 39테이블(`D-18`) |
| **Phase 4 전 확정** | `Q-04` | `F-34` 린트 규칙 근거(`rule_evidence` 테이블 및 다중 모델 재현 기준; Phase 1 실트레이스 확인 후 확정) |

### 4.2 리스크(`R-01`–`R-08`) 및 Empirical Spikes(A–F) 검증 게이트

구현 전 가정을 코드에 고정하지 않기 위해 6개의 실증 스파이크를 게이트로 배치하며, **Phase 0 Spikes A–E는 2026-12-22 실측 완료**했습니다(`02-design.md` §4, §5.2, §5.3, §16, §17):
- **Spike A (`R-05`, 완료)**: `claude 2.1.354 --bare`는 `memory_paths: null`, 도구 `25→3`, 페이로드 `55.6KB→4.3KB`로 축소되나 18개 내장 스킬·7개 `cc-plugin-*`가 `system/init`에 남음을 확인 → CLI 버전별 내장 기준선 Allow-list 설계 반영.
- **Spike B & C (`R-02`, `R-08`, `Q-03` 종료, 완료)**: OAuth `harness`와 `--bare` API 키 양쪽 모두 `ANTHROPIC_BASE_URL` 캡처 프록시를 준수하고 `--bare`는 `x-api-key: <dummy>`를 전송함을 실측 확인 → 아웃바운드 키 주입(`D-18`) 및 `segments_json` 파싱 스키마 확정.
- **Spike D (`N-08`, `D-10b`, 완료)**: `/usr/bin/security -i` stdin(`-X <hex>`)으로 비동기화 `login.keychain-db`에 `argv` 노출 없이 저장·조회·삭제 성공 → `internal/osx` stdin 래퍼 확정.
- **Spike E (`F-39`, 완료)**: 단일 `claude -p --input-format stream-json --output-format stream-json --no-session-persistence` 2턴 대화 문맥 유지(`ZOO42`) 확인 → Phase 2 CLI 멀티턴 재생 경로 확정.
- **Spike F (`F-42`, `D-14`, Phase 5 전 예정)**: Claude Code, Codex, Antigravity 패키지 레이아웃과 CLI 검증기 실측.

### 4.3 7단계 아키텍처 진화 로드맵 (`03-plan.md` Phase 0–7)

#### Diagram 7: Phase 0 → Phase 7 아키텍처 계층 확장 로드맵

```mermaid
flowchart LR
    P0["Phase 0: Spikes A-E 완료 & Go/CI/N-07 가드"] --> P1["Phase 1: Core Engine · Slot-k · Capture 컨텍스트 원장 · Claude 러너 · 39테이블 · 보안 API/CLI"]
    P1 --> P2["Phase 2: D-11 React UI · 동기화 v1-v2 Diff · Playground · 시나리오 · 시각 디버거 · 컨텍스트 인스펙터 · 블라인드 투표"]
    P2 --> P3["Phase 3: 3계층 가이드·격리 리뷰 · stdio 플러그인 호스트 · 3계층 보안 가드(F-49) · 카탈로그 & uiCards(F-41)"]
    P3 --> P4["Phase 4: 로컬 Loopback Ollama(F-48) · 다관점 Lens · Claim · 보안 스캔 제안 · 문장 검색 · redactor · F-34 근거"]
    P4 --> P5["Phase 5: Spike F · age 증분 백업 & Tar-Slip 복원 검증 · 크로스벤더 패키징 & shareable 전용 GitHub 릴리스"]
    P5 --> P6["Phase 6: egress 경유 Postgres RLS 전수 검사 + S3 Content-Hash 클라우드 동기화"]
    P6 --> P7["Phase 7: OpenAI/ChatGPT · Codex · Antigravity 러너 · storage 플러그인 · 실클라이언트 스모크 · 모델별 튜토리얼 · Electron 쉘"]
```
