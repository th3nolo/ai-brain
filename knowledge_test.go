package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const knowledgePath = "/analytics/knowledge"

func (f *fixture) evidenceFor(actor, body string) knowledgeResult {
	f.t.Helper()
	raw := f.call(actor, "POST", knowledgePath, body, 200)
	var out knowledgeResult
	if err := json.Unmarshal([]byte(raw), &out); err != nil || !bearer.MatchString(out.Snapshot) || out.Items == nil {
		f.t.Fatal(raw, err)
	}
	for _, item := range out.Items {
		if item.ID != "" || item.Expires <= time.Now().Unix() || !bearer.MatchString(item.Revision) || item.Metric == "" || item.ReviewVersion == 0 || item.Source == "personal" && item.Citation != "" {
			f.t.Fatal(raw)
		}
	}
	for _, hidden := range []string{"generation", "fingerprint", "@firm.example", "owner_email", "content-", "\"rows\"", "\"question\""} {
		if strings.Contains(raw, hidden) {
			f.t.Fatal(hidden, raw)
		}
	}
	return out
}

// The test name identifies the stage in the machine-readable evaluation log.
func TestKnowledgeRetrieval(t *testing.T) {
	f, _, _, _ := workFixture(t)
	for _, d := range domains {
		f.setDomain(d.ID, true)
	}
	for _, tc := range []struct {
		id, body, action, domain, top string
		status                        int
	}{
		{"rank_file", `{"question":"Give me a tally of the files at my disposal","limit":1}`, "review_plan", "holdings", "visible-files", 200},
		{"rank_group", `{"question":"Please break holdings down by matter","limit":1}`, "review_plan", "holdings", "items-per-matter", 200},
		{"rank_calendar", `{"question":"Break down effort quarterly","group":"quarter"}`, "review_plan", "effort", "effort-quarter", 200},
		{"rank_event", `{"question":"Break down activity monthly","source":"example","group":"month"}`, "review_plan", "activity", "entries-monthly", 200},
		{"route_exact", `{"question":"Show my holdings by matter"}`, "direct_plan", "holdings", "items-per-matter", 200},
		{"no_match", `{"question":"Forecast the weather tomorrow"}`, "insufficient_evidence", "", "", 200},
		{"no_negation", `{"question":"All holdings except files"}`, "insufficient_evidence", "", "", 200},
		{"no_widening", `{"question":"Tally the files","domain":"effort"}`, "insufficient_evidence", "", "", 200},
		{"no_fallback", `{"question":"Show quarterly effort","source":"personal"}`, "insufficient_evidence", "", "", 200},
		{"no_date_shift", `{"question":"Give me effort 2026-01-01 through 2026-01-30"}`, "insufficient_evidence", "", "", 200},
		{"no_ambiguity", `{"question":"activity or minutes"}`, "", "", "", 422},
		{"no_sensitive_group", `{"question":"all holdings","group":"owner_email"}`, "", "", "", 400},
		{"bound_limit", `{"question":"all holdings","limit":11}`, "", "", "", 400},
		{"bound_source", `{"question":"all holdings","source":"other"}`, "", "", "", 400},
		{"bound_snapshot", `{"question":"all holdings","if_snapshot":"bad"}`, "", "", "", 400},
	} {
		t.Run(tc.id, func(t *testing.T) {
			if tc.status != 200 {
				f.call("leo", "POST", knowledgePath, tc.body, tc.status)
				return
			}
			out := f.evidenceFor("leo", tc.body)
			if out.Action != tc.action || tc.top == "" && len(out.Items) > 0 || tc.top != "" && (len(out.Items) != 1 || out.Items[0].Citation != tc.top || out.Items[0].Domain != tc.domain) {
				t.Fatal(out)
			}
		})
	}
}

func TestKnowledgeFreshness(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	body := fmt.Sprintf(`{"question":%q}`, tally)
	out := f.evidenceFor("leo", body)
	conditional := fmt.Sprintf(`{"question":%q,"if_snapshot":%q}`, tally, out.Snapshot)
	if got := f.evidenceFor("leo", conditional); got.Action != "unchanged" || len(got.Items) != 0 {
		t.Fatal(got)
	}
	if got := f.evidenceFor("maya", conditional); got.Snapshot == out.Snapshot || len(got.Items) == 0 {
		t.Fatal(got)
	}
	var options choices
	if err := json.Unmarshal([]byte(f.call("leo", "POST", matchPath, body, 200)), &options); err != nil || len(options.Items) == 0 {
		t.Fatal(options, err)
	}
	old := fmt.Sprintf(`{"question":%q,"match":%q}`, tally, options.Items[0].ID)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.call("leo", "POST", knowledgePath, conditional, 403)
	f.grant("inventory", "leo", false)
	f.call("leo", "POST", queryPath, old, 409)
	after := f.evidenceFor("leo", conditional)
	if after.Snapshot == out.Snapshot || len(after.Items) == 0 {
		t.Fatal(after)
	}
	f.grant("inventory", "leo", false)
	if got := f.evidenceFor("leo", body); got.Snapshot == after.Snapshot {
		t.Fatal("renewal reused snapshot")
	}
	f.setDomain("holdings", false)
	f.call("leo", "POST", knowledgePath, conditional, 409)
	if strings.Contains(f.call("owen", "GET", "/audit", "", 200), tally) {
		t.Fatal("question in audit")
	}
}

