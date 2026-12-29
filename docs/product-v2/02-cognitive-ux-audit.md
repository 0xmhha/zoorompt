# 02. Cognitive Psychology UI/UX Audit, Semantic Visual System & Pluggable Theme Specification

> **Document Role**: Evidence-Backed Live UI/UX Audit & Cognitive Design System Blueprint for `zoorompt` v2  
> **Language**: Bilingual Korean + English UX & Design Engineering Specification  
> **Grounding**: Live headless Google Chrome (`1440×900`, `deviceScaleFactor=1`) E2E visual & DOM telemetry audit across all **11 workbench views** of the compiled `./zoorompt` binary (isolated temporary data directory, zero raw data in git per `N-07`), cross-referenced against `DESIGN.md` and `web/src/styles/tokens.css`.

---

## 1. Live Chrome E2E Baseline Telemetry Summary (`1440×900`)

### 1.1 Runtime Health & Zero-Overflow Baseline

실제 컴파일된 로컬 바이너리를 격리된 임시 데이터 디렉터리로 구동하여 헤드리스 Google Chrome(`1440×900`)으로 전체 11개 화면 상태를 순회 계측한 결과, **런타임 안정성과 레이아웃 무결성은 100% 통과**했다.

| 계측 항목 (Runtime Metric) | 실측 결과 | 판정 |
|---|---|---|
| **Console Errors / Warnings** | `0` errors / `0` warnings | PASS |
| **Uncaught Page Exceptions** | `0` | PASS |
| **HTTP `4xx` / `5xx` Errors** | `0` | PASS |
| **Horizontal Overflow (`scrollWidth > clientWidth`)** | `0` / 11 views (`docScrollWidth === 1440`, `topbarScrollWidth === 1440`) | PASS |
| **Dark / Light Theme Parity** | `data-theme="dark"` & `data-theme="light"` 정상 전환, OKLCH 대비 유지 | PASS |

### 1.2 Per-View DOM Density & Viewport Utilization Telemetry

| # | View Key | Theme | Active Nav | Visible Buttons | Visible Inputs | Headings | Visible Chars | 핵심 인지 밀도 관찰 (Density Observation) |
|---:|---|---|---|---:|---:|---:|---:|---|
| 1 | `01_editor_welcome` | `auto` (dark) | `Editor ⌘1` | 31 | 9 | 2 | 1,467 | 웰컴 화면인데도 비어 있는 Explorer(232px) + Inspector(328px)가 560px 점유 |
| 2 | `02_editor_studio_dark` | `dark` | `Editor ⌘1` | 50 | 14 | 3 | 2,486 | 에디터+즉시실행 콘솔이 824px로 압축, 우측 Inspector는 빈 상태 고정 |
| 3 | `03_editor_studio_light` | `light` | `Editor ⌘1` | 50 | 14 | 3 | 2,487 | Warm Paper-Stone 라이트 대비 우수; Dark와 동일한 공간 압축 이슈 |
| 4 | `04_playground_ab_lab` | `dark` | `Playground ⌘2` | 60 | 28 | 5 | 2,474 | 1-Click A/B 구조 명확; 입력 필드 28개 밀집 + 내부 스펙 ID 노출 |
| 5 | `05_timeline_diff` | `dark` | `Timeline ⌘3` | 59 | 10 | 2 | 2,925 | 하단 5개 탭 라벨 2줄 줄바꿈 파손 + 스펙 ID(`INF-10`, `F-40`, `F-14`, `F-47`) 노출 |
| 6 | `06_playbook` | `dark` | `Playbook ⌘7` | 53 | 15 | 7 | 2,081 | 7개 섹션 헤딩 수직 적층; 좌/우 560px 패널이 기록 캔버스 폭 축소 |
| 7 | `07_plugins_manager` | `dark` | `Plugins ⌘4` | 51 | 14 | 3 | 4,311 | 9개 카탈로그 행마다 동일한 고대비 흰색 Primary 버튼 반복(시각적 경쟁) |
| 8 | `08_publish` | `dark` | `Publish ⌘5` | 38 | 23 | 5 | 2,200 | 전체 영어 카피(한/영 일관성 단절) + 스펙 ID(`F-42`, `F-43`, `F-44`, `D-14`) |
| 9 | `09_tutorials` | `dark` | `Tutorials ⌘6` | 54 | 13 | 5 | 3,547 | **P0 3건**: 원문 Markdown 노출, 카드 역순(`3→2→1`), 스텝 제목 `1. [model...` 말줄임 |
| 10 | `10_settings` | `dark` | `Settings ⌘,` | 48 | 29 | 8 | 4,170 | **8개 섹션 단일 수직 스크롤 월**, 내부 스펙 ID 다수, Emergency Stop 중복 |
| 11 | `11_agent_connect_modal` | `dark` | `Editor ⌘1` | **111** *(모달 내 **61**)* | 19 | 10 | **6,271** | **심각한 Hick's Law 과부하**: Antigravity 18+ 모델 칩이 핵심 CTA를 화면 아래로 밀어냄 |

#### Viewport Utilization Analysis (`1440×900` 기준 공간 점유 분석)

