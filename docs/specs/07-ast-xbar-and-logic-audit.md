# zoorompt AST 기반 X-bar Theory 정형화 및 논리 정합성 검증서

> **목적**: `docs/specs/` 및 `docs/diagrams/` 전체 설계 문서를 컴파일러 추상 구문 트리(AST)와 생성문법의 **X-bar Theory(`XP → Spec + X'`, `X' → X' + Adj`, `X' → X⁰ + Comp`)**로 정형화하여, 모든 계층·테이블·API·보안 규칙·UI 뷰 사이에 잔존하는 논리적 오류, 필수 논항 누락, 부가어 간섭, 영역 지배 위반을 전수 검출하고 해소합니다.
> **기준 스펙**: [00-decisions.md](00-decisions.md) (`D-01`–`D-18`) · [01-requirements.md](01-requirements.md) (`UC-01`–`UC-09`, `F-01`–`F-49`, `N-01`–`N-12`) · [02-design.md](02-design.md) · [03-plan.md](03-plan.md) · [04-plugin-api.md](04-plugin-api.md) · [05-api-contract.md](05-api-contract.md) · [06-security-matrix-and-redteam.md](06-security-matrix-and-redteam.md) · [zoorompt-diagrams.md](../diagrams/zoorompt-diagrams.md)
> **검증일**: 2026-12-22

---

## 1. 방법론: 왜 AST + X-bar Theory로 소프트웨어 스펙을 검증하는가?

대규모 IDE·보안·데이터 스펙 문서는 자연어 서술로 인해 **"한 문서에서는 불변(Append-only)이라 선언하고, 다른 문서의 API는 상태 덮어쓰기를 가정하는"** 미묘한 논리적 충돌이 숨어들기 쉽습니다. 이를 컴파일러 정적 분석처럼 기계적으로 검증하기 위해, 모든 설계 산출물을 **AST 노드**로 파싱한 뒤 X-bar Theory의 4대 구문 위치에 사상합니다.

| X-bar 구문 슬롯 | 구문 역할 | `zoorompt` 아키텍처 대응 | 위반 시 발생하는 논리 오류 유형 |
|---|---|---|---|
| **Specifier (`[Spec, XP]`)** | 투사(`XP`) 전체를 제약하는 최상위 지정어·전제조건·보안 경계 | 액터, `D-01`–`D-18`, `N-01`–`N-12`, `data_class` 래티스, `egress` 정책, `cost_cap` | 권한 우회, 보안 경계 누수, 정책과 구현의 모순 |
| **Head (`X⁰`)** | 투사의 정체성과 불변식(Invariant)을 결정하는 핵심 개체·엔진·단일 진실 원천 | 핵심 테이블 PK(`prompt_version`, `run`, `plugin`), 핵심 Go 패키지(`internal/egress` 등) | 소유권 모호(Headless Spec), 이중 원천(SSOT 충돌) |
| **Complement (`Comp`)** | `X⁰`가 문법적으로 성립하기 위해 **반드시** 가져야 하는 필수 논항·계약 | 필수 FK, 필수 REST/WS 엔드포인트, 필수 이벤트/검증기, 필수 골든 픽스처 | **하위범주화 위반**: UI가 요구하는 API 부재, FK 제약 충돌, 불완전 상태 전이 |
| **Adjunct (`Adj`)** | `X'`의 핵심 범주·불변식을 변경하지 않고 반복 부착 가능한 확장 수식어 | 외부 플러그인(`linter`, `formatter`, `lens` 등), `exploratory`/`tutorial` 실행, `uiCards[]` | **부가어 간섭**: 플러그인이 코어 `prompt_version` 변조, 탐색 실행이 정식 `verdict` 오염 |

---

## 2. 저장소 스펙 AST 파싱 인벤토리 (실측 기준)

전체 `docs/specs/` 및 `docs/diagrams/` 문서를 파싱해 추출한 정형 AST 심볼 테이블입니다.

