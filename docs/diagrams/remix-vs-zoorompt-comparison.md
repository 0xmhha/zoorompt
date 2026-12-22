# Remix vs zoorompt 6단계 라이프사이클(`a`~`f`) 심층 비교 및 개선 분석서

> **목적**: Remix의 완성된 개발자 생애주기(`a` 작성 → `b` 컴파일/시뮬레이터 → `c` 테스트/디버깅 → `d` 플러그인 → `e` 실환경 배포/연동 → `f` 교육 튜토리얼)와 `zoorompt`의 기존 스펙을 정면 비교하여, **기존 `zoorompt`의 구조적 한계를 진단**하고 `docs/specs/`(`F-37`~`F-49`, `N-10`~`N-12`, `D-11`~`D-18`, `internal/diff`, `internal/capture`, `internal/publish`, `internal/tutorial`)에 반영한 개선 사항을 시각적으로 대조합니다.
> **연관 문서**: [zoorompt-architecture.md](zoorompt-architecture.md) · [zoorompt-diagrams.md](zoorompt-diagrams.md) · [remix-architecture-analysis.md](remix-architecture-analysis.md) · [remix-diagrams.md](remix-diagrams.md)

---

## 1. 핵심 진단: 기존 `zoorompt` 구조의 강점과 6가지 구조적 한계

기존 `zoorompt`(`0931199`)는 **"과학적 A/B 벤치마크 실험실(Batch Experiment Lab)"**로서는 Remix보다 훨씬 엄격하고 견고했지만(고정 슬롯 격리, 빈 `env`, Capture Proxy, Append-only 27테이블, `D-10a`~`D-12` Egress 게이트), **프롬프트/스킬을 매일 작성·디버깅·배포·학습하는 완성형 IDE** 관점에서는 아래 6가지 구조적 빈틈이 존재했습니다.

| 비교 축 | Remix 완성형 워크플로우 | 기존 `zoorompt`의 한계 (Before) | 개선된 `zoorompt` 설계 (After — `docs/specs/` 반영) |
|---|---|---|---|
| **a. 작성 에디터 & 컴파일** | Monaco 작성 → 즉시 `remix-solidity` 컴파일 + `remix-analyzer` 정적 검사 → `CompilerArtefacts` 발행 | Phase 1은 CLI 임포트만 있고 **임포트 구조 검증·토큰 린터 부재** | **Phase 1 임포트 구조 검증(`internal/diff`, `F-37`: frontmatter·누락 참조·`private/`) + Phase 3 토큰/크로스하네스 `linter` (`F-29`/`F-30`)**로 역할 중복 없이 분리 |
| **b. 시뮬레이터 실행 & 컨텍스트 관리** | 컴파일 후 **Remix VM**에서 수 초 내 빠른 배포·실행 반복 + `RemixDeepAgentMiddleware` 컨텍스트 봉투 | 사소한 수정에도 정식 A/B 실험(`F-09`)을 강제하고 **턴별 LLM Context 적재 원장·로컬 Ollama 러너 부재** | **`Playground / Quick-Run` (`F-38`, `D-13`)** + **세션별 LLM Context 원장 (`run_context_turn`, `F-47`)** + **Phase 4 로컬 Loopback Ollama / Phase 7 OpenAI (`F-48`, `D-16`)** |
| **c. 시나리오 테스트 & 시각 디버깅** | `TransactionsPlugin` **시나리오 JSON 녹화·재생** + `remix-debug` **스텝별 SourceMap 역매핑** | 단일 메시지 `case`와 정적 트레이스 뷰어만 존재 (**멀티턴 시나리오**, **시각 의사결정 다이어그램**, **동기화 결과 Diff** 부재) | **`scenario` 녹화·재생 (`F-39`)** + **5살도 이해하는 시각 의사결정 타임라인 & Arm A/B 최초 분기점 디버거 (`F-40`, `trace_step` 6종)** + **동기화 v1↔v2 Prompt & 결과/컨텍스트 Diff (`F-14`)** |
| **d. 플러그인 생태계 & 보안 리뷰** | `remix-plugins-directory` 카탈로그 + `HostPanel` UI 확장 + 런타임 권한 팝업 | 백엔드 stdio 격리는 뛰어나나 **카탈로그·선언적 UI** 및 **설치 전 정적 스캔·신뢰 등급·스폰 전 무결성 검증** 부재 | **커밋 고정 카탈로그 + 무원격 선언적 `uiCards[]` (`F-41`)** + **3계층 플러그인 보안 가드 & 리뷰 (`F-49`, `D-17`: Install Guard 정적 스캔, Trust Tiers, 스폰 전 `tree_sha256` `-32008`, `rlimit`/속도제한)** |
| **e. 실환경 배포 & 연동** | MetaMask → 테스트넷/메인넷 배포 → Sourcify 검증 → 실 컨트랙트 상호작용 | **전면 누락** — A/B 실험에서 Version B가 승리해도 실제 Agent Client에 **배포·설치·검증하는 경로 단절** | **`internal/publish` (`F-42`~`F-44`, `D-14`)**: 크로스벤더 패키징 → **`shareable` 전용** GitHub 릴리스(D-12 축소 명시, `shareable` 근거만 인용) → **기본 읽기전용 확인 + 옵트인 미리보기/확인/Undo 실클라이언트 설치** |
| **f. 교육용 튜토리얼** | `LearnEth` + `remix-workshops` (`config.yml` + 자동 채점 + 정답 Diff) + `WalkthroughService` | **전면 누락** — 검증된 실험 결과와 Claim을 학습·온보딩 콘텐츠로 전환하는 구조 부재 | **`internal/tutorial` (`F-45`, `F-46`, `D-15`)** (`tutorialPack`은 이름만 예약): 선언적 Git 워크샵 자동 채점 + **자신의 검증된 `shareable` A/B 실험을 워크샵 스텝으로 내보내기** |

