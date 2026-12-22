package main

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExpiryAndExplicitReenable(t *testing.T) {
	f := setup(t)
	f.review("inventory", "kind")
	f.grant("inventory", "leo", false)
	id := f.create("file", "A", false)
	path := f.group(id)
	share := path + "/shares/user/leo"
	f.call("maya", "PUT", share, "", 200)
	f.call("leo", "GET", path, "", 200)
	for _, ttl := range []time.Duration{-time.Minute, time.Second, time.Minute + time.Millisecond, 721 * time.Hour} {
		if _, err := manage(f.db, []string{"rotate", "leo"}, ttl); err == nil {
			t.Fatal("unbounded or invalid ttl")
		}
	}
	if _, err := f.db.Exec("UPDATE people SET token_expires=unixepoch() WHERE id='leo'"); err != nil {
		t.Fatal(err)
	}
	f.call("leo", "GET", path, "", 401)
	f.call("leo", "POST", queryPath, `{"question":"count resources"}`, 401)
	f.keys["leo"] = f.cli("rotate", "leo")
	f.call("leo", "GET", path, "", 200)
	f.cli("disable", "leo")
	f.call("maya", "PUT", share, "", 403)
	f.call("owen", "PUT", "/analytics/grants/inventory/leo", `{"version":1,"ttl_seconds":60}`, 404)
	if _, err := manage(f.db, []string{"rotate", "leo"}, defaultTTL); err == nil {
		t.Fatal("rotation must not enable a disabled identity")
	}
	if _, err := manage(f.db, []string{"team", "deal", "leo"}, defaultTTL); err == nil {
		t.Fatal("disabled team member accepted")
	}
	f.keys["leo"] = f.cli("enable", "leo")
	f.call("leo", "GET", path, "", 404)
	f.call("leo", "POST", queryPath, `{"question":"count resources"}`, 403)
	f.call("maya", "PUT", share, "", 200)
	f.call("leo", "GET", path, "", 200)
	f.call("maya", "PUT", "/resources/"+f.create("file", "B", false)+"/shares/user/leo", "", 403)
}