| AST 심볼 계층 | 개수 | 식별자 범위 | 단일 진실 원천(SSOT) |
|---|---:|---|---|
| 확정 의사결정 (`Decision`) | 18 (세부 23) | `D-01`–`D-18` (`D-10a`–`D-10f` 포함, 미결 0건) | `00-decisions.md` |
| 유즈케이스 (`UseCase`) | 9 | `UC-01`–`UC-09` (축 `a`–`f` + `infra`) | `01-requirements.md`, `zoorompt-diagrams.md` |
| 기능 요구사항 (`Feature`) | 49 | `F-01`–`F-49` | `01-requirements.md`, `03-plan.md` |
| 비기능·보안 불변식 (`NFR`) | 12 | `N-01`–`N-12` | `01-requirements.md`, `06-security-matrix-and-redteam.md` |
| Go 내부 패키지 (`Package`) | 18 | `api`, `diff`, `engine`, `review`, `analyse`, `publish`, `tutorial`, `runners`, `capture`, `trace`, `grade`, `plugins`, `store`, `egress`, `backup`, `sync`, `secrets`, `osx` | `02-design.md`, `03-plan.md` |
| 영속 데이터 테이블 (`Table`) | 39 | 38개 RLS 동기화 테이블 + 1개 로컬 전용 `audit` (`UPDATE` 0건) | `02-design.md` §11, `zoorompt-diagrams.md` Module G |
| 로컬 HTTP REST 엔드포인트 (`Route`) | 71 (59개 라우트 행) | `/api/health`, `/api/auth/*`, `/api/projects/*`, `/api/runs/*`, `/api/plugins/*` 등 | `05-api-contract.md` |
| WebSocket 스트림 이벤트 (`WSEvent`) | 10 | `auth_ok`, `experiment.status`, `run.context_turn`, `run.timeline_step`, `run.completed`, `verdict.updated`, `plugin.progress`, `plugin.diagnostics`, `security.alert`, `backup/sync.progress` | `05-api-contract.md` |
| 플러그인 확장점 & 오류코드 | 10 / 9 | `linter`..`redactor` (`tutorialPack` 예약) / `-32001`–`-32009` | `04-plugin-api.md` |
| Egress 진리표 & 레드팀 시나리오 | 24 / 12 | Row #1–#24 / `RT-01`–`RT-12` | `06-security-matrix-and-redteam.md` |
| 합성 골든 픽스처 (`Fixture`) | 14 | `diff/`, `trace/`, `context/`, `security/` (`N-07` 100% 익명 수작업) | `testdata/fixtures/` |

---

## 3. X-bar Theory 기반 `zoorompt` 구문 구조 AST

### 3.1 최상위 구문 트리 (`CP` → `TP` → 8대 도메인 `XP`)

최상위 헌법 투사 `CP`의 지정어 `[Spec, CP]`가 트리 하위의 모든 실행·저장·확장 투사를 **성분통어(c-command)** 하므로, 어떤 하위 모듈도 보안·불변성·기밀 등급 규칙을 우회할 수 없습니다.

```mermaid
flowchart TB
    CP["CP: zoorompt System Constitution"]
    SpecCP["[Spec, CP] Governing Security & Policy Envelope\nN-01..N-12 · D-01..D-18 · DataClass Lattice · internal/egress"]
    CBar["C'"]
    C0["C0 (Head): Single CGO-free Go Core (cmd/zoorompt)\n+ 127.0.0.1 Auth/CSP Boundary (internal/api)"]
    TP["TP (Comp): 6-Stage Workbench & Persistence Runtime"]

    SpecTP["[Spec, TP] Author / Plugin Author / Learner / Reader\n+ OS Context (internal/osx, login.keychain-db)"]
    TBar["T'"]
    T0["T0 (Head): Append-Only 39-Table Store + Blob CAS\n(internal/store, zero UPDATEs, D-18)"]
    DomainPack["Comp(T0): 8 Orthogonal Domain Projections (XP)"]

    XP1["VP_Author (a)\nHead: prompt_version + internal/diff"]
    XP2["VP_Exec (b)\nHead: run + engine/runners/capture"]
    XP3["VP_Debug (c)\nHead: trace_step + verdict + trace/grade"]
    XP4["VP_Reason (a/c)\nHead: review/analysis/claim"]
    XP5["VP_Extend (d)\nHead: plugin + internal/plugins"]
    XP6["VP_Publish (e)\nHead: release + internal/publish"]
    XP7["VP_Learn (f)\nHead: tutorial_progress + internal/tutorial"]
    XP8["VP_Persist (infra)\nHead: backup/sync + internal/egress"]

    AdjLayer["Adj(T'): Non-Interfering Extensions\nExternal stdio Plugins · Exploratory Runs · Tutorial Runs · Candidate Fixes"]

    CP --> SpecCP
    CP --> CBar
    CBar --> C0
    CBar --> TP
    TP --> SpecTP
    TP --> TBar
    TBar --> T0
    TBar --> DomainPack
    TBar -.->|"Adjunct (Non-Interfering)"| AdjLayer
    DomainPack --> XP1
    DomainPack --> XP2
    DomainPack --> XP3
    DomainPack --> XP4
    DomainPack --> XP5
    DomainPack --> XP6
    DomainPack --> XP7
    DomainPack --> XP8
```

