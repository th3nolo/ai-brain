"""Exercise the packaged AI Brain backend on the six public examples, offline."""

import http.client
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
QUESTIONS = {
    "Support": (
        "How many days do I have to get a refund for Nimbus?",
        "¿Qué plazo tengo para pedir un reembolso de Nimbus?",
    ),
    "Finance": (
        "What's the deadline for reconciling invoices?",
        "¿Cuándo vence la conciliación de facturas?",
    ),
    "HR": (
        "I'm a new employee. How can I sign up for orientation?",
        "¿Dónde me inscribo a la inducción para empleados nuevos?",
    ),
    "Procurement": (
        "Whose permission do I need to renew a vendor agreement?",
        "¿Quién autoriza las renovaciones de proveedores?",
    ),
    "Operations": (
        "Who can sign off on rolling back Atlas?",
        "¿Quién puede autorizar una reversión de Atlas?",
    ),
    "Engineering": (
        "What problem did the durable queue migration solve for Atlas?",
        "¿Por qué migró Atlas a colas persistentes?",
    ),
}


class Local(http.client.HTTPConnection):
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.settimeout(5)
        self.sock.connect(self.host)


def run(binary, root):
    cases = json.loads(
        (HERE.parent / "docs/examples.js")
        .read_text()
        .strip()
        .removeprefix("const examples = ")
        .removesuffix(";")
    )
    assert len(cases) == len(QUESTIONS)
    argv = [binary, "-db", root / "test.db"]
    sock = str(root / "test.sock")

    def cli(*args):
        return subprocess.check_output([*argv, *args], text=True).strip()

    keys = {
        k: cli("add-admin" if k == "admin" else "add", k, k + "@example.test")
        for k in ("admin", "owner", "contributor", "reader", "outside")
    }
    for team in QUESTIONS:
        cli("team", team, "owner", "contributor", "reader")

    def call(actor, method, path, body):
        client = Local(sock, port=80)
        try:
            client.request(
                method,
                "/v1/brain/" + path,
                json.dumps(body).encode(),
                {
                    "Host": "localhost",
                    "Authorization": "Bearer " + keys[actor],
                    "Content-Type": "application/json",
                },
            )
            res = client.getresponse()
            assert res.status == 200, (method, path, res.status)
            return json.loads(res.read())
        finally:
            client.close()

    def ask(question, reader="reader", **opts):
        return call(reader, "POST", "research", dict(question=question, **opts))

    def approve(key, question, answer):
        memory = call(
            "contributor",
            "POST",
            "memories",
            dict(question=question, answer=answer, source=key, revision=1, passage=1),
        )
        call("owner", "PUT", "memories/" + memory["id"], dict(state="approved", revision=1))

    proc = subprocess.Popen([*argv, "-socket", sock, "serve"], stdout=subprocess.DEVNULL)
    try:
        for _ in range(200):
            if Path(sock).is_socket():
                break
            time.sleep(0.02)
        else:
            raise RuntimeError("Local AI Brain socket was not ready")
        sources = {}
        for ex in cases:
            area = ex["area"]
            doc = ex["sources"][0]
            call(
                "admin",
                "PUT",
                "spaces/" + area,
                dict(team=area, name=area, steward="owner", expected_version=0),
            )
            record = dict(
                kind=doc["kind"],
                title=doc["title"],
                body=doc["body"],
                revision=1,
                expires_at=int(time.time()) + 3600,
            )
            sources[area] = call("owner", "PUT", f"spaces/{area}/sources/wiki/current", record)[
                "id"
            ]
            approve(sources[area], ex["question"], doc["answer"])

        results = []
        for ex in cases:
            area = ex["area"]
            doc = ex["sources"][0]
            for label, question in zip(
                ("original", "paraphrase", "spanish"), (ex["question"], *QUESTIONS[area])
            ):
                res = ask(question)
                hits = res["evidence"]
                correct = bool(
                    hits
                    and hits[0]["source"] == sources[area]
                    and hits[0]["excerpt"] == doc["body"]
                )
                found = any(
                    hit["source"] == sources[area]
                    and hit["revision"] == 1
                    and hit["passage"] == 1
                    and hit["excerpt"] == doc["body"]
                    for hit in hits
                )
                approved = (
                    res["status"] == "reviewed" and correct and res["answer"] == doc["answer"]
                )
                if label == "original":
                    assert approved
                else:
                    assert "answer" not in res
                results.append(
                    dict(
                        team=area,
                        variant=label,
                        question=question,
                        status=res["status"],
                        first_source=hits[0]["space"] if hits else None,
                        intended_first=correct,
                        intended_in_results=found,
                        reviewed=approved,
                    )
                )

        for ex in cases:
            area = ex["area"]
            doc = ex["sources"][0]
            for question in QUESTIONS[area]:
                approve(sources[area], question, doc["answer"])
        expected = {ex["area"]: ex["sources"][0]["answer"] for ex in cases}
        for row in results:
            area = row["team"]
            question = row["question"]
            res = ask(question)
            assert res["status"] == "reviewed" and res["evidence"][0]["source"] == sources[area]
            assert res["answer"] == expected[area]
            assert res["evidence"][0]["reviewer"] == "owner"
            outside = ask(question, reader="outside")
            assert (
                outside["status"] == "insufficient"
                and not outside["evidence"]
                and "answer" not in outside
            )
        for area in QUESTIONS:
            call(
                "owner",
                "PUT",
                f"spaces/{area}/sources/wiki/current",
                dict(revision=2, withdraw=True),
            )
        for row in results:
            res = ask(row["question"])
            assert res["status"] == "insufficient" and not res["evidence"] and "answer" not in res
        # Observe retrieval quality separately. Shared words can tie, so never
        # assert a particular first result for a paraphrase.
        summary = {}
        for group in ("original", "paraphrase", "spanish"):
            rows = [row for row in results if row["variant"] == group]
            summary[group] = {
                "questions": len(rows),
                "intended_first": sum(row["intended_first"] for row in rows),
                "intended_in_results": sum(row["intended_in_results"] for row in rows),
                "reviewed": sum(row["reviewed"] for row in rows),
            }
        return {
            "summary": summary,
            "before_variant_review": results,
            "reviewed_after_explicit_review": len(results),
            "outside_team_empty": len(results),
            "withdrawn_empty": len(results),
        }
    finally:
        proc.terminate()
        proc.wait(timeout=5)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: python3 test/question_check.py ./ai-brain")
    if not __debug__:
        sys.exit("Run without -O so assertions are active")
    os.umask(0o077)
    with tempfile.TemporaryDirectory() as d:
        print(json.dumps(run(Path(sys.argv[1]).resolve(), Path(d)), indent=2, ensure_ascii=False))
