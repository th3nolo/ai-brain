package main

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

const vectorModel = "minilm-multi-e8f8c211-mean128-v1"
const vectorBytes = 384 * 4
const maxScan = 8192

// This value can only travel between the endpoint and execute. It is never
// serialized to a caller. The worker sees texts, not bearer tokens or grants.
type inference []string
type embedFunc func(context.Context, inference) ([][]byte, error)

func embeddingText(title, text string) string { return title + "\n" + text }

func socketEncoder(path string) embedFunc {
	return func(ctx context.Context, input inference) ([][]byte, error) {
		dir, err := os.Lstat(filepath.Dir(path))
		if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 || dir.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
			return nil, busy
		}
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
			return nil, busy
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
		if err != nil {
			return nil, err
		}
		defer conn.Close()
		if deadline, ok := ctx.Deadline(); ok {
			if err = conn.SetDeadline(deadline); err != nil {
				return nil, err
			}
		}
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		if err = json.NewEncoder(conn).Encode(input); err != nil {
			return nil, err
		}
		const header = vectorModel + "\n"
		expected := len(header) + len(input)*vectorBytes
		data, err := io.ReadAll(io.LimitReader(conn, int64(expected+1)))
		if err != nil || len(data) != expected || string(data[:len(header)]) != header {
			return nil, errors.New("invalid encoder response")
		}
		out := make([][]byte, len(input))
		for i := range out {
			off := len(header) + i*vectorBytes
			out[i] = data[off : off+vectorBytes]
		}
		return out, nil
	}
}

func dot(x, y []byte) float64 {
	var sum float64
	for i := 0; i < vectorBytes; i += 4 {
		a := math.Float32frombits(binary.LittleEndian.Uint32(x[i:]))
		b := math.Float32frombits(binary.LittleEndian.Uint32(y[i:]))
		sum += float64(a) * float64(b)
	}
	return sum
}

func validVector(v []byte) bool {
	return len(v) == vectorBytes && math.Abs(dot(v, v)-1) < 0.0001
}

func saveVector(tx *sql.Tx, id string, ordinal int, v []byte) error {
	_, err := tx.Exec(`INSERT INTO brain_vectors VALUES(?,?,?,?)
 ON CONFLICT(source,ordinal) DO UPDATE SET model=excluded.model,embedding=excluded.embedding`, id, ordinal, vectorModel, v)
	return err
}

func (q brainQuery) hasPassages(r *request) (bool, error) {
	var anyLive bool
	err := r.tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1"+citeFrom+"WHERE "+liveSource+
		" AND (?='' OR s.space=?) AND (?='' OR s.kind=?))", r.user, q.Space, q.Space, q.Kind, q.Kind).Scan(&anyLive)
	return anyLive, err
}

// Score only the caller's current audience. Preserve the strongest passage
// per source; lexical overlap is local to this passage, never corpus-wide.
func (q brainQuery) ranked(r *request, terms map[string]bool, out *brief) error {
	rows, err := r.tx.QueryContext(r.Context(), "SELECT "+citeColumns+",v.embedding"+citeFrom+
		`LEFT JOIN brain_vectors v ON v.source=p.source AND v.ordinal=p.ordinal AND v.model=?
 WHERE `+liveSource+` AND (?='' OR s.space=?) AND (?='' OR s.kind=?) LIMIT ?`,
		vectorModel, r.user, q.Space, q.Space, q.Kind, q.Kind, maxScan+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	type hit struct {
		c     citation
		score float64
	}
	best := make(map[string]hit)
	n := 0
	for rows.Next() {
		n++
		if n > maxScan {
			return failure{422, "narrow the research space or kind"}
		}
		var c citation
		var v []byte
		if err = rows.Scan(append(c.fields(), &v)...); err != nil {
			return err
		}
		if v == nil {
			return failure{409, "semantic index needs reindex"}
		}
		if !validVector(v) {
			return busy
		}
		cosine := min(1.0, max(-1.0, dot(r.vectors[0], v)))
		c.Similarity = &cosine
		score := cosine
		if q.Mode == "hybrid" && len(terms) > 0 {
			title := brainTerms(c.Title)
			text := brainTerms(c.Text)
			for term := range terms {
				if title[term] {
					c.TitleHits++
				}
				if title[term] || text[term] {
					c.Matches++
				}
			}
			score += 0.08 * float64(c.Matches) / float64(len(terms))
		}
		// Preserve lexical evidence in hybrid mode, even for rare identifiers.
		if cosine < 0.35 && c.Matches == 0 {
			continue
		}
		old, ok := best[c.Source]
		if !ok || score > old.score || score == old.score && c.Ordinal < old.c.Ordinal {
			best[c.Source] = hit{c, score}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	ranked := make([]hit, 0, len(best))
	for _, h := range best {
		ranked = append(ranked, h)
	}
	slices.SortFunc(ranked, func(a, b hit) int {
		if a.score > b.score || a.score == b.score && a.c.Source < b.c.Source {
			return -1
		}
		if a.score == b.score && a.c.Source == b.c.Source {
			return 0
		}
		return 1
	})
	out.Truncated = len(ranked) > q.Limit
	for _, h := range ranked[:min(q.Limit, len(ranked))] {
		out.Status = "evidence"
		out.Evidence = append(out.Evidence, h.c)
		r.requireCurrent(h.c.Expires)
	}
	return nil
}

// Local operator backfill for previous installations. Never hold a database
// connection during inference. Re-check revision and liveness under the lock.
func backfill(db *sql.DB, encode embedFunc) error {
	total := 0
	var afterSource string
	var afterOrdinal int
	for {
		var id, title, text string
		var rev int64
		var ord int
		err := db.QueryRow(`SELECT s.id,s.revision,s.title,p.ordinal,p.body FROM brain_passages p
 JOIN brain_sources s ON s.id=p.source
 LEFT JOIN brain_vectors v ON v.source=p.source AND v.ordinal=p.ordinal AND v.model=?
 WHERE s.withdrawn=0 AND s.expires>unixepoch() AND v.source IS NULL AND (p.source,p.ordinal)>(?,?)
 ORDER BY p.source,p.ordinal LIMIT 1`, vectorModel, afterSource, afterOrdinal).Scan(&id, &rev, &title, &ord, &text)
		if errors.Is(err, sql.ErrNoRows) {
			fmt.Printf("Indexed %d passages\n", total)
			return nil
		}
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		vectors, err := encode(ctx, inference{embeddingText(title, text)})
		cancel()
		if err != nil || len(vectors) != 1 || !validVector(vectors[0]) {
			return busy
		}
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		var current bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM brain_sources WHERE id=? AND revision=? AND withdrawn=0 AND expires>unixepoch())`, id, rev).Scan(&current)
		if err == nil && current {
			err = saveVector(tx, id, ord, vectors[0])
		}
		if err == nil && current {
			err = audit(tx, "@operator", "brain.reindex", id, ord)
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		if current {
			afterSource, afterOrdinal = id, ord
			total++
		}
	}
}
