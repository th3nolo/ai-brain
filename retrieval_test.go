package main

import (
	"database/sql"
	"net/http/httptest"
	"testing"
)

// Many distinct phrases can point at one plan. Measure the full per-domain
// candidate scan, excluding network/model time and fixture setup.
func BenchmarkRepeatedPlans(b *testing.B) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if err = migrate(db); err != nil {
		b.Fatal(err)
	}
	v, err := compileDomain(domains[0], access{Approved: []string{"kind", "matter"}})
	if err != nil {
		b.Fatal(err)
	}
	if _, err = db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<256)
 INSERT INTO question_memory(actor,fingerprint,domain,revision,review_version,generation,statement)
 SELECT 'reader',randomblob(32),?,?,0,cast(i as text),? FROM n`, v.Bundle.ID, v.Bundle.Revision, v.Bundle.Examples[0].SQL); err != nil {
		b.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	r := &request{Request: httptest.NewRequest("POST", "/", nil), tx: tx, user: "reader"}
	key, err := memoryKey(r)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		var out choices
		if err = out.addDomain(r, "Give me a tally of my holdings", key, v.Bundle); err != nil || len(out.Items) != len(v.Bundle.Examples) || out.Items[0].Source != "personal" {
			b.Fatal(err, out)
		}
	}
}
