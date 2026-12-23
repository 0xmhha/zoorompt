# 01. High-Level Design (HLD) — Product Modules, Dependency DAG & Infrastructure

> **Scope**: Defines the product-level module decomposition, strict acyclic package dependency graph, runtime infrastructure topology, and cross-cutting security boundaries for `zoorompt`.
>
> **Upstream SSOT**: [`docs/specs/02-design.md`](../specs/02-design.md) · [`docs/specs/03-plan.md`](../specs/03-plan.md) · [`docs/diagrams/zoorompt-architecture.md`](../diagrams/zoorompt-architecture.md) · [`PRODUCT.md`](../../PRODUCT.md) · [`DESIGN.md`](../../DESIGN.md)

---

## 1. Product-Level Architectural Layers

`zoorompt` compiles into **one pure-Go (`CGO_ENABLED=0`) native binary** (`cmd/zoorompt`) containing 5 strictly layered subsystems plus an embedded static React SPA (`web/dist`) and out-of-process external plugins:

```mermaid
flowchart TB
    subgraph ClientLayer["L5: Presentation & External Clients (Loopback 127.0.0.1 Only)"]
        Browser["Browser / Future Electron Shell\n(React 19 + Vite + CodeMirror 6 + Zod)\nCSP: default-src 'self'"]
        CLI["Terminal CLI\n(zoorompt serve|import|run|status|verdict|context|doctor|version)"]
    end

    subgraph EdgeLayer["L4: Transport, Wiring & Embedded Assets"]
        API["internal/api\n127.0.0.1 HTTP REST + WS\n#code->HttpOnly, Host/Origin/Sec-Fetch-Site"]
        WebUI["internal/webui\ngo:embed web/dist (zero external CDN)"]
        Main["cmd/zoorompt\nDI Container & Lifecycle"]
    end

    subgraph OrchestrationLayer["L3: Product Workflow Orchestrators"]
        Engine["internal/engine\nA/B Scheduler, Interleave, Cost Cap,\nSlot Pool, Playground, Scenarios"]
        Publish["internal/publish\nCross-Vendor Packager, Shareable GitHub,\nLive Client Check & Smoke Test"]
        Tutorial["internal/tutorial\nUntrusted Git Workshops,\nIsolated Learner Grading & Export"]
    end

    subgraph DomainLayer["L2: Pure Domain & Subprocess Services"]
        Diff["internal/diff\nManifest SHA-256, F-37 Checks,\n3-Pass Change Units, Synced Diff"]
        Trace["internal/trace\n6 TraceSteps, 9 BehaviourEvents,\nCleanedTrace, Divergence"]
        Capture["internal/capture\n127.0.0.1 Proxy, Outbound Key Swap,\n9-Segment Context Ledger"]
        Runners["internal/runners\nClaudeCode, ClaudeAPI, Ollama,\nOpenAI, Codex, Antigravity"]
        Grade["internal/grade\n5 Grader Kinds, Anti-Injection Judge,\n9-4 Rule & Fisher Exact Test"]
        Review["internal/review\n3-Layer Guides, Isolated Zero-Tool\nReviewer, Citation Check & Cache"]
        Analyse["internal/analyse\nVersioned Lenses, Multi-Model Analysis,\nClaims, Scanned Suggestions, Rule Evidence"]
        Plugins["internal/plugins\nStdio JSON-RPC 2.0 Host, 3-Layer Guard,\ntree_sha256 Lock, Data-Class Restart, uiCards"]
        Backup["internal/backup\nVACUUM INTO + tar/zstd + age\nTar-Slip-Safe Restore Verifier"]
        Sync["internal/sync\nEgress-Routed 39-Table RLS Check\nPostgres + S3 Hash Sync"]
    end

    subgraph FoundationLayer["L1: Core Persistence, Security Gate & OS Abstraction"]
        Store["internal/store + migrations/\n40 Append-Only Tables (SQLite + Postgres)\nCAS Blobs (blobs/xx/sha256)"]
        Egress["internal/egress\nSINGLE Mandatory Network Gate\n24-Row Policy, Loopback Hook, INF-15 Scanner"]
        Secrets["internal/secrets\nTyped Slots, Redacted Value Wrapper"]
        OSX["internal/osx\nmacOS login.keychain-db (-i stdin),\n0700/0600, ContainPath, MNT_LOCAL, Sandbox"]
    end

    Browser -->|"HTTP + WS 127.0.0.1"| API
    CLI --> Main
    Main --> API
    API --> WebUI
    API --> Engine & Diff & Trace & Grade & Review & Analyse & Plugins & Publish & Tutorial & Backup & Sync & Store & Secrets & Egress
    Engine --> Runners & Capture & Trace & Grade & Plugins & Store & Egress & OSX
    Publish --> Diff & Store & Egress & Secrets & OSX
    Tutorial --> Diff & Engine & Grade & Store & Egress & OSX
    Runners --> Capture & Trace & Egress & Secrets & OSX
    Capture --> Egress & Secrets & Store
    Grade --> Egress & Plugins & Store
    Review --> Runners & Egress & Store
    Analyse --> Runners & Egress & Plugins & Store
    Plugins --> Egress & Store & OSX
    Backup --> Store & Egress & Secrets & OSX
    Sync --> Store & Egress & Secrets
    Egress --> Store
    Store --> OSX
    Secrets --> OSX
```

