#!/usr/bin/env python3
"""Zero-dependency Python 3 fail-closed local redactor plugin for zoorompt (D-12)."""

import json
import re
import sys

PLUGIN_NAME = "Local Deterministic PII Redactor"
PLUGIN_VERSION = "1.0.0"
RULES_VERSION = "1.0.0"

SUPPORTED_MIME_TYPES = {
    "text/plain",
    "text/markdown",
    "text/csv",
    "application/json",
}

RE_EMAIL = re.compile(r"\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b")
RE_PHONE = re.compile(r"(?:\+?\d{1,3}[-.\s]?)?(?:\(?\d{2,3}\)?[-.\s]?)\d{3,4}[-.\s]\d{4}\b")
RE_RRN = re.compile(r"\b\d{6}-[1-4]\d{6}\b")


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


def redact_text(text):
    total = 0
    text, n1 = RE_EMAIL.subn("[REDACTED_EMAIL]", text)
    total += n1
    text, n2 = RE_RRN.subn("[REDACTED_ID]", text)
    total += n2
    text, n3 = RE_PHONE.subn("[REDACTED_PHONE]", text)
    total += n3
    return text, total


def handle_redact(params):
    raw_ct = (params.get("contentType") or "").strip().lower()
    base_ct = raw_ct.split(";", 1)[0].strip()
    if base_ct not in SUPPORTED_MIME_TYPES:
        return None, {
            "code": -32007,
            "message": f"unsupported contentType for redaction (fail-closed, D-12): {raw_ct}",
        }

    text = params.get("text")
    if not isinstance(text, str):
        return None, {
            "code": -32007,
            "message": "missing text payload for redaction",
        }

    redacted, count = redact_text(text)
    return {
        "redactedText": redacted,
        "replacements": count,
        "rulesVersion": RULES_VERSION,
    }, None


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
                    "capabilities": {"failClosed": True},
                    "extensionPoints": ["redactor"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "redactor/redact":
            res, err = handle_redact(params)
            if err is not None:
                write_frame({"jsonrpc": "2.0", "id": req_id, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": req_id, "result": res})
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
