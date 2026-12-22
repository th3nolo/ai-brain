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
	"net/url"
	"regexp"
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
	unauthorized = failure{401, "authentication required"}
	missing      = failure{404, "not found"}
	invalid      = failure{400, "invalid request"}
	forbidden    = failure{403, "permission denied"}
	blocked      = failure{403, "an ethical wall prevents sharing"}
	conflict     = failure{409, "wall version conflict"}
	busy         = failure{503, "service unavailable"}
)

type request struct {
	*http.Request
	tx            *sql.Tx
	semantic      bool
	vectors       [][]byte
	user          string
	admin         bool
	body          []byte
	evidenceUntil int64  // Earliest deadline of a plan exposed by this transaction.
	secret        []byte // Lazy memory key, scoped to this transaction.
}

func (r *request) requireCurrent(until int64) {
	if r.evidenceUntil == 0 || until < r.evidenceUntil {
		r.evidenceUntil = until
	}
}

type endpoint func(*request) (any, error)

func api(db *sql.DB) http.Handler { return apiWithEncoder(db, nil) }

func apiWithEncoder(db *sql.DB, encode embedFunc) http.Handler {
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
			result, err := execute(db, r, fn, encode)
			reply(w, result, err)
		})
	}
	handle("PUT /v1/brain/spaces/{space}", configureSpace)
	handle("GET /v1/brain/spaces", brainSpaces)
	handle("PUT /v1/brain/spaces/{space}/sources/{origin}/{external}", syncBrainSource)
	handle("GET /v1/brain/sources/{id}", openBrainSource)
	handle("GET /v1/brain/spaces/{space}/imports/{origin}", importInventory)
	handle("POST /v1/brain/research", research)
	handle("POST /v1/brain/memories", proposeAnswer)
	handle("GET /v1/brain/spaces/{space}/reviews", pendingAnswers)
	handle("PUT /v1/brain/memories/{id}", reviewAnswer)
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
	handle("GET /v1/analytics/domains", listDomains)
	handle("POST /v1/analytics/learnings", nominate)
	handle("GET /v1/analytics/domains/{domain}/learnings", listLearnings)
	handle("GET /v1/analytics/domains/{domain}/impact", learningImpact)
	handle("PUT /v1/analytics/evaluations/{query}", evaluatePlan)
	handle("PUT /v1/analytics/domains/{domain}/learnings/{learning}", decideLearning)
	handle("GET /v1/analytics/outcomes", analystOutcomes)
	handle("PUT /v1/analytics/domains/{domain}", reviewDomain)
	handle("POST /v1/analytics/matches", listMatches)
	handle("POST /v1/analytics/knowledge", retrieveKnowledge)
	handle("DELETE /v1/analytics/memory", forgetMemory)
	handle("POST /v1/analytics/context", getContext)
	handle("POST /v1/analytics/plan", previewPlan)
	handle("POST /v1/analytics/query", queryAnalytics)
	handle("PUT /v1/resources/{id}/work-check", reconcileWork)
	handle("PUT /v1/analytics/feedback/{query}", queryFeedback)
	handle("GET /v1/analytics/quality", qualitySummary)
	handle("POST /v1/analytics/reports", saveReport)
	handle("GET /v1/analytics/reports/{report}", viewReport)
	handle("DELETE /v1/analytics/reports/{report}", deleteReport)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}

var bearer = regexp.MustCompile(`^[a-f0-9]{64}$`)
var fieldName = regexp.MustCompile(`^[a-z_]+$`)