---

## 2. 6대 축(`a`~`f`) 1:1 다이어그램 비교

### 축 (a): 작성 에디터 · 프리플라이트 컴파일 · 정적 검증

```mermaid
flowchart LR
    subgraph Remix_A["Remix (Solidity 작성 & 컴파일)"]
        RA1["Monaco Editor (.sol)"] --> RA2["remix-solidity 컴파일 + AstWalker 정적 분석"]
        RA2 --> RA3["CompilerArtefacts (ABI / Bytecode / SourceMap / AST)"]
        RA2 --> RA4["에디터 인라인 에러·경고 & QuickFix"]
    end

    subgraph Zoo_A["zoorompt 개선안 (Prompt/Skill 작성 & 구조/린트 검증)"]
        ZA1["React UI 에디터 (SKILL.md / plugin.json / prompt)"] --> ZA2["Phase 1 임포트 구조 검증 (diff: F-37) + Phase 3 토큰/호환성 Linter (F-29/F-30)"]
        ZA2 --> ZA3["Manifest SHA-256 + 3-Pass Change Unit (F-01, F-02)"]
        ZA2 --> ZA4["LSP 진단 + 가이드 인용 Hover + Candidate Fix Diff (F-17, F-33)"]
    end
```

---

### 축 (b): 로컬 시뮬레이터 실행 ↔ LLM 샌드박스 실행 & 정식 A/B 실험

```mermaid
flowchart LR
    subgraph Remix_B["Remix (로컬 EVM 시뮬레이터 배포·테스트)"]
        RB1["CompilerArtefacts"] --> RB2["Remix VM 선택 (메모리 EVM)"]
        RB2 --> RB3["빠른 배포 및 함수 호출 (udapp)"]
        RB2 --> RB4["단위 테스트 스위트 (remix-tests)"]
    end

    subgraph Zoo_B["zoorompt 개선안 (Playground 빠른 시도 + 컨텍스트 원장 + 정식 A/B 격리 실험)"]
        ZB1["prompt_version + import 검증 (F-37)"] --> ZB2["고정 Slot-k 격리 환경 (빈 env, Capture Proxy 컨텍스트 원장 F-47 + 키 주입 D-18)"]
        ZB2 --> ZB3["Playground 빠른 실행 (F-38: run_kind = exploratory, Verdict 제외)"]
        ZB2 --> ZB4["정식 A/B 실험 (F-09: Criteria 불변, 교차 실행, 9-4 + Fisher 판정)"]
    end
```

