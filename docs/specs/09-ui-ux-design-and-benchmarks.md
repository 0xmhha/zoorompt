# zoorompt UI/UX 벤치마킹 · 최종 화면 명세 및 프리뷰 카탈로그

> **목적**: Remix IDE 및 현대 소프트웨어·LLM 디버깅 지원 도구 4종의 UI/UX 패턴을 벤치마킹하고, `impeccable` (Operate Mode) 및 시니어 프로덕트 디자이너 크래프트 기준([10-senior-design-craft-review.md](10-senior-design-craft-review.md))을 반영해 확정한 **`zoorompt` 최종 6대 화면 명세와 픽셀 통일 프리뷰**를 정리합니다.
> **연관 문서**: [PRODUCT.md](../../PRODUCT.md) · [DESIGN.md](../../DESIGN.md) · [10-senior-design-craft-review.md](10-senior-design-craft-review.md) · [02-design.md](02-design.md) (§18) · [05-api-contract.md](05-api-contract.md) · [08-features-and-ux-spec.md](08-features-and-ux-spec.md)
> **인터랙티브 프로토타입**: [docs/design/prototype/index.html](../design/prototype/index.html)

---

## 1. Remix IDE 및 디버깅 지원 도구 UI/UX 벤치마킹

`zoorompt`의 UI는 개발자가 매일 사용하는 5대 검증 도구의 강점을 흡수하고, LLM 프롬프트 디버깅에 맞지 않거나 AI Slop을 유발하는 관습은 의도적으로 배제했습니다.

| 참조 도구 | 핵심 UI/UX 강점 (채택한 패턴) | `zoorompt` 적용 방식 | 의도적으로 배제한 패턴 (Anti-Pattern) |
|---|---|---|---|
| **Remix IDE** | 모듈러 워크벤치(Top Bar + 좌측 Rail + Side Panel + Main Studio + Bottom Bar), 스텝별 SourceMap 역매핑, LearnEth 워크샵 | 6+1 축소/확장 좌측 내비게이션(`Editor`~`Tutorials` + `Settings`), 타임라인 스텝 ↔ `SKILL.md` 라인 역매핑, 모델별 Git 튜토리얼 워크샵(`F-45`) | 외부 플러그인 임의 Iframe/JS DOM 마운트 → Zero-Script 선언적 `uiCards[]` + CSP `default-src 'self'`(`F-41`) |
| **VS Code Diff Viewer** | 동기화 Side-by-Side Split Diff, 빈 줄 정렬 패딩, Hunk 단위 마커 | CodeMirror 6 `MergeView` + **Centre-Rail Change-Unit Detent Spine**(`~`, `⇅`, `-`, `+`)으로 프롬프트 Diff와 결과/컨텍스트 Diff를 동시 연결(`F-02`, `F-14`) | 단순 줄 단위 문자열 비교 → 한·영 3-Pass Change Unit 및 포맷 노이즈 필터 적용 |
| **LangSmith / Langfuse** | 인라인 토큰·지연·비용 배지, 우측 Payload Inspector, Playground 즉시 시험 | 우측 Step Detail & Context Inspector, `tabular-nums` 수치 정렬, Playground 즉시 포크(`F-38`, `F-47`) | 초심자에게 압도적인 깊은 JSON 트리 기본 노출 → **스위스 노선도형 시각 의사결정 타임라인(`F-40`)** + 1-클릭 드릴다운 |
| **Chrome DevTools** | 턴별 페이로드·헤더·바디 분리 검사, 하단 텔레메트리 바 | 턴별 **Session Context Ledger(`F-47`)** 9종 `segments_json` 누적 막대 및 원문 검사(인증 헤더는 보안상 전면 제거) | 고밀도 Flamegraph의 가파른 학습 곡선 → 이산 턴/스텝 원형 역 노드로 치환 |
| **Promptfoo / Braintrust** | 케이스 × 변형 비교 매트릭스, 인간 평가 큐 | `9-4` + 양측 `Fisher p` 동시 표기 Verdict(`F-11`, `env_failed` 분리 `F-12`) + 서버 마스킹 블라인드 쌍대 투표(`F-13`) | 단일 "유의" 배지로 소표본 과신(`R-04`), 클라우드 전송 강제 |

---

## 2. 최종 확정 비주얼 시스템 및 브랜드 마크 요약 ([DESIGN.md](../../DESIGN.md))

- **확정 브랜드 마크 (`C-2` · 4-Toe Architectural Prompt Footprint)**:
  - **Zoo**(4-발가락 동물 발자국) + **Prompt**(패드 음각 `>`) + **발자취**(Append-only `v1 → v2 → v3` 계보) + **스탬프**(검증 인장). 4개 발가락은 `Author · Run · Debug · Prove` 4대 순환 루프에 대응합니다.
  - 표준 SVG: [zoorompt-mark-light.svg](../design/brand/zoorompt-mark-light.svg) · [zoorompt-mark-dark.svg](../design/brand/zoorompt-mark-dark.svg) · [zoorompt-stamp-verified.svg](../design/brand/zoorompt-stamp-verified.svg)
