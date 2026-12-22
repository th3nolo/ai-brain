package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const sourceFiles = `{"question":"How many files are available?"}`
const otherFiles = `{"question":"Show the number of documents"}`
const nominations = "/analytics/learnings"
const queue = domainsPath + "/holdings/learnings"

func TestIntentBoundaries(t *testing.T) {
	for _, pair := range [][2]string{
		{"How many files are available?", "Show the number of documents"},
		{"Show yearly effort", "Give me logged minutes per year"},
		{"Show monthly activity", "Show entries grouped by month"},
		{"Show time by matter from 2026-01-01 to 2026-01-31 limit 5", "Show effort per matter from 2026-01-01 to 2026-01-31 limit 5"},
	} {
		a, ok := semanticIntent(pair[0])
		b, also := semanticIntent(pair[1])
		if !ok || !also || a != b {
			t.Fatal(pair, a, b)
		}
	}
	base, _ := semanticIntent("Show minutes per matter from 2026-01-01 to 2026-01-31 limit 5")
	for _, q := range []string{"Show entries per matter from 2026-01-01 to 2026-01-31 limit 5", "Show minutes by month from 2026-01-01 to 2026-01-31 limit 5", "Show minutes by matter from 2026-01-02 to 2026-01-31 limit 5", "Show minutes by matter from 2026-01-01 to 2026-01-31 limit 6"} {
		if p, ok := semanticIntent(q); !ok || p == base {
			t.Fatal(q, p)
		}
	}
	for _, q := range []string{"files excluding projects", "show files for Alice", "not files", "monthly activity by quarter", "show minutes from 2026-02-30 to 2026-03-02", "show files from 2025-01-01 to 2025-01-02", "show minutes and entries", "show files last week", "list files", "show me documents", "count of time", "show files logged", "show the number of logged projects"} {
		if _, ok := semanticIntent(q); ok {
			t.Fatal(q)
		}
	}
}

func pendingFiles(t *testing.T) (*fixture, string) {
	t.Helper()
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	b := f.domainState("holdings").Bundle
	first := f.results("leo", queryPath, fmt.Sprintf(`{"question":"How many files are available?","proposal":"SELECT COUNT(*) FROM inventory","revision":%q,"review_version":%d}`, b.Revision, b.ReviewVersion))
	f.call("leo", "POST", queryPath, otherFiles, 422)
	f.call("leo", "POST", nominations, sourceFiles, 422)
	f.call("leo", "PUT", "/analytics/feedback/"+first.QueryID, `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'file'"}`, 200)
	got := f.results("leo", queryPath, otherFiles)
	if got.Provenance.Route != "semantic" || got.Rows[0].Value != 1 {
		t.Fatal(got)
	}
	f.call("maya", "POST", nominations, sourceFiles, 422)
	var item learning
	if err := json.Unmarshal([]byte(f.call("leo", "POST", nominations, sourceFiles, 200)), &item); err != nil || item.State != "pending" {
		t.Fatal(item, err)
	}
	f.call("leo", "POST", nominations, sourceFiles, 409)
	return f, queue + "/" + item.ID
}

func TestOrganizationMemory(t *testing.T) {
	f, path := pendingFiles(t)
	f.call("maya", "POST", queryPath, otherFiles, 422)
	f.call("leo", "GET", queue, "", 403)
	listed := f.call("owen", "GET", queue, "", 200)
	if !strings.Contains(listed, "pending") || strings.Contains(listed, "leo") || strings.Contains(listed, "available") {
		t.Fatal(listed)
	}
	approve := `{"decision":"approve"}`
	f.keys["other"] = f.cli("add-admin", "other", "other@firm.example")
	f.call("other", "PUT", path, approve, 403)
	f.call("leo", "PUT", path, approve, 403)
	f.call("owen", "PUT", path, approve, 200)
	f.call("owen", "PUT", path, approve, 409)
	// Maya can read matter B. Leo cannot, even with the same approved intent.
	if personal := f.results("leo", queryPath, otherFiles); personal.Rows[0].Value != 1 || personal.Provenance.Route != "semantic" {
		t.Fatal(personal)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	got := f.results("maya", queryPath, otherFiles)
	if got.Provenance.Route != "shared" || got.Provenance.Guidance.Learning == "" || got.Rows[0].Value != 2 {
		t.Fatal(got)
	}
	f.call("maya", "POST", queryPath, `{"question":"Show the number of projects"}`, 422)
	f.call("maya", "POST", queryPath, `{"question":"Show the number of files by matter"}`, 422)
	f.call("owen", "DELETE", "/analytics/grants/inventory/maya", "", 200)
	f.call("maya", "POST", queryPath, otherFiles, 403)
	f.grant("inventory", "maya", false)
	f.call("owen", "PUT", path, `{"decision":"withdraw"}`, 200)
	f.call("maya", "POST", queryPath, otherFiles, 422)
	f.call("leo", "POST", queryPath, otherFiles, 200)
}

func TestRetireLearning(t *testing.T) {
	f, path := pendingFiles(t)
	f.call("owen", "PUT", path, `{"decision":"reject"}`, 200)
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 404)
	f.call("leo", "POST", nominations, sourceFiles, 200)
	f.setDomain("holdings", false)
	f.setDomain("holdings", true)
	if got := f.call("owen", "GET", queue, "", 200); got != "[]" {
		t.Fatal(got)
	}
	f.call("maya", "POST", queryPath, otherFiles, 422)
}

func TestSharedReviewChange(t *testing.T) {
	f, path := pendingFiles(t)
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 200)
	f.call("maya", "POST", queryPath, otherFiles, 200)
	f.setDomain("holdings", true)
	f.call("maya", "POST", queryPath, otherFiles, 422)
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 404)
}
