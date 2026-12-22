"""Import allowlisted public GitHub and approved local documents as a space steward."""

import argparse
import base64
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import socket
import stat
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

MAX = 65536
IDENT = re.compile(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}")


def require(condition, message):
    if not condition:
        raise SyncError(message)


class SyncError(Exception):
    pass


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def public_github(doc):
    # Deliberately no bearer token, alternate host, proxy, redirect or download_url.
    repo, ref, path = (doc[k] for k in ("repo", "ref", "path"))
    require(
        re.fullmatch(r"[A-Za-z0-9-]+/[A-Za-z0-9_][A-Za-z0-9_.-]*", repo),
        "invalid public repository",
    )
    require(all(IDENT.fullmatch(p) for p in ref.split("/")), "invalid ref")
    require(
        all(p == ".github" or IDENT.fullmatch(p) for p in path.split("/")),
        "invalid repository path",
    )
    url = f"https://api.github.com/repos/{repo}/contents/{path}?" + urllib.parse.urlencode(
        {"ref": ref}
    )
    client = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
    request = urllib.request.Request(
        url, headers={"Accept": "application/vnd.github+json", "User-Agent": "ai-brain-sync"}
    )
    with client.open(request, timeout=15) as response:
        data = response.read(2 * MAX + 1)
    require(len(data) <= 2 * MAX, "oversize response")
    obj = json.loads(data)
    require(
        obj["type"] == "file" and obj["encoding"] == "base64" and obj["path"] == path,
        "expected a repository file",
    )
    raw = base64.b64decode("".join(obj["content"].split()), validate=True)
    require(len(raw) == obj["size"], "incomplete repository file")
    return raw, f"https://github.com/{repo}/blob/{ref}/{path}"


def local_file(doc, folder):
    name = doc["path"]
    require(
        folder and folder.is_absolute() and IDENT.fullmatch(name),
        "expected an approved absolute folder and a direct file name",
    )
    root = os.open(folder, os.O_DIRECTORY | os.O_NOFOLLOW | os.O_RDONLY)
    try:
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=root)
        with os.fdopen(fd, "rb") as src:
            info = os.fstat(src.fileno())
            require(
                stat.S_ISREG(info.st_mode) and info.st_nlink == 1,
                "expected a regular file without hard links",
            )
            data = src.read(MAX + 1)
    finally:
        os.close(root)
    return data, doc.get("link", "")


def read_document(doc, folder):
    fields = {"provider", "path", "title", "id", "kind"}
    require(doc["path"].lower().endswith((".md", ".txt")), "expected .md or .txt")
    if doc["provider"] == "github":
        require(doc.keys() <= fields | {"ref", "repo"}, "unexpected GitHub field")
        data, link = public_github(doc)
    else:
        require(
            doc["provider"] == "folder" and doc.keys() <= fields | {"link"},
            "unknown source or field",
        )
        data, link = local_file(doc, folder)
    require(len(data) <= MAX, "oversize document")
    text = data.decode("utf-8")
    require(text.strip() and "\x00" not in text, "expected nonempty text")
    return {"kind": doc.get("kind", "document"), "title": doc["title"], "link": link, "body": text}


