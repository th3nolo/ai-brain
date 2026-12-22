package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fixture struct {
	t       *testing.T
	path    string
	db      *sql.DB
	handler http.Handler
	keys    map[string]string
}

func (f *fixture) open() {
	db, err := openDB(f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	f.db = db
	f.handler = api(db)
}

func (f *fixture) cli(args ...string) string {
	f.t.Helper()
	result, err := manage(f.db, args, defaultTTL)
	if err != nil {
		f.t.Fatal(err)
	}
	return result
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, path: filepath.Join(privateDir(t), "wall.db"), keys: make(map[string]string)}
	f.open()
	t.Cleanup(func() { f.db.Close() })
	for _, id := range []string{"maya", "leo", "nora", "owen"} {
		op := "add"
		if id == "owen" {
			op = "add-admin"
		}
		f.keys[id] = f.cli(op, id, id+"@firm.example")
	}
	f.cli("team", "deal", "leo", "owen")
	f.call("owen", "PUT", "/matters/A", `{"client":"Northstar","name":"Deal"}`, 200)
	f.call("owen", "PUT", "/matters/B", `{"client":"Redwood","name":"Merger"}`, 200)
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"include","emails":["maya@firm.example","leo@firm.example","nora@firm.example"],"expected_version":0}`, 200)
	f.call("owen", "PUT", "/matters/B/wall", `{"mode":"exclude","emails":["leo@firm.example"],"expected_version":0}`, 200)
	return f
}

func (f *fixture) do(user, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Demo-User", "maya") // ignored, including when the bearer is missing
	if token := f.keys[user]; token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	return w
}

func (f *fixture) call(user, method, path, body string, status int) string {
	f.t.Helper()
	w := f.do(user, method, path, body)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		f.t.Fatalf("%s %s as %s: got %d %s, expected %d", method, path, user, w.Code, w.Body, status)
	}
	return strings.TrimSpace(w.Body.String())
}

func (f *fixture) create(kind, matter string, restricted bool, sources ...string) string {
	f.t.Helper()
	in := map[string]any{"title": "title-" + matter, "matter": matter, "kind": kind, "restricted": restricted}
	if kind != "project" {
		in["body"] = "review " + strings.Repeat("review ", map[string]int{"B": 5}[matter]) + "content-" + matter
	}
	if len(sources) > 0 {
		in["sources"] = sources
	}
	body, _ := json.Marshal(in)
	var result struct{ ID string }
	response := f.call("maya", "POST", "/resources", string(body), 200)
	if err := json.Unmarshal([]byte(response), &result); err != nil || result.ID == "" {
		f.t.Fatal(response)
	}
	return result.ID
}

func (f *fixture) group(id string) string {
	f.t.Helper()
	path := "/resources/" + id
	f.call("maya", "PUT", path+"/shares/team/deal", "", 200)
	return path
}

func TestIdentityAndTokenRotation(t *testing.T) {
	f := setup(t)
	f.call("", "GET", "/matters", "", 401)
	next := f.cli("rotate", "maya")
	f.call("maya", "GET", "/matters", "", 401)
	f.keys["maya"] = next
	f.call("maya", "GET", "/matters", "", 200)
	f.cli("disable", "maya")
	f.call("maya", "GET", "/matters", "", 401)
	f.call("leo", "GET", "/audit", "", 403)
	f.call("leo", "PUT", "/matters/A/wall", "{}", 403)
	f.call("leo", "GET", "/matters/A/wall", "", 403)
	info, err := os.Stat(f.path)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("database must be private")
	}
}

func TestAdminDiscoveryDoesNotGrantContent(t *testing.T) {
	f := setup(t)
	path := f.group(f.create("file", "A", false))
	if got := f.call("leo", "GET", "/matters?q=redwood", "", 200); got != "[]" {
		t.Fatal(got)
	}
	if got := f.call("owen", "GET", "/matters?q=northstar", "", 200); !strings.Contains(got, "Northstar") {
		t.Fatal(got)
	}
	missing := f.call("leo", "GET", "/resources/unknown", "", 404)
	for _, reader := range []string{"owen", "nora"} {
		if got := f.call(reader, "GET", path, "", 404); got != missing {
			t.Fatal(got)
		}
		if got := f.call(reader, "GET", "/resources", "", 200); got != "[]" {
			t.Fatal(got)
		}
	}
	f.call("leo", "GET", path, "", 200)
	f.cli("team", "deal", "owen")
	f.call("leo", "GET", path, "", 404)
}

func TestShareAndRevokeAfterRestart(t *testing.T) {
	f := setup(t)
	file := f.create("file", "B", false)
	path := f.group(f.create("chat", "A", false, file))
	f.call("maya", "DELETE", path+"/sources/"+file, "", 200)
	f.call("leo", "GET", path, "", 404)
	denied := f.call("maya", "PUT", path+"/shares/user/leo", "", 403)
	if strings.Contains(denied, "Redwood") || strings.Contains(denied, file) {
		t.Fatal(denied)
	}
	f.call("maya", "PUT", path+"/shares/user/nora", "", 200)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	f.call("leo", "GET", path, "", 404)
	f.call("nora", "GET", path, "", 200)
	f.call("nora", "DELETE", path+"/shares/team/deal", "", 404)
	f.call("owen", "PUT", "/matters/B/wall", `{"mode":"exclude","emails":["nora@firm.example"],"expected_version":1}`, 200)
	f.call("nora", "GET", path, "", 404)
	f.call("leo", "GET", path, "", 200)
	f.call("maya", "DELETE", path+"/shares/team/deal", "", 200)
	f.call("leo", "GET", path, "", 404)
	got := f.call("owen", "GET", "/audit", "", 200)
	if !strings.Contains(got, "wall.sync") || !strings.Contains(got, "detach") || strings.Contains(got, "content-") || strings.Contains(got, f.keys["maya"]) {
		t.Fatal("incorrect audit history")
	}
}

func TestProjectLineage(t *testing.T) {
	for _, later := range []bool{false, true} {
		t.Run(fmt.Sprintf("file_added_later=%t", later), func(t *testing.T) {
			f := setup(t)
			b := f.create("file", "B", false)
			project := f.create("project", "A", false)
			link := "/resources/" + project + "/sources/" + b
			if !later {
				f.call("maya", "PUT", link, "", 200)
			}
			chat := f.group(f.create("chat", "A", false, project))
			if later {
				f.call("leo", "GET", chat, "", 200)
				f.call("maya", "PUT", link, "", 200)
			}
			f.call("leo", "GET", chat, "", 404)
			f.call("maya", "DELETE", link, "", 200)
			f.call("maya", "DELETE", chat+"/sources/"+project, "", 200)
			f.call("leo", "GET", chat, "", 404)
		})
	}
}

func TestFilteredRestrictedAndRetrieval(t *testing.T) {
	f := setup(t)
	a, b := f.create("file", "A", false), f.create("file", "B", false)
	f.group(a)
	f.group(b)
	project := f.group(f.create("project", "A", false, a, b))
	strict := f.group(f.create("project", "A", true, a, b))
	got := f.call("leo", "GET", project, "", 200)
	if strings.Contains(got, b) || !strings.Contains(got, a) {
		t.Fatal(got)
	}
	f.call("leo", "GET", strict, "", 404)
	f.call("leo", "GET", strict+"/context?q=review", "", 404)
	q := project + "/context?q=review&limit=1"
	if got = f.call("maya", "GET", q, "", 200); !strings.Contains(got, b) {
		t.Fatal(got)
	}
	if got = f.call("leo", "GET", q, "", 200); !strings.Contains(got, a) || strings.Contains(got, b) {
		t.Fatal(got)
	}
	f.call("maya", "DELETE", "/resources/"+a+"/shares/team/deal", "", 200)
	if got = f.call("leo", "GET", q, "", 200); got != "[]" {
		t.Fatal(got)
	}
}

func TestPolicyImportFailsClosed(t *testing.T) {
	f := setup(t)
	f.call("owen", "PUT", "/matters/C", `{"client":"Firm","name":"Library"}`, 200)
	f.call("maya", "POST", "/resources", `{"kind":"chat","title":"pending","matter":"C"}`, 404)
	f.call("owen", "PUT", "/matters/B", `{"client":"Firm","name":"Renamed"}`, 200)
	f.call("owen", "PUT", "/matters/B/wall", `{"mode":"exclude","emails":["missing@firm.example"],"expected_version":1}`, 422)
	if got := f.call("leo", "GET", "/matters?q=renamed", "", 200); got != "[]" {
		t.Fatal(got)
	}
	got := f.call("owen", "PUT", "/matters/B/wall", `{"mode":"include","emails":["missing@firm.example"," MAYA@FIRM.EXAMPLE "],"expected_version":1}`, 200)
	if !strings.Contains(got, `"omitted":1`) || !strings.Contains(got, `"members":["maya"]`) {
		t.Fatal(got)
	}
	f.call("owen", "PUT", "/matters/C/wall", `{"mode":"open","emails":[],"expected_version":0}`, 200)
	f.create("file", "C", false)
}

func TestInputAndRollback(t *testing.T) {
	f := setup(t)
	for _, body := range []string{
		`{"mode":"open","mode":"exclude","emails":[],"expected_version":1}`,
		`{"mode":"open","expected_version":1}`,
		`{"mode":"open","emails":null,"expected_version":1}`,
		`{"mode":"open","emails":[],"expected_version":1,"admin":true}`,
		`{"mode":"open","emails":[],"expected_version":1}{}`,
	} {
		f.call("owen", "PUT", "/matters/B/wall", body, 400)
	}
	f.call("maya", "POST", "/resources", strings.Repeat("x", 256<<10+1), 413)
	f.call("maya", "POST", "/resources", `{"kind":"chat","title":"rollback","matter":"A","sources":["unknown"]}`, 404)
	if got := f.call("maya", "GET", "/resources", "", 200); got != "[]" {
		t.Fatal(got)
	}
	// Failure writing the audit event must roll the policy change back too.
	if _, err := f.db.Exec(`CREATE TRIGGER stop_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT,'full'); END`); err != nil {
		t.Fatal(err)
	}
	f.call("owen", "PUT", "/matters/B/wall", `{"mode":"open","emails":[],"expected_version":1}`, 503)
	f.call("owen", "GET", "/matters/B/wall", "", 503)
	if _, err := f.db.Exec("DROP TRIGGER stop_audit"); err != nil {
		t.Fatal(err)
	}
	got := f.call("owen", "GET", "/matters/B/wall", "", 200)
	if !strings.Contains(got, `"version":1`) || !strings.Contains(got, `"leo"`) {
		t.Fatal(got)
	}
}

func TestConcurrentPolicyUpdates(t *testing.T) {
	f := setup(t)
	const count = 12
	results := make(chan int, count)
	for range count {
		go func() {
			results <- f.do("owen", "PUT", "/matters/A/wall", `{"mode":"open","emails":[],"expected_version":1}`).Code
		}()
	}
	statuses := map[int]int{}
	for range count {
		statuses[<-results]++
	}
	if statuses[200] != 1 || statuses[409] != count-1 {
		t.Fatal(statuses)
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}
