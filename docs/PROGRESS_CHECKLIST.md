# zoorompt 설계 대비 구현 진행 체크리스트 & 남은 작업 목록

- **기준 브랜치**: `feat/e2e-wiring-and-hardening` (기반: `main` `0212c48` — P0·P1 전수 완료 + 독립 QA **GO** [`docs/history/199-qa-p0-p1-verification.md`](history/199-qa-p0-p1-verification.md))
- **대조 기준 문서**:
  - 제품 스펙: [`docs/specs/00-decisions.md`](specs/00-decisions.md) (`D-01`–`D-21`), [`01-requirements.md`](specs/01-requirements.md) (`F-01`–`F-49`, `N-01`–`N-12`), [`02-design.md`](specs/02-design.md), [`03-plan.md`](specs/03-plan.md), [`04-plugin-api.md`](specs/04-plugin-api.md), [`05-api-contract.md`](specs/05-api-contract.md), [`06-security-matrix-and-redteam.md`](specs/06-security-matrix-and-redteam.md), [`08-features-and-ux-spec.md`](specs/08-features-and-ux-spec.md), [`09-ui-ux-design-and-benchmarks.md`](specs/09-ui-ux-design-and-benchmarks.md), [`10-senior-design-craft-review.md`](specs/10-senior-design-craft-review.md), [`DESIGN.md`](../DESIGN.md), [`PRODUCT.md`](../PRODUCT.md)
  - 아키텍처 설계: [`docs/architecture/00-master-work-inventory.md`](architecture/00-master-work-inventory.md) – [`06-lld-frontend-and-verification.md`](architecture/06-lld-frontend-and-verification.md)
- **대조 대상 코드**: `cmd/zoorompt/`, `internal/*` (19개 패키지), `migrations/{sqlite,postgres}/` (`001`–`003`), `api/schema/` (13개 골든 픽스처), `examples/plugins/` (9종 Python 참조 플러그인 + `catalog.json`), `web/src/`, `internal/webui/dist/`
- **최종 갱신 일자**: 2026-12-23

> **체크 기준 (엄격 E2E 기준)**
> - `[x]` **완료**: 설계 스펙의 백엔드·런타임 연결·API/WS·프런트엔드(해당 시)까지 실제 동작 및 자동 테스트·독립 QA 검증 완료.
> - `[ ]` **부분 완료**: 코드·테스트는 구현 완료되었으나 **외부 상용 CLI 바이너리 실검증(P2 스파이크)**이 남아 있는 항목.
> - `[ ]` **미구현 / 보류**: 의사결정(`D-03`, `D-06`, `D-08`, `D-10e`, `D-15`, `D-19`)에 따라 Post-v1 / 후속 마일스톤으로 보류된 항목.

---

## 1. 전체 진행률 요약 (Executive Summary)

> **Wave A–D 완료 결과 (`feat/e2e-wiring-and-hardening`)**
> - **P0 (실사용 E2E 블로커)**: **전수 해소 완료** (프런트엔드 `DEMO_*` 무음 폴백 제거·깨진 4개 페이로드 정합화·에러 삼킴 제거, Go↔TS 전수 `camelCase` DTO 통일, `runtime.go` `nil` 의존성 전수 연결, `tutorial`/`plugins` 40-hex Git 실클론, 백업 일회성 복구 코드·복원·스케줄러·Drive OAuth2 리프레시).
> - **P1 (보안 하드닝·스펙 완결·UX 마감)**: **전수 해소 완료** (`TrustVerified` 미검증 우회 차단, 플러그인 자식 `rlimit`, CSP per-request style nonce + `form-action 'none'`, Postgres 39테이블 `FOR SELECT`/`FOR INSERT` `CREATE POLICY`, 9종 Python 참조 플러그인 완비, 18개 리스트 API 키셋 페이지네이션, 13개 골든 계약 픽스처, Phase 2–6 확장 CLI, 미구현 UI 플로우 & 가이드 UI 투어).
> - **검증**: `go vet ./...` 0경고, `CGO_ENABLED=0` + `otool -L` 통과, **`go test -race -count=1 ./...` 19/19 패키지 PASS**, `web` `typecheck` + Vitest 40/40(13/13 픽스처) + `diff -rq web/dist internal/webui/dist` 0바이트 차이, 독립 QA **GO** (0 BLOCKER · 0 MAJOR · 0 MINOR).

