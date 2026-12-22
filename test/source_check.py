"""Disposable AI Brain import test. No network unless --public-github is explicit."""

import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

TOOLS = Path(__file__).resolve().parents[1] / "tools" / "sources"
sys.path.insert(0, str(TOOLS))
from sync import api  # noqa: E402


def check(args, root):
    folder = root / "approved"
    folder.mkdir()
    file = folder / "expenses.md"
    file.write_text(
        "Employees must submit receipts for travel expenses within 30 days to receive reimbursement.",
        encoding="utf-8",
    )
    config = json.loads((TOOLS / "example.json").read_text())
    if args.public_github:
        for key, name, title in [
            ("conduct", "CODE_OF_CONDUCT", "Community code of conduct"),
            ("contributing", "CONTRIBUTING", "Contributing to GitHub documentation"),
        ]:
            config["documents"].append(
                dict(
                    id=key,
                    provider="github",
                    repo="github/docs",
                    ref="c65064d4d39e40d1b3401e2b6cf331e7c415acc7",
                    path=f".github/{name}.md",
                    title=title,
                )
            )
    manifest = root / "manifest.json"
    sock = root / "api.sock"
    base = [args.binary.resolve(), "-db", root / "test.db"]

    def cli(*command):
        return subprocess.check_output([*base, *command], text=True).strip()

    tokens = {
        p: cli("add-admin" if p == "admin" else "add", p, p + "@example.test")
        for p in ("admin", "owner", "member", "outside")
    }
    cli("team", "pilot", "owner", "member")
    extra = ["-semantic-socket", args.semantic_socket] if args.semantic_socket else []
    proc = subprocess.Popen([*base, "-socket", sock, *extra, "serve"], stdout=subprocess.DEVNULL)
    try:
        for _ in range(200):
            if sock.is_socket():
                break
            time.sleep(0.02)
        api(sock, tokens["admin"])(
            "PUT",
            "spaces/library",
            dict(name="Library", team="pilot", steward="owner", expected_version=0),
        )

        def run():
            manifest.write_text(json.dumps(config))
            command = [
                sys.executable,
                TOOLS / "sync.py",
                "--manifest",
                manifest,
                "--socket",
                sock,
                "--folder",
                folder,
            ]
            if args.public_github:
                command.append("--allow-public-github")
            return json.loads(subprocess.check_output(command, input=tokens["owner"], text=True))

        def ask(text, who="member"):
            return api(sock, tokens[who])("POST", "research", dict(question=text))["evidence"]

        count = len(config["documents"])
        assert run()["published"] == count
        assert run()["unchanged"] == count
        assert not ask("expenses community documentation", "outside")
        question = (
            "¿Cuántos días tengo para presentar recibos de viaje?"
            if args.semantic_socket
            else "travel expenses"
        )
        first = ask(question)[0]
        assert first["external"] == "expenses" and "30 days" in first["excerpt"]
        if args.public_github:
            query = (
                "¿Cómo denunciar un comportamiento inaceptable en la comunidad?"
                if args.semantic_socket
                else "code of conduct"
            )
            hit = ask(query)[0]
            assert hit["external"] == "conduct" and hit["link"].startswith(
                "https://github.com/github/docs/blob/"
            )
        file.write_text(file.read_text().replace("30 days", "14 days"))
        # Restrict the rest of the test to the local provider.
        saved = [d for d in config["documents"] if d["provider"] == "github"]
        args.public_github = False
        config["documents"] = [config["documents"][0]] + [
            dict(id=d["id"], withdraw=True) for d in saved
        ]
        assert run() == {"published": 1, "withdrawn": len(saved), "unchanged": 0}
        hits = ask(question)
        assert len(hits) == 1 and hits[0]["revision"] == 2 and "14 days" in hits[0]["excerpt"]
        config["documents"] = [dict(id="expenses", withdraw=True)]
        assert run()["withdrawn"] == 1 and not ask(question)
        print(
            json.dumps(
                {
                    "published": count,
                    "unchanged": count,
                    "outside_empty": True,
                    "revision": 2,
                    "withdrawn": count,
                    "spanish_queries": (1 + bool(saved)) if args.semantic_socket else 0,
                }
            )
        )
    finally:
        proc.terminate()
        proc.wait(10)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--semantic-socket", type=Path)
    parser.add_argument("--public-github", action="store_true")
    args = parser.parse_args()
    if not __debug__:
        sys.exit("Run without -O so assertions are active")
    os.umask(0o077)
    with tempfile.TemporaryDirectory() as root:
        check(args, Path(root))
