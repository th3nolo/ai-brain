package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// Evidence describes a controlled plan. Never return a private fingerprint,
// raw question, author, internal generation or grant through this surface.
type evidence struct {
	Domain        string `json:"domain"`
	Metric        string `json:"metric"`
	Revision      string `json:"revision"`
	ReviewVersion int64  `json:"review_version"`
	Citation      string `json:"citation,omitempty"`
	Expires       int64  `json:"expires_at"`
}

type knowledgeRequest struct {
	Question   string `json:"question"`
	Domain     string `json:"domain,omitempty"`
	Source     string `json:"source,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Group      string `json:"group,omitempty"`
	Limit      int    `json:"limit"`
	IfSnapshot string `json:"if_snapshot,omitempty"`
}

func (f knowledgeRequest) valid() bool {
	_, ok := domainByID(f.Domain)
	return (ok || f.Domain == "") && f.Limit >= 1 && f.Limit <= 10 &&
		slices.Contains([]string{"", "personal", "example", "shared"}, f.Source) &&
		slices.Contains([]string{"", "file", "chat", "project"}, f.Kind) &&
		slices.Contains([]string{"", "kind", "matter", "day", "month", "quarter", "year"}, f.Group) &&
		(f.IfSnapshot == "" || bearer.MatchString(f.IfSnapshot))
}

func (f *knowledgeRequest) accepts(p plan) bool {
	return f == nil || (f.Kind == "" || f.Kind == p.kind) && (f.Group == "" || f.Group == p.group)
}

type knowledgeResult struct {
	Action    string      `json:"action"`
	ScoreKind string      `json:"score_kind"`
	Snapshot  string      `json:"snapshot"`
	Items     []candidate `json:"items"`
}

// A named breakdown or kind is a constraint. A general total cannot
// substitute for a disallowed dimension, even with high vector similarity.
type evidenceIntent struct {
	group, kind, dataset, metric string
	blocked                      bool
}

func evidenceForQuestion(q string) evidenceIntent {
	var intent evidenceIntent
	set := func(dst *string, s string) {
		if *dst != "" && *dst != s {
			intent.blocked = true
		}
		*dst = s
	}
	for _, word := range words.FindAllString(normalize(q), -1) {
		switch word {
		case "exclude", "except", "excluding", "not", "without", "never", "ignore", "neither", "no":
			intent.blocked = true
		case "file", "files", "document", "documents":
			set(&intent.kind, "file")
		case "project", "projects":
			set(&intent.kind, "project")
		case "chat", "chats":
			set(&intent.kind, "chat")
		case "matter", "matters":
			set(&intent.group, "matter")
		case "kind", "kinds":
			set(&intent.group, "kind")
		case "day", "daily", "days":
			set(&intent.group, "day")
		case "month", "monthly", "months":
			set(&intent.group, "month")
		case "quarter", "quarterly", "quarters":
			set(&intent.group, "quarter")
		case "year", "yearly", "annual", "years":
			set(&intent.group, "year")
		case "item", "items", "resource", "resources", "holdings":
			intent.dataset = "inventory"
		case "minutes", "time", "effort", "duration":
			intent.dataset, intent.metric = "worklog", "sum(minutes)"
		case "entries", "activity", "events", "timesheets":
			intent.dataset, intent.metric = "worklog", "count(*)"
		}
	}
	return intent
}

func (intent evidenceIntent) rank(p plan) int {
	if intent.blocked || intent.kind != "" && p.kind != intent.kind || intent.group != "" && p.group != intent.group ||
		intent.dataset != "" && intent.dataset != p.dataset || intent.metric != "" && intent.metric != p.metric {
		return -1
	}
	score := 0
	if intent.dataset != "" {
		score += 2
	}
	if intent.kind != "" {
		score += 5
	}
	if intent.group != "" {
		score += 4
	}
	if score == 0 {
		return 0
	}
	// Prefer an exact shape over plans with extra predicates or dimensions.
	if intent.group == p.group {
		score++
	}
	if intent.kind == p.kind {
		score++
	}
	if p.limit == 100 {
		score++
	}
	return score
}

func byRelevance(a, b candidate) int { return b.score - a.score }

// This endpoint only supplies evidence for review. It issues no match handles
// and runs no analytics query. Rebuild the visible set even on conditional reads.
func retrieveKnowledge(r *request) (any, error) {
	in := knowledgeRequest{Limit: 5}
	if r.decode(&in) != nil || !in.valid() {
		return nil, invalid
	}
	out, err := collectChoices(r, in.Question, &in)
	if err != nil {
		return nil, err
	}
	items := slices.DeleteFunc(out.Items, func(c candidate) bool { return c.score == 0 })
	slices.SortStableFunc(items, byRelevance)
	items = items[:min(len(items), in.Limit)]
	result := knowledgeResult{Items: items, Action: "review_plan", ScoreKind: "lexical_rank"}
	if len(items) == 0 {
		result.Action = "insufficient_evidence"
	} else if out.Direct {
		result.Action = "direct_plan"
		result.ScoreKind = "exact_route"
	}
	key, err := memoryKey(r)
	if err != nil {
		return nil, err
	}
	want := in.IfSnapshot
	in.IfSnapshot = ""
	mac := hmac.New(sha256.New, key)
	// IDs bind the private source generation and current grant to this response.
	if err = json.NewEncoder(mac).Encode([]any{"snapshot-v1", r.user, in, result}); err != nil {
		return nil, err
	}
	result.Snapshot = hex.EncodeToString(mac.Sum(nil))
	for i := range items {
		r.requireCurrent(items[i].Expires)
		items[i].ID = ""
	}
	if want != "" && hmac.Equal([]byte(want), []byte(result.Snapshot)) {
		result.Items = []candidate{}
		result.Action = "unchanged"
	}
	return result, audit(r.tx, r.user, "analytics.knowledge", "", map[string]any{"action": result.Action, "returned": len(result.Items)})
}

// Forget only this caller's live mappings and dismissals. The contribution
// join disappears with them. Independently approved rules remain steward-owned.
func forgetMemory(r *request) (any, error) {
	res, err := r.tx.ExecContext(r.Context(), "DELETE FROM question_memory WHERE actor=?", r.user)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	out := map[string]int64{"removed": n}
	return out, audit(r.tx, r.user, "analytics.forget", "", out)
}
