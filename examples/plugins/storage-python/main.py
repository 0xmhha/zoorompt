#!/usr/bin/env python3
"""Zero-dependency Python 3 reference storage plugin for age-encrypted backups (F-30, D-10b, D-10e)."""

import datetime
import hashlib
import json
import os
import shutil
import sys

PLUGIN_NAME = "Local Encrypted Archive Storage Backend"
PLUGIN_VERSION = "1.0.0"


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


def store_root():
    base = os.environ.get("ZOOROMPT_DATA_DIR") or os.getcwd()
    root = os.path.join(base, "snapshots")
    os.makedirs(root, exist_ok=True)
    return root


def index_path():
    return os.path.join(store_root(), "index.json")


def load_index():
    p = index_path()
    if not os.path.exists(p):
        return []
    with open(p, "r", encoding="utf-8") as fh:
        return json.load(fh)


def save_index(items):
    p = index_path()
    tmp = p + ".tmp"
    with open(tmp, "w", encoding="utf-8") as fh:
        json.dump(items, fh, indent=2)
    os.replace(tmp, p)


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        while True:
            buf = fh.read(65536)
            if not buf:
                break
            h.update(buf)
    return h.hexdigest()


def handle_push(params):
    archive_path = params.get("archivePath") or ""
    manifest_hash = params.get("manifestHash") or ""
    if not archive_path or not os.path.isfile(archive_path):
        return None, {"code": -32602, "message": "archivePath does not exist"}

    # Verify age-encrypted archive header (D-10b: ciphertext only).
    with open(archive_path, "rb") as fh:
        prefix = fh.read(22)
    if not prefix.startswith(b"age-encryption.org/v1"):
        return None, {"code": -32001, "message": "storage plugin accepts age-encrypted archives only (D-10b)"}

    digest = sha256_file(archive_path)
    remote_ref = f"snap-{digest[:16]}.tar.zst.age"
    dst = os.path.join(store_root(), remote_ref)
    shutil.copyfile(archive_path, dst)
    size_bytes = os.path.getsize(dst)

    items = load_index()
    items.append({
        "remoteRef": remote_ref,
        "createdAt": datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z"),
        "manifestHash": manifest_hash,
        "archiveSha256": digest,
        "sizeBytes": size_bytes,
    })
    save_index(items)

    return {
        "remoteRef": remote_ref,
        "bytesTransferred": size_bytes,
    }, None


def handle_pull(params):
    remote_ref = os.path.basename(params.get("remoteRef") or "")
    dest_path = params.get("destPath") or ""
    if not remote_ref or not dest_path:
        return None, {"code": -32602, "message": "remoteRef and destPath are required"}

    src = os.path.join(store_root(), remote_ref)
    if not os.path.isfile(src):
        return None, {"code": -32602, "message": f"snapshot not found: {remote_ref}"}

    os.makedirs(os.path.dirname(os.path.abspath(dest_path)), exist_ok=True)
    shutil.copyfile(src, dest_path)

    manifest_hash = ""
    verified = False
    got_sha = sha256_file(dest_path)
    for item in load_index():
        if item.get("remoteRef") == remote_ref:
            manifest_hash = item.get("manifestHash", "")
            verified = item.get("archiveSha256") == got_sha
            break

    return {
        "manifestHash": manifest_hash,
        "bytesVerified": verified,
    }, None


def handle_list():
    snapshots = []
    for item in load_index():
        snapshots.append({
            "remoteRef": item["remoteRef"],
            "createdAt": item["createdAt"],
            "manifestHash": item["manifestHash"],
            "sizeBytes": item["sizeBytes"],
        })
    return {"snapshots": snapshots}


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
                    "capabilities": {"ciphertextOnly": True},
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
            write_frame({"jsonrpc": "2.0", "id": req_id, "result": handle_list()})
        elif method == "event/backup.scheduled":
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
