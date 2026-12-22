package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var changedKnowledge = failure{409, "knowledge changed, refresh and retry"}

type brainSpace struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Team    string `json:"team"`
	Steward string `json:"steward"`
	Version int    `json:"version"`
}

func configureSpace(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	var in struct {
		Name, Team, Steward string
		Expected            *int `json:"expected_version"`
	}
	id := r.PathValue("space")
	if r.decode(&in) != nil || !identifier.MatchString(id) || !identifier.MatchString(in.Team) || !identifier.MatchString(in.Steward) || !label(in.Name) || in.Expected == nil || *in.Expected < 0 {
		return nil, invalid
	}
	ctx := r.Context()
	var one int
	if err := r.tx.QueryRowContext(ctx, "SELECT 1 FROM teams WHERE team=? AND person=?", in.Team, in.Steward).Scan(&one); err != nil {
		return nil, err
	}
	var res sql.Result
	var err error
	if *in.Expected == 0 {
		res, err = r.tx.ExecContext(ctx, `INSERT INTO brain_spaces VALUES(?,?,?,?,1) ON CONFLICT(id) DO NOTHING`, id, in.Name, in.Team, in.Steward)
	} else {
		// Changing the entire audience requires separately republishing the sources.
		res, err = r.tx.ExecContext(ctx, `UPDATE brain_spaces SET name=?,steward=?,version=version+1 WHERE id=? AND team=? AND version=?`, in.Name, in.Steward, id, in.Team, *in.Expected)
	}
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return nil, changedKnowledge
	}
	v := brainSpace{id, in.Name, in.Team, in.Steward, *in.Expected + 1}
	return v, audit(r.tx, r.user, "brain.space", id, v.Version)
}

