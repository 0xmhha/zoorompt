#!/usr/bin/env python3
"""Zero-dependency Python 3 reference linter plugin for zoorompt (F-29, F-37)."""

import json
import os
import re
import sys

PLUGIN_NAME = "Korean Clarity, Token Budget & Cross-Harness Linter"
PLUGIN_VERSION = "1.0.0"
PLUGIN_ID = os.environ.get("ZOOROMPT_PLUGIN_ID", "com.zoorompt.example.linter-python")

KO_HEDGES = [
    ("가능하면", "반드시", "Avoid vague Korean hedging ('가능하면'); use an explicit MUST constraint."),
    ("되도록", "반드시", "Avoid vague Korean hedging ('되도록'); specify an explicit rule."),
    ("적당히", "명확한 기준에 따라", "Avoid ambiguous phrasing ('적당히'); state concrete criteria."),
    ("알아서", "지정된 절차에 따라", "Avoid implicit delegation ('알아서'); define explicit steps."),
]

TOKEN_BUDGET_WARN = 1500
CLAUDE_ONLY_RE = re.compile(r"(\$ARGUMENTS|\ballowed-tools\s*:|!\`[^`]+\`)")

_rpc_seq = 0
_cancelled_ids = set()


def read_frame():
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


def write_frame(obj):
    data = json.dumps(obj, ensure_ascii=False).encode("utf-8")
    header = f"Content-Length: {len(data)}\r\n\r\n".encode("ascii")
    sys.stdout.buffer.write(header)
    sys.stdout.buffer.write(data)
    sys.stdout.buffer.flush()


def send_notification(method, params):
    write_frame({"jsonrpc": "2.0", "method": method, "params": params})


def send_host_log(level, message, fields=None):
    global _rpc_seq
    _rpc_seq += 1
    req_id = f"linter-log-{_rpc_seq}"
    write_frame({
        "jsonrpc": "2.0",
        "id": req_id,
        "method": "host/log",
        "params": {
            "level": level,
            "message": message,
            "fields": fields or {},
        },
    })
    # Read host response for reverse RPC (handling any interleaved cancel notifications).
    while True:
        msg = read_frame()
        if msg is None:
            return
        if msg.get("id") == req_id:
            return
        if msg.get("method") == "$/cancelRequest":
            cid = (msg.get("params") or {}).get("id")
            if cid is not None:
                _cancelled_ids.add(cid)


def estimate_tokens(text):
    # Deterministic rough heuristic suitable for English + Korean mixed prompts.
    words = len(text.split())
    chars_est = len(text) // 3
    return max(words, chars_est)


