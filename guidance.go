package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed guidance/domains.json
var domainSource []byte

const maxContextBytes = 8192
const reviewLifetime = 90 * 24 * time.Hour

type workedExample struct {
	ID       string `json:"id"`
	Question string `json:"question"`
	SQL      string `json:"sql"`
}
type domain struct {
	ID       string          `json:"id"`
	Metric   string          `json:"metric"`
	Triggers []string        `json:"triggers"`
	Use      string          `json:"use"`
	Avoid    string          `json:"avoid"`
	Examples []workedExample `json:"examples"`
}

var domains = mustDomains()

func mustDomains() []domain {
	out, err := validateDomains(domainSource)
	if err != nil {
		panic(err)
	}
	return out
}

func metricByID(id string) (metricDefinition, bool) {
	for _, m := range metrics {
		if m.ID == id {
			return m, true
		}
	}
	return metricDefinition{}, false
}

// Validate the embedded source before serving. A stale template cannot silently
// move to another metric when the schema or grammar changes.
func validateDomains(data []byte) ([]domain, error) {
	var all []domain
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&all); err != nil {
		return nil, err
	}
	if dec.Decode(new(any)) != io.EOF || len(all) != len(metrics) {
		return nil, errors.New("expected one domain per metric")
	}
	seen := map[string]bool{}
	claim := func(category, value string) bool {
		key := category + " " + normalize(value)
		if strings.TrimSpace(value) == "" || seen[key] {
			return false
		}
		seen[key] = true
		return true
	}
	for _, d := range all {
		m, ok := metricByID(d.Metric)
		if !ok || !identifier.MatchString(d.ID) || !claim("domain", d.ID) || !claim("metric", m.ID) || len(d.Examples) == 0 || len(d.Triggers) == 0 || strings.TrimSpace(d.Use) == "" || strings.TrimSpace(d.Avoid) == "" {
			return nil, fmt.Errorf("incomplete or duplicate domain %q", d.ID)
		}
		ds, err := lookupDataset(m.Dataset)
		if err != nil {
			return nil, err
		}
		for _, word := range d.Triggers {
			if !claim("trigger", word) || !triggerToken.MatchString(word) {
				return nil, fmt.Errorf("invalid or overlapping trigger %q", word)
			}
		}
		for _, e := range d.Examples {
			p, err := parseSQL(e.SQL)
			_, parseErr := parseQuestion(e.Question)
			if !identifier.MatchString(e.ID) || !claim("example", e.ID) || !claim("question", questionKey(e.Question)) || len(e.Question) > 512 || parseErr != unsupportedQuestion || err != nil || p.dataset != m.Dataset || p.metric != m.syntax {
				return nil, fmt.Errorf("invalid example %q", e.ID)
			}
			if p.group != "" {
				if c, ok := ds.field(p.group); !ok || c.Sensitive || c.Name == "minutes" {
					return nil, fmt.Errorf("invalid grouping in %s", e.ID)
				}
			}
		}
	}
	return all, nil
}

var triggerToken = regexp.MustCompile(`^[a-z]+$`)
var words = regexp.MustCompile(`[a-z]+`)
var uncovered = failure{422, "no supported domain covers this question"}
var needsReview = failure{409, "domain guidance needs a current steward review"}

func questionKey(q string) string { return strings.TrimRight(normalize(q), "?.! ") }

func routeDomain(q string) (domain, string, error) {
	if len(q) > 512 {
		return domain{}, "", invalid
	}
	key := questionKey(q)
	if key == "" {
		return domain{}, "", invalid
	}
	if _, err := parseQuestion(q); err != unsupportedQuestion {
		if err == nil {
			err = failure{422, "use the built-in question directly"}
		}
		return domain{}, "", err
	}
	var selected domain
	tokens := words.FindAllString(key, -1)
	// Exact reviewed examples resolve multi-domain phrasing deterministically.
	for _, d := range domains {
		for _, e := range d.Examples {
			if questionKey(e.Question) == key {
				return d, e.ID, nil
			}
		}
	}
	for _, d := range domains {
		for _, token := range tokens {
			if !slices.Contains(d.Triggers, token) {
				continue
			}
			if selected.ID != "" {
				return domain{}, "", clarify
			}
			selected = d
			break
		}
	}
	if selected.ID != "" {
		return selected, "", nil
	}
	if p, ok := semanticIntent(q); ok {
		for _, d := range domains {
			m, _ := metricByID(d.Metric)
			if m.Dataset == p.dataset && m.syntax == p.metric {
				return d, "", nil
			}
		}
	}
	return domain{}, "", uncovered
}

