package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// These fictional product examples are the input AND the expected projection
// for each transition. Keep private IDs, credentials and dates out of the site.
type walkthrough struct {
	Area     string `json:"area"`
	Topic    string `json:"topic"`
	Question string `json:"question"`
	Sources  []struct {
		Kind   string `json:"kind"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		Answer string `json:"answer"`
	} `json:"sources"`
}

func TestBrainWalkthrough(t *testing.T) {
	data, err := os.ReadFile("docs/examples.js")
	if err != nil {
		t.Fatal(err)
	}
	examples := brainRead[[]walkthrough](t, strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(data)), "const examples = "), ";"))
	if len(examples) != 4 {
		t.Fatal("expected four walkthroughs")
	}
	for _, ex := range examples {
		f := setup(t)
		f.cli("team", ex.Area, "leo", "maya")
		f.call("owen", "PUT", "/brain/spaces/"+ex.Area, brainJSON(map[string]any{"team": ex.Area, "name": ex.Area, "expected_version": 0, "steward": "maya"}), 200)
		q := brainQuery{Question: ex.Question}
		paths := []string{"/brain/spaces/" + ex.Area + "/sources/wiki/primary", "/brain/spaces/" + ex.Area + "/sources/wiki/alternative"}
		for i, s := range ex.Sources {
			doc := documentEvent{Title: s.Title, Body: s.Body, Kind: s.Kind, Revision: 1, Expires: time.Now().Unix() + 3600}
			id := brainRead[struct{ ID string }](t, f.call("maya", "PUT", paths[i], brainJSON(doc), 200)).ID
			if i == 0 {
				v := researchAs(f, "leo", q)
				if v.Status != "evidence" || len(v.Evidence) != 1 || v.Evidence[0].Text != s.Body || v.Answer != "" {
					t.Fatal(ex.Topic, v)
				}
			}
			req := brainProposal{id, 1, 1, ex.Question, s.Answer}
			key := brainRead[struct{ ID string }](t, f.call("leo", "POST", "/brain/memories", brainJSON(req), 200)).ID
			approveBrain(f, key)
			got := researchAs(f, "leo", q)
			if i == 0 {
				if got.Status != "reviewed" || got.Answer != s.Answer {
					t.Fatal(ex.Topic, got)
				}
				if v := researchAs(f, "nora", q); v.Status != "insufficient" || len(v.Evidence) != 0 {
					t.Fatal(ex.Topic, v)
				}
			} else if got.Status != "clarify" || got.Answer != "" {
				t.Fatal(ex.Topic, got)
			}
			if len(got.Evidence) != i+1 || !slices.ContainsFunc(got.Evidence, func(c citation) bool {
				return c.Source == id && c.Title == s.Title && c.Kind == s.Kind && c.Text == s.Body && c.Reviewed == s.Answer && c.Reviewer == "maya" && c.Revision == 1 && c.Ordinal == 1
			}) {
				t.Fatal(ex.Topic, got)
			}
		}
		for _, path := range paths {
			f.call("maya", "PUT", path, `{"withdraw":true,"revision":2}`, 200)
		}
		if v := researchAs(f, "leo", q); v.Status != "insufficient" || len(v.Evidence) != 0 {
			t.Fatal(ex.Topic, v)
		}
	}
}
