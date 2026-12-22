"""Build or query a behavioral graph at a trusted, immutable infra-lens commit."""

import argparse
import hashlib
import io
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path
from behavior import prepare, render, search


def git(repo, *args):
    return subprocess.check_output(
        ["git", "-C", repo, "--no-lazy-fetch", "--no-replace-objects", *args]
    )


def changes(repo, revision, paths):
    # A revision defines the scope. Never read later commits or a working tree.
    if not re.fullmatch("[a-f0-9]{40}", revision):
        raise ValueError("provide a full commit ID")
    if (
        git(repo, "rev-parse", "--verify", revision + "^{commit}").decode().strip()
        != revision
    ):
        raise ValueError("not a commit")
    log = git(
        repo,
        "log",
        "--first-parent",
        "--diff-merges=first-parent",
        "--no-notes",
        "--no-ext-diff",
        "--no-textconv",
        "-60",
        "--format=%x00%H%x00%s%x00%b%x00",
        "--name-only",
        revision,
        "--",
    )
    parts = log.decode(errors="replace").split("\0")[1:]
    if len(parts) % 4:
        raise ValueError("malformed history")
    results = []
    for n in range(0, len(parts), 4):
        sha, title, body, paths_text = parts[n : n + 4]
        refs = sorted(
            {
                re.sub("^infra-lens/(?=src/|test/|bin/)", "", p)
                for p in paths_text.splitlines()
                if p in paths
            }
        )
        if not refs:
            continue
        if title.startswith("Merge pull request "):
            title = body.split("\n")[0]
        title = " ".join(title.split())[:196]
        if len(title) < 8:
            continue
        results.append(
            dict(
                kind="change",
                commit=sha,
                distance=n // 4,
                file="history/" + sha,
                line=1,
                end=1,
                owner="prior change",
                text=title,
                links=refs,
            )
        )
    return results


def harvest(tree):
    return json.loads(
        subprocess.check_output(["node", Path(__file__).with_name("harvest.mjs"), tree])
    )


# Match the static parser's scope before reading a blob. No archive filters,
# working-tree files, symlinks or executable hooks participate in the snapshot.
SCOPE = re.compile(
    r"(?:infra-lens/(?:src|bin|test)/[\w-]+(?:\.test)?\.(?:mjs|go|py)"
    r"|scripts/golden-regression/check-org(?:\.test)?\.mjs"
    r"|(?:infra-lens/)?README\.md|docs/[\w-]+\.md)",
    re.ASCII,
)


def snapshot(repo, revision, scope=SCOPE):
    if not re.fullmatch("[a-f0-9]{40}", revision) or (
        git(repo, "rev-parse", "--verify", revision + "^{commit}").decode().strip()
        != revision
    ):
        raise ValueError("provide a full commit ID")
    entries = git(
        repo,
        "ls-tree",
        "-r",
        "-z",
        "-l",
        revision,
        "--",
    )
    objects = {}
    total = 0
    for entry in entries.split(b"\0"):
        if not entry:
            continue
        attrs, raw = entry.split(b"\t", 1)
        name = raw.decode(errors="replace")
        if not scope.fullmatch(name):
            continue
        mode, kind, oid, size = attrs.split()
        if mode not in (b"100644", b"100755") or kind != b"blob" or name in objects:
            raise ValueError("unexpected source entry")
        total += int(size)
        if int(size) > 2 << 20 or total > 32 << 20 or len(objects) >= 512:
            raise ValueError("source budget exceeded")
        objects[name] = (oid, int(size))
    if not objects:
        raise ValueError("no supported sources")
    payload = subprocess.check_output(
        [
            "git",
            "-C",
            repo,
            "--no-lazy-fetch",
            "--no-replace-objects",
            "cat-file",
            "--batch",
        ],
        input=b"".join(oid + b"\n" for oid, _ in objects.values()),
    )
    stream = io.BytesIO(payload)
    files = {}
    for name, (oid, size) in objects.items():
        if stream.readline().split() != [oid, b"blob", str(size).encode()]:
            raise ValueError("inconsistent Git object")
        data = stream.read(size)
        if stream.read(1) != b"\n" or len(data) != size:
            raise ValueError("truncated Git object")
        files[name] = data
    return files


def read_index(path, expected=None):
    with path.open("rb") as src:
        blob = src.read((64 << 20) + 1)
    if len(blob) > 64 << 20:
        raise ValueError("graph exceeds 64 MiB")
    if expected is not None and hashlib.sha256(blob).hexdigest() != expected:
        raise ValueError("index digest mismatch")
    return json.loads(blob)


