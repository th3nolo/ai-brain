package main

import "math"

// Evaluate the calculation, never the user's data. A correction to a
// private copy retains its learning ID, so require the original SQL too.
func evaluatePlan(r *request) (any, error) {
	var input struct {
		Correct  *bool  `json:"correct"`
		Expected string `json:"expected_sql"`
	}
	if r.decode(&input) != nil {
		return nil, invalid
	}
	// A negative vote alone cannot tell us whether the prior plan was better.
	if input.Correct != nil {
		if !*input.Correct || input.Expected != "" {
			return nil, invalid
		}
	} else if input.Expected == "" {
		return nil, invalid
	}
	var seq, version int64
	var id, name, revision, previous, approved string
	err := r.tx.QueryRowContext(r.Context(), `
 SELECT q.seq,l.id,l.domain,l.revision,l.review_version,json_extract(d.detail,'$.previous_sql'),l.statement
 FROM audit q
 JOIN learnings l ON l.id=json_extract(q.detail,'$.guidance.learning')
 AND l.statement=json_extract(q.detail,'$.sql') AND l.domain=json_extract(q.detail,'$.domain')
 AND l.revision=json_extract(q.detail,'$.guidance.revision')
 AND l.review_version=json_extract(q.detail,'$.guidance.review_version')
 JOIN audit d ON d.action='analytics.learning' AND d.target=l.id AND d.seq<q.seq
 AND json_extract(d.detail,'$.decision')='approve' AND json_extract(d.detail,'$.sql')=l.statement
 AND json_extract(d.detail,'$.domain')=l.domain AND json_extract(d.detail,'$.review_version')=l.review_version
 WHERE q.action='analytics.query' AND q.actor=? AND json_extract(q.detail,'$.query_id')=?
 AND q.at>strftime('%Y-%m-%dT%H:%M:%fZ','now','-28 days') AND q.at<=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 AND l.state='approved' AND l.id GLOB 'collective-*'`, r.user, r.PathValue("query")).Scan(&seq, &id, &name, &revision, &version, &previous, &approved)
	if err != nil {
		return nil, err
	}
	d, ok := domainByID(name)
	if !ok {
		return nil, needsReview
	}
	v, err := inspectDomain(r, d, true)
	if err != nil {
		return nil, err
	}
	b := v.Bundle
	if v.Status != "active" || b.Revision != revision || b.ReviewVersion != version {
		return nil, needsReview
	}
	old, current, ok := correctionPlans(previous, approved)
	if !ok || !b.allows(old) || !b.allows(current) {
		return nil, forbidden
	}
	verdict := "approved"
	if input.Expected != "" {
		expected, err := parseSQL(input.Expected)
		if err != nil {
			return nil, invalid
		}
		if !b.allows(expected) {
			return nil, forbidden
		}
		switch expected {
		case current:
		case old:
			verdict = "previous"
		default:
			verdict = "neither"
		}
	}
	result, err := r.tx.ExecContext(r.Context(), `INSERT INTO plan_evaluations(query_seq,learning,verdict) VALUES(?,?,?)
 ON CONFLICT(query_seq) DO NOTHING`, seq, id, verdict)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		var existing string
		if err := r.tx.QueryRowContext(r.Context(), "SELECT verdict FROM plan_evaluations WHERE query_seq=?", seq).Scan(&existing); err != nil {
			return nil, err
		}
		if existing != verdict {
			return nil, failure{409, "evaluation already recorded"}
		}
		return map[string]bool{"ok": true}, nil
	}
	return r.event("analytics.evaluate", id, nil)
}

type accuracyWindow struct {
	Approved float64 `json:"approved_pct"`
	Previous float64 `json:"previous_pct"`
	Lift     float64 `json:"lift_pp"`
}
type impact struct {
	ID             string          `json:"id"`
	Recent         *accuracyWindow `json:"recent_14d,omitempty"`
	Prior          *accuracyWindow `json:"prior_14d,omitempty"`
	Change         *float64        `json:"change_pp,omitempty"`
	Regression     *bool           `json:"regression,omitempty"`
	Recommendation string          `json:"recommendation"`
	Reason         string          `json:"reason"`
}