```text
|<-- 56px -->|<---- 232px ---->|<----------- 824px (57.2%) ----------->|<------ 328px ------>|
| Left Rail  | Secondary       |           Primary Workspace           |   Right Inspector    |
| (Collapsed)| Explorer (⌘B)   |   (Editor / Playground / Tutorials)   |        (⌘I)          |
|            |<-- Always Open: 232px + 328px = 560px (~38.9% of 1440px, ~40.5% of content) -->|
```

- **공간 캔버스 세금(Spatial Canvas Tax ~36–39%)**: `Welcome`, `Plugins`, `Publish`, `Tutorials`, `Settings`처럼 파일 탐색기나 실행 트레이스 인스펙터가 불필요한 화면에서도 좌측 `SecondaryExplorer(232px)`와 우측 `RightInspector(328px)`가 항상 열려 있어 전체 뷰포트의 **38.9%(`560px`)**를 상시 소모한다.
- **레일 라벨 잘림**: `56px` 접힘 상태 좌측 레일에서 `Playground`가 `Playgro...`로 말줄임되어 시각적 완성도를 저하시킨다.

---

## 2. Page-by-Page Functional & UX Audit (All 11 Views)

| View | 심각도 | 실측 문제점 (Verified Findings) | v2 개선 방향 (Concrete Fix) |
|---|---|---|---|
| **1. Welcome (`01_editor_welcome`)** | **P1** | 비어 있는 Explorer(`FILES 0`, `VERSION LINEAGE 0` 등) + 빈 Right Inspector가 560px 점유; 사이드바에 `SENTENCE HISTORY (F-24)` 내부 스펙 ID 노출. | 프로젝트 0개/웰컴 상태에서는 Explorer & Inspector **자동 접힘** → 중앙 집중 온보딩 캔버스(`1,384px`) 제공; `F-24` 제거 → `문장 변경 이력`. |
| **2. Editor Studio Dark (`02_editor_studio_dark`)** | **P1 / P2** | ① 우측 Inspector가 데이터 0건인데도 열려 있어 CodeMirror + 즉시 실행 콘솔이 824px로 협소. ② 워크플로우 스테퍼 아래 `A/B 비교 실험실 (Playground) →` 버튼이 별도 2행으로 줄바꿈되어 수직 높이 낭비. ③ 좌측 레일 `Playgro...` 잘림. | ① 실행 결과 수신 전 Right Inspector 자동 접힘(`1,152px` 확보). ② 스테퍼 우측 끝에 `Playground →` 단일 행 정렬. ③ 레일 라벨 `Lab` 또는 레일 폭 `60px` 조정. |
| **3. Editor Studio Light (`03_editor_studio_light`)** | **P2** | Warm Paper-Stone(`#F6F5F2`/`#FFFFFF`) 대비와 가독성은 매우 우수하나, Dark와 동일한 560px 패널 압축 및 상단 2행 스테퍼 문제 공유. | Editor Dark와 동일한 자동 접힘 + 단일 행 헤더 + TopBar 테마 스와치 팝오버 연동. |
| **4. Playground A/B (`04_playground_ab_lab`)** | **P1 / P2** | 1-Click Arm A/B 및 `Fisher min p = 0.3333` 계산 표시는 탁월함. 다만 `불변 케이스 (F-04)`, `F-39 불변 시나리오`, `비용 추정기 (N-05)` 등 원시 스펙 ID 노출; 입력 28개 + 빈 Inspector 점유. | 스펙 ID 제거(`테스트 케이스`, `멀티턴 시나리오`, `비용 예측`); 빈 Inspector 자동 접힘; **위치 변위(Placement Ablation) 원클릭 실험 프리셋** 추가. |
| **5. Timeline & Diff (`05_timeline_diff`)** | **P1** | ① 하단 5개 탭이 `Visual Decision Timeline (F-` / `40)`, `Output & Artifact Diff (F-` / `14)`, `Context Turn Deltas (F-` / `47)`로 **2줄 줄바꿈 파손**. ② `INF-10 Filter`, `Blind Vote (F-13)` 등 스펙 ID 노출. ③ `## Output Format`(L11→L7) 이동에도 단어/문장 Diff만 있고 **배치 위치 영향(Placement Sensitivity) 디버깅** 부재. | ① `white-space: nowrap` + 간결한 탭명(`Decision Timeline`, `Verdict Matrix`, `Runs & Behaviour`, `Output Diff`, `Context Deltas`). ② 모든 스펙 ID 제거. ③ **Placement Impact(배치 위치 민감도)** 레인/배지 추가. |
| **6. Playbook (`06_playbook`)** | **P1 / P2** | `Append-Only JSONL` 및 `Prompt Evolution Ledger` 정보 구조는 탄탄함. 다만 빈 Right Inspector + Explorer가 560px를 점유해 2열 하단 카드(`Evolution Ledger`, `Claims`, `Guides`)가 좁아지고 7개 헤딩이 세로로 밀집. | Playbook 진입 시 Right Inspector 자동 접힘; 새 인사이트 작성기 접기/펼치기 또는 상단 2컬럼 배치로 지식 피드 첫 화면 가시성 확대. |
| **7. Plugins Manager (`07_plugins_manager`)** | **P1** | ① 카탈로그 9개 행마다 **고대비 흰색 Primary 버튼(`스캔 & 설치 준비`)이 반복**되어 시선 분산(단일 주행동 원칙 위반). ② 헤딩에 `(9 · F-41)` 노출. ③ Explorer + 빈 Inspector가 카탈로그 영역을 824px로 압박. | ① 목록 행 버튼은 **Secondary Outline**으로 격하하고, 스캔 리포트 승인 모달/드로어의 `설치 승인`만 Monochrome Primary로 유지. ② `F-41` 제거. ③ Explorer/Inspector 자동 접힘 + **Theme / Storage(Google Drive)** 카테고리 필터 추가. |
| **8. Publish (`08_publish`)** | **P1** | ① 전체 카피가 영어 단독으로 작성되어 한국어 중심의 타 화면과 언어 불일치. ② `1. Cross-Vendor Local Packager (F-42)`, `2. GitHub PR / Tag / Release (F-43 · shareable only)`, `D-14 egress barrier`, `3. ... (F-44)` 등 스펙 ID 노출. ③ Explorer/Inspector가 560px 점유. | ① 한/영 일관성 있는 자연스러운 UI 카피(내부 코드 제거). ② 3단계 퍼블리시 스텝을 깔끔한 스테퍼/탭 구조로 정리하고 Explorer/Inspector 자동 접힘 적용. |
| **9. Tutorials (`09_tutorials`)** | **P0 (Critical)** | ① **우측 실습 본문이 파싱되지 않은 원문 Markdown**(`# Step 1`, `## Antigravity (\`agy\`)`, `**--model**`, `` `--effort` ``) 그대로 출력됨. ② **워크숍 카드 정렬이 역순(`3 → 2 → 1`)**으로 표시됨(학습 순서 위반). ③ 좌측 스텝 목록에서 `google:antigravity-neon-hydrogen` 배지가 가로 폭 65%를 차지해 제목이 **`1. [model...`, `2. [model...`로 동일하게 말줄임**됨. ④ `6단계 화면 투어 (F-46)` 스펙 ID 노출. | ① CSP-safe 순수 React Markdown 렌더러 도입(헤딩·볼드·인라인 코드·리스트·콜아웃). ② 워크숍 카드 **`1 → 2 → 3`** 오름차순 정렬(`Common → Vendor → Model`). ③ 스텝 목록은 제목을 1행 전체로 표시하고 모델 태그를 2행 보조 메타로 분리. ④ 향후 **AI Client Academy(Anthropic/OpenAI/Google) & Prompt Level Test Arena** 허브 탭 확장 기반 마련. |
| **10. Settings (`10_settings`)** | **P1** | ① **8개 섹션 단일 수직 스크롤 월**(`4,170`자, 버튼 48개, 입력 29개)로 탐색 피로도 극심. ② `N-08`, `F-48`, `INF-12`, `F-26`, `F-27` 등 내부 스펙 ID가 헤딩마다 노출. ③ 하단 Telemetry Strip에 상시 고정된 `Emergency Stop All Slots (⌘.)` 버튼이 Settings 최상단에 중복 노출. ④ Explorer/Inspector 560px 점유. | ① **4개 직관적 탭**으로 분할: `Appearance & Themes`, `Runners & Keychain`, `Backup & Sync`, `Privacy, Opt-In & Support`. ② 스펙 ID 제거 및 한국어/영어 통일. ③ 중복 Emergency Stop 제거. ④ Explorer/Inspector 자동 접힘. |
| **11. Agent Connect Modal (`11_agent_connect_modal`)** | **P0 (Critical)** | ① **모달 내부만 61개 버튼(전체 111개)** — 특히 `#2 Antigravity` 카드가 **18개 이상의 모델 칩을 무필터 나열**하여 핵심 액션(`이 에이전트 사용`, `연결 테스트`)과 하위 러너(`Claude API`, `Ollama`, `OpenAI`, `Codex`)를 뷰포트 아래로 완전히 밀어냄. ② `#1 Claude Code CLI`에서 **선택된 모델 칩(`Claude Sonnet`)과 주행동 CTA(`이 에이전트 사용`)가 동일한 흰색 솔리드 배경(`#F2F2F4`)**을 공유해 선택 상태와 실행 버튼의 시각적 위계가 붕괴됨. | ① 각 러너 카드당 **추천 모델 2~3개만 기본 노출** + `+ 전체 모델 보기 (N)` 접힘 토글(모달 버튼 수 61개 → ~18개로 **70% 감축**). ② 선택된 모델 칩은 **Zone Tint 배경 + `1.5px` 포커스 링**으로 분리하여 흰색/검정 Monochrome Primary CTA가 카드 내 유일한 주행동으로 독보이게 교정. |