---

## 2. Strict Acyclic Package Dependency Matrix (Anti-Cycle Invariant)

Every Go package MUST strictly import ONLY packages in lower layers (or explicitly permitted peer contracts). Any violation is caught by Go's compiler AND an explicit architecture test (`internal/review/isolation_test.go` verifies `internal/runners` NEVER transitively imports `internal/review` per `F-18`!).

| Layer | Package | Allowed Internal Imports | Strictly Forbidden Imports |
|---|---|---|---|
| **L0** | `migrations` | *(none — `embed.FS` only)* | Any `internal/*` |
| **L1** | `internal/osx` | *(stdlib only)* | Any `internal/*` |
| **L1** | `internal/secrets` | `internal/osx` | `store`, `egress`, `api` |
| **L1** | `internal/store` | `internal/osx`, `migrations` | `egress`, `runners`, `api`, `plugins` |
| **L1** | `internal/egress` | `internal/store` *(only `DataClass` & `AuditEntry`/`AuditRecorder`)* | `runners`, `api`, `plugins`, `secrets` |
| **L2** | `internal/diff` | `internal/osx`, `internal/store` | `runners`, `egress`, `review`, `api` |
| **L2** | `internal/trace` | `internal/store` | `runners`, `review`, `api` |
| **L2** | `internal/capture` | `internal/store`, `internal/egress`, `internal/secrets` | `runners`, `review`, `api` |
| **L2** | `internal/plugins` | `internal/osx`, `internal/store`, `internal/egress` *(defines own narrow `LLMCompleter` interface — ZERO import of `runners`)* | **`internal/runners` (`F-32`!)**, `engine`, `api` |
| **L2** | `internal/runners` | `internal/osx`, `internal/secrets`, `internal/store`, `internal/egress`, `internal/capture`, `internal/trace` | **`internal/review` (`F-18`!)**, `internal/plugins` (`F-32`!), `internal/api` |
| **L2** | `internal/grade` | `internal/store`, `internal/egress`, `internal/trace`, `internal/plugins`, `internal/osx` *(uses narrow `LLMCompleter` interface)* | `internal/review`, `internal/api` |
| **L2** | `internal/review` | `internal/store`, `internal/egress`, `internal/plugins` *(uses narrow `LLMCompleter` interface)* | `internal/engine`, `internal/api` |
| **L2** | `internal/analyse` | `internal/store`, `internal/egress`, `internal/plugins`, `internal/diff`, `internal/grade` *(uses narrow `LLMCompleter` interface)* | `internal/engine`, `internal/api` |
| **L2** | `internal/backup` | `internal/osx`, `internal/secrets`, `internal/store`, `internal/egress`, `internal/plugins` | `internal/api` |
| **L2** | `internal/sync` | `internal/secrets`, `internal/store`, `internal/egress` | `internal/api`, `internal/runners` |
| **L3** | `internal/engine` | `internal/osx`, `internal/store`, `internal/egress`, `internal/capture`, `internal/runners`, `internal/trace`, `internal/grade`, `internal/plugins` | **`internal/review` (`F-18`!)**, `internal/api` |
| **L3** | `internal/publish` | `internal/osx`, `internal/secrets`, `internal/store`, `internal/egress`, `internal/diff` | `internal/engine`, `internal/api` |
| **L3** | `internal/tutorial` | `internal/osx`, `internal/store`, `internal/egress`, `internal/diff`, `internal/grade`, `internal/engine` | `internal/api` |
| **L4** | `internal/webui` | *(stdlib `embed` only)* | Any `internal/*` |
| **L4** | `internal/api` | All L1–L3 packages + `internal/webui` | `cmd/*` |
| **L4** | `cmd/zoorompt` | All packages (wires DI graph & CLI commands) | *(none)* |

> **Key Architectural Boundary (`F-18`)**: Because `internal/runners` and `internal/engine` NEVER import `internal/review` and NEVER query `review` / `review_finding` tables, review-to-run contamination is structurally impossible at compile time.

---

## 3. Runtime Infrastructure Architecture

### 3.1 Local Filesystem Layout (Strictly Outside Git, Mode `0700`, `N-07`)

