package engineering

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

//go:embed cases.json
var corpus []byte

type task struct {
	Merge   string `json:"merge"`
	Request string `json:"request"`
}
type pick struct {
	Files   []string `json:"files,omitempty"`
	Hits    *int     `json:"hits,omitempty"`
	Failure string   `json:"failure,omitempty"`
}
type pair struct {
	Baseline  pick `json:"baseline"`
	WithGraph pick `json:"withGraph"`
}
type score struct {
	Precision float64 `json:"precisionAt3"`
	Recall    float64 `json:"recallAt3"`
}
type means struct {
	Baseline  score `json:"baseline"`
	WithGraph score `json:"withGraph"`
	Uniform   score `json:"uniformExpectation"`
}
type result struct {
	task
	Parent     string   `json:"parent"`
	Candidates int      `json:"candidates"`
	Existing   []string `json:"changedExisting"`
	Added      []string `json:"addedOutsideScore"`
	Trials     []pair   `json:"trials"`
	Complete   int      `json:"completePairs"`
	Means      *means   `json:"means,omitempty"`
	Verdict    string   `json:"verdict"`
}
type report struct {
	Planner  string   `json:"planner"`
	Metric   string   `json:"metric"`
	Trials   int      `json:"trialsPerMerge"`
	Cases    []result `json:"cases"`
	Complete int      `json:"gradedMerges"`
	Missing  int      `json:"incompletePairs"`
	Better   int      `json:"better"`
	Tied     int      `json:"tied"`
	Worse    int      `json:"worse"`
	Macro    *means   `json:"macro,omitempty"`
}

func predict(plan planner, b brief, seed int) pick {
	files, err := plan(b, seed)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return pick{Failure: "timeout"}
		}
		return pick{Failure: "planner unavailable or invalid response"}
	}
	if len(files) != top {
		return pick{Failure: "expected three files"}
	}
	for i, p := range files {
		if _, ok := b.Symbols[p]; !ok || slices.Contains(files[:i], p) {
			return pick{Failure: "unknown or duplicate selection"}
		}
	}
	return pick{Files: files}
}

func runPair(plan planner, t task, base string, g graph, trials int, answer func(string, string) ([]string, error)) (result, error) {
	b := brief{Request: t.Request, Symbols: map[string][]string{}}
	for path, names := range g.Symbols {
		if candidate(path) {
			b.Symbols[path] = names
		}
	}
	r := result{task: t, Parent: base, Candidates: len(b.Symbols)}
	if r.Candidates < top {
		return r, errors.New("too few candidates")
	}
	enriched := b
	enriched.Links = g.Links
	for n := range trials {
		var trial pair
		if n%2 == 0 {
			trial.Baseline = predict(plan, b, n)
			trial.WithGraph = predict(plan, enriched, n)
		} else {
			trial.WithGraph = predict(plan, enriched, n)
			trial.Baseline = predict(plan, b, n)
		}
		r.Trials = append(r.Trials, trial)
	}
	// Open the answer key only after both variants have made all their decisions.
	paths, err := answer(base, t.Merge)
	if err != nil {
		return r, err
	}
	for _, p := range paths {
		if !candidate(p) {
			continue
		}
		if _, ok := b.Symbols[p]; ok {
			r.Existing = append(r.Existing, p)
		} else {
			r.Added = append(r.Added, p)
		}
	}
	if len(r.Existing) == 0 {
		return r, errors.New("no existing files to score")
	}
	a, c := 0, 0
	for i := range r.Trials {
		trial := &r.Trials[i]
		if trial.Baseline.Failure != "" || trial.WithGraph.Failure != "" {
			continue
		}
		for _, p := range []*pick{&trial.Baseline, &trial.WithGraph} {
			p.Hits = new(int)
			for _, f := range p.Files {
				if slices.Contains(r.Existing, f) {
					(*p.Hits)++
				}
			}
		}
		a += *trial.Baseline.Hits
		c += *trial.WithGraph.Hits
		r.Complete++
	}
	if r.Complete == 0 {
		r.Verdict = "unscored"
		return r, nil
	}
	average := func(hits int) score {
		h := float64(hits) / float64(r.Complete)
		return score{h / top, h / float64(len(r.Existing))}
	}
	// Each candidate is selected with probability top / N under uniform sampling.
	r.Means = &means{average(a), average(c), score{float64(len(r.Existing)) / float64(r.Candidates), float64(top) / float64(r.Candidates)}}
	switch {
	case c > a:
		r.Verdict = "better"
	case c < a:
		r.Verdict = "worse"
	default:
		r.Verdict = "tied"
	}
	return r, nil
}

func (r *report) summarize() {
	var m means
	for _, c := range r.Cases {
		r.Missing += r.Trials - c.Complete
		if c.Means == nil {
			continue
		}
		switch c.Verdict {
		case "better":
			r.Better++
		case "tied":
			r.Tied++
		case "worse":
			r.Worse++
		}
		r.Complete++
		m.Uniform.Precision += c.Means.Uniform.Precision
		m.Uniform.Recall += c.Means.Uniform.Recall
		m.Baseline.Precision += c.Means.Baseline.Precision
		m.Baseline.Recall += c.Means.Baseline.Recall
		m.WithGraph.Precision += c.Means.WithGraph.Precision
		m.WithGraph.Recall += c.Means.WithGraph.Recall
	}
	if r.Complete > 0 {
		for _, s := range []*score{&m.Baseline, &m.WithGraph, &m.Uniform} {
			s.Precision /= float64(r.Complete)
			s.Recall /= float64(r.Complete)
		}
		r.Macro = &m
	}
}

// Replay measures localization, never implementation quality or runtime safety.
func Replay(w io.Writer, model string) error {
	var tasks []task
	if err := json.Unmarshal(corpus, &tasks); err != nil {
		return err
	}
	r := report{Planner: "lexical-v1", Metric: "existing service file localization at 3", Trials: 1}
	plan := planner(locate)
	if model != "" {
		if !modelID.MatchString(model) {
			return errors.New("expected local model name")
		}
		r.Planner = "ollama/" + model
		r.Trials = 3
		plan = localPlanner(model)
	}
	for _, t := range tasks {
		base, err := parent(t.Merge)
		if err != nil {
			return fmt.Errorf("replay %s: %w", t.Merge, err)
		}
		g, err := snapshot(base)
		if err != nil {
			return err
		}
		row, err := runPair(plan, t, base, g, r.Trials, changed)
		if err != nil {
			return err
		}
		r.Cases = append(r.Cases, row)
	}
	r.summarize()
	if err := emit(w, r); err != nil {
		return err
	}
	if r.Missing > 0 {
		return errors.New("incomplete pairs excluded from the report")
	}
	return nil
}