type scores struct{ total, approved, previous int }

func percent(n, total int) float64 { return math.Round(1000*float64(n)/float64(total)) / 10 }
func (s scores) window() *accuracyWindow {
	if s.total < 3 {
		return nil
	}
	return &accuracyWindow{percent(s.approved, s.total), percent(s.previous, s.total), percent(s.approved-s.previous, s.total)}
}

func assess(id string, recent, prior scores) impact {
	result := impact{ID: id, Recent: recent.window(), Prior: prior.window(), Recommendation: "collect_more", Reason: "insufficient_evidence"}
	if result.Recent == nil {
		return result
	}
	dropped := false
	if result.Prior != nil {
		// Compare unrounded rates before rounding for display.
		delta := recent.approved*prior.total - prior.approved*recent.total
		denom := recent.total * prior.total
		change := percent(delta, denom)
		dropped = 5*delta <= -denom
		result.Change = &change
		result.Regression = &dropped
	}
	misses := recent.total - recent.approved
	switch {
	case misses >= 3 && recent.approved < recent.previous:
		result.Recommendation, result.Reason = "withdraw", "previous_plan_more_accurate"
	case misses >= 3 && recent.approved*2 <= recent.total:
		result.Recommendation, result.Reason = "withdraw", "low_accuracy"
	case dropped:
		result.Recommendation, result.Reason = "review", "accuracy_regression"
	case recent.approved <= recent.previous:
		result.Recommendation, result.Reason = "review", "no_lift"
	case recent.approved*2 <= recent.total:
		result.Recommendation, result.Reason = "review", "low_accuracy"
	default:
		result.Recommendation, result.Reason = "keep", "positive_lift"
	}
	return result
}

// One latest evaluated query per active reader, learning and window.
// LEFT JOIN retains unrated approvals without distinguishing zero from
// suppressed samples. No participant IDs or individual verdicts leave SQL.
func learningImpact(r *request) (any, error) {
	b, err := stewardBundle(r)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(r.Context(), `
 WITH active AS (
 SELECT id FROM learnings WHERE domain=? AND revision=? AND review_version=?
 AND state='approved' AND id GLOB 'collective-*'
 ), eligible AS (
 SELECT e.learning,e.verdict,q.actor,q.seq,q.at>strftime('%Y-%m-%dT%H:%M:%fZ','now','-14 days') AS recent
 FROM active l JOIN plan_evaluations e ON e.learning=l.id
 JOIN audit q ON q.seq=e.query_seq
 JOIN people p ON p.id=q.actor AND p.digest IS NOT NULL
 JOIN dataset_grants g ON g.person=q.actor AND g.dataset=? AND g.expires>unixepoch()
 WHERE q.at>strftime('%Y-%m-%dT%H:%M:%fZ','now','-28 days') AND q.at<=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 ), ranked AS (
 SELECT learning,verdict,recent,row_number() OVER (PARTITION BY learning,actor,recent ORDER BY seq DESC) AS rank
 FROM eligible
 )
 SELECT l.id,
 count(*) FILTER(WHERE recent),count(*) FILTER(WHERE recent AND verdict='approved'),count(*) FILTER(WHERE recent AND verdict='previous'),
 count(*) FILTER(WHERE NOT recent),count(*) FILTER(WHERE NOT recent AND verdict='approved'),count(*) FILTER(WHERE NOT recent AND verdict='previous')
 FROM active l LEFT JOIN ranked r ON l.id=r.learning AND r.rank=1 GROUP BY l.id ORDER BY l.id`, b.ID, b.Revision, b.ReviewVersion, b.Schema.Name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []impact{}
	for rows.Next() {
		var id string
		var recent, prior scores
		if err := rows.Scan(&id, &recent.total, &recent.approved, &recent.previous, &prior.total, &prior.approved, &prior.previous); err != nil {
			return nil, err
		}
		out = append(out, assess(id, recent, prior))
	}
	return out, rows.Err()
}
