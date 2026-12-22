package engineering

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestIndexPhysicalCitationsAndScope(t *testing.T) {
	files := map[string]string{
		"http.go": `package main
//line fake.go:150
func api(){
 handle("POST /v1/questions", ask)
 save()
 token:="NEVER_EMIT"
 _=token
}
func shadow(){save:=func(){};save()}
//go:embed guidance/runbook.md
var help string`,
		"ask.go": `package main
func ask(){
 _="SELECT * FROM facts WHERE id='SECRET'"
}
func save(){}`,
		"schema.sql":          "-- reviewed\nCREATE TABLE facts(x);",
		"guidance/runbook.md": "PRIVATE",
		"ask_test.go":         "bad input",
		"nested/tools.go":     "bad input",
		"state/config.json":   "PRIVATE",
	}
	g, err := index(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []link{
		{"http.go", "ask.go", "route", "POST /v1/questions → ask", "http.go:4", "ask.go:2"},
		{"http.go", "ask.go", "call", "save", "http.go:5", "ask.go:5"},
		{"http.go", "guidance/runbook.md", "embed", "guidance/runbook.md", "http.go:10", "guidance/runbook.md:1"},
		{"ask.go", "schema.sql", "sql", "facts", "ask.go:3", "schema.sql:2"},
	} {
		if !slices.Contains(g.Links, want) {
			t.Errorf("missing %v in %v", want, g.Links)
		}
	}
	if len(g.Links) != 4 || len(g.Symbols) != 4 {
		t.Fatal(g)
	}
	spec, err := g.spec(strings.Repeat("b", 40))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := emit(&b, spec); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PRIVATE", "SECRET", "NEVER_EMIT", "state/", "ask_test", "nested/", "fake.go"} {
		if strings.Contains(b.String(), secret) {
			t.Fatalf("unexpected output %s", secret)
		}
	}
	again, err := index(files)
	if err != nil || !reflect.DeepEqual(g, again) {
		t.Fatal("unstable graph")
	}
	files["ask.go"] = "package main"
	if verifyLinks(g, files) == nil {
		t.Fatal("accepted stale references")
	}
}

func TestRejectUnsupportedInputs(t *testing.T) {
	if err := Map(io.Discard, "HEAD~1"); err == nil {
		t.Error("allowed symbolic revision")
	}
	if _, err := parent("--all"); err == nil {
		t.Error("accepted flag")
	}
	if _, err := index(map[string]string{"http.go": "broken"}); err == nil {
		t.Error("ignored parse failure")
	}
	if _, err := (graph{Symbols: map[string][]string{"a_sql.go": {}, "a.sql": {}}}).spec(strings.Repeat("a", 40)); err == nil {
		t.Error("duplicate id")
	}
	if err := Replay(io.Discard, "not a model"); err == nil {
		t.Error("invalid model")
	}
}

func TestRealHistory(t *testing.T) {
	// Full checkout is required by the studio gate. Source archives can still
	// run all fixture tests and build the service.
	t.Chdir("../..")
	history, err := git("rev-parse", "--is-shallow-repository")
	if err != nil || history != "false\n" {
		t.Skip("requires a full checkout")
	}
	var cases []task
	if err := json.Unmarshal(corpus, &cases); err != nil || len(cases) < 4 {
		t.Fatal("invalid corpus")
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.Merge] || !revision.MatchString(c.Merge) || strings.ContainsAny(c.Request, "/\n`") || strings.Contains(c.Request, ".go") || strings.Contains(c.Request, ".sql") || strings.TrimSpace(c.Request) == "" {
			t.Fatal("review replay inputs", c)
		}
		seen[c.Merge] = true
	}
	var out bytes.Buffer
	if err := Replay(&out, ""); err != nil {
		t.Fatal(err)
	}
	var report report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Missing != 0 || report.Complete != len(cases) {
		t.Fatal(out.String())
	}
	first := report.Cases[0]
	if first.Parent != "73fcdeec8524824119ed1e5e267d388d9f8f76d4" || !slices.Contains(first.Added, "analytics.go") || first.Candidates != 6 {
		t.Fatal(first)
	}
	out.Reset()
	if err := Map(&out, first.Parent); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "analytics.go") || strings.Contains(out.String(), "guidance/") {
		t.Error("future content in first snapshot")
	}
}