def check_files(params):
    files = params.get("files") or []
    target_model = (params.get("targetModel") or "").lower()
    diagnostics = []
    total_tokens = 0
    hedge_hits = 0
    compat_hits = 0

    send_notification("$/progress", {
        "token": "linter-check",
        "message": f"Checking {len(files)} file(s)...",
        "percentage": 25,
    })
    send_host_log("info", "running linter/check", {
        "fileCount": len(files),
        "targetModel": target_model,
        "dataClass": os.environ.get("ZOOROMPT_DATA_CLASS", ""),
    })

    for pf in files:
        path = pf.get("path", "SKILL.md")
        text = pf.get("text", "")
        est = estimate_tokens(text)
        total_tokens += est
        lines = text.splitlines()

        # 1. Korean hedging rules with candidateFixes[]
        for line_idx, line in enumerate(lines):
            for hedge, replacement, msg in KO_HEDGES:
                col = line.find(hedge)
                if col >= 0:
                    hedge_hits += 1
                    diagnostics.append({
                        "file": path,
                        "range": {
                            "start": {"line": line_idx, "character": col},
                            "end": {"line": line_idx, "character": col + len(hedge)},
                        },
                        "severity": 2,
                        "code": "ko-clarity/no-vague-hedging",
                        "source": PLUGIN_ID,
                        "message": msg,
                        "data": {
                            "evidence": {
                                "level": "guide-only",
                                "experimentIds": [],
                            },
                            "candidateFixes": [
                                {
                                    "title": f"Replace '{hedge}' with '{replacement}'",
                                    "rationale": "Eliminates ambiguous constraint wording",
                                    "edits": [
                                        {
                                            "file": path,
                                            "range": {
                                                "start": {"line": line_idx, "character": col},
                                                "end": {"line": line_idx, "character": col + len(hedge)},
                                            },
                                            "newText": replacement,
                                        }
                                    ],
                                }
                            ],
                        },
                    })

            # 3. Cross-harness compatibility (F-37)
            if target_model and not target_model.startswith("claude"):
                m = CLAUDE_ONLY_RE.search(line)
                if m:
                    compat_hits += 1
                    diagnostics.append({
                        "file": path,
                        "range": {
                            "start": {"line": line_idx, "character": m.start()},
                            "end": {"line": line_idx, "character": m.end()},
                        },
                        "severity": 3,
                        "code": "compat/cross-harness",
                        "source": PLUGIN_ID,
                        "message": f"Claude-specific syntax '{m.group(0)}' may not work on target model '{target_model}'.",
                        "data": {
                            "evidence": {"level": "guide-only", "experimentIds": []},
                        },
                    })

        # 2. Token budget rule
        if est > TOKEN_BUDGET_WARN:
            diagnostics.append({
                "file": path,
                "range": {
                    "start": {"line": 0, "character": 0},
                    "end": {"line": 0, "character": 0},
                },
                "severity": 2,
                "code": "budget/token-limit",
                "source": PLUGIN_ID,
                "message": f"Estimated {est} tokens exceeds recommended {TOKEN_BUDGET_WARN}-token budget.",
                "data": {
                    "evidence": {"level": "guide-only", "experimentIds": []},
                },
            })

    send_notification("$/progress", {
        "token": "linter-check",
        "message": "Lint completed",
        "percentage": 100,
    })

    ui_cards = [
        {
            "kind": "metric-table",
            "title": "Prompt Lint Summary",
            "columns": ["Check", "Hits"],
            "rows": [
                ["Korean Hedging", str(hedge_hits)],
                ["Cross-Harness Warnings", str(compat_hits)],
                ["Estimated Tokens", str(total_tokens)],
            ],
        },
        {
            "kind": "key-value",
            "title": "Linter Runtime Info",
            "entries": [
                {"key": "PID", "value": str(os.getpid())},
                {"key": "DataClass", "value": os.environ.get("ZOOROMPT_DATA_CLASS", "")},
                {"key": "DataDir", "value": os.environ.get("ZOOROMPT_DATA_DIR", "")},
            ],
        },
    ]
    if diagnostics:
        ui_cards.append({
            "kind": "callout",
            "severity": "warn",
            "title": "Linter Findings",
            "body": f"Detected {len(diagnostics)} diagnostic(s). Review candidate fixes before creating a new version.",
        })

    return {"diagnostics": diagnostics, "uiCards": ui_cards}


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
                    "extensionPoints": ["linter"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "$/cancelRequest":
            cid = params.get("id")
            if cid is not None:
                _cancelled_ids.add(cid)
        elif method == "linter/check":
            if req_id in _cancelled_ids:
                _cancelled_ids.discard(req_id)
                write_frame({
                    "jsonrpc": "2.0",
                    "id": req_id,
                    "error": {"code": -32800, "message": "RequestCancelled"},
                })
                continue
            result = check_files(params)
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": result})
        elif method in ("event/prompt.changed", "event/prompt.saved"):
            # Deterministic local observer: record receipt into plugin state dir.
            state_dir = os.environ.get("ZOOROMPT_DATA_DIR")
            if state_dir:
                try:
                    with open(os.path.join(state_dir, "last_event.json"), "w", encoding="utf-8") as fh:
                        json.dump({"event": method, "params": params}, fh, ensure_ascii=False)
                except OSError:
                    pass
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
