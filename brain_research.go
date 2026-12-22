package main

import (
	"database/sql"
	"slices"
	"strings"
)

type brainQuery struct {
	Question   string `json:"question"`
	Mode       string `json:"mode,omitempty"`
	Space      string `json:"space,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	IfSnapshot string `json:"if_snapshot,omitempty"`
}

type citation struct {
	Source     string   `json:"source"`
	Space      string   `json:"space"`
	Steward    string   `json:"steward"`
	Origin     string   `json:"origin"`
	External   string   `json:"external"`
	Kind       string   `json:"kind"`
	Revision   int64    `json:"revision"`
	Title      string   `json:"title"`
	Link       string   `json:"link,omitempty"`
	Captured   int64    `json:"captured_at"`
	Expires    int64    `json:"expires_at"`
	Ordinal    int      `json:"passage"`
	Text       string   `json:"excerpt"`
	Similarity *float64 `json:"similarity,omitempty"`
	Matches    int      `json:"matched_terms,omitempty"`
	TitleHits  int      `json:"title_matches,omitempty"`
	Memory     string   `json:"memory,omitempty"`
	Reviewed   string   `json:"reviewed_answer,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
	ReviewedAt int64    `json:"reviewed_at,omitempty"`
}

type brief struct {
	Status    string     `json:"status"`
	Answer    string     `json:"answer,omitempty"`
	Retrieval string     `json:"retrieval,omitempty"`
	Evidence  []citation `json:"evidence"`
	Truncated bool       `json:"truncated"`
	TermCount int        `json:"query_terms"`
	Snapshot  string     `json:"snapshot"`
}

const citeColumns = `s.id,s.space,a.steward,s.origin,s.external,s.kind,s.revision,s.title,s.link,s.captured,s.expires,p.ordinal,p.body`
const citeFrom = ` FROM brain_sources s JOIN brain_readers a ON s.space=a.space
 JOIN brain_passages p ON p.source=s.id `
const liveSource = ` a.person=? AND s.withdrawn=0 AND s.expires>unixepoch() `

func (c *citation) fields() []any {
	return []any{&c.Source, &c.Space, &c.Steward, &c.Origin, &c.External, &c.Kind, &c.Revision, &c.Title, &c.Link, &c.Captured, &c.Expires, &c.Ordinal, &c.Text}
}

