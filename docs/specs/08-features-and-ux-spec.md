# zoorompt 비전 · 핵심 기능 · 유저 경험(UX) 전체 명세 및 추론 기능 제안서

> **목적**:
> 1. `zoorompt`의 **툴 목적, 제품 비전, 핵심 기둥**을 명확히 정의하고,
> 2. 현재 확정된 **전체 기능(`F-01`–`F-49`, `N-01`–`N-12`)과 유저 경험(UX) 스펙**을 단 하나의 누락도 없이 체계적으로 리스트업하며,
> 3. 작성자가 아직 명시적으로 언급하지 않았으나 실제 프로덕션 프롬프트/스킬 엔지니어링과 디버깅 현장에서 필수적으로 요구되는 **추론 기능(`INF-01`–`INF-16`)**을 별도 검토 테이블로 분리 제안합니다.
>
> **기준 스펙**: [00-decisions.md](00-decisions.md) (`D-01`–`D-18`) · [01-requirements.md](01-requirements.md) · [02-design.md](02-design.md) · [04-plugin-api.md](04-plugin-api.md) · [05-api-contract.md](05-api-contract.md) · [06-security-matrix-and-redteam.md](06-security-matrix-and-redteam.md) · [07-ast-xbar-and-logic-audit.md](07-ast-xbar-and-logic-audit.md) · [PRODUCT.md](../../PRODUCT.md)

---

## 1. `zoorompt`의 핵심 기능 · 툴의 목적 · 비전

### 1.1 왜 `zoorompt`가 존재하는가? (툴의 목적)

프롬프트와 에이전트 스킬(`SKILL.md`, 시스템 프롬프트, 플러그인)은 일반 소프트웨어 코드와 본질적으로 다릅니다. 의미가 동일해 보여도 **단어 하나, 문장 순서, 포맷, 줄바꿈, 하네스의 숨은 시스템 프롬프트, 번들 스킬, 작업 폴더(`cwd`), 이전 턴의 컨텍스트 누적**에 따라 LLM의 도구 호출과 출력 품질이 극적으로 변합니다.

그럼에도 현재 프롬프트 엔지니어링의 현실은 원시적입니다:
- **직관 기반 수정**: 문장을 고치고 몇 번 채팅해보고 "나아진 것 같다"고 추정합니다.
- **오염된 실행 환경**: 이전 대화 메모리, 개인 `CLAUDE.md`, 전역 MCP, 설치된 스킬이 몰래 끼어들어 변경의 진짜 원인을 가립니다.
- **블랙박스 컨텍스트와 JSON 로그**: LLM에게 실제로 어떤 시스템 프롬프트·도구 스키마·리마인더가 몇 토큰 들어갔는지 모르고, LLM이 왜 그 도구를 골랐는지 난해한 JSON 로그 속에서 헤맵니다.
- **기밀 유출과 공급망 위험**: 사내 기밀 프롬프트를 클라우드 평가 툴에 올릴 수 없고, 검증되지 않은 외부 플러그인이나 프롬프트 인젝션이 로컬 API 키와 파일을 위협합니다.

**`zoorompt`의 목적**은 이 모든 문제를 끝내고, **Remix IDE가 스마트 컨트랙트 개발자에게 제공한 6단계 완성형 워크벤치(`a` 작성 → `b` 실행 → `c` 디버깅 → `d` 플러그인 → `e` 배포 → `f` 교육)**를 **비결정론적 LLM 프롬프트·스킬 엔지니어링에 맞는 과학적·시각적·로컬 우선 IDE**로 구현하는 것입니다.

### 1.2 제품 비전 (Product Vision)

> **"직관으로 감을 잡던 프롬프트 작성을, 5살도 이해하는 시각적 의사결정 디버깅과 과학적 A/B 인과 검증 기반의 로컬 우선 엔지니어링으로 전환한다."**

- **단기 비전 (Phase 1–2 — Personal Scientific Workbench)**: 단일 Go 바이너리 하나로 macOS 로컬에서 Claude Code·Claude API의 격리 A/B 실험, 턴별 컨텍스트 원장(`F-47`), 5살도 이해하는 시각 의사결정 타임라인 분기점 디버거(`F-40`), 동기화 `v1↔v2` Diff 스튜디오(`F-14`), 블라인드 투표를 완결합니다.
- **중기 비전 (Phase 3–5 — Safe Ecosystem & Causal Knowledge Base)**: 3계층 보안 가드(`F-49`)로 안전한 플러그인 생태계, 모델별 계층 가이드 리뷰, 로컬 Loopback Ollama 기반 기밀 유지 다관점 Lens 분석과 Claim 검증, 문장별 히스토리 검색, 암호화 백업과 `shareable` 전용 GitHub 릴리스를 완성합니다.
- **장기 비전 (Phase 6–7 — Cross-Vendor Prompt Engineering Standard)**: OpenAI/ChatGPT, Codex, Antigravity까지 통합하고, 개인 Postgres/S3 클라우드 RLS 동기화와 실제 검증된 A/B 실험에서 바로 생성되는 모델별 인터랙티브 튜토리얼 워크샵으로 **조직과 커뮤니티가 "근거 있는 프롬프트 지식"을 축적·교육하는 표준 도구**로 진화합니다.

### 1.3 핵심 6대 기둥 (Core Pillars)