| 영역 | 총 항목 | `[x]` E2E 완료 | `[ ]` 부분 완료 (외부 CLI 실검증 P2) | `[ ]` 미구현 / 의도적 보류 (P3) |
|---|---:|---:|---:|---:|
| 기능 요구사항 (`F-01`–`F-49`) | 49 | **45** | 4 (`F-04`, `F-36`, `F-42`, `F-44`) | 0 |
| 비기능·보안 불변식 (`N-01`–`N-12`) | 12 | **12** | 0 | 0 |
| 승인된 운영 프리미티브 (`INF-*`, `D-19`) | 8 | **8** | 0 | 0 |
| 미승인/보류 추론 기능 (`INF-*`) | 8 | 0 | 0 | 8 |
| REST API (`05-api-contract.md`) | 71 *(+12 Extra)* | **71 *(+12)*** | 0 | 0 |
| WebSocket 이벤트 (`05-api-contract.md` §5) | 12 | **12** | 0 | 0 |
| 플러그인 샘플 (`F-30`, 외부 9종) | 9 | **9** | 0 | 0 |
| 로드맵 단계 (`03-plan.md` Phase 0–7) | 8 Phase | **Phase 0–6 (완료)** | Phase 5.0/7.1/7.2/7.4 (외부 CLI 실검증) | Phase 7.6 (`desktop/` Electron) |

---

## 2. 로드맵 단계별 체크리스트 (`docs/specs/03-plan.md`)

### Phase 0: 사전 준비 & 실증 스파이크 (Spikes A–E)
- [x] `0.1` Go 모듈(`go.mod`), `cmd/zoorompt`, `.githooks/pre-commit`(`N-07`/`N-08`), GitHub CI(`go-macos`, `postgres-rls-parity`, `web-ci`, SHA-256 저장소 호환 `actions/checkout@v6`)
- [x] `0.2` Spike A (`--bare` 격리 및 내장 스킬/플러그인 기준선 실측 — Claude Code 2.1.354)
- [x] `0.3` Spike B (OAuth `harness` 모드 `ANTHROPIC_BASE_URL` Capture Proxy 실측)
- [x] `0.4` Spike C (`--bare` + 더미 API 키 아웃바운드 주입 실측 → `Q-03` 해소, `D-18`)
- [x] `0.5` Spike D (`/usr/bin/security -i` stdin `-X <hex>` 비동기화 `login.keychain-db` 실측)
- [x] `0.6` Spike E (`--input-format stream-json` 비모킹 멀티턴 실측)

### Phase 1: 코어 엔진 · 격리 · Claude 러너 · 로컬 저장소 · CLI/API
- [x] `1.1` `internal/osx`, `internal/secrets` (macOS Keychain stdin, `MNT_LOCAL`, `0700`/`0600`, `git rev-parse` 거부, 프로세스 그룹, `sandbox-exec`, 자식 `rlimit`, 고아 슬롯 정리)
- [x] `1.2` `internal/store`, `migrations/{sqlite,postgres}/{001,002,003}*.sql` (40테이블 Append-only, 40 `BEFORE UPDATE` 트리거, 39 Postgres RLS + `FOR SELECT`/`FOR INSERT` `CREATE POLICY`, CAS 블롭, `D-10f` 동적 등급)
- [x] `1.3` `internal/diff` (SHA-256 매니페스트 임포트, 3-Pass EN/KR Change Unit, Phase 1 무비용 구조 검증 `F-37`)
- [x] `1.4` `internal/egress` (20행 정책 게이트, 다이얼 시점 Loopback 훅 `D-10d`, `INF-15` 시크릿 스캐너, `HostRedactorAdapter`, `AlertSink` → WS `security.alert`, 39테이블 문구 정정)
- [x] `1.5` `internal/capture` (`127.0.0.1` 스트리밍 리버스 프록시, 256-bit 경로 시크릿, 아웃바운드 키 주입, 9세그먼트 컨텍스트 분류)
- [x] `1.6` `internal/runners` (`ClaudeCodeRunner`: `--permission-prompts none`, `api_key_helper` controlled 모드, Spike A 내장 기준선 자동 반영; `ClaudeAPIRunner`)
- [x] `1.7` `internal/trace`, `internal/grade` (6종 `trace_step`, 9종 `behaviour_event`, `cleaned_trace`, `env_failed`, 5종 채점기, 논스-격리 무도구 Judge, 9-4 & Fisher, `eval` 임포터) — *실 `hr-skill-lite 0.5.0` 로컬 CLI 회귀 확인만 P2 잔여*
- [x] `1.8` `internal/engine` (기준선 필수, `(i+r)%2` 교차 실행, `slot-k` 풀, 비용 추정·상한 정지/재개, 프로세스 그룹 취소, `INF-04` 긴급 정지)
- [x] `1.9` `internal/api`, `cmd/zoorompt` (Phase 1–6 전체 CLI, 83개 라우트, `#code` 교환, `Host`/`Origin`/`Sec-Fetch-Site`, WS 2s 인증, CSP per-request style nonce + `form-action 'none'`, 전수 `camelCase` DTO, 18개 리스트 API 키셋 페이지네이션)

