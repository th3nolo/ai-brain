"""Resolve contract IDs to one pinned visible test. No shell or program from graph data."""

import hashlib
import re
from pathlib import Path


def selected(graph, key, tree):
    if not re.fullmatch(r"C[a-f0-9]{12}", key):
        raise ValueError("invalid contract ID")
    test = graph["contracts"][key]
    path, name = test["path"], test["name"]
    if path.endswith(".go"):
        if not re.fullmatch(r"[a-zA-Z0-9_]+_test\.go", path) or not re.fullmatch(
            r"Test[A-Z0-9_][a-zA-Z0-9_]*", name
        ):
            raise ValueError("invalid Go test selector")
    elif not re.fullmatch(
        r"(?:infra-lens/test/[A-Za-z0-9_-]+|scripts/golden-regression/check-org)\.test\.mjs",
        path,
    ):
        raise ValueError("invalid test path")
    if not isinstance(name, str) or not 1 <= len(name) <= 256 or min(name) < " ":
        raise ValueError("invalid test name")
    root = Path(tree).resolve()
    file = root / path
    if (
        file.resolve(strict=True) != file
        or not file.is_file()
        or file.stat().st_size > 2 << 20
    ):
        raise ValueError("unexpected test entry")
    sha = hashlib.sha256(file.read_bytes()).hexdigest()
    calculated = (
        "C" + hashlib.sha256("\0".join([path, sha, name]).encode()).hexdigest()[:12]
    )
    if sha != graph["digests"][path] or sha != test["sha256"] or key != calculated:
        raise ValueError("wrong test revision")
    return test


def test_args(test):
    pattern = re.sub(r"([\\^$.*+?{}\[\]()|/])", r"\\\1", test["name"])
    return [
        "node",
        "--test",
        "--experimental-test-isolation=none",
        "--test-reporter=tap",
        "--test-name-pattern=^" + pattern + "$",
        test["path"],
    ]


def test_verdict(status, tap, name):
    # A successful command that ran no matching test is not evidence.
    title = name.replace("\\", "\\\\").replace("#", r"\#")
    if re.findall(r"^# Subtest: (.*)$", tap, re.M) != [title]:
        return "unavailable"
    values = {
        k: int(n)
        for k, n in re.findall(
            r"^# (tests|pass|fail|skipped|cancelled|todo) (\d+)$", tap, re.M
        )
    }
    if (
        len(values) != 6
        or values["cancelled"]
        or values["skipped"]
        or values["todo"]
        or " EPERM" in tap
    ):
        return "unavailable"
    if status == 0 and values["pass"] == values["tests"] == 1 and not values["fail"]:
        return "pass"
    if status == 1 and values["fail"] and "ERR_ASSERTION" in tap:
        return "failed_assertion"
    if status == 1 and values["fail"]:
        return "error"
    return "unavailable"