| 기둥 | 한 줄 요약 | 기존 도구(LangSmith / Promptfoo / Remix) 대비 본질적 차별점 |
|---|---|---|
| **1. 격리된 과학적 실험실** | 고정 `slot-k`, 빈 `env`, `--bare`/`harness` 이중 모드, `(i+r)%2` 교차 A/B, 9-4 & Fisher 판정 | 단순 프로덕션 트레이스 로깅이 아니라 **환경 변수를 통제한 인과 실험** 수행 |
| **2. 투명한 세션 컨텍스트 원장** | 127.0.0.1 Capture Proxy + 아웃바운드 키 주입으로 턴별 실제 전송 컨텍스트 9종 세그먼트 기록 | "내가 쓴 프롬프트"가 아니라 **"LLM이 실제로 본 전체 컨텍스트"**와 `v1↔v2` 토큰·캐시 변화를 대조 |
| **3. 5살도 이해하는 시각 디버거** | 원시 JSON을 6단계 의사결정 흐름도로 번역 + Arm A/B 최초 분기점 ↔ 프롬프트 Change Unit 직결 | 복잡한 트레이스 트리 대신 **"어느 단계에서 갈라졌고 어떤 문장 때문인가"**를 5초 만에 직관 파악 |
| **4. 3계층 보안 가드 & CISO 심층 방어** | 단일 `internal/egress`, 비동기화 Keychain, 1회용 `#code`, Opaque iframe, 논스-격리 Judge, `tree_sha256` 잠금 | 로컬 기밀(`local-only`) 무유출과 악성 플러그인·인젝션·XSS·토큰 탈취를 아키텍처 수준에서 원천 차단 |
| **5. Candidate-Only 무오염 워크플로우** | 39개 순수 Append-only 테이블(`UPDATE` 0건) + 모든 린트/리뷰/AI 제안은 새 후보 버전으로만 생성 | AI나 플러그인이 원본을 몰래 수정 불가; 모든 채택은 작성자의 실험 검증 후 결정 |
| **6. 검증 → 배포 → 교육 순환 루프** | `shareable` 전용 GitHub 릴리스 + 실클라이언트 스모크 테스트 + 검증 실험의 모델별 워크샵 변환 | 실험에서 끝나는 도구가 아니라 **작성·검증·배포·교육이 하나의 IDE에서 닫히는 루프** |

---

## 2. 확정 기능 전체 명세 (Zero-Omission Feature Catalog: `F-01`–`F-49` & `N-01`–`N-12`)

### 2.1 축 `a`: 작성 · 버전 · 프리플라이트 검증 (`UC-01`, `UC-05`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-01** | 프롬프트/스킬 버전 임포트 & 계보 | 1 | 바이트 원형 Manifest SHA-256 ID 생성(`.git`/`.DS_Store`/`private/` 제외), `version_lineage`로 부모·라벨 연결 | Explorer · `POST /api/projects/{id}/versions/import` |
| **F-02** | 3-Pass Change Unit 분해 | 1 | 구조(YAML/헤더 재정렬)→블록/문장(한·영 규칙, URL·코드블록 보호)→단어(≤3단어 `word`, 공백 `format`) 자동 분류 | Diff Gutter · `POST /api/changes` |
| **F-03** | UI 에디터 편집 & 불변 버전 저장 | 2 | CodeMirror 6 편집 후 저장 시 부모에 연결된 새 불변 `prompt_version` + `version_lineage` 생성 | Editor Tab · `POST /api/projects/{id}/versions` |
| **F-37** | 프리플라이트 구조·토큰·호환성 검증 | 1, 3 | Ph1: 모델 호출 0회 임포트 검사(`SKILL.md` frontmatter, 누락 참조, `private/`); Ph3: 섹션별 토큰 예산·하네스 호환성 `linter` | Inline LSP Diagnostics · `POST /api/plugins/{installId}/invoke` |

