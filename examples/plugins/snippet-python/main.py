#!/usr/bin/env python3
"""Zero-dependency Python 3 reference snippet plugin for zoorompt (F-30)."""

import json
import re
import sys

PLUGIN_NAME = "Prompt & Skill Reusable Snippets"
PLUGIN_VERSION = "1.0.0"

RE_PLACEHOLDER = re.compile(r"\{\{\s*([A-Za-z0-9_.-]+)\s*\}\}")

SNIPPETS = [
    {
        "id": "no-package-install",
        "title": "Forbid Unapproved Package Installs",
        "prefix": "noinst",
        "description": "Explicit hard constraint forbidding runtime package manager installations.",
        "tags": ["safety", "constraints", "offline"],
        "targetModels": ["claude-sonnet-4-6", "claude-opus-4-6", "gpt-5"],
        "defaults": {"manager": "pip install", "runtime": "standard library"},
        "body": (
            "## Hard Dependency Constraint\n"
            "- NEVER run `{{manager}}` or download third-party packages at runtime.\n"
            "- Use only the built-in {{runtime}} available in the workspace.\n"
        ),
    },
    {
        "id": "strict-json-output",
        "title": "Strict JSON Output Contract",
        "prefix": "jsonout",
        "description": "Enforces a machine-parseable JSON output schema with no surrounding prose.",
        "tags": ["format", "structured-output"],
        "targetModels": ["claude-sonnet-4-6", "gpt-5", "llama3"],
        "defaults": {"schemaName": "EvaluationResult", "requiredFields": "status, summary, evidence"},
        "body": (
            "## Output Format ({{schemaName}})\n"
            "Return ONLY a valid JSON object containing required fields: {{requiredFields}}.\n"
            "Do not include markdown fences or explanatory prose outside the JSON object.\n"
        ),
    },
    {
        "id": "ko-explicit-must",
        "title": "한국어 명확한 필수 제약 블록",
        "prefix": "komust",
        "description": "모호한 표현 대신 검증 가능한 필수 조건(MUST)과 예외 처리 기준을 명시합니다.",
        "tags": ["korean", "clarity", "constraints"],
        "targetModels": ["claude-sonnet-4-6", "claude-opus-4-6"],
        "defaults": {"scope": "출력 결과", "fallback": "부족한 근거를 명시적으로 보고"},
        "body": (
            "## 필수 준수 규칙\n"
            "- {{scope}} 생성 시 반드시 검증된 입력 근거만 사용하세요.\n"
            "- 근거가 불충분하면 추측하지 말고 반드시 {{fallback}}하세요.\n"
        ),
    },
    {
        "id": "evidence-citation-rule",
        "title": "Verbatim Citation Grounding",
        "prefix": "cite",
        "description": "Requires every claim to cite an exact run or source identifier.",
        "tags": ["citations", "verification"],
        "targetModels": ["claude-sonnet-4-6", "claude-opus-4-6", "gpt-5"],
        "defaults": {"sourceType": "guide entry"},
        "body": (
            "## Grounding & Citations\n"
            "Every recommendation MUST quote a verbatim span from an active {{sourceType}}.\n"
            "If no supporting source exists, explicitly mark the item as `uncited`.\n"
        ),
    },
]

SNIPPET_BY_ID = {item["id"]: item for item in SNIPPETS}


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


def handle_list():
    items = []
    for s in SNIPPETS:
        items.append({
            "id": s["id"],
            "title": s["title"],
            "prefix": s["prefix"],
            "description": s["description"],
            "tags": list(s["tags"]),
            "targetModels": list(s["targetModels"]),
            "body": s["body"],
        })
    return {"snippets": items}


def handle_expand(params):
    snippet_id = (params.get("snippetId") or "").strip()
    if snippet_id not in SNIPPET_BY_ID:
        return None, {"code": -32602, "message": f"unknown snippetId: {snippet_id}"}

    snippet = SNIPPET_BY_ID[snippet_id]
    provided = params.get("variables") or {}
    defaults = snippet.get("defaults") or {}

    def replace_var(match):
        key = match.group(1)
        if key in provided and provided[key] is not None:
            return str(provided[key])
        if key in defaults:
            return str(defaults[key])
        return match.group(0)

    expanded = RE_PLACEHOLDER.sub(replace_var, snippet["body"])
    return {"text": expanded}, None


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
                    "capabilities": {"variables": True},
                    "extensionPoints": ["snippet"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "snippet/list":
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_list()})
        elif method == "snippet/expand":
            res, err = handle_expand(params)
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
