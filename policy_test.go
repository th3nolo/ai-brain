package main

import (
	"fmt"
	"path/filepath"
	"testing"
)

// Cross the two matter gates with every grant path. Exercise the SQL view
// directly so a change to a JOIN cannot hide behind Go response filtering.
func TestReadMatrix(t *testing.T) {
	db, err := openDB(filepath.Join(privateDir(t), "matrix.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`
 INSERT INTO people(id,email,admin,digest) VALUES('owner','owner@firm.example',0,randomblob(32));
 INSERT INTO matters VALUES('A','Test','One',''),('B','Test','Two','');
 INSERT INTO resources VALUES('chat','owner','A','chat','Summary','',0),
                             ('file','owner','B','file','Input','',0);
 INSERT INTO sources VALUES('chat','file');`)
	const (
		direct = 1 << iota
		teamShare
		teamMember
		admin
		combinations
	)
	for mask := range combinations {
		id := fmt.Sprint(mask)
		exec("INSERT INTO people(id,email,admin,digest) VALUES(?,?,?,randomblob(32))", id, id+"@firm.example", mask&admin != 0)
		if mask&direct != 0 {
			exec("INSERT INTO direct_shares VALUES('chat',?)", id)
		}
		if mask&teamShare != 0 {
			exec("INSERT INTO team_shares VALUES('chat',?)", id)
		}
		if mask&teamMember != 0 {
			exec("INSERT INTO teams VALUES(?,?)", id, id)
		}
	}
	type policy struct {
		mode         string
		member, pass bool
	}
	cases := []policy{
		{"pending", false, false}, {"open", false, true},
		{"include", false, false}, {"include", true, true},
		{"exclude", false, true}, {"exclude", true, false},
	}
	install := func(code string, p policy) {
		exec("DELETE FROM members WHERE matter=?", code)
		exec("DELETE FROM walls WHERE matter=?", code)
		if p.mode == "pending" {
			return
		}
		exec("INSERT INTO walls VALUES(?,?,1)", code, p.mode)
		if p.member {
			exec("INSERT INTO members SELECT ?,id FROM people", code)
		}
	}
	for _, detached := range []bool{false, true} {
		if detached {
			exec("DELETE FROM sources")
		}
		for _, a := range cases {
			install("A", a)
			for _, b := range cases {
				install("B", b)
				for mask := range combinations {
					var count int
					err = tx.QueryRow("SELECT count(*) FROM readable WHERE person=? AND resource='chat'", fmt.Sprint(mask)).Scan(&count)
					if err != nil {
						t.Fatal(err)
					}
					grant := mask&direct != 0 || (mask&teamMember != 0 && mask&teamShare != 0)
					want := grant && a.pass && b.pass
					if count > 1 || (count == 1) != want {
						t.Fatalf("detached=%t A=%+v B=%+v grants=%04b: got %d rows, expected readable=%t", detached, a, b, mask, count, want)
					}
				}
			}
		}
	}
}
