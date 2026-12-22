package main

import (
	"slices"
	"time"
)

// The only supported measures. Both the catalog and every execution path
// resolve these definitions. The expressions never come from a client.
type metricDefinition struct {
	ID                     string `json:"id"`
	Dataset                string `json:"dataset"`
	Definition             string `json:"definition"`
	Unit                   string `json:"unit"`
	Version                int    `json:"version"`
	syntax, expr, requires string
}

var metrics = []metricDefinition{
	{"resource_count", "inventory", "Count each readable resource once, regardless of shares, attachments or work entries.", "resources", 1, "count(*)", "count(*)", ""},
	{"event_count", "worklog", "Count distinct work entries. Same-key retries count once.", "events", 1, "count(*)", "count(*)", ""},
	{"logged_minutes", "worklog", "Add recorded work minutes. Overlapping events count separately. No billing adjustment.", "minutes", 1, "sum(minutes)", "coalesce(sum(e.minutes),0)", "minutes"},
}

func visibleMetrics(dataset string, a access) []metricDefinition {
	result := []metricDefinition{}
	for _, m := range metrics {
		if m.Dataset == dataset && a.Expires > 0 && len(a.Approved) > 0 && (m.requires == "" || slices.Contains(a.Approved, m.requires)) {
			result = append(result, m)
		}
	}
	return result
}

func (p plan) definition(a access) (metricDefinition, error) {
	for _, m := range visibleMetrics(p.dataset, a) {
		if m.syntax == p.metric {
			return m, nil
		}
	}
	return metricDefinition{}, forbidden
}

type queryInput struct {
	Match                 string
	Proposal, Revision    string
	ReviewVersion         int64 `json:"review_version"`
	SQL, Question, Metric string
	Group                 string `json:"group_by"`
	Kind, From, To        string
	Limit                 *int
	IncludePII            bool `json:"include_pii"`
	RequireVerified       bool `json:"require_verified"`
}

func (in queryInput) hasProposal() bool {
	return in.Proposal != "" || in.Revision != "" || in.ReviewVersion != 0
}

func (in queryInput) resolve() (plan, string, error) {
	if in.Metric == "" {
		if (in.SQL == "") == (in.Question == "") || in.Group != "" || in.From != "" || in.To != "" || in.Kind != "" || in.Limit != nil {
			return plan{}, "", invalid
		}
		if in.Question != "" {
			p, err := parseQuestion(in.Question)
			return p, "question", err
		}
		p, err := parseSQL(in.SQL)
		return p, "sql", err
	}
	if in.SQL != "" || in.Question != "" {
		return plan{}, "", invalid
	}
	if in.Kind != "" && !slices.Contains([]string{"file", "project", "chat"}, in.Kind) {
		return plan{}, "", invalid
	}
	m, ok := metricByID(in.Metric)
	if !ok {
		return plan{}, "", invalid
	}
	p := plan{dataset: m.Dataset, metric: m.syntax, group: in.Group, kind: in.Kind, limit: 100, from: in.From, to: in.To}
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > 100 {
			return plan{}, "", invalid
		}
		p.limit = *in.Limit
	}
	p, err := p.validateDates()
	return p, "metric", err
}

var unverified = failure{409, "current scope lacks fresh reconciled data for this period"}

func (p provenance) verified() bool { return p.Quality == "live" || p.Quality == "reconciled" }

type provenance struct {
	Domain    string           `json:"domain"`
	Route     string           `json:"route"`
	Guidance  *guidanceTrace   `json:"guidance,omitempty"`
	Metric    metricDefinition `json:"metric"`
	Steward   string           `json:"steward"`
	Grain     string           `json:"grain"`
	Lineage   []string         `json:"lineage"`
	Source    string           `json:"source"`
	Quality   string           `json:"quality"`
	CheckedAt int64            `json:"oldest_check_at,omitempty"`
}

