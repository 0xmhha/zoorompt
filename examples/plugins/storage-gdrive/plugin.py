#!/usr/bin/env python3
"""Zero-dependency Python 3 host-brokered Google Drive encrypted storage plugin (F-52, D-23, D-10b, N-08)."""

import json
import os
import sys

PLUGIN_NAME = "Google Drive Encrypted Storage"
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


def normalize_rpc_error(raw_err):
    if isinstance(raw_err, dict):
        out = {
            "code": int(raw_err.get("code", -32603)),
            "message": str(raw_err.get("message", "host drive broker error")),
        }
        if "data" in raw_err and raw_err["data"] is not None:
            out["data"] = raw_err["data"]
        return out
    return {"code": -32603, "message": str(raw_err)}


def call_host_drive_broker(broker_params):
    global _rpc_seq
    _rpc_seq += 1
    req_id = f"gdrive-broker-{_rpc_seq}"
    write_frame({
        "jsonrpc": "2.0",
        "id": req_id,
        "method": "host/storageDriveRequest",
        "params": broker_params,
    })

    while True:
        resp = read_frame()
        if resp is None:
            return None, {"code": -32603, "message": "EOF waiting for host/storageDriveRequest"}
        if "method" in resp and "id" not in resp:
            # Ignore interleaved host notifications while awaiting reverse-RPC reply.
            continue
        if resp.get("id") != req_id:
            continue
        if "error" in resp and resp["error"] is not None:
            return None, normalize_rpc_error(resp["error"])
        result = resp.get("result")
        if not isinstance(result, dict):
            result = {}
        return result, None


def handle_push(params):
    archive_path = params.get("archivePath") or ""
    manifest_hash = params.get("manifestHash") or ""
    if not isinstance(archive_path, str) or not archive_path.strip():
        return None, {"code": -32602, "message": "archivePath is required"}

    resp, err = call_host_drive_broker({
        "operation": "upload",
        "archivePath": archive_path,
        "manifestHash": str(manifest_hash),
        "fileName": os.path.basename(archive_path),
    })
    if err is not None:
        return None, err

    return {
        "remoteRef": str(resp.get("remoteRef", "")),
        "bytesTransferred": int(resp.get("bytesTransferred", 0)),
    }, None


def handle_pull(params):
    remote_ref = params.get("remoteRef") or ""
    dest_path = params.get("destPath") or ""
    if not isinstance(remote_ref, str) or not remote_ref.strip() or not isinstance(dest_path, str) or not dest_path.strip():
        return None, {"code": -32602, "message": "remoteRef and destPath are required"}

    resp, err = call_host_drive_broker({
        "operation": "download",
        "remoteRef": remote_ref,
        "destPath": dest_path,
    })
    if err is not None:
        return None, err

    return {
        "manifestHash": str(resp.get("manifestHash", "")),
        "bytesVerified": bool(resp.get("bytesVerified", False)),
    }, None


def handle_list():
    resp, err = call_host_drive_broker({
        "operation": "list",
    })
    if err is not None:
        return None, err

    snapshots = resp.get("snapshots", [])
    if not isinstance(snapshots, list):
        snapshots = []
    return {"snapshots": snapshots}, None


def main():
    shutting_down = False
    while True:
        msg = read_frame()
        if msg is None:
            break
        method = msg.get("method")
        req_id = msg.get("id")
        params = msg.get("params")
        if not isinstance(params, dict):
            params = {}

        if method == "initialize":
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "result": {
                    "name": PLUGIN_NAME,
                    "version": PLUGIN_VERSION,
                    "capabilities": {"brokeredDrive": True, "scope": "drive.file"},
                    "extensionPoints": ["storage"],
                },
            })
        elif method == "initialized":
            continue
        elif method == "storage/push":
            res, err = handle_push(params)
            if err is not None:
                write_frame({"jsonrpc": "2.0", "id": req_id, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": req_id, "result": res})
        elif method == "storage/pull":
            res, err = handle_pull(params)
            if err is not None:
                write_frame({"jsonrpc": "2.0", "id": req_id, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": req_id, "result": res})
        elif method == "storage/list":
            res, err = handle_list()
            if err is not None:
                write_frame({"jsonrpc": "2.0", "id": req_id, "error": err})
            else:
                write_frame({"jsonrpc": "2.0", "id": req_id, "result": res})
        elif method == "shutdown":
            shutting_down = True
            if req_id is not None:
                write_frame({"jsonrpc": "2.0", "id": req_id, "result": None})
        elif method == "exit":
            sys.exit(0 if shutting_down else 0)
        elif req_id is not None:
            write_frame({
                "jsonrpc": "2.0",
                "id": req_id,
                "error": {"code": -32601, "message": f"Method not found: {method}"},
            })


if __name__ == "__main__":
    main()