### 2.2 축 `b`: 실행 · 격리 환경 · 멀티 러너 · 세션 컨텍스트 원장 (`UC-02`, `UC-03`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-04** | 테스트 케이스·채점기 정의 & `claude plugin eval` 임포트 | 1 | `file`, `regex`, `behaviour`, 논스-격리 무도구 `llm`, `plugin` 채점기 및 기존 eval 스위트 무수정 임포트 | Cases Panel · `GET/POST /api/projects/{id}/cases` |
| **F-05** | 매 실행 완전 격리 세션 (`slot-k`) | 1 | Run당 신규 OS 프로세스, 빈 `env`, 고정 `slot-k/home·work`, `--no-session-persistence`, `system/init` Allow-list(CLI 내장 기준선 포함) 검증 | Slot Isolation · `internal/runners`, `engine` |
| **F-06** | 이중 하네스 모드 (`harness` / `controlled`) | 1 | `harness`: 실제 CLI 버전 고정 + Capture Proxy로 실제 시스템 프롬프트/도구 기록; `controlled`: `--bare` + 작성자 시스템 프롬프트만 전송 | Top Bar Mode Switch · `environment` |
| **F-07** | 모델·Effort 고정 및 실제 응답 모델 검증 | 1 | 폴백 금지; 트레이스에서 `answered_models` 추출 후 불일치 시 실패 처리 | Run Badge · `GET /api/runs/{id}` |
| **F-08** | 실행 환경 지문(`environment` Fingerprint) | 1 | runner, version, mode, `auth_mode`, model, effort, tools, settings/allow-list 해시, OS를 지문화; 실험 중 변화 시 `env_failed` | Environment Selector · `GET /api/environments` |
| **F-09** | 정식 A/B 실험 실행 제어 | 1 | 시작 전 불변 `criteria` 필수, `(i+r)%2` 교차 실행, 동시성 슬롯 풀, 사전 비용 추정·상한(`paused_cost_cap`→`resume` 상향), 프로세스 그룹 취소 | Experiment Runner · `/api/experiments/*` |
| **F-10** | 실행 산출물 전수 수집 (`private/` 배제) | 1 | 원시/정제 트레이스, 최종 답변, 작성 파일(`private/` 미수집 삭제), 비용, 토큰, 소요시간, 종료상태 원자 저장 | Artifacts Drawer · `GET /api/runs/{id}/artifacts` |
| **F-32** | 신뢰 코어 러너 & 사후 읽기전용 이벤트 경계 | 1 | 러너는 Go 컴파일 코어 확장 전용; 외부 플러그인은 실행 중 Run에 절대 개입 불가 | Core Boundary · `internal/runners` |
| **F-35** | Claude Code & Claude API 러너 | 1 | Phase 1 기본 러너 2종, `F-05`–`F-08` 격리 + `F-47` 컨텍스트 캡처 완전 지원 | Runner Picker · `GET /api/runners` |
| **F-36** | Codex & Antigravity 러너 확장 | 7 | Phase 7에서 `CodexRunner`(`ReportsModel/Cost=false`), `AntigravityRunner`(`ReplaceSystemPrompt=false`) 실격리 검증·탑재 | Runner Picker · `GET /api/runners` |
| **F-38** | 인터랙티브 Playground 빠른 실행 (`D-13`) | 2 | `slot-k` 격리 유지하면서 `run_kind=exploratory`로 수 초 내 단일/멀티턴 스트리밍 실행 (정식 Verdict 완전 배제) | Playground Tab · `POST /api/playground/runs` |
| **F-39** | 멀티턴 시나리오 녹화 & 결정론적 재실행 | 2 | 대화 시나리오 JSON 저장 후 버전별 재실행(CLI 비모킹 멀티턴 Spike E 검증 완료; API/`controlled`는 `mock` 지문 분리) | Scenarios Panel · `GET/POST /api/projects/{id}/scenarios` |
| **F-47** | 세션별 LLM Context 인벤토리 & 원장 | 1, 2 | 127.0.0.1 Capture Proxy / Direct API가 턴별 9종 `segments_json`·토큰·캐시·`private/` 배제 내역을 인증 헤더 제거 후 기록 및 v1↔v2 Context Diff 제공 | Right Context Inspector · `GET /api/runs/{id}/context` |
| **F-48** | 로컬 Loopback Ollama & OpenAI/ChatGPT 러너 (`D-16`) | 4, 7 | Ph4: 다이얼 시점 Loopback(`127.0.0.0/8`, `::1`) 검증 Ollama로 `local-only` 분석 실행; Ph7: OpenAI/ChatGPT API 러너 추가 | Runner Picker · `GET /api/runners` |

### 2.3 축 `c`: 결과 판정 · 시각 디버깅 · 동기화 Diff · 블라인드 평가 (`UC-04`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-11** | 케이스·채점기별 통계 판정 (9-4 & Fisher) | 1 | 통과 건수, 9-4 채택 기준, 양측 Fisher 정확검정 `p`-value 동시 표시 (단일 "유의" 배지 금지, `R-04`) | Verdict Matrix · `GET /api/experiments/{id}` |
| **F-12** | 9종 행동 이벤트 & 환경 실패(`env_failed`) 분리 | 1 | `tool_call`, `tool_result`, `command`, `file_read`, `file_write`, `permission_denied`, `install_attempt`, `network_attempt`, `skill_load` 집계 및 환경 실패 모수 제외 | Behaviour Summary · `GET /api/runs/{id}` |
| **F-13** | 서버 마스킹 블라인드 쌍대 투표 | 2 | 서버가 `shown_first` 무작위화 및 `arm`/`version` 식별자 완전 제거 후 응답; DOM/네트워크 노출 0건 | Blind Vote Modal · `/api/experiments/{id}/blind-*` |
| **F-14** | 결과 대시보드 & 동기화 `v1↔v2` Diff 스튜디오 | 2 | 실험 목록, 케이스/채점기 표, 상단 Prompt/Skill MergeView + 하단 응답/JSON/파일 Diff + Context Diff + `D-09` 교란 경고 통합 | Synced Diff Studio · `GET /api/diffs/synchronized` |
| **F-15** | 실험 결과 CSV / JSON 내보내기 | 2 | Run당 1행 Export (`case, arm, model, effort, pass, failed_graders, cost`); 공유/동기화 경로의 `redacted`는 `redactor` 필수(`D-12`) | Export Action · `GET /api/experiments/{id}/export` |
| **F-40** | 5살도 이해하는 시각 의사결정 타임라인 & 분기점 디버거 | 2 | 6종 `trace_step`을 평이한 한글/영문 시각 흐름도로 렌더링, 노드 클릭 시 입력·컨텍스트·도구 상세 확인, Arm A/B 듀얼 레인 최초 분기점 강조 및 Change Unit 점프 | Visual Timeline Tab · `GET /api/runs/{id}/timeline`, `/divergence/{other}` |

