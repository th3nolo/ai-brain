"""Exercise the packaged AI Brain backend on the six public examples, offline."""

import argparse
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


def run(binary, root, encoder_socket=None, selector=None):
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
        if encoder_socket:
            opts["mode"] = mode
        response = call(reader, "POST", "research", dict(question=question, **opts))
        if encoder_socket and response["status"] == "evidence":
            assert response["retrieval"] == mode
        return response

    def approve(key, question, answer):
        memory = call(
            "contributor",
            "POST",
            "memories",
            dict(question=question, answer=answer, source=key, revision=1, passage=1),
        )
        call("owner", "PUT", "memories/" + memory["id"], dict(state="approved", revision=1))

    extra = ["-semantic-socket", str(encoder_socket)] if encoder_socket else []
    proc = subprocess.Popen([*argv, "-socket", sock, *extra, "serve"], stdout=subprocess.DEVNULL)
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

        def select(question, mode, target=None):
            # Exercise the real CLI, including the post-selection snapshot check.
            # Score abstentions and malformed responses separately.
            proc = subprocess.run(
                [
                    binary,
                    "-socket",
                    sock,
                    "-retrieval",
                    mode,
                    "-model",
                    selector,
                    "research",
                    question,
                ],
                text=True,
                input=keys["reader"] + "\n",
                capture_output=True,
                timeout=90,
            )
            if proc.returncode:
                return {
                    "question": question,
                    "status": "error",
                    "selected": [],
                    "intended_first": False,
                }
            result = json.loads(proc.stdout)
            assert "answer" not in result
            allowed = {
                (c["source"], c["revision"], c["passage"], c["excerpt"]): c["space"]
                for c in result["evidence"]
            }
            chosen = [
                allowed[(h["source"], h["revision"], h["passage"], h["text"])]
                for h in result.get("highlights", [])
            ]
            return {
                "question": question,
                "status": result["status"],
                "selected": chosen,
                "intended_first": bool(chosen and chosen[0] == target),
            }

        def measure(with_reviews):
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
                        and hits[0]["revision"] == 1
                        and hits[0]["passage"] == 1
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
                    if label == "original" and with_reviews:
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
                            first_similarity=hits[0].get("similarity") if hits else None,
                            intended_first=correct,
                            intended_in_results=found,
                            reviewed=approved,
                        )
                    )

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
            return {"summary": summary, "rows": results}

        modes = ("lexical", "semantic", "hybrid") if encoder_socket else ("lexical",)
        raw, reviewed, negatives = {}, {}, {}
        if encoder_socket:
            for mode in modes:
                raw[mode] = measure(False)
                # These controls share some vocabulary but have no supporting answer.
                negatives[mode] = []
                for q in (
                    "How much does a Nimbus subscription cost?",
                    "How many paid holidays do new hires get?",
                    "¿Cuánto cuesta la formación de Atlas?",
                    "What is the office Wi-Fi password?",
                ):
                    item = ask(q)
                    assert "answer" not in item
                    negatives[mode].append(dict(question=q, status=item["status"]))
        selections = {}
        if selector:
            for mode in ("lexical", "hybrid"):
                rows = [select(row["question"], mode, row["team"]) for row in raw[mode]["rows"]]
                controls = [select(row["question"], mode) for row in negatives[mode]]
                selections[mode] = {
                    "rows": rows,
                    "controls": controls,
                    "intended_first": sum(x["intended_first"] for x in rows),
                    "abstentions": sum(x["status"] == "insufficient" for x in rows),
                    "control_abstentions": sum(x["status"] == "insufficient" for x in controls),
                    "errors": sum(x["status"] == "error" for x in rows + controls),
                }
        for ex in cases:
            area = ex["area"]
            approve(sources[area], ex["question"], ex["sources"][0]["answer"])
        for mode in modes:
            reviewed[mode] = measure(True)
        results = reviewed["lexical"]["rows"]

        for ex in cases:
            area = ex["area"]
            doc = ex["sources"][0]
            for question in QUESTIONS[area]:
                approve(sources[area], question, doc["answer"])
        expected = {ex["area"]: ex["sources"][0]["answer"] for ex in cases}
        for mode in modes:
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
        for mode in modes:
            for row in results:
                res = ask(row["question"])
                assert (
                    res["status"] == "insufficient" and not res["evidence"] and "answer" not in res
                )
        if encoder_socket:
            return {
                "model": "minilm-multi-e8f8c211-mean128-v1",
                "selector_model": selector,
                "selection": selections,
                "no_reviews": raw,
                "before_variant_review": reviewed,
                "negative_controls": negatives,
                "checks_per_mode": {
                    "reviewed_after_explicit_review": len(results),
                    "outside_team_empty": len(results),
                    "withdrawn_empty": len(results),
                },
            }
        summary = reviewed["lexical"]["summary"]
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
    parser = argparse.ArgumentParser()
    parser.add_argument("binary", type=Path)
    parser.add_argument("--semantic-socket", type=Path)
    parser.add_argument("--selector", help="Optional installed local Ollama chat model")
    args = parser.parse_args()
    if args.selector and not args.semantic_socket:
        parser.error("--selector requires --semantic-socket")
    if not __debug__:
        sys.exit("Run without -O so assertions are active")
    os.umask(0o077)
    with tempfile.TemporaryDirectory() as d:
        report = run(args.binary.resolve(), Path(d), args.semantic_socket, args.selector)
        print(json.dumps(report, indent=2, ensure_ascii=False))
