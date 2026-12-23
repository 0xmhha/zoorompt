#!/usr/bin/env python3
"""Zero-dependency Python 3 reference guidePack plugin for zoorompt (F-16, F-30)."""

import hashlib
import json
import sys

PLUGIN_NAME = "Layered Prompt Engineering Guide Pack"
PLUGIN_VERSION = "1.0.0"
PACK_VERSION = "2026.12.1"

RAW_GUIDE_ENTRIES = [
    {
        "layer": "common",
        "title": "Be explicit and direct about constraints",
        "sourceUrl": "https://docs.zoorompt.dev/guides/common/explicit-constraints",
        "fetchedAt": "2026-12-01T00:00:00Z",
        "quote": "Be explicit and direct about hard constraints rather than hedging.",
        "text": (
            "Be explicit and direct about hard constraints rather than hedging. "
            "State exact MUST and NEVER boundaries, concrete tool allowances, and failure fallback criteria."
        ),
    },
    {
        "layer": "common",
        "title": "Specify deterministic output contracts",
        "sourceUrl": "https://docs.zoorompt.dev/guides/common/output-contracts",
        "fetchedAt": "2026-12-05T00:00:00Z",
        "quote": "Define an explicit output format and verification checklist",
        "text": (
            "Define an explicit output format and verification checklist so both automated graders "
            "and human reviewers can evaluate responses consistently."
        ),
    },
    {
        "layer": "vendor/anthropic",
        "title": "Structure sections with clear headings or XML tags",
        "sourceUrl": "https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering/use-xml-tags",
        "fetchedAt": "2026-12-10T00:00:00Z",
        "quote": "Separate instructions, reference context, and user inputs with clear structural delimiters",
        "text": (
            "Separate instructions, reference context, and user inputs with clear structural delimiters "
            "such as XML tags or consistent Markdown headings to reduce instruction drift."
        ),
    },
    {
        "layer": "vendor/openai",
        "title": "Keep reasoning prompts concise and non-contradictory",
        "sourceUrl": "https://platform.openai.com/docs/guides/prompt-engineering",
        "fetchedAt": "2026-12-12T00:00:00Z",
        "quote": "Avoid redundant or conflicting rules across system and developer instructions",
        "text": (
            "Avoid redundant or conflicting rules across system and developer instructions; "
            "prefer short, verifiable constraints paired with concrete examples."
        ),
    },
    {
        "layer": "model/claude-sonnet-4-6",
        "title": "State tool boundaries and anti-install constraints early",
        "sourceUrl": "https://docs.anthropic.com/en/docs/build-with-claude/prompt-engineering/claude-4-best-practices",
        "fetchedAt": "2026-12-18T00:00:00Z",
        "quote": "Place critical tool and environment constraints near the top of SKILL.md",
        "text": (
            "Place critical tool and environment constraints near the top of SKILL.md so tool-calling "
            "plans obey offline and standard-library boundaries from turn 1."
        ),
    },
]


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


def entry_hash(text):
    return "sha256:" + hashlib.sha256(text.encode("utf-8")).hexdigest()


def handle_export(params):
    since = params.get("since")
    since_str = since.strip() if isinstance(since, str) and since.strip() else None

    exported = []
    for raw in RAW_GUIDE_ENTRIES:
        if since_str is not None and raw["fetchedAt"] < since_str:
            continue
        exported.append({
            "layer": raw["layer"],
            "title": raw["title"],
            "sourceUrl": raw["sourceUrl"],
            "fetchedAt": raw["fetchedAt"],
            "quote": raw["quote"],
            "text": raw["text"],
            "hash": entry_hash(raw["text"]),
        })

    return {
        "packVersion": PACK_VERSION,
        "entries": exported,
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
                    "capabilities": {"layeredGuides": True},
                    "extensionPoints": ["guidePack"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "guidePack/export":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_export(params)})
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
