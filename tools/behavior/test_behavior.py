"""Offline connector and retrieval tests. No historical code executes."""

import hashlib
import json
from unittest.mock import patch
from pathlib import Path
import tempfile
import subprocess
import unittest
from behavior import prepare, render, search
from knowledge import index, read_index


class Evidence(unittest.TestCase):
    def setUp(self):
        self.graph = prepare(
            dict(
                digests={},
                symbols={"src/x.mjs#accept": 4},
                structure=[],
                facts=[
                    dict(
                        file="test/x.test.mjs",
                        line=8,
                        end=9,
                        kind="assertion",
                        owner="input validation",
                        text="rejects empty workspace",
                        links=["src/x.mjs#accept"],
                    ),
                    dict(
                        file="src/x.mjs",
                        line=5,
                        end=5,
                        kind="guard",
                        owner="accept",
                        text="if (!workspace) return false",
                        links=[],
                    ),
                    dict(
                        file="src/x.mjs",
                        line=8,
                        end=9,
                        kind="return",
                        owner="validate",
                        text="accepts valid workspace",
                        links=[],
                    ),
                    dict(
                        file="test/x.test.mjs",
                        line=18,
                        end=18,
                        kind="assertion",
                        owner="input validation",
                        text="rejects empty workspace",
                        links=[],
                    ),
                ],
            ),
            "0" * 40,
            [],
        )

    def test_lookup(self):
        hits = search(self.graph, "workspace validation")
        self.assertEqual(hits, search(self.graph, "workspace validation"))
        self.assertIn("src/x.mjs:4 accept", render(hits))
        self.assertEqual(render(hits).count("rejects empty workspace"), 1)
        self.assertEqual(search(self.graph, "nonsenseunknowntoken"), [])
        self.assertLessEqual(len(render(search(self.graph, "workspace", 95))), 95)
        self.assertEqual(search(self.graph, "workspace", skip=range(4)), [])
        with self.assertRaises(ValueError):
            search(self.graph, "workspace", 5701)

    def test_first_parent_scope(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)

            def git(*args):
                return (
                    subprocess.check_output(
                        [
                            "git",
                            "-C",
                            root,
                            "-c",
                            "user.name=Fixture",
                            "-c",
                            "user.email=fixture@example.test",
                            "-c",
                            "commit.gpgsign=false",
                            "-c",
                            "core.hooksPath=/dev/null",
                            *args,
                        ]
                    )
                    .decode()
                    .strip()
                )

            git("init", "-q")
            for path, data in {
                "infra-lens/src/check.mjs": "export function check(item){if(!item) return false; return item.status;} throw Error('never run');",
                "infra-lens/test/check.test.mjs": "import {check} from '../src/check.mjs';test('rejects empty workspace',()=>{assert.equal(check(null),false)});",
                "docs/contracts.md": "# Workspace\nReject an empty workspace.",
                "README.md": "# Offline example",
                "scripts/other.txt": "out of scope",
                "private.md": "excluded-private-value",
            }.items():
                target = root / path
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(data)
            git("add", ".")
            git("commit", "-qm", "Reject workspace input")
            base = git("rev-parse", "HEAD")
            (root / "infra-lens/src/check.mjs").write_text("futureOnly();")
            git("commit", "-qam", "futureOnly")
            graph = index(root, base)
            raw = json.dumps(graph)
            self.assertNotIn("futureOnly", raw)
            self.assertNotIn("excluded-private-value", raw)
            self.assertIn("assert.equal", raw)
            self.assertTrue(
                {"doc", "guard", "assertion", "change"}
                <= {row["kind"] for row in graph["facts"]}
            )
            self.assertEqual(graph["revision"], base)
            with self.assertRaises(ValueError):
                index(root, "HEAD")
            pinned = root / "history.json"
            pinned.write_text(raw)
            checksum = hashlib.sha256(pinned.read_bytes()).hexdigest()
            with self.assertRaises(ValueError):
                index(root, base, pinned)
            with self.assertRaises(ValueError):
                read_index(pinned, "0" * 64)
            # A different source tree forces a new parse.
            changed = index(root, git("rev-parse", "HEAD"), pinned, checksum)
            self.assertNotEqual(changed["digests"], graph["digests"])
            pinned.write_text(json.dumps(changed))
            checksum = hashlib.sha256(pinned.read_bytes()).hexdigest()
            (root / "private.md").write_text("unrelated")
            git("commit", "-qam", "Unrelated change")
            latest = git("rev-parse", "HEAD")
            rebuilt = index(root, latest)
            with patch(
                "knowledge.harvest", side_effect=AssertionError("unneeded parse")
            ):
                self.assertEqual(index(root, latest, pinned, checksum), rebuilt)
            self.assertNotEqual(rebuilt["revision"], changed["revision"])
            symlink = root / "infra-lens/src/link.mjs"
            symlink.symlink_to(root / "private.md")
            git("add", str(symlink))
            git("commit", "-qm", "Link to private data")
            with self.assertRaises(ValueError):
                index(root, git("rev-parse", "HEAD"), pinned, checksum)

    def test_replay(self):
        from contracts import selected, test_args, test_verdict
        from runner import go_verdict, materialize, JS_EDITS
        from knowledge import harvest

        with tempfile.TemporaryDirectory() as d:
            root = Path(d).resolve()
            test = "infra-lens/test/contract.test.mjs"
            target = root / test
            target.parent.mkdir(parents=True)
            target.write_text("""
import assert from 'node:assert/strict';
import test from 'node:test';
test('allows [a]+ (b) ? |', () => {
  const allow = true;
  assert.equal(allow, true);
  assert.equal(!allow, false);
  assert.equal(allow, Boolean(1));
});
test('another', () => {assert.fail('must not run');});
test('duplicate', () => {assert.equal(Boolean(2),true);});
test('duplicate', () => {assert.equal(Boolean(2),true);});
""")
            graph = harvest(d)
            (key,) = graph["contracts"]
            entry = selected(graph, key, root)
            self.assertEqual(
                [(r["kind"], r["expected"], r["rejected"]) for r in entry["rules"]],
                [("invariant", "true", "false"), ("counterexample", "false", "true")],
            )
            lines = [x for x in graph["facts"] if x.get("contract") == key]
            self.assertEqual([r["rule"] for r in lines], [0, 1])
            cmd = test_args(entry)
            result = subprocess.run(cmd, cwd=root, stdout=subprocess.PIPE, text=True)
            self.assertEqual(
                test_verdict(result.returncode, result.stdout, entry["name"]),
                "pass",
                result.stdout,
            )
            self.assertEqual(
                test_verdict(0, result.stdout, "wrong test"), "unavailable"
            )
            self.assertEqual(
                go_verdict(0, '{"Action":"skip","Test":"TestZ"}', "TestZ"),
                "unavailable",
            )
            self.assertEqual(
                go_verdict(
                    0,
                    '{"Action":"run","Test":"TestZ"}\n{"Action":"pass","Test":"TestZ"}',
                    "TestZ",
                ),
                "pass",
            )
            target.write_text(
                target.read_text().replace("const allow = true", "const allow = false")
            )
            failed = subprocess.run(cmd, cwd=root, stdout=subprocess.PIPE, text=True)
            self.assertEqual(
                test_verdict(failed.returncode, failed.stdout, entry["name"]),
                "failed_assertion",
            )
            for bad in ["../../x", "--run", "C123"]:
                with self.assertRaises(ValueError):
                    selected(graph, bad, root)
            target.write_text(target.read_text() + "\n")
            with self.assertRaises(ValueError):
                selected(graph, key, root)
            with self.assertRaises(ValueError):
                materialize(root, {"../unsafe": b""}, root, None)
            with self.assertRaises(FileNotFoundError):
                materialize(root, {"infra-lens/src/missing.mjs": b""}, root, JS_EDITS)
            entry["path"] = "../contract.test.mjs"
            with self.assertRaises(ValueError):
                selected(graph, key, root)


if __name__ == "__main__":
    unittest.main()
