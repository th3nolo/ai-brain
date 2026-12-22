package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Collective evidence can describe a calculation, never a dated slice or
// an identifier. Both plans must also pass the active bundle at review.
func shareableCorrection(before, after string) bool {
	a, err := parseSQL(before)
	if err != nil || a.from != "" || a.group == "owner_email" {
		return false
	}
	b, err := parseSQL(after)
	return err == nil && b.from == "" && b.group != "owner_email" && a != b &&
		a.dataset == b.dataset && a.metric == b.metric
}

// Pending collective items are a live steward-only view. No copy of a
// contributor list is needed. Recompute the same view in the decision
// transaction so a stale screen cannot authorize a vanished consensus.
func collective(r *request, b bundle, slots int) ([]learning, error) {
	if slots <= 0 {
		return nil, nil
	}
	rows, err := r.tx.QueryContext(r.Context(), `
 WITH evidence AS (
 SELECT json_extract(a.detail,'$.sql') AS previous,m.statement,f.reason,count(DISTINCT m.actor) AS support
 FROM question_memory m
 JOIN query_feedback f ON f.contribution=m.generation AND f.corrected_sql=m.statement
 JOIN audit a ON a.seq=f.query_seq AND a.actor=m.actor AND a.action='analytics.query'
 JOIN people p ON p.id=m.actor AND p.digest IS NOT NULL
 JOIN dataset_grants g ON g.person=m.actor AND g.dataset=? AND g.expires>unixepoch()
 WHERE m.domain=? AND m.revision=? AND m.review_version=? AND m.dismissed=0
 AND m.created>unixepoch()-2592000 AND m.created<=unixepoch()
 AND NOT EXISTS (SELECT 1 FROM learnings l WHERE l.domain=m.domain AND l.revision=m.revision
 AND l.review_version=m.review_version AND l.statement=m.statement)
 GROUP BY previous,m.statement,f.reason
 HAVING count(DISTINCT m.actor)>=3
 )
 SELECT previous,statement,reason FROM evidence e
 WHERE NOT EXISTS (SELECT 1 FROM audit d WHERE d.action='analytics.learning'
 AND json_extract(d.detail,'$.domain')=? AND json_extract(d.detail,'$.review_version')=?
 AND json_extract(d.detail,'$.sql')=e.statement AND json_extract(d.detail,'$.previous_sql')=e.previous
 AND json_extract(d.detail,'$.reason')=e.reason)
 ORDER BY support DESC,statement,previous,reason`,
		b.Schema.Name, b.ID, b.Revision, b.ReviewVersion, b.ID, b.ReviewVersion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []learning
	seen := map[string]bool{}
	for rows.Next() {
		var item learning
		if err := rows.Scan(&item.Previous, &item.SQL, &item.Reason); err != nil {
			return nil, err
		}
		if seen[item.SQL] || !shareableCorrection(item.Previous, item.SQL) {
			continue
		}
		before, _ := parseSQL(item.Previous)
		after, _ := parseSQL(item.SQL)
		if !b.allows(before) || !b.allows(after) {
			continue
		}
		seen[item.SQL] = true
		// The ID binds the exact proposed change, excluding voters and counts.
		data, err := json.Marshal([]any{b.ID, b.Revision, b.ReviewVersion, item.Previous, item.SQL, item.Reason})
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(data)
		item.ID = "collective-" + hex.EncodeToString(digest[:16])
		item.State = "pending"
		item.Collective = true
		items = append(items, item)
		if len(items) == slots {
			break
		}
	}
	return items, rows.Err()
}