### 2.4 축 `a/c`: 계층 가이드 리뷰 · 다관점 Lens 분석 · Claim & 히스토리 (`UC-05`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-16** | 3계층 프롬프트 가이드 라이브러리 | 3 | `common` + `vendor/*` + `model/*` (출처 URL, 수집일, 원문 인용, 해시) 조합 | Guide Composer · `GET/POST /api/guides`, `/guides/compose` |
| **F-17** | 가이드 근거 인용 리뷰 & `uncited` 강등 | 3 | 모든 리뷰 지적 사항은 조합된 가이드 원문 인용 검증; 날조·미일치 시 `uncited` 자동 강등 | Review Drawer · `GET/POST /api/reviews` |
| **F-18** | 리뷰·테스트 세션 완전 격리 | 3 | 무도구 독립 API 세션에서 실행; 러너는 `review` 테이블 접근 불가 | Architecture Invariant · `internal/review` |
| **F-19** | 리뷰어 모델·Effort 기록 및 프로젝트별 캐시 | 3 | `(project, version, guide_set, model, effort, lens_version)` 캐시 적중 시 모델 호출 0회 즉시 반환 | Review Cache Badge · `GET/POST /api/reviews` |
| **F-20** | 버전 관리 데이터 기반 분석 Lens | 4 | 코드 변경 없이 데이터로 `lens` 추가·버전 관리 (초기 Lens: Change Unit 축 대응) | Lens Registry · `GET/POST /api/lenses` |
| **F-21** | 다중 모델 병렬 Lens 분석 | 4 | 분석 모델·Effort·`inputs_hash` 기록해 동일 실험에 여러 모델 분석을 병렬 보관 (`local-only`는 Loopback Ollama 전용) | Analysis Tab · `GET/POST /api/experiments/{id}/analyses` |
| **F-22** | Claim 가설 → 검증/반증 생명주기 | 4 | 근거 Run을 인용한 `claim` 생성 후, 후속 실험 Verdict를 `claim_event`로 연결해 `hypothesis → verified \| refuted` 전이 | Claims Board · `GET /api/projects/{id}/claims`, `POST /api/claims/{id}/link-experiment` |
| **F-23** | 보안 스캔된 다음 버전 후보 제안 | 4 | 가이드·Claim·과거 결과로 후보 수정안 생성 → 정적 보안 스캔(`N-11`) → `version_floor` 부여된 새 후보 버전으로 저장 (자동 채택 금지) | Suggestion Preview · `POST /api/projects/{id}/versions` |
| **F-24** | 문장·단어·Change Unit·모델 교차 히스토리 검색 | 4 | 특정 문장을 추가/제거한 모든 과거 실험과 모델별 효과를 즉시 역추적 | History Search · `GET /api/search/history` |

### 2.5 축 `d`: 표준 플러그인 생태계 & 3계층 보안 가드 (`UC-06`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-28** | 로컬 폴더 / 40-hex 커밋 고정 Git 설치 & 권한 승인 | 3 | `main`/태그 설치 거부; `publisher`/`signature` 예약 필드; 권한 상승 업그레이드 시 재스캔·재승인 | Plugin Install Wizard · `POST /api/plugins/install` |
| **F-29** | 언어 무관 stdio JSON-RPC 2.0 & LSP 진단 | 3 | `Content-Length` 프레이밍(16 MiB 상한, fail-fast), LSP 형태 진단·범위·심각도·수정안 반환 | Editor Diagnostics · `POST /api/plugins/{installId}/invoke` |
| **F-30** | 10종 확장점 생태계 | 3–7 | `linter`, `reviewer`, `formatter`, `snippet`, `guidePack`, `runner`(코어), `grader`, `lens`, `storage`, `redactor`(Ph4) (`tutorialPack` 예약) | Plugin Manager · `GET /api/plugins` |
| **F-31** | 권한·Data-Class 필터링 이벤트 버스 | 3 | 7종 이벤트(`prompt.changed` 결정론적 린터 전용, `run.completed` `cleanedTraceBlob` 전용 등) 구독·등급 필터링 및 `D-12` 레닥션 후 전달 | Host Event Bus · `internal/plugins` |
| **F-33** | Candidate-Only 보안 스캔 수정안 미리보기 | 3 | 포매터·린터·리뷰어 수정안을 정적 보안 스캔(`N-11`) 후 MergeView로 제시; 수락 시 새 후보 버전 생성 + 원클릭 A/B 실험 | Fix Diff Sheet · `POST /api/projects/{id}/versions` |
| **F-34** | 린트 규칙 근거 등급 연결 (`Q-04`) | 4 | 규칙별 `guide-only` / `one-experiment` / `reproduced` 호스트 산출 근거와 연결 실험 목록 표시 | Rule Inspector · Phase 4 (`Q-04`) |
| **F-41** | 커밋 고정 카탈로그 & 무스크립트 선언적 `uiCards[]` | 3 | 카탈로그 탐색 + 호스트 허용 컴포넌트(`callout`, `metric-table`, `key-value`, `markdown-sanitized`)만 CSP `default-src 'self'` 하에 안전 렌더링 | Plugin Catalog & Cards · `GET /api/plugins/catalog` |
| **F-49** | 3계층 플러그인 보안 가드 · 무결성 잠금 · 리뷰 (`D-17`) | 3 | ① Install Guard 정적 스캔(Risk Report), ② Trust Tiers(`core`/`verified`/`reviewed-local`/`unverified`) & `plugin_review`·폐기 목록, ③ 스폰 전 `tree_sha256` 검증(`-32008`) + `rlimit` + RPC 속도제한(`-32009`) + Data-Class 프로세스 재시작 | Security Guard Report · `/api/plugins/scan`, `/disable`, `/reenable`, `/revoke` |

### 2.6 축 `e` & `f` & 인프라: 배포 · 튜토리얼 · 저장/백업/동기화 (`UC-07`, `UC-08`, `UC-09`)

