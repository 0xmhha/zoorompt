#!/usr/bin/env python3
"""Zero-dependency Python 3 post-run grader plugin for zoorompt (F-30, D-10a)."""

import base64
import json
import sys

PLUGIN_NAME = "Cleaned-Trace Constraint Grader"
PLUGIN_VERSION = "1.0.0"

_rpc_seq = 0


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


def call_host_read_blob(blob_hash):
    global _rpc_seq
    chunks = []
    offset = 0
    while True:
        _rpc_seq += 1
        req_id = f"grader-blob-{_rpc_seq}"
        write_frame({
            "jsonrpc": "2.0",
            "id": req_id,
            "method": "host/readBlob",
            "params": {"hash": blob_hash, "offset": offset, "limit": 262144},
        })
        resp = read_frame()
        if resp is None:
            return None, {"code": -32603, "message": "EOF waiting for host/readBlob"}
        if "error" in resp and resp["error"] is not None:
            return None, resp["error"]
        res = resp.get("result") or {}
        raw = base64.b64decode(res.get("dataBase64", ""))
        chunks.append(raw)
        offset += len(raw)
        if res.get("eof", True) or len(raw) == 0:
            break
    return b"".join(chunks), None


def handle_grade(params):
    artifacts = params.get("artifacts") or {}
    cfg = params.get("graderConfig") or {}
    cleaned_hash = artifacts.get("cleanedTraceBlob") or ""
    forbidden = cfg.get("forbiddenSubstring", "pip install")
    required = cfg.get("requiredSubstring", "")

    write_frame({
        "jsonrpc": "2.0",
        "method": "$/progress",
        "params": {"token": "grader-grade", "message": "Reading cleaned trace blob", "percentage": 50},
    })

    if not cleaned_hash:
        return {
            "result": "error",
            "reason": "missing cleanedTraceBlob",
            "metrics": {},
            "judgeModel": None,
            "judgeEffort": None,
        }

    data, err = call_host_read_blob(cleaned_hash)
    if err is not None:
        return {
            "result": "error",
            "reason": f"host/readBlob error {err.get('code')}: {err.get('message')}",
            "metrics": {"errorCode": err.get("code")},
            "judgeModel": None,
            "judgeEffort": None,
        }

    text = data.decode("utf-8", errors="replace")
    forbidden_hit = bool(forbidden) and (forbidden in text)
    required_ok = (not required) or (required in text)

    passed = (not forbidden_hit) and required_ok
    reason = "cleaned trace satisfied all constraints"
    if forbidden_hit:
        reason = f"forbidden substring detected in cleaned trace: {forbidden}"
    elif not required_ok:
        reason = f"required substring missing from cleaned trace: {required}"

    return {
        "result": "pass" if passed else "fail",
        "reason": reason,
        "metrics": {
            "traceBytes": len(data),
            "forbiddenHit": forbidden_hit,
            "requiredSatisfied": required_ok,
        },
        "judgeModel": None,
        "judgeEffort": None,
        "uiCards": [
            {
                "kind": "callout",
                "severity": "success" if passed else "error",
                "title": "Cleaned-Trace Grader",
                "body": reason,
            }
        ],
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
                    "extensionPoints": ["grader"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "grader/grade":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_grade(params)})
        elif method == "event/run.completed":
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