### Phase 2: React 로컬 웹 UI · Playground · 시각 타임라인 · 블라인드 투표 · Export
- [x] `2.0` `api/schema/contract.json` + **13개 골든 픽스처** + Go(`DisallowUnknownFields`)↔Zod(`.strict()`) 계약 테스트 + `web-ci` (`D-20`, `D-21`)
- [x] `2.1` `web/` 부트스트랩(`#code` 즉시 제거 → 쿠키/WS 교환), `ws.ts`(2s 핸드셰이크 + `resume`), `SandboxedArtifactFrame` (`<iframe sandbox="">`), `DeclarativeUICards`, CM6 `EditorView.cspNonce.of(nonce)`
- [x] `2.2` `web/` 4-Zone 워크벤치 셸 (OKLCH Light/Dark, `C-2` 로고, 접이식 6+1 레일, 단축키, Teaching Empty States, 반응형 `useEffect` 재조회, `INF-14` `secretsStatus` 기반 키리스 판정, `INF-13` 레이아웃 프리셋, 로딩 스켈레톤/에러 재시도) — *셀프호스팅 `.woff2` 폰트 파일 동봉은 선택 폴리시*
- [x] `2.3` `web/` 멀티파일 CM6 에디터 & 동기화 `v1↔v2` Diff 스튜디오 (프로젝트 생성/임포트 UI, `409` 등급상승/원격백업 모달, 멀티파일 Diff 선택기, 실제 LSP `TextEdit.range` 적용, `D-09` 교란 경고 배너, `INF-10` 5종 독립 필터 칩)
- [x] `2.4` `web/` 블라인드 쌍대 투표 (`BlindVoteModal` 실 API 연동, 빈 큐 404/로딩/에러 처리, 다음 쌍 자동 전환, 암명 무노출)
- [x] `2.5` `internal/api` + `web/` Export (`GET /api/experiments/{id}/export` 실연동, `D-12` 레닥션, 비-`shareable` HTML 차단)
- [x] `2.6` Playground(`F-38` `confirmProvider: true` + 실응답 렌더링), 멀티턴 시나리오 녹화/재실행(`F-39`), Dual-Lane 시각 의사결정 타임라인 + 동적 `/divergence` & Change Unit 점프(`F-40`), 실 `getRunContext` + WS `run.context_turn` + 세그먼트 드릴다운(`F-47`), 실험 `estimate`/`Start`/`Resume`/`Cancel` + 전체 Verdict 매트릭스 + 9종 행동 이벤트

### Phase 3: 계층 가이드 · 격리 리뷰 · 플러그인 호스트 & 3계층 보안 가드
- [x] `3.1` `internal/review` + `web/` (3계층 가이드, `reviewerModel` 호환, `ImportFromGuidePack` API, 무도구 격리 리뷰, `uncited` 강등, 캐시, Live Guides/Compose/Review UI)
- [x] `3.2` `internal/plugins` (stdio JSON-RPC 2.0, `tree_sha256` 잠금, Data-Class 재시작, `sandbox-exec`, **실 자식 `rlimit`**, RPC 속도제한, WS `plugin.progress`/`security.alert`/`plugin.diagnostics`, `event/prompt.changed`, 11종 `invoke` 메서드)
- [x] `3.3` `internal/plugins/guard` & 설치 (Install Guard 정적 스캔, **`TrustVerified` 미검증 우회 차단**, **40-hex Git URL 실클론**, `default_catalog.json` 자동 시드, `plugin_review`, 폐기 목록, UI 리프레시/에러 노출)
- [x] `3.4` `examples/plugins/` & `web/` (**9종 전체 Python 3 참조 플러그인** + `catalog.json`, `POST /api/plugins/{id}/invoke` UI, 후보 수정안 `N-11` 보안 스캔)

### Phase 4: 로컬 Loopback Ollama · 다관점 Lens 분석 · Claim · 히스토리 검색 · Redactor
- [x] `4.0` `internal/runners/ollama` (다이얼 시점 Loopback 훅 + `ListLocalModels` `/api/tags` 30s 캐시 동적 `directModelRouter`, TopBar 동적 러너 목록)
- [x] `4.1`–`4.2` `internal/analyse` + `web/` (Lens, 다중 모델 분석, Claim 전이, `POST /versions` `ScanCandidateFixes`(`N-11`) 연결, Live Lenses/Analyses/Claims/`link-experiment` UI)
- [x] `4.3` `F-24` 히스토리 검색 (백엔드 + UI `kind`/`model`/`includeTutorials` 필터 & 결과 점프 + `⌘K` 실시간 검색)
- [x] `4.4` `F-34` 린트 규칙 근거(`002_rule_evidence.sql`, `D-19`, `GET/POST /api/rule-evidence` + 동적 UI)
- [x] `4.5` `redactor` 확장점 & `examples/plugins/redactor-python/` (`HostRedactorAdapter`, Fail-Closed `D-12`)

