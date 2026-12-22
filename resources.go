package main

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
)

type summary struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Matter string `json:"matter"`
}

type resource struct {
	summary
	Body       string    `json:"body,omitempty"`
	Restricted bool      `json:"restricted,omitempty"`
	Sources    []summary `json:"sources,omitempty"`
}

func createResource(r *request) (any, error) {
	var input struct {
		Title, Kind, Matter, Body string
		Restricted                bool
		Sources                   []string
	}
	if r.decode(&input) != nil || !label(input.Title) || len(input.Sources) > 100 || !identifier.MatchString(input.Matter) {
		return nil, invalid
	}
	if input.Kind != "project" && input.Restricted {
		return nil, invalid
	}
	switch input.Kind {
	case "file":
		if len(input.Sources) > 0 || input.Body == "" {
			return nil, invalid
		}
	case "project":
		if input.Body != "" {
			return nil, invalid
		}
	case "chat":
	default:
		return nil, invalid
	}
	ctx := r.Context()
	var one int
	if err := r.tx.QueryRowContext(ctx, "SELECT 1 FROM clearance WHERE person=? AND matter=?", r.user, input.Matter).Scan(&one); err != nil {
		return nil, err
	}
	var raw [16]byte
	rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	_, err := r.tx.ExecContext(ctx, `INSERT INTO resources(id,owner,matter,kind,title,body,restricted)
 VALUES(?,?,?,?,?,?,?)`, id, r.user, input.Matter, input.Kind, input.Title, input.Body, input.Restricted)
	if err != nil {
		return nil, err
	}
	for _, source := range input.Sources {
		if err = attach(r, id, input.Kind, source); err != nil {
			return nil, err
		}
	}
	if err = audit(r.tx, r.user, "create", id, input.Sources); err != nil {
		return nil, err
	}
	return map[string]string{"id": id}, nil
}

