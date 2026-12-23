# ADR-005: Pure-Go (`CGO_ENABLED=0`) Dependency Selection

- **Date**: 2026-12-22
- **Status**: Active (Autonomous Engineering Decision)
- **Context**: `N-06` mandates one CGO-free Go binary (`CGO_ENABLED=0`, zero non-system C library linkage in `otool -L`). Multiple Phase 1–7 packages need SQLite, ULIDs, WebSockets, `age` encryption, `zstd` compression, YAML parsing (`SKILL.md` frontmatter + tutorial `config.yml`), and Postgres connectivity.
- **Decision**: Standardize strictly on vetted, widely adopted pure-Go modules:
  - SQLite: `modernc.org/sqlite` *(already in `go.mod`)*
  - Monotonic ULIDs: `github.com/oklog/ulid/v2` *(already in `go.mod`)*
  - WebSocket: `github.com/coder/websocket` (pure Go, context-native, clean close codes e.g. `4401`)
  - Encryption (`F-26`): `filippo.io/age` (pure Go X25519)
  - Compression (`F-26`): `github.com/klauspost/compress/zstd` (pure Go zstd)
  - YAML (`F-37`, `F-45`): `gopkg.in/yaml.v3` (pure Go)
  - Postgres (`F-27`, `D-07`): `github.com/jackc/pgx/v5` (pure Go `pgx` driver; `internal/sync` also accepts a clean `PGClient` interface so unit/integration tests run fast offline without requiring a running Postgres daemon!)
- **Consequences**: Every dependency compiles cleanly under `CGO_ENABLED=0` on macOS (`darwin/arm64`) and Linux CI with zero C toolchains.