### 3.2 8대 도메인 투사(`XP`)별 X-bar 정형 분해표

| 도메인 투사 (`XP`) | `[Spec, XP]` (제약·전제조건) | `X⁰` (핵심 Head) | `Comp(X⁰)` (필수 논항·계약) | `Adj(X')` (비간섭 부가어) |
|---|---|---|---|---|
| **`VP_Author` (축 `a`)** | Author, `N-07`(비-Git), `N-12`(정규경로/`private/` 차단), `D-10f`(등급 상승 확인) | `prompt_version` (SHA-256) + `internal/diff` | `manifest_blob`, `project_prompt`, `version_lineage`, `version_floor`, `change`, `change_unit`, `sentence`, Phase 1 `F-37` 임포트 검증 | Phase 3 토큰/호환성 `linter`, `formatter`, `snippet` (모두 Candidate-only, `F-33`) |
| **`VP_Exec` (축 `b`)** | `criteria` 필수(`F-09`), `cost_cap`(`N-05`), `D-04`(`harness`/`controlled`), `D-09`(`auth_mode`), `D-18`(더미키 주입) | `run` + `internal/engine`, `runners`, `capture` | `environment`(지문), `experiment`, `experiment_event`(유효 `cost_cap` 포함), `experiment_case`, `case`/`scenario`, `slot-k`, `run_artifact`, `run_context_turn`(9종 `segments_json`), `egress.Authorize` | `run_kind=exploratory` Playground(`D-13`), `mock` 시나리오 재생(`F-39`) — 정식 Verdict에서 완전 격리 |
| **`VP_Debug` (축 `c`)** | `run_kind=experiment` 전용(`D-13`), `env_failed` 모수 제외(`F-12`), 서버 마스킹(`F-13`), `<iframe sandbox>`(`N-10`) | `trace_step`(6종) + `verdict` + `internal/trace`, `grade` | `behaviour_event`(9종), `cleaned_trace`, `grader_result`(논스-격리 무도구 Judge, `N-11`), `verdict`(종료 시 1회 기록), `vote`, 동기화 Diff API(`F-14`), 아티팩트 `(kind, path)` 조회 | CSV/JSON 로컬 Export(`F-15`), Blind Pairwise Vote(`F-13`) |
| **`VP_Reason` (축 `a/c`)** | Author 시작 전용(`D-10a`), 무도구 격리(`F-18`), `local-only` 분석 Loopback Ollama 강제(`D-10d`, `D-16`), `N-11` 정적 스캔 | `review` / `analysis` / `claim` + `internal/review`, `analyse` | `guide_entry`, `guide_set`, `review_finding`(`uncited` 폴백), `lens`, `claim_event`, `version_floor` | 다중 모델 병렬 분석(`F-21`), 사용자 정의 데이터 `lens`(`F-20`), `F-23` 후보 제안 |
| **`VP_Extend` (축 `d`)** | 40-hex SHA 고정(`D-06`), Install Guard(`F-49`, `D-17`), `D-10e`(Data-Class 재시작·Zero-Secret), CSP `default-src 'self'` | `plugin`(`install_id` PK) + `internal/plugins` | `plugin_review`, `plugin_event`, `tree_sha256` 사전 검증(`-32008`), `rlimit`/속도제한(`-32009`), `state/<data_class>`, `cleanedTraceBlob` 전용 이벤트 | 10개 확장점 구현체, 선언적 `uiCards[]`(`F-41`), `$/progress`, `F-34` 규칙 근거(`Q-04`) |
| **`VP_Publish` (축 `e`)** | `max(version, cited) == shareable` 강제(`D-14`), Keychain 토큰(`N-08`), `egress` 경유, Force/Default Push 금지 | `release` + `internal/publish` | 크로스벤더 번들(`F-42`), `shareable`-only `provenance_blob`(`F-43`), `audit` 기록 | `F-44` 실 Agent Client 읽기전용 확인 / 옵트인 설치 + `deployment_smoke_test` (`slot-k` 물리 분리) |
| **`VP_Learn` (축 `f`)** | 비신뢰 워크샵 가드(`D-15`: 40-hex SHA, `private/`/`mcp_servers`/플러그인 자동설치 금지, `allowedTools` 승인, `N-05`) | `tutorial_progress` + `internal/tutorial` | `run_kind=tutorial` 격리 실행, `grade` 자동 채점, 정답 Diff, `F-46` `shareable` 플레이북 내보내기 | `tutorialPack` (이름만 예약, Phase 7 미구현), 가이드 UI 투어 |
| **`VP_Persist` (Infra)** | `N-01`/`N-02`/`N-04`/`N-08`/`N-12`, `D-07`(SQLite+Postgres 이중 방언), `D-10b`(로컬 `age` 암호화), `D-12`(Fail-Closed `redactor`) | `internal/store`, `egress`, `backup`, `sync`, `secrets`, `osx` | 39개 순수 Append-only 테이블, CAS `blobs/<2hex>/<sha256>`, `VACUUM INTO`+`zstd`+`age`+Tar-Slip 복원 검증, `egress` 경유 38테이블 RLS 사전 검사, `login.keychain-db` stdin 래퍼 | 원격 백업 타깃(iCloud / Drive / `storage` 플러그인), 클라우드 동기화(Phase 6) |

