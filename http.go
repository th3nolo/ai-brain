package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type failure struct {
	status  int
	message string
}

func (e failure) Error() string { return e.message }

var (
	missing   = failure{404, "not found"}
	invalid   = failure{400, "invalid request"}
	forbidden = failure{403, "permission denied"}
	blocked   = failure{403, "an ethical wall prevents sharing"}
	conflict  = failure{409, "wall version conflict"}
	busy      = failure{503, "service unavailable"}
)

type request struct {
	*http.Request
	tx    *sql.Tx
	user  string
	admin bool
	body  []byte
}
type endpoint func(*request) (any, error)

func api(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			reply(w, nil, busy)
			return
		}
		reply(w, map[string]bool{"ok": true}, nil)
	})
	slots := make(chan struct{}, 32)
	handle := func(pattern string, fn endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				reply(w, nil, busy)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
			result, err := execute(db, r, fn)
			reply(w, result, err)
		})
	}
	handle("GET /v1/matters", listMatters)
	handle("PUT /v1/matters/{matter}", putMatter)
	handle("GET /v1/matters/{matter}/wall", getWall)
	handle("PUT /v1/matters/{matter}/wall", putWall)
	handle("GET /v1/audit", listAudit)
	handle("POST /v1/resources", createResource)
	handle("GET /v1/resources", listResources)
	handle("GET /v1/resources/{id}", getResource)
	handle("GET /v1/resources/{id}/context", retrieve)
	handle("PUT /v1/resources/{id}/sources/{source}", sourceLink)
	handle("DELETE /v1/resources/{id}/sources/{source}", sourceLink)
	handle("PUT /v1/resources/{id}/shares/{kind}/{target}", share)
	handle("DELETE /v1/resources/{id}/shares/{kind}/{target}", share)
	handle("GET /v1/analytics/catalog", catalog)
	handle("PUT /v1/analytics/catalog/{dataset}", reviewDataset)
	handle("PUT /v1/analytics/grants/{dataset}/{person}", datasetGrant)
	handle("DELETE /v1/analytics/grants/{dataset}/{person}", datasetGrant)
	handle("PUT /v1/resources/{id}/events/{event}", ingestWork)
	handle("POST /v1/analytics/query", queryAnalytics)
	handle("POST /v1/analytics/reports", saveReport)
	handle("GET /v1/analytics/reports/{report}", viewReport)
	handle("DELETE /v1/analytics/reports/{report}", deleteReport)
	return mux
}

// Read the bounded request before acquiring SQLite's writer lock. Verify identity,
// authorize and run the operation in a single transaction. Never stream a partial result.
func execute(db *sql.DB, r *http.Request, fn endpoint) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	unauthorized := failure{401, "authentication required"}
	if !ok || len(token) != 64 || len(r.Header.Values("Authorization")) != 1 {
		return nil, unauthorized
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return nil, failure{413, "request too large"}
		}
		return nil, invalid
	}
	if len(body) > 0 {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			return nil, failure{415, "expected application/json"}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	req := &request{Request: r.WithContext(ctx), tx: tx, body: body}
	digest := sha256.Sum256([]byte(token))
	err = tx.QueryRowContext(ctx, "SELECT id,admin FROM people WHERE digest=?", digest[:]).Scan(&req.user, &req.admin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, unauthorized
	}
	if err != nil {
		return nil, err
	}
	// Persist an authenticated analytics denial without committing a partial
	// mutation. Only the route template goes into the denial record.
	analytics := strings.HasPrefix(r.URL.Path, "/v1/analytics/")
	if analytics {
		if _, err = tx.ExecContext(ctx, "SAVEPOINT operation"); err != nil {
			return nil, err
		}
	}
	result, err := fn(req)
	if err != nil {
		var reason failure
		if errors.Is(err, sql.ErrNoRows) {
			err = missing
		}
		if !analytics || !errors.As(err, &reason) || reason.status >= 500 {
			return nil, err
		}
		if _, e := tx.ExecContext(ctx, "ROLLBACK TO operation"); e != nil {
			return nil, e
		}
		if e := audit(tx, req.user, "analytics.denied", r.Pattern, reason.status); e != nil {
			return nil, e
		}
		if e := tx.Commit(); e != nil {
			return nil, e
		}
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func reply(w http.ResponseWriter, result any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	code := 200
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = missing
		}
		var problem failure
		if !errors.As(err, &problem) {
			log.Printf("operation failed (%T)", err)
			problem = busy
		}
		code = problem.status
		if code == 401 {
			w.Header().Set("WWW-Authenticate", "Bearer")
		}
		result = map[string]string{"error": problem.message}
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(result)
}

// All write bodies are flat objects. Reject duplicate or mixed-case keys,
// unknown fields, null values and trailing JSON before applying any changes.
func (r *request) decode(to any) error {
	if !utf8.Valid(r.body) || !json.Valid(r.body) {
		return invalid
	}
	d := json.NewDecoder(bytes.NewReader(r.body))
	if first, err := d.Token(); err != nil || first != json.Delim('{') {
		return invalid
	}
	seen := make(map[string]bool)
	for d.More() {
		name, err := d.Token()
		key, ok := name.(string)
		if err != nil || !ok || key != strings.ToLower(key) || seen[key] {
			return invalid
		}
		seen[key] = true
		var value json.RawMessage
		if err = d.Decode(&value); err != nil || string(value) == "null" {
			return invalid
		}
	}
	d = json.NewDecoder(bytes.NewReader(r.body))
	d.DisallowUnknownFields()
	if err := d.Decode(to); err != nil {
		return invalid
	}
	return nil
}

func (r *request) event(action, target string, detail any) (any, error) {
	if err := audit(r.tx, r.user, action, target, detail); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}
