package main

import (
	"crypto/rand"
	"encoding/hex"
)

type learning struct {
	ID    string `json:"id"`
	SQL   string `json:"sql"`
	State string `json:"state"`
}

// Nomination copies only a controlled interpretation. The contributor's
// fingerprint, wording, query identifier and result never enter the queue.
func nominate(r *request) (any, error) {
	var in struct{ Question string }
	if r.decode(&in) != nil {
		return nil, invalid
	}
	b, err := userBundle(r, in.Question)
	if err != nil {
		return nil, err
	}
	m := b.remembered
	p, ok := semanticIntent(in.Question)
	if !ok || m.generation == "" || m.plan != p {
		return nil, failure{422, "requires a matching personal plan for a supported intent"}
	}
	if _, err = authorizePlan(r, p, false); err != nil {
		return nil, err
	}
	// Bound the steward's review list, including already approved entries.
	var count int
	if err := r.tx.QueryRowContext(r.Context(), "SELECT count(*) FROM learnings WHERE domain=?", b.ID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= 256 {
		return nil, failure{409, "domain learning limit reached"}
	}
	var key [16]byte
	rand.Read(key[:])
	item := learning{hex.EncodeToString(key[:]), p.String(), "pending"}
	result, err := r.tx.ExecContext(r.Context(), `INSERT INTO learnings(id,domain,revision,review_version,statement,state)
 VALUES(?,?,?,?,?,'pending') ON CONFLICT DO NOTHING`, item.ID, b.ID, b.Revision, b.ReviewVersion, item.SQL)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, failure{409, "intent already submitted"}
	}
	return item, audit(r.tx, r.user, "analytics.nominate", item.ID, b.ID)
}

func stewardBundle(r *request) (bundle, error) {
	if !r.admin {
		return bundle{}, forbidden
	}
	for _, d := range domains {
		if d.ID != r.PathValue("domain") {
			continue
		}
		v, err := inspectDomain(r, d, false)
		if err != nil {
			return bundle{}, err
		}
		if v.Steward != r.user {
			return bundle{}, forbidden
		}
		if v.Status != "active" {
			return bundle{}, needsReview
		}
		return v.Bundle, nil
	}
	return bundle{}, missing
}

func listLearnings(r *request) (any, error) {
	b, err := stewardBundle(r)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT id,statement,state FROM learnings
 WHERE domain=? AND revision=? AND review_version=? ORDER BY state DESC,id`, b.ID, b.Revision, b.ReviewVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []learning{}
	for rows.Next() {
		var item learning
		if err = rows.Scan(&item.ID, &item.SQL, &item.State); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// IDs name immutable candidates. Rejection and withdrawal retire that ID.
// A replacement always needs a new decision.
func decideLearning(r *request) (any, error) {
	b, err := stewardBundle(r)
	if err != nil {
		return nil, err
	}
	var input struct{ Decision string }
	if r.decode(&input) != nil {
		return nil, invalid
	}
	id := r.PathValue("learning")
	var statement, state string
	err = r.tx.QueryRowContext(r.Context(), `SELECT statement,state FROM learnings
 WHERE id=? AND domain=? AND revision=? AND review_version=?`, id, b.ID, b.Revision, b.ReviewVersion).Scan(&statement, &state)
	if err != nil {
		return nil, err
	}
	switch input.Decision {
	case "approve":
		if state != "pending" {
			return nil, needsReview
		}
		p, err := parseSQL(statement)
		if err != nil || !b.allows(p) {
			return nil, forbidden
		}
		_, err = r.tx.ExecContext(r.Context(), "UPDATE learnings SET state='approved' WHERE id=?", id)
		if err != nil {
			return nil, err
		}
	case "reject", "withdraw":
		if (input.Decision == "reject") != (state == "pending") {
			return nil, needsReview
		}
		if _, err = r.tx.ExecContext(r.Context(), "DELETE FROM learnings WHERE id=?", id); err != nil {
			return nil, err
		}
	default:
		return nil, invalid
	}
	return r.event("analytics.learning", id, map[string]any{"decision": input.Decision, "domain": b.ID, "revision": b.Revision, "review_version": b.ReviewVersion, "sql": statement})
}