### Phase 5: 암호화 증분 백업 · 복원 검증 · GitHub 릴리스 배포
- [ ] `5.0` **Spike F (`D-14`)**: `claude plugin validate --strict` (`2.1.357`) & `agy plugin validate --strict` + `agy plugin install/list` (`1.6.3`) **실검증 완료 & `ExecCLIValidator`/`ExecLiveInstaller` 연동 완료** — Codex CLI 검증기만 미설치로 P2 잔여
- [x] `5.1`–`5.3` `internal/backup` + `cmd/zoorompt` + `web/` (`VACUUM INTO`, `zstd`, `age`, `recoveryCodeOnce` 일회성 노출, `ImportRecoveryCode`, 실 `RestoreToDir`, 백그라운드 `backup.Scheduler` + `event/backup.scheduled`, `GET/PUT /api/backup/config` + 동적 `RemoteBackupActive`, Drive OAuth2 토큰 리프레시, CLI & UI 완비)
- [x] `5.4` `internal/publish` + `web/` (로컬 패키저 + `ExecCLIValidator` + `HTTPGitHubClient` `shareable`-only PR/Tag/Release + 전체 GitHub 폼/citations/실에러 표시)

### Phase 6: 클라우드 동기화 (Postgres + S3 + RLS 가드)
- [x] `6.1`–`6.2` `internal/sync` + `migrations/postgres/003_rls_policies.sql` + `web/` (`pgx/v5` + 39테이블 RLS & `FOR SELECT`/`FOR INSERT` `CREATE POLICY` + pure-Go AWS SigV4 S3 + `D-20` `redacted` publish-only 동기화 + `GET/PUT /api/sync/config` + `RedactSyncError` 투명 오류 + CLI & UI 완비)

### Phase 7: 멀티벤더 러너 · 실클라이언트 설치/스모크 · 튜토리얼 · 데스크톱 셸
- [x] `7.0` `internal/runners/openai` (Chat Completions + `reasoning_effort` 직렬화 + 컨텍스트 캡처)
- [ ] `7.1` `internal/runners/codex` (Go 구현·테스트 완료) — **P2**: 실 `codex` 바이너리 격리·플래그·JSONL 스키마 실검증 및 멀티턴 지원
- [ ] `7.2` `internal/runners/antigravity` (`agy 1.6.3` 실측 반영: `--no-server`, `--input-format stream-json` 멀티턴, `$HOME/.gemini/config/plugins/<name>` 경로 수정 완료) — **P2**: 인증 시드된 빈 `HOME`에서의 `stream-json` 페이로드 스키마 실측만 잔여
- [x] `7.3` `examples/plugins/storage-python/` (`storage/push|pull|list` 플러그인 & API `invoke` 지원)
- [ ] `7.4` `internal/publish` 실클라이언트 확인/설치/스모크 (`F-44`: `ExecLiveInstaller` + `GET /live-client` + `POST /live-client/plan` + `POST /live-client` + UI 완비) — **P2**: 실 `claude`/`codex`/`agy` 바이너리 대상 라이브 설치·스모크 실검증
- [x] `7.5` `internal/tutorial` + `web/` (`F-45`, `F-46`: `tutorial.ExecGitCloner` 40-hex 실클론, 로컬/Git 임포트, 격리 채점, 실 UI 채점 결과·CM6 에디터·`MergeView` 정답 Diff·멀티 워크샵·힌트·`shareable` 내보내기·**가이드 온보딩 UI 투어**)
- [ ] `7.6` `desktop/` (Electron 셸, `D-03`) — **P3 (후속 마일스톤; 현재 단일 Go 바이너리 + 임베디드 브라우저 UI 제공)**

---

## 3. 요구사항 전체 대조표 (`F-01`–`F-49`, `N-01`–`N-12`, `INF-01`–`INF-16`)

### 3.1 기능 요구사항 (`F-01`–`F-49`)

