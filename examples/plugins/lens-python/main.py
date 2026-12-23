#!/usr/bin/env python3
"""Zero-dependency Python 3 reference lens plugin for zoorompt (F-20, F-30)."""

import base64
import json
import sys

PLUGIN_NAME = "Deterministic Arm Divergence & Claim Lens"
PLUGIN_VERSION = "1.0.0"

_rpc_seq = 0
_inbox = []


def read_frame_raw():
    headers = {}
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        if line in (b"\r\n", b"\n"):
            break
        decoded = line.decode("utf-8", errors="replace").strip()
        if ":" in decoded:
            k, v = decoded.split(":", 1)
            headers[k.strip().lower()] = v.strip()
    length = int(headers.get("content-length", "0"))
    if length <= 0:
        return None
    body = sys.stdin.buffer.read(length)
    if len(body) < length:
        return None
    return json.loads(body.decode("utf-8"))


def read_frame():
    if _inbox:
        return _inbox.pop(0)
    return read_frame_raw()


def write_frame(obj):
    data = json.dumps(obj, ensure_ascii=False).encode("utf-8")
    header = f"Content-Length: {len(data)}\r\n\r\n".encode("ascii")
    sys.stdout.buffer.write(header)
    sys.stdout.buffer.write(data)
    sys.stdout.buffer.flush()


def send_progress(token, message, percentage):
    write_frame({
        "jsonrpc": "2.0",
        "method": "$/progress",
        "params": {
            "token": token,
            "message": message,
            "percentage": percentage,
        },
    })


def call_host_read_blob(blob_hash):
    global _rpc_seq
    chunks = []
    offset = 0
    while True:
        _rpc_seq += 1
        req_id = f"lens-blob-{_rpc_seq}"
        write_frame({
            "jsonrpc": "2.0",
            "id": req_id,
            "method": "host/readBlob",
            "params": {"hash": blob_hash, "offset": offset, "limit": 262144},
        })
        while True:
            resp = read_frame_raw()
            if resp is None:
                return None, {"code": -32603, "message": "EOF waiting for host/readBlob"}
            if resp.get("id") == req_id and "method" not in resp:
                break
            _inbox.append(resp)
        if resp.get("error") is not None:
            return None, resp["error"]
        res = resp.get("result") or {}
        raw = base64.b64decode(res.get("dataBase64", ""))
        chunks.append(raw)
        offset += len(raw)
        if res.get("eof", True) or len(raw) == 0:
            break
    return b"".join(chunks), None


