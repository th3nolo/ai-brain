package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"errors"
)

type rememberedPlan struct {
	fingerprint     []byte
	generation      string
	semantic        []byte
	route, learning string
	plan            plan
}

// Called only after resolving an active, reviewed domain without an exact example.
func (b *bundle) recall(r *request, question string) error {
	var secret []byte
	if err := r.tx.QueryRowContext(r.Context(), "SELECT secret FROM memory_key WHERE id=1").Scan(&secret); err != nil {
		return err
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(r.user + "\x00" + questionKey(question)))
	m := &b.remembered
	m.fingerprint = mac.Sum(nil)
	intent, ok := semanticIntent(question)
	if ok && b.allows(intent) {
		mac.Reset()
		mac.Write([]byte(r.user + "\x00intent-v1\x00" + intent.String()))
		m.semantic = mac.Sum(nil)
	}
	var statement string
	var exact bool
	err := r.tx.QueryRowContext(r.Context(), `SELECT generation,statement,fingerprint=? AS exact FROM question_memory
 WHERE actor=? AND (fingerprint=? OR (semantic=? AND statement=?)) AND domain=? AND revision=? AND review_version=? AND created>unixepoch()-2592000
 ORDER BY exact DESC,created DESC,rowid DESC LIMIT 1`,
		m.fingerprint, r.user, m.fingerprint, m.semantic, intent.String(), b.ID, b.Revision, b.ReviewVersion).Scan(&m.generation, &statement, &exact)
	m.route = "memory"
	if !exact {
		m.route = "semantic"
	}
	if errors.Is(err, sql.ErrNoRows) && m.semantic != nil {
		m.route = "shared"
		err = r.tx.QueryRowContext(r.Context(), `SELECT id,statement FROM learnings WHERE domain=? AND revision=? AND review_version=? AND statement=? AND state='approved'`, b.ID, b.Revision, b.ReviewVersion, intent.String()).Scan(&m.learning, &statement)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	m.plan, err = parseSQL(statement)
	if err != nil || !b.allows(m.plan) {
		return forbidden
	}
	b.Memory = true
	return nil
}

func remember(r *request, domain, statement string, g *guidanceTrace) error {
	_, err := r.tx.ExecContext(r.Context(), `INSERT INTO question_memory(actor,fingerprint,domain,revision,review_version,generation,statement,semantic)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(actor,fingerprint) DO UPDATE SET semantic=excluded.semantic,domain=excluded.domain,revision=excluded.revision,
 review_version=excluded.review_version,generation=excluded.generation,statement=excluded.statement,created=excluded.created`,
		r.user, g.fingerprint, domain, g.Revision, g.ReviewVersion, g.Generation, statement, g.semantic)
	if err != nil {
		return err
	}
	_, err = r.tx.ExecContext(r.Context(), `DELETE FROM question_memory WHERE actor=? AND (created<=unixepoch()-2592000 OR rowid IN
 (SELECT rowid FROM question_memory WHERE actor=? ORDER BY created DESC,rowid DESC LIMIT -1 OFFSET 256))`, r.user, r.user)
	return err
}

var staleMemory = failure{409, "no current personal plan for this query"}

func reviseMemory(r *request, generation, id, statement string) error {
	if statement == "" {
		_, err := r.tx.ExecContext(r.Context(), "DELETE FROM question_memory WHERE actor=? AND generation=?", r.user, generation)
		return err
	}
	var name, revision string
	var version int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT domain,revision,review_version FROM question_memory
 WHERE actor=? AND generation=? AND created>unixepoch()-2592000`, r.user, generation).Scan(&name, &revision, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return staleMemory
	}
	if err != nil {
		return err
	}
	for _, d := range domains {
		if d.ID != name {
			continue
		}
		v, err := inspectDomain(r, d, true)
		if err != nil {
			return err
		}
		if v.Status != "active" || v.Bundle.Revision != revision || v.Bundle.ReviewVersion != version {
			return needsReview
		}
		p, err := parseSQL(statement)
		if err != nil || !v.Bundle.allows(p) {
			return forbidden
		}
		if _, err = authorizePlan(r, p, false); err != nil {
			return err
		}
		_, err = r.tx.ExecContext(r.Context(), `UPDATE question_memory SET generation=?,statement=?,created=unixepoch() WHERE actor=? AND generation=?`,
			"correction/"+id, statement, r.user, generation)
		return err
	}
	return staleMemory
}
