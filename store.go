package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schema string

//go:embed analytics.sql
var analyticsSchema string

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func openDB(path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err == nil {
		if err = file.Close(); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("database must be a private regular file (0600)")
	}
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite3", uri.String()+"?_foreign_keys=on&_journal_mode=WAL&_synchronous=FULL&_busy_timeout=3000&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	// One bounded queue, one total order for reads and writes. No policy cache.
	db.SetMaxOpenConns(1)
	if err = migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err = tx.Exec(schema); err != nil {
			return err
		}
		fallthrough
	case 1:
		if _, err = tx.Exec(analyticsSchema); err != nil {
			return err
		}
	case 2:
	default:
		return fmt.Errorf("unsupported database version %d", version)
	}
	return tx.Commit()
}

func audit(tx *sql.Tx, actor, action, target string, detail any) error {
	value, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO audit(actor,action,target,detail) VALUES(?,?,?,?)", actor, action, target, string(value))
	return err
}

// Provisioning is local only. The database retains only a digest of each random token.
func manage(db *sql.DB, args []string) (string, error) {
	if len(args) < 2 || !identifier.MatchString(args[1]) {
		return "", errors.New(usage)
	}
	op, id := args[0], args[1]
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var raw [32]byte
	rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(token))
	switch op {
	case "add", "add-admin":
		if len(args) != 3 || !validEmail(args[2]) {
			return "", errors.New(usage)
		}
		_, err = tx.Exec("INSERT INTO people VALUES(?,?,?,?)", id, strings.ToLower(args[2]), op == "add-admin", digest[:])
	case "rotate", "disable":
		if len(args) != 2 {
			return "", errors.New(usage)
		}
		key := digest[:]
		if op == "disable" {
			token = ""
			key = nil
		}
		var res sql.Result
		res, err = tx.Exec("UPDATE people SET digest=? WHERE id=?", key, id)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				return "", errors.New("unknown user")
			}
		}
	case "team":
		token = ""
		if _, err = tx.Exec("DELETE FROM teams WHERE team=?", id); err != nil {
			return "", err
		}
		for _, member := range args[2:] {
			if _, err = tx.Exec("INSERT INTO teams VALUES(?,?)", id, member); err != nil {
				return "", err
			}
		}
	default:
		return "", errors.New(usage)
	}
	if err != nil {
		return "", err
	}
	if err = audit(tx, "@operator", op, id, args[2:]); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

var address = regexp.MustCompile(`^[a-zA-Z0-9_.+%-]+@[a-zA-Z0-9.-]+$`)

func validEmail(s string) bool { return len(s) <= 254 && address.MatchString(s) }
