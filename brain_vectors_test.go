package main

import (
	"context"
	"encoding/binary"
	"math"
	"strings"
	"testing"
	"time"
)

const spanishQuery = "¿Quién autoriza una reversión?"
const researchPath = "/brain/research"

func testEmbeddings(_ context.Context, input inference) ([][]byte, error) {
	vectors := make([][]byte, len(input))
	for i, s := range input {
		v := make([]byte, vectorBytes)
		if strings.Contains(s, "Other projects.") {
			binary.LittleEndian.PutUint32(v[4:], math.Float32bits(1))
		} else {
			binary.LittleEndian.PutUint32(v, math.Float32bits(1))
		}
		vectors[i] = v
	}
	return vectors, nil
}

func TestSemanticBackfillAndVisibility(t *testing.T) {
	f, d, id := brainFixture(t)
	q := brainQuery{Question: spanishQuery, Mode: "semantic"}
	f.call("leo", "POST", researchPath, brainJSON(q), 503)
	calls := 0
	encode := func(ctx context.Context, input inference) ([][]byte, error) {
		calls++
		return testEmbeddings(ctx, input)
	}
	f.handler = apiWithEncoder(f.db, encode)
	for _, who := range []string{"owen", "nora"} {
		if got := researchAs(f, who, q); got.Status != "insufficient" || len(got.Evidence) != 0 {
			t.Fatal(got)
		}
	}
	if calls != 0 {
		t.Fatal("unauthorized query sent to encoder")
	}
	f.call("leo", "POST", researchPath, brainJSON(q), 409)
	if err := backfill(f.db, encode); err != nil {
		t.Fatal(err)
	}
	calls = 0
	if err := backfill(f.db, encode); err != nil || calls != 0 {
		t.Fatal("backfill repeated", err)
	}
	for _, mode := range []string{"hybrid", "semantic", ""} {
		q.Mode = mode
		got := researchAs(f, "leo", q)
		if got.Status != "evidence" || len(got.Evidence) != 1 || got.Evidence[0].Ordinal != 2 || *got.Evidence[0].Similarity != 1 || got.Answer != "" {
			t.Fatal(got)
		}
	}
	q.Mode = "lexical"
	if got := researchAs(f, "leo", q); got.Status != "insufficient" {
		t.Fatal(got)
	}
	q.Mode = "hybrid"
	q.Kind = "incident"
	calls = 0
	if got := researchAs(f, "leo", q); got.Status != "insufficient" || calls != 0 {
		t.Fatal(got)
	}
	approveBrain(f, nominateBrain(f, id, reviewedText))
	got := researchAs(f, "leo", brainQuery{Question: questionText})
	if got.Status != "reviewed" || got.Retrieval != "review" || calls != 0 {
		t.Fatal(got)
	}
	f.call("maya", "PUT", publishPath, brainJSON(d), 200)
	if calls != 0 {
		t.Fatal("replay performed inference")
	}
	d.Revision++
	d.Body = "Only current information."
	f.call("maya", "PUT", publishPath, brainJSON(d), 200)
	got = researchAs(f, "leo", brainQuery{Question: questionText})
	if got.Answer != "" || got.Evidence[0].Revision != 2 || got.Evidence[0].Text != d.Body {
		t.Fatal(got)
	}
	f.call("maya", "PUT", publishPath, `{"revision":3,"withdraw":true}`, 200)
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM brain_vectors").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
}

func TestSemanticRecheckAfterInference(t *testing.T) {
	for _, change := range []string{"membership", "token", "withdraw", "steward"} {
		t.Run(change, func(t *testing.T) {
			f, d, _ := brainFixture(t)
			if err := backfill(f.db, testEmbeddings); err != nil {
				t.Fatal(err)
			}
			f.handler = apiWithEncoder(f.db, func(ctx context.Context, input inference) ([][]byte, error) {
				switch change {
				case "membership":
					f.cli("team", "operations", "maya")
				case "token":
					f.cli("rotate", "leo")
				case "withdraw":
					f.call("maya", "PUT", publishPath, `{"revision":2,"withdraw":true}`, 200)
				case "steward":
					f.cli("team", "operations", "leo")
				}
				return testEmbeddings(ctx, input)
			})
			q := brainQuery{Question: spanishQuery}
			switch change {
			case "token":
				f.call("leo", "POST", researchPath, brainJSON(q), 401)
			case "steward":
				d.Revision = 2
				f.call("maya", "PUT", publishPath, brainJSON(d), 404)
			default:
				got := researchAs(f, "leo", q)
				if got.Status != "insufficient" || len(got.Evidence) != 0 {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestSemanticFailureIsAtomic(t *testing.T) {
	f, d, _ := brainFixture(t)
	d.Revision = 2
	d.Body = "Replacement."
	for _, v := range [][]byte{nil, {1}, make([]byte, vectorBytes), append([]byte{0, 0, 192, 127}, make([]byte, vectorBytes-4)...)} {
		f.handler = apiWithEncoder(f.db, func(context.Context, inference) ([][]byte, error) { return [][]byte{v}, nil })
		f.call("maya", "PUT", publishPath, brainJSON(d), 503)
		f.call("leo", "POST", researchPath, brainJSON(brainQuery{Question: spanishQuery}), 503)
		got := researchAs(f, "leo", brainQuery{Question: questionText, Mode: "lexical"})
		if len(got.Evidence) != 1 || got.Evidence[0].Revision != 1 {
			t.Fatal(got)
		}
	}
}

func TestSourceImportStewardOnly(t *testing.T) {
	f, d, _ := brainFixture(t)
	const inventory = "/brain/spaces/ops/imports/sync-test"
	const publish = "/brain/spaces/ops/sources/sync-test/doc"
	f.call("maya", "PUT", publish, brainJSON(d), 200)
	for _, user := range []string{"leo", "owen", "nora"} {
		f.call(user, "GET", inventory, "", 404)
	}
	check := func(hash string) {
		got := f.call("maya", "GET", inventory, "", 200)
		if strings.Contains(got, "approves") || strings.Contains(got, "content_hash") != (hash != "") || !strings.Contains(got, hash) {
			t.Fatal(got)
		}
	}
	check(d.contentHash())
	if _, err := f.db.Exec("UPDATE brain_sources SET expires=?", time.Now().Unix()-1); err != nil {
		t.Fatal(err)
	}
	check("")
	f.call("maya", "PUT", publish, `{"revision":2,"withdraw":true}`, 200)
	f.call("maya", "PUT", publish, brainJSON(d), 409)
	check("")
}
