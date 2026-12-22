package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type matter struct {
	ID          string `json:"id"`
	Client      string `json:"client"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func putMatter(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	var v struct{ Client, Name, Description string }
	id := r.PathValue("matter")
	if r.decode(&v) != nil || !identifier.MatchString(id) || !label(v.Name) || !label(v.Client) || len(v.Description) > 2048 {
		return nil, invalid
	}
	_, err := r.tx.ExecContext(r.Context(), `INSERT INTO matters VALUES(?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET client=excluded.client,name=excluded.name,description=excluded.description`, id, v.Client, v.Name, v.Description)
	if err != nil {
		return nil, err
	}
	return r.event("matter.sync", id, nil)
}

func label(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 256 && !strings.ContainsRune(s, 0)
}

func listMatters(r *request) (any, error) {
	q := r.URL.Query()
	if len(q.Get("q")) > 256 {
		return nil, invalid
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT id,client,name,description FROM matters m
 WHERE id>? AND (? OR EXISTS(SELECT 1 FROM clearance c WHERE c.person=? AND c.matter=m.id))
 AND instr(lower(id||' '||client||' '||name||' '||description),lower(?))>0
 ORDER BY id LIMIT 100`, q.Get("after"), r.admin, r.user, q.Get("q"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []matter{}
	for rows.Next() {
		var m matter
		if err = rows.Scan(&m.ID, &m.Client, &m.Name, &m.Description); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

type wall struct {
	Mode    string   `json:"mode"`
	Version int64    `json:"version"`
	Members []string `json:"members"`
	Omitted int      `json:"omitted,omitempty"`
}

func getWall(r *request) (any, error) { return loadWall(r) }

func loadWall(r *request) (*wall, error) {
	if !r.admin {
		return nil, forbidden
	}
	id := r.PathValue("matter")
	v := wall{Members: []string{}}
	err := r.tx.QueryRowContext(r.Context(), `SELECT coalesce(w.mode,'pending'),coalesce(w.version,0) FROM matters m
 LEFT JOIN walls w ON w.matter=m.id WHERE m.id=?`, id).Scan(&v.Mode, &v.Version)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(r.Context(), "SELECT person FROM members WHERE matter=? ORDER BY person", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var person string
		if err = rows.Scan(&person); err != nil {
			return nil, err
		}
		v.Members = append(v.Members, person)
	}
	return &v, rows.Err()
}

func putWall(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	var change struct {
		Mode     string
		Emails   []string
		Expected *int64 `json:"expected_version"`
	}
	if r.decode(&change) != nil || change.Expected == nil || change.Emails == nil || len(change.Emails) > 2000 {
		return nil, invalid
	}
	switch change.Mode {
	case "open":
		if len(change.Emails) > 0 {
			return nil, invalid
		}
	case "include", "exclude":
	default:
		return nil, invalid
	}
	old, err := loadWall(r)
	if err != nil {
		return nil, err
	}

	if old.Version != *change.Expected {
		return nil, conflict
	}
	id := r.PathValue("matter")
	ctx := r.Context()
	next := wall{Mode: change.Mode, Version: old.Version + 1, Members: []string{}}
	seen := make(map[string]bool)
	for _, email := range change.Emails {
		email = strings.TrimSpace(email)
		if !validEmail(email) {
			return nil, invalid
		}
		var person string
		err = r.tx.QueryRowContext(ctx, "SELECT id FROM people WHERE email=?", email).Scan(&person)
		if errors.Is(err, sql.ErrNoRows) {
			if change.Mode == "exclude" {
				return nil, failure{422, "incomplete block list, previous policy retained"}
			}
			next.Omitted++
			continue
		}
		if err != nil {
			return nil, err
		}
		if !seen[person] {
			next.Members = append(next.Members, person)
			seen[person] = true
		}
	}
	_, err = r.tx.ExecContext(ctx, `INSERT INTO walls VALUES(?,?,?) ON CONFLICT(matter)
 DO UPDATE SET mode=excluded.mode,version=excluded.version`, id, next.Mode, next.Version)
	if err != nil {
		return nil, err
	}
	if _, err = r.tx.ExecContext(ctx, "DELETE FROM members WHERE matter=?", id); err != nil {
		return nil, err
	}
	for _, person := range next.Members {
		if _, err = r.tx.ExecContext(ctx, "INSERT INTO members VALUES(?,?)", id, person); err != nil {
			return nil, err
		}
	}
	err = audit(r.tx, r.user, "wall.sync", id, map[string]wall{"before": *old, "after": next})
	return next, err
}

func listAudit(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	after := int64(0)
	if s := r.URL.Query().Get("after"); s != "" {
		var err error
		after, err = strconv.ParseInt(s, 10, 64)
		if err != nil || after < 0 {
			return nil, invalid
		}
	}
	rows, err := r.tx.QueryContext(r.Context(), "SELECT seq,at,actor,action,target,detail FROM audit WHERE seq>? ORDER BY seq LIMIT 100", after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	bytes := 0
	for rows.Next() {
		var seq int64
		var at, actor, action, target, detail string
		if err = rows.Scan(&seq, &at, &actor, &action, &target, &detail); err != nil {
			return nil, err
		}
		bytes += len(detail)
		if bytes > 1<<20 && len(result) > 0 {
			break
		}
		result = append(result, map[string]any{"seq": seq, "at": at, "actor": actor, "action": action, "target": target, "detail": json.RawMessage(detail)})
	}
	return result, rows.Err()
}