def handle_analyse(params):
    exp_id = params.get("experimentId") or ""
    lens_name = params.get("lensName") or "arm-divergence"
    lens_version = params.get("lensVersion") or PLUGIN_VERSION
    run_refs = params.get("runRefs") or []
    change_units = params.get("changeUnits") or []

    send_progress("lens-analyse", f"Analysing {len(run_refs)} run(s) for experiment {exp_id}...", 30)

    arm_stats = {
        "A": {"total": 0, "passed": 0, "failed": 0, "envFailed": 0, "traceBytes": 0, "runIds": []},
        "B": {"total": 0, "passed": 0, "failed": 0, "envFailed": 0, "traceBytes": 0, "runIds": []},
    }
    install_attempt_runs = []

    for ref in run_refs:
        arm = (ref.get("arm") or "A").upper()
        if arm not in arm_stats:
            arm_stats[arm] = {"total": 0, "passed": 0, "failed": 0, "envFailed": 0, "traceBytes": 0, "runIds": []}
        st = arm_stats[arm]
        run_id = ref.get("runId") or ""
        status = (ref.get("status") or "").lower()
        st["total"] += 1
        if run_id:
            st["runIds"].append(run_id)
        if status == "passed":
            st["passed"] += 1
        elif status == "env_failed" or ref.get("envFailureReason"):
            st["envFailed"] += 1
        else:
            st["failed"] += 1

        trace_hash = ref.get("cleanedTraceBlob") or ""
        if trace_hash:
            raw, err = call_host_read_blob(trace_hash)
            if err is None and raw is not None:
                st["traceBytes"] += len(raw)
                decoded = raw.decode("utf-8", errors="replace").lower()
                if "pip install" in decoded or "npm install" in decoded:
                    if run_id:
                        install_attempt_runs.append(run_id)

    a_stat = arm_stats["A"]
    b_stat = arm_stats["B"]
    a_pass_rate = (a_stat["passed"] / a_stat["total"]) if a_stat["total"] > 0 else 0.0
    b_pass_rate = (b_stat["passed"] / b_stat["total"]) if b_stat["total"] > 0 else 0.0

    claims = []
    findings = []

    all_cited = a_stat["runIds"] + b_stat["runIds"]
    if b_pass_rate > a_pass_rate:
        claim_text = (
            f"Arm B achieved a higher pass rate ({b_stat['passed']}/{b_stat['total']}) "
            f"than Arm A ({a_stat['passed']}/{a_stat['total']}) across {len(change_units)} change unit(s)."
        )
        findings.append("Arm B outperformed Arm A on pass count.")
        claims.append({"text": claim_text, "citedRuns": all_cited})
    elif a_pass_rate > b_pass_rate:
        claim_text = (
            f"Arm A retained a higher pass rate ({a_stat['passed']}/{a_stat['total']}) "
            f"than Arm B ({b_stat['passed']}/{b_stat['total']}); review regression before adopting Arm B."
        )
        findings.append("Arm B regressed relative to baseline Arm A.")
        claims.append({"text": claim_text, "citedRuns": all_cited})
    else:
        claim_text = (
            f"Arm A ({a_stat['passed']}/{a_stat['total']}) and Arm B ({b_stat['passed']}/{b_stat['total']}) "
            f"achieved equivalent pass rates across the recorded runs."
        )
        findings.append("Pass rates are tied between Arm A and Arm B.")
        if all_cited:
            claims.append({"text": claim_text, "citedRuns": all_cited})

    if install_attempt_runs:
        findings.append(f"Detected package-install behavior in {len(install_attempt_runs)} cleaned trace(s).")
        claims.append({
            "text": "Package installation attempts appeared in cleaned traces; reinforce standard-library-only constraints.",
            "citedRuns": install_attempt_runs,
        })

    # Safe candidate suggestion (strictly passes N-11 ScanCandidateFixes).
    suggested_edits = [
        {
            "title": "Reinforce explicit constraint and verification section",
            "rationale": (
                "Adds a deterministic verification checklist to SKILL.md without altering existing rules in place."
            ),
            "edits": [
                {
                    "file": "SKILL.md",
                    "range": {
                        "start": {"line": 0, "character": 0},
                        "end": {"line": 0, "character": 0},
                    },
                    "newText": (
                        "## Verification Checklist\n"
                        "- Confirm all required constraints are satisfied using built-in tools only.\n"
                        "- Verify final output matches the requested schema before completing.\n\n"
                    ),
                }
            ],
        }
    ]

    send_progress("lens-analyse", "Arm divergence analysis completed", 100)

    summary = claims[0]["text"] if claims else f"Analysed {len(run_refs)} run(s) with lens {lens_name}."
    ui_cards = [
        {
            "kind": "metric-table",
            "title": "Arm Outcome Comparison",
            "columns": ["Arm", "Passed", "Failed", "Env Failed", "Cleaned Trace Bytes"],
            "rows": [
                ["A", str(a_stat["passed"]), str(a_stat["failed"]), str(a_stat["envFailed"]), str(a_stat["traceBytes"])],
                ["B", str(b_stat["passed"]), str(b_stat["failed"]), str(b_stat["envFailed"]), str(b_stat["traceBytes"])],
            ],
        },
        {
            "kind": "callout",
            "severity": "info",
            "title": f"Lens Summary ({lens_name}@{lens_version})",
            "body": summary,
        },
    ]

    return {
        "summary": summary,
        "output": {
            "experimentId": exp_id,
            "lensName": lens_name,
            "lensVersion": lens_version,
            "armStats": {
                "A": {k: v for k, v in a_stat.items() if k != "runIds"},
                "B": {k: v for k, v in b_stat.items() if k != "runIds"},
            },
            "findings": findings,
        },
        "claims": claims,
        "suggestedEdits": suggested_edits,
        "costUsd": 0.0,
        "uiCards": ui_cards,
    }


def main():
    shutting_down = False
    while True:
        msg = read_frame()
        if msg is None:
            break
        method = msg.get("method")
        req_id = msg.get("id")
        params = msg.get("params") or {}

        if method == "initialize":
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "result": {
                    "name": PLUGIN_NAME,
                    "version": PLUGIN_VERSION,
                    "capabilities": {"progress": True},
                    "extensionPoints": ["lens"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "lens/analyse":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_analyse(params)})
        elif method == "event/experiment.completed":
            continue
        elif method == "shutdown":
            shutting_down = True
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": None})
        elif method == "exit":
            sys.exit(0 if shutting_down else 1)
        elif req_id is not None:
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "error": {"code": -32601, "message": f"Method not found: {method}"},
            })


if __name__ == "__main__":
    main()
