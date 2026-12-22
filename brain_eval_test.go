package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The expected source and passage are curated in the fixture independently
// of the matcher. No model, network, production tenant or flaky clock labels.
func TestCompanyQuestions(t *testing.T) {
	raw, err := os.ReadFile("test/company.json")
	if err != nil {
		t.Fatal(err)
	}
	cases := brainRead[struct {
		Sources   []struct{ Space, ID, Kind, Title, Body string }
		Questions []struct {
			Stage, ID, Reader, Question, Space, Want string
			Passage                                  int
		}
	}](t, string(raw))
	f := setup(t)
	f.cli("team", "staff", "leo", "maya")
	f.cli("team", "pay", "nora", "maya")
	for _, space := range []string{"ops", "finance", "support", "people"} {
		team := "staff"
		if space == "people" {
			team = "pay"
		}
		f.call("owen", "PUT", "/brain/spaces/"+space, brainJSON(map[string]any{"name": space, "team": team, "steward": "maya", "expected_version": 0}), 200)
	}
	truth := map[string][]string{}
	for _, s := range cases.Sources {
		doc := documentEvent{Kind: s.Kind, Title: s.Title, Body: s.Body, Revision: 1, Expires: time.Now().Unix() + 3600}
		f.call("maya", "PUT", "/brain/spaces/"+s.Space+"/sources/fixtures/"+s.ID, brainJSON(doc), 200)
		truth[s.ID] = strings.Split(s.Body, "\n\n")
	}
	for _, q := range cases.Questions {
		t.Run(q.Stage+"_"+q.ID, func(t *testing.T) {
			local := *f
			local.t = t
			out := researchAs(&local, q.Reader, brainQuery{Question: q.Question, Space: q.Space})
			if q.Want == "" {
				if out.Status != "insufficient" || out.Answer != "" || len(out.Evidence) > 0 || out.Truncated {
					t.Fatal("unexpected disclosure or match")
				}
				return
			}
			if out.Status != "evidence" || len(out.Evidence) == 0 {
				t.Fatal("missed relevant source")
			}
			if first := out.Evidence[0]; first.External != q.Want || first.Ordinal != q.Passage {
				t.Fatalf("got %s passage %d, want %s passage %d", first.External, first.Ordinal, q.Want, q.Passage)
			}
			for _, e := range out.Evidence {
				if (e.Space == "people") != (q.Reader == "nora") || q.Space != "" && q.Space != e.Space {
					t.Fatal("evidence outside reader scope")
				}
				paragraphs := truth[e.External]
				if e.Revision != 1 || e.Ordinal < 1 || e.Ordinal > len(paragraphs) || paragraphs[e.Ordinal-1] != e.Text || e.Reviewed != "" || out.Answer != "" {
					t.Fatal("citation mismatch or unreviewed answer")
				}
			}
		})
	}
}
