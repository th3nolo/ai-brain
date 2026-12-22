import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import sync


class TestImports(unittest.TestCase):
    def setUp(self):
        self.cfg = json.loads(Path(__file__).with_name("example.json").read_text())
        self.doc = self.cfg["documents"][0]
        self.writes = []
        self.items = {}
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.text = self.root / "expenses.md"
        self.text.write_text("Fictional expenses.")

    def call(self, method, path, body=None):
        if method == "GET":
            return {"team": "pilot", "items": self.items}
        self.writes.append((path, body))

    def test_local_only(self):
        with patch("sync.urllib.request.build_opener") as opener:
            sync.sync(self.cfg, self.root, self.call)
            self.assertEqual(self.writes[0][1]["revision"], 1)
            self.doc["provider"] = "github"
            with self.assertRaises(sync.SyncError):
                sync.sync(self.cfg, self.root, self.call)
            opener.assert_not_called()

    def test_audience_and_removals(self):
        with patch("sync.read_document") as fetch:
            self.cfg["team"] = "other"
            with self.assertRaises(sync.SyncError):
                sync.sync(self.cfg, self.root, self.call)
            self.cfg["team"] = "pilot"
            self.items["old"] = {"revision": 8, "withdrawn": False}
            with self.assertRaises(sync.SyncError):
                sync.sync(self.cfg, self.root, self.call)
            fetch.assert_not_called()
            self.cfg["documents"] = [{"id": "old", "withdraw": True}]
            sync.sync(self.cfg, self.root, self.call)
            self.assertEqual(
                self.writes,
                [("spaces/library/sources/sync-handbook/old", {"withdraw": True, "revision": 9})],
            )

    def test_file_boundary(self):
        (self.root / "link.md").symlink_to(self.text)
        os.link(self.text, self.root / "hard.md")
        os.mkfifo(self.root / "pipe.md")
        (self.root / "large.md").write_bytes(b"x" * (sync.MAX + 1))
        for bad in [
            "link.md",
            "hard.md",
            "expenses.md",
            "pipe.md",
            "../expenses.md",
            "/etc/example.md",
            "large.md",
            "missing.md",
            "file.env",
        ]:
            with self.subTest(bad), self.assertRaises((sync.SyncError, OSError)):
                self.doc["path"] = bad
                sync.sync(self.cfg, self.root, self.call)
        self.assertFalse(self.writes)

    @patch("sync.urllib.request.build_opener")
    def test_only_public_github(self, opener):
        gh = dict(
            id="policy",
            provider="github",
            repo="example/handbook",
            ref="main",
            path="guide.md",
            title="Policy",
        )
        self.cfg["documents"] = [gh]
        for field, bad in [
            ("repo", "other.host/foo/bar"),
            ("ref", "a?token=b"),
            ("path", "../outside.md"),
            ("path", "a%2Fb.md"),
        ]:
            with self.subTest(bad), self.assertRaises(sync.SyncError):
                sync.public_github({**gh, field: bad})
        opener.assert_not_called()
        opener.return_value.open.return_value = io.BytesIO(
            b'{"type":"file","encoding":"base64","size":3,"path":"guide.md","content":"YWJj"}'
        )
        sync.sync(self.cfg, None, self.call, allow_public_github=True)
        req = opener.return_value.open.call_args.args[0]
        self.assertEqual(
            req.full_url, "https://api.github.com/repos/example/handbook/contents/guide.md?ref=main"
        )
        self.assertNotIn("Authorization", req.headers)
        self.assertIsNone(
            sync.NoRedirect().redirect_request(req, None, 302, "", {}, "https://other.example")
        )
        self.assertEqual(self.writes[0][1]["body"], "abc")

    def test_fetch_error_never_withdraws(self):
        self.items["expenses"] = {"revision": 2, "withdrawn": False}
        self.doc["path"] = "missing.md"
        with self.assertRaises(FileNotFoundError):
            sync.sync(self.cfg, self.root, self.call)
        self.assertFalse(self.writes)
