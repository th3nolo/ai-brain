package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const domainsPath = "/analytics/domains"
const contextPath = "/analytics/context"
const planPath = "/analytics/plan"

func (f *fixture) domainState(id string) domainReview {
	f.t.Helper()
	var all []domainReview
	if err := json.Unmarshal([]byte(f.call("owen", "GET", domainsPath, "", 200)), &all); err != nil {
		f.t.Fatal(err)
	}
	for _, d := range all {
		if d.Bundle.ID == id {
			return d
		}
	}
	f.t.Fatal("missing domain", id)
	return domainReview{}
}

func approval(b bundle, enabled bool) string {
	return fmt.Sprintf(`{"revision":%q,"expected_version":%d,"approve":%t}`, b.Revision, b.ReviewVersion, enabled)
}

func (f *fixture) setDomain(id string, enabled bool) {
	f.t.Helper()
	v := f.domainState(id)
	f.call("owen", "PUT", domainsPath+"/"+id, approval(v.Bundle, enabled), 200)
}

func TestReviewLifecycle(t *testing.T) {
	f, _, _, _ := workFixture(t)
	q := `{"question":"Show quarterly effort"}`
	path := domainsPath + "/effort"
	f.call("leo", "POST", queryPath, q, 409)
	f.call("leo", "GET", domainsPath, "", 403)
	review := f.domainState("effort")
	if review.Status != "pending" || review.Bytes < 100 || review.Bytes >= maxContextBytes {
		t.Fatal(review)
	}
	grant := approval(review.Bundle, true)
	f.call("leo", "PUT", path, grant, 403)
	f.keys["other"] = f.cli("add-admin", "other", "other@firm.example")
	f.call("other", "PUT", path, grant, 403)
	f.call("owen", "PUT", path, grant, 200)
	f.call("owen", "PUT", path, grant, 409)
	got := f.results("leo", queryPath, q)
	if got.Provenance.Guidance == nil || got.Provenance.Guidance.Example != "effort-quarter" {
		t.Fatal(got)
	}
	f.call("leo", "PUT", "/analytics/feedback/"+got.QueryID, `{"reason":"filter"}`, 200)
	state := f.domainState("effort")
	if len(state.Signals) != 1 || state.Signals[0].Reason != "filter" || state.Signals[0].Route != "example" {
		t.Fatal(state.Signals)
	}
	f.setDomain("effort", false)
	f.call("leo", "POST", queryPath, q, 409)
	f.setDomain("effort", true)
	if _, err := f.db.Exec("UPDATE guidance_reviews SET reviewed_at=unixepoch()-90*86400"); err != nil {
		t.Fatal(err)
	}
	if f.domainState("effort").Status != "expired" {
		t.Fatal("expired review accepted")
	}
	f.call("leo", "POST", contextPath, q, 409)
	f.setDomain("effort", true)
	f.call("owen", "PUT", catalogPath+"/worklog", `{"expected_version":1,"columns":["minutes"]}`, 200)
	state = f.domainState("effort")
	if state.Status != "changed" || state.Excluded != 2 || state.Bundle.Revision == review.Bundle.Revision {
		t.Fatal(state)
	}
	f.call("owen", "PUT", "/analytics/grants/worklog/leo", `{"version":2,"ttl_seconds":600}`, 200)
	f.call("leo", "POST", contextPath, q, 409)
	f.setDomain("effort", true)
	f.call("leo", "POST", contextPath, q, 403)
	f.call("leo", "POST", queryPath, q, 403)
	f.call("leo", "POST", queryPath, `{"question":"How much time is recorded?"}`, 200)
}

