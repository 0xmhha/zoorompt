# 099. Final QA Remediation & Unanimous GO Closure Record

- **Actor**: Coordinator
- **Date**: 2026-12-23
- **Final Gate**: **UNANIMOUS GO** (`QA-1`: GO · `QA-2`: GO · `QA-3`: GO · `21/21` Verification Checks `V-01`–`V-21` PASS)

## Independent QA Findings Caught & Remediated Before Sign-Off
1. **`QA1-B01` (Postgres trigger syntax on reserved `"case"`)**: Fixed `migrations/postgres/001_initial.sql` trigger loop to `format('... %I ON %I', 'trg_no_update_' || tbl, tbl)` + parity guard in `internal/store/migrations_parity_test.go`.
2. **`SEC-01` (macOS Seatbelt `DataDir` read isolation)**: Updated `internal/osx/process_unix.go` & `internal/plugins/host.go` to emit `(deny file-read* (subpath <DataDir>))` before carving out `InstallDir`, `StateDir`, `TempDir`, and `ReadScopes` — verified by live macOS `/usr/bin/sandbox-exec` kernel test (`session.json` -> `EPERM`, sibling `state/local-only` -> `EPERM`).
3. **`QA1-B02` / `SEC-02` / `QA1-M01` (Runtime LLM double-gating & `HostRedactorAdapter`)**: Wired `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}`, added `runners.DirectRequest.PreAuthorized` (`json:"-"`) with defense-in-depth `egress.ScanSecrets`, and updated `/api/health` redactor detection to inspect active installed redactor plugins in Store.
4. **`QA1-M02` (`/api/sync/run` Keychain wiring)**: Updated `internal/api/handlers_extensions.go` to lazily construct `zsync.ConnectPGXFromSecrets` + `zsync.NewHTTPObjectStoreFromSecrets` when not injected.
5. **`SEC-03` (APFS case-insensitive `private/` containment)**: Enforced `strings.EqualFold(..., "private")` across `osx`, `diff`, `runners`, `engine`, `grade`, `tutorial`, `publish`, and `analyse`.
6. **`QA1-m01`, `QA1-m02` -> `QA1-R01`**: Fixed `checklist_blob` parity parsing, enforced server-side `version_floor` derivation + canonical `source_kind` normalization (`"claim"|"review"|"suggestion"|"analysis"`), and added regression test in `internal/api/api_test.go`.
7. **`SEC-04`–`SEC-07`, `M-QA3-02`, `M-QA3-03`**: Enforced TLS 1.2+ / `Proxy: nil` / non-loopback HTTPS in GitHub/Drive/Postgres sync clients, moved `SIGTERM` into `osx.TerminateProcess`, added `AGE-SECRET-KEY-1` & `postgres://` to `.githooks/pre-commit`, prepended `<meta http-equiv="Content-Security-Policy">` inside `SandboxedArtifactFrame.tsx`, aligned dark-mode letter-spacing & `#FFFFFF` `BrandMark` fill, rebuilt `web/dist`, and verified `diff -rq web/dist internal/webui/dist` == `0`.

## Final Verification Matrix
- **QA-1 ([`090-qa-backend.md`](090-qa-backend.md))**: **GO** (`V-01`–`V-06` PASS, 19/19 Go test packages `-race` PASS, 40 tables / 39 RLS / 40 triggers, 22 golden fixtures, Python 3 9-extension-point conformance, `F-18`/`F-32` compile-time isolation).
- **QA-2 ([`091-qa-security-redteam.md`](091-qa-security-redteam.md))**: **GO** (`V-07`–`V-17b` 12/12 PASS, `CGO_ENABLED=0` + `otool -L`, 0 SQL `UPDATE`s, 0 DB/blob/secret artifacts, `RT-01`–`RT-12` all PASS, live `sandbox-exec` kernel test PASS).
- **QA-3 ([`092-qa-frontend-e2e.md`](092-qa-frontend-e2e.md))**: **GO** (`V-18`–`V-21` 4/4 PASS, TS 0 errors, Vitest 30/30, `web/dist`==`internal/webui/dist`, strict CSP zero-CDN/zero-inline-script, `DESIGN.md` OKLCH/`C-2` parity, live single-binary 14/14 REST + WS `auth_ok` Zod check PASS).
