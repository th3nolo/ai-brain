package main

import (
	"fmt"
	"strings"
	"testing"
)

const personalQuestion = `{"question":"List files for synthetic-request-text"}`

func learnFiles(t *testing.T) (*fixture, queryResult) {
	t.Helper()
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	b := f.domainState("holdings").Bundle
	body := fmt.Sprintf(`{"question":"List files for synthetic-request-text","proposal":"SELECT COUNT(*) FROM inventory","revision":%q,"review_version":%d}`, b.Revision, b.ReviewVersion)
	f.call("leo", "POST", planPath, body, 200)
	f.call("leo", "POST", queryPath, personalQuestion, 422)
	return f, f.results("leo", queryPath, body)
}

func TestPrivateLearning(t *testing.T) {
	f, first := learnFiles(t)
	if first.Provenance.Route != "proposal" || first.Rows[0].Value != 3 {
		t.Fatal(first)
	}
	f.call("maya", "POST", queryPath, personalQuestion, 422)
	ctx := f.call("leo", "POST", contextPath, personalQuestion, 200)
	if !strings.Contains(ctx, `"memory":true`) || strings.Contains(ctx, "synthetic-request-text") {
		t.Fatal(ctx)
	}
	replay := f.results("leo", queryPath, `{"question":"LIST   files for synthetic-request-text?"}`)
	if replay.Provenance.Route != "memory" || replay.QueryID == first.QueryID {
		t.Fatal(replay)
	}
	path := "/analytics/feedback/" + first.QueryID
	const fix = `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'file'"}`
	f.call("maya", "PUT", path, fix, 404)
	f.call("leo", "PUT", path, `{"reason":"filter","corrected_sql":"DROP TABLE people"}`, 400)
	f.call("leo", "PUT", path, `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM worklog"}`, 403)
	for range 2 {
		f.call("leo", "PUT", path, fix, 200)
	}
	f.call("leo", "PUT", path, `{"reason":"filter"}`, 409)
	f.call("leo", "PUT", "/analytics/feedback/"+replay.QueryID, fix, 409)
	f.call("leo", "PUT", "/analytics/feedback/"+replay.QueryID, `{"reason":"filter"}`, 200)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	fixed := f.results("leo", queryPath, personalQuestion)
	if fixed.Rows[0].Value != 1 || fixed.Provenance.Route != "memory" {
		t.Fatal(fixed)
	}
	f.call("leo", "PUT", "/analytics/feedback/"+fixed.QueryID, `{"reason":"other"}`, 200)
	f.call("leo", "POST", queryPath, personalQuestion, 422)
	if strings.Contains(f.call("owen", "GET", "/audit", "", 200), "synthetic-request-text") {
		t.Fatal("question leaked")
	}
}

func TestMemoryAccess(t *testing.T) {
	f, first := learnFiles(t)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.call("leo", "POST", queryPath, personalQuestion, 403)
	f.call("leo", "PUT", "/analytics/feedback/"+first.QueryID, `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory"}`, 403)
	f.grant("inventory", "leo", false)
	f.setDomain("holdings", false)
	f.call("leo", "POST", queryPath, personalQuestion, 409)
	f.setDomain("holdings", true)
	f.call("leo", "POST", queryPath, personalQuestion, 422)
}

func TestMemoryExpiry(t *testing.T) {
	f, _ := learnFiles(t)
	if _, err := f.db.Exec("UPDATE question_memory SET created=unixepoch()-30*86400"); err != nil {
		t.Fatal(err)
	}
	f.call("leo", "POST", queryPath, personalQuestion, 422)
}

func TestDisableErasesMemory(t *testing.T) {
	f, _ := learnFiles(t)
	f.cli("disable", "leo")
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM question_memory WHERE actor='leo'").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