func summaries(r *request, parent string) ([]summary, error) {
	query := `SELECT f.id,f.title,f.kind,f.matter FROM readable a JOIN resources f ON f.id=a.resource
 WHERE a.person=? AND f.id>? ORDER BY f.id LIMIT 100`
	cursor := r.URL.Query().Get("after")
	if parent != "" {
		query = `SELECT f.id,f.title,f.kind,f.matter FROM sources l JOIN resources f ON f.id=l.source
  JOIN readable a ON a.resource=f.id WHERE a.person=? AND l.parent=? ORDER BY f.id`
		cursor = parent
	}
	rows, err := r.tx.QueryContext(r.Context(), query, r.user, cursor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []summary{}
	for rows.Next() {
		var item summary
		if err = rows.Scan(&item.ID, &item.Title, &item.Kind, &item.Matter); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func listResources(r *request) (any, error) { return summaries(r, "") }

func getResource(r *request) (any, error) {
	var item resource
	err := r.tx.QueryRowContext(r.Context(), `SELECT f.id,f.title,f.kind,f.matter,f.body,f.restricted
 FROM readable a JOIN resources f ON f.id=a.resource WHERE a.person=? AND f.id=?`,
		r.user, r.PathValue("id")).Scan(&item.ID, &item.Title, &item.Kind, &item.Matter, &item.Body, &item.Restricted)
	if err != nil {
		return nil, err
	}
	if item.Kind != "file" {
		sources, err := summaries(r, item.ID)
		if err != nil {
			return nil, err
		}
		item.Sources = sources
	}
	return item, nil
}

// Management always requires ownership AND current clearance.
func owned(r *request) (string, error) {
	var kind string
	err := r.tx.QueryRowContext(r.Context(), `SELECT f.kind FROM resources f JOIN readable a ON a.resource=f.id
 WHERE f.id=? AND f.owner=? AND a.person=f.owner`, r.PathValue("id"), r.user).Scan(&kind)
	return kind, err
}

func attach(r *request, id, kind, source string) error {
	ctx := r.Context()
	var sourceKind string
	err := r.tx.QueryRowContext(ctx, `SELECT f.kind FROM resources f JOIN readable a ON a.resource=f.id
 WHERE f.id=? AND a.person=?`, source, r.user).Scan(&sourceKind)
	if err != nil {
		return err
	}
	if kind == "file" || sourceKind == "chat" || (kind == "project" && sourceKind != "file") {
		return invalid
	}
	if sourceKind == "project" {
		// A filtered project can be browsed with partial access. Using it as a
		// conversation source requires permission on the entire input set.
		var hidden bool
		err = r.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources l WHERE l.parent=? AND NOT EXISTS
   (SELECT 1 FROM readable a WHERE a.resource=l.source AND a.person=?))`, source, r.user).Scan(&hidden)
		if err != nil {
			return err
		}
		if hidden {
			return missing
		}
	}
	var full bool
	err = r.tx.QueryRowContext(ctx, `SELECT count(*)>=100 FROM sources WHERE parent=? AND source<>?`, id, source).Scan(&full)
	if err != nil {
		return err
	}
	if full {
		return failure{409, "source limit reached"}
	}
	_, err = r.tx.ExecContext(ctx, "INSERT INTO sources VALUES(?,?) ON CONFLICT DO NOTHING", id, source)
	return err
}

func sourceLink(r *request) (any, error) {
	kind, err := owned(r)
	if err != nil {
		return nil, err
	}
	id, source := r.PathValue("id"), r.PathValue("source")
	if len(r.body) != 0 || !identifier.MatchString(source) {
		return nil, invalid
	}
	if r.Method == "PUT" {
		if err = attach(r, id, kind, source); err != nil {
			return nil, err
		}
		return r.event("attach", id, source)
	}
	// Do not reveal whether the source exists to callers without access.
	result, err := r.tx.ExecContext(r.Context(), `DELETE FROM sources WHERE parent=? AND source=?
 AND EXISTS(SELECT 1 FROM readable WHERE person=? AND resource=?)`, id, source, r.user, source)
	if err != nil {
		return nil, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return nil, missing
	}
	return r.event("detach", id, source)
}

func share(r *request) (any, error) {
	if _, err := owned(r); err != nil {
		return nil, err
	}
	id, kind, target := r.PathValue("id"), r.PathValue("kind"), r.PathValue("target")
	if len(r.body) > 0 || !identifier.MatchString(target) {
		return nil, invalid
	}
	add := r.Method == "PUT"
	ctx := r.Context()
	var stmt string
	switch kind {
	case "user":
		stmt = "DELETE FROM direct_shares WHERE resource=? AND person=?"
		if add {
			var allowed bool
			if err := r.tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM cleared c JOIN people u ON u.id=c.person WHERE c.person=? AND c.resource=? AND u.digest IS NOT NULL)", target, id).Scan(&allowed); err != nil {
				return nil, err
			}
			if !allowed {
				return nil, blocked
			}
			stmt = "INSERT INTO direct_shares VALUES(?,?) ON CONFLICT DO NOTHING"
		}
	case "team":
		stmt = "DELETE FROM team_shares WHERE resource=? AND team=?"
		if add {
			var one int
			if err := r.tx.QueryRowContext(ctx, "SELECT 1 FROM teams WHERE team=? LIMIT 1", target).Scan(&one); err != nil {
				return nil, err
			}
			stmt = "INSERT INTO team_shares VALUES(?,?) ON CONFLICT DO NOTHING"
		}
	default:
		return nil, invalid
	}
	if _, err := r.tx.ExecContext(ctx, stmt, id, target); err != nil {
		return nil, err
	}
	action := "revoke."
	if add {
		action = "share."
	}
	return r.event(action+kind, id, target)
}

// Rank only readable files. Fetch text again through the authorization view
// at the model boundary, in the same snapshot. Never accept client-ranked IDs.
func retrieve(r *request) (any, error) {
	id := r.PathValue("id")
	ctx := r.Context()
	var one int
	if err := r.tx.QueryRowContext(ctx, `SELECT 1 FROM readable a JOIN resources p ON p.id=a.resource
 WHERE p.id=? AND p.kind='project' AND a.person=?`, id, r.user).Scan(&one); err != nil {
		return nil, err
	}
	term := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 5
	if s := r.URL.Query().Get("limit"); s != "" {
		var err error
		limit, err = strconv.Atoi(s)
		if err != nil {
			return nil, invalid
		}
	}
	if term == "" || len(term) > 128 || strings.ContainsRune(term, 0) || limit < 1 || limit > 10 {
		return nil, invalid
	}
	rows, err := r.tx.QueryContext(ctx, `WITH eligible AS MATERIALIZED (
   SELECT f.id,lower(f.title||' '||f.body) AS text FROM sources s
   JOIN readable a ON a.resource=s.source JOIN resources f ON f.id=a.resource
   WHERE s.parent=? AND a.person=? AND f.kind='file'
 ), ranked AS MATERIALIZED (
   SELECT id,length(text)-length(replace(text,lower(?),'')) AS score FROM eligible
   WHERE instr(text,lower(?))>0 ORDER BY score DESC,id LIMIT ?
 )
 SELECT f.id,f.title,f.body FROM ranked h JOIN resources f ON f.id=h.id
 JOIN readable a ON a.resource=h.id WHERE a.person=? ORDER BY h.score DESC,h.id`,
		id, r.user, term, term, limit, r.user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]string{}
	for rows.Next() {
		var key, title, body string
		if err = rows.Scan(&key, &title, &body); err != nil {
			return nil, err
		}
		result = append(result, map[string]string{"id": key, "title": title, "body": body})
	}
	return result, rows.Err()
}
