package main

import "strings"

type brainProposal struct {
	Source   string `json:"source"`
	Revision int64  `json:"revision"`
	Ordinal  int    `json:"passage"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func proposeAnswer(r *request) (any, error) {
	var in brainProposal
	if r.decode(&in) != nil || !validBrainQuestion(in.Question) || len(brainTerms(in.Question)) > 48 || len(in.Answer) > 2048 ||
		strings.TrimSpace(in.Answer) == "" || strings.ContainsRune(in.Answer, 0) || !identifier.MatchString(in.Source) || in.Revision < 1 || in.Ordinal < 1 {
		return nil, invalid
	}
	var steward string
	var expires int64
	err := r.tx.QueryRowContext(r.Context(), `SELECT a.steward,s.expires `+citeFrom+` WHERE `+liveSource+`
 AND s.id=? AND s.revision=? AND p.ordinal=?`, r.user, in.Source, in.Revision, in.Ordinal).Scan(&steward, &expires)
	if err != nil {
		return nil, err
	}
	if steward == r.user {
		return nil, forbidden
	}
	r.requireCurrent(expires)
	id := newID()
	res, err := r.tx.ExecContext(r.Context(), `INSERT INTO brain_memories(id,source,ordinal,revision,question,normalized,answer,author,created,state)
 VALUES(?,?,?,?,?,?,?,?,unixepoch(),'pending') ON CONFLICT DO NOTHING`, id, in.Source, in.Ordinal, in.Revision, in.Question, normalizeQuestion(in.Question), in.Answer, r.user)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return nil, changedKnowledge
	}
	return map[string]string{"id": id, "state": "pending"}, audit(r.tx, r.user, "brain.propose", id, nil)
}

type proposedMemory struct {
	ID       string   `json:"id"`
	Author   string   `json:"author"`
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Evidence citation `json:"evidence"`
}

func pendingAnswers(r *request) (any, error) {
	space := r.PathValue("space")
	if err := requireSteward(r, space); err != nil {
		return nil, err
	}
	rows, err := r.tx.QueryContext(r.Context(), `SELECT m.id,m.author,m.question,m.answer,`+citeColumns+citeFrom+`
 JOIN brain_memories m ON m.source=s.id AND m.revision=s.revision AND m.ordinal=p.ordinal
 WHERE `+liveSource+` AND s.space=? AND m.state='pending' ORDER BY m.created,m.id LIMIT 26`, r.user, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []proposedMemory{}
	for rows.Next() {
		var item proposedMemory
		if err = rows.Scan(append([]any{&item.ID, &item.Author, &item.Question, &item.Answer}, item.Evidence.fields()...)...); err != nil {
			return nil, err
		}
		r.requireCurrent(item.Evidence.Expires)
		out = append(out, item)
	}
	return map[string]any{"pending": out[:min(len(out), 25)], "truncated": len(out) > 25}, rows.Err()
}

func reviewAnswer(r *request) (any, error) {
	var input struct {
		State    string
		Revision int64
	}
	if r.decode(&input) != nil || input.Revision < 1 || input.State != "approved" && input.State != "retired" {
		return nil, invalid
	}
	id := r.PathValue("id")
	ctx := r.Context()
	var state, author string
	var expires int64
	err := r.tx.QueryRowContext(ctx, `SELECT m.state,m.author,s.expires FROM brain_memories m
 JOIN brain_sources s ON s.id=m.source AND s.revision=m.revision JOIN brain_readers a ON s.space=a.space
 WHERE `+liveSource+` AND a.steward=a.person AND m.id=? AND m.revision=?`, r.user, id, input.Revision).Scan(&state, &author, &expires)
	if err != nil {
		return nil, err
	}
	if state == "retired" || state == input.State {
		return nil, changedKnowledge
	}
	r.requireCurrent(expires)
	if input.State == "approved" {
		if r.user == author {
			return nil, forbidden
		}
		_, err = r.tx.ExecContext(ctx, `UPDATE brain_memories SET state='approved',reviewer=?,reviewed=unixepoch() WHERE id=?`, r.user, id)
	} else {
		_, err = r.tx.ExecContext(ctx, `UPDATE brain_memories SET state='retired' WHERE id=?`, id)
	}
	if err != nil {
		return nil, err
	}
	return r.event("brain."+input.State, id, input.Revision)
}
