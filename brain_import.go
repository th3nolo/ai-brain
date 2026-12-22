package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// Compare content across refreshes independently of the event digest.
// Validation forbids NUL in all four fields.
func (d documentEvent) contentHash() string {
	if d.Withdraw {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{d.Kind, d.Title, d.Link, d.Body}, "\x00"))))
}

type importEntry struct {
	Revision  int64  `json:"revision"`
	Expires   int64  `json:"expires_at"`
	Withdrawn bool   `json:"withdrawn"`
	Hash      string `json:"content_hash,omitempty"`
}

// The steward can recover after a partial sync without copying the source
// text or maintaining a second database. Never truncate a reconciliation.
func importInventory(r *request) (any, error) {
	space, origin := r.PathValue("space"), r.PathValue("origin")
	if !identifier.MatchString(origin) || !strings.HasPrefix(origin, "sync-") {
		return nil, invalid
	}
	var team string
	ctx := r.Context()
	err := r.tx.QueryRowContext(ctx, `SELECT team FROM brain_spaces WHERE id=? AND steward=?
 AND EXISTS (SELECT 1 FROM brain_readers WHERE space=? AND person=?)`, space, r.user, space, r.user).Scan(&team)
	if err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(ctx, `SELECT external,revision,expires,withdrawn,CASE WHEN expires>unixepoch() THEN content_hash ELSE '' END
 FROM brain_sources WHERE space=? AND origin=? LIMIT 101`, space, origin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := map[string]importEntry{}
	for rows.Next() {
		var key string
		var item importEntry
		if err = rows.Scan(&key, &item.Revision, &item.Expires, &item.Withdrawn, &item.Hash); err != nil {
			return nil, err
		}
		if len(items) >= 100 {
			return nil, failure{422, "import origin exceeds 100 sources"}
		}
		items[key] = item
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"team": team, "items": items}, audit(r.tx, r.user, "brain.inventory", space, origin)
}
