package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	catalogPath  = "/analytics/catalog"
	queryPath    = "/analytics/query"
	reportsPath  = "/analytics/reports"
	minutesQuery = `{"question":"Total minutes by matter?"}`
)

func (f *fixture) review(name string, fields ...string) {
	f.t.Helper()
	data, _ := json.Marshal(map[string]any{"expected_version": 0, "columns": fields})
	f.call("owen", "PUT", catalogPath+"/"+name, string(data), 200)
}

func (f *fixture) grant(name, person string, pii bool) {
	f.t.Helper()
	f.call("owen", "PUT", "/analytics/grants/"+name+"/"+person,
		fmt.Sprintf(`{"ttl_seconds":600,"version":1,"pii":%t}`, pii), 200)
}

func (f *fixture) results(person, path, body string) queryResult {
	f.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	response := f.call(person, method, path, body, 200)
	var result queryResult
	if err := json.Unmarshal([]byte(response), &result); err != nil {
		f.t.Fatal(err)
	}
	return result
}

func (f *fixture) minutes(id string, minutes int) {
	f.t.Helper()
	f.call("maya", "PUT", "/resources/"+id+"/events/log1", fmt.Sprintf(`{"day":"2026-06-01","minutes":%d}`, minutes), 200)
}

func TestUpgradePreservesWallsAndStartsClosed(t *testing.T) {
	path := filepath.Join(privateDir(t), "before.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("a", 64)
	digest := sha256.Sum256([]byte(token))
	_, err = db.Exec("INSERT INTO people VALUES('reader','reader@firm.example',0,?)", digest[:])
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO matters VALUES ('A','Test','Existing','');
  INSERT INTO walls VALUES ('A','open',1);
  INSERT INTO resources VALUES ('before','reader','A','chat','Old','Old answer',0);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, path: path, keys: map[string]string{"reader": token}}
	for range 2 {
		f.open()
		f.call("reader", "GET", "/resources/before", "", 200)
		f.call("reader", "POST", queryPath, `{"question":"count resources"}`, 403)
		if err = f.db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultClosedAndFieldReview(t *testing.T) {
	f := setup(t)
	if got := f.call("maya", "GET", catalogPath+"?q=email", "", 200); got != "[]" {
		t.Fatal(got)
	}
	if got := f.call("owen", "GET", catalogPath+"?q=email", "", 200); !strings.Contains(got, `"sensitive":true`) {
		t.Fatal(got)
	}
	f.call("maya", "PUT", catalogPath+"/inventory", "{}", 403)
	f.call("owen", "POST", queryPath, `{"question":"count files"}`, 403)
	f.call("owen", "PUT", "/analytics/grants/inventory/maya", `{"version":1,"ttl_seconds":60}`, 409)
	f.review("inventory", "matter")
	f.grant("inventory", "maya", false)
	f.call("maya", "POST", queryPath, `{"question":"count resources by matter"}`, 200)
	// A filter is a data access too, even if its column is not projected.
	f.call("maya", "POST", queryPath, `{"question":"count files"}`, 403)
	f.call("maya", "POST", queryPath, `{"sql":"SELECT owner_email, COUNT(*) FROM inventory GROUP BY owner_email"}`, 403)
	f.call("owen", "PUT", catalogPath+"/inventory", `{"expected_version":0,"columns":["kind"]}`, 409)
	f.call("owen", "PUT", catalogPath+"/inventory", `{"expected_version":1,"columns":["digest"]}`, 400)
	f.call("owen", "PUT", catalogPath+"/inventory", `{"expected_version":1,"columns":["matter","kind"]}`, 200)
	f.call("maya", "POST", queryPath, `{"question":"count resources by matter"}`, 403)
	f.call("owen", "PUT", "/analytics/grants/inventory/maya", `{"version":1,"ttl_seconds":60}`, 409)
}

func TestEventReplayAndInheritedClearance(t *testing.T) {
	f := setup(t)
	f.review("worklog", "kind", "matter", "minutes", "day")
	f.grant("worklog", "leo", false)
	f.grant("worklog", "maya", false)
	a := f.create("file", "A", false)
	b := f.create("file", "B", false)
	chat := f.create("chat", "A", false, b)
	f.group(a)
	path := f.group(chat)
	f.call("maya", "DELETE", path+"/sources/"+b, "", 200)
	f.minutes(a, 15)
	f.minutes(a, 15)
	f.minutes(chat, 55)
	f.call("maya", "PUT", "/resources/"+a+"/events/log1", `{"day":"2026-06-01","minutes":17}`, 409)
	f.call("leo", "PUT", "/resources/"+a+"/events/log2", `{"day":"2026-06-01","minutes":17}`, 404)
	f.call("maya", "PUT", "/resources/"+b+"/events/log2", `{"day":"2026-02-31","minutes":17}`, 400)
	for person, total := range map[string]int64{"maya": 70, "leo": 15} {
		got := f.results(person, queryPath, minutesQuery)
		if len(got.Rows) != 1 || got.Rows[0] != (queryRow{"A", total}) {
			t.Fatalf("%s: %+v", person, got)
		}
		sql, _ := json.Marshal(map[string]string{"sql": got.SQL})
		replay := f.results(person, queryPath, string(sql))
		if len(replay.Rows) != 1 || replay.Rows[0] != got.Rows[0] {
			t.Fatal(replay)
		}
	}
	f.call("owen", "PUT", "/matters/B/wall", `{"mode":"open","emails":[],"expected_version":1}`, 200)
	got := f.results("leo", queryPath, `{"sql":"SELECT day, SUM(minutes) FROM worklog GROUP BY day LIMIT 1"}`)
	if len(got.Rows) != 1 || got.Rows[0] != (queryRow{"2026-06-01", 70}) {
		t.Fatal(got)
	}
}

func TestSavedReportRunsAsViewer(t *testing.T) {
	f := setup(t)
	f.cli("team", "deal", "maya", "leo", "owen")
	f.review("worklog", "minutes", "matter")
	for _, name := range []string{"maya", "leo", "nora", "owen"} {
		f.grant("worklog", name, false)
	}
	file := f.create("file", "B", false)
	f.group(file)
	f.minutes(file, 40)
	chat := f.create("chat", "A", false)
	f.group(chat)
	f.minutes(chat, 10)
	input := `{"sql":"SELECT matter, SUM(minutes) FROM worklog GROUP BY matter LIMIT 1","team":"deal"}`
	var report struct{ ID string }
	if err := json.Unmarshal([]byte(f.call("maya", "POST", reportsPath, input, 200)), &report); err != nil {
		t.Fatal(err)
	}
	path := reportsPath + "/" + report.ID
	if got := f.results("maya", path, ""); !got.Truncated || len(got.Rows) != 1 || got.Rows[0] != (queryRow{"B", 40}) {
		t.Fatal(got)
	}
	if got := f.results("leo", path, ""); got.Truncated || len(got.Rows) != 1 || got.Rows[0] != (queryRow{"A", 10}) {
		t.Fatal(got)
	}
	f.call("nora", "GET", path, "", 404)
	f.call("leo", "DELETE", path, "", 404)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"include","emails":["maya@firm.example"],"expected_version":1}`, 200)
	if got := f.results("leo", path, ""); len(got.Rows) != 0 {
		t.Fatal(got)
	}
	f.cli("team", "deal", "maya", "leo")
	f.call("owen", "GET", path, "", 404)
	f.call("owen", "DELETE", "/analytics/grants/worklog/leo", "", 200)
	f.call("leo", "GET", path, "", 403)
	f.call("maya", "DELETE", path, "", 200)
	f.call("maya", "GET", path, "", 404)
}

func TestRedactBeforeAggregationAndExpiry(t *testing.T) {
	f := setup(t)
	f.review("inventory", "kind", "owner_email")
	f.grant("inventory", "maya", true)
	f.grant("inventory", "leo", false)
	f.create("file", "A", false)
	var other struct{ ID string }
	data := f.call("leo", "POST", "/resources", `{"kind":"chat","title":"Test","matter":"A"}`, 200)
	if err := json.Unmarshal([]byte(data), &other); err != nil {
		t.Fatal(err)
	}
	f.call("leo", "PUT", "/resources/"+other.ID+"/shares/user/maya", "", 200)
	masked := `{"question":"count resources by owner email"}`
	raw := `{"question":"count resources by owner email","include_pii":true}`
	got := f.results("maya", queryPath, masked)
	if !got.Redacted || len(got.Rows) != 1 || got.Rows[0] != (queryRow{"[redacted]", 2}) {
		t.Fatal(got)
	}
	f.call("leo", "POST", queryPath, raw, 403)
	got = f.results("maya", queryPath, raw)
	if got.Redacted || len(got.Rows) != 2 || got.Rows[0].Group != "leo@firm.example" {
		t.Fatal(got)
	}
	if !f.results("maya", queryPath, masked).Redacted {
		t.Fatal("PII setting persisted")
	}
	if _, err := f.db.Exec("UPDATE dataset_grants SET expires=unixepoch()"); err != nil {
		t.Fatal(err)
	}
	f.call("maya", "POST", queryPath, raw, 403)
	f.call("maya", "POST", queryPath, masked, 403)
	var n int
	if err := f.db.QueryRow(`SELECT count(*) FROM audit WHERE action='analytics.query'
 AND json_extract(detail,'$.raw_pii')=1 AND detail NOT LIKE '%@%'`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestQueryValidationAndAudit(t *testing.T) {
	f := setup(t)
	f.review("inventory", "matter", "kind")
	f.grant("inventory", "maya", false)
	for _, q := range []string{
		"SELECT * FROM people", "SELECT COUNT(*) FROM inventory LIMIT 101",
		"SELECT matter, COUNT(*) FROM inventory GROUP BY kind", "SELECT COUNT(*) FROM inventory; SELECT 1",
		"SELECT COUNT(*) FROM inventory WHERE title = 'private'", "DELETE FROM resources",
	} {
		data, _ := json.Marshal(map[string]string{"sql": q})
		f.call("maya", "POST", queryPath, string(data), 400)
	}
	f.call("maya", "POST", queryPath, `{"question":"private words"}`, 422)
	f.call("maya", "POST", queryPath, `{"question":"count chats","sql":"SELECT COUNT(*) FROM inventory"}`, 400)
	f.call("maya", "POST", queryPath, `{"question":"count chats","user":"owen"}`, 400)
	audit := f.call("owen", "GET", "/audit", "", 200)
	if strings.Contains(audit, "private") || !strings.Contains(audit, "analytics.denied") {
		t.Fatal("incorrect denial audit")
	}
	if _, err := f.db.Exec(`CREATE TRIGGER reject BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT,'full'); END`); err != nil {
		t.Fatal(err)
	}
	f.call("maya", "POST", queryPath, `{"question":"count chats"}`, 503)
}

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// Exercise the real API with only the local model process substituted.
func TestDelegationAndModelRepair(t *testing.T) {
	f := setup(t)
	f.review("inventory", "kind")
	f.setDomain("holdings", true)
	f.grant("inventory", "leo", false)
	f.group(f.create("file", "A", false))
	f.group(f.create("file", "B", false))
	calls := 0
	agent := analyst{base: "http://127.0.0.1/v1/analytics", token: f.keys["leo"], model: "local", client: &http.Client{}}
	agent.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Path == "/api/chat" {
			calls++
			prompt, _ := io.ReadAll(r.Body)
			for _, secret := range []string{agent.token, "@firm.example", "owner_email", "title-A", "content-B", "worklog", "effort", "entries-total"} {
				if strings.Contains(string(prompt), secret) {
					t.Fatal("excess model context")
				}
			}
			if r.Header.Get("Authorization") != "" || r.URL.Host != "127.0.0.1:11434" {
				t.Fatal("incorrect credential boundary")
			}
			output := `{"sql":"SELECT * FROM inventory"}`
			if calls > 1 {
				output = `{"sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'file'"}`
			}
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": output}, "done": true})
		} else {
			if r.Header.Get("Authorization") != "Bearer "+agent.token {
				t.Fatal("wrong API identity")
			}
			f.handler.ServeHTTP(w, r)
		}
		return w.Result(), nil
	})
	got, err := agent.answer("How many files are available?")
	if err != nil || calls != 2 || len(got.Rows) != 1 || got.Rows[0].Value != 1 {
		t.Fatal(got, calls, err)
	}
	if got.Provenance.Route != "proposal" || got.Provenance.Guidance == nil {
		t.Fatal("missing proposal trace")
	}
	f.group(f.create("file", "A", false))
	if got, err = agent.answer("How many files are available?"); err != nil || calls != 2 || got.Provenance.Route != "memory" || got.Rows[0].Value != 2 {
		t.Fatal("expected current rows without another model call", got, calls, err)
	}
	if got, err = agent.answer("Show the number of documents"); err != nil || calls != 2 || got.Provenance.Route != "semantic" {
		t.Fatal("a recognized paraphrase should skip the model", got, calls, err)
	}
	if got, err = agent.answer("How many documents can I open?"); err != nil || calls != 2 || got.Provenance.Route != "example" {
		t.Fatal("exact example should bypass the model", err)
	}
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	if _, err = agent.answer("Count files"); err == nil || calls != 2 {
		t.Fatal("missing grant should stop before planning")
	}
}

func TestDateRangeAndCanonicalReplay(t *testing.T) {
	f := setup(t)
	f.review("worklog", "minutes", "kind", "day")
	f.grant("worklog", "maya", false)
	id := f.create("file", "A", false)
	f.minutes(id, 10)
	f.call("maya", "PUT", "/resources/"+id+"/events/log2", `{"day":"2026-06-30","minutes":20}`, 200)
	f.call("maya", "PUT", "/resources/"+id+"/events/log3", `{"day":"2026-07-01","minutes":40}`, 200)
	f.minutes(f.create("chat", "A", false), 5)
	got := f.results("maya", queryPath, `{"question":"Total minutes by kind from 2026-06-01 to 2026-06-30?"}`)
	if len(got.Rows) != 2 || got.Rows[0] != (queryRow{"file", 30}) || got.Rows[1] != (queryRow{"chat", 5}) {
		t.Fatal(got)
	}
	statement := `SELECT SUM(minutes) FROM worklog WHERE kind = 'file' AND day BETWEEN '2026-06-01' AND '2026-06-30'`
	for _, s := range []string{statement, got.SQL} {
		body, _ := json.Marshal(map[string]string{"sql": s})
		replay := f.results("maya", queryPath, string(body))
		if len(replay.Rows) == 0 || replay.Rows[0].Value != 30 {
			t.Fatal(replay)
		}
	}
	f.call("maya", "POST", queryPath, `{"question":"Count events from 2026-06-30 to 2026-06-01"}`, 400)
	f.call("maya", "POST", queryPath, `{"question":"Count events from 2026-02-30 to 2026-06-01"}`, 400)
}

func TestGrantExpiresAndNoPendingDateFilters(t *testing.T) {
	f := setup(t)
	f.review("worklog", "minutes")
	for _, ttl := range []int{0, -1, 86401} {
		f.call("owen", "PUT", "/analytics/grants/worklog/maya", fmt.Sprintf(`{"version":1,"ttl_seconds":%d}`, ttl), 400)
	}
	f.grant("worklog", "maya", false)
	f.call("maya", "POST", queryPath, `{"question":"Count events from 2026-06-01 to 2026-06-30"}`, 403)
}
