package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const impactPath = domainsPath + "/holdings/impact"
const assessPath = "/analytics/evaluations/"
const accepted = `{"correct":true}`
const previousPlan = `{"expected_sql":"select count(*) from inventory where kind = 'file'"}`
const differentPlan = `{"expected_sql":"select count(*) from inventory where kind = 'chat'"}`

func approvedFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	f := collectiveFixture(t)
	for _, u := range []string{"maya", "leo", "nora"} {
		f.correctMatch(u, "private files", vote)
	}
	id := f.oneProposal().ID
	if raw := f.call("owen", "GET", impactPath, "", 200); raw != "[]" {
		t.Fatal(raw)
	}
	f.call("owen", "PUT", queue+"/"+id, `{"decision":"approve"}`, 200)
	return f, id
}

func (f *fixture) impactReport() impact {
	f.t.Helper()
	raw := f.call("owen", "GET", impactPath, "", 200)
	for _, word := range []string{"maya", "leo", "nora", "ivy", "private", "SELECT", "query_id", "rows", "actor", "statement"} {
		if strings.Contains(raw, word) {
			f.t.Fatal(raw)
		}
	}
	var reports []impact
	if err := json.Unmarshal([]byte(raw), &reports); err != nil || len(reports) != 1 {
		f.t.Fatal(raw, err)
	}
	return reports[0]
}

func (f *fixture) rate(user, body string) string {
	f.t.Helper()
	result := f.results(user, queryPath, projectQuestion)
	if result.Provenance.Route != "shared" {
		f.t.Fatal(result)
	}
	f.call(user, "PUT", assessPath+result.QueryID, body, 200)
	return result.QueryID
}