| 체크 | ID | 기능명 | 백엔드/CLI | API/WS | Web UI | 비고 / 잔여 사항 |
|---|---|---|---|---|---|---|
| [x] | **F-01** | 버전 임포트 & 계보 | 완료 | 완료 | 완료 | UI 임포트 폼 + `409 CLASS_ELEVATION` 모달 완료 |
| [x] | **F-02** | 3-Pass Change Unit 분해 | 완료 | 완료 | 완료 | — |
| [x] | **F-03** | UI 에디터 편집 & 불변 저장 | 완료 | 완료 | 완료 | 멀티파일 CM6 + CSP nonce + 실에러 처리 |
| [ ] | **F-04** | 케이스·채점기 & `eval` 임포트 | 완료 | 완료 | 완료 | **P2**: 실 `hr-skill-lite 0.5.0` 로컬 `claude` E2E 회귀 확인 잔여 |
| [x] | **F-05** | 격리 세션 (`slot-k`) | 완료 | 완료 | 완료 | `--permission-prompts none` + Spike A 기준선 완료 |
| [x] | **F-06** | 이중 하네스 모드 (`harness`/`controlled`) | 완료 | 완료 | 완료 | — |
| [x] | **F-07** | 모델·Effort 고정 및 검증 | 완료 | 완료 | 완료 | `openai` `reasoning_effort` + TopBar 모드/Effort 선택 완료 |
| [x] | **F-08** | 환경 지문 (`environment`) | 완료 | 완료 | 완료 | Settings 환경 테이블 포함 |
| [x] | **F-09** | 정식 A/B 실험 실행 제어 | 완료 | 완료 | 완료 | `estimate`/`Start`/`Resume`/`Cancel` UI 및 WS `draft` 완료 |
| [x] | **F-10** | 산출물 전수 수집 (`private/` 배제) | 완료 | 완료 | 완료 | Run 상세 + 아티팩트 샌드박스 미리보기/다운로드 완료 |
| [x] | **F-11** | 9-4 & Fisher 판정 | 완료 | 완료 | 완료 | 전체 케이스×채점기 Verdict 매트릭스 UI 완료 |
| [x] | **F-12** | 9종 행동 이벤트 & `env_failed` 분리 | 완료 | 완료 | 완료 | camelCase DTO + UI 테이블 완료 |
| [x] | **F-13** | 서버 마스킹 블라인드 투표 | 완료 | 완료 | 완료 | 404 빈 큐/로딩/에러/자동 다음 쌍 전환 완료 |
| [x] | **F-14** | 결과 대시보드 & 동기화 `v1↔v2` Diff | 완료 | 완료 | 완료 | 멀티파일 Diff + `D-09` 교란 경고 + 반응형 재조회 완료 |
| [x] | **F-15** | CSV/JSON 실험 Export | 완료 | 완료 | 완료 | 실 `GET /api/experiments/{id}/export` 연동 완료 |
| [x] | **F-16** | 3계층 가이드 라이브러리 | 완료 | 완료 | 완료 | camelCase DTO + `import-pack` + Live Guides UI 완료 |
| [x] | **F-17** | 가이드 인용 리뷰 & `uncited` | 완료 | 완료 | 완료 | `reviewerModel` 호환 + Live Review UI + `uncited` 배지 완료 |
| [x] | **F-18** | 리뷰·테스트 세션 완전 격리 | 완료 | 완료 | 완료 | AST 임포트 격리 테스트 통과 |
| [x] | **F-19** | 리뷰어 기록 & 프로젝트별 캐시 | 완료 | 완료 | 완료 | 캐시 적중 배지 포함 |
| [x] | **F-20** | 버전 관리 데이터 Lens | 완료 | 완료 | 완료 | Live Lens 레지스트리 UI 완료 |
| [x] | **F-21** | 다중 모델 병렬 Lens 분석 | 완료 | 완료 | 완료 | 동적 Ollama `/api/tags` + Live Analysis UI 완료 |
| [x] | **F-22** | Claim 가설→검증/반증 | 완료 | 완료 | 완료 | camelCase DTO + Live Claims 보드 & `link-experiment` UI 완료 |
| [x] | **F-23** | 보안 스캔 후보 버전 제안 | 완료 | 완료 | 완료 | `POST /versions` `ScanCandidateFixes`(`N-11`) + 403 확인 모달 완료 |
| [x] | **F-24** | 문장·단어·모델 히스토리 검색 | 완료 | 완료 | 완료 | `kind`/`model`/`includeTutorials` 필터 + 점프 + `⌘K` 검색 완료 |
| [x] | **F-25** | 로컬 SQLite + CAS 블롭 | 완료 | 완료 | 완료 | 40테이블 + CAS 블롭 |
| [x] | **F-26** | 암호화 백업 & Tar-Slip 복원 검증 | 완료 | 완료 | 완료 | `recoveryCodeOnce`·`ImportRecoveryCode`·`RestoreToDir`·`Scheduler`·Drive OAuth2·CLI/UI 완료 |
| [x] | **F-27** | Postgres RLS + S3 클라우드 동기화 | 완료 | 완료 | 완료 | `003_rls_policies.sql`(39테이블 `SELECT`/`INSERT`) + 투명 오류 + S3 설정/UI/CLI 완료 |
| [x] | **F-28** | 로컬/40-hex Git 플러그인 설치 | 완료 | 완료 | 완료 | `ExecGitCloner` 40-hex 실클론 + CLI `plugin` 완료 |
| [x] | **F-29** | stdio JSON-RPC 2.0 & LSP 진단 | 완료 | 완료 | 완료 | `invoke` UI + WS `plugin.progress` 완료 |
| [x] | **F-30** | 10종 확장점 생태계 | 완료 | 완료 | 완료 | 9종 Python 샘플 + 코어 `runner` + 11종 `invoke` + `import-pack` 완료 |
| [x] | **F-31** | 권한·Data-Class 이벤트 버스 | 완료 | 완료 | 완료 | `event/prompt.changed` + `event/backup.scheduled` 포함 전 7종 완료 |
| [x] | **F-32** | 신뢰 코어 러너 & 사후 읽기전용 | 완료 | 완료 | 완료 | — |
| [x] | **F-33** | Candidate-Only 보안 스캔 수정안 | 완료 | 완료 | 완료 | 실제 LSP `TextEdit.range` 적용 + `N-11` 스캔 완료 |
| [x] | **F-34** | 린트 규칙 근거 (`rule_evidence`, `D-19`) | 완료 | 완료 | 완료 | 동적 규칙 조회 + `POST /api/rule-evidence` UI 완료 |
| [x] | **F-35** | Claude Code & Claude API 러너 | 완료 | 완료 | 완료 | `--permission-prompts none`, `api_key_helper`, Spike A 기준선 완료 |
| [ ] | **F-36** | Codex & Antigravity 러너 | 부분 | 완료 | 완료 | **P2**: 실 `codex`/`agy` 바이너리 격리·플래그·트레이스 실검증 & 멀티턴 잔여 |
| [x] | **F-37** | 프리플라이트 구조·토큰·호환성 | 완료 | 완료 | 완료 | 임포트 진단 UI + 디바운스 린팅 완료 |
| [x] | **F-38** | Playground 빠른 실행 (`exploratory`) | 완료 | 완료 | 완료 | `confirmProvider: true` + 실응답 렌더링 완료 |
| [x] | **F-39** | 멀티턴 시나리오 녹화 & 재실행 | 완료 | 완료 | 완료 | UI 멀티턴 대화 & 시나리오 재실행 완료 |
| [x] | **F-40** | 시각 의사결정 타임라인 & 분기점 | 완료 | 완료 | 완료 | Dual-Lane 타임라인 + 실 `/divergence` + 동적 Change Unit 점프 완료 |
| [x] | **F-41** | 커밋 고정 카탈로그 & `uiCards[]` | 완료 | 완료 | 완료 | `default_catalog.json` 자동 시드 + 안전 `DeclarativeUICards` 완료 |
| [ ] | **F-42** | 크로스벤더 릴리스 패키징 | 부분 | 완료 | 완료 | `ExecCLIValidator` 완료; **P2**: Spike F(Codex/Agy 레이아웃·검증기 실검증) 잔여 |
| [x] | **F-43** | `shareable` 전용 GitHub PR/Tag | 완료 | 완료 | 완료 | 전체 폼(`ownerRepo`/branch/commitSha/citations) + 실에러 표시 완료 |
| [ ] | **F-44** | 실 Agent Client 확인 & 옵트인 설치 | 부분 | 완료 | 완료 | `ExecLiveInstaller` + `PlanLiveInstall` API + UI 완료; **P2**: 실 CLI 바이너리 설치 검증 잔여 |
| [x] | **F-45** | 선언적 Git 모델별 튜토리얼 | 완료 | 완료 | 완료 | `tutorial.ExecGitCloner` + 실 채점 UI + CM6/MergeView + 멀티 워크샵 + 힌트 완료 |
| [x] | **F-46** | 실험 워크샵 내보내기 & UI 투어 | 완료 | 완료 | 완료 | `shareable` 내보내기 + 가이드 온보딩 UI 투어 완료 |
| [x] | **F-47** | 세션별 LLM Context 인벤토리 & 원장 | 완료 | 완료 | 완료 | 실 `getRunContext` + WS `run.context_turn` + 9세그먼트 드릴다운 완료 |
| [x] | **F-48** | Loopback Ollama & OpenAI 러너 | 완료 | 완료 | 완료 | Ollama `/api/tags` 동적 라우팅 + OpenAI `reasoning_effort` + Live TopBar 완료 |
| [x] | **F-49** | 3계층 플러그인 보안 가드 | 완료 | 완료 | 완료 | `TrustVerified` 차단 + 자식 `rlimit` + WS `security.alert` 완료 |