func openBrainSource(r *request) (any, error) {
	rows, err := r.tx.QueryContext(r.Context(), "SELECT "+citeColumns+citeFrom+" WHERE "+liveSource+" AND s.id=? ORDER BY p.ordinal", r.user, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []citation{}
	for rows.Next() {
		var c citation
		if err = rows.Scan(c.fields()...); err != nil {
			return nil, err
		}
		r.requireCurrent(c.Expires)
		out = append(out, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, missing
	}
	return out, nil
}

// Only normalize whitespace. Case, punctuation, negation and dates can all
// change business meaning. Approximate matches never become reviewed answers.
func normalizeQuestion(q string) string { return strings.Join(strings.Fields(q), " ") }
func validBrainQuestion(q string) bool {
	return strings.TrimSpace(q) != "" && len(q) <= 512 && !strings.ContainsRune(q, 0)
}

func (q brainQuery) matches(r *request, terms map[string]bool, approved bool) (*sql.Rows, error) {
	where := liveSource + " AND (?='' OR s.space=?) AND (?='' OR s.kind=?) "
	params := []any{r.user, q.Space, q.Space, q.Kind, q.Kind}
	if approved {
		// Retrieve one extra row. Even limit=1 must never silently mask conflicting
		// advice. An overflow forces clarification instead of choosing a winner.
		return r.tx.QueryContext(r.Context(), `SELECT `+citeColumns+`,m.id,m.answer,m.reviewer,m.reviewed`+citeFrom+`
 JOIN brain_memories m ON m.source=p.source AND m.ordinal=p.ordinal AND s.revision=m.revision
 WHERE `+where+` AND m.state='approved' AND m.normalized=? ORDER BY m.reviewed DESC,m.id LIMIT ?`,
			append(params, normalizeQuestion(q.Question), q.Limit+1)...)
	}
	keys := make([]string, 0, len(terms))
	for term := range terms {
		keys = append(keys, term)
	}
	slices.Sort(keys)
	for _, term := range keys {
		params = append(params, term)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")
	// All scores are local to a single source and query. The ranking cannot
	// depend on a hidden source's token frequency or position.
	return r.tx.QueryContext(r.Context(), `WITH hits AS (
 SELECT s.id,t.ordinal,count(*) AS matched,sum(t.in_title) AS title_hits
 FROM brain_terms t JOIN brain_sources s ON s.id=t.source JOIN brain_readers a ON s.space=a.space
 WHERE `+where+` AND t.term IN (`+placeholders+`)
 GROUP BY s.id,t.ordinal
 ), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY id ORDER BY matched DESC,ordinal) AS choice FROM hits
 )
 SELECT `+citeColumns+`,h.matched,h.title_hits`+citeFrom+`
 JOIN ranked h ON h.id=p.source AND h.ordinal=p.ordinal
 WHERE h.choice=1 AND a.person=?
 ORDER BY h.matched DESC,h.title_hits DESC,s.captured DESC,s.id LIMIT ?`, append(params, r.user, q.Limit+1)...)
}

func (q brainQuery) collect(r *request, terms map[string]bool, approved bool, out *brief) error {
	rows, err := q.matches(r, terms, approved)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c citation
		fields := c.fields()
		if approved {
			fields = append(fields, &c.Memory, &c.Reviewed, &c.Reviewer, &c.ReviewedAt)
		} else {
			fields = append(fields, &c.Matches, &c.TitleHits)
		}
		if err = rows.Scan(fields...); err != nil {
			return err
		}
		r.requireCurrent(c.Expires)
		if len(out.Evidence) == q.Limit {
			out.Truncated = true
			if approved {
				out.Answer = ""
				out.Status = "clarify"
			}
			break
		}
		if approved {
			if len(out.Evidence) == 0 {
				out.Status = "reviewed"
				out.Answer = c.Reviewed
			} else if c.Reviewed != out.Answer {
				out.Status = "clarify"
				out.Answer = ""
			}
		} else {
			out.Status = "evidence"
		}
		out.Evidence = append(out.Evidence, c)
	}
	return rows.Err()
}

func research(r *request) (any, error) {
	var in brainQuery
	if r.decode(&in) != nil || !validBrainQuestion(in.Question) || in.Space != "" && !identifier.MatchString(in.Space) || in.Limit < 0 || in.Limit > 10 {
		return nil, invalid
	}
	switch in.Kind {
	case "", "document", "decision", "runbook", "thread", "ticket", "incident", "metric":
	default:
		return nil, invalid
	}
	if in.Mode == "" {
		in.Mode = "lexical"
		if r.semantic {
			in.Mode = "hybrid"
		}
	}
	if in.Mode != "lexical" && in.Mode != "semantic" && in.Mode != "hybrid" {
		return nil, invalid
	}
	if in.Mode != "lexical" && !r.semantic {
		return nil, failure{503, "semantic search unavailable"}
	}
	if in.Limit == 0 {
		in.Limit = 5
	}
	terms := brainTerms(in.Question)
	if len(terms) > 48 {
		return nil, invalid
	}
	out := brief{Status: "insufficient", TermCount: len(terms), Evidence: []citation{}}
	if err := in.collect(r, terms, true, &out); err != nil {
		return nil, err
	}
	if len(out.Evidence) > 0 {
		out.Retrieval = "review"
	} else if in.Mode != "lexical" {
		out.Retrieval = in.Mode
		if r.vectors == nil {
			live, err := in.hasPassages(r)
			if err != nil {
				return nil, err
			}
			if live {
				return inference{in.Question}, audit(r.tx, r.user, "brain.encode_query", "", in.Mode)
			}
		} else if err := in.ranked(r, terms, &out); err != nil {
			return nil, err
		}
	} else if len(terms) > 0 {
		out.Retrieval = "lexical"
		if err := in.collect(r, terms, false, &out); err != nil {
			return nil, err
		}
	}
	previous := in.IfSnapshot
	in.IfSnapshot = ""
	out.Snapshot = brainDigest([]any{r.user, in, out})
	if previous != "" && previous != out.Snapshot {
		return nil, changedKnowledge
	}
	return out, audit(r.tx, r.user, "brain.research", "", map[string]any{"status": out.Status, "citations": len(out.Evidence)})
}
