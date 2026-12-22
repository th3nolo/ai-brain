package engineering

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// This is the entire input boundary for a planner. No Git reference, diff,
// commit text, post-merge paths, workspace access or prior chat messages.
type brief struct {
	Request string              `json:"request"`
	Symbols map[string][]string `json:"candidates"`
	Links   []link              `json:"references,omitempty"`
}

const top = 3

type planner func(brief, int) ([]string, error)

var words = regexp.MustCompile(`[A-Z]+[a-z]*|[a-z]+`)

func terms(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range words.FindAllString(s, -1) {
		w = strings.TrimSuffix(strings.ToLower(w), "s")
		if len(w) >= 3 {
			out[w] = true
		}
	}
	return out
}

// Deterministic control, with the same scorer and tie break for both arms.
// Each distinct matching term counts once, even for high-degree files.
func locate(b brief, _ int) ([]string, error) {
	need := terms(b.Request)
	paths := slices.Sorted(maps.Keys(b.Symbols))
	scores := map[string]int{}
	for _, p := range paths {
		var evidence strings.Builder
		evidence.WriteString(p + " " + strings.Join(b.Symbols[p], " "))
		for _, l := range b.Links {
			if l.From == p || l.To == p {
				evidence.WriteString(" " + l.Subject)
			}
		}
		for term := range terms(evidence.String()) {
			if need[term] {
				scores[p]++
			}
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return cmp.Compare(scores[b], scores[a]) })
	return paths[:min(top, len(paths))], nil
}