---

## 4. X-bar 4대 공리 적용 결과: 발견된 잔존 논리 오류 10건 (`LE-01`–`LE-10`)

정적 AST 파싱과 4대 X-bar 형식 공리(중심성·하위범주화·부가어 비간섭·성분통어 지배)를 전 문서에 적용한 결과, 기존 검토에서 놓쳤던 **심각도 Critical 4건 포함 총 10건의 실질적 논리 오류·계약 누락**을 검출했으며, 이 중 구현 직결 9건(`LE-01`–`LE-09`)을 본 작업에서 즉시 SSOT 문서에 반영·해소했습니다.

| ID | 심각도 | 위반한 X-bar 공리 | 발견된 논리적 오류 / 구조적 모순 | 적용된 해소 조치 (SSOT 반영 완료) |
|---|---|---|---|---|
| **`LE-01`** | **Critical** | C-Command Dominance (`D-18` 무-`UPDATE`) | `05-api-contract.md`의 `POST /api/experiments/{expId}/resume`이 비용 상한을 상향(`raised costCap`)해 실험을 재개하도록 명세했으나, `experiment` 행은 불변이고 `experiment_event` 테이블에 `cost_cap` 컬럼이 없어 **상향된 상한을 저장할 방법이 없는 모순** 발생 | `02-design.md` §11 및 `zoorompt-diagrams.md` Module G의 `experiment_event`에 nullable `cost_cap` 컬럼 추가 (`유효 상한 = COALESCE(최근 비널 event.cost_cap, experiment.cost_cap)`), `05-api-contract.md` 재개 규격 일치화 |
| **`LE-02`** | **Critical** | C-Command Dominance (`D-18` 무-`UPDATE`) | `verdict` 테이블의 PK가 `(experiment_id, case_id, grader_id)`인데, `paused_cost_cap` 시점에 중간 Verdict를 DB에 기록한 뒤 실험을 재개(`resume`)하면 완료 시 **동일 PK에 `UPDATE`가 필요해 `D-18`과 Phase 6 동기화를 위반**하는 충돌 발생 | `02-design.md` §11에 명시 불변식 추가: `verdict` 행은 종료 이벤트(`completed` 또는 `cancelled`) 도달 시 **단 1회 Append**하며, `running`/`paused_cost_cap` 중에는 불변 `run`+`grader_result` 행에서 동적 산출 |
| **`LE-03`** | **Critical** | Subcategorization (SQL FK ↔ Append-Only) | `run.status`는 종료 상태(`passed\|failed\|env_failed\|cancelled`)만 가지므로 `run` 행은 실행 종료 시 삽입되어야 하나, 턴 진행 중 `internal/capture`가 `run_context_turn`을 DB에 즉시 `INSERT`하면 **`FOREIGN KEY (run_id) REFERENCES run(id)` 제약 위반으로 런타임 실패** | `02-design.md` §5.3 & §11에 스테이징-원자 커밋 규칙 명시: 턴마다 콘텐츠 블롭은 `blobs/`에 즉시 원자 기록(크래시 내구성 확보)하고, 실행 종료·취소 시 단일 SQL 트랜잭션으로 `run` + `run_artifact` + `run_context_turn` + `trace_step` + `behaviour_event` + `grader_result`를 일괄 삽입 (`UPDATE` 0건, FK 100% 만족) |
| **`LE-04`** | **Critical** | Subcategorization (비단사 매핑 오류) | `run_artifact`의 PK는 `(run_id, kind, path)`로 한 Run이 복수의 파일(`kind=file`, 예: `report.html`, `chart.png`, `data.csv`)을 생성할 수 있으나, `05-api-contract.md`는 `GET /api/runs/{runId}/artifacts/{kind}/raw`만 정의해 **복수 산출물 파일 구분이 불가능한 논리 오류** 존재 | `05-api-contract.md` §4.4에 목록 조회 `GET /api/runs/{runId}/artifacts` 추가 및 원본 다운로드 라우트를 `GET /api/runs/{runId}/artifacts/raw?kind={kind}&path={relativePath}`(정규 경로 검증 `N-12` 포함)로 교정 |
| **`LE-05`** | **High** | Subcategorization (UI ↔ API 논항 누락) | `02-design.md` §18 워크벤치 UI와 `01-requirements.md`(`F-14`, `F-16`, `F-19`, `F-21`, `F-22`, `F-45`, `F-49`, `N-08`)가 요구하는 읽기·목록·재활성화·시크릿 상태 엔드포인트 19종(`GET` cases/scenarios/experiments/runners/environments/secrets-status/guides/reviews/analyses/claims/plugins/releases/tutorials/workshop-detail, `POST /plugins/{installId}/disable\|reenable`, `PUT/DELETE /secrets/{provider}`)이 `05-api-contract.md`에 누락 | `05-api-contract.md` §4 전반에 19종 엔드포인트 전수 보강 (총 71개 REST 오퍼레이션; `/api/secrets/status`는 `N-08`에 따라 비밀값 없이 `configured: boolean`만 반환) |
| **`LE-06`** | **Medium** | Endocentricity (PK 정체성 불일치) | `D-18` 도입으로 `plugin` 테이블 PK가 `install_id`(ULID)로 분리되었으나, `04-plugin-api.md` §3.3과 `05-api-contract.md` §4.7이 `pluginId`와 `installId`를 혼용해 업그레이드된 동일 `plugin_id`의 구/신 설치 구분이 모호 | `04-plugin-api.md` §3.3에 `plugin.install_id` 불변 설치 레코드 + 업그레이드 시 신규 `plugin`/`plugin_event(upgraded)` 추가 명시, `05-api-contract.md` §4.7 라우트를 `{installId}` 기준으로 정합화 |
| **`LE-07`** | **Medium** | Subcategorization (어휘 집합 불일치) | Spike B에서 실측되고 `testdata/fixtures/context/expected_context_segments.json`에 포함된 `harness_reminder` 세그먼트가 `02-design.md` §5.3 & §18.4의 `segments_json` 목록에서 누락 | `02-design.md` §5.3 & §18.4에 정규 9종 `segments_json` 분류 체계(`harness_system`, `author_prompt`, `skill_body`, `tool_definitions`, `harness_reminder`, `user_input`, `assistant_history`, `tool_results`, `excluded_private`) 고정 |
| **`LE-08`** | **Medium** | Endocentricity (단계 메타데이터 누락) | `01-requirements.md`는 `F-37`을 Phase `1, 3`으로 지정하고 `03-plan.md` Step 3.4가 Phase 3 린터를 구현하나, `03-plan.md` Phase 3 `**Features**:` 헤더에서 `F-37` 누락 | `03-plan.md` Phase 3 `**Features**:` 헤더에 `F-37` 명시 추가 |
| **`LE-09`** | **Low-Med** | C-Command Dominance & Traceability | `tutorial_progress.updated_at` 컬럼명이 `UPDATE`를 암시해 `D-18` 불변 원칙과 어휘 충돌; `02-design.md`에 `F-03`/`F-15`/`F-25`, `zoorompt-diagrams.md`에 `F-21` ID 명시 인용 누락 | `tutorial_progress.updated_at` → `recorded_at` 개명 (`02-design.md` §11, `zoorompt-diagrams.md` Module G) 및 `F-03`, `F-15`, `F-21`, `F-25` 명시 ID 연결 |
| **`LE-10`** | **Deferred (Pre-Ph6)** | C-Command Dominance (`D-12` ↔ `F-01` 해시 불변식) | `prompt_version.id = sha256(manifest)`는 원문 바이트 해시이나, `redacted` 프로젝트가 Phase 6 클라우드 동기화 시 `redactor/redact`를 거치면 바이트가 변형되어 해시가 달라짐. 원문 ID를 유지할지 별도 `redacted_projection` 해시 매핑을 둘지 **Phase 6 착수 전 결정 필요** (`D-12`, `03-plan.md` Step 6.1에 기예고) | Phase 1–5 구현 비차단 항목으로 공식 추적 (`Q-04`와 함께 2대 후속 결정 항목으로 관리; Phase 6 전 작성자 승인 후 `D-19`로 확정 예정) |

