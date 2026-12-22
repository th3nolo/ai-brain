package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func (f *fixture) entry(id, key, day string, minutes int) {
	f.t.Helper()
	f.call("maya", "PUT", "/resources/"+id+"/events/"+key, fmt.Sprintf(`{"day":%q,"minutes":%d}`, day, minutes), 200)
}

func (f *fixture) check(id string, events, minutes int, match bool) {
	f.t.Helper()
	answer := f.call("maya", "PUT", "/resources/"+id+"/work-check", fmt.Sprintf(`{"through":"2024-04-30","events":%d,"minutes":%d}`, events, minutes), 200)
	if answer != fmt.Sprintf(`{"matched":%t}`, match) {
		f.t.Fatal(answer)
	}
}

func workFixture(t *testing.T) (*fixture, string, string, string) {
	t.Helper()
	f := setup(t)
	f.cli("team", "deal", "maya", "leo")
	f.review("inventory", "kind", "matter")
	f.review("worklog", "day", "month", "quarter", "year", "kind", "matter", "minutes")
	for _, name := range []string{"inventory", "worklog"} {
		f.grant(name, "maya", false)
		f.grant(name, "leo", false)
	}
	file := f.create("file", "A", false)
	chat := f.create("chat", "A", false)
	project := f.create("project", "A", false, file)
	hidden := f.create("file", "B", false)
	for _, id := range []string{file, chat, project, hidden} {
		f.group(id)
	}
	f.call("maya", "PUT", "/resources/"+file+"/shares/user/leo", "", 200)
	f.entry(file, "first", "2024-03-31", 25)
	f.entry(file, "first", "2024-03-31", 25)
	f.entry(file, "second", "2024-04-01", 35)
	f.entry(chat, "first", "2024-04-30", 5)
	f.entry(hidden, "first", "2024-04-30", 100)
	return f, file, chat, project
}

// A fixed business snapshot with overlapping grants, an idempotent retry,
// a zero-event project, a quarter boundary and an unreadable matter.
func TestMetricEvaluations(t *testing.T) {
	f, _, _, _ := workFixture(t)
	cases := []struct {
		question, metric string
		rows             []queryRow
	}{
		{"count resources", "resource_count", []queryRow{{"", 3}}},
		{"how many files?", "resource_count", []queryRow{{"", 1}}},
		{"count chats", "resource_count", []queryRow{{"", 1}}},
		{"total projects", "resource_count", []queryRow{{"", 1}}},
		{"count resources by matter", "resource_count", []queryRow{{"A", 3}}},
		{"count resources by kind", "resource_count", []queryRow{{"chat", 1}, {"file", 1}, {"project", 1}}},
		{"how many events", "event_count", []queryRow{{"", 3}}},
		{"count events by kind", "event_count", []queryRow{{"file", 2}, {"chat", 1}}},
		{"count events per matter", "event_count", []queryRow{{"A", 3}}},
		{"count events by day", "event_count", []queryRow{{"2024-03-31", 1}, {"2024-04-01", 1}, {"2024-04-30", 1}}},
		{"count events per month", "event_count", []queryRow{{"2024-04", 2}, {"2024-03", 1}}},
		{"count events per quarter", "event_count", []queryRow{{"2024-Q2", 2}, {"2024-Q1", 1}}},
		{"count events by year", "event_count", []queryRow{{"2024", 3}}},
		{"total minutes", "logged_minutes", []queryRow{{"", 65}}},
		{"total minutes per month", "logged_minutes", []queryRow{{"2024-04", 40}, {"2024-03", 25}}},
		{"total minutes by quarter", "logged_minutes", []queryRow{{"2024-Q2", 40}, {"2024-Q1", 25}}},
		{"total minutes by year", "logged_minutes", []queryRow{{"2024", 65}}},
		{"total minutes by kind", "logged_minutes", []queryRow{{"file", 60}, {"chat", 5}}},
		{"total minutes per matter", "logged_minutes", []queryRow{{"A", 65}}},
		{"total minutes from 2024-04-01 to 2024-04-01", "logged_minutes", []queryRow{{"", 35}}},
		{"total minutes by quarter from 2024-04-01 to 2024-04-30", "logged_minutes", []queryRow{{"2024-Q2", 40}}},
		{"count events from 2023-01-01 to 2023-12-31", "event_count", []queryRow{{"", 0}}},
		{"total minutes by day from 2023-01-01 to 2023-12-31", "logged_minutes", []queryRow{}},
		{"count events from 2024-03-31 to 2024-04-01", "event_count", []queryRow{{"", 2}}},
	}
	for _, tc := range cases {
		t.Run(tc.metric+"/"+tc.question, func(t *testing.T) {
			// Keep failures and per-scenario durations visible in CI's JSON test stream.
			f := *f
			f.t = t
			answer := f.results("leo", queryPath, fmt.Sprintf(`{"question":%q}`, tc.question))
			if answer.Provenance.Metric.ID != tc.metric || answer.Provenance.Steward != "owen" || answer.Provenance.Source != "semantic" || !slices.Equal(answer.Rows, tc.rows) {
				t.Fatalf("unexpected result %+v", answer)
			}
			same := f.results("leo", queryPath, fmt.Sprintf(`{"sql":%q}`, answer.SQL))
			if !slices.Equal(same.Rows, tc.rows) || same.Provenance.Metric.ID != tc.metric {
				t.Fatal("SQL replay disagreed")
			}
		})
	}
}