---

## 3. Seven Cognitive Psychology Lenses Applied (7대 인지심리학 렌즈 분석 및 처방)

### Lens 1. Hick's Law — 선택지 과부하와 의사결정 지연 ($RT = a + b \log_2(n + 1)$)
- **진단**: 선택지 $n$이 기하급수적으로 늘어나면 사용자의 의사결정 시간과 이탈률이 로그 이상으로 급증한다.
  - `AgentConnectModal`의 **61개 모달 버튼**(Antigravity 18+ 모델 칩 나열)은 사용자가 1초 만에 "추천 모델로 바로 연결"하려는 목표를 정면 방해한다.
  - `Settings`의 **8개 수직 섹션 월(입력 29개, 버튼 48개)**은 키체인 설정·테마·백업·감사 로그를 한눈에 구분하지 못하게 만든다.
- **처방**:
  - `AgentConnectModal`: 러너별 **최상위 추천 모델 2~3개(Primary Pills)**만 노출하고 나머지는 `모델 더보기 (+15)` 아코디언으로 점진 공개(Progressive Disclosure).
  - `Settings`: **4개 의미론적 탭**(`외관 & 테마`, `에이전트 & 키체인`, `백업 & 동기화`, `프라이버시 · Opt-In · 후원`)으로 분할하여 각 탭의 가시 항목을 3개 이하로 제한.

