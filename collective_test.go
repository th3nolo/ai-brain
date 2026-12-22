package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const vote = `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = 'project'","contribute":true}`
const projectQuestion = `{"question":"Show the number of projects"}`

func collectiveFixture(t *testing.T) *fixture {
	t.Helper()
	f, _, _, _ := workFixture(t)
	f.keys["ivy"] = f.cli("add", "ivy", "ivy@firm.example")
	f.grant("inventory", "nora", false)
	f.grant("inventory", "ivy", false)
	f.setDomain("holdings", true)
	return f
}

func (f *fixture) correctMatch(actor, phrase, body string) string {
	f.t.Helper()
	m := f.matchFile(actor, phrase)
	if m == "" {
		f.t.Fatal("no file candidate", actor)
	}
	got := f.results(actor, queryPath, m)
	path := "/analytics/feedback/" + got.QueryID
	f.call(actor, "PUT", path, body, 200)
	return path
}

func (f *fixture) oneProposal() learning {
	f.t.Helper()
	raw := f.call("owen", "GET", queue, "", 200)
	var all []learning
	if err := json.Unmarshal([]byte(raw), &all); err != nil || len(all) != 1 || !all[0].Collective || all[0].State != "pending" || all[0].Reason != "filter" || !strings.Contains(all[0].Previous, "'file'") || !strings.Contains(all[0].SQL, "'project'") {
		f.t.Fatal(raw, err)
	}
	for _, secret := range []string{"leo", "maya", "nora", "private-", "query_id", "fingerprint", "rows", "contributors"} {
		if strings.Contains(raw, secret) {
			f.t.Fatal("unexpected review detail", secret)
		}
	}
	return all[0]
}

func (f *fixture) emptyQueue() {
	f.t.Helper()
	if got := f.call("owen", "GET", queue, "", 200); got != "[]" {
		f.t.Fatal(got)
	}
}

func TestCollectiveLifecycle(t *testing.T) {
	f := collectiveFixture(t)
	path := f.correctMatch("leo", "private-one files", vote)
	f.call("leo", "PUT", path, vote, 200)
	f.call("leo", "PUT", path, projectFix, 409)
	f.correctMatch("leo", "private-two files", vote)
	f.correctMatch("maya", "private-three files", vote)
	f.correctMatch("nora", "private-four files", projectFix)
	f.emptyQueue()
	f.correctMatch("nora", "private-five files", vote)
	proposal := f.oneProposal()
	decision := queue + "/" + proposal.ID
	approve := `{"decision":"approve"}`
	f.call("ivy", "POST", queryPath, projectQuestion, 422)
	f.keys["admin2"] = f.cli("add-admin", "admin2", "admin2@firm.example")
	for _, actor := range []string{"admin2", "maya"} {
		f.call(actor, "GET", queue, "", 403)
		f.call(actor, "PUT", decision, approve, 403)
	}
	f.call("owen", "DELETE", "/analytics/grants/inventory/nora", "", 200)
	f.emptyQueue()
	f.call("owen", "PUT", decision, approve, 404)
	f.grant("inventory", "nora", false)
	f.call("owen", "PUT", decision, approve, 200)
	f.call("owen", "PUT", decision, approve, 409)
	// Ivy is outside matter A and Maya can see its project.
	for actor, want := range map[string]int64{"ivy": 0, "maya": 1} {
		got := f.results(actor, queryPath, projectQuestion)
		if got.Provenance.Route != "shared" || got.Rows[0].Value != want || got.Provenance.Guidance.Learning != proposal.ID {
			t.Fatal(actor, got)
		}
	}
	f.call("owen", "PUT", decision, `{"decision":"withdraw"}`, 200)
	f.emptyQueue()
	f.call("ivy", "POST", queryPath, projectQuestion, 422)
}

func TestCollectiveEvidence(t *testing.T) {
	for _, scenario := range []string{"expired", "disabled", "dismissed", "replaced", "rejected", "review", "different reason", "expired grant"} {
		t.Run(scenario, func(t *testing.T) {
			f := collectiveFixture(t)
			for _, actor := range []string{"leo", "maya", "nora"} {
				f.correctMatch(actor, "private files", vote)
			}
			id := f.oneProposal().ID
			switch scenario {
			case "expired", "expired grant":
				stmt := "UPDATE question_memory SET created=unixepoch()-30*86400 WHERE actor='leo'"
				if scenario == "expired grant" {
					stmt = "UPDATE dataset_grants SET expires=unixepoch()-1 WHERE person='leo'"
				}
				if _, err := f.db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				f.cli("disable", "leo")
			case "dismissed", "replaced":
				got := f.results("leo", queryPath, `{"question":"private files"}`)
				feedback := `{"reason":"other"}`
				if scenario == "replaced" {
					feedback = `{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory"}`
				}
				f.call("leo", "PUT", "/analytics/feedback/"+got.QueryID, feedback, 200)
			case "rejected":
				f.call("owen", "PUT", queue+"/"+id, `{"decision":"reject"}`, 200)
			case "review":
				f.setDomain("holdings", true)
			case "different reason":
				if _, err := f.db.Exec(`UPDATE query_feedback SET reason='other' WHERE query_seq IN (SELECT seq FROM audit WHERE actor='leo')`); err != nil {
					t.Fatal(err)
				}
			}
			f.emptyQueue()
			f.call("owen", "PUT", queue+"/"+id, `{"decision":"approve"}`, 404)
		})
	}
}

func TestCollectiveInput(t *testing.T) {
	f := collectiveFixture(t)
	answer := f.results("leo", queryPath, f.matchFile("leo", tally))
	path := "/analytics/feedback/" + answer.QueryID
	for _, sql := range []string{"", answer.SQL, "SELECT COUNT(*) FROM worklog", "SELECT owner_email, COUNT(*) FROM inventory GROUP BY owner_email"} {
		f.call("leo", "PUT", path, fmt.Sprintf(`{"reason":"filter","corrected_sql":%q,"contribute":true}`, sql), 400)
	}
	if _, _, ok := correctionPlans("SELECT COUNT(*) FROM worklog", "SELECT COUNT(*) FROM worklog WHERE day BETWEEN '2026-01-01' AND '2026-01-02'"); ok {
		t.Fatal("accepted a date range")
	}
	f.call("leo", "PUT", path, vote, 200)
}