### 3.2 비기능 & CISO 보안 불변식 (`N-01`–`N-12`)

- [x] **N-01** 로컬 우선 & 단일 `internal/egress` 관문 (`AlertSink` → WS `security.alert`, 39테이블 문구 정정 완료)
- [x] **N-02** 기밀 래티스(`shareable < redacted < local-only`) & Fail-Closed `HostRedactorAdapter`
- [x] **N-03** 로컬 서버 격리 & 엄격 헤더 (`127.0.0.1`, `Host`/`Origin`/`Sec-Fetch-Site`, 무-CORS, **CSP `style-src 'self' 'nonce-...'` + `form-action 'none'`**, `'unsafe-inline'` 0건)
- [x] **N-04** 40테이블 순수 Append-only (`UPDATE` 0건, 40 `BEFORE UPDATE` 트리거, Postgres `SELECT`/`INSERT`-only RLS 정책)
- [x] **N-05** 사전 비용 가시화 & 상한 (백엔드 + UI `POST /api/experiments/estimate` & `paused_cost_cap` 재개 완료)
- [x] **N-06** 단일 CGO-free Go 바이너리 (`CGO_ENABLED=0`, `otool -L` 시스템 dylib 외 0건, API 전용 임베디드 UI)
- [x] **N-07** 저장소 원시 데이터 금지 (`.gitignore`, `AGENTS.md`, `.githooks/pre-commit`, 런타임 & `RestoreToDir` `git rev-parse` 거부)
- [x] **N-08** Zero-Secret Keychain 저장 (macOS stdin `-X <hex>`, `BackupSummary.RecoveryCode` `json:"-"` + `recoveryCodeOnce` 일회성 전달, CLI `import-key` stdin 전용, Drive OAuth2 리프레시, Keychain 오류 명시 경고)
- [x] **N-09** macOS 우선 OS 추상화 (`internal/osx` 분리; Linux/Windows는 `D-08` P3 범위)
- [x] **N-10** Anti-XSS · Opaque `<iframe sandbox="">` · `#code` 교환 · 아웃바운드 키 주입
- [x] **N-11** 프롬프트 인젝션 & 간접 인젝션 방어 (논스-격리 무도구 Judge/Review/Analyse + `POST /versions` `ScanCandidateFixes` + WS `security.alert`)
- [x] **N-12** 시큐어 코딩 · 경로/아카이브 봉쇄 (심링크/Tar-Slip/`private/` 봉쇄 + 본문 크기/RPC 속도제한 + **플러그인 자식 `rlimit`**)