func TestKnowledgeSources(t *testing.T) {
	f, path := pendingFiles(t)
	fetch := func(user, source string) []candidate {
		return f.evidenceFor(user, fmt.Sprintf(`{"question":%q,"kind":"file","source":%q}`, tally, source)).Items
	}
	if len(fetch("leo", "personal")) != 1 || len(fetch("maya", "personal")) != 0 || len(fetch("maya", "shared")) != 0 {
		t.Fatal("private or pending evidence crossed identities")
	}
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 200)
	for _, source := range []string{"personal", "shared", "example", ""} {
		items := fetch("leo", source)
		if len(items) != 1 || source != "" && items[0].Source != source {
			t.Fatal(source, items)
		}
	}
	if got := fetch("maya", "shared"); len(got) != 1 || !strings.HasSuffix(path, "/"+got[0].Citation) {
		t.Fatal(got)
	}
	f.call("maya", "DELETE", "/analytics/memory", "", 200)
	if len(fetch("leo", "personal")) == 0 {
		t.Fatal("lost another person's history")
	}
	f.call("leo", "DELETE", "/analytics/memory", `{"actor":"maya"}`, 400)
	f.call("leo", "DELETE", "/analytics/memory", "", 200)
	if len(fetch("leo", "personal")) != 0 || len(fetch("maya", "shared")) != 1 {
		t.Fatal("forget scope")
	}
	if got := f.call("leo", "DELETE", "/analytics/memory", "", 200); got != `{"removed":0}` {
		t.Fatal(got)
	}
	f.call("owen", "PUT", path, `{"decision":"withdraw"}`, 200)
	if len(fetch("maya", "shared")) != 0 {
		t.Fatal("withdrawal")
	}
}

func TestKnowledgeUpgrade(t *testing.T) {
	db, err := sql.Open("wallcheck", ":memory:?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, script := range migrations[:10] {
		if _, err = db.Exec(script); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO people(id,email,admin,digest) VALUES('alice','alice@example.test',0,randomblob(32));
 INSERT INTO dataset_reviews(dataset,version) VALUES('inventory',1);
 INSERT INTO dataset_grants VALUES('inventory','alice',unixepoch()+60,0)`); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = db.QueryRow("SELECT length(generation) FROM grant_generations").Scan(&n); err != nil || n != 16 {
		t.Fatal(n, err)
	}
	if _, err = db.Exec("DROP TRIGGER renew_generation"); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err == nil {
		t.Fatal("missing grant trigger")
	}
}

// Many recent private plans must not displace a better reviewed example.
func TestKnowledgeBeforeTopK(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	b := f.domainState("holdings").Bundle
	_, err := f.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<60)
 INSERT INTO question_memory(actor,fingerprint,domain,revision,review_version,generation,statement)
 SELECT 'leo',randomblob(32),?,?,?,cast(i as text),'SELECT matter, COUNT(*) FROM inventory GROUP BY matter ORDER BY 2 DESC LIMIT '||i FROM n`, b.ID, b.Revision, b.ReviewVersion)
	if err != nil {
		t.Fatal(err)
	}
	const body = `{"question":"Tally my current holdings"}`
	var options choices
	if err := json.Unmarshal([]byte(f.call("leo", "POST", matchPath, body, 200)), &options); err != nil || len(options.Items) != maxDomainChoices || options.Items[0].Citation != "visible-items" {
		t.Fatal(len(options.Items), err)
	}
	if got := f.evidenceFor("leo", `{"question":"Tally my current holdings","limit":1}`); len(got.Items) != 1 || got.Items[0].Citation != "visible-items" {
		t.Fatal(got)
	}
	if _, err = f.db.Exec("UPDATE question_memory SET created=unixepoch('now','-30 days')"); err != nil {
		t.Fatal(err)
	}
	if got := f.evidenceFor("leo", `{"question":"Tally my current holdings","source":"personal"}`); len(got.Items) != 0 {
		t.Fatal(got)
	}
}

func TestKnowledgeNoFallback(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("effort", true)
	for _, body := range []string{`{"question":"Split effort monthly"}`, `{"question":"Show effort by month and quarter"}`, `{"question":"Show effort without travel"}`} {
		if got := f.evidenceFor("leo", body); got.Action != "insufficient_evidence" {
			t.Fatal(got)
		}
		var choices choices
		if err := json.Unmarshal([]byte(f.call("leo", "POST", matchPath, body, 200)), &choices); err != nil || len(choices.Items) != 0 || choices.Direct {
			t.Fatal(choices, err)
		}
	}
}
