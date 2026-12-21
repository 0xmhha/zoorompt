# Agent rules for zoorompt

These rules apply to every coding agent working in this repository.

## No raw data in the repository (N-07)

- Never add raw data, databases, backups, experiment results, run traces, or exports to the
  repository, even as test fixtures. Fixtures under `testdata/` are anonymised and hand-made.
- The zoorompt data folder (`~/Library/Application Support/zoorompt/`) is never inside a git
  repository. Do not create a data folder, `blobs/`, `runs/`, or `*.db` file here.
- Never write secrets (API keys, cloud or Drive credentials) to any file (N-08).

## Specs come first

- `docs/specs/` is the source of truth. Implementation follows agreed documents only.
- Decisions are recorded in `docs/specs/00-decisions.md` only after the author approves them.
