"""Network-free retrieval over normalized, revision-scoped evidence. No candidate code executes."""

from collections import Counter, defaultdict
from math import log, sqrt
import re

STOP = set(
    "from with by of for and that but the be or to an have when what where why do does are is in this without not can allow which all even keeps include supports also using any than should case need their current existing into how after before used must over has only have keeps through require support add use preserve change maintain each test tests src bin mjs let const return assert true false null".split()
)


def terms(text):
    text = re.sub(r"([A-Z])([A-Z][a-z])", r"\1 \2", text)
    text = re.sub(r"([a-z0-9])([A-Z])", r"\1 \2", text).lower()
    return {
        w.removesuffix("s") if len(w) > 4 and not w.endswith("ss") else w
        for w in re.findall(r"[a-z][a-z0-9]+", text)
        if w not in STOP
    }


def phrases(s):
    words = re.findall(r"[a-z0-9]+", re.sub(r"([a-z])([A-Z])", r"\1 \2", s).lower())
    return {(a, b) for a, b in zip(words, words[1:]) if a not in STOP and b not in STOP}


def literals(text):
    return {
        t.lower()
        for t in re.findall(
            r"--[\w-]+|[a-zA-Z][a-zA-Z0-9]+(?:[./_-][\w-]+)+|\b[A-Z][A-Z0-9_]{2,}\b|\b[a-z]+[A-Z]\w+",
            text,
        )
    }


def prepare(nodes, revision, history):
    facts = nodes["facts"] + history
    for r in facts:
        r["links"] = sorted(set(r.get("links", [])))
    for i, r in enumerate(facts):
        r["id"] = i
    return dict(
        version=1,
        contracts=nodes.get("contracts", {}),
        revision=revision,
        digests=nodes["digests"],
        symbols=nodes["symbols"],
        structure=nodes["structure"],
        facts=facts,
    )