- **OKLCH 90/8/2 무채색 절제 & 모노크롬 CTA**:
  - **Light Mode**: 따뜻한 아카이브 페이퍼-스톤(`#F6F5F2` / `#EFEDE8` 톤온톤 레일 / `#FFFFFF`) + 모노크롬 Primary CTA(`#141416`).
  - **Dark Mode**: 진정한 무채색 탄소 흑요석(`#08080A` / `#0B0B0D` / `#111114`) + OLED 번짐 방지 `#EDEDEF` 텍스트 + 모노크롬 Primary CTA(`#F2F2F4`).
  - **통일된 6+1 좌측 메뉴**: 상단 `Editor (⌘1)` · `Playground (⌘2)` · `Timeline (⌘3)` · `Plugins (⌘4)` · `Publish (⌘5)` · `Tutorials (⌘6)` + 하단 고정 `Settings (⌘,)` 및 축소(`56px`) ↔ 확장(`212px`) 토글(`⌘\`).
- **상태 인지형 첫 화면**: 신규/단일 버전 프로젝트는 **Editor + Playground** 우선 진입, 비교/실험 보유 프로젝트는 **Decision Timeline & Synced Diff** 우선 진입.

---

## 3. 최종 확정 6대 화면 프리뷰 (`docs/design/previews/`)

> **합성 데이터 안내 (`N-07`)**: 모든 프리뷰는 `testdata/fixtures/`의 100% 익명 수작업 합성 픽스처(`sample-chart-skill` v1 vs v2)만을 사용하며, [docs/design/prototype/index.html](../design/prototype/index.html)에서 `impeccable detect` (`[]`, 0건) 통과 후 `impeccable shot` (1440×900)으로 직접 렌더링되었습니다.

### 화면 ①: 시각 의사결정 타임라인 & Arm A/B 최초 분기점 디버거 (Light · 축소 메뉴 `56px`)

- **핵심 과업 (`F-40`, `F-12`, `F-14`)**: 스위스 철도 노선도형 `1.5px` 선로와 `10px` 원형 역 링으로 `Turn 1` 공유 구간과 `Turn 2` 최초 분기점(`Arm B · v2` 성공 vs `Arm A · v1` `install_attempt` 차단)을 5초 만에 파악하고, 우측 Inspector에서 원인 `Change Unit #3`을 확인해 동기화 Diff로 점프합니다.

![zoorompt Screen 01 — Visual Decision Timeline (Light Collapsed)](../design/previews/01-visual-decision-timeline.png)

---

### 화면 ②: 동기화 `v1↔v2` Diff 스튜디오 & 세션 컨텍스트 원장 인스펙터 (Dark · 축소 메뉴 `56px`)

- **핵심 과업 (`F-02`, `F-14`, `F-47`)**: 상단 CodeMirror 6 동기화 `SKILL.md` Diff와 `28px` 센터 레일 Change Unit 디텐트(`~1`, `⇅2`, `~3`, `-4`, `+5`), 하단 출력 Diff 및 `9-4 / Fisher p = 0.029` 판정, 우측 턴별 **Session Context Ledger(`F-47`)** 9종 세그먼트 스택 바를 한 화면에서 검증합니다.

![zoorompt Screen 02 — Synced v1-v2 Diff & Context Ledger (Dark Collapsed)](../design/previews/02-synced-diff-and-context-ledger.png)

---

### 화면 ③: 플러그인 3계층 보안 가드 Risk Report & 커밋 고정 카탈로그 (Light · 확장 메뉴 `212px`)

- **핵심 과업 (`F-28`, `F-41`, `F-49`, `D-17`)**: 확장 사이드바(`212px`, `⌘1`–`⌘6`, `Settings ⌘,`, `Collapse ⌘\`)와 함께 플랫 헤어라인 커밋 고정 카탈로그, 악성 샘플 차단 리포트(`D-10e`·`N-12`·`N-08`), 우측 선언적 `uiCards[]` 및 `tree_sha256` 무결성 체크리스트를 제공합니다.

![zoorompt Screen 03 — Plugin Security Guard & Catalog (Light Expanded Sidebar)](../design/previews/03-plugin-security-guard-catalog.png)

---

### 화면 ④: 모델별 인터랙티브 튜토리얼 워크샵 (Light · 축소 메뉴 `56px`)

- **핵심 과업 (`F-45`, `F-46`, `D-15`)**: 40-hex 커밋 고정 비신뢰 워크샵(`Common | Claude 4.x | GPT / Codex | Ollama`), CodeMirror 6 실습 에디터, 검증된 `shareable` A/B 근거 기반 정답 Diff, 우측 격리 자동 채점(`run_kind=tutorial`) 결과를 제공합니다.

![zoorompt Screen 04 — Model-Specific Tutorial Workshop (Light Collapsed)](../design/previews/04-model-specific-tutorial-workshop.png)

---

### 화면 ⑤: 서버 마스킹 블라인드 쌍대 투표 화면 (Dark · 집중 모달)

- **핵심 과업 (`F-13`, `N-10`)**: 서버가 Arm/Version 식별자를 완전 제거한 `Option Left` vs `Option Right` 대칭 비교, Opaque `<iframe sandbox>` 기반 `report.html` 미리보기, 키보드 단축키(`[1]`, `[T]`, `[2]`, `[Esc]`)를 지원합니다.

![zoorompt Screen 05 — Server-Masked Blind Pairwise Vote (Dark Focus Modal)](../design/previews/05-blind-pairwise-vote.png)

---

### 화면 ⑥: 설정 및 보안 (`Settings`, Dark · 확장 메뉴 `212px`)

- **핵심 과업 (`N-08`, `D-10d`, `D-18`, `F-26`, `F-27`, `F-48`)**: 테마(`Auto / Light / Dark`) 및 사이드바 축소/확장 기본값, 비동기화 `login.keychain-db` 자격증명 상태(원문 절대 미노출), Claude Code CLI·Loopback Ollama 검증 상태, `0700` 비-Git 데이터 폴더 및 `age` 백업 진단을 통합 관리합니다.

![zoorompt Screen 06 — Settings & Security (Dark Expanded Sidebar)](../design/previews/06-settings-and-security.png)
