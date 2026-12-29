#!/usr/bin/env python3
"""Zero-dependency Python 3 Nordic Slate theme plugin for zoorompt (F-50)."""

import json
import sys

THEME_PAYLOAD = {
    "themeId": "nordic-slate",
    "name": "Nordic Slate Theme",
    "description": "Cool Scandinavian fjord-slate workbench with glacier-blue focus and calm Nordic semantic accents · 차분한 북유럽 피오르드 슬레이트 및 빙하 블루 포커스 테마",
    "author": "zoorompt",
    "version": "1.0.0",
    "appearance": "both",
    "previewSwatches": ["#F3F6F9", "#182028", "#2B6CB0", "#1E7A56", "#C05621"],
    "lightTokens": {
        "--bg-canvas": "oklch(0.968 0.008 240)",
        "--bg-rail": "oklch(0.948 0.010 240)",
        "--bg-surface": "#FFFFFF",
        "--bg-elevated": "#FFFFFF",
        "--bg-inspector": "oklch(0.980 0.006 240)",
        "--bg-subtle": "oklch(0.944 0.010 240)",
        "--bg-hover": "oklch(0.936 0.012 240)",
        "--bg-active": "oklch(0.918 0.015 240)",
        "--border-hairline": "rgba(15, 28, 46, 0.09)",
        "--border-strong": "rgba(15, 28, 46, 0.20)",
        "--text-primary": "oklch(0.195 0.018 245)",
        "--text-secondary": "oklch(0.430 0.020 245)",
        "--text-muted": "oklch(0.545 0.018 245)",
        "--action-primary-bg": "#121C28",
        "--action-primary-fg": "#F8FAFC",
        "--brand-mark-fg": "#FFFFFF",
        "--action-primary-hover": "#1E2D3F",
        "--accent-focus": "oklch(0.54 0.14 245)",
        "--accent-focus-bg": "rgba(35, 112, 189, 0.10)",
        "--state-pass": "oklch(0.48 0.11 160)",
        "--state-pass-bg": "rgba(26, 122, 86, 0.09)",
        "--state-pass-line": "rgba(26, 122, 86, 0.25)",
        "--state-warn": "oklch(0.55 0.13 65)",
        "--state-warn-bg": "rgba(180, 96, 24, 0.10)",
        "--state-warn-line": "rgba(180, 96, 24, 0.28)",
        "--state-fail": "oklch(0.49 0.15 22)",
        "--state-fail-bg": "rgba(179, 48, 52, 0.09)",
        "--state-fail-line": "rgba(179, 48, 52, 0.26)",
        "--zone-editor": "#2368A2",
        "--zone-playground": "#1E7A56",
        "--zone-timeline": "#3B5B8C",
        "--zone-playbook": "#5A5494",
        "--zone-plugins": "#1F737A",
        "--zone-publish": "#2A6484",
        "--zone-tutorials": "#9C5A1A",
        "--zone-settings": "#4A5B6D",
        "--diff-add-bg": "rgba(26, 122, 86, 0.08)",
        "--diff-add-word": "rgba(26, 122, 86, 0.21)",
        "--diff-del-bg": "rgba(179, 48, 52, 0.08)",
        "--diff-del-word": "rgba(179, 48, 52, 0.21)",
        "--diff-mod-bg": "rgba(180, 96, 24, 0.08)",
        "--diff-mod-word": "rgba(180, 96, 24, 0.22)",
        "--radius-panel": "8px",
        "--radius-control": "6px",
    },
    "darkTokens": {
        "--bg-canvas": "oklch(0.145 0.014 245)",
        "--bg-rail": "oklch(0.125 0.013 245)",
        "--bg-surface": "oklch(0.185 0.016 245)",
        "--bg-elevated": "oklch(0.222 0.018 245)",
        "--bg-inspector": "oklch(0.165 0.015 245)",
        "--bg-subtle": "oklch(0.202 0.016 245)",
        "--bg-hover": "oklch(0.248 0.018 245)",
        "--bg-active": "oklch(0.278 0.020 245)",
        "--border-hairline": "rgba(216, 230, 245, 0.09)",
        "--border-strong": "rgba(216, 230, 245, 0.19)",
        "--text-primary": "oklch(0.935 0.008 240)",
        "--text-secondary": "oklch(0.720 0.014 240)",
        "--text-muted": "oklch(0.585 0.014 240)",
        "--action-primary-bg": "#E8EFF7",
        "--action-primary-fg": "#0B121B",
        "--brand-mark-fg": "#0B121B",
        "--action-primary-hover": "#F5F9FC",
        "--accent-focus": "oklch(0.73 0.13 240)",
        "--accent-focus-bg": "rgba(104, 175, 240, 0.14)",
        "--state-pass": "oklch(0.73 0.12 158)",
        "--state-pass-bg": "rgba(82, 198, 148, 0.12)",
        "--state-pass-line": "rgba(82, 198, 148, 0.29)",
        "--state-warn": "oklch(0.77 0.12 72)",
        "--state-warn-bg": "rgba(230, 172, 86, 0.13)",
        "--state-warn-line": "rgba(230, 172, 86, 0.31)",
        "--state-fail": "oklch(0.69 0.15 22)",
        "--state-fail-bg": "rgba(238, 112, 112, 0.12)",
        "--state-fail-line": "rgba(238, 112, 112, 0.29)",
        "--zone-editor": "#6EB4F0",
        "--zone-playground": "#58C797",
        "--zone-timeline": "#82A4D9",
        "--zone-playbook": "#A39CE6",
        "--zone-plugins": "#5EC4CA",
        "--zone-publish": "#72B8D8",
        "--zone-tutorials": "#E5A95C",
        "--zone-settings": "#8FA3B8",
        "--diff-add-bg": "rgba(82, 198, 148, 0.10)",
        "--diff-add-word": "rgba(82, 198, 148, 0.25)",
        "--diff-del-bg": "rgba(238, 112, 112, 0.10)",
        "--diff-del-word": "rgba(238, 112, 112, 0.26)",
        "--diff-mod-bg": "rgba(230, 172, 86, 0.10)",
        "--diff-mod-word": "rgba(230, 172, 86, 0.25)",
        "--radius-panel": "8px",
        "--radius-control": "6px",
    },
}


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
            key, val = decoded.split(":", 1)
            headers[key.strip().lower()] = val.strip()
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


def main():
    shutting_down = False
    while True:
        msg = read_frame()
        if msg is None:
            break
        method = msg.get("method")
        req_id = msg.get("id")

        if method == "initialize":
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "result": {
                    "name": THEME_PAYLOAD["name"],
                    "version": THEME_PAYLOAD["version"],
                    "capabilities": {"appearance": THEME_PAYLOAD["appearance"]},
                    "extensionPoints": ["theme"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "theme/getTokens":
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "result": THEME_PAYLOAD,
            })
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