func TestMetricQualityScope(t *testing.T) {
	f, file, chat, project := workFixture(t)
	const period = `"from":"2024-03-01","to":"2024-04-30"`
	const base = `{"metric":"logged_minutes","group_by":"month",` + period
	const strict = base + `,"require_verified":true}`
	const relaxed = base + `}`
	status := func(want string) {
		t.Helper()
		if got := f.results("leo", queryPath, relaxed).Provenance.Quality; got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	status("incomplete")
	f.check(file, 2, 60, true)
	f.check(chat, 1, 5, true)
	f.call("leo", "POST", queryPath, strict, 409)
	f.check(project, 0, 0, true)
	status("reconciled")
	got := f.results("leo", queryPath, strict)
	if got.Provenance.CheckedAt == 0 || len(got.Rows) != 2 || got.Rows[0].Value != 40 {
		t.Fatal(got)
	}
	// The owner's additional, unchecked matter changes only the owner's status.
	f.call("maya", "POST", queryPath, strict, 409)
	f.call("leo", "PUT", "/resources/"+file+"/work-check", `{}`, 404)
	f.call("maya", "PUT", "/resources/"+file+"/work-check", `{"through":"2999-01-01","events":2,"minutes":60}`, 400)
	var report struct{ ID string }
	body := fmt.Sprintf(`{"sql":%q,"team":"deal","require_verified":true}`, got.SQL)
	if err := json.Unmarshal([]byte(f.call("maya", "POST", reportsPath, body, 200)), &report); err != nil {
		t.Fatal(err)
	}
	path := reportsPath + "/" + report.ID
	f.call("leo", "GET", path, "", 200)
	f.call("maya", "GET", path, "", 409)
	f.entry(chat, "future", "2024-05-01", 4)
	f.entry(chat, "first", "2024-04-30", 5)
	status("reconciled")
	f.entry(chat, "late", "2024-04-01", 1)
	status("incomplete")
	f.call("leo", "GET", path, "", 409)
	f.check(chat, 2, 6, true)
	f.check(file, 2, 59, false)
	status("incomplete")
	f.check(file, 2, 60, true)
	if _, err := f.db.Exec("UPDATE work_checks SET checked=unixepoch()-86400"); err != nil {
		t.Fatal(err)
	}
	status("stale")
	f.call("leo", "GET", path, "", 409)
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"include","emails":["maya@firm.example"],"expected_version":1}`, 200)
	status("empty_scope")
	f.call("leo", "GET", path, "", 409)
}

func TestMetricCatalogAndCorrection(t *testing.T) {
	f, _, _, _ := workFixture(t)
	answer := f.results("leo", queryPath, `{"metric":"event_count","kind":"file","group_by":"quarter","limit":1}`)
	if !answer.Truncated || answer.Provenance.Quality != "unbounded" || answer.Rows[0] != (queryRow{"2024-Q1", 1}) {
		t.Fatal(answer)
	}
	path := "/analytics/feedback/" + answer.QueryID
	f.call("maya", "PUT", path, `{"reason":"filter"}`, 404)
	f.call("leo", "PUT", path, `{"reason":"private data"}`, 400)
	for range 2 {
		f.call("leo", "PUT", path, `{"reason":"filter"}`, 200)
	}
	f.call("leo", "PUT", path, `{"reason":"other"}`, 409)
	f.call("leo", "GET", "/analytics/quality", "", 403)
	summary := f.call("owen", "GET", "/analytics/quality", "", 200)
	if !strings.Contains(summary, `"corrections":1`) || strings.Contains(summary, answer.QueryID) || strings.Contains(summary, "leo") {
		t.Fatal(summary)
	}
	if got := f.call("nora", "GET", catalogPath+"?q=logged_minutes", "", 200); got != "[]" {
		t.Fatal(got)
	}
	for _, q := range []string{"count active users", "total billable minutes", "total work", "revenue per quarter"} {
		f.call("leo", "POST", queryPath, fmt.Sprintf(`{"question":%q}`, q), 422)
	}
	for _, body := range []string{`{"metric":"event_count","question":"count files"}`, `{"metric":"event_count","limit":0}`, `{"metric":"resource_count","from":"2024-01-01"}`, `{"metric":"event_count","kind":"unknown"}`, `{"metric":"custom_total"}`} {
		f.call("leo", "POST", queryPath, body, 400)
	}
	f.call("owen", "PUT", catalogPath+"/worklog", `{"expected_version":1,"columns":["day"]}`, 200)
	f.call("owen", "PUT", "/analytics/grants/worklog/leo", `{"version":2,"ttl_seconds":600}`, 200)
	f.call("leo", "POST", queryPath, `{"metric":"event_count","group_by":"month"}`, 403)
	f.call("leo", "POST", queryPath, `{"metric":"logged_minutes"}`, 403)
	if got := f.call("leo", "GET", catalogPath+"?q=logged_minutes", "", 200); got != "[]" {
		t.Fatal(got)
	}
}

func TestMetricUpgradeV3(t *testing.T) {
	path := filepath.Join(privateDir(t), "v3.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("b", 64)
	digest := sha256.Sum256([]byte(token))
	if _, err = db.Exec(schema + analyticsSchema + securitySchema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO people VALUES('owner','o@example.org',1,?,unixepoch()+600)`, digest[:]); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO matters VALUES('A','Firm','Name','');
 INSERT INTO walls VALUES('A','open',1);
 INSERT INTO resources VALUES('x','owner','A','file','One','Body',0);
 INSERT INTO work_events VALUES('x','one','2024-02-29',25);
 INSERT INTO dataset_reviews VALUES('worklog',1);
 INSERT INTO approved_columns VALUES('worklog','minutes');
 INSERT INTO dataset_grants VALUES('worklog','owner',unixepoch()+600,0);
 INSERT INTO audit(actor,action,target,detail) VALUES('owner','analytics.review','worklog','{}');
 INSERT INTO reports VALUES('old','owner','team','SELECT SUM(minutes) FROM worklog LIMIT 100')`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, path: path, keys: map[string]string{"owner": token}}
	f.open()
	defer f.db.Close()
	got := f.results("owner", reportsPath+"/old", "")
	if got.Rows[0].Value != 25 || got.Provenance.Steward != "owner" || got.Provenance.Quality != "unbounded" {
		t.Fatal(got)
	}
	f.call("owner", "POST", queryPath, `{"metric":"event_count","group_by":"year"}`, 403)
	if _, err = f.db.Exec("UPDATE reports SET metric_version=2"); err != nil {
		t.Fatal(err)
	}
	f.call("owner", "GET", reportsPath+"/old", "", 409)
}

func TestMetricGuidance(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range metrics {
		if m.ID == "" || m.Version < 1 || m.Definition == "" || m.Unit == "" || seen[m.ID] || !strings.Contains(knowledge, m.ID) {
			t.Fatal("incomplete metric or routing reference", m.ID)
		}
		seen[m.ID] = true
		d, err := lookupDataset(m.Dataset)
		if err != nil || len(d.Lineage) == 0 || d.Description == "" {
			t.Fatal(m.ID)
		}
		for _, c := range d.Columns {
			if c.Description == "" || c.expr == "" {
				t.Fatal("incomplete column", c.Name)
			}
		}
	}
}