// Reconcile an owner's cumulative feed against independently supplied totals.
// An entry arriving later inside the window invalidates the entire checkpoint.
func reconcileWork(r *request) (any, error) {
	if _, err := owned(r); err != nil {
		return nil, err
	}
	var in struct {
		Through string `json:"through"`
		Events  *int64 `json:"events"`
		Minutes *int64 `json:"minutes"`
	}
	if r.decode(&in) != nil || in.Events == nil || in.Minutes == nil || *in.Events < 0 || *in.Minutes < 0 {
		return nil, invalid
	}
	if _, err := time.Parse(time.DateOnly, in.Through); err != nil || in.Through >= time.Now().UTC().Format(time.DateOnly) {
		return nil, invalid
	}
	id := r.PathValue("id")
	var count, total int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT count(*),coalesce(sum(minutes),0) FROM work_events WHERE resource=? AND day<=?`, id, in.Through).Scan(&count, &total)
	if err != nil {
		return nil, err
	}
	if count != *in.Events || total != *in.Minutes {
		// A failed reconciliation must withdraw a previous positive check even
		// though the caller receives a mismatch. Commit the withdrawal and audit.
		if _, err = r.tx.ExecContext(r.Context(), "DELETE FROM work_checks WHERE resource=?", id); err != nil {
			return nil, err
		}
		if _, err = r.event("analytics.mismatch", id, nil); err != nil {
			return nil, err
		}
		return map[string]bool{"matched": false}, nil
	}
	_, err = r.tx.ExecContext(r.Context(), `INSERT INTO work_checks VALUES(?,?,unixepoch())
 ON CONFLICT(resource) DO UPDATE SET through_day=excluded.through_day,checked=excluded.checked`, id, in.Through)
	if err != nil {
		return nil, err
	}
	if _, err = r.event("analytics.reconcile", id, in.Through); err != nil {
		return nil, err
	}
	return map[string]bool{"matched": true}, nil
}

// Start from the authorized population, including resources with zero events.
// Never infer that an empty worklog is complete or use a global watermark.
func (p plan) quality(r *request, prov *provenance, now int64) error {
	if p.dataset == "inventory" {
		prov.Quality = "live"
		return nil
	}
	if p.to == "" {
		prov.Quality = "unbounded"
		return nil
	}
	var population, covered int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT count(*),count(w.resource),coalesce(min(w.checked),0)
 FROM readable a JOIN dim_resource r ON r.resource=a.resource
 LEFT JOIN work_checks w ON w.resource=r.resource AND w.through_day>=?
 WHERE a.person=? AND (?='' OR r.kind=?)`, p.to, r.user, p.kind, p.kind).Scan(&population, &covered, &prov.CheckedAt)
	if err != nil {
		return err
	}
	switch {
	case population == 0:
		prov.Quality = "empty_scope"
	case population != covered:
		prov.Quality = "incomplete"
		prov.CheckedAt = 0
	case prov.CheckedAt <= now-86400 || prov.CheckedAt > now:
		prov.Quality = "stale"
	default:
		prov.Quality = "reconciled"
	}
	return nil
}

// Only a query's original caller can submit one categorical correction.
// Do not store free-form feedback, result values or a copy of the prompt.
func queryFeedback(r *request) (any, error) {
	var input struct {
		Reason     string
		Corrected  string `json:"corrected_sql"`
		Contribute bool   `json:"contribute"`
	}
	if r.decode(&input) != nil || !slices.Contains([]string{"metric", "filter", "freshness", "other"}, input.Reason) {
		return nil, invalid
	}
	id := r.PathValue("query")
	if input.Corrected != "" {
		p, err := parseSQL(input.Corrected)
		if err != nil {
			return nil, invalid
		}
		input.Corrected = p.String()
	}
	var generation, route, original string
	var seq int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT seq,coalesce(json_extract(detail,'$.guidance.generation'),''),coalesce(json_extract(detail,'$.route'),''),coalesce(json_extract(detail,'$.sql'),'') FROM audit WHERE action='analytics.query'
 AND actor=? AND json_extract(detail,'$.query_id')=?`, r.user, id).Scan(&seq, &generation, &route, &original)
	if err != nil {
		return nil, err
	}
	var contribution any
	if input.Contribute {
		if _, _, ok := correctionPlans(original, input.Corrected); !ok {
			return nil, invalid
		}
		contribution = correctionGeneration(id)
	}
	result, err := r.tx.ExecContext(r.Context(), "INSERT INTO query_feedback(query_seq,reason,corrected_sql,contribution) VALUES(?,?,?,?) ON CONFLICT(query_seq) DO NOTHING", seq, input.Reason, input.Corrected, contribution)
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		var old, statement string
		var contributed bool
		if err = r.tx.QueryRowContext(r.Context(), "SELECT reason,corrected_sql,contribution IS NOT NULL FROM query_feedback WHERE query_seq=?", seq).Scan(&old, &statement, &contributed); err != nil {
			return nil, err
		}
		if old != input.Reason || statement != input.Corrected || contributed != input.Contribute {
			return nil, failure{409, "feedback already recorded"}
		}
		return map[string]bool{"ok": true}, nil
	}
	// Before v8, an embedding event could point at the original candidate.
	// Never apply a new correction to the earlier source question.
	if route == "embedding" && generation != id {
		generation = ""
	}
	if generation != "" || input.Corrected != "" {
		if err := reviseMemory(r, generation, id, input.Corrected); err != nil {
			return nil, err
		}
	}
	return r.event("analytics.feedback", id, input.Reason)
}

func qualitySummary(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT json_extract(a.detail,'$.metric'),
 CASE WHEN json_extract(a.detail,'$.origin') LIKE 'report/%' THEN 'report' ELSE json_extract(a.detail,'$.origin') END,
 json_extract(a.detail,'$.quality'),count(*),count(f.query_seq)
 FROM audit a LEFT JOIN query_feedback f ON f.query_seq=a.seq
 WHERE a.action='analytics.query' AND a.at>=strftime('%Y-%m-%dT%H:%M:%fZ','now','-30 days')
 AND json_extract(a.detail,'$.metric') IS NOT NULL
 GROUP BY 1,2,3 ORDER BY 1,2,3`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var metric, origin, status string
		var total, corrected int64
		if err = rows.Scan(&metric, &origin, &status, &total, &corrected); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"metric": metric, "origin": origin, "quality": status, "queries": total, "corrections": corrected})
	}
	return result, rows.Err()
}