| ID | 기능명 | Phase | 핵심 동작 및 계약 | 연결 UI / API |
|---|---|---:|---|---|
| **F-42** | 크로스벤더 릴리스 패키징 | 5 | Claude Code(`.claude-plugin`+`marketplace.json`), Codex(`.agents/skills`), Antigravity(`.antigravity-plugin`) 번들 생성·검증 | Publish Studio · `POST /api/publish/package` |
| **F-43** | `shareable` 전용 GitHub PR / Tag / Release (`D-14`) | 5 | `max(version, cited) == shareable`만 허용(`redacted`/`local-only` 차단), Keychain 토큰·`egress` 경유, Force/Default Push 금지 | Publish Studio · `POST /api/publish/github`, `GET /api/projects/{id}/releases` |
| **F-44** | 실 Agent Client 읽기전용 확인 & 옵트인 설치/스모크 테스트 | 7 | 기본 읽기전용 상태 조회; 옵트인 설치 시 명령·경로 미리보기, 명시 확인, 이전상태/Undo 기록, `slot-k`와 물리 분리된 스모크 테스트 | Live Client Card · `GET/POST /api/publish/live-client` |
| **F-45** | 선언적 Git 모델별 인터랙티브 튜토리얼 (`D-15`) | 7 | 40-hex SHA 고정 워크샵(`common`/`vendor`/`model` 태그, starter/cases/graders/hints/verified answer) 격리 자동 채점(`run_kind=tutorial`) | Tutorials Workspace · `GET /api/tutorials/*`, `POST /api/tutorials/import`, `/check` |
| **F-46** | 검증된 `shareable` 실험의 워크샵 플레이북 내보내기 & UI 투어 | 7 | 검증된 A/B 실험과 Claim을 재사용 가능한 튜토리얼 스텝으로 내보내기 + 온보딩 UI 투어 | Export Playbook · `POST /api/tutorials/export-step` |
| **F-25** | 로컬 우선 Append-only 저장소 & CAS 블롭 | 1 | 무네트워크 SQLite(39테이블) + `blobs/<2hex>/<sha256>` 중복 제거 저장 | Local Store · `internal/store` |
| **F-26** | 로컬 암호화 증분 백업 & Tar-Slip 안전 복원 검증 | 5 | `VACUUM INTO` + `tar`/`zstd` + 로컬 `age` 암호화(비동기화 Keychain + 복구코드), iCloud/Drive/`storage` 타깃, 필수 Tar-Slip 안전 복원 검증 | Backup Panel · `POST /api/backup/run`, `/verify` |
| **F-27** | Postgres(RLS 전수 검사) + S3 클라우드 동기화 | 6 | `egress` 경유 38테이블 `pg_class.relrowsecurity` 전수 확인, `local-only` 0바이트 송출, `redacted` Fail-Closed 동기화 | Cloud Sync Panel · `POST /api/sync/run` |

### 2.7 비기능 및 CISO 보안 불변식 (`N-01`–`N-12`)

| ID | 보안 / 비기능 불변식 | 강제 메커니즘 | 레드팀 검증 |
|---|---|---|---|
| **N-01** | 로컬 우선 & 단일 `internal/egress` 관문 | 모든 외부 전송(프록시·LLM·GitHub·Drive·RLS 검사 포함) `egress` 경유 및 `audit` 기록 | `RT-05`, `RT-10`, `RT-12` |
| **N-02** | 단방향 기밀 래티스 & Fail-Closed Redaction | `shareable < redacted < local-only`, `D-10a`–`D-10f`, `D-12` | `RT-09`, `RT-10`, `RT-12` |
| **N-03** | 로컬 서버 네트워크 격리 | `127.0.0.1:<random>`, `Host`/`Origin`/`Sec-Fetch-Site`, 무-CORS, `Cache-Control: no-store`, CSP `default-src 'self'` | `RT-01`, `RT-02` |
| **N-04** | 39테이블 순수 Append-only | 코어 행 `UPDATE` 0건(`D-18`), 정정·상태 전이는 이벤트 행 추가 | `LE-01`–`LE-03` 해소 |
| **N-05** | 사전 비용 가시화 & 강제 상한 | 실험·리뷰·분석·튜토리얼 사전 추정치 표시 및 초과 시 자동 정지 | `POST /api/experiments/estimate` |
| **N-06** | 단일 CGO-free Go 바이너리 & API 전용 UI | `CGO_ENABLED=0`, 임베디드 정적 웹 번들, 쉘 바인딩 0건 | CI `otool -L` |
| **N-07** | 저장소 내 원시 데이터·DB·결과 절대 금지 | `.gitignore`, `AGENTS.md`, 런타임 `git rev-parse` 거부, 수작업 익명 픽스처만 허용 | CI pre-commit |
| **N-08** | Zero-Secret Keychain 저장 | `/usr/bin/security -i` stdin → 비동기화 `login.keychain-db` (`Spike D`); DB/URL/로그/argv 0바이트 | `RT-04`, `RT-05` |
| **N-09** | macOS 우선 OS 추상화 | `internal/osx` 인터페이스 뒤 `darwin` 구현 분리 | `D-08` |
| **N-10** | Anti-XSS · Opaque Sandbox · 토큰 탈취 방어 | 1회용 `#code`→`HttpOnly; SameSite=Strict`, Opaque `<iframe sandbox>`, 아웃바운드 키 주입 | `RT-01`, `RT-03`, `RT-04` |
| **N-11** | 프롬프트 인젝션 & 간접 인젝션 방어 | 논스 구분자 격리, Judge/Review/Analyse 무도구 추론, JSON 스키마 파싱, 후보 수정안 정적 스캔 | `RT-06`, `RT-07` |
| **N-12** | 시큐어 코딩 · 경로/아카이브 봉쇄 | 정규 심링크 해소 경로 봉쇄(`private/`·워크샵·플러그인·Tar-Slip `../`), 크기·타임아웃·속도제한 | `RT-08`, `RT-11` |

---

## 3. 유저 경험(UX) 상세 스펙

### 3.1 상태 인지형 첫 화면 전략 (Smart State-Aware Entry — `A2` 설계 결정)

보통 IDE는 에디터+플레이그라운드를 기본으로 열지만, `zoorompt`는 **프로젝트의 현재 성숙도에 따라 첫 화면(First Viewport)을 지능적으로 전환**하여 두 가지 작업 리듬 모두에서 클릭 0회로 즉시 본업에 진입하게 합니다:

