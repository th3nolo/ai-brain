package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Only controlled descriptions go to the local encoder. Identifiers and SQL
// stay between the authenticated caller and Wallcheck.
type candidate struct {
	ID string `json:"id,omitempty"`
	evidence
	score  int
	Text   string `json:"text"`
	SQL    string `json:"sql"`
	Source string `json:"source"`
	trace  guidanceTrace
}
type choices struct {
	Direct bool        `json:"direct"`
	Items  []candidate `json:"items"`
	filter *knowledgeRequest
}

func describePlan(p plan) string {
	text := "How many resources can I access"
	if p.dataset == "inventory" && p.kind != "" {
		text = "How many " + p.kind + "s can I access"
	}
	if p.dataset == "worklog" {
		text = "How many work entries were logged"
		if p.metric == "sum(minutes)" {
			text = "How much time was spent in logged minutes"
		}
		if p.kind != "" {
			text += " on " + p.kind + "s"
		}
	}
	if p.group != "" {
		text += " by " + p.group
	}
	if p.from != "" {
		text += " from " + p.from + " to " + p.to
	}
	if p.limit != 100 {
		text += fmt.Sprintf(" top %d", p.limit)
	}
	return text + "?"
}

func listMatches(r *request) (any, error) {
	var in struct{ Question string }
	if r.decode(&in) != nil {
		return nil, invalid
	}
	out, err := authorizedChoices(r, in.Question)
	if err != nil {
		return nil, err
	}
	for _, c := range out.Items {
		r.requireCurrent(c.Expires)
	}
	return out, audit(r.tx, r.user, "analytics.matches", "", map[string]any{"count": len(out.Items), "direct": out.Direct})
}

// Rebuild this set on confirmation. No database lock spans model inference.
func authorizedChoices(r *request, q string) (choices, error) {
	return collectChoices(r, q, nil)
}

func collectChoices(r *request, q string, filter *knowledgeRequest) (choices, error) {
	out := choices{Items: []candidate{}, filter: filter}
	b, err := userBundle(r, q)
	if err != nil && !errors.Is(err, uncovered) {
		return out, err
	}
	if b.Exact != "" || b.Memory {
		out.Direct = true
		if filter == nil {
			return out, nil
		}
	}
	key, keyErr := memoryKey(r)
	if keyErr != nil {
		return out, keyErr
	}
	if err == nil {
		err = out.addDomain(r, q, key, b)
		return out, err
	}
	// No lexical domain trigger. Consider only active domains visible to this caller.
	for _, d := range domains {
		if filter != nil && filter.Domain != "" && filter.Domain != d.ID {
			continue
		}
		v, err := inspectDomain(r, d, true)
		if errors.Is(err, forbidden) {
			continue
		}
		if err != nil {
			return out, err
		}
		if v.Status != "active" {
			continue
		}
		if err := out.addDomain(r, q, key, v.Bundle); err != nil {
			return out, err
		}
	}
	return out, nil
}

const maxDomainChoices = 32

var explicitDate = regexp.MustCompile(dayPattern)