func brainSpaces(r *request) (any, error) {
	rows, err := r.tx.QueryContext(r.Context(), `SELECT s.id,s.name,s.team,s.steward,s.version FROM brain_spaces s
 JOIN brain_readers a ON a.space=s.id WHERE a.person=? ORDER BY s.id LIMIT 101`, r.user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []brainSpace{}
	for rows.Next() {
		var v brainSpace
		if err = rows.Scan(&v.ID, &v.Name, &v.Team, &v.Steward, &v.Version); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return map[string]any{"spaces": out[:min(100, len(out))], "truncated": len(out) > 100}, rows.Err()
}

func requireSteward(r *request, space string) error {
	var one int
	return r.tx.QueryRowContext(r.Context(), `SELECT 1 FROM brain_readers WHERE person=? AND space=? AND steward=person`, r.user, space).Scan(&one)
}

type documentEvent struct {
	Revision int64  `json:"revision"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Link     string `json:"link"`
	Body     string `json:"body"`
	Expires  int64  `json:"expires_at"`
	Withdraw bool   `json:"withdraw"`
}

func brainDigest(v any) string {
	// Callers use JSON-safe values, including finite similarity scores.
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (d documentEvent) valid(now int64) bool {
	if d.Revision < 1 {
		return false
	}
	if d.Withdraw {
		return d == (documentEvent{Revision: d.Revision, Withdraw: true})
	}
	switch d.Kind {
	case "document", "decision", "runbook", "thread", "ticket", "incident", "metric":
	default:
		return false
	}
	if d.Link != "" {
		u, err := url.Parse(d.Link)
		if err != nil || len(d.Link) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(d.Link, " \t\r\n\\") {
			return false
		}
	}
	return label(d.Title) && len(d.Body) <= 64<<10 && strings.TrimSpace(d.Body) != "" && !strings.ContainsRune(d.Body, 0) && d.Expires > now && d.Expires <= now+366*86400
}

// Preserve paragraph order and complete UTF-8 characters. A citation addresses
// exactly one passage at one revision, independent of the ranking algorithm.
func paragraphs(body string) []string {
	var out []string
	for _, s := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n\n") {
		for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
			k := min(1200, len(s))
			if k < len(s) {
				for !utf8.RuneStart(s[k]) {
					k--
				}
				if p := strings.LastIndexAny(s[:k], " \t\n"); p > k/2 {
					k = p
				}
			}
			out = append(out, s[:k])
			s = s[k:]
		}
	}
	return out
}

func brainTerms(s string) map[string]bool {
	m := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if len(word) > 80 {
			continue
		}
		switch word {
		case "a", "an", "the", "or", "can", "is", "are", "do", "does", "i", "we", "to", "of", "for", "in", "it", "who", "why", "and", "what", "how", "when", "where", "was", "which", "our", "this", "on", "at", "please", "my":
			continue
		}
		m[word] = true
	}
	return m
}

func indexPassages(r *request, id string, d documentEvent) error {
	blocks := paragraphs(d.Body)
	if len(blocks) > 128 {
		return invalid
	}
	title := brainTerms(d.Title)
	ctx := r.Context()
	stmt, err := r.tx.PrepareContext(ctx, `INSERT INTO brain_terms VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, block := range blocks {
		if _, err = r.tx.ExecContext(ctx, `INSERT INTO brain_passages VALUES(?,?,?)`, id, i+1, block); err != nil {
			return err
		}
		terms := brainTerms(block)
		for k := range title {
			terms[k] = true
		}
		for term := range terms {
			if _, err = stmt.ExecContext(ctx, term, id, i+1, title[term]); err != nil {
				return err
			}
		}
	}
	return nil
}

func syncBrainSource(r *request) (any, error) {
	space, origin, key := r.PathValue("space"), r.PathValue("origin"), r.PathValue("external")
	if err := requireSteward(r, space); err != nil {
		return nil, err
	}
	var d documentEvent
	now := time.Now().Unix()
	if r.decode(&d) != nil || !identifier.MatchString(origin) || !identifier.MatchString(key) || !d.valid(now) {
		return nil, invalid
	}
	ctx := r.Context()
	var id, previous string
	var revision int64
	err := r.tx.QueryRowContext(ctx, `SELECT id,revision,digest FROM brain_sources WHERE space=? AND origin=? AND external=?`, space, origin, key).Scan(&id, &revision, &previous)
	if errors.Is(err, sql.ErrNoRows) {
		id = newID()
	} else if err != nil {
		return nil, err
	}
	digest := brainDigest(d)
	if d.Revision < revision || d.Revision == revision && digest != previous {
		return nil, changedKnowledge
	}
	if d.Revision > revision {
		if r.semantic && !d.Withdraw && r.vectors == nil {
			blocks := paragraphs(d.Body)
			if len(blocks) == 0 || len(blocks) > 128 {
				return nil, invalid
			}
			for i, text := range blocks {
				blocks[i] = embeddingText(d.Title, text)
			}
			return inference(blocks), audit(r.tx, r.user, "brain.encode", space, len(blocks))
		}
		if _, err = r.tx.ExecContext(ctx, `DELETE FROM brain_passages WHERE source=?`, id); err != nil {
			return nil, err
		}
		_, err = r.tx.ExecContext(ctx, `INSERT INTO brain_sources(id,space,origin,external,revision,digest,kind,title,link,captured,expires,withdrawn,content_hash)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,digest=excluded.digest,
 kind=excluded.kind,title=excluded.title,link=excluded.link,captured=excluded.captured,expires=excluded.expires,withdrawn=excluded.withdrawn,content_hash=excluded.content_hash`,
			id, space, origin, key, d.Revision, digest, d.Kind, d.Title, d.Link, now, d.Expires, d.Withdraw, d.contentHash())
		if err != nil {
			return nil, err
		}
		if !d.Withdraw {
			if err = indexPassages(r, id, d); err != nil {
				return nil, err
			}
			for i, vector := range r.vectors {
				if err = saveVector(r.tx, id, i+1, vector); err != nil {
					return nil, err
				}
			}
		}
	}
	receipt := map[string]any{"id": id, "revision": d.Revision, "withdrawn": d.Withdraw, "replayed": d.Revision == revision}
	return receipt, audit(r.tx, r.user, "brain.sync", id, receipt)
}