def extractor_id():
    h = hashlib.sha256()
    for name in (
        "contracts.mjs",
        "harvest.mjs",
        "graph.mjs",
        "behavior.py",
        "knowledge.py",
        "package-lock.json",
    ):
        h.update(Path(__file__).with_name(name).read_bytes())
        h.update(b"\0")
    return h.hexdigest()


def index(repo, revision, reuse=None, expected=None):
    files = snapshot(repo, revision)
    digests = {p: hashlib.sha256(b).hexdigest() for p, b in files.items()}
    extractor = extractor_id()
    nodes = None
    if reuse is not None:
        if not expected:
            raise ValueError("reuse requires the trusted previous index SHA-256")
        old = read_index(reuse, expected)
        # The prior artifact is an operator-pinned input, never a shared cache.
        # Reuse only static facts. A new revision gets its own history.
        if old.get("extractor") == extractor and old.get("digests") == digests:
            nodes = dict(
                contracts=old["contracts"],
                symbols=old["symbols"],
                structure=old["structure"],
                digests=digests,
                facts=[fact for fact in old["facts"] if fact["kind"] != "change"],
            )
    if nodes is None:
        with tempfile.TemporaryDirectory() as d:
            for path, data in files.items():
                target = Path(d) / path
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_bytes(data)
            nodes = harvest(d)
        if nodes["digests"] != digests:
            raise ValueError("parser and Git source scope disagree")
    result = prepare(nodes, revision, changes(repo, revision, digests))
    result["extractor"] = extractor
    return result


def main():
    parser = argparse.ArgumentParser()
    commands = parser.add_subparsers(dest="op", required=True)
    cmd = commands.add_parser("index")
    cmd.add_argument("repo", type=Path)
    cmd.add_argument("revision")
    cmd.add_argument("output", type=Path)
    cmd.add_argument("--reuse", type=Path)
    cmd.add_argument("--sha256", help="trusted SHA-256 of the reuse input")
    cmd = commands.add_parser("search")
    cmd.add_argument("index", type=Path)
    cmd.add_argument("question")
    cmd.add_argument("--json", action="store_true")
    cmd.add_argument("--sha256", help="trusted SHA-256 of this index")
    cmd.add_argument("--revision", help="require this full commit ID")
    cmd.add_argument("--limit", type=int, default=5700)
    cmd = commands.add_parser(
        "check", help="run a visible contract in a temporary isolated snapshot"
    )
    cmd.add_argument("index", type=Path)
    cmd.add_argument("contract")
    cmd.add_argument("--repo", type=Path, required=True)
    cmd.add_argument("--revision", required=True)
    cmd.add_argument("--sha256", required=True)
    cmd.add_argument(
        "--with-edits",
        action="store_true",
        help="overlay tracked production sources only",
    )
    args = parser.parse_args()
    if args.op == "index":
        if (args.reuse is None) != (args.sha256 is None):
            parser.error("specify --reuse and --sha256 together")
        data = index(args.repo, args.revision, args.reuse, args.sha256)
        os.umask(0o077)
        with args.output.open("x", encoding="utf-8") as handle:
            json.dump(data, handle, ensure_ascii=False, separators=(",", ":"))
            handle.write("\n")
    else:
        data = read_index(args.index, args.sha256)
        if "wallcheck" in data:
            spec = data
            data = spec["wallcheck"].get("behavior")
            if not data:
                parser.error("missing evidence, rebuild with wallcheck -behavior map")
            if data["revision"] != spec["project"]["repos"][0]["head"]:
                parser.error("mixed map revisions")
        if not re.fullmatch("[a-f0-9]{40}", data["revision"]):
            parser.error("invalid graph revision")
        if args.revision is not None and data["revision"] != args.revision:
            parser.error("wrong graph revision")
        if args.op == "check":
            from runner import check

            result = check(data, args, snapshot)
            print(json.dumps(result))
            if result["status"] != "pass":
                raise SystemExit(1)
            return
        if not 0 < args.limit <= 5700:
            parser.error("limit must be between 1 and 5700")
        result = search(data, args.question, args.limit)
        if args.json:
            print(
                json.dumps(
                    dict(revision=data["revision"], evidence=result),
                    ensure_ascii=False,
                    indent=2,
                )
            )
        else:
            print(render(result), end="")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, OSError, subprocess.CalledProcessError) as exc:
        raise SystemExit(f"knowledge: {exc}") from None