---

## 5. X-bar 정합성 최종 판정

1. **중심성(Endocentricity)**: `F-01`–`F-49` (49/49), `N-01`–`N-12` (12/12), `UC-01`–`UC-09` (9/9), 39/39 테이블, 18/18 Go 패키지 모두 단일 소유자(`X⁰`)와 1:1 매핑됨 (**고아 스펙 0건**).
2. **하위범주화(Subcategorization)**: `LE-03`, `LE-04`, `LE-05`, `LE-07` 해소로 UI ↔ REST/WS API ↔ SQLite/Postgres 39테이블 ↔ 골든 픽스처 간 필수 논항 불일치 **0건**.
3. **부가어 비간섭(Adjunct Non-Interference)**: 외부 플러그인, `exploratory` Playground, `tutorial` 실행, Candidate Fix 제안 모두 `prompt_version`·`verdict`·`slot-k` 코어 Head를 변경할 수 없도록 구조적·DB 제약(`CHECK`, Append-only, `tree_sha256`, `D-10e`, `D-13`)으로 격리됨.
4. **성분통어 지배(C-Command Dominance)**: `LE-01`, `LE-02`, `LE-09` 해소로 **39개 테이블 전수 `UPDATE` 0건(`D-18`)** 및 **24행 `internal/egress` 정책 전수 지배(`06-security-matrix-and-redteam.md`)**가 논리적 모순 없이 성립함.
5. **명시적 보류 항목 (2건, Phase 1–3 비차단)**: `Q-04` (`F-34` `rule_evidence` 스키마 — Phase 4 전 확정) 및 `LE-10` (`D-12` `redacted` 클라우드 동기화 해시 매핑 — Phase 6 전 확정).
