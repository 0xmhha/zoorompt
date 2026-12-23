#!/usr/bin/env python3
"""Zero-dependency Python 3 reference reviewer plugin for zoorompt (F-17, F-30)."""

import base64
import json
import os
import sys

PLUGIN_NAME = "Guide-Cited Prompt Reviewer"
PLUGIN_VERSION = "1.0.0"
PLUGIN_ID = os.environ.get("ZOOROMPT_PLUGIN_ID", "com.zoorompt.example.reviewer-python")

HEDGING_TERMS = [
    ("가능하면", "반드시"),
    ("되도록", "반드시"),
    ("if possible", "MUST"),
    ("try to", "MUST"),
    ("maybe", "MUST"),
]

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
        req_id = f"reviewer-blob-{_rpc_seq}"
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


def extract_verbatim_quote(entry):
    text = (entry.get("text") or "").strip()
    if not text:
        return ""
    first_line = text.splitlines()[0].strip()
    if len(first_line) > 120:
        return first_line[:120]
    return first_line


def build_citation(entry):
    if not entry:
        return {"uncited": True}
    quote = extract_verbatim_quote(entry)
    if not quote:
        return {"uncited": True}
    return {
        "entryHash": entry.get("hash", ""),
        "layer": entry.get("layer", "common"),
        "sourceUrl": entry.get("sourceUrl", ""),
        "quotedSpan": quote,
    }


def select_guide_entry(entries, keywords):
    for entry in entries:
        lower = (entry.get("text") or "").lower()
        for kw in keywords:
            if kw in lower:
                return entry
    return entries[0] if entries else None


def handle_review(params):
    files = params.get("files") or []
    guide_set = params.get("guideSet") or {}
    entries = guide_set.get("entries") or []
    target_model = guide_set.get("targetModel") or params.get("reviewerModel") or "default"

    send_progress("reviewer-review", f"Reviewing {len(files)} file(s) against {len(entries)} guide(s)...", 25)

    explicit_guide = select_guide_entry(entries, ["explicit", "direct", "constraint", "must", "명확"])
    format_guide = select_guide_entry(entries, ["format", "output", "verify", "schema", "형식"])

    diagnostics = []
    files_reviewed = 0
    cited_hashes = set()

    for fref in files:
        path = fref.get("path", "SKILL.md")
        blob_hash = fref.get("blobHash", "")
        text = ""
        if blob_hash:
            raw, err = call_host_read_blob(blob_hash)
            if err is None and raw is not None:
                text = raw.decode("utf-8", errors="replace")
        files_reviewed += 1
        lines = text.splitlines()

        found_hedging = False
        for line_idx, line in enumerate(lines):
            lower_line = line.lower()
            for hedge, replacement in HEDGING_TERMS:
                pos = lower_line.find(hedge.lower())
                if pos >= 0:
                    found_hedging = True
                    orig_span = line[pos : pos + len(hedge)]
                    citation = build_citation(explicit_guide)
                    if citation.get("entryHash"):
                        cited_hashes.add(citation["entryHash"])
                    diagnostics.append({
                        "file": path,
                        "range": {
                            "start": {"line": line_idx, "character": pos},
                            "end": {"line": line_idx, "character": pos + len(hedge)},
                        },
                        "severity": 2,
                        "code": "reviewer/explicit-constraints",
                        "source": PLUGIN_ID,
                        "message": f"Replace ambiguous hedging '{orig_span}' with an explicit constraint ('{replacement}').",
                        "data": {
                            "citation": citation,
                            "evidence": {"level": "guide-only", "experimentIds": []},
                            "candidateFixes": [
                                {
                                    "title": f"Tighten '{orig_span}' to '{replacement}'",
                                    "rationale": "Grounded in active guide set explicit-constraint guidance",
                                    "edits": [
                                        {
                                            "file": path,
                                            "range": {
                                                "start": {"line": line_idx, "character": pos},
                                                "end": {"line": line_idx, "character": pos + len(hedge)},
                                            },
                                            "newText": replacement,
                                        }
                                    ],
                                }
                            ],
                        },
                    })

        lower_all = text.lower()
        has_output_contract = any(
            tok in lower_all for tok in ("output", "format", "json", "markdown", "출력", "형식")
        )
        if not has_output_contract:
            citation = build_citation(format_guide)
            if citation.get("entryHash"):
                cited_hashes.add(citation["entryHash"])
            end_line = len(lines)
            diagnostics.append({
                "file": path,
                "range": {
                    "start": {"line": 0, "character": 0},
                    "end": {"line": 0, "character": 0},
                },
                "severity": 3,
                "code": "reviewer/output-contract",
                "source": PLUGIN_ID,
                "message": "Prompt lacks an explicit output format or verification contract.",
                "data": {
                    "citation": citation,
                    "evidence": {"level": "guide-only", "experimentIds": []},
                    "candidateFixes": [
                        {
                            "title": "Append explicit output format section",
                            "rationale": "Provides deterministic output structure for grading and review",
                            "edits": [
                                {
                                    "file": path,
                                    "range": {
                                        "start": {"line": end_line, "character": 0},
                                        "end": {"line": end_line, "character": 0},
                                    },
                                    "newText": "\n## Output Format\nReturn concise, verified results matching the requested schema.\n",
                                }
                            ],
                        }
                    ],
                },
            })
        elif not found_hedging:
            citation = build_citation(explicit_guide)
            if citation.get("entryHash"):
                cited_hashes.add(citation["entryHash"])
            diagnostics.append({
                "file": path,
                "range": {
                    "start": {"line": 0, "character": 0},
                    "end": {"line": 0, "character": 0},
                },
                "severity": 3,
                "code": "reviewer/explicit-constraints",
                "source": PLUGIN_ID,
                "message": "Prompt aligns with explicit constraint and output-contract guidelines.",
                "data": {
                    "citation": citation,
                    "evidence": {"level": "guide-only", "experimentIds": []},
                },
            })

    send_progress("reviewer-review", "Guide-cited review completed", 100)

    summary = (
        f"Reviewed {files_reviewed} file(s) for {target_model}: "
        f"{len(diagnostics)} finding(s) citing {len(cited_hashes)} guide entry(ies)."
    )
    ui_cards = [
        {
            "kind": "metric-table",
            "title": "Guide-Cited Review Summary",
            "columns": ["Metric", "Value"],
            "rows": [
                ["Files Reviewed", str(files_reviewed)],
                ["Guide Entries Available", str(len(entries))],
                ["Unique Guides Cited", str(len(cited_hashes))],
                ["Findings", str(len(diagnostics))],
            ],
        },
        {
            "kind": "callout",
            "severity": "warn" if any(d["severity"] <= 2 for d in diagnostics) else "info",
            "title": "Prompt Review Result",
            "body": summary,
        },
    ]

    return {
        "diagnostics": diagnostics,
        "summary": summary,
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
                    "capabilities": {"progress": True, "citations": True},
                    "extensionPoints": ["reviewer"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "reviewer/review":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_review(params)})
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
