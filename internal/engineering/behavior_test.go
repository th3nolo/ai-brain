package engineering

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestBehaviorContractsAndRedaction(t *testing.T) {
	files := map[string]string{
		"access.go":       "package main\nfunc allowed(shared, member bool) bool { if !member { return false }; return shared }\n",
		"access_test.go":  "package main\n//line injected.go:200\nfunc TestAccess(t *testing.T){\n want := shared && member\n if allowed(true,false) != want { t.Fatal(\"sensitive comment\") }\n f.call(\"secret-user\", \"POST\", \"/matters/private-id?key=keyvalue\", \"private body\", 403)\n}\n",
		"data.sql":        "private schema",
		"ignored/path.go": "package other",
	}
	index, err := behavioralIndex(strings.Repeat("a", 40), files)
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Facts) != 4 || index.Symbols["access.go#allowed"] != 2 {
		t.Fatalf("%+v", index)
	}
	for i, fact := range index.Facts {
		if fact.ID != i || fact.Line > 8 || fact.End < fact.Line {
			t.Fatal(fact)
		}
		if fact.Kind == "assertion" && !strings.Contains(fact.Text, "HTTP") && (len(fact.Links) != 1 || fact.Links[0] != "access.go#allowed") {
			t.Fatal(fact)
		}
	}
	data, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"sensitive", "secret-user", "private", "keyvalue", "injected.go", "ignored"} {
		if bytes.Contains(data, []byte(bad)) {
			t.Fatalf("leaked %q", bad)
		}
	}
	if !strings.Contains(string(data), "POST matters expects HTTP 403") {
		t.Fatal(string(data))
	}
	next, err := behavioralIndex(index.Revision, files)
	if err != nil {
		t.Fatal(err)
	}
	repeated, _ := json.Marshal(next)
	if !bytes.Equal(data, repeated) {
		t.Fatal("unstable graph")
	}
}
func TestBehaviorIsOptIn(t *testing.T) {
	files := map[string]string{"core.go": "package main\nfunc process(){}", "core_test.go": "not valid"}
	g, err := index(files)
	if err != nil || g.Behavior != nil {
		t.Fatal(err)
	}
	if _, err := behavioralIndex(strings.Repeat("a", 40), files); err == nil {
		t.Fatal("accepted malformed tests")
	}
	if err := ExportMap(&bytes.Buffer{}, "bad", true); err == nil {
		t.Fatal("accepted an unpinned expression")
	}
}

func TestBehaviorLiteralRouteLink(t *testing.T) {
	routes := []link{{Kind: "route", To: "resources.go", Subject: "GET /v1/resources/{id} → getResource"}}
	if got := routeEvidence("GET", "/resources/123?client=secret", routes); got != "resources.go#getResource" {
		t.Fatal(got)
	}
	for _, target := range []string{"", "/resources", "/resources/", "/resources/%2f", "/resources/foo/bar"} {
		if got := routeEvidence("GET", target, routes); got != "" {
			t.Fatal(target, got)
		}
	}
	routes = append(routes, link{Kind: "route", To: "resources.go", Subject: "GET /v1/resources/summary → list"})
	if got := routeEvidence("GET", "/resources/summary", routes); got != "" {
		t.Fatal("ambiguous route", got)
	}
}

func TestContractBinding(t *testing.T) {
	const body = `package main
 import "testing"
 func TestAccess(t *testing.T) {
 f.call("hidden-user", "GET", "/matters/private-id", "", 200)
 f.call("hidden-user", "GET", "/matters/private-id", "", 403)
 }
 func Testhelper(t *testing.T) { f.call("", "GET", "/matters", "", 403) }
 func TestWrong(o *other.T) { f.call("", "GET", "/matters", "", 403) }
 func (x helper) TestMethod(t *testing.T) { f.call("", "GET", "/matters", "", 403) }
 `
	build := func(source string) *behaviorIndex {
		result, err := behavioralIndex(strings.Repeat("b", 40), map[string]string{"pin_test.go": source})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Contracts) != 1 {
			t.Fatalf("contracts: %+v", result.Contracts)
		}
		return result
	}
	g := build(body)
	next := build(body + "\n")
	for id, c := range g.Contracts {
		if next.Contracts[id] != nil || len(id) != 13 || c.SHA != g.Digests["pin_test.go"] || len(c.SHA) != 64 || c.Name != "TestAccess" || len(c.Rules) != 2 || c.Rules[0].Kind != "invariant" || c.Rules[1].Kind != "counterexample" {
			t.Fatalf("%s: %+v", id, c)
		}
		for _, f := range g.Facts {
			if f.Owner != "TestAccess" {
				if f.Contract != "" || f.Rule != nil {
					t.Errorf("unexpected link: %+v", f)
				}
				continue
			}
			if f.Contract != id || f.Rule == nil || c.Rules[*f.Rule].Line != f.Line || c.Rules[*f.Rule].Expectation != f.Text {
				t.Errorf("unbound rule: %+v", f)
			}
		}
	}
}
