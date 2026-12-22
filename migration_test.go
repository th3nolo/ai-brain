package main

import (
	"database/sql"
	"strconv"
	"testing"
)

func TestMigrationPaths(t *testing.T) {
	for start := 0; start <= len(migrations); start++ {
		t.Run(strconv.Itoa(start), func(t *testing.T) {
			db, err := sql.Open("wallcheck", ":memory:?_foreign_keys=on")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, script := range migrations[:start] {
				if _, err = db.Exec(script); err != nil {
					t.Fatal(err)
				}
			}
			checkVersion := func(want int) {
				t.Helper()
				var version int
				if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != want {
					t.Fatalf("version %d, want %d: %v", version, want, err)
				}
			}
			checkVersion(start)
			for range 2 {
				if err := migrate(db); err != nil {
					t.Fatal(err)
				}
				checkVersion(len(migrations))
			}
			rows, err := db.Query("SELECT target,json_extract(detail,'$.from') FROM audit WHERE action='schema.upgrade' ORDER BY seq")
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			prev := start
			for rows.Next() {
				var from, to int
				if err := rows.Scan(&to, &from); err != nil {
					t.Fatal(err)
				}
				if from != prev || to != max(3, prev+1) {
					t.Fatalf("unexpected upgrade %d to %d after v%d", from, to, prev)
				}
				prev = to
			}
			if err := rows.Err(); err != nil || prev != len(migrations) {
				t.Fatalf("last upgrade v%d: %v", prev, err)
			}
		})
	}
}