1. **초기 작성 단계 (`version ≤ 1` 또는 실험 `0건`) → `Author & Playground Workbench` 기본 진입**:
   - 좌측 파일 트리(`SKILL.md` / `resources/`) + 중앙 CodeMirror 6 에디터(인라인 LSP 진단·가이드 Hover) + 우측 Live Playground & 턴별 Context Ledger.
   - 작성 → 1-클릭 Playground 실행 → "방금 LLM 컨텍스트에 뭐가 들어갔는가" 확인 → 수정 후 v2 저장까지 매끄러운 초기 루프를 보장합니다.
2. **비교·디버깅 단계 (`version ≥ 2` 또는 완료된 실험 존재) → `Visual Decision Timeline & Synced v1↔v2 Diff Studio` 기본 진입 (또는 직전 작업 탭 복원)**:
   - 상단 동기화 `v1↔v2` Prompt Diff와 중앙 6단계 시각 의사결정 타임라인(Arm A/B 최초 분기점 `"여기서 달라짐"` 강조), 우측 세션 컨텍스트 원장을 한 화면에서 즉시 대조합니다.
3. **무마찰 단축키 전환**: `⌘1` Editor+Playground · `⌘2` Synced v1↔v2 Diff · `⌘3` Visual Decision Timeline · `⌘4` Review & Lens · `⌘5` Plugins & Security Guard · `⌘6` Publish & Tutorials · `⌘K` Command Palette.

### 3.2 2단계 점진적 정보 공개 (Progressive Disclosure: "5살도 이해하는" 층 ↔ 전문가 층)

| 영역 | 기본 레이어 (Plain-Language Visual Story — 5초 이해) | 드릴다운 레이어 (Senior Engineer Inspection — 1클릭 전개) |
|---|---|---|
| **시각 의사결정 타임라인 (`F-40`)** | 6개 아이콘·색상·도형 노드(`1. 뇌에 입력됨` → `2. 모델 판단` → `3. 스킬 활성화` → `4. 도구 실행` → `5. 결과 확인` → `6. 최종 답변`)와 평이한 한글/영문 1줄 요약 + `"여기서 달라짐"` 분기 배지 | 노드 클릭 시 우측 Inspector에 원본 도구 인자, `behaviour_event`, 토큰·지연시간(ms), 연결된 `SKILL.md` 라인 및 `change_unit` diff, `cleaned_trace` JSON 표시 |
| **세션 컨텍스트 원장 (`F-47`)** | Turn 1..T 가로 누적 컬러 막대(시스템 지침 / 내 프롬프트 / 스킬 / 도구 / 사용자 / 이전 대화) + 캐시 절감률 + `"private/ 제외됨 · 인증키 제거됨"` 보안 배지 | 세그먼트 클릭 시 실제 전송된 원문 텍스트 블록, 정확 토큰 수, `cache_control` 적중/미스 경계, v1↔v2 컨텍스트 줄 단위 Diff |
| **통계 판정 (`F-11`, `F-12`)** | `"Arm B 우세 (5/5 vs 2/5, 환경오류 1건 별도)"` + 직관적 통과 도트 매트릭스 | 9-4 판정 근거, 양측 Fisher `p`-value, 케이스·채점기별 사유, `D-09` `auth_mode` 교란 경고 배너 |
| **플러그인 보안 가드 (`F-49`)** | 신호등형 Risk Report(`안전 / 주의 / 차단`) + 4개 권한 요약 칩(네트워크·파일·LLM·기밀등급) | 정적 스캔 탐지 라인, `40-hex` 커밋 SHA, `tree_sha256` 해시, Seatbelt `sandbox-exec` 프로필, `plugin_review` 체크리스트 |

### 3.3 필수 UI 상태·피드백·접근성 매트릭스 (`impeccable` Operate 기준)

- **시스템 테마 자동 추종 (`A1` 확정)**: OS `prefers-color-scheme`을 자동 감지해 **Light / Dark 양쪽 모두 1급 시맨틱 토큰(대비 ≥ 4.5:1)**으로 렌더링하며, Top Bar에서 즉시 수동 전환 가능.
- **색맹 안전 이중 인코딩**: Diff 추가/삭제, Pass/Fail/EnvFail, 분기점, `local-only`/`redacted`/`shareable` 배지는 색상 단독 사용을 금지하고 반드시 **고유 아이콘 + 기호(`+`/`-`/`≠`/`🔒`) + 텍스트 라벨**을 병행합니다.
- **모든 인터랙티브 컴포넌트 7대 상태 완비**: `default`, `hover`, `focus-visible`(키보드 링), `active`, `disabled`, `loading`(스켈레톤 — 콘텐츠 중앙 스피너 금지), `error`(원인 + 복구 버튼 명시).
- **가르치는 빈 상태(Teaching Empty States)**: 프로젝트·실험·플러그인이 비어 있을 때 "없음" 대신 1-클릭 샘플 픽스처 불러오기(`sample-chart-skill`) 또는 첫 실험 시작 가이드를 제공.
- **비용·보안·격리 상시 가시성**: Top Bar에 `[Project] [DataClass Badge] [Runner/Mode] [Session Cost / Cap] [Theme]`를 고정 배치하고, `local-only` 프로젝트는 한눈에 구분되는 고정 보안 칩으로 표시.
- **비차단 인라인 우선 원칙**: 모달은 집중 보호가 필수인 **블라인드 쌍대 투표(`F-13`)**, **기밀 등급 상승 확인(`D-10f`)**, **원격 백업 동의(`D-10b`)**, **실클라이언트 설치 확인(`F-44`)**에만 제한적으로 사용하며, 나머지는 모두 우측 Drawer·Split Pane·인라인 배너로 처리합니다.

---