func TestImpactLifecycle(t *testing.T) {
	f, id := approvedFixture(t)
	f.keys["other"] = f.cli("add-admin", "other", "other@firm.example")
	for _, u := range []string{"other", "maya"} {
		f.call(u, "GET", impactPath, "", 403)
	}
	// Unrated activity and repeated ratings by one reader do not count as successes.
	f.results("ivy", queryPath, projectQuestion)
	f.rate("leo", previousPlan)
	f.rate("leo", accepted)
	f.rate("maya", accepted)
	if got := f.impactReport(); got.Recent != nil || got.Recommendation != "collect_more" {
		t.Fatal(got)
	}
	f.rate("nora", accepted)
	if got := f.impactReport(); got.ID != id || got.Recent == nil || got.Recent.Lift != 100 || got.Recommendation != "keep" || got.Regression != nil {
		t.Fatal(got)
	}
	// Move the first cohort's queries into the comparison window.
	if _, err := f.db.Exec(`UPDATE audit SET at=strftime('%Y-%m-%dT%H:%M:%fZ','now','-15 days')
 WHERE seq IN (SELECT query_seq FROM plan_evaluations)`); err != nil {
		t.Fatal(err)
	}
	f.rate("leo", previousPlan)
	f.rate("maya", accepted)
	f.rate("nora", accepted)
	got := f.impactReport()
	if got.Recent == nil || got.Prior == nil || got.Recent.Lift != 33.3 || got.Prior.Approved != 100 || got.Change == nil || *got.Change != -33.3 || got.Regression == nil || !*got.Regression || got.Recommendation != "review" {
		t.Fatal(got)
	}
	f.rate("maya", previousPlan)
	f.rate("nora", differentPlan)
	got = f.impactReport()
	if got.Recommendation != "withdraw" || got.Recent.Previous != 66.7 || got.Recent.Approved != 0 || got.Recent.Lift != -66.7 {
		t.Fatal(got)
	}
	// A recommendation grants no authority and changes no visibility.
	for user, want := range map[string]int64{"ivy": 0, "maya": 1} {
		result := f.results(user, queryPath, projectQuestion)
		if result.Rows[0].Value != want || result.Provenance.Guidance.Learning != id {
			t.Fatal(result)
		}
	}
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	if got := f.impactReport(); got.Prior != nil || got.Recent != nil || got.Recommendation != "collect_more" {
		t.Fatal(got)
	}
	f.call("owen", "PUT", queue+"/"+id, `{"decision":"withdraw"}`, 200)
	if raw := f.call("owen", "GET", impactPath, "", 200); raw != "[]" {
		t.Fatal(raw)
	}
	var n int
	if err := f.db.QueryRow("SELECT count(*) FROM plan_evaluations").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestAssessmentBoundaries(t *testing.T) {
	f, _ := approvedFixture(t)
	path := assessPath + f.results("leo", queryPath, projectQuestion).QueryID
	f.call("maya", "PUT", path, accepted, 404)
	for _, input := range []string{`{}`, `{"correct":false}`, `{"correct":true,"expected_sql":"SELECT COUNT(*) FROM inventory"}`, `{"expected_sql":"invalid"}`} {
		f.call("leo", "PUT", path, input, 400)
	}
	for _, input := range []string{`{"expected_sql":"SELECT COUNT(*) FROM worklog"}`, `{"expected_sql":"SELECT owner_email, COUNT(*) FROM inventory GROUP BY owner_email"}`} {
		f.call("leo", "PUT", path, input, 403)
	}
	f.call("leo", "PUT", path, accepted, 200)
	f.call("leo", "PUT", path, `{"expected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'project'"}`, 200)
	f.call("leo", "PUT", path, previousPlan, 409)
	own := f.results("leo", queryPath, `{"question":"private files"}`)
	f.call("leo", "PUT", assessPath+own.QueryID, accepted, 404)
	old := f.results("leo", queryPath, projectQuestion)
	if _, err := f.db.Exec(`UPDATE audit SET at=strftime('%Y-%m-%dT%H:%M:%fZ','now','-29 days') WHERE json_extract(detail,'$.query_id')=?`, old.QueryID); err != nil {
		t.Fatal(err)
	}
	f.call("leo", "PUT", assessPath+old.QueryID, accepted, 404)
	next := f.results("leo", queryPath, projectQuestion)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.call("leo", "PUT", assessPath+next.QueryID, accepted, 403)
	f.setDomain("holdings", false)
	f.call("owen", "GET", impactPath, "", 409)
	f.setDomain("holdings", true)
	f.call("leo", "PUT", path, accepted, 404)
}

func TestImpactThresholds(t *testing.T) {
	for _, c := range []struct {
		current, prior scores
		action         string
		regression     bool
	}{
		{scores{5, 4, 1}, scores{5, 5, 0}, "review", true},
		{scores{6, 5, 1}, scores{6, 6, 0}, "keep", false},
		{scores{6, 3, 0}, scores{6, 3, 0}, "withdraw", false},
		{scores{3, 1, 0}, scores{3, 1, 0}, "review", false},
		{scores{4, 2, 2}, scores{4, 2, 2}, "review", false},
	} {
		got := assess("example", c.current, c.prior)
		if got.Recommendation != c.action || got.Regression == nil || *got.Regression != c.regression {
			t.Fatal(c, got)
		}
	}
}

func TestImpactExcludesDivergedMemory(t *testing.T) {
	f, id := approvedFixture(t)
	const phrase = "Tally the projects available to me"
	var candidates choices
	raw := f.call("ivy", "POST", matchPath, `{"question":"`+phrase+`"}`, 200)
	if err := json.Unmarshal([]byte(raw), &candidates); err != nil {
		t.Fatal(err)
	}
	var match string
	for _, c := range candidates.Items {
		if c.Source == "shared" {
			match = c.ID
		}
	}
	if match == "" {
		t.Fatal(raw)
	}
	answer := f.results("ivy", queryPath, `{"question":"`+phrase+`","match":"`+match+`"}`)
	if answer.Provenance.Guidance.Learning != id {
		t.Fatal(answer)
	}
	f.call("ivy", "PUT", assessPath+answer.QueryID, previousPlan, 200)
	f.call("ivy", "PUT", "/analytics/feedback/"+answer.QueryID, `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'chat'"}`, 200)
	private := f.results("ivy", queryPath, `{"question":"`+phrase+`"}`)
	if private.Provenance.Guidance.Learning != id || private.SQL == answer.SQL {
		t.Fatal(private)
	}
	f.call("ivy", "PUT", assessPath+private.QueryID, accepted, 404)
	f.rate("leo", accepted)
	f.rate("nora", accepted)
	if got := f.impactReport(); got.Recent == nil || got.Recent.Approved != 66.7 {
		t.Fatal(got)
	}
	f.cli("disable", "leo")
	if got := f.impactReport(); got.Recent != nil {
		t.Fatal(got)
	}
}

func TestManualLearningHasNoImpactBaseline(t *testing.T) {
	f, path := pendingFiles(t)
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 200)
	q := f.results("maya", queryPath, otherFiles)
	f.call("maya", "PUT", assessPath+q.QueryID, accepted, 404)
	if got := f.call("owen", "GET", impactPath, "", 200); got != "[]" {
		t.Fatal(got)
	}
}