func TestProposalReauthorization(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	const question = "List files for synthetic-request-text"
	var b bundle
	ctx := f.call("leo", "POST", contextPath, fmt.Sprintf(`{"question":%q}`, question), 200)
	if err := json.Unmarshal([]byte(ctx), &b); err != nil {
		t.Fatal(err)
	}
	if b.ID != "holdings" || strings.Contains(ctx, "worklog") || strings.Contains(ctx, "owner_email") || strings.Contains(ctx, "owen") || strings.Contains(ctx, "content-") {
		t.Fatal(ctx)
	}
	body := func(sql string) string {
		return fmt.Sprintf(`{"question":%q,"proposal":%q,"revision":%q,"review_version":%d}`, question, sql, b.Revision, b.ReviewVersion)
	}
	f.call("leo", "POST", queryPath, body("SELECT SUM(minutes) FROM worklog"), 403)
	valid := body("SELECT COUNT(*) FROM inventory WHERE kind = 'file'")
	preview := f.call("leo", "POST", planPath, valid, 200)
	if strings.Contains(preview, `"rows"`) || strings.Contains(preview, `"query_id"`) || !strings.Contains(preview, `"route":"proposal"`) {
		t.Fatal(preview)
	}
	f.setDomain("holdings", false)
	f.setDomain("holdings", true)
	f.call("leo", "POST", queryPath, valid, 409)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.call("leo", "POST", queryPath, valid, 403)
	f.call("leo", "POST", contextPath, fmt.Sprintf(`{"question":%q}`, question), 403)
	if strings.Contains(f.call("owen", "GET", "/audit", "", 200), "synthetic-request-text") {
		t.Fatal("raw question in history")
	}
}

func TestInputBudgetAndReports(t *testing.T) {
	f, _, _, _ := workFixture(t)
	// Create enough *hidden* facts first. Only visible inputs count toward the budget.
	populate := func(matter string) {
		t.Helper()
		if _, err := f.db.Exec(`WITH RECURSIVE numbers(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM numbers WHERE i<?)
    INSERT INTO work_events SELECT r.id,'bulk'||i,'2024-05-02',1 FROM numbers CROSS JOIN resources r
    WHERE r.matter=? AND r.kind='file'`, maxInputRows, matter); err != nil {
			t.Fatal(err)
		}
	}
	populate("B")
	q := `{"metric":"event_count"}`
	f.call("leo", "POST", queryPath, q, 200)
	var report struct{ ID string }
	if err := json.Unmarshal([]byte(f.call("maya", "POST", reportsPath, `{"team":"deal","sql":"SELECT COUNT(*) FROM worklog"}`, 200)), &report); err != nil {
		t.Fatal(err)
	}
	populate("A")
	f.call("leo", "POST", queryPath, q, 422)
	f.call("leo", "POST", planPath, q, 422)
	f.call("leo", "GET", reportsPath+"/"+report.ID, "", 422)
	f.call("leo", "POST", queryPath, `{"metric":"event_count","from":"2024-05-02","to":"2024-05-02"}`, 200)
}

func TestDomainContracts(t *testing.T) {
	for _, d := range domains {
		m, _ := metricByID(d.Metric)
		ds, _ := lookupDataset(m.Dataset)
		a := access{Version: 1}
		for _, c := range ds.Columns {
			a.Approved = append(a.Approved, c.Name)
		}
		v, err := compileDomain(d, a)
		if err != nil || v.Excluded != 0 || v.Bytes > maxContextBytes {
			t.Fatal(d.ID, v, err)
		}
		for _, e := range d.Examples {
			p, err := parseSQL(e.SQL)
			if err != nil || !v.Bundle.allows(p) {
				t.Fatal("unusable example", e.ID)
			}
		}
	}
	for _, pair := range [][2]string{{"timesheets", "files"}, {"effort-total", "visible-items"}, {"SUM(minutes) FROM worklog", "COUNT(*) FROM inventory"}, {"SELECT month,", "SELECT invalid,"}} {
		bad := strings.Replace(string(domainSource), pair[0], pair[1], 1)
		if _, err := validateDomains([]byte(bad)); err == nil {
			t.Fatal("bad guidance accepted", pair)
		}
	}
}

func TestAnalystOutcomesAndSuspension(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("activity", true)
	f.call("leo", "POST", queryPath, `{"question":"How many entries were logged?"}`, 200)
	f.call("leo", "POST", queryPath, `{"question":"private-note entries or minutes"}`, 422)
	f.call("leo", "POST", queryPath, `{"question":"private-note forecast"}`, 422)
	f.call("leo", "GET", "/analytics/outcomes", "", 403)
	f.cli("disable", "owen")
	f.keys["owen"] = f.cli("enable", "owen")
	f.call("leo", "POST", queryPath, `{"question":"How many entries were logged?"}`, 409)
	out := f.call("owen", "GET", "/analytics/outcomes", "", 200)
	for _, kind := range []string{"answered", "uncovered", "clarify", "review_required"} {
		if !strings.Contains(out, kind) {
			t.Fatal(out)
		}
	}
	if strings.Contains(out, "leo") || strings.Contains(out, "private-note") {
		t.Fatal("outcome metadata too broad")
	}
}
