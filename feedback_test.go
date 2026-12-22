package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const projectFix = `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'project'"}`

func (f *fixture) matchFile(user, q string) string {
	f.t.Helper()
	var out choices
	body := fmt.Sprintf(`{"question":%q}`, q)
	if err := json.Unmarshal([]byte(f.call(user, "POST", matchPath, body, 200)), &out); err != nil {
		f.t.Fatal(err)
	}
	for _, item := range out.Items {
		if strings.Contains(item.SQL, "'file'") {
			return fmt.Sprintf(`{"question":%q,"match":%q}`, q, item.ID)
		}
	}
	return ""
}

func TestEmbeddingFeedback(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	const question = `{"question":"Give me a tally of the files at my disposal"}`
	match := f.matchFile("leo", tally)
	f.call("leo", "POST", planPath, match, 200)
	f.call("leo", "POST", queryPath, question, 422)
	first := f.results("leo", queryPath, match)
	again := f.results("leo", queryPath, question)
	if again.Provenance.Route != "memory" || again.QueryID == first.QueryID || again.SQL != first.SQL {
		t.Fatal(again)
	}
	path := "/analytics/feedback/" + first.QueryID
	f.call("maya", "PUT", path, projectFix, 404)
	f.call("leo", "PUT", path, `{"reason":"metric","corrected_sql":"SELECT COUNT(*) FROM worklog"}`, 403)
	f.call("leo", "PUT", path, `{"reason":"filter","corrected_sql":"SELECT owner_email, COUNT(*) FROM inventory GROUP BY owner_email"}`, 403)
	for range 2 {
		f.call("leo", "PUT", path, projectFix, 200)
	}
	f.call("leo", "PUT", "/analytics/feedback/"+again.QueryID, projectFix, 409)
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	fixed := f.results("leo", queryPath, question)
	if !strings.Contains(fixed.SQL, "'project'") || fixed.Provenance.Route != "memory" {
		t.Fatal(fixed)
	}
	f.call("maya", "POST", queryPath, question, 422)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.call("leo", "POST", queryPath, question, 403)
	f.call("leo", "PUT", "/analytics/feedback/"+fixed.QueryID, projectFix, 403)
	f.grant("inventory", "leo", false)
	f.setDomain("holdings", true)
	f.call("leo", "POST", queryPath, question, 422)
	if strings.Contains(f.call("owen", "GET", "/audit", "", 200), tally) {
		t.Fatal("question in audit")
	}
}

func TestIndependentEmbeddingFeedback(t *testing.T) {
	f, path := pendingFiles(t)
	const q = "Tally the material I have permission to view"
	const body = `{"question":"Tally the material I have permission to view"}`
	match := f.results("leo", queryPath, f.matchFile("leo", q))
	f.call("leo", "PUT", "/analytics/feedback/"+match.QueryID, projectFix, 200)
	if got := f.results("leo", queryPath, body); !strings.Contains(got.SQL, "'project'") {
		t.Fatal(got)
	}
	if got := f.results("leo", queryPath, sourceFiles); !strings.Contains(got.SQL, "'file'") {
		t.Fatal(got)
	}
	f.call("owen", "PUT", path, `{"decision":"approve"}`, 200)
	shared := f.results("maya", queryPath, f.matchFile("maya", q))
	f.call("maya", "PUT", "/analytics/feedback/"+shared.QueryID, projectFix, 200)
	if got := f.results("maya", queryPath, body); !strings.Contains(got.SQL, "'project'") {
		t.Fatal(got)
	}
	f.call("owen", "PUT", path, `{"decision":"withdraw"}`, 200)
	f.call("maya", "POST", queryPath, body, 422)
	f.call("leo", "POST", queryPath, body, 200)
}

func TestDismissEmbedding(t *testing.T) {
	f, _, _, _ := workFixture(t)
	f.setDomain("holdings", true)
	first := f.results("leo", queryPath, f.matchFile("leo", tally))
	f.call("leo", "PUT", "/analytics/feedback/"+first.QueryID, `{"reason":"other"}`, 200)
	if f.matchFile("leo", tally) != "" || f.matchFile("maya", tally) == "" {
		t.Fatal("dismissal not scoped to caller")
	}
	if _, err := f.db.Exec("UPDATE question_memory SET created=unixepoch()-30*86400"); err != nil {
		t.Fatal(err)
	}
	if f.matchFile("leo", tally) == "" {
		t.Fatal("dismissal did not expire")
	}
}

func TestLegacyEmbeddingFeedback(t *testing.T) {
	f, _ := pendingFiles(t)
	source := f.results("leo", queryPath, sourceFiles)
	// Pre-v8 confirmations recorded the source generation without a private copy.
	for _, id := range []string{"old1", "old2"} {
		data := fmt.Sprintf(`{"query_id":%q,"route":"embedding","guidance":{"generation":%q}}`, id, source.Provenance.Guidance.Generation)
		if _, err := f.db.Exec("INSERT INTO audit(actor,action,target,detail) VALUES('leo','analytics.query','inventory',?)", data); err != nil {
			t.Fatal(err)
		}
	}
	f.call("leo", "PUT", "/analytics/feedback/old1", projectFix, 409)
	f.call("leo", "PUT", "/analytics/feedback/old2", `{"reason":"filter"}`, 200)
	if got := f.results("leo", queryPath, sourceFiles); got.SQL != source.SQL {
		t.Fatal(got)
	}
}