### 3.3 추론 기능 (`INF-01`–`INF-16`)

#### 승인됨 (`D-19`, 8/8 완료)
- [x] **INF-04** 글로벌 패닉 킬 스위치(`⌘.`) & 고아 슬롯 자동 정리
- [x] **INF-05** 사전 통계 검정력 & 최소 반복수 계산기
- [x] **INF-10** Change Unit 노이즈 필터 (`All` / `Substantive` / `Word/Sentence` / `Structure` / `Hide Format` 5종 독립 칩)
- [x] **INF-12** 최초 실행 환경 진단 (`zoorompt doctor` CLI + UI `remediation` & Refresh)
- [x] **INF-13** `⌘K` Command Palette (실시간 서버 히스토리 검색) & 워크스페이스 레이아웃 프리셋
- [x] **INF-14** 오프라인 / 무키 우아한 성능 저하 (`secretsStatus` + `/api/health` 기반 정확한 키리스 판정)
- [x] **INF-15** 내장 시크릿 유출 사전 스캐너 (`egress.ScanSecrets` 전 경로 + `.githooks/pre-commit`)
- [x] **INF-16** `shareable` 정적 HTML 리포트 Export (`GET /api/experiments/{id}/export?format=html` 실연동, 비-`shareable` 차단)

#### 미승인 / 보류 (`docs/specs/08-features-and-ux-spec.md` §4, 8건)
- [ ] **INF-01** 프롬프트 템플릿 변수 & 파라미터 데이터셋 매트릭스 (`{{var}}`) *(미승인)*
- [ ] **INF-02** 하네스 CLI 자동 업그레이드 드리프트 감지기 *(미승인)*
- [ ] **INF-03** 프롬프트 캐시 브레이크포인트 시뮬레이터 (`cache_control`) *(미승인)*
- [ ] **INF-06** 단일 프롬프트 × 다중 모델 크로스 매트릭스 뷰 *(미승인)*
- [ ] **INF-07** 헤드리스 회귀 게이트 CLI (`zoorompt ci`) *(미승인)*
- [ ] **INF-08** Turn-K 타임트래블 포크 실행 *(미승인)*
- [ ] **INF-09** 통합 일/월 비용 원장 & 예산 경보 대시보드 *(미승인)*
- [ ] **INF-11** 트레이스 스텝 인라인 실패 분류 태깅 (`step_annotation` 테이블) *(`D-19`로 명시적 보류)*