func (out *choices) addDomain(r *request, q string, key []byte, b bundle) error {
	var source string
	if f := out.filter; f != nil {
		if f.Domain != "" && f.Domain != b.ID {
			return nil
		}
		source = f.Source
	}
	start := len(out.Items)
	seen := map[string]bool{}
	fingerprint := questionFingerprint(key, r.user, q)
	var rejected string
	if err := r.tx.QueryRowContext(r.Context(), `SELECT coalesce((SELECT statement FROM question_memory
 WHERE actor=? AND fingerprint=? AND dismissed=1 AND domain=? AND revision=? AND review_version=? AND created>unixepoch('now','-30 days')),'')`,
		r.user, fingerprint, b.ID, b.Revision, b.ReviewVersion).Scan(&rejected); err != nil {
		return err
	}
	expected, known := semanticIntent(q)
	intent := evidenceForQuestion(q)
	dates := explicitDate.FindAllString(q, -1)
	add := func(statement, source, id, learning string, expiry int64) {
		if b.Exact != "" && (source != "example" || b.Exact != id) {
			return
		}
		if b.Memory && !(source == "personal" && id == b.remembered.generation || source == "shared" && b.remembered.route == "shared" && id == b.remembered.learning) {
			return
		}
		// These sources store canonical SQL. Drop repeats before parsing.
		if statement == rejected || seen[statement] {
			return
		}
		p, err := parseSQL(statement)
		if err != nil || !b.allows(p) || (!out.Direct && known && p != expected) || !out.filter.accepts(p) {
			return
		}
		if !out.Direct && (len(dates) != 0 || p.from != "") {
			if len(dates) != 2 || dates[0] != p.from || dates[1] != p.to {
				return
			}
		}
		rank := intent.rank(p)
		if known || out.Direct {
			rank = 16
		}
		if rank < 0 {
			return
		}
		statement = p.String()
		if seen[statement] || statement == rejected {
			return
		}
		seen[statement] = true
		trace := guidanceTrace{fingerprint: fingerprint, Learning: learning, Method: "embedding", Revision: b.Revision, ReviewVersion: b.ReviewVersion}
		switch source {
		case "personal":
			trace.SourceGeneration = id
		case "example":
			trace.Example = id
		}
		// Bind selection to the caller, wording, interpretation and immutable source.
		mac := hmac.New(sha256.New, key)
		json.NewEncoder(mac).Encode([]any{"match-v2", r.user, q, b.ID, b.grantGeneration, statement, trace})
		citation := id
		if source == "personal" {
			citation = ""
		}
		item := candidate{ID: hex.EncodeToString(mac.Sum(nil)), Text: describePlan(p), SQL: statement, Source: source, trace: trace,
			evidence: evidence{Domain: b.ID, Metric: b.Metric, Revision: b.Revision, ReviewVersion: b.ReviewVersion, Citation: citation, Expires: min(expiry, b.validUntil)}}
		item.score = rank
		out.Items = append(out.Items, item)
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT statement, 'personal', generation,coalesce(learning,''),created+2592000 FROM
 (SELECT statement,generation,learning,created FROM question_memory WHERE ? IN ('','personal') AND dismissed=0 AND actor=? AND domain=? AND revision=? AND review_version=? AND created>unixepoch('now','-30 days') ORDER BY created DESC,rowid DESC)
 UNION ALL SELECT statement,'shared',id,id,? FROM
 (SELECT statement,id FROM learnings WHERE ? IN ('','shared') AND domain=? AND revision=? AND review_version=? AND state='approved' ORDER BY id)`,
		source, r.user, b.ID, b.Revision, b.ReviewVersion, b.validUntil, source, b.ID, b.Revision, b.ReviewVersion)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var expiry int64
		var sql, source, id, learning string
		if err := rows.Scan(&sql, &source, &id, &learning, &expiry); err != nil {
			return err
		}
		add(sql, source, id, learning, expiry)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if source == "" || source == "example" {
		for _, e := range b.Examples {
			add(e.SQL, "example", e.ID, "", b.validUntil)
		}
	}
	// The encoder budget applies after all eligible plans have competed.
	if out.filter == nil && len(out.Items)-start > maxDomainChoices {
		slices.SortStableFunc(out.Items[start:], byRelevance)
		out.Items = out.Items[:start+maxDomainChoices]
	}
	return nil
}

func resolveMatch(r *request, in queryInput) (plan, *guidanceTrace, error) {
	if in.hasProposal() || in.IncludePII || !bearer.MatchString(in.Match) {
		return plan{}, nil, invalid
	}
	out, err := authorizedChoices(r, in.Question)
	if err != nil {
		return plan{}, nil, err
	}
	for _, c := range out.Items {
		if c.ID == in.Match {
			r.requireCurrent(c.Expires)
			p, err := parseSQL(c.SQL)
			return p, &c.trace, err
		}
	}
	return plan{}, nil, needsReview
}
