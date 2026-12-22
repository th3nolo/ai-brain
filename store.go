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
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mattn/go-sqlite3"
)

//go:embed schema.sql
var schema string

//go:embed analytics.sql
var analyticsSchema string

//go:embed security.sql
var securitySchema string

//go:embed dimensions.sql
var dimensionsSchema string

//go:embed context.sql
var contextSchema string

//go:embed memory.sql
var memorySchema string

//go:embed semantic.sql
var semanticSchema string

//go:embed feedback.sql
var feedbackSchema string

//go:embed collective.sql
var collectiveSchema string

//go:embed impact.sql
var impactSchema string

//go:embed knowledge.sql
var knowledgeSchema string

//go:embed brain.sql
var brainSchema string

//go:embed vectors.sql
var vectorSchema string

func init() {
	sql.Register("wallcheck", &sqlite3.SQLiteDriver{ConnectHook: func(conn *sqlite3.SQLiteConn) error {
		_, err := conn.Exec("PRAGMA trusted_schema=OFF; PRAGMA temp_store=MEMORY", nil)
		return err
	}})
}

// SQLite opens its own sidecars. Keep the entire directory out of reach
// of other users and check existing files before letting SQLite open them.
func privateState(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("database directory must be owned by this user and mode 0700")
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		info, err = os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		st := info.Sys().(*syscall.Stat_t)
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 {
			return errors.New("database and sidecars must be private, singly linked regular files owned by this user (0600)")
		}
	}
	return nil
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func openDB(path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err = privateState(path); err != nil {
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
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("wallcheck", uri.String()+"?mode=rw&_secure_delete=on&_foreign_keys=on&_journal_mode=WAL&_synchronous=FULL&_busy_timeout=3000&_txlock=immediate")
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

// Append in user_version order. Each script sets its own version.
var migrations = [...]string{
	schema, analyticsSchema, securitySchema, dimensionsSchema, contextSchema,
	memorySchema, semanticSchema, feedbackSchema, collectiveSchema, impactSchema, knowledgeSchema, brainSchema, vectorSchema,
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
	if version < 0 || version > len(migrations) {
		return fmt.Errorf("unsupported database version %d", version)
	}
	for i := version; i < len(migrations); i++ {
		if _, err = tx.Exec(migrations[i]); err != nil {
			return fmt.Errorf("upgrade to v%d: %w", i+1, err)
		}
		// Upgrade events began at v3, which recorded the original database version.
		if i < 2 {
			continue
		}
		from := i
		if i == 2 {
			from = version
		}
		if err = audit(tx, "@operator", "schema.upgrade", strconv.Itoa(i+1), map[string]int{"from": from}); err != nil {
			return err
		}
	}
	// Do not accept new writes if a required policy object is missing.
	var objects int
	err = tx.QueryRow(`SELECT count(*) FROM sqlite_schema
 WHERE (type='trigger' AND name IN ('remember_source','disable_person','record_work_day','withdraw_guidance','forget_person','expire_learnings','issue_generation','renew_generation'))
 OR (type='view' AND name IN ('readable','cleared','required','clearance','dim_resource','fact_inventory','fact_worklog','brain_readers'))`).Scan(&objects)
	if err != nil {
		return err
	}
	if objects != 16 {
		return errors.New("incomplete enforcement schema")
	}
	return tx.Commit()
}

func newID() string {
	var raw [16]byte
	rand.Read(raw[:])
	return hex.EncodeToString(raw[:])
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
const defaultTTL = 24 * time.Hour

func manage(db *sql.DB, args []string, ttl time.Duration) (string, error) {
	if ttl < time.Minute || ttl > 30*24*time.Hour || ttl%time.Second != 0 {
		return "", errors.New("token lifetime must be 1m to 720h in whole seconds")
	}
	if len(args) < 2 || !identifier.MatchString(args[1]) {
		return "", errors.New(usage)
	}
	op, id := args[0], args[1]
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var token string
	var key []byte
	var expiry int64
	var detail any
	switch op {
	case "add", "add-admin", "rotate", "enable":
		var raw [32]byte
		rand.Read(raw[:])
		token = hex.EncodeToString(raw[:])
		digest := sha256.Sum256([]byte(token))
		key = digest[:]
		expiry = time.Now().Add(ttl).Unix()
		detail = map[string]int64{"expires_at": expiry}
	}
	switch op {
	case "add", "add-admin":
		if len(args) != 3 || !validEmail(args[2]) {
			return "", errors.New(usage)
		}
		_, err = tx.Exec("INSERT INTO people(id,email,admin,digest,token_expires) VALUES(?,?,?,?,?)", id, strings.ToLower(args[2]), op == "add-admin", key, expiry)
	case "rotate", "disable", "enable":
		if len(args) != 2 {
			return "", errors.New(usage)
		}
		var res sql.Result
		res, err = tx.Exec("UPDATE people SET digest=?,token_expires=? WHERE id=? AND (digest IS NULL)=?", key, expiry, id, op == "enable")
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				return "", errors.New("unknown user or incompatible account state")
			}
		}
	case "team":
		if len(args) > 2002 {
			return "", errors.New("team member limit is 2000")
		}
		detail = args[2:]
		if _, err = tx.Exec("DELETE FROM teams WHERE team=?", id); err != nil {
			return "", err
		}
		for _, member := range args[2:] {
			var added string
			if err = tx.QueryRow("INSERT INTO teams SELECT ?,id FROM people WHERE id=? AND digest IS NOT NULL RETURNING person", id, member).Scan(&added); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return "", errors.New("unknown or disabled member")
				}
				return "", err
			}
		}
	default:
		return "", errors.New(usage)
	}
	if err != nil {
		return "", err
	}
	if err = audit(tx, "@operator", op, id, detail); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

var address = regexp.MustCompile(`^[a-zA-Z0-9_.+%-]+@[a-zA-Z0-9.-]+$`)

func validEmail(s string) bool { return len(s) <= 254 && address.MatchString(s) }