func TestUpgradeV2TokenDeadlineAndCleanup(t *testing.T) {
	path := filepath.Join(privateDir(t), "old.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(schema + analyticsSchema + `
 INSERT INTO people VALUES('active','a@example.org',0,randomblob(32)),('disabled','d@example.org',0,NULL);
 INSERT INTO teams VALUES('t','disabled');
 INSERT INTO dataset_reviews VALUES('inventory',1);
 INSERT INTO dataset_grants VALUES('inventory','disabled',unixepoch()+60,0);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Unix()
	for i := range 2 {
		db, err = openDB(path)
		if err != nil {
			t.Fatal(err)
		}
		var deadline int64
		var leftover int
		if err = db.QueryRow(`SELECT token_expires, (SELECT count(*) FROM teams)+(SELECT count(*) FROM dataset_grants)
      FROM people WHERE id='active'`).Scan(&deadline, &leftover); err != nil {
			t.Fatal(err)
		}
		if leftover != 0 || (i == 0 && (deadline < before+86400 || deadline > time.Now().Unix()+86400)) || (i == 1 && deadline != 123) {
			t.Fatal("invalid migration", deadline, leftover)
		}
		if _, err = db.Exec("UPDATE people SET token_expires=123 WHERE id='active'"); err != nil {
			t.Fatal(err)
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadAndDenialAudit(t *testing.T) {
	f := setup(t)
	id := f.create("file", "A", false)
	path := "/resources/" + id
	f.call("maya", "GET", path, "", 200)
	f.call("leo", "GET", path, "", 404)
	f.call("leo", "GET", "/resources/untrusted-foreign-id", "", 404)
	f.call("leo", "GET", "/matters?q=private-phrase", "", 200)
	f.call("leo", "POST", "/resources", `{"kind":"chat","title":"rollback","matter":"A","sources":["untrusted-foreign-id"]}`, 404)
	if got := f.call("leo", "GET", "/resources", "", 200); got != "[]" {
		t.Fatal("partial write committed")
	}
	history := f.call("owen", "GET", "/audit", "", 200)
	if !strings.Contains(history, "access.read") || !strings.Contains(history, "access.denied") || !strings.Contains(history, `"detail":"`+id+`"`) {
		t.Fatal("missing access events")
	}
	for _, secret := range []string{"private-phrase", "untrusted-foreign-id", "content-A", "leo@firm.example", f.keys["maya"]} {
		if strings.Contains(history, secret) {
			t.Fatal("sensitive request data in audit log")
		}
	}
	if history != f.call("owen", "GET", "/audit", "", 200) {
		t.Fatal("export generated more events")
	}
	if _, err := f.db.Exec(`CREATE TRIGGER no_log BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT,'full'); END`); err != nil {
		t.Fatal(err)
	}
	if body := f.call("maya", "GET", path, "", 503); strings.Contains(body, "content-A") {
		t.Fatal("unaudited content returned")
	}
	if _, err := manage(f.db, []string{"disable", "maya"}, defaultTTL); err == nil {
		t.Fatal("unaudited disable")
	}
	if _, err := f.db.Exec("DROP TRIGGER no_log"); err != nil {
		t.Fatal(err)
	}
	f.call("maya", "GET", path, "", 200)
}

func TestStrictRequestContract(t *testing.T) {
	f := setup(t)
	for _, path := range []string{"/matters?q=a&q=b", "/matters?q=%00", "/matters?q=%ff", "/resources?limit=1", "/analytics/catalog?extra=1"} {
		f.call("leo", "GET", path, "", 400)
	}
	f.call("maya", "GET", "/resources", "{}", 400)
	f.call("maya", "DELETE", reportsPath+"/id", "{}", 400)
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"open","emails":[],"expected_verſion":1}`, 400)
	f.call("owen", "PUT", "/matters/A/wall", `{"mode":"include","emails":["K@firm.example"],"expected_version":1}`, 400)
	for header, status := range map[string]int{"Authorization": 401, "Content-Type": 400, "Content-Encoding": 400} {
		req := httptest.NewRequest("GET", "/v1/matters", nil)
		req.Header.Set("Authorization", "Bearer "+f.keys["maya"])
		req.Header.Set("Content-Type", "application/json")
		req.Header.Add(header, "extra")
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatal(header, w.Code)
		}
	}
}

func TestPrivateStorage(t *testing.T) {
	for _, which := range []string{"directory", "database", "hardlink", "-wal", "-shm", "-journal"} {
		t.Run(which, func(t *testing.T) {
			dir := privateDir(t)
			path := filepath.Join(dir, "data")
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			var err error
			switch which {
			case "directory":
				err = os.Chmod(dir, 0750)
			case "database":
				err = os.Chmod(path, 0640)
			case "hardlink":
				err = os.Link(path, path+".link")
			default:
				err = os.Symlink(path, path+which)
			}
			if err != nil {
				t.Fatal(err)
			}
			if db, err := openDB(path); err == nil {
				db.Close()
				t.Fatal("expected private storage error")
			}
		})
	}
}

func TestEnforcementPrerequisites(t *testing.T) {
	f := setup(t)
	for pragma, want := range map[string]int{"foreign_keys": 1, "secure_delete": 1, "trusted_schema": 0, "temp_store": 2} {
		var got int
		if err := f.db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil || got != want {
			t.Fatal(pragma, got, err)
		}
	}
	if _, err := f.db.Exec("DROP TRIGGER remember_source"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}
	if db, err := openDB(f.path); err == nil {
		db.Close()
		t.Fatal("missing provenance trigger accepted")
	}
}

func TestSocketOwnershipAndCleanup(t *testing.T) {
	dir := privateDir(t)
	path := filepath.Join(dir, "api.sock")
	if err := os.Chmod(dir, 0770); err != nil {
		t.Fatal(err)
	}
	if l, err := listen("", path); err == nil {
		l.Close()
		t.Fatal("accepted writable directory")
	}
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	l, err := listen("", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0660 {
		t.Fatal("socket permissions", err)
	}
	if other, err := listen("", path); err == nil {
		other.Close()
		t.Fatal("replaced existing listener")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("socket not cleaned up")
	}
}

func TestRestoredSnapshotPreservesDenials(t *testing.T) {
	f := setup(t)
	f.review("inventory", "kind")
	f.grant("inventory", "leo", false)
	file := f.create("file", "B", false)
	chat := f.group(f.create("chat", "A", false, file))
	f.call("maya", "DELETE", chat+"/sources/"+file, "", 200)
	f.call("owen", "DELETE", "/analytics/grants/inventory/leo", "", 200)
	f.cli("disable", "nora")

	// Use an independent, consistent SQLite image with no old sidecars.
	path := filepath.Join(privateDir(t), "snapshot.db")
	if _, err := f.db.Exec("VACUUM INTO ?", path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	restored := &fixture{t: t, path: path, keys: f.keys}
	restored.open()
	defer restored.db.Close()
	var integrity string
	if err := restored.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal(integrity, err)
	}
	if err := restored.db.QueryRow("PRAGMA foreign_key_check").Scan(); err != sql.ErrNoRows {
		t.Fatal(err)
	}
	restored.call("maya", "GET", chat, "", 200)
	restored.call("leo", "GET", chat, "", 404)
	restored.call("leo", "POST", queryPath, `{"question":"count resources"}`, 403)
	restored.call("nora", "GET", "/matters", "", 401)
}
