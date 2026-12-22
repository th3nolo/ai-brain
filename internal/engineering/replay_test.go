package engineering

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func sample() graph {
	return graph{Symbols: map[string][]string{"a.go": {"save"}, "b.go": {}, "c.go": {}, "d.sql": {"users"}, "guidance/runbook.md": {}},
		Links: []link{{"a.go", "b.go", "route", "GET /v1/files → list", "a.go:1", "b.go:1"}}}
}

func TestBlindPairs(t *testing.T) {
	count := 0
	plan := func(b brief, seed int) ([]string, error) {
		count++
		data, _ := json.Marshal(b)
		for _, hidden := range []string{"answer.go", "merge-id", "parent-id", "guidance/runbook.md"} {
			if strings.Contains(string(data), hidden) {
				t.Fatalf("leaked %q", hidden)
			}
		}
		if seed != (count-1)/2 || b.Request != "list files" {
			t.Fatal(b, seed)
		}
		if len(b.Links) > 0 {
			if seed == 1 {
				return nil, context.DeadlineExceeded
			}
			return []string{"b.go", "c.go", "d.sql"}, nil
		}
		return []string{"a.go", "b.go", "c.go"}, nil
	}
	grade := func(base, merge string) ([]string, error) {
		if count != 6 || base != "parent-id" || merge != "merge-id" {
			t.Fatal("early or wrong answer key")
		}
		return []string{"b.go", "d.sql", "answer.go", "x_test.go", "notes.md"}, nil
	}
	r, err := runPair(plan, task{"merge-id", "list files"}, "parent-id", sample(), 3, grade)
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "better" || r.Complete != 2 || r.Means.Baseline.Recall != 0.5 || r.Means.WithGraph.Recall != 1 || r.Means.Uniform.Precision != 0.5 || r.Means.Uniform.Recall != 0.75 || len(r.Added) != 1 {
		t.Fatal(r)
	}
	if r.Trials[1].Baseline.Hits != nil || r.Trials[1].WithGraph.Failure != "timeout" {
		t.Fatal("scored incomplete pair")
	}
	summary := report{Trials: 3, Cases: []result{r, {Verdict: "unscored"}, {Verdict: "worse", Complete: 1, Means: &means{}}}}
	summary.summarize()
	if summary.Better != 1 || summary.Worse != 1 || summary.Complete != 2 || summary.Missing != 6 || summary.Macro.WithGraph.Recall != 0.5 {
		t.Fatal(summary)
	}
}

func TestRejectedPlannerOutputs(t *testing.T) {
	for _, files := range [][]string{{"a.go", "b.go"}, {"a.go", "a.go", "c.go"}, {"a.go", "b.go", "unknown"}} {
		plan := func(brief, int) ([]string, error) { return files, nil }
		r, err := runPair(plan, task{}, "", sample(), 1, func(string, string) ([]string, error) { return []string{"a.go"}, nil })
		if err != nil || r.Means != nil || r.Verdict != "unscored" {
			t.Fatal(err, r)
		}
		summary := report{Trials: 1, Cases: []result{r}}
		summary.summarize()
		if summary.Macro != nil || summary.Missing != 1 {
			t.Fatal(summary)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLocalPlannerProtocol(t *testing.T) {
	g := sample()
	good := `{"message":{"content":"{\"files\":[\"a.go\",\"b.go\",\"d.sql\"]}"},"done":true,"done_reason":"stop","prompt_eval_count":100}`
	for i, body := range []string{good, strings.Repeat(" ", 32769) + good, strings.Replace(good, "stop", "length", 1), strings.Replace(good, "100", "16384", 1), "{}"} {
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "http://127.0.0.1:11434/api/chat" || r.Method != "POST" || r.Header.Get("Authorization") != "" {
				return nil, errors.New("unexpected request")
			}
			var req struct {
				Model    string
				Messages []struct{ Role, Content string }
				Options  struct{ Seed int }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "demo" || req.Options.Seed != 2 || len(req.Messages) != 2 || !strings.Contains(req.Messages[1].Content, "GET /v1/files") {
				t.Fatal("invalid payload")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		files, err := chat("demo", client)(brief{"list files", g.Symbols, g.Links}, 2)
		if i == 0 && (err != nil || !reflect.DeepEqual(files, []string{"a.go", "b.go", "d.sql"})) {
			t.Fatal(err, files)
		}
		if i > 0 && err == nil {
			t.Fatal("expected invalid response", i)
		}
	}
}
