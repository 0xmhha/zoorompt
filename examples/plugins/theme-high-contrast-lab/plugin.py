#!/usr/bin/env python3
"""Zero-dependency Python 3 High Contrast Lab theme plugin for zoorompt (F-50)."""

import json
import sys

THEME_PAYLOAD = {
    "themeId": "high-contrast-lab",
    "name": "High Contrast Lab Theme",
    "description": "WCAG AAA (7:1+) high-contrast laboratory palette with Okabe-Ito colorblind-safe semantic accents · 색각 이상 배려 Okabe-Ito 팔레트 기반 WCAG AAA 초고대비 접근성 테마",
    "author": "zoorompt",
    "version": "1.0.0",
    "appearance": "both",
    "previewSwatches": ["#FFFFFF", "#09090C", "#005AB5", "#007256", "#C43B00"],
    "lightTokens": {
        "--bg-canvas": "#F4F4F6",
        "--bg-rail": "#EAEAEF",
        "--bg-surface": "#FFFFFF",
        "--bg-elevated": "#FFFFFF",
        "--bg-inspector": "#F9F9FB",
        "--bg-subtle": "#ECECF0",
        "--bg-hover": "#E4E4EA",
        "--bg-active": "#D8D8E0",
        "--border-hairline": "rgba(10, 10, 13, 0.30)",
        "--border-strong": "rgba(10, 10, 13, 0.55)",
        "--text-primary": "#0A0A0D",
        "--text-secondary": "#22222A",
        "--text-muted": "#3F3F4A",
        "--action-primary-bg": "#0A0A0D",
        "--action-primary-fg": "#FFFFFF",
        "--brand-mark-fg": "#FFFFFF",
        "--action-primary-hover": "#1F1F28",
        "--accent-focus": "#004A94",
        "--accent-focus-bg": "rgba(0, 74, 148, 0.14)",
        "--state-pass": "#005740",
        "--state-pass-bg": "rgba(0, 87, 64, 0.12)",
        "--state-pass-line": "rgba(0, 87, 64, 0.48)",
        "--state-warn": "#7A3B00",
        "--state-warn-bg": "rgba(122, 59, 0, 0.13)",
        "--state-warn-line": "rgba(122, 59, 0, 0.50)",
        "--state-fail": "#8F2400",
        "--state-fail-bg": "rgba(143, 36, 0, 0.12)",
        "--state-fail-line": "rgba(143, 36, 0, 0.50)",
        "--zone-editor": "#004A94",
        "--zone-playground": "#005740",
        "--zone-timeline": "#005272",
        "--zone-playbook": "#752857",
        "--zone-plugins": "#005560",
        "--zone-publish": "#174682",
        "--zone-tutorials": "#7A3B00",
        "--zone-settings": "#2D3748",
        "--diff-add-bg": "rgba(0, 90, 67, 0.13)",
        "--diff-add-word": "rgba(0, 90, 67, 0.30)",
        "--diff-del-bg": "rgba(158, 42, 0, 0.13)",
        "--diff-del-word": "rgba(158, 42, 0, 0.30)",
        "--diff-mod-bg": "rgba(138, 69, 0, 0.13)",
        "--diff-mod-word": "rgba(138, 69, 0, 0.30)",
        "--radius-panel": "6px",
        "--radius-control": "4px",
    },
    "darkTokens": {
        "--bg-canvas": "#09090C",
        "--bg-rail": "#050507",
        "--bg-surface": "#121218",
        "--bg-elevated": "#1A1A22",
        "--bg-inspector": "#0E0E13",
        "--bg-subtle": "#17171F",
        "--bg-hover": "#22222D",
        "--bg-active": "#2C2C3A",
        "--border-hairline": "rgba(255, 255, 255, 0.24)",
        "--border-strong": "rgba(255, 255, 255, 0.48)",
        "--text-primary": "#F8F8FA",
        "--text-secondary": "#D8D8E2",
        "--text-muted": "#B0B0BF",
        "--action-primary-bg": "#FFFFFF",
        "--action-primary-fg": "#09090C",
        "--brand-mark-fg": "#09090C",
        "--action-primary-hover": "#E8E8F0",
        "--accent-focus": "#56B4E9",
        "--accent-focus-bg": "rgba(86, 180, 233, 0.20)",
        "--state-pass": "#2ED1A2",
        "--state-pass-bg": "rgba(46, 209, 162, 0.16)",
        "--state-pass-line": "rgba(46, 209, 162, 0.52)",
        "--state-warn": "#F5A623",
        "--state-warn-bg": "rgba(245, 166, 35, 0.17)",
        "--state-warn-line": "rgba(245, 166, 35, 0.54)",
        "--state-fail": "#FF8A66",
        "--state-fail-bg": "rgba(255, 138, 102, 0.17)",
        "--state-fail-line": "rgba(255, 138, 102, 0.54)",
        "--zone-editor": "#56B4E9",
        "--zone-playground": "#2ED1A2",
        "--zone-timeline": "#7CC6F2",
        "--zone-playbook": "#E89AC7",
        "--zone-plugins": "#4DD4DC",
        "--zone-publish": "#8AB8FF",
        "--zone-tutorials": "#F5A623",
        "--zone-settings": "#C4CBD6",
        "--diff-add-bg": "rgba(46, 209, 162, 0.15)",
        "--diff-add-word": "rgba(46, 209, 162, 0.34)",
        "--diff-del-bg": "rgba(255, 122, 82, 0.15)",
        "--diff-del-word": "rgba(255, 122, 82, 0.34)",
        "--diff-mod-bg": "rgba(245, 166, 35, 0.15)",
        "--diff-mod-word": "rgba(245, 166, 35, 0.34)",
        "--radius-panel": "6px",
        "--radius-control": "4px",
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
