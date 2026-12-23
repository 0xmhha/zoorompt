# ADR-004: Web UI Toolchain, Self-Hosted CSP Bundle & `go:embed` Strategy

- **Date**: 2026-12-22
- **Status**: Promoted to `D-21` in [`docs/specs/00-decisions.md`](../specs/00-decisions.md) (approved by author 2026-12-23)
- **Context**:
  - `D-03` & `D-11` specify Vite + React + CodeMirror 6 (`@codemirror/merge`) + discriminated-union typed reducers + Zod, served as static assets embedded into the single `CGO_ENABLED=0` Go binary (`N-06`) under strict `CSP: default-src 'self'` (`N-10`).
  - The local macOS environment provides Node `v24.21.0` and `npm` (while `pnpm` is not pre-installed globally).
- **Decision**:
  1. Pin exact dependency versions in `web/package.json` with a committed lockfile (`package-lock.json` via `npm`, or `pnpm-lock.yaml` if `corepack enable pnpm` is used — prefer `npm ci --ignore-scripts` locally and in CI so builds work out-of-the-box on any Node 24 machine without extra global installs, while keeping `packageManager` metadata ready for `pnpm` if desired; `--ignore-scripts` enforces the exact same supply-chain build-script lockdown as pnpm's `allowBuilds`!).
  2. Configure `web/vite.config.ts` to build static hashed assets directly into `internal/webui/dist/` with ZERO external CDN links, ZERO Google Fonts `<link>`, and ZERO inline `<script>` tags.
  3. Embed `internal/webui/dist/` via `//go:embed all:dist` in `internal/webui/embed.go`. Include a clean `.gitkeep` / minimal placeholder only before Wave 4, then replace with the real Vite production build in Wave 4 so `CGO_ENABLED=0 go build ./cmd/zoorompt` always produces a self-contained binary serving the full React workbench!
- **Consequences**: Zero external runtime assets, 100% CSP `default-src 'self'` compliance, reproducible lockfile installs with build scripts disabled by default, and a single CGO-free Go binary.
