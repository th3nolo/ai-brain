package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const initTool = `{"jsonrpc":"2.0","method":"initialize","id":0,"params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`

func TestKnowledgeTools(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("effort", true)
	paths := []string{}
	a := analyst{base: "http://wallcheck.local/v1/analytics", token: f.keys["leo"], client: &http.Client{}}
	a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "wallcheck.local" || r.Method != "POST" {
			t.Fatal("unexpected outbound operation")
		}
		paths = append(paths, r.URL.Path)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w.Result(), nil
	})
	var output bytes.Buffer
	raw := `{"jsonrpc":"2.0","method":"tools/list","id":-1}
` + initTool + `{"jsonrpc":"2.0","method":"tools/list","id":"ids"}
{"jsonrpc":"2.0","method":"tools/call","id":1,"params":{"name":"wallcheck_evidence","arguments":{"question":"Split effort quarterly","group":"quarter"}}}
{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"wallcheck_preview","arguments":{"question":"Show quarterly effort"}}}
{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"wallcheck_query","arguments":{"question":"Show quarterly effort"}}}
{"jsonrpc":"2.0","method":"tools/call","id":4,"params":{"name":"wallcheck_preview","arguments":{"question":"Show quarterly effort","sql":"SELECT COUNT(*) FROM inventory"}}}
{"jsonrpc":"2.0","method":"tools/call","id":5,"params":{"name":"wallcheck_preview","arguments":{"question":"How many files","question":"Show quarterly effort"}}}
{"jsonrpc":"2.0","method":"tools/call","id":6,"params":{"name":"wallcheck_evidence","arguments":{"question":"Show quarterly effort","actor":"maya"}}}
{"jsonrpc":"2.0","method":"ping","id":7}
`
	if err := serveTools(a, strings.NewReader(raw), &output); err != nil {
		t.Fatal(err)
	}
	if strings.Join(paths, ",") != "/v1/analytics/knowledge,/v1/analytics/plan" {
		t.Fatal(paths)
	}
	for _, key := range []string{a.token, "source_generation", "steward", "query_id", "snapshot", "\"rows\""} {
		if strings.Contains(output.String(), key) {
			t.Fatal("unexpected tool field", key)
		}
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	expect := []string{"Initialize first", "protocolVersion", "inputSchema", "effort-quarter", "logged_minutes", "Unknown tool", "isError", "isError", "isError", "\"result\":{}"}
	if len(lines) != len(expect) {
		t.Fatal(len(lines))
	}
	for n, line := range lines {
		if !json.Valid([]byte(line)) || !strings.Contains(line, expect[n]) {
			t.Fatal(n, line)
		}
	}
	if err := serveTools(a, strings.NewReader(strings.Repeat("a", 40<<10)), &output); err == nil {
		t.Fatal("unbounded input")
	}
}

func TestKnowledgeToolToken(t *testing.T) {
	name := filepath.Join(privateDir(t), "fixture.token")
	const key = "0123456789abcdef"
	value := strings.Repeat(key, 4)
	if err := os.WriteFile(name, []byte(value+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := toolToken(name); err != nil || got != value {
		t.Fatal("private token refused")
	}
	if err := os.Symlink(name, name+".link"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", name + ".link", "relative.token"} {
		if _, err := toolToken(path); err == nil {
			t.Fatal("accepted", path)
		}
	}
	if err := os.Chmod(name, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := toolToken(name); err == nil {
		t.Fatal("readable token accepted")
	}
}