---

### 축 (c): 트랜잭션 시나리오/스텝 디버거 ↔ 멀티턴 시나리오/분기점·히스토리 디버거

```mermaid
flowchart LR
    subgraph Remix_C["Remix (트랜잭션 시나리오 & Opcode 스텝 디버깅)"]
        RC1["트랜잭션 실행 (udapp)"] --> RC2["TransactionsPlugin: 시나리오 JSON 녹화 & runScenario() 재생"]
        RC1 --> RC3["remix-debug: Opcode Trace -> CallTree -> SourceMap 라인 역매핑 + Gas 비용"]
    end

    subgraph Zoo_C["zoorompt 개선안 (멀티턴 시나리오, 시각 의사결정 디버거 & 동기화 v1-v2 Diff)"]
        ZC1["격리 Run 실행 (Arm A vs Arm B)"] --> ZC2["scenario 녹화 & 결정론적 재실행 (F-39: 멀티턴 + 선택적 Mock 도구)"]
        ZC1 --> ZC3["시각 의사결정 타임라인 & 분기점 디버거 (F-40: 6종 trace_step <-> Change Unit & 동기화 결과/컨텍스트 Diff F-14/F-47)"]
        ZC1 --> ZC4["문장별 과거 실험 히스토리(F-24) + Lens 분석 + Claim 검증(F-20..F-22)"]
    end
```

---

### 축 (d): 플러그인 설치 · 권한 · UI 확장 생태계

```mermaid
flowchart LR
    subgraph Remix_D["Remix (Iframe / Native / MCP 플러그인)"]
        RD1["remix-plugins-directory 탐색"] --> RD2["IframePlugin (postMessage) / Native / Electron IPC"]
        RD2 --> RD3["PermissionHandler (sensitiveCalls 세션 동의)"]
        RD2 --> RD4["HostPanel (SidePanel/MainPanel에 직접 DOM/Iframe 마운트)"]
    end

    subgraph Zoo_D["zoorompt 개선안 (3계층 보안 가드 + OS 프로세스 격리 + 카탈로그 + 선언적 UI)"]
        ZD1["커밋 고정(40-hex SHA) 플러그인 카탈로그 (F-41, D-06)"] --> ZD2["Install Guard 정적 스캔 · Trust Tiers · 스폰 전 tree_sha256 검증 (F-49, D-17)"]
        ZD2 --> ZD3["OS 자식 프로세스 (stdio, rlimit, Data Class 재시작, Zero-Secret, cleanedTraceBlob 전용)"]
        ZD3 --> ZD4["호스트 렌더링 선언적 uiCards[] (F-41: 스크립트·원격 리소스 차단 + 엄격 CSP)"]
    end
```

---

### 축 (e): MetaMask 실 네트워크 배포·검증 ↔ GitHub 릴리스 배포 & 실 Agent Client 설치/스모크 테스트

```mermaid
flowchart LR
    subgraph Remix_E["Remix (실 메인넷/테스트넷 배포 & 검증)"]
        RE1["PreDeployChecks 사전 점검"] --> RE2["MetaMask / WalletConnect 서명"]
        RE2 --> RE3["테스트넷 / 메인넷 온체인 배포"]
        RE3 --> RE4["Sourcify / Etherscan 소스 검증"]
        RE4 --> RE5["배포된 컨트랙트 실 호출 테스트"]
    end

    subgraph Zoo_E["zoorompt 개선안 (shareable 전용 GitHub 배포 & 옵트인 실 클라이언트 설치)"]
        ZE1["9-4 채택 기준 통과 shareable 버전 -> 크로스벤더 패키징 (F-42)"] --> ZE2["shareable 전용 근거 증명서 & Egress 검사 (redacted/local-only 차단, D-14)"]
        ZE2 --> ZE3["Keychain GitHub 토큰으로 PR / Tag / Release 배포 (F-43)"]
        ZE3 --> ZE4["기본: 읽기 전용 설치 상태 확인 (slot-k와 분리)"]
        ZE4 --> ZE5["옵트인: 명령·경로 미리보기 + 확인 + Undo 기록 + 스모크 테스트 (F-44)"]
    end
```

