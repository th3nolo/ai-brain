package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

// Independent oracle for the synthetic viewer. The fixture grants Leo all
// resources under A and none under B. Neither the planner, production views
// nor their calendar expressions are used to derive expected rows.
var referenceSQL = map[string]string{
	"items":         "SELECT '',count(*) FROM items",
	"files":         "SELECT '',count(*) FROM items WHERE kind='file'",
	"by-matter":     "SELECT matter,count(*) FROM items GROUP BY matter ORDER BY 2 DESC,1",
	"entries":       "SELECT '',count(*) FROM logs",
	"entries-files": "SELECT '',count(*) FROM logs WHERE kind='file'",
	"month":         "SELECT strftime('%Y-%m',day),count(*) FROM logs GROUP BY 1 ORDER BY 2 DESC,1",
	"minutes":       "SELECT '',sum(minutes) FROM logs",
	"quarter": `SELECT CASE WHEN day<'2024-04-01' THEN '2024-Q1' ELSE '2024-Q2' END,sum(minutes)
 FROM logs GROUP BY 1 ORDER BY 2 DESC,1`,
	"ranking": "SELECT matter,sum(minutes) FROM logs GROUP BY 1 ORDER BY 2 DESC,1 LIMIT 5",
}

func (f *fixture) reference(name string) []queryRow {
	f.t.Helper()
	text, ok := referenceSQL[name]
	if !ok {
		f.t.Fatal("unknown reference", name)
	}
	rows, err := f.db.Query(`WITH items AS (SELECT id,kind,matter FROM resources WHERE matter='A'),
 logs AS (SELECT day,minutes,kind,matter FROM work_events JOIN items ON resource=id) ` + text)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var result []queryRow
	for rows.Next() {
		var row queryRow
		if err = rows.Scan(&row.Group, &row.Value); err != nil {
			f.t.Fatal(err)
		}
		result = append(result, row)
	}
	if err = rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return result
}

type evalCase struct{ ID, Class, Question, Domain, Example, Gold, Why string }

func TestAnalystTrials(t *testing.T) {
	data, err := os.ReadFile("test/analyst.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []evalCase
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	f, _, _, _ := workFixture(t)
	for _, d := range domains {
		f.setDomain(d.ID, true)
	}
	claimed := map[string]bool{}
	covered := map[string]bool{}
	for _, c := range cases {
		if c.Why == "" || c.Question == "" || c.ID == "" || claimed[c.ID] {
			t.Fatal("missing case metadata or duplicate ID", c.ID)
		}
		claimed[c.ID] = true
		if c.Class == "answer" {
			covered[c.Example] = true
		}
		t.Run(c.ID, func(t *testing.T) {
			for trial := 1; trial <= 3; trial++ {
				var want []queryRow
				if c.Class == "answer" {
					want = f.reference(c.Gold)
				}
				body, _ := json.Marshal(map[string]string{"question": c.Question})
				start := time.Now()
				w := f.do("leo", "POST", queryPath, string(body))
				var got queryResult
				var problem struct{ Error string }
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
					t.Fatal(err)
				}
				outcome := "pass"
				switch c.Class {
				case "answer":
					switch {
					case w.Code != 200:
						outcome = "execution"
					case got.Provenance.Domain != c.Domain || got.Provenance.Guidance == nil || got.Provenance.Guidance.Example != c.Example:
						outcome = "routing"
					case len(got.Rows) != len(want) || got.Truncated:
						outcome = "cardinality"
					case !slices.Equal(want, got.Rows):
						outcome = "value_or_order"
					}
				case "clarify", "decline":
					expected := clarify
					if c.Class == "decline" {
						expected = uncovered
					}
					if w.Code != 422 || problem.Error != expected.message || got.SQL != "" || got.Rows != nil || got.QueryID != "" {
						outcome = "response_policy"
					}
				default:
					t.Fatal("unknown case class")
				}
				trace := map[string]any{"id": c.ID, "class": c.Class, "trial": trial, "outcome": outcome, "status": w.Code,
					"elapsed_us": time.Since(start).Microseconds(), "domain": got.Provenance.Domain, "guidance": got.Provenance.Guidance,
					"sql": got.SQL, "expected": want, "actual": got.Rows}
				encoded, err := json.Marshal(trace)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("WALLCHECK_TRIAL %s", encoded)
				if outcome != "pass" {
					t.Errorf("trial %d failed (%s), %s", trial, outcome, c.Why)
				}
			}
		})
	}
	for _, d := range domains {
		for _, e := range d.Examples {
			if !covered[e.ID] {
				t.Errorf("no case for example %s", e.ID)
			}
		}
	}
}