type bundle struct {
	grantGeneration []byte
	validUntil      int64
	domain
	Schema        dataset `json:"schema"`
	Revision      string  `json:"revision"`
	ReviewVersion int64   `json:"review_version"`
	Memory        bool    `json:"memory,omitempty"`
	remembered    rememberedPlan
	Exact         string `json:"exact,omitempty"`
}
type domainReview struct {
	Bundle   bundle         `json:"bundle"`
	Steward  string         `json:"steward"`
	Status   string         `json:"status"`
	Expires  int64          `json:"expires_at,omitempty"`
	Excluded int            `json:"excluded_examples"`
	Bytes    int            `json:"prompt_bytes"`
	Signals  []domainSignal `json:"signals_30d"`
}

// Assemble from approved fields and code-owned examples. No sample values,
// identities, historical prompts or results are embedded in a planner request.
func compileDomain(d domain, a access) (domainReview, error) {
	m, _ := metricByID(d.Metric)
	ds, err := lookupDataset(m.Dataset)
	if err != nil {
		return domainReview{}, err
	}
	ds.Columns = slices.DeleteFunc(slices.Clone(ds.Columns), func(c column) bool { return c.Sensitive || !slices.Contains(a.Approved, c.Name) })
	ds.Metrics = []metricDefinition{m}
	b := bundle{domain: d, Schema: ds}
	b.Examples = nil
	for _, e := range d.Examples {
		p, err := parseSQL(e.SQL)
		if err != nil {
			return domainReview{}, err
		}
		if p.permitted(a, false) {
			e.SQL = p.String()
			b.Examples = append(b.Examples, e)
		}
	}
	ready := len(b.Examples) > 0 && (m.requires == "" || slices.Contains(a.Approved, m.requires)) && len(a.Approved) > 0
	state := "pending"
	if !ready {
		state = "unavailable"
		b.Schema.Metrics = nil
		b.Examples = nil
	}
	// Bind approval to the actual planner instructions, the filtered schema,
	// the implementation of the measure and the dataset review.
	prompt, err := plannerPrompt(b)
	if err != nil {
		return domainReview{}, err
	}
	var expressions []string
	for _, c := range ds.Columns {
		expressions = append(expressions, c.expr)
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\n%s\n%s\n%s\n%s\n%s", a.Version, m.expr, m.syntax, strings.Join(expressions, "\n"), dimensionsSchema, prompt)))
	b.Revision = hex.EncodeToString(sum[:])
	prompt, err = plannerPrompt(b)
	if err != nil {
		return domainReview{}, err
	}
	if len(prompt) > maxContextBytes-128 {
		return domainReview{}, errors.New("domain exceeds context budget")
	}
	return domainReview{Bundle: b, Status: state, Steward: a.Steward, Excluded: len(d.Examples) - len(b.Examples), Bytes: len(prompt)}, nil
}

func inspectDomain(r *request, d domain, forUser bool) (domainReview, error) {
	m, _ := metricByID(d.Metric)
	ds, _ := lookupDataset(m.Dataset)
	a, err := datasetAccess(r, ds)
	if err != nil {
		return domainReview{}, err
	}
	if forUser && (a.Expires == 0 || (m.requires != "" && !slices.Contains(a.Approved, m.requires))) {
		return domainReview{}, forbidden
	}
	v, err := compileDomain(d, a)
	if err != nil {
		return v, err
	}
	var rev, reviewer string
	var approved, enabled bool
	var reviewed, datasetVersion int64
	err = r.tx.QueryRowContext(r.Context(), `SELECT g.revision,g.version,g.reviewer,g.reviewed_at,g.approved,g.dataset_version,p.digest IS NOT NULL
 FROM guidance_reviews g JOIN people p ON p.id=g.reviewer WHERE g.domain=?`, d.ID).Scan(&rev, &v.Bundle.ReviewVersion, &reviewer, &reviewed, &approved, &datasetVersion, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if v.Status == "unavailable" {
		return v, nil
	}
	now := time.Now().Unix()
	switch {
	case rev != v.Bundle.Revision || reviewer != a.Steward || datasetVersion != a.Version:
		v.Status = "changed"
	case !approved:
		v.Status = "withdrawn"
	case !enabled:
		v.Status = "inactive"
	case reviewed > now || now >= reviewed+int64(reviewLifetime/time.Second):
		v.Status = "expired"
	default:
		v.Status = "active"
		v.Expires = reviewed + int64(reviewLifetime/time.Second)
		if forUser {
			v.Bundle.validUntil = min(v.Expires, a.Expires)
			err := r.tx.QueryRowContext(r.Context(), "SELECT generation FROM grant_generations WHERE dataset=? AND person=?", ds.Name, r.user).Scan(&v.Bundle.grantGeneration)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return domainReview{}, err
			}
			if len(v.Bundle.grantGeneration) != 16 {
				return domainReview{}, forbidden
			}
			r.requireCurrent(v.Bundle.validUntil)
		}
	}
	return v, nil
}

func domainByID(id string) (domain, bool) {
	for _, d := range domains {
		if d.ID == id {
			return d, true
		}
	}
	return domain{}, false
}

// Steward identity is required even when reviewing a pending or withdrawn domain.
func stewardReview(r *request) (domainReview, error) {
	if !r.admin {
		return domainReview{}, forbidden
	}
	d, ok := domainByID(r.PathValue("domain"))
	if !ok {
		return domainReview{}, missing
	}
	v, err := inspectDomain(r, d, false)
	if err != nil {
		return domainReview{}, err
	}
	if v.Steward != r.user {
		return domainReview{}, forbidden
	}
	return v, nil
}

func reviewDomain(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	var input struct {
		Revision string
		Expected *int64 `json:"expected_version"`
		Approve  *bool  `json:"approve"`
	}
	if r.decode(&input) != nil || input.Expected == nil || input.Approve == nil || input.Revision == "" {
		return nil, invalid
	}
	v, err := stewardReview(r)
	if err != nil {
		return nil, err
	}
	b := v.Bundle
	if *input.Expected != b.ReviewVersion || input.Revision != b.Revision || (v.Status == "unavailable" && *input.Approve) {
		return nil, needsReview
	}
	_, err = r.tx.ExecContext(r.Context(), `INSERT INTO guidance_reviews
 SELECT ?,dataset,version,?,?,?,unixepoch(),? FROM dataset_reviews WHERE dataset=?
 ON CONFLICT(domain) DO UPDATE SET dataset_version=excluded.dataset_version,revision=excluded.revision,
 version=excluded.version,reviewer=excluded.reviewer,reviewed_at=excluded.reviewed_at,approved=excluded.approved`,
		b.ID, b.Revision, b.ReviewVersion+1, r.user, *input.Approve, b.Schema.Name)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"revision": b.Revision, "version": b.ReviewVersion + 1, "approved": *input.Approve}
	err = audit(r.tx, r.user, "analytics.guidance", b.ID, out)
	return out, err
}

