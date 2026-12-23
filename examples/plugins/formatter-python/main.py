#!/usr/bin/env python3
"""Zero-dependency Python 3 candidate-only formatter plugin for zoorompt (F-33)."""

import json
import re
import sys

PLUGIN_NAME = "Markdown & Frontmatter Candidate Formatter"
PLUGIN_VERSION = "1.0.0"

RE_FRONTMATTER_KV = re.compile(r"^([A-Za-z0-9_-]+):(\S.*)$")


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


def format_markdown(text):
    raw_lines = text.splitlines()
    out_lines = []
    in_frontmatter = False
    frontmatter_closed = False
    blank_run = 0

    for idx, line in enumerate(raw_lines):
        stripped = line.rstrip(" \t")
        if idx == 0 and stripped == "---":
            in_frontmatter = True
            out_lines.append("---")
            blank_run = 0
            continue
        if in_frontmatter and not frontmatter_closed:
            if stripped == "---":
                frontmatter_closed = True
                in_frontmatter = False
                out_lines.append("---")
                blank_run = 0
                continue
            m = RE_FRONTMATTER_KV.match(stripped)
            if m:
                stripped = f"{m.group(1)}: {m.group(2)}"
            out_lines.append(stripped)
            continue

        if stripped == "":
            blank_run += 1
            if blank_run <= 1:
                out_lines.append("")
        else:
            blank_run = 0
            out_lines.append(stripped)

    formatted = "\n".join(out_lines)
    if formatted and not formatted.endswith("\n"):
        formatted += "\n"
    return formatted


def handle_format(params):
    files = params.get("files") or []
    edits = []
    changed_files = 0

    for pf in files:
        path = pf.get("path", "SKILL.md")
        orig = pf.get("text", "")
        formatted = format_markdown(orig)
        if formatted != orig:
            changed_files += 1
            lines = orig.splitlines()
            end_line = len(lines)
            end_char = len(lines[-1]) if lines else 0
            edits.append({
                "file": path,
                "range": {
                    "start": {"line": 0, "character": 0},
                    "end": {"line": end_line, "character": end_char},
                },
                "newText": formatted,
            })

    summary = (
        f"Normalized frontmatter and whitespace across {changed_files} file(s)"
        if changed_files > 0
        else "No formatting changes needed"
    )
    return {"edits": edits, "summary": summary}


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
                    "capabilities": {"candidateOnly": True},
                    "extensionPoints": ["formatter"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "formatter/format":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_format(params)})
        elif method == "event/prompt.saved":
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
