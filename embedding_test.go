package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const tally = "Give me a tally of the files at my disposal"
const matchPath = "/analytics/matches"

// The live test uses only synthetic questions and code-owned descriptions.
func TestLocalEncoder(t *testing.T) {
	model := os.Getenv("WALLCHECK_TEST_ENCODER")
	if model == "" {
		t.Skip("set WALLCHECK_TEST_ENCODER for local Ollama")
	}
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	server := httptest.NewServer(f.handler)
	defer server.Close()
	a := analyst{base: server.URL + "/v1/analytics", token: f.keys["leo"], client: &http.Client{Timeout: time.Minute, Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	got, err := a.suggest(tally, model)
	if err != nil {
		t.Fatal(err)
	}
	s := got.(suggestion)
	t.Log(s.SQL, s.Score)
	answer, err := a.confirm(tally, s.Match)
	if err != nil || answer.Provenance.Route != "embedding" || answer.Rows[0].Value != 1 {
		t.Fatal(answer, err)
	}
	again, err := a.suggest(tally, model)
	if err != nil || again.(queryResult).Provenance.Route != "memory" {
		t.Fatal(again, err)
	}
	// A previously absent plan becomes available to the same encoder.
	const next = "Give me a tally of the projects at my disposal"
	if before, err := a.suggest(next, model); err == nil && strings.Contains(before.(suggestion).SQL, "'project'") {
		t.Fatal(before)
	}
	f.call("leo", "PUT", "/analytics/feedback/"+answer.QueryID, projectFix, 200)
	after, err := a.suggest(next, model)
	if err != nil || !strings.Contains(after.(suggestion).SQL, "'project'") {
		t.Fatal(after, err)
	}
	t.Log(after)
}

func TestEmbeddingBoundary(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	a := analyst{base: "http://localhost/v1/analytics", token: f.keys["leo"], client: &http.Client{}}
	calls := 0
	mode := "ok"
	a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Path != "/api/embed" {
			f.handler.ServeHTTP(w, r)
			return w.Result(), nil
		}
		calls++
		data, _ := io.ReadAll(r.Body)
		if r.URL.Host != "127.0.0.1:11434" || r.Header.Get("Authorization") != "" {
			t.Fatal("encoder boundary")
		}
		for _, secret := range []string{a.token, "SELECT", "worklog", "owner_email", "@firm.example", "content-", "synthetic-request-text"} {
			if strings.Contains(string(data), secret) {
				t.Fatal("excessive input", secret)
			}
		}
		var in struct{ Input []string }
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatal(err)
		}
		if mode == "tie" && len(in.Input) < 3 {
			t.Fatal("tie needs two eligible choices")
		}
		if mode == "ok" && (len(in.Input) != 2 || !strings.Contains(in.Input[1], "files")) {
			t.Fatal("ineligible label reached encoder")
		}
		var vectors [][]float64
		for i, text := range in.Input {
			v := []float64{0, 1}
			if i == 0 || mode == "tie" || (mode != "weak" && strings.Contains(text, "files")) {
				v = []float64{1, 0}
			}
			vectors = append(vectors, v)
		}
		if mode == "bad" {
			vectors = vectors[:1]
		}
		json.NewEncoder(w).Encode(map[string]any{"embeddings": vectors})
		return w.Result(), nil
	})
	got, err := a.suggest(tally, "local")
	if err != nil {
		t.Fatal(err)
	}
	pick := got.(suggestion)
	if !pick.Confirm || pick.Source != "example" || !strings.Contains(pick.SQL, "'file'") {
		t.Fatal(pick)
	}
	for _, m := range []string{"weak", "tie", "bad"} {
		mode = m
		question := tally
		if mode == "tie" {
			question = "Give me a tally of my holdings"
		}
		if _, err := a.suggest(question, "local"); err == nil {
			t.Fatal(m)
		}
	}
	if _, err := a.suggest("How many documents can I open?", "local"); err != nil || calls != 4 {
		t.Fatal(err, calls)
	}
	if _, err := a.suggest("events or minutes", "local"); err != clarify || calls != 4 {
		t.Fatal(err, calls)
	}
	if _, err := a.confirm(tally+" please", pick.Match); err != needsReview {
		t.Fatal(err)
	}
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	if _, err := a.confirm(tally, pick.Match); err == nil {
		t.Fatal("stale access")
	}
	if _, err := a.suggest(tally, "local"); err == nil || calls != 4 {
		t.Fatal(err, calls)
	}
	for _, v := range [][]float64{nil, {0, 0}, {math.NaN(), 1}, {1}, {math.Inf(1), 1}} {
		if _, err := cosine([]float64{1, 0}, v); err == nil {
			t.Fatal(v)
		}
	}
}

func TestEmbeddingSources(t *testing.T) {
	f, path := pendingFiles(t)
	q := "Tally the material I have permission to view"
	body := fmt.Sprintf(`{"question":%q}`, q)
	find := func(user, source string) string {
		var out choices
		raw := f.call(user, "POST", matchPath, body, 200)
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		for _, item := range out.Items {
			if strings.Contains(item.SQL, "'file'") {
				if item.Source != source {
					t.Fatal(item)
				}
				return fmt.Sprintf(`{"question":%q,"match":%q}`, q, item.ID)
			}
		}
		t.Fatal("missing candidate")
		return ""
	}
	personal := find("leo", "personal")
	find("maya", "example")
	f.call("maya", "POST", queryPath, personal, 409)
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 200)
	shared := find("maya", "shared")
	if got := f.results("maya", queryPath, shared); got.Rows[0].Value != 2 || got.Provenance.Guidance.Learning == "" {
		t.Fatal(got)
	}
	f.call("owen", "PUT", path, `{"decision":"withdraw"}`, 200)
	f.call("maya", "POST", queryPath, shared, 409)
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"exclude","emails":["leo@firm.example"],"expected_version":1}`, 200)
	got := f.results("leo", queryPath, personal)
	if got.Rows[0].Value != 0 {
		t.Fatal(got)
	}
	f.call("leo", "PUT", "/analytics/feedback/"+got.QueryID, `{"reason":"filter"}`, 200)
	f.call("leo", "POST", queryPath, personal, 409)
	if strings.Contains(f.call("owen", "GET", "/audit", "", 200), q) {
		t.Fatal("question in audit")
	}
}

func TestMatchDates(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("effort", true)
	b := f.domainState("effort").Bundle
	f.results("leo", queryPath, fmt.Sprintf(`{"question":"Total effort for the first week from 2026-01-01 to 2026-01-07","proposal":"SELECT SUM(minutes) FROM worklog WHERE day BETWEEN '2026-01-01' AND '2026-01-07'","revision":%q,"review_version":%d}`, b.Revision, b.ReviewVersion))
	for _, end := range []string{"07", "08"} {
		var out choices
		body := fmt.Sprintf(`{"question":"Tally my time 2026-01-01 through 2026-01-%s"}`, end)
		if err := json.Unmarshal([]byte(f.call("leo", "POST", matchPath, body, 200)), &out); err != nil {
			t.Fatal(err)
		}
		if end == "07" && (len(out.Items) != 1 || out.Items[0].Source != "personal") || end == "08" && len(out.Items) != 0 {
			t.Fatal(end, out)
		}
	}
}