### Lens 2. Working Memory & Miller's Law — 청킹($7 \pm 2$)과 외재적 인지 부하 제거
- **진단**: 인간의 작업 기억은 동시에 $4 \sim 7$개의 청크만 처리할 수 있다. 현재 화면 곳곳에 노출된 내부 설계 식별자(`F-04`, `F-13`, `F-14`, `F-24`, `F-26`, `F-27`, `F-39`, `F-40`, `F-41`, `F-42`, `F-43`, `F-44`, `F-46`, `F-47`, `F-48`, `N-05`, `N-08`, `D-14`, `INF-10`, `INF-12`)와 한/영 혼용(특히 `Publish`, `Settings`)은 사용자에게 **불필요한 외재적 인지 부하(Extraneous Cognitive Load)**를 부과한다.
- **처방**:
  - **Zero Spec-ID Policy in User Chrome**: 모든 사용자 대면 헤딩·탭·사이드바·버튼에서 내부 스펙 코드를 완전히 제거하고, 사용자가 즉시 이해하는 과업 중심 언어(예: `Keychain Credentials Status (N-08 · Boolean Only)` → `OS 키체인 자격 증명 (값 미노출 · 상태만 표시)`)로 전환한다. 스펙 추적성은 `docs/` 및 개발자용 툴팁으로만 한정한다.
  - **Bilingual Consistency**: 한국어 기본 인터페이스에서 `Publish`와 `Settings`의 안내 문구를 Editor/Playground와 동일한 톤의 한국어(+핵심 영문 도메인 용어 병기)로 통일한다.

### Lens 3. Visual Hierarchy & Fitts's Law — 단일 주행동 원칙과 상태/실행 분리
- **진단**:
  - `Plugins Manager`에서 9개의 카탈로그 행이 모두 동일한 고대비 Monochrome Primary(`스캔 & 설치 준비`) 버튼을 사용하여 **"어디를 눌러야 하는가"**에 대한 시각적 중심점이 소실된다.
  - `AgentConnectModal`에서 선택된 모델 칩(`Claude Sonnet`)이 주행동 버튼(`이 에이전트 사용`)과 완전히 같은 `#F2F2F4` 채움 스타일을 써서 Figure-Ground 대비가 무너진다.
  - `Settings` 최상단의 `Emergency Stop All Slots (⌘.)`는 하단 상태바에 이미 상시 배치된 위험 액션과 중복되어 오클릭 리스크를 키운다.