```text
~/Library/Application Support/zoorompt/        # 0700; refused if git rev-parse succeeds (N-07)
├── session.json                               # 0600 atomic write: {port, token, pid, startedAt}
├── zoorompt.db                                # SQLite WAL mode, foreign_keys=ON, busy_timeout=5000ms
├── zoorompt.db-wal / zoorompt.db-shm          # Active WAL journals (VACUUM INTO snapshots safely)
├── blobs/                                     # 0700 CAS store
│   └── <2-hex>/<64-hex-sha256>                # 0600 atomic temp+fsync+rename, read tamper-verified
├── runs/                                      # 0700 isolated execution slots
│   ├── slot-0/{home, work}                    # Reused deterministically by A/B pairs; wiped before run
│   ├── slot-1/{home, work}                    # Cleaned unread on startup if orphaned (INF-04)
│   └── <run-ulid>/                            # Archived run metadata/raw outputs (private/ deleted unread)
├── plugins/                                   # 0700 installed plugins
│   └── <plugin-id>/
│       ├── install/<install-ulid>/            # Immutable code snapshot locked by tree_sha256 (F-49)
│       └── state/
│           ├── shareable/                     # Isolated ZOOROMPT_DATA_DIR per data_class (D-10e)
│           ├── redacted/
│           └── local-only/
└── logs/                                      # 0700 zero-secret diagnostic logs
    ├── zoorompt.log
    └── plugin-<plugin-id>.log                 # Plugin stderr captured here (never stdout)
```

### 3.2 Network & Process Trust Topology

| Plane | Bind Address / Channel | Authentication & Isolation | Outbound Enforcement |
|---|---|---|---|
| **Local Web UI & API** | `127.0.0.1:<ephemeral>` (HTTP/1.1 + WS) | Single-use 30s `#code` → `HttpOnly; SameSite=Strict` cookie + 2s WS ticket; `Host`/`Origin`/`Sec-Fetch-Site`; zero CORS; strict CSP `default-src 'self'` | Zero browser outbound network (`CSP: default-src 'self'`); untrusted HTML/SVG inside opaque `<iframe sandbox>` (`N-10`) |
| **Capture Proxy** | `127.0.0.1:<ephemeral>` (`/{256-bit-secret}/...`) | Constant-time path secret per run; refuses unknown secret (`403`) & redirects; fixed provider host allow-list | All upstream forwarding routed through `internal/egress`; outbound Keychain real-key swap (`D-18`) |
| **Runner Subprocesses** | Child process per run (`slot-k`) | Built from empty `cmd.Env`; clean `HOME`/`TMPDIR`/`CLAUDE_CONFIG_DIR`; `--setting-sources ""`; `--strict-mcp-config`; `--no-session-persistence`; process-group `Setpgid` kill (`INF-04`) | `egress.Authorize` before spawn; post-run `system/init` allow-list & `answered_models` validation |
| **Plugin Subprocesses** | Stdio JSON-RPC 2.0 (`Content-Length`) | Empty `cmd.Env` + class-split `ZOOROMPT_DATA_DIR`; pre-spawn `tree_sha256` (`-32008`); `rlimit` + reverse-RPC rate limit (`-32009`); macOS `sandbox-exec` best effort | Zero API keys in env; `host/requestLlmCall` host-derived & routed through `internal/egress` |
| **Local Models (Ollama)** | Loopback HTTP (`127.0.0.0/8`, `::1`) | `egress.NewLoopbackHTTPClient` dial-time IP check on EVERY resolved IP + redirect refusal (`D-10d`, `RT-10`) | Proxy env disabled (`Proxy: nil`); eligible for `local-only` analysis (`D-16`) |
| **External Providers / GitHub / Drive / Cloud** | HTTPS TLS 1.2+ | Credentials fetched on demand from macOS `login.keychain-db` via `/usr/bin/security -i` stdin (Spike D, `N-08`) | 100% routed through `internal/egress.Gate.Prepare` (24-row policy + `D-12` fail-closed redaction + `INF-15` secret scan + `audit` log) |

### 3.3 Concurrency & Lifecycle Model

- **SQLite Concurrency**: Single local process with `WAL` mode + `busy_timeout=5000ms`; writes to `audit` serialized via `Store.auditMu`; run terminal writes (`run` + 5 child tables) committed inside one atomic transaction (`LE-03`) so concurrent readers never observe half-written runs.
- **Slot Pool (`internal/engine`)**: Bounded semaphore of `N` fixed slots (`slot-0 .. slot-(N-1)`). For every `(case_i, repeat_r)` pair, **Arm A and Arm B execute sequentially on the exact same slot `k`** so `cwd` and `HOME` paths in the harness system prompt are byte-identical (`02-design.md` §5.4).
- **WebSocket Event Hub (`internal/api`)**: Thread-safe pub/sub fan-out with a 1,000-event ring buffer keyed by monotonic `seq` so reconnecting clients resume cleanly (`{ type: "resume", lastSeq }`) or fall back to `{ type: "resync_required" }`.
- **Graceful Shutdown & Emergency Panic Stop (`INF-04`)**: `SIGINT`/`SIGTERM` (or UI `⌘.` panic stop) kills all active runner process groups (`syscall.Kill(-pgid, SIGKILL)`), sends `shutdown`→`exit` to all active plugins, removes `session.json`, and closes SQLite cleanly.
