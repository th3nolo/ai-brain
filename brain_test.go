package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const publishPath = "/brain/spaces/ops/sources/wiki/rollbacks"
const questionText = "Who approves Atlas rollbacks?"
const reviewedText = "The incident commander approves Atlas rollbacks."

func brainJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
func brainRead[T any](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func brainFixture(t *testing.T) (*fixture, documentEvent, string) {
	t.Helper()
	f := setup(t)
	f.cli("team", "operations", "maya", "leo")
	f.call("owen", "PUT", "/brain/spaces/ops", `{"team":"operations","name":"Platform","steward":"maya","expected_version":0}`, 200)
	d := documentEvent{Revision: 1, Kind: "runbook", Link: "https://kb.example/atlas", Title: "Operations handbook", Body: "Other projects.\n\n" + reviewedText, Expires: time.Now().Unix() + 3600}
	id := brainRead[struct{ ID string }](t, f.call("maya", "PUT", publishPath, brainJSON(d), 200)).ID
	if id == "" {
		t.Fatal("missing source id")
	}
	return f, d, id
}
func researchAs(f *fixture, who string, in brainQuery) brief {
	f.t.Helper()
	return brainRead[brief](f.t, f.call(who, "POST", "/brain/research", brainJSON(in), 200))
}
func nominateBrain(f *fixture, id string, answer string) string {
	f.t.Helper()
	body := brainJSON(brainProposal{id, 1, 2, questionText, answer})
	return brainRead[struct{ ID string }](f.t, f.call("leo", "POST", "/brain/memories", body, 200)).ID
}
func approveBrain(f *fixture, key string) {
	f.t.Helper()
	f.call("maya", "PUT", "/brain/memories/"+key, `{"state":"approved","revision":1}`, 200)
}

func TestBrainLifecycle(t *testing.T) {
	f, d, id := brainFixture(t)
	q := brainQuery{Question: questionText}
	doc := "/brain/sources/" + id
	for _, user := range []string{"owen", "nora"} {
		f.call(user, "GET", doc, "", 404)
		v := researchAs(f, user, q)
		if v.Status != "insufficient" || len(v.Evidence) > 0 {
			t.Fatal(v)
		}
	}
	f.call("leo", "PUT", publishPath, brainJSON(d), 404)
	v := researchAs(f, "leo", q)
	if v.Status != "evidence" || len(v.Evidence) != 1 || v.Evidence[0].Source != id || v.Evidence[0].Ordinal != 2 || v.Evidence[0].Text != reviewedText || v.Evidence[0].Matches != 3 {
		t.Fatal(v)
	}
	if !strings.Contains(f.call("leo", "GET", doc, "", 200), reviewedText) {
		t.Fatal("no source")
	}
	a := nominateBrain(f, id, reviewedText)
	if v := researchAs(f, "leo", q); v.Status != "evidence" || v.Answer != "" {
		t.Fatal(v)
	}
	f.call("leo", "GET", "/brain/spaces/ops/reviews", "", 404)
	if !strings.Contains(f.call("maya", "GET", "/brain/spaces/ops/reviews", "", 200), a) {
		t.Fatal(a)
	}
	f.call("leo", "PUT", "/brain/memories/"+a, `{"state":"approved","revision":1}`, 404)
	approveBrain(f, a)
	if v := researchAs(f, "leo", q); v.Status != "reviewed" || v.Answer != reviewedText || v.Evidence[0].Reviewer != "maya" {
		t.Fatal(v)
	}
	if v := researchAs(f, "leo", brainQuery{Question: "Who never approves Atlas rollbacks?"}); v.Answer != "" {
		t.Fatal("negation inherited a review")
	}
	q.IfSnapshot = v.Snapshot
	f.call("leo", "POST", "/brain/research", brainJSON(q), 409)
	q.IfSnapshot = ""
	v = researchAs(f, "leo", q)
	if !strings.Contains(f.call("maya", "PUT", publishPath, brainJSON(d), 200), `"replayed":true`) {
		t.Fatal("idempotency")
	}
	if researchAs(f, "leo", q).Snapshot != v.Snapshot {
		t.Fatal("replay changed data")
	}
	d.Body = "Updated operation."
	f.call("maya", "PUT", publishPath, brainJSON(d), 409)
	d.Revision = 2
	f.call("maya", "PUT", publishPath, brainJSON(d), 200)
	if v := researchAs(f, "leo", q); v.Status != "insufficient" {
		t.Fatal(v)
	}
	f.call("maya", "PUT", "/brain/memories/"+a, `{"state":"retired","revision":1}`, 404)
	f.call("maya", "PUT", publishPath, `{"withdraw":true,"revision":3}`, 200)
	f.call("maya", "PUT", publishPath, brainJSON(d), 409)
	f.call("leo", "GET", doc, "", 404)
	for _, table := range []string{"brain_terms", "brain_memories", "brain_passages"} {
		var n int
		if err := f.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
	var n int
	if err := f.db.QueryRow("SELECT count(*) FROM audit WHERE instr(detail,'Atlas')>0").Scan(&n); err != nil || n != 0 {
		t.Fatal("content in audit", n, err)
	}
}

func TestBrainConflict(t *testing.T) {
	f, d, id := brainFixture(t)
	approveBrain(f, nominateBrain(f, id, reviewedText))
	d.Body = "Contradictory policy.\n\nOnly the release manager approves Atlas rollbacks."
	id2 := brainRead[struct{ ID string }](t, f.call("maya", "PUT", "/brain/spaces/ops/sources/handbook/policy", brainJSON(d), 200)).ID
	key := nominateBrain(f, id2, "Ask the release manager.")
	approveBrain(f, key)
	for _, limit := range []int{1, 2, 5} {
		v := researchAs(f, "leo", brainQuery{Question: questionText, Limit: limit})
		if v.Status != "clarify" || v.Answer != "" || v.Truncated != (limit == 1) {
			t.Fatal(v)
		}
	}
	f.call("maya", "PUT", "/brain/memories/"+key, `{"state":"retired","revision":1}`, 200)
	if v := researchAs(f, "leo", brainQuery{Question: questionText}); v.Answer != reviewedText {
		t.Fatal(v)
	}
}

func TestBrainAuthorizations(t *testing.T) {
	f, d, id := brainFixture(t)
	q := brainQuery{Question: questionText, Limit: 1}
	got := researchAs(f, "leo", q)
	f.cli("team", "restricted", "maya", "nora")
	f.call("owen", "PUT", "/brain/spaces/private", `{"team":"restricted","name":"Finance","steward":"maya","expected_version":0}`, 200)
	d.Title = "Atlas rollbacks approves private payroll"
	for i := range 12 {
		f.call("maya", "PUT", fmt.Sprintf("/brain/spaces/private/sources/hr/record%d", i), brainJSON(d), 200)
	}
	if v := researchAs(f, "leo", q); v.Snapshot != got.Snapshot || v.Evidence[0].Source != id {
		t.Fatal(v)
	}
	if v := researchAs(f, "leo", brainQuery{Question: questionText, Kind: "ticket"}); len(v.Evidence) != 0 {
		t.Fatal(v)
	}
	f.cli("team", "operations", "maya")
	q.IfSnapshot = got.Snapshot
	f.call("leo", "POST", "/brain/research", brainJSON(q), 409)
	f.call("leo", "GET", "/brain/sources/"+id, "", 404)
	if _, err := f.db.Exec("UPDATE brain_sources SET expires=unixepoch()"); err != nil {
		t.Fatal(err)
	}
	if v := researchAs(f, "maya", brainQuery{Question: questionText}); v.Status != "insufficient" {
		t.Fatal(v)
	}
}

func TestBrainValidation(t *testing.T) {
	f, d, _ := brainFixture(t)
	d.Revision = 2
	d.Body = strings.Repeat("body\n\n", 129)
	f.call("maya", "PUT", publishPath, brainJSON(d), 400)
	if v := researchAs(f, "leo", brainQuery{Question: questionText}); len(v.Evidence) != 1 {
		t.Fatal("failed edit lost source")
	}
	d.Body = strings.Repeat("🔥界", 400)
	for _, p := range paragraphs(d.Body) {
		if !utf8.ValidString(p) || len(p) > 1200 {
			t.Fatal("split unicode")
		}
	}
	for _, s := range []string{"http://example.test", "https://name:secret@example.test/", "https://test.example/?token=secret", "javascript:alert(1)"} {
		d.Link = s
		f.call("maya", "PUT", publishPath, brainJSON(d), 400)
	}
	for _, s := range []string{`{}`, `{"question":"q","question":"r"}`, `{"question":"q","limit":12}`, `{"question":"q","kind":"hacked"}`, `{"question":"q","space":"../y"}`} {
		f.call("leo", "POST", "/brain/research", s, 400)
	}
}

func TestBrainSelectionAndRevocation(t *testing.T) {
	f, _, _ := brainFixture(t)
	a := analyst{base: "http://wallcheck.local/v1/brain", token: f.keys["leo"], client: &http.Client{}, brain: true, model: "local"}
	selection := `{"passages":[1]}`
	revoke := false
	a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Path == "/api/chat" {
			b, _ := io.ReadAll(r.Body)
			if r.URL.Host != "127.0.0.1:11434" || r.Header.Get("Authorization") != "" || !strings.Contains(string(b), reviewedText) {
				t.Fatal("model boundary")
			}
			for _, secret := range []string{a.token, "https://kb.example", "maya", "leo@firm.example"} {
				if strings.Contains(string(b), secret) {
					t.Fatal("overshared model context")
				}
			}
			if revoke {
				f.cli("team", "operations", "maya")
			}
			json.NewEncoder(w).Encode(map[string]any{"done": true, "message": map[string]string{"content": selection}})
		} else {
			if r.URL.Path != "/v1/brain/research" {
				t.Fatal(r.URL)
			}
			f.handler.ServeHTTP(w, r)
		}
		return w.Result(), nil
	})
	q := brainQuery{Question: questionText}
	if v, err := a.investigate(q); err != nil || v.Status != "extractive" || len(v.Highlights) != 1 || v.Highlights[0].Text != reviewedText {
		t.Fatal(v, err)
	}
	for _, response := range []string{`{"passages":[0]}`, `{"passages":[1,1]}`, `{"answer":"made up"}`, `{"passages":[99]}`} {
		selection = response
		if v, err := a.investigate(q); err == nil || len(v.Evidence) > 0 {
			t.Fatal(response, v, err)
		}
	}
	selection = `{"passages":[]}`
	if v, err := a.investigate(q); err != nil || v.Status != "insufficient" {
		t.Fatal(v, err)
	}
	selection = `{"passages":[1]}`
	revoke = true
	if v, err := a.investigate(q); err == nil || len(v.Evidence) != 0 || v.Answer != "" {
		t.Fatal(v, err)
	}
}

func TestBrainMCP(t *testing.T) {
	f, _, _ := brainFixture(t)
	a := analyst{base: "http://wallcheck.local/v1/brain", token: f.keys["leo"], client: &http.Client{}, brain: true}
	calls := 0
	a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Path != "/v1/brain/research" {
			t.Fatal(r.URL)
		}
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	input := initTool + `{"jsonrpc":"2.0","method":"tools/list","id":1}
{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"company_research","arguments":{"question":"Atlas"}}}
{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"wallcheck_preview","arguments":{"question":"Atlas"}}}
`
	var output bytes.Buffer
	if err := serveTools(a, strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || !strings.Contains(output.String(), reviewedText) || !strings.Contains(output.String(), "company_research") || !strings.Contains(output.String(), "-32602") || strings.Contains(output.String(), "wallcheck_preview") {
		t.Fatal(output.String())
	}
}