class Local(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(20)
        self.sock.connect(self.host)


def api(sock, token):
    require(re.fullmatch("[a-f0-9]{64}", token), "supply the steward token on stdin")
    require(
        sock.is_absolute() and sock.is_socket() and not sock.is_symlink(),
        "expected absolute Unix socket",
    )
    parent = sock.parent.lstat()
    require(
        stat.S_ISDIR(parent.st_mode)
        and not parent.st_mode & 0o022
        and parent.st_uid == sock.stat().st_uid,
        "unsafe socket directory",
    )

    def call(method, path, body=None):
        client = Local(str(sock), port=80)
        try:
            payload = json.dumps(body, ensure_ascii=False).encode() if body is not None else None
            client.request(
                method,
                "/v1/brain/" + path,
                payload,
                {
                    "Host": "localhost",
                    "Content-Type": "application/json",
                    "Authorization": "Bearer " + token,
                },
            )
            res = client.getresponse()
            require(res.status == 200, f"AI Brain HTTP {res.status}")
            return json.loads(res.read(256 * 1024))
        finally:
            client.close()

    return call


def sync(config, folder, call, *, allow_public_github=False):
    require(
        config.keys() == {"space", "team", "origin", "ttl_hours", "documents"},
        "invalid manifest fields",
    )
    space, team, origin, ttl, docs = (
        config[k] for k in ("space", "team", "origin", "ttl_hours", "documents")
    )
    require(
        all(IDENT.fullmatch(s) for s in (space, team, origin)) and origin.startswith("sync-"),
        "invalid space, team or origin",
    )
    require(type(ttl) is int and 1 <= ttl <= 168, "expected 1 to 168 hours")
    require(isinstance(docs, list) and 1 <= len(docs) <= 100, "expected 1 to 100 documents")
    require(
        allow_public_github or all(doc.get("provider") != "github" for doc in docs),
        "network access disabled",
    )
    keys = {doc["id"] for doc in docs}
    require(
        len(keys) == len(docs) and all(IDENT.fullmatch(k) for k in keys),
        "duplicate or invalid document id",
    )
    prefix = f"spaces/{space}/"
    inventory = call("GET", prefix + "imports/" + origin)
    require(inventory["team"] == team, "audience mismatch")
    current = inventory["items"]
    require(len(keys | current.keys()) <= 100, "origin capacity exceeded")
    require(
        all(k in keys or item["withdrawn"] for k, item in current.items()),
        "unlisted active source, add an explicit withdrawal",
    )
    counts = {"published": 0, "withdrawn": 0, "unchanged": 0}
    # Explicit withdrawals go first, even if another source is unavailable.
    for doc in sorted(docs, key=lambda d: "withdraw" not in d):
        key = doc["id"]
        old = current.get(key, {})
        if "withdraw" in doc:
            require(
                doc.keys() == {"id", "withdraw"} and doc["withdraw"] is True and old,
                "invalid withdrawal",
            )
            if old["withdrawn"]:
                counts["unchanged"] += 1
                continue
            event = {"withdraw": True}
            action = "withdrawn"
        else:
            event = read_document(doc, folder)
            digest = hashlib.sha256(
                "\0".join(event[k] for k in ("kind", "title", "link", "body")).encode()
            ).hexdigest()
            now = int(time.time())
            remaining = old.get("expires_at", 0) - now
            if old.get("content_hash") == digest and ttl * 900 < remaining <= ttl * 3600:
                counts["unchanged"] += 1
                continue
            event["expires_at"] = now + ttl * 3600
            action = "published"
        event["revision"] = old.get("revision", 0) + 1
        call("PUT", prefix + f"sources/{origin}/{key}", event)
        counts[action] += 1
    return counts


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", required=True, type=Path)
    parser.add_argument("--socket", required=True, type=Path)
    parser.add_argument("--folder", type=Path)
    parser.add_argument(
        "--allow-public-github",
        action="store_true",
        help="Permit public GitHub requests for this run only",
    )
    args = parser.parse_args()
    try:
        config = json.loads(args.manifest.read_text(encoding="utf-8"))
        print(
            json.dumps(
                sync(
                    config,
                    args.folder,
                    api(args.socket, sys.stdin.readline(128).strip()),
                    allow_public_github=args.allow_public_github,
                )
            )
        )
    except SyncError as exc:
        sys.exit(f"Sync incomplete ({exc})")
    except urllib.error.HTTPError as exc:
        sys.exit(f"GitHub HTTP {exc.code}, sync incomplete")
    except Exception as exc:
        # No response bodies, credentials, private paths or source text in logs.
        sys.exit(
            f"Sync incomplete ({type(exc).__name__}). Check manifest, access and source availability."
        )


if __name__ == "__main__":
    main()