- **처방**:
  - **One Primary CTA per Focal Region**: 반복 리스트 행(`Plugins` 카탈로그 등)의 액션은 Secondary Outline 스타일로 통일하고, Primary Fill은 현재 활성 작업의 최종 확정(예: `Save Version`, `A/B 비교 실험 시작`, `보안 스캔 후 설치 확정`)에만 독점 부여한다.
  - **Selected Chip ≠ Primary Button**: 선택된 옵션 칩은 `--zone-*-bg` 반투명 틴트 + `1.5px` solid `--zone-*` 테두리 + 체크/도트 마커로 표현하여, Monochrome Primary 버튼과 명확히 이원화한다.
  - 중복된 `Emergency Stop`은 Settings에서 제거하고 하단 Telemetry Strip의 단일 고정 위치(Fitts's Law 화면 하단 모서리 앵커링)로 일원화한다.

### Lens 4. Spatial Canvas & Peripheral Load — 36~39% 캔버스 세금 해소
- **진단**: `1440×900` 화면에서 항상 열려 있는 `SecondaryExplorer(232px)` + `RightInspector(328px)`가 **560px(38.9%)**를 점유한다. 특히 `Welcome`, `Plugins`, `Publish`, `Tutorials`, `Settings` 및 실행 트레이스가 없는 초기 `Editor`/`Playground`에서는 **빈 공간과 무관한 파일 트리가 주변부 시각 잡음(Peripheral Clutter)**으로 작용한다.
- **처방 — Context-Aware Auto-Collapse 규칙**:

| 활성 화면 (Active Zone) | `SecondaryExplorer (232px)` 기본 상태 | `RightInspector (328px)` 기본 상태 | 확보되는 주 캔버스 폭 (`1440px` 기준) |
|---|---|---|---|
| **Welcome (프로젝트 없음)** | 자동 접힘 (Collapsed) | 자동 접힘 (Collapsed) | **1,384px (96.1%)** *(+560px)* |
| **Editor / Playground** | 펼침 (Expanded) | 트레이스/컨텍스트 존재 시에만 펼침, 빈 상태 자동 접힘 | **1,152px (80.0%)** *(+328px)* |
| **Timeline & Diff** | 펼침 (버전 전환용) | 분석/스텝 선택 시 펼침, 미선택 시 접힘 | **1,152px → 824px (탄력)** |
| **Playbook** | 접힘 (프로젝트 컨텍스트는 TopBar 표시) | 자동 접힘 | **1,384px (96.1%)** |
| **Plugins / Publish / Tutorials / Settings** | 자동 접힘 | 자동 접힘 | **1,384px (96.1%)** *(+560px)* |

- 사용자가 `⌘B` 또는 `⌘I`로 수동 토글한 경우에는 해당 세션 내 뷰별 사용자 의도를 존중(Manual Override Memory)하고, 접힌 상태에서도 인스펙터에 새 데이터가 도착하면 TopBar `⌘I` 버튼에 6px 의미 도트로 비침해적 알림을 제공한다.

### Lens 5. Preattentive Processing & Dual-Coding — `<200ms` 구역 인지
- **진단**: 현재 좌측 7개 내비게이션 목적지와 뷰 헤더가 모두 동일한 무채색 톤을 사용하여, 사용자가 화면을 전환했을 때 **"지금 내가 작성(Editor) 중인지, 실험(Playground) 중인지, 디버깅(Timeline) 중인지, 배포(Publish) 중인지"**를 텍스트를 읽기 전에 전주의적(Preattentive, `<200ms`)으로 식별하기 어렵다.
- **처방**: `DESIGN.md`의 **90 / 8 / 2 색채 절제 원칙**을 100% 준수하면서도, 각 7개 워크플로우 구역에 **절제된 에디토리얼 OKLCH Semantic Zone Accent**와 **고유 기하학 아이콘**을 이중 부호화(Dual-Coding)한다. 색상은 좌측 레일 활성 인디케이터(2px 바 + 아이콘 틴트), 뷰 헤더의 6px 구역 도트/미세 배지, 포커스 링에만 `2%` 이하 면적으로 정밀 적용한다(배경 도배·그라디언트·네온 금지).

### Lens 6. Gestalt Proximity & Continuity — 가독성과 구조적 연속성 복원
- **진단**:
  - `Tutorials`의 **원문 Markdown 덤프**는 위계(H1/H2/List/Code)의 시지각적 묶음(Proximity/Similarity)을 완전히 파괴한다.
  - `Tutorials` 워크숍 카드의 **`3 → 2 → 1` 역순 배열**은 좌→우 시간/난이도 연속성(Law of Continuity)을 거스른다.
  - `Tutorials` 스텝 목록의 **`1. [model...` / `2. [model...` 중복 말줄임**은 항목 간 변별력을 0으로 만든다.
  - `Timeline` 하단 탭의 **2줄 줄바꿈(`(F-` / `40)`)**은 탭 그룹의 시각적 연속성을 끊는다.
- **처방**:
  - CSP-safe 순수 React Markdown 렌더러 적용 (`Tutorials` 및 향후 `Academy`/`Challenge` 본문 공용).
  - 워크숍 정렬 `Common(1) → Vendor(2) → Model(3)` 오름차순 고정.
  - 스텝 목록 레이아웃을 `[행 1: 번호 + 전체 스텝 제목]` / `[행 2: 모델·난이도 보조 메타]` 2단 스택으로 개편.
  - `Timeline` 탭 `white-space: nowrap` + 간결 라벨 적용.

### Lens 7. Trust, Ethical Persuasion & Marketing UX — 프라이버시 신뢰와 비침해적 후원
- **진단**: 로컬 퍼스트 개발자 도구의 채택과 지속 가능성은 **"내 프롬프트가 몰래 유출되지 않는다"**는 확신(Trust Calibration)에 달려 있다. v2에 추가될 **Opt-In 커뮤니티 기여**와 **CoffeeWithMe 후원**이 다크 패턴이나 상업적 배너처럼 느껴지는 순간 제품 신뢰가 무너진다.
- **처방**:
  1. **Local-First Transparency**: TopBar의 모노크롬 `local-only` 자물쇠 칩은 어떤 테마에서도 변조 불가능하며, 클릭 시 즉시 **"외부 전송 건수 · 현재 프로젝트 데이터 등급 · Egress 정책 요약"** 팝오버를 보여준다.
  2. **Strictly `default: OFF` Opt-In Contribution**:
     - 최초 설치 및 모든 신규 프로젝트에서 커뮤니티 기여 스위치는 **반드시 `OFF`**로 고정한다.
     - Opt-In 활성화 시에도 `local-only` 프로젝트는 전송 대상에서 원천 제외됨을 명시하고, 실제 전송될 `shareable`/`redacted` 익명 요약 JSON을 **전송 전 100% 미리보기**로 확인시킨 뒤에만 전송한다.
     - 기여에 대한 정직한 상호 가치("익명화된 실험 통계가 커뮤니티 모델별 프롬프트 패턴 벤치마크 품질을 높입니다")를 차분히 안내하고, 언제든 1클릭 철회 가능하게 설계한다.
  3. **Tasteful Non-Intrusive CoffeeWithMe Sponsorship**:
     - 팝업 모달, 강제 카운트다운, 기능 잠금(Paywall), 외부 추적 스크립트/이미지 배지를 **전면 금지**한다(`CSP: default-src 'self'`).
     - 배치 위치는 오직 ① `Settings → Privacy, Opt-In & Support` 탭 내 정갈한 카드, ② `Welcome` 화면 하단의 절제된 1줄 푸터 링크, ③ 사용자가 첫 A/B 유의미 승리 또는 아카데미 수료를 달성한 직후 1회만 노출되는 닫기 가능(`Dismiss forever`) 축하 마이크로 배너로 한정한다.

---

## 4. Semantic Icon & Color System Specification

### 4.1 7 Lifecycle Zones + Settings OKLCH Token Table (`90 / 8 / 2` Compliant)

모든 Zone Accent는 **균일한 지각 명도(Light `L ≈ 0.48–0.55`, Dark `L ≈ 0.70–0.76`)**와 **절제된 채도(`C ≤ 0.13`)**로 설계하여 OLED 할레이션이나 네온 피로 없이 `<200ms` 구역 인지를 달성한다.

| Zone | Token Prefix | Light OKLCH / Hex | Dark OKLCH / Hex | Tint Surface (`*-bg`) | 의미 메타포 & 아이콘 (Semantic Icon) |
|---|---|---|---|---|---|
| **1. Editor** | `--zone-editor` | `oklch(0.50 0.13 255)` / `#2558B8` | `oklch(0.72 0.12 252)` / `#6EA3F2` | `8%` light / `12%` dark | **설계·집필 (Blueprint Ink)** — 만년필/문서 편집 (`IconEditor`) |
| **2. Playground** | `--zone-playground` | `oklch(0.49 0.12 162)` / `#157A5B` | `oklch(0.73 0.12 160)` / `#4DC49B` | `8%` light / `12%` dark | **실험·실행 (Lab Emerald)** — 플라스크/실행 터미널 (`IconPlayground`) |
| **3. Timeline** | `--zone-timeline` | `oklch(0.55 0.13 58)` / `#B86016` | `oklch(0.76 0.13 66)` / `#E0A44B` | `9%` light / `13%` dark | **분기·디버깅 (Cartographic Amber)** — 분기 노드 타임라인 (`IconTimeline`) |
| **4. Playbook** | `--zone-playbook` | `oklch(0.49 0.12 292)` / `#5E4FA8` | `oklch(0.73 0.12 290)` / `#A195E8` | `8%` light / `12%` dark | **지식·검증 기록 (Archival Indigo)** — 북마크 원장 (`IconPlaybook`) |
| **5. Plugins** | `--zone-plugins` | `oklch(0.49 0.11 196)` / `#1B7880` | `oklch(0.73 0.11 194)` / `#52B8C0` | `8%` light / `12%` dark | **확장·모듈 (Modular Teal)** — 4분할 블록 그리드 (`IconPlugins`) |
| **6. Publish** | `--zone-publish` | `oklch(0.50 0.13 18)` / `#B53D42` | `oklch(0.72 0.13 20)` / `#E87A7E` | `8%` light / `12%` dark | **검증 배포·릴리스 (Seal Crimson)** — 상향 릴리스/스탬프 (`IconPublish`) |
| **7. Tutorials** | `--zone-tutorials` | `oklch(0.52 0.12 128)` / `#4E7A22` | `oklch(0.74 0.12 128)` / `#8EC258` | `8%` light / `12%` dark | **학습·아카데미·챌린지 (Studio Olive)** — 펼쳐진 책/트로피 (`IconTutorials`) |
| **8. Settings** | `--zone-settings` | `oklch(0.45 0.01 260)` / `#57575F` | `oklch(0.70 0.01 260)` / `#9D9DA6` | `7%` light / `10%` dark | **시스템·보안 통제 (Neutral Slate)** — 기어/방패 (`IconSettings`) |

> **사용 면적 제한 규칙 (`90 / 8 / 2` Guardrail)**: `--zone-*` 토큰은 오직 ① 좌측 레일 활성 2px 인디케이터 & 활성 아이콘, ② 뷰 헤더 6px 구역 도트 및 선택된 옵션 칩 테두리, ③ 키보드 포커스 링에만 사용한다. 주행동 CTA 버튼은 변함없이 **Monochrome Primary (`#141416` / `#F2F2F4`)**를 유지한다.

### 4.2 Status Colors & Privacy Lock Immutability Invariant

| 상태 토큰 | Light / Dark 역할 | 테마 플러그인 오버라이드 허용 여부 |
|---|---|---|
| `--state-pass` / `--state-pass-bg` | Pass 판정, Diff 추가, `shareable` 도트, Doctor 통과 | **IMMUTABLE (금지)** — 승률/합격 위조 방지 |
| `--state-warn` / `--state-warn-bg` | 첫 분기점(Divergence), `redacted` 등급, 경고 | **IMMUTABLE (금지)** — 보안/분기 경고 은폐 방지 |
| `--state-fail` / `--state-fail-bg` | Fail 판정, Egress/Guard 차단, Diff 삭제 | **IMMUTABLE (금지)** — 차단/실패 은폐 방지 |
| `--state-envfail` | `env_failed` 중립 제외 상태 | **IMMUTABLE (금지)** — 모델 실패와 혼동 방지 |
| **`--state-privacy-bg` / `--state-privacy-fg`** | **`local-only` 자물쇠 칩 (`#EFEDE8`/`#141416` light, `#1A1A1F`/`#EDEDEF` dark)** | **STRICTLY IMMUTABLE (절대 잠금)** — 어떤 테마 플러그인도 `local-only` 잠금 표시를 배경에 숨기거나 `shareable` 녹색으로 위장할 수 없음 |

### 4.3 Vendor & v2 Feature Semantic Icon Mapping

모든 아이콘은 외부 SVG CDN이나 이모지 의존 없이 `web/src/components/Icons.tsx`의 `1.5px` stroke 정밀 인라인 SVG로 통일한다 (`CSP: default-src 'self'`).

| 대상 (Entity / Feature) | 아이콘 심볼 & 시각 규칙 | 적용 위치 |
|---|---|---|
| **Anthropic / Claude** | 기하학적 스파크/A-모노그램 + Warm Ochre 6px 상태 도트 | Agent Connect, TopBar Runner, Anthropic Academy 카드 |
| **OpenAI / Codex** | 육각 매듭 기하학 심볼 + Neutral/Mint 6px 상태 도트 | Agent Connect, Publish Codex 번들, OpenAI Academy 카드 |
| **Google / Gemini / Antigravity** | 4각 다이아몬드 스타 심볼 + Editorial Blue 6px 상태 도트 | Agent Connect, Antigravity 워크숍, Google Academy 카드 |
| **Ollama (Local Loopback)** | 로컬 머신 + 루프백 링 심볼 + Monochrome `127.0.0.1` 칩 | Agent Connect, Settings Loopback 진단 |
| **Placement / Position Impact** | 3단 스택 이동 화살표(`⇅` + 위치 바) | Timeline Diff, Editor 구조 진단 |
| **Theme Plugin** | 팔레트 스와치 3-도트 심볼 | TopBar Swatch Popover, Plugins 카탈로그, Left Rail |
| **Google Drive Backup Plugin** | 클라우드 + 자물쇠(`age` 암호화 배지 결합) | Settings Backup, Left Rail Plugin Panel |
| **Level Test / Challenge Arena** | 체크 실드 / 스코어 트로피 심볼 | Tutorials 허브 하위 탭 (`Workshops` · `AI Academies` · `Level Test Arena`) |
| **CoffeeWithMe Support** | 미니멀 커피 컵 라인 아이콘 (무채색, 호버 시 따뜻한 앰버 틴트) | Settings Support 탭, Welcome 푸터 |

---

## 5. Pluggable Theme System UX & Accessibility Rules

### 5.1 Built-In Themes + Theme Plugins 3-Surface Integration

v2 테마 시스템은 **기본 내장 테마(Built-In)**와 **설치된 테마 플러그인(`extensionPoints: ["theme"]`)**을 동일한 선언적 OKLCH 토큰 파이프라인으로 통합하며, 크롬 비대화를 막기 위해 정확히 **3개의 자연스러운 접점**에만 노출한다.

1. **TopBar Swatch Popover (우측 상단 테마 토글 확장)**:
   - 기존 `auto / light / dark` 단순 순환 버튼을 **경량 팝오버**로 승격한다.
   - 상단: `System (Auto) · Light · Dark` 3-세그먼트 스위치.
   - 중단: 내장 테마(예: `Archival Paper / Carbon` 기본, `Swiss Editorial`, `Warm Studio`, `High-Contrast AA+`) + 설치된 Theme Plugin을 **3-도트 미니 스와치 + 이름** 목록으로 표시하여 **1클릭 즉시 전환(실시간 미리보기)**.
   - 하단: `테마 더 찾아보기 (Plugins) →` 단축 링크.
2. **Settings → `Appearance & Themes` Gallery**:
   - 각 테마의 축소된 4-존 미니 워크벤치 프리뷰 카드(Rail + Canvas + Surface + Primary CTA)를 그리드로 제공.
   - 카드마다 **APCA 대비 검증 배지(`Lc 92 · WCAG AAA`)**, **출처/신뢰 등급(`core` / `verified` / `reviewed-local`)**, **1클릭 기본값 복원(`Reset to Default`)** 버튼 배치.
3. **Remix-Style Left Rail `PluginWorkbenchPanel`**:
   - 사용자가 Theme Plugin을 설치하고 좌측 레일 하단 플러그인 아이콘을 클릭하면, `PluginWorkbenchPanel`에서 해당 테마의 **선언적 토큰 목록(Read-Only Diff vs Default)**, **APCA/WCAG 자동 대비 감사 리포트**, **보안 잠금 토큰 보호 확인(`--state-privacy-*` 미변경 증명)**을 선언적 `uiCards`로 열람할 수 있다.

### 5.2 Accessibility & Security Hardening Rules (Zero CSP Violation, Guaranteed Contrast)

| 검증 계층 | 강제 규칙 (Mandatory Enforcement Rule) | 위반 시 동작 |
|---|---|---|
| **1. CSP & Injection Guard (`N-10`, `RT-10`)** | 테마 플러그인은 오직 `theme.json`의 **허용 목록 토큰 키**와 순수 색상 리터럴(`oklch(...)`, `#RRGGBB`, `rgba(...)`)만 선언 가능. 임의 CSS, `@import`, `url(...)`, `expression(`, `<style>` 원천 금지. | Layer 1 Install Guard가 **`block`** 판정, 설치 차단 |
| **2. Security Token Immutability** | `--state-privacy-bg`, `--state-privacy-fg`, `--state-pass*`, `--state-warn*`, `--state-fail*`, `--state-envfail*`는 테마 오버라이드 허용 목록에서 영구 제외. | 호스트 로더가 해당 키 무시 + 경고 로그 기록 |
| **3. APCA & WCAG 2.1 AA+ Automated Floor** | 테마 활성화 및 Install Guard 스캔 시 호스트가 주요 전경/배경 쌍(`--text-primary` on `--bg-surface`/`--bg-canvas`, `--text-secondary` on `--bg-surface`, `--action-primary-fg` on `--action-primary-bg`)의 대비를 자동 계산:<br/>• Primary Text: **APCA `|Lc| ≥ 75`** AND **WCAG `≥ 4.5:1`**<br/>• Secondary Text: **APCA `|Lc| ≥ 55`** AND **WCAG `≥ 4.5:1`**<br/>• UI Controls / Focus Ring: **WCAG `≥ 3.0:1`** | 바닥값 미달 시 경고 배지 표시 및 안전 폴백 토큰으로 자동 클램핑(또는 `High-Contrast` 강제 보호 모드 우선 적용) |
| **4. Reduced Motion & Forced Colors** | `@media (prefers-reduced-motion: reduce)`에서 `150ms` 전환 애니메이션을 `0ms`로 축소; OS `forced-colors: active` 감지 시 시스템 고대비 색상 존중. | 접근성 표준 자동 준수 |
| **5. Instant Safe Recovery** | 깨지거나 가독성이 떨어지는 서드파티 테마 적용 시에도 **`⌘⇧R` (또는 Settings `Reset Default Theme`)**과 `localStorage` 검증 실패 시 자동 기본 테마 복구(Fail-Safe) 보장. | 화면 먹통(White-on-White / Black-on-Black) 원천 방지 |

---

## 6. Prioritized Implementation Checklist (UX Debt Remediation → v2 Polish)

| 우선순위 | 항목 | 기대 효과 (Quantified Impact) |
|---|---|---|
| **P0** | `Tutorials` CSP-safe Markdown 렌더러 + `1→2→3` 정렬 + 스텝 2단 제목 수정 | 실습 본문 가독성 즉각 복구, 스텝 변별력 0%→100% |
| **P0** | `AgentConnectModal` 추천 2~3개 모델 축약 + `더보기` 토글 + 선택 칩/CTA 시각 분리 | 모달 버튼 **61개 → ~18개(-70%)**, 핵심 CTA 첫 화면 노출 |
| **P0/P1** | `SecondaryExplorer` & `RightInspector` Context-Aware Auto-Collapse | 비편집/초기 화면 가용 캔버스 **824px(57%) → 1,152–1,384px(80–96%)** |
| **P1** | 전 화면 내부 스펙 ID(`F-*`, `N-*`, `D-*`, `INF-*`) 제거 & 한/영 카피 통일 | 외재적 인지 부하 제거, 프로덕션 완성도 확보 |
| **P1** | `Timeline` 탭 `nowrap` 정리 + `Plugins` 카탈로그 Secondary 버튼 격하 + `Settings` 4탭 분할 | 시각적 위계 회복, 스크롤 피로도 60%+ 감소 |
| **P1** | 7-Zone OKLCH Semantic Accent + Dual-Coding 아이콘 + TopBar Swatch Popover | `<200ms` 전주의적 구역 인지 + Pluggable Theme 기반 완성 |
| **P2** | `default: OFF` Opt-In 기여 UI + 비침해적 CoffeeWithMe 배치 + Placement Impact 오버레이 | 로컬 퍼스트 신뢰를 훼손하지 않는 v2 커뮤니티/후원/디버깅 완성 |
