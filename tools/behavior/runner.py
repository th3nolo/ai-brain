"""Explicit local replay of a pinned test. Never called by the service or indexer."""

import hashlib
import json
import os
import stat
from pathlib import Path
import re
import subprocess
import tempfile

from contracts import selected, test_args, test_verdict

JS_FILES = re.compile(
    r"\.agents/skills/infra-lens-onboarding/scripts/validate-spec\.mjs|infra-lens/(?:src|bin|examples|test)/[A-Za-z0-9_./-]+|(?:infra-lens/)?(?:README\.md|package\.json)|scripts/golden-regression/check-org(?:\.test)?\.mjs|docs/[A-Za-z0-9_./-]+"
)
JS_EDITS = re.compile(
    r"infra-lens/(?:src|bin)/[A-Za-z0-9_.-]+\.(?:mjs|go|json|py)|scripts/golden-regression/check-org\.mjs"
)
GO_FILES = re.compile(
    r"docs/examples\.js|internal/engineering/cases\.json|(?:internal/engineering/)?[a-zA-Z0-9_]+\.go|[a-zA-Z0-9_]+\.sql|go\.(?:mod|sum)|guidance/[a-z0-9_]+\.(?:json|md)|test/(?:analyst|company)\.json"
)
GO_EDITS = re.compile(
    r"(?:internal/engineering/)?[a-zA-Z0-9_]+(?<!_test)\.go|[a-zA-Z0-9_]+\.sql"
)
MODULE = "github.com/mattn/go-sqlite3"


def materialize(tree, files, repo, edits):
    changed = {}
    size = 0
    for path, data in files.items():
        dest = tree / path
        if (
            dest.resolve() != dest
            or not dest.is_relative_to(tree)
            or ".." in dest.parts
        ):
            raise ValueError("unsafe snapshot path")
        if edits and edits.fullmatch(path):
            src = repo / path
            if src.resolve(strict=True) != src or not src.is_file():
                raise ValueError("invalid production file")
            fd = os.open(src, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
            with os.fdopen(fd, "rb") as f:
                info = os.fstat(fd)
                if info.st_nlink != 1 or not stat.S_ISREG(info.st_mode):
                    raise ValueError("unexpected production file")
                modified = f.read((2 << 20) + 1)
            if data != modified:
                changed[path] = hashlib.sha256(modified).hexdigest()
                data = modified
        size += len(data)
        if len(data) > 2 << 20 or size > 32 << 20:
            raise ValueError("snapshot exceeds budget")
        dest.parent.mkdir(parents=True, exist_ok=True)
        dest.write_bytes(data)
    return changed


def isolated(tree, test, go):
    env = dict(
        PATH="/usr/bin",
        HOME="/tmp",
        TMPDIR="/tmp",
        LANG="C.UTF-8",
        TZ="UTC",
        GIT_CONFIG_NOSYSTEM="1",
    )
    argv = [
        "bwrap",
        "--die-with-parent",
        "--new-session",
        "--unshare-all",
        "--clearenv",
        "--ro-bind",
        "/usr",
        "/usr",
        "--symlink",
        "usr/lib",
        "/lib",
        "--symlink",
        "usr/lib",
        "/lib64",
        "--symlink",
        "usr/bin",
        "/bin",
        "--proc",
        "/proc",
        "--dev",
        "/dev",
        "--tmpfs",
        "/tmp",
        "--ro-bind",
        str(tree),
        "/repo",
        "--chdir",
        "/repo",
    ]
    if go:
        version = re.search(
            r"^require github\.com/mattn/go-sqlite3 (v\d+\.\d+\.\d+)$",
            (tree / "go.mod").read_text(),
            re.M,
        )
        if not version:
            raise ValueError("unsupported Go dependency set")
        root, cache = subprocess.check_output(
            ["go", "env", "GOROOT", "GOMODCACHE"], cwd="/", text=True
        ).splitlines()
        argv += ["--ro-bind", root, "/toolchain", "--tmpfs", "/mods"]
        for part in (MODULE + "@" + version[1], "cache/download/" + MODULE + "/@v"):
            source = Path(cache) / part
            if not source.is_dir() or source.resolve() != source:
                raise ValueError("expected a local Go SQLite module cache")
            argv += ["--ro-bind", str(source), "/mods/" + part]
        env.update(
            PATH="/toolchain/bin:/usr/bin",
            GOROOT="/toolchain",
            GOMODCACHE="/mods",
            GOCACHE="/tmp/build",
            GOPATH="/tmp/go",
            GOENV="off",
            GOTOOLCHAIN="local",
            GOMAXPROCS="2",
            GOPROXY="off",
            GOSUMDB="off",
        )
        args = [
            "go",
            "test",
            "-mod=readonly",
            "-json",
            "-count=1",
            "-tags",
            "netgo,osusergo,sqlite_omit_load_extension",
            "-run",
            "^" + test["name"] + "$",
            ".",
        ]
    else:
        args = test_args(test)
    for k, v in env.items():
        argv += ["--setenv", k, v]
    return argv + args


def go_verdict(status, log, name):
    events = []
    for line in log.splitlines():
        try:
            event = json.loads(line)
        except ValueError:
            return "unavailable"
        if not isinstance(event, dict):
            return "unavailable"
        if event.get("Test") == name and event.get("Action") in {
            "run",
            "pass",
            "skip",
            "fail",
        }:
            events.append(event["Action"])
    if status == 0 and events == ["run", "pass"]:
        return "pass"
    if status == 1 and events == ["run", "fail"]:
        return "failed_test"
    return "unavailable"


def check(graph, args, snapshot):
    repo = Path(args.repo).resolve(strict=True)
    if graph.get("version") != 1 or graph.get("revision") != args.revision:
        raise ValueError("unsupported graph or revision")
    if args.with_edits:
        head = subprocess.check_output(
            ["git", "-C", repo, "rev-parse", "--verify", "HEAD"], text=True
        ).strip()
        if head != args.revision:
            raise ValueError("working tree does not match expected revision")
    go = graph["contracts"][args.contract]["path"].endswith(".go")
    files = snapshot(repo, args.revision, GO_FILES if go else JS_FILES)
    with tempfile.TemporaryDirectory() as work:
        tree = Path(work).resolve()
        changes = materialize(
            tree,
            files,
            repo,
            (GO_EDITS if go else JS_EDITS) if args.with_edits else None,
        )
        test = selected(graph, args.contract, tree)
        argv = isolated(tree, test, go)
        with tempfile.TemporaryFile() as output:
            try:
                status = subprocess.run(
                    argv,
                    stdin=subprocess.DEVNULL,
                    stdout=output,
                    stderr=subprocess.STDOUT,
                    timeout=300 if go else 60,
                ).returncode
                output.seek(0)
                log = output.read((2 << 20) + 1)
                verdict = "unavailable"
                if len(log) <= 2 << 20:
                    transcript = log.decode(errors="replace")
                    verdict = (
                        go_verdict(status, transcript, test["name"])
                        if go
                        else test_verdict(status, transcript, test["name"])
                    )
            except subprocess.TimeoutExpired:
                verdict = "timeout"
        return dict(
            revision=args.revision,
            contract=args.contract,
            sha256=test["sha256"],
            changes=changes,
            status=verdict,
        )