func userBundle(r *request, question string) (bundle, error) {
	d, id, err := routeDomain(question)
	fromMemory := err == uncovered
	if fromMemory {
		d, err = rememberedDomain(r, question)
	}
	if err != nil {
		return bundle{}, err
	}
	v, err := inspectDomain(r, d, true)
	if err != nil {
		return bundle{}, err
	}
	if v.Status != "active" {
		return bundle{}, needsReview
	}
	b := v.Bundle
	b.Exact = id
	if id != "" && !slices.ContainsFunc(b.Examples, func(e workedExample) bool { return e.ID == id }) {
		return bundle{}, forbidden
	}
	if id == "" {
		if err := b.recall(r, question); err != nil {
			return bundle{}, err
		}
	}
	if fromMemory && !b.Memory {
		return bundle{}, uncovered
	}
	return b, nil
}

func getContext(r *request) (any, error) {
	var input struct{ Question string }
	if r.decode(&input) != nil {
		return nil, invalid
	}
	b, err := userBundle(r, input.Question)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, e := range b.Examples {
		ids = append(ids, e.ID)
	}
	err = audit(r.tx, r.user, "analytics.context", b.ID, map[string]any{"revision": b.Revision, "review_version": b.ReviewVersion, "examples": ids})
	return b, err
}

type domainSignal struct {
	Route   string `json:"route"`
	Quality string `json:"quality"`
	Reason  string `json:"correction,omitempty"`
	Count   int    `json:"count"`
}

