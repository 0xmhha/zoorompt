#!/usr/bin/env python3
"""Zero-dependency Python 3 Solarized Atelier theme plugin for zoorompt (F-50)."""

import json
import sys

THEME_PAYLOAD = {
    "themeId": "solarized-atelier",
    "name": "Solarized Atelier Theme",
    "description": "Low-glare warm parchment light and marine-teal dark palette tuned for long diff reviews · 장시간 프롬프트 비교·리뷰 시 눈의 피로를 줄이는 웜 파치먼트 및 마린 틸 테마",
    "author": "zoorompt",
    "version": "1.0.0",
    "appearance": "both",
    "previewSwatches": ["#FAF4E4", "#00242E", "#073642", "#268BD2", "#5F7D00"],
    "lightTokens": {
        "--bg-canvas": "oklch(0.962 0.018 90)",
        "--bg-rail": "oklch(0.940 0.022 88)",
        "--bg-surface": "oklch(0.985 0.012 90)",
        "--bg-elevated": "oklch(0.990 0.009 90)",
        "--bg-inspector": "oklch(0.972 0.015 90)",
        "--bg-subtle": "oklch(0.938 0.021 88)",
        "--bg-hover": "oklch(0.928 0.024 88)",
        "--bg-active": "oklch(0.910 0.027 88)",
        "--border-hairline": "rgba(7, 54, 66, 0.11)",
        "--border-strong": "rgba(7, 54, 66, 0.23)",
        "--text-primary": "oklch(0.255 0.042 218)",
        "--text-secondary": "oklch(0.435 0.034 218)",
        "--text-muted": "oklch(0.540 0.026 215)",
        "--action-primary-bg": "#073642",
        "--action-primary-fg": "#FDF6E3",
        "--brand-mark-fg": "#FDF6E3",
        "--action-primary-hover": "#0B4958",
        "--accent-focus": "oklch(0.53 0.13 235)",
        "--accent-focus-bg": "rgba(38, 139, 210, 0.12)",
        "--state-pass": "oklch(0.49 0.12 135)",
        "--state-pass-bg": "rgba(78, 128, 12, 0.10)",
        "--state-pass-line": "rgba(78, 128, 12, 0.28)",
        "--state-warn": "oklch(0.55 0.13 72)",
        "--state-warn-bg": "rgba(181, 137, 0, 0.12)",
        "--state-warn-line": "rgba(181, 137, 0, 0.30)",
        "--state-fail": "oklch(0.50 0.16 27)",
        "--state-fail-bg": "rgba(203, 55, 47, 0.10)",
        "--state-fail-line": "rgba(203, 55, 47, 0.28)",
        "--zone-editor": "#1E6FA8",
        "--zone-playground": "#1D7870",
        "--zone-timeline": "#595AB7",
        "--zone-playbook": "#A8386B",
        "--zone-plugins": "#4E7A0A",
        "--zone-publish": "#236B8E",
        "--zone-tutorials": "#A85814",
        "--zone-settings": "#475F68",
        "--diff-add-bg": "rgba(78, 128, 12, 0.10)",
        "--diff-add-word": "rgba(78, 128, 12, 0.23)",
        "--diff-del-bg": "rgba(203, 55, 47, 0.10)",
        "--diff-del-word": "rgba(203, 55, 47, 0.23)",
        "--diff-mod-bg": "rgba(181, 137, 0, 0.11)",
        "--diff-mod-word": "rgba(181, 137, 0, 0.25)",
        "--radius-panel": "8px",
        "--radius-control": "6px",
    },
    "darkTokens": {
        "--bg-canvas": "oklch(0.155 0.022 215)",
        "--bg-rail": "oklch(0.135 0.020 215)",
        "--bg-surface": "oklch(0.192 0.024 215)",
        "--bg-elevated": "oklch(0.228 0.026 215)",
        "--bg-inspector": "oklch(0.174 0.023 215)",
        "--bg-subtle": "oklch(0.210 0.025 215)",
        "--bg-hover": "oklch(0.252 0.027 215)",
        "--bg-active": "oklch(0.282 0.028 215)",
        "--border-hairline": "rgba(238, 232, 213, 0.10)",
        "--border-strong": "rgba(238, 232, 213, 0.21)",
        "--text-primary": "oklch(0.915 0.016 90)",
        "--text-secondary": "oklch(0.735 0.018 195)",
        "--text-muted": "oklch(0.600 0.020 205)",
        "--action-primary-bg": "#EEE8D5",
        "--action-primary-fg": "#011E26",
        "--brand-mark-fg": "#011E26",
        "--action-primary-hover": "#FDF6E3",
        "--accent-focus": "oklch(0.72 0.12 232)",
        "--accent-focus-bg": "rgba(75, 163, 227, 0.15)",
        "--state-pass": "oklch(0.74 0.13 132)",
        "--state-pass-bg": "rgba(143, 189, 42, 0.13)",
        "--state-pass-line": "rgba(143, 189, 42, 0.30)",
        "--state-warn": "oklch(0.77 0.13 80)",
        "--state-warn-bg": "rgba(224, 174, 42, 0.14)",
        "--state-warn-line": "rgba(224, 174, 42, 0.32)",
        "--state-fail": "oklch(0.68 0.16 26)",
        "--state-fail-bg": "rgba(235, 102, 92, 0.13)",
        "--state-fail-line": "rgba(235, 102, 92, 0.30)",
        "--zone-editor": "#5BAEE6",
        "--zone-playground": "#45BFAA",
        "--zone-timeline": "#9495E6",
        "--zone-playbook": "#E07AA8",
        "--zone-plugins": "#98C93C",
        "--zone-publish": "#63B8D4",
        "--zone-tutorials": "#E29B4B",
        "--zone-settings": "#8CA7AD",
        "--diff-add-bg": "rgba(143, 189, 42, 0.11)",
        "--diff-add-word": "rgba(143, 189, 42, 0.26)",
        "--diff-del-bg": "rgba(235, 102, 92, 0.11)",
        "--diff-del-word": "rgba(235, 102, 92, 0.27)",
        "--diff-mod-bg": "rgba(224, 174, 42, 0.11)",
        "--diff-mod-word": "rgba(224, 174, 42, 0.26)",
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
