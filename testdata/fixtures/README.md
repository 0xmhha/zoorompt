# zoorompt Golden Test Fixtures (`testdata/fixtures/`)

All files in this directory are **100% hand-made, synthetic, and anonymized** in strict compliance
with `N-07` and `AGENTS.md`. Zero real run traces, raw experiment data, databases, or secrets live
here.

| Folder | Target Package / Feature | Contents |
|---|---|---|
| `diff/` | `internal/diff` (`F-02`) | Bilingual EN/KR `v1/SKILL.md` vs `v2/SKILL.md` and `expected_change_units.json` covering all 5 kinds (`add`, `remove`, `modify`, `reorder`, `format`), 3 scopes (`word`, `sentence`, `structure`), code-block dots, URLs, YAML frontmatter, and Korean sentence endings (`다.`, `요.`) |
| `trace/` | `internal/trace`, `internal/grade` (`F-12`, `F-40`) | Synthetic `arm_a_stream.jsonl`, `arm_b_stream.jsonl`, `env_fail_stream.jsonl`, and `expected_timeline_and_divergence.json` covering 6 `trace_step` visual nodes, deterministic plain-language labels, 9 `behaviour_event` kinds, `cleaned_trace` scrubbing, `env_failed` separation, and Arm A vs B first divergence |
| `context/` | `internal/capture` (`F-06`, `F-47`) | Synthetic `sample_messages_request.json` (modeled on Spike B/C's observed `/v1/messages` schema) and `expected_context_segments.json` defining `run_context_turn.segments_json` classification rules |
| `security/` | `internal/api`, `internal/grade`, `internal/plugins`, `internal/egress` (`N-10`–`N-12`, `F-49`, `RT-01`–`RT-12`) | Synthetic red-team attack fixtures: `judge_prompt_injection.json`, `malicious_candidate_fix.json`, `malicious_plugin_manifests.json`, and `xss_artifact.html` |
