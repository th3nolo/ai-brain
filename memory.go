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

func memoryKey(r *request) ([]byte, error) {
	if r.secret == nil {
		if err := r.tx.QueryRowContext(r.Context(), "SELECT secret FROM memory_key WHERE id=1").Scan(&r.secret); err != nil {
			return nil, err
		}
	}
	return r.secret, nil
}

func questionFingerprint(key []byte, user, question string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(user + "\x00" + questionKey(question)))
	return mac.Sum(nil)
}

// A confirmed phrase can lack a domain keyword. Use the private key only
// to locate its domain. Normal grant, review and plan checks still follow.
func rememberedDomain(r *request, q string) (domain, error) {
	key, err := memoryKey(r)
	if err != nil {
		return domain{}, err
	}
	var name string
	err = r.tx.QueryRowContext(r.Context(), `SELECT domain FROM question_memory
 WHERE actor=? AND fingerprint=? AND embedded=1 AND dismissed=0 AND created>unixepoch('now','-30 days')`,
		r.user, questionFingerprint(key, r.user, q)).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return domain{}, uncovered
	}
	if err != nil {
		return domain{}, err
	}
	if d, ok := domainByID(name); ok {
		return d, nil
	}
	return domain{}, uncovered
}

// Called only after resolving an active, reviewed domain without an exact example.
func (b *bundle) recall(r *request, question string) error {
	secret, err := memoryKey(r)
	if err != nil {
		return err
	}
	m := &b.remembered
	m.fingerprint = questionFingerprint(secret, r.user, question)
	var intentSQL string
	intent, ok := semanticIntent(question)
	if ok && b.allows(intent) {
		intentSQL = intent.String()
		mac := hmac.New(sha256.New, secret)
		mac.Write([]byte(r.user + "\x00intent-v1\x00" + intentSQL))
		m.semantic = mac.Sum(nil)
	}
	var statement string
	var exact bool
	err = r.tx.QueryRowContext(r.Context(), `SELECT generation,statement,fingerprint=? AS exact,coalesce(learning,'') FROM question_memory
 WHERE actor=? AND dismissed=0 AND (fingerprint=? OR (semantic=? AND statement=?)) AND domain=? AND revision=? AND review_version=? AND created>unixepoch('now','-30 days')
 ORDER BY exact DESC,created DESC,rowid DESC LIMIT 1`,
		m.fingerprint, r.user, m.fingerprint, m.semantic, intentSQL, b.ID, b.Revision, b.ReviewVersion).Scan(&m.generation, &statement, &exact, &m.learning)
	m.route = "memory"
	if !exact {
		m.route = "semantic"
	}
	if errors.Is(err, sql.ErrNoRows) && m.semantic != nil {
		m.route = "shared"
		err = r.tx.QueryRowContext(r.Context(), `SELECT id,statement FROM learnings WHERE domain=? AND revision=? AND review_version=? AND statement=? AND state='approved'`, b.ID, b.Revision, b.ReviewVersion, intentSQL).Scan(&m.learning, &statement)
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
	_, err := r.tx.ExecContext(r.Context(), `INSERT INTO question_memory(actor,fingerprint,domain,revision,review_version,generation,statement,semantic,embedded,learning)
 VALUES(?,?,?,?,?,?,?,?,?,nullif(?,'')) ON CONFLICT(actor,fingerprint) DO UPDATE SET
 embedded=excluded.embedded,learning=excluded.learning,dismissed=0,semantic=excluded.semantic,domain=excluded.domain,revision=excluded.revision,
 review_version=excluded.review_version,generation=excluded.generation,statement=excluded.statement,created=excluded.created`,
		r.user, g.fingerprint, domain, g.Revision, g.ReviewVersion, g.Generation, statement, g.semantic, g.Method == "embedding", g.Learning)
	if err != nil {
		return err
	}
	_, err = r.tx.ExecContext(r.Context(), `DELETE FROM question_memory WHERE actor=? AND (created<=unixepoch('now','-30 days') OR rowid IN
 (SELECT rowid FROM question_memory WHERE actor=? ORDER BY created DESC,rowid DESC LIMIT -1 OFFSET 256))`, r.user, r.user)
	return err
}

var staleMemory = failure{409, "no current personal plan for this query"}

func correctionGeneration(id string) string { return "correction/" + id }

func reviseMemory(r *request, generation, id, statement string) error {
	if statement == "" {
		_, err := r.tx.ExecContext(r.Context(), "UPDATE question_memory SET dismissed=1 WHERE actor=? AND generation=? AND embedded=1", r.user, generation)
		if err != nil {
			return err
		}
		_, err = r.tx.ExecContext(r.Context(), "DELETE FROM question_memory WHERE actor=? AND generation=? AND embedded=0", r.user, generation)
		return err
	}
	var name, revision string
	var version int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT domain,revision,review_version FROM question_memory
 WHERE actor=? AND generation=? AND dismissed=0 AND created>unixepoch('now','-30 days')`, r.user, generation).Scan(&name, &revision, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return staleMemory
	}
	if err != nil {
		return err
	}
	d, ok := domainByID(name)
	if !ok {
		return staleMemory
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
		correctionGeneration(id), statement, r.user, generation)
	return err
}