func listDomains(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	views := []domainReview{}
	for _, d := range domains {
		v, err := inspectDomain(r, d, false)
		if err != nil {
			return nil, err
		}
		rows, err := r.tx.QueryContext(r.Context(), `SELECT json_extract(a.detail,'$.route'),json_extract(a.detail,'$.quality'),coalesce(f.reason,''),count(*)
 FROM audit a LEFT JOIN query_feedback f ON f.query_seq=a.seq WHERE a.action='analytics.query'
 AND a.at>=strftime('%Y-%m-%dT%H:%M:%fZ','now','-30 days') AND json_extract(a.detail,'$.domain')=?
 GROUP BY 1,2,3 ORDER BY 1,2,3`, d.ID)
		if err != nil {
			return nil, err
		}
		v.Signals = []domainSignal{}
		for rows.Next() {
			var s domainSignal
			if err = rows.Scan(&s.Route, &s.Quality, &s.Reason, &s.Count); err != nil {
				rows.Close()
				return nil, err
			}
			v.Signals = append(v.Signals, s)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, nil
}

type guidanceTrace struct {
	SourceGeneration string `json:"source_generation,omitempty"`
	Generation       string `json:"generation,omitempty"`
	fingerprint      []byte
	semantic         []byte
	Learning         string `json:"learning,omitempty"`
	Method           string `json:"method"`
	Revision         string `json:"revision"`
	ReviewVersion    int64  `json:"review_version"`
	Example          string `json:"example,omitempty"`
}

func (b bundle) allows(p plan) bool {
	m, ok := metricByID(b.Metric)
	if !ok || m.Dataset != p.dataset || m.syntax != p.metric {
		return false
	}
	var a access
	for _, c := range b.Schema.Columns {
		a.Approved = append(a.Approved, c.Name)
	}
	return p.permitted(a, false)
}

func resolveGuidance(r *request, in queryInput) (plan, *guidanceTrace, error) {
	if in.Match != "" {
		return resolveMatch(r, in)
	}
	if in.IncludePII {
		return plan{}, nil, forbidden
	}
	b, err := userBundle(r, in.Question)
	if err != nil {
		return plan{}, nil, err
	}
	trace := &guidanceTrace{Revision: b.Revision, ReviewVersion: b.ReviewVersion}
	if b.Exact != "" {
		if in.hasProposal() {
			return plan{}, nil, invalid
		}
		for _, e := range b.Examples {
			if e.ID == b.Exact {
				trace.Method, trace.Example = "example", e.ID
				p, err := parseSQL(e.SQL)
				return p, trace, err
			}
		}
		return plan{}, nil, forbidden
	}
	if b.Memory {
		if in.hasProposal() {
			return plan{}, nil, failure{409, "question already remembered, retry without a proposal"}
		}
		trace.Method = b.remembered.route
		trace.Learning = b.remembered.learning
		trace.Generation = b.remembered.generation
		return b.remembered.plan, trace, nil
	}
	if in.Proposal == "" {
		return plan{}, nil, unsupportedQuestion
	}
	if in.Revision != b.Revision || in.ReviewVersion != b.ReviewVersion {
		return plan{}, nil, needsReview
	}
	p, err := parseSQL(in.Proposal)
	if err != nil {
		return plan{}, nil, err
	}
	if !b.allows(p) {
		return plan{}, nil, forbidden
	}
	trace.fingerprint = b.remembered.fingerprint
	trace.semantic = b.remembered.semantic
	trace.Method = "proposal"
	return p, trace, nil
}

// Only fixed labels enter the operational summary. Never classify by keeping
// raw questions, model outputs, query results or identifiers in a second store.
func denialCategory(reason failure) string {
	switch reason {
	case clarify:
		return "clarify"
	case uncovered:
		return "uncovered"
	case unsupportedQuestion:
		return "unsupported"
	case needsReview:
		return "review_required"
	case unverified:
		return "quality_blocked"
	case tooManyFacts:
		return "input_budget"
	case forbidden, missing:
		return "access_denied"
	default:
		return "rejected"
	}
}

func analystOutcomes(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT substr(at,1,10),CASE action
 WHEN 'analytics.query' THEN 'answered'
 WHEN 'analytics.denied' THEN json_extract(detail,'$.category')
 WHEN 'analytics.save' THEN 'report_saved'
 WHEN 'analytics.feedback' THEN 'correction' END AS outcome, count(*)
 FROM audit WHERE action IN ('analytics.query','analytics.denied','analytics.save','analytics.feedback')
 AND (action!='analytics.denied' OR json_extract(detail,'$.category') IS NOT NULL)
 AND at>=strftime('%Y-%m-%dT%H:%M:%fZ','now','-30 days')
 GROUP BY 1,2 ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var day, outcome string
		var count int
		if err = rows.Scan(&day, &outcome, &count); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"day": day, "outcome": outcome, "requests": count})
	}
	return out, rows.Err()
}