// Parse once for validation. Query().Get otherwise silently discards syntax
// errors and picks the first of potentially conflicting values.
func validRequest(r *http.Request, body []byte) bool {
	if len(body) > 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodDelete) {
		return false
	}
	if len(r.Header.Values("Content-Encoding")) != 0 || len(r.Header.Values("Content-Type")) > 1 {
		return false
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return false
	}
	for name, values := range query {
		if len(values) != 1 || len(values[0]) > 256 || !utf8.ValidString(values[0]) || strings.ContainsRune(values[0], 0) {
			return false
		}
		switch name {
		case "q":
			if r.Pattern != "GET /v1/matters" && r.Pattern != "GET /v1/resources/{id}/context" && r.Pattern != "GET /v1/analytics/catalog" {
				return false
			}
		case "after":
			if r.Pattern != "GET /v1/matters" && r.Pattern != "GET /v1/resources" && r.Pattern != "GET /v1/audit" {
				return false
			}
		case "limit":
			if r.Pattern != "GET /v1/resources/{id}/context" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Read the bounded request before acquiring SQLite's writer lock. Verify identity,
// authorize and run the operation in a single transaction. Never stream a partial result.
func execute(db *sql.DB, r *http.Request, fn endpoint, encode embedFunc) (any, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")

	if !ok || !bearer.MatchString(token) || len(r.Header.Values("Authorization")) != 1 {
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
	if !validRequest(r, body) {
		return nil, invalid
	}
	if len(body) > 0 {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			return nil, failure{415, "expected application/json"}
		}
	}
	// Only validated, authenticated endpoints can produce an inference request.
	// Release SQLite during inference, then repeat the original operation with
	// the original credentials and body. A token, grant or revision may change.
	run := func(vectors [][]byte) (any, error) {
		return transaction(db, r, fn, body, token, encode != nil, vectors)
	}
	result, err := run(nil)
	job, ok := result.(inference)
	if err != nil || !ok {
		return result, err
	}
	if encode == nil {
		return nil, busy
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	vectors, err := encode(ctx, job)
	if err != nil || len(vectors) != len(job) {
		return nil, busy
	}
	for _, v := range vectors {
		if !validVector(v) {
			return nil, busy
		}
	}
	result, err = run(vectors)
	if _, ok = result.(inference); ok {
		return nil, busy
	}
	return result, err
}

func transaction(db *sql.DB, r *http.Request, fn endpoint, body []byte, token string, semantic bool, vectors [][]byte) (any, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	req := &request{Request: r.WithContext(ctx), tx: tx, body: body, semantic: semantic, vectors: vectors}
	digest := sha256.Sum256([]byte(token))
	var expires int64
	err = tx.QueryRowContext(ctx, "SELECT id,admin,token_expires FROM people WHERE digest=? AND token_expires>unixepoch()", digest[:]).Scan(&req.user, &req.admin, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, unauthorized
	}
	if err != nil {
		return nil, err
	}
	// Keep the denial event, roll back any writes made before the denial.
	if _, err = tx.ExecContext(ctx, "SAVEPOINT operation"); err != nil {
		return nil, err
	}
	result, err := fn(req)
	if err != nil {
		var reason failure
		if errors.Is(err, sql.ErrNoRows) {
			err = missing
		}
		if !errors.As(err, &reason) || reason.status >= 500 {
			return nil, err
		}
		if _, e := tx.ExecContext(ctx, "ROLLBACK TO operation"); e != nil {
			return nil, e
		}
		action := "access.denied"
		if strings.Contains(r.Pattern, " /v1/analytics/") || strings.Contains(r.Pattern, "/events/") {
			action = "analytics.denied"
		}
		var detail any = reason.status
		switch r.Pattern {
		case "POST /v1/analytics/query", "POST /v1/analytics/plan", "POST /v1/analytics/context", "GET /v1/analytics/reports/{report}":
			detail = map[string]any{"status": reason.status, "category": denialCategory(reason)}
		}
		if e := audit(tx, req.user, action, r.Pattern, detail); e != nil {
			return nil, e
		}
		if e := tx.Commit(); e != nil {
			return nil, e
		}
		return nil, err
	}
	// Report reads already have a richer query event. Reading the audit
	// cursor must not append another row to the stream being exported.
	if (r.Method == "GET" || r.Method == "HEAD") && r.Pattern != "GET /v1/audit" && r.Pattern != "GET /v1/analytics/reports/{report}" {
		target := r.PathValue("id")
		if target == "" {
			target = r.PathValue("matter")
		}
		if err = audit(tx, req.user, "access.read", r.Pattern, target); err != nil {
			return nil, err
		}
	}
	now := time.Now().Unix()
	if req.evidenceUntil != 0 && req.evidenceUntil <= now {
		return nil, needsReview
	}
	if expires <= now {
		return nil, unauthorized
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func reply(w http.ResponseWriter, result any, err error) {
	w.Header().Set("Content-Type", "application/json")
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
		if err != nil || !ok || !fieldName.MatchString(key) || seen[key] {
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