---

### 축 (f): LearnEth 워크샵 & Walkthrough ↔ 선언적 프롬프트 튜토리얼 & 실험 기반 학습 플레이북

```mermaid
flowchart LR
    subgraph Remix_F["Remix (LearnEth & Walkthrough)"]
        RF1["remix-workshops Git (config.yml + starter/test/answer)"] --> RF2["LearnEth Iframe -> 전용 워크스페이스 격리 생성"]
        RF2 --> RF3["solidityUnitTesting 자동 채점 + showAnswer"]
        RF4["WalkthroughService (driver.js + pre_action UI 투어)"]
    end

    subgraph Zoo_F["zoorompt 개선안 (모델별 인터랙티브 프롬프트 튜토리얼 & 플레이북)"]
        ZF1["선언적 Git 워크샵 (config.yml: common/vendor/model 태그 + starter/cases/graders/verified answer, F-45)"] --> ZF2["internal/tutorial -> 격리 튜토리얼 실행 (run_kind = tutorial)"]
        ZF2 --> ZF3["diff 구조 검증 + grade 자동 채점 + 정답 Diff & A/B 근거 표시"]
        ZF4["자신의 검증된 shareable A/B 실험 -> 워크샵 스텝 내보내기 + UI 투어 (F-46)"]
    end
```

---

## 3. 개선된 `zoorompt`에서 여전히 의도적으로 Remix와 다르게 유지한 핵심 원칙

개선을 통해 Remix의 전체 개발자 경험(`a`~`f`)을 모두 수용하면서도, `zoorompt`의 본질적 우위인 **과학적 엄밀성과 데이터 보안**은 단 하나도 양보하지 않았습니다:

1. **실사용 환경(`F-44`)과 격리 실험 환경(`slot-k`)의 물리적 분리**: GitHub에 배포해 로컬 Claude Code/Codex/Antigravity에 설치하더라도, `slot-k`는 매번 빈 `HOME`과 `--setting-sources ""`로 실행되므로 라이브 설치 플러그인이 향후 A/B 실험을 오염시키지 않습니다.
2. **탐색(`exploratory`)·튜토리얼(`tutorial`)과 정식 실험(`experiment`)의 엄격한 분리**: `run.run_kind`로 모든 실행을 구분하여, 빠른 Playground 시도나 학습 실행이 과학적 Verdict(`9-4`, `Fisher p`)에 섞이지 않습니다.
3. **플러그인 UI 확장의 Zero-Script & Zero-Remote-Resource 원칙 (`F-41`)**: Remix처럼 외부 플러그인에 Iframe/임의 JS 실행을 허용하는 대신, 호스트가 안전하게 렌더링하는 선언적 `uiCards[]` JSON 스키마로 제한하고 이미지 포함 모든 원격 리소스 로드 차단 + UI `Content-Security-Policy: default-src 'self'`를 강제하여 브라우저 우회 유출(`N-01`)을 차단했습니다.
4. **GitHub 배포 시 `shareable` 전용 불변 규칙 (`F-43`, `D-14`)**: `local-only`는 물론 `redacted`도 GitHub 릴리스를 금지합니다(redaction 시 콘텐츠 해시가 바뀌어 검증된 실험 근거가 무효화되기 때문). `provenance_blob` 역시 `shareable` 실험·Claim·케이스만 인용합니다.
5. **Candidate-Only + 반인젝션 보안 원칙 유지 (`F-23`, `F-33`, `N-10`–`N-12`)**: 린터·리뷰어·포매터·분석 제안 어느 것도 원본 프롬프트를 인플레이스로 덮어쓰지 않으며 정적 보안 스캔을 거칩니다. 또한 1회용 `#code` 인증 교환, Opaque `<iframe sandbox>`, Capture Proxy 아웃바운드 키 주입, 논스-격리 무도구 Judge, 복원 Tar-Slip 방어로 CISO 수준의 심층 방어를 유지합니다.