---

## 4. 남은 작업 리스트 (우선순위별 실행 백로그)

### P0 — 실사용 E2E 직결 블로커 (**전수 완료**)
- [x] 프런트엔드 `DEMO_*` 무음 폴백 제거, 반응형 `useEffect` 재조회, 깨진 4개 페이로드 정합화, 에러 삼킴 제거, 실 API/WS 전면 연동 (`docs/history/106-waveC1-frontend-live.md`)
- [x] 백엔드 전수 `camelCase` DTO 통일, `reviewerModel`/`confirmProvider` 정합화, `tutorial`/`plugins` 40-hex Git 실클론, 백업 `recoveryCodeOnce`/복원/스케줄러, `runtime.go` `nil` 의존성 전수 연결 (`docs/history/101..105`)

### P1 — 보안 강화 · 스펙 완전성 · UX 마감 (**전수 완료**)
- [x] `TrustVerified` 서명 미검증 우회 차단, 플러그인 자식 `rlimit`, CSP per-request style nonce(`'unsafe-inline'` 제거) + `form-action 'none'`, Postgres 39테이블 `FOR SELECT`/`FOR INSERT` `CREATE POLICY`
- [x] 러너 엣지(`--permission-prompts none`, `api_key_helper`, Spike A 기준선, OpenAI `reasoning_effort`, Ollama `/api/tags` 동적 라우팅), 9종 Python 참조 플러그인 + `catalog.json`, 18개 리스트 키셋 페이지네이션, 13개 골든 계약 픽스처, Phase 2–6 확장 CLI, Drive OAuth2 리프레시, 미구현 UI 플로우 & 가이드 UI 투어 (`docs/history/199-qa-p0-p1-verification.md`)

### P2 — 외부 바이너리 실검증 & 선택 폴리시 (Live Spikes)
- [ ] **Spike F 잔여 (`03-plan.md Step 5.0`, `D-14`, `F-42`, `F-44`)**: Claude Code(`2.1.357`) & Antigravity(`1.6.3`) `plugin validate --strict`·레이아웃·`ExecCLIValidator`/`ExecLiveInstaller` 실검증 완료; Codex CLI 검증기만 설치 후 실검증 잔여
- [ ] **Codex CLI 실격리 검증 (`Step 7.1`, `F-36`)**: 호스트에 `codex` 미설치(`cmux` 심만 존재) — 설치 후 `--ignore-user-config`, `-c model_reasoning_effort`, `-c model_instructions_file`, `OPENAI_BASE_URL`, JSONL 스키마 및 멀티턴 실검증
- [ ] **Antigravity CLI 인증 런 실측 (`Step 7.2`, `F-36`)**: `agy 1.6.3` `--no-server`, `--input-format stream-json`, `$HOME/.gemini/config/plugins/<name>` 반영 완료 — 빈 `HOME` 인증 시드 및 `stream-json` 페이로드 스키마 실측 잔여
- [ ] **실 `hr-skill-lite` 0.5.0 스위트 E2E 회귀 검증 (`F-04`, `F-11`, `F-12`)**: 로컬 실제 `claude` CLI + `hr-skill-lite` 스위트 무수정 임포트·실행 확인
- [ ] *(선택 UX 폴리시)* 셀프호스팅 웹폰트 바이너리(`web/src/assets/fonts/` — `Pretendard Variable`, `Geist Mono` `.woff2`) 동봉 (`DESIGN.md §3`; 현재 시스템 폰트 폴백 + CSP `font-src 'self'` 준수)

### P3 — 의도적 보류 / 차기 확장 (Post-v1 & 미승인 제안)
- [ ] **Electron 데스크톱 셸 (`03-plan.md Step 7.6`, `D-03`)**: `desktop/` 래퍼
- [ ] **서명된 플러그인 레지스트리 & Ed25519 암호화 서명 검증 (`D-06`)**
- [ ] **플러그인 네트워크 호스트 허용 목록 강제 프록시 (`D-10e`)**
- [ ] **Windows / Linux OS 구현 (`D-08`, `N-09`)**: `internal/osx/*_other.go` (Keychain, 원격 마운트 감지, OS 샌드박스)
- [ ] **`tutorialPack` 플러그인 확장점 (`D-15`, 예약)**
- [ ] **미승인/보류 `INF-*` 8건**: `INF-01`, `INF-02`, `INF-03`, `INF-06`, `INF-07`, `INF-08`, `INF-09`, `INF-11` (`D-19` 보류)