def search(graph, query, limit=5700, skip=()):
    if graph.get("version") != 1:
        raise ValueError("unsupported schema")
    if not 0 < limit <= 5700:
        raise ValueError("invalid budget")
    brief = query[:4096]
    q = terms(brief)
    if not q:
        return []
    exact = literals(brief)
    pairs = phrases(brief)
    freq = Counter(w for token in brief.split() for w in terms(token))
    rows = graph["facts"]
    skip = set(skip)
    df = Counter()
    keys = []
    evidence = []
    specific = []
    for item in rows:
        title = item["file"] + " " + item["owner"]
        body = item["text"]
        k = terms(title + " " + body)
        df.update(k)
        keys.append(k)
        evidence.append(terms(body))
        specific.append(literals(title + " " + body))
    weights = {
        w: log(1 + (len(rows) + 1) / (df[w] + 1))
        * (1 + 0.64 * log(1 + min(6, freq[w] - 1)))
        for w in q
    }

    def overlap(words):
        return sum(weights[x] for x in sorted(words & q))

    score = defaultdict(dict)
    relevance = {}
    anchors = defaultdict(float)
    filenames = defaultdict(float)
    for i, r in enumerate(rows):
        if i in skip or not keys[i] & q:
            continue
        s = (overlap(keys[i]) + 0.5 * overlap(evidence[i])) / sqrt(8 + len(keys[i]))
        pairHits = len(pairs & phrases(r["owner"] + " " + r["text"]))
        s += 1.6 * pairHits
        if pairHits:
            score["phrase"][i] = pairHits + 0.025 * s
        exactHits = exact & specific[i]
        if exactHits:
            score["literal"][i] = len(exactHits) + 0.025 * s
        score["rare"][i] = s
        score["overlap"][i] = len(q & keys[i]) + 0.12 * s
        relevance[i] = s
        anchor = r["file"] + "#" + r["owner"]
        if r["kind"] not in (
            "change",
            "doc",
            "scenario",
            "assertion",
            "invariant",
            "counterexample",
        ):
            anchors[anchor] = max(anchors[anchor], s)
            filenames[r["file"]] = max(filenames[r["file"]], s)
        if r["kind"] == "change":
            score["history"][i] = s / (1 + r["distance"] / 70)
        if r["kind"] in (
            "guard",
            "return",
            "reject",
            "rationale",
            "assertion",
            "doc",
            "invariant",
            "counterexample",
        ):
            score["contract"][i] = (
                overlap(evidence[i]) / sqrt(6 + len(evidence[i])) + 0.22 * s
            )
    for i, s in relevance.items():
        r = rows[i]
        adjacent = max([anchors[x] for x in r["links"]] + [0])
        if r["kind"] == "change":
            adjacent = max([filenames[x] for x in r["links"]] + [0])
        if adjacent > 0:
            score["linked"][i] = s + 0.45 * adjacent
    # Reciprocal rank fusion, followed by deterministic type and source diversification.
    fused = Counter()
    why = defaultdict(dict)
    for name, weight in [
        ("phrase", 1.7),
        ("literal", 1.7),
        ("rare", 1),
        ("overlap", 1),
        ("contract", 1),
        ("linked", 0.8),
        ("history", 0.6),
    ]:
        scores = score[name]
        for rank, i in enumerate(sorted(scores, key=lambda i: (-scores[i], i))[:80], 1):
            fused[i] += weight / (60 + rank)
            why[i][name] = rank
    if not fused:
        return []
    top = max(relevance.values())

    def rank(i):
        f = rows[i]
        strength = {
            "invariant": 1.35,
            "counterexample": 1.4,
            "assertion": 1.04,
            "guard": 1.03,
            "call": 0.80,
            "rationale": 1.18,
            "change": 1.08,
            "doc": 1.04,
        }.get(f["kind"], 1.0)
        if "contract" in f:
            strength *= 1 + 0.22 * len(terms(f["owner"]) & q)
        return strength * (fused[i] + 0.082 * relevance[i] / top)

    ordered = sorted(fused, key=lambda i: (-rank(i), i))
    used = set()
    seen = set()
    counts = Counter()
    kinds = Counter()
    results = []
    size = 0

    def select(i):
        nonlocal size
        if i in used:
            return
        r = rows[i]
        kind = r["kind"]
        f = r["file"]
        key = (f, r["owner"], kind)
        if counts[f] >= 4 or counts[key] >= 1 or r["text"] in seen:
            return
        if kinds[kind] >= {"change": 2, "doc": 3, "call": 3, "assertion": 5}.get(
            kind, 5
        ):
            return
        if relevance[i] < 0.18 * top and not r.get("contract"):
            return
        origin = (
            f + ":" + str(r["line"])
            if kind != "change"
            else "history@" + r["commit"][:10]
        )
        neighbors = []
        for link in sorted(r["links"], key=lambda x: (-anchors.get(x, 0), x)):
            line = graph["symbols"].get(link)
            if line and link.split("#")[0] != f:
                neighbors.append(link.replace("#", ":" + str(line) + " "))
        extra = " ↔ " + ", ".join(neighbors[:2]) if neighbors else ""
        if kind == "change":
            extra = " → " + ", ".join(r["links"][:4])
        label = kind + ((" " + r["contract"]) if "contract" in r else "")
        line = f"{origin} [{label}] {r['owner']} | {r['text']}{extra}"
        need = len(line) + 1
        if size + need > limit or need > 820:
            return
        size += need
        counts[f] += 1
        counts[key] += 1
        kinds[kind] += 1
        used.add(i)
        seen.add(r["text"])
        match = dict(id=i, line=line, kind=kind, ranks=why[i], score=round(rank(i), 7))
        if "contract" in r:
            match.update(contract=r["contract"], rule=r["rule"])
        results.append(match)

    # Reserve relevant examples and caveats before filling the rest by fused rank.
    for types in [
        ("invariant",),
        ("counterexample",),
        ("assertion", "scenario"),
        ("guard", "return", "reject"),
        ("rationale", "doc"),
        ("change",),
        ("call",),
    ]:
        count = len(results)
        for i in ordered:
            if rows[i]["kind"] in types:
                select(i)
                if len(results) > count:
                    break
    for i in ordered:
        select(i)
    return results


def render(result):
    return "".join(x["line"] + "\n" for x in result)
