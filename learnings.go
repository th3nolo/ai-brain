package main

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
)

const learningLimit = 256

type learning struct {
	Collective bool   `json:"collective,omitempty"`
	Previous   string `json:"previous_sql,omitempty"`
	Reason     string `json:"reason,omitempty"`
	ID         string `json:"id"`
	SQL        string `json:"sql"`
	State      string `json:"state"`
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
	if count >= learningLimit {
		return nil, failure{409, "domain learning limit reached"}
	}
	var key [16]byte
	rand.Read(key[:])
	item := learning{ID: hex.EncodeToString(key[:]), SQL: p.String(), State: "pending"}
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
	return reviewQueue(r, b)
}

func reviewQueue(r *request, b bundle) ([]learning, error) {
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
		item.Collective = strings.HasPrefix(item.ID, "collective-")
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	proposals, err := collective(r, b, learningLimit-len(items))
	return append(items, proposals...), err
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
	items, err := reviewQueue(r, b)
	if err != nil {
		return nil, err
	}
	var item learning
	for _, candidate := range items {
		if candidate.ID == id {
			item = candidate
			break
		}
	}
	if item.ID == "" {
		return nil, missing
	}
	switch input.Decision {
	case "approve":
		if item.State != "pending" {
			return nil, needsReview
		}
		p, err := parseSQL(item.SQL)
		if err != nil || !b.allows(p) {
			return nil, forbidden
		}
		if item.Collective {
			_, err = r.tx.ExecContext(r.Context(), `INSERT INTO learnings(id,domain,revision,review_version,statement,state)
 VALUES(?,?,?,?,?,'approved')`, id, b.ID, b.Revision, b.ReviewVersion, item.SQL)
		} else {
			_, err = r.tx.ExecContext(r.Context(), "UPDATE learnings SET state='approved' WHERE id=?", id)
		}
		if err != nil {
			return nil, err
		}
	case "reject", "withdraw":
		if (input.Decision == "reject") != (item.State == "pending") {
			return nil, needsReview
		}
		// Pending collective proposals exist only in the review query.
		if item.Collective && input.Decision == "reject" {
			break
		}
		if _, err = r.tx.ExecContext(r.Context(), "DELETE FROM learnings WHERE id=?", id); err != nil {
			return nil, err
		}
	default:
		return nil, invalid
	}
	detail := map[string]any{"decision": input.Decision, "domain": b.ID, "revision": b.Revision, "review_version": b.ReviewVersion, "sql": item.SQL}
	if item.Previous != "" {
		detail["previous_sql"] = item.Previous
		detail["reason"] = item.Reason
	}
	return r.event("analytics.learning", id, detail)
}
