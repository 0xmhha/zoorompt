# zoorompt 시니어 프로덕트 디자이너 UI/UX 크래프트 기준서

> **목적**: Phase 2(`web/`) 및 Phase 7(`desktop/`) UI 구현 시 AI Slop을 원천 차단하고 Linear · Vercel Geist · Zed IDE · Figma Dev Mode 수준의 프로덕트 완성도를 유지하기 위한 **10대 시니어 크래프트 체크리스트(42항목)**와 **최종 확정 브랜드·글로벌 쉘 규격**을 단일 기준으로 고정합니다.
> **연관 문서**: [DESIGN.md](../../DESIGN.md) · [PRODUCT.md](../../PRODUCT.md) · [09-ui-ux-design-and-benchmarks.md](09-ui-ux-design-and-benchmarks.md) · [docs/design/prototype/index.html](../design/prototype/index.html)

---

## 1. 시니어 프로덕트 디자이너의 개발자 툴 UI 설계 10대 체크리스트 (42항목)

모든 `web/` PR 및 디자인 리뷰는 아래 10대 공학적 기준을 통과해야 합니다.

| # | 검토 영역 | 시니어 디자이너 필수 검증 항목 (42항목 요약) | 실무 기준 & 근거 |
|---|---|---|---|
| **1** | **지각 균일 컬러 & 채도 예산 (OKLCH + 90/8/2)** | ① HSL/HEX 임의 조합 금지, **OKLCH 지각 균일 스케일** 사용<br>② 무채색(뉴트럴) 지배력 **90%** 확보 (`Chroma ≤ 0.004`)<br>③ 다크 모드 청남색(`#0F172A`/`#111B2E`) 금지 → 진정한 **탄소·흑요석(`#08080A`/`#0B0B0D`/`#111114`)**<br>④ 라이트 모드 따뜻한 석재/아카이브 페이퍼(`#F6F5F2`/`#FFFFFF`) + 통일된 톤온톤 레일(`#EFEDE8`) | Linear LCH/OKLCH, Vercel Geist, `impeccable/quieter.md` |
| **2** | **극성 기반 명도 대비 (APCA vs WCAG)** | ⑤ 다크 모드 순백(`#FFFFFF`) 텍스트 금지 → **OLED 번짐(Halation) 방지 `#EDEDEF`(`L=0.935`)**<br>⑥ 다크 본문 **APCA `Lc -75 ~ -90`**, 보조 **`Lc -50 ~ -60`** 확보<br>⑦ 라이트/다크 기계적 반전 금지 — 테마별 채도·경계 독립 조율<br>⑧ 색맹 안전: 모든 상태 색상에 형태·아이콘·기호·텍스트 병행 | APCA, WCAG 2.1 AA |
| **3** | **필 수프 제거 & 모노크롬 CTA** | ⑨ **"Colored Pill Soup" 금지** — 메타데이터를 알록달록한 캡슐에 가두지 않음<br>⑩ 상태 표시는 **6px 상태 도트(`●`) + 정갈한 텍스트 + `/`·`·` 구분자**로 정제<br>⑪ **모노크롬 프라이머리 버튼**(`#141416` 라이트 / `#F2F2F4` 다크) 채택 — 원색 파란 CTA 버튼 금지<br>⑫ 시맨틱 색상은 **오직 실제 인과 데이터(Pass/Fail/분기점/Diff)**에만 2% 이내 사용 | Vercel Geist, Linear, Zed, `impeccable/craft-floor.md` |
| **4** | **서피스 위계 & 감산적 헤어라인** | ⑬ **Box-in-Box 금지** — 탐색기·플러그인·채점기 목록은 **플랫 행 + 1px 저불투명도 헤어라인**으로 구성<br>⑭ **Tonal Surface Lift** 우선: 무거운 그림자 대신 명도 단차와 `rgba(..., 0.075~0.09)` 헤어라인 사용<br>⑮ **동심원 곡률 공식(`R_inner = R_outer - padding`)** 준수 (`12px / 8px / 6px / 4px`) | Figma Dev Mode, Linear, Concentric Radius |
| **5** | **타이포그래피 & 한·영 광학 정렬** | ⑯ 6단계 고정 스케일(`11 / 12.5 / 13 / 14 / 18px`) 엄수<br>⑰ 자체 호스팅 **`Pretendard Variable` + `Geist Mono`/`JetBrains Mono`** (`CSP: default-src 'self'`)<br>⑱ 모든 수치(토큰·비용·지연·라인번호·p값) **`tabular-nums`** 강제<br>⑲ 다크 모드 광학 보정(`-webkit-font-smoothing: antialiased`, 자간 `+0.004em`, 한글 혼용 행간 `1.55–1.6`)<br>⑳ 버튼·탭 라벨 `text-box: trim-both`, 제목 `text-wrap: balance` + `-0.02em` 자간 | `impeccable/typeset.md`, Pretendard |
| **6** | **아이코노그래피 & 카르토그래피 정밀도** | ㉑ 사각 타일 안의 클립아트 아이콘 박스 금지<br>㉒ 단일 `1.5–1.6px` 스트로크 일관된 미니멀 SVG 아이콘<br>㉓ **시각 의사결정 타임라인**을 **스위스 철도 노선도(SBB) × Linear 로드맵 정밀도**(`1.5~2.2px` 선로, `14px` 원형 역 링, 단일 이중 링 분기점, 모노스페이스 시간·토큰)로 구현 | Swiss Cartography, Linear, Apple Instruments |
| **7** | **공간 리듬 · 그리드 · 크롬 밀도** | ㉔ 4px/8px 배수 그리드 & 고정 크롬(Top Bar `40px`, Rail `56px`/`212px`, Status `26px`)<br>㉕ **이중 밀도 리듬**: 크롬·Diff·테이블은 조밀하게, 타임라인 캔버스·블라인드 읽기 영역은 넉넉하게<br>㉖ 제목 위 여백 > 제목 아래 여백 | `impeccable/layout.md` |
| **8** | **인지 부하 & 정보 계층** | ㉗ **실눈 테스트(Squint Test)**: 1차 주인공 → 2차 보조 → 배경 즉시 구분<br>㉘ 결정 지점당 선택지 ≤ 4개(Miller/Cowan 법칙)<br>㉙ 화면당 Primary Filled CTA **최대 1개** | `impeccable/critique-rubric.md` |
| **9** | **키보드 퍼스트 · 마이크로 크래프트** | ㉚ `⌘K`, `⌘1`–`⌘6`, `⌘,`, `⌘\`, `1`/`T`/`2`, `Esc`를 1px 헤어라인 키캡(`4px` radius, `10.5px` mono)으로 표현<br>㉛ 포커스 링·텍스트 선택·스크롤바까지 팔레트에 통합<br>㉜ 모든 인터랙티브 컴포넌트 7대 상태(`default/hover/focus/active/disabled/loading skeleton/error+recovery`) 완비 | Linear, Raycast, `impeccable/craft-floor.md` |
| **10** | **도메인 정직성 & Zero-Slop 규율** | ㉝ Eyebrow Kicker, 그라데이션 텍스트, 네온 글로우, 장식용 글래스모피즘, 좌측 컬러 막대 바 전면 금지<br>㉞ `local-only` 보안 배지는 차분한 모노크롬 자물쇠 칩으로 표현(보라·빨강 금지)<br>㉟ 블라인드 투표(`F-13`)는 좌/우 완전 대칭 중립성 유지(Arm/Version 단서 0건) | `06-security-matrix`, `impeccable/craft-floor.md` |

---

## 2. 최종 확정 브랜드 마크 · 글로벌 쉘 · 검증 결과

### 2.1 확정 브랜드 아이덴티티 (`C-2` · 4-Toe Architectural Prompt Footprint)

- **의미**: **Zoo**(4-발가락 동물 발자국) + **Prompt**(패드 음각 `>`) + **발자취**(Append-only `v1 → v2 → v3` 진화 계보) + **스탬프**(검증 인장). 4개 발가락은 `Author · Run · Debug · Prove` 4대 순환 루프를 상징합니다.
- **최종 SVG 자산**:
  - [zoorompt-mark-light.svg](../design/brand/zoorompt-mark-light.svg) (Light `#141416` / `#FFFFFF`)
  - [zoorompt-mark-dark.svg](../design/brand/zoorompt-mark-dark.svg) (Dark `#F2F2F4` / `#0B0B0D`)
  - [zoorompt-stamp-verified.svg](../design/brand/zoorompt-stamp-verified.svg) (`F-43` 검증 릴리스 원형 인장)

### 2.2 통일된 6+1 축소/확장 좌측 내비게이션

- **상단 워크벤치 6개 (`a`–`f`)**: `Editor (⌘1)` · `Playground (⌘2)` · `Timeline (⌘3)` · `Plugins (⌘4)` · `Publish (⌘5)` · `Tutorials (⌘6)`
- **하단 시스템 그룹**: `Settings (⌘,)` + **축소(`56px`) ↔ 확장(`212px`) 토글(`⌘\`)**
- **기계적 품질 검증**: [docs/design/prototype/index.html](../design/prototype/index.html) 대상 `impeccable detect --json` **0건(`[]`)** 통과, 최종 6종 프리뷰([docs/design/previews/01..06.png](09-ui-ux-design-and-benchmarks.md#3-최종-확정-6대-화면-프리뷰-docsdesignpreviews)) `impeccable shot` (1440×900) 렌더링 및 `embed-prompt` 프로비넌스 기록 완료.