## 4. 미언급 추론 필요 기능 검토 제안 테이블 (`INF-01`–`INF-16`)

> **거버넌스 안내 (`AGENTS.md`)**: 아래 16개 기능은 작성자의 원본 요구사항에는 명시되지 않았으나, 시니어 아키텍트·디버깅 툴 설계자·서비스 기획자·CISO 관점에서 실제 `zoorompt` 사용 시 높은 빈도로 부딪히게 될 공백을 추론해 정리한 **제안 목록**입니다. 작성자 승인 전까지 `00-decisions.md` 및 Phase 1 코드 범위에는 자동 편입하지 않습니다.

| ID | 영역 | 추론 기능명 & 필요성 (해결하는 공백) | 기대 UX 및 엔지니어링 효과 | 보안·아키텍처 영향 | 권장 Phase | `D-xx` 승인 필요 |
|---|---|---|---|---|---:|---|
| **`INF-01`** | 테스트 데이터 | **프롬프트 템플릿 변수 & 파라미터 데이터셋 매트릭스 (`{{var}}`)** — 동일 스킬/프롬프트를 10–50개 입력 변수 조합으로 검증할 때 `case`를 수작업 복제해야 하는 번거로움 해소 | CSV/JSON 데이터셋 바인딩으로 대량 변형 케이스 일괄 생성 및 변수별 실패 패턴 집계 | `case` 해시 산출 시 치환 완료 입력 기준 유지 (`D-10f` 준수) | Phase 2 | 권장 |
| **`INF-02`** | 격리 신뢰성 | **하네스 CLI 자동 업그레이드 드리프트 감지기 (`R-01` 능동 방어)** — Homebrew/npm이 `claude` 버전을 조용히 올리면 과거 실험과 시스템 프롬프트가 달라져 비교가 왜곡됨 | 실행 전 이전 기준 CLI 버전·`system_prompt_hash`와 차이를 자동 감지해 `"하네스 버전 변경됨: 시스템 프롬프트 Diff 보기"` 배너 표시 | `environment` 지문과 `system_prompt_hash` 비교(기존 스키마 재사용, 추가 테이블 불필요) | Phase 1–2 | 선택 |
| **`INF-03`** | 컨텍스트·비용 | **프롬프트 캐시 브레이크포인트 시뮬레이터 (`cache_control` 분석)** — Spike B에서 확인된 `cache_control` 프리픽스 캐시가 턴 간 또는 `v1↔v2` 간 어느 줄에서 깨졌는지 표시 | Context Inspector에서 캐시 적중(초록)/캐시 미스 원인 줄(주황)을 표시해 입력 토큰 비용 50–80% 절감 포인트 직관 노출 | `run_context_turn.segments_json` + `tokens_cached` 기반 순수 로컬 연산 | Phase 2 | 선택 |
| **`INF-04`** | 실행 안정성 | **글로벌 패닉 킬 스위치(`⌘.`) & 고아 슬롯 자동 정리기** — 에이전트 무한 도구 루프나 앱 비정상 종료 시 `runs/slot-k/` 잔여 프로세스·임시 파일이 남는 문제 방지 | 상태바 상시 `Emergency Stop (⌘.)`으로 모든 활성 프로세스 그룹 즉시 종료; 부팅 시 미완료 고아 슬롯 정리 및 `audit` 기록 | `internal/engine` 프로세스 그룹 관리 + `internal/osx` 크래시 복구 | Phase 1 | 권장 |
| **`INF-05`** | 통계 신뢰성 | **사전 통계 검정력 & 최소 반복수 계산기 (`R-04` 보완)** — `runs_per_case=3`은 수학적으로 Fisher `p < 0.05` 도달 자체가 불가능한데 이를 모르고 실험 비용을 소모하는 문제 방지 | 실험 생성 화면에서 목표 효과 크기(예: +40%p) 기준 권장 `runs_per_case`와 예상 비용을 실시간 계산해 표시 | 순수 로컬 수학 계산 (`internal/grade`) | Phase 2 | 선택 |
| **`INF-06`** | 모델 비교 | **단일 프롬프트 × 다중 모델 크로스 매트릭스 뷰** — 현재는 `v1 vs v2`(프롬프트 축) 비교에 최적화되어 있으나, **"같은 프롬프트를 Claude vs Ollama vs OpenAI에서 동시 비교"**하는 수요가 매우 큼 | 행=케이스, 열=모델 매트릭스 + 모델 간 최초 의사결정 분기점 타임라인 비교 제공 | 기존 `run` + `environment` 스키마로 표현 가능; 비교 쿼리·UI 뷰 확장 | Phase 4 / 7 | 권장 |
| **`INF-07`** | CI/회귀 방어 | **헤드리스 회귀 게이트 CLI (`zoorompt ci`)** — GitHub PR 발행(`F-43`) 전후로 골든 케이스 스위트를 헤드리스 실행해 프롬프트 성능 저하를 자동 차단 | `zoorompt ci --suite golden --min-pass 0.9` 종료 코드 반환으로 로컬 프리푸시·CI 파이프라인 연계 | 기존 `cmd/zoorompt` CLI 확장 + `N-05` 비용 상한 필수 | Phase 5 | 권장 |
| **`INF-08`** | 시각 디버거 | **Turn-K 타임트래블 포크 실행 ("이 턴부터 다시 실행")** — 5턴 중 4턴에서 실패했을 때 1–3턴을 매번 다시 돈 내고 돌리지 않고 해당 `run_context_turn`에서 바로 분기 테스트 | 시각 타임라인의 임의 Turn `k` 노드에서 `"여기서 Playground 포크"` 클릭 → 직전 컨텍스트 스냅샷으로 프롬프트 수정 실험 (`run_kind=exploratory`) | API/`controlled` 모드 우선 지원; 정식 Verdict와 완전 분리(`D-13`) | Phase 2–3 | 권장 |
| **`INF-09`** | 비용 관리 | **통합 비용 원장 & 일/월 예산 경보 대시보드 (`N-05` 확장)** — 개별 실험 상한은 있으나, 프로젝트·프로바이더·월별 누적 지출(실험+리뷰+분석+튜토리얼) 합산 시야가 부족 | Top Bar 비용 클릭 시 프로바이더별·기능별(Run/Judge/Review/Analyse) 일/월 지출 그래프 및 소프트 예산 경보 설정 | `run`, `review`, `analysis`의 기존 `cost_usd` 집계 (결제 정보 저장 없음, `A-02` 준수) | Phase 2 | 선택 |
| **`INF-10`** | Diff 가독성 | **Change Unit 노이즈 필터 (공백·주석·프론트매터 분리 토글)** — 포맷 수정 20줄 속에 숨은 치명적 단어 수정 1줄을 놓치는 피로 해소 | Synced Diff Studio 상단 필터 칩(`[실질 변경만] [단어/문장] [구조] [포맷 숨기기]`) 제공 | `change_unit.kind`/`scope` 기반 순수 프런트엔드 필터 | Phase 2 | 불필요 |
| **`INF-11`** | 정성 분석 | **트레이스 스텝 인라인 실패 분류 태깅 (`Failure Taxonomy`)** — 블라인드 투표(`F-13`)만으로는 "왜 실패했는지(규칙 무시/환각/도구 루프/과잉 거부)"가 구조화되지 않음 | 타임라인 노드에 1-클릭 실패 태그 부착 → `F-21` Lens 분석 입력으로 자동 집계 | 신규 Append-only `step_annotation` 테이블 추가 필요 (39→40테이블) | Phase 4 | **필요** |
| **`INF-12`** | 온보딩 | **최초 실행 환경 진단 마법사 (`zoorompt doctor` + UI 체크리스트)** — 첫 실행 시 CLI 경로, Keychain 접근, 비-Git 데이터 폴더(`N-07`), Ollama 루프백 연결 여부를 몰라 막히는 진입 장벽 제거 | 최초 부팅 시 5초 내 녹색/황색 환경 진단표와 원클릭 키체인 키 등록·샘플 프로젝트 로드 제공 | `internal/osx`, `internal/secrets`, `internal/runners` 상태 점검 재사용 | Phase 1–2 | 선택 |
| **`INF-13`** | 작업 효율 | **키보드 우선 Command Palette (`⌘K`) & 워크스페이스 레이아웃 프리셋** — 멀티 패널 IDE에서 마우스 탐색 피로 절감 | `⌘K`로 버전 전환·Diff 열기·실험 시작·문장 검색 즉시 실행; `[집중 작성] [Diff 분석] [타임라인 전체화면]` 프리셋 제공 | 순수 `web/` 상태(로컬 설정 저장) | Phase 2 | 불필요 |
| **`INF-14`** | 탄력성 UX | **오프라인 / 무키(Keyless) 우아한 성능 저하 모드** — 비행기·폐쇄망·API 키 미등록 상태에서도 에디터, Change Unit Diff, 과거 타임라인, 히스토리 검색, 로컬 Ollama가 오류 없이 동작해야 함 | 상단 상태 칩에 `"오프라인 · 로컬 전용 모드"` 표시 및 외부 LLM 실행 버튼만 명확한 사유 툴팁과 함께 비활성화 | `internal/api` `/api/health`·`/api/runners` 기능 플래그 노출 | Phase 2 | 불필요 |
| **`INF-15`** | CISO 사전 방어 | **Phase 1 내장 결정론적 PII/시크릿 유출 사전 스캐너** — `redactor` 플러그인은 Phase 4에 오지만, 사용자가 실수로 `shareable` 프롬프트나 테스트 케이스에 실 API 키·이메일·주민번호를 붙여넣어 외부 LLM에 전송할 위험 존재 | `egress` 전송 직전 내장 정규식/엔트로피 검사로 실키(`sk-ant-`, `ghp_`, AWS 키 등) 탐지 시 전송 차단·경고(`N-08` 보강) | `internal/egress` 내 결정론적 사전 검사 훅 (플러그인 의존 없음) | Phase 1 | 권장 |
| **`INF-16`** | 협업·공유 | **자가 완결형 읽기전용 `shareable` HTML 실험 리포트 Export** — Phase 6 클라우드 동기화 전에도 PR 리뷰어나 팀원에게 `v1↔v2` Diff + 시각 의사결정 타임라인 + Verdict를 공유하고 싶은 수요 | `shareable` 전용으로 원격 리소스·스크립트 없는 정적 스냅샷 HTML/Markdown 리포트 생성 (`F-15` 확장, `D-14` 동일 `shareable` 게이트 적용) | `internal/api` Export 확장 + `egress`/`data_class` 게이트 준수 | Phase 2 / 5 | 권장 |

---

## 5. 다음 단계 안내

- `INF-01`–`INF-16` 중 도입을 원하시는 항목을 선택해 주시면, 승인된 항목만 정식 의사결정(`D-19`+)으로 [00-decisions.md](00-decisions.md)에 기록하고 Phase 로드맵([03-plan.md](03-plan.md))에 반영하겠습니다.
- 특히 **`INF-04` (글로벌 패닉 킬 스위치 & 고아 슬롯 정리)**, **`INF-12` (`zoorompt doctor` 환경 진단)**, **`INF-15` (Phase 1 내장 시크릿 유출 사전 스캐너)**는 Phase 1 구현 안전성과 첫인상 품질을 크게 높이므로 우선 채택을 권장합니다.
