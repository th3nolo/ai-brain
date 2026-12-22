package main

import (
	"errors"
	"math"
	"regexp"
	"slices"
	"strings"
)

var localEncoder = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,80}(:[a-zA-Z0-9_.-]{1,64})?$`)
var badVector = errors.New("invalid local embedding response")
var weakMatch = errors.New("no confident memory match, rephrase or use the reviewed planner")

type suggestion struct {
	evidence
	ScoreKind string  `json:"score_kind"`
	Confirm   bool    `json:"confirmation_required"`
	Match     string  `json:"match"`
	SQL       string  `json:"sql"`
	Source    string  `json:"source"`
	Score     float64 `json:"similarity"`
}

func cosine(a, b []float64) (float64, error) {
	if len(a) < 1 || len(a) > 4096 || len(a) != len(b) {
		return 0, badVector
	}
	var dot, x, y float64
	for i, v := range a {
		dot += v * b[i]
		x += v * v
		y += b[i] * b[i]
	}
	if x == 0 || y == 0 || math.IsInf(x+y, 0) || math.IsNaN(x+y) {
		return 0, badVector
	}
	score := dot / math.Sqrt(x) / math.Sqrt(y)
	if math.IsInf(score, 0) || math.IsNaN(score) {
		return 0, badVector
	}
	return score, nil
}

// Embeddings are transient. Batch only the question and controlled labels,
// never the API token, audit text, query results or private source prompts.
func (a analyst) suggest(question, model string) (any, error) {
	if !localEncoder.MatchString(model) || strings.Contains(strings.ToLower(model), "cloud") {
		return nil, invalid
	}
	if _, err := parseQuestion(question); err != unsupportedQuestion {
		if err != nil {
			return nil, err
		}
		return a.answer(question)
	}
	var options choices
	if err := a.send("/matches", map[string]string{"question": question}, &options); err != nil {
		return nil, err
	}
	if options.Direct {
		return a.answer(question)
	}
	best, second := -2.0, -2.0
	var pick candidate
	for batch := range slices.Chunk(options.Items, 12) {
		texts := []string{question}
		for _, item := range batch {
			texts = append(texts, item.Text)
		}
		var response struct{ Embeddings [][]float64 }
		if err := a.send("/api/embed", map[string]any{"model": model, "input": texts, "truncate": false}, &response); err != nil {
			return nil, err
		}
		if len(response.Embeddings) != len(texts) {
			return nil, badVector
		}
		for i, item := range batch {
			score, err := cosine(response.Embeddings[0], response.Embeddings[i+1])
			if err != nil {
				return nil, err
			}
			if score > best {
				second, best, pick = best, score, item
			} else if score > second {
				second = score
			}
		}
	}
	if best < 0.55 || best-second < 0.05 {
		return nil, weakMatch
	}
	return suggestion{evidence: pick.evidence, ScoreKind: "cosine", Confirm: true, Match: pick.ID, SQL: pick.SQL, Source: pick.Source, Score: best}, nil
}

func (a analyst) confirm(question, match string) (queryResult, error) {
	var result queryResult
	err := a.send("/query", map[string]any{"question": question, "match": match, "require_verified": a.verified}, &result)
	return result, err
}
