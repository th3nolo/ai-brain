package engineering

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// Map writes a focused infra-lens v2.3 spec. The external layout step routes
// edges between source columns. The service and the replay evaluator have no Node dependency.
func Map(w io.Writer, sha string) error {
	return ExportMap(w, sha, false)
}

// ExportMap optionally includes committed test contracts and control flow in
// the developer extension. Both modes use the same read-only service graph.
func ExportMap(w io.Writer, sha string, evidence bool) error {
	if sha == "" {
		head, err := git("rev-parse", "--verify", "HEAD")
		if err != nil {
			return err
		}
		sha = strings.TrimSpace(head)
	}
	g, err := snapshotWithEvidence(sha, evidence)
	if err != nil {
		return err
	}
	spec, err := g.spec(sha)
	if err != nil {
		return err
	}
	return emit(w, spec)
}

func emit(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

type object = map[string]any

func (g graph) spec(sha string) (object, error) {
	var nodes, edges, zones []object
	columns := []string{"Entry points", "Service", "Data access", "Schema", "Guidance"}
	rows := make([]int, len(columns))
	ids := map[string]string{}
	used := map[string]bool{}
	for _, path := range slices.Sorted(maps.Keys(g.Symbols)) {
		id := strings.NewReplacer("/", "-", "_", "-", ".", "-").Replace(strings.TrimSuffix(path, ".go"))
		if used[id] {
			return nil, errors.New("ambiguous source node ID")
		}
		used[id] = true
		ids[path] = id
		kind, detail, zone := "Go", fmt.Sprintf("%d functions", len(g.Symbols[path])), "Service"
		switch {
		case guide.MatchString(path):
			kind, detail, zone = "Guidance", "Embedded document", "Guidance"
		case strings.HasSuffix(path, ".sql"):
			kind, detail, zone = "SQLite", fmt.Sprintf("%d tables and views", len(g.Symbols[path])), "Schema"
		case path == "main.go" || path == "http.go" || path == "ask.go":
			zone = "Entry points"
		case path == "catalog.go" || path == "metrics.go" || path == "store.go":
			zone = "Data access"
		}
		var refs []string
		var notes []string
		for _, l := range g.Links {
			if l.From == path {
				refs = append(refs, l.Site)
				notes = append(notes, l.Site+"  "+l.Kind+"  "+l.Subject+" → "+l.Definition)
			}
		}
		if len(refs) == 0 {
			refs = []string{path + ":1"}
		}
		if len(notes) == 0 {
			notes = append([]string{detail}, g.Symbols[path]...)
		}
		col := slices.Index(columns, zone)
		nodes = append(nodes, object{
			"x": 50 + col*405, "y": 90 + rows[col]*195, "w": 220, "h": 88,
			"id": id, "label": path, "sub": detail, "badge": kind, "zone": zone, "status": "ok",
			"repo": "th3nolo/ethical-walls-poc", "role": path, "tech": kind,
			"notes": strings.Join(notes, "\n"), "files": slices.Compact(refs),
		})
		rows[col]++
	}
	for i, label := range columns {
		if rows[i] > 0 {
			zones = append(zones, object{"x": 30 + i*405, "y": 35, "w": 260, "h": slices.Max(rows) * 195, "label": label})
		}
	}
	type pair struct{ from, to string }
	byPair := map[pair][]link{}
	var order []pair
	for _, l := range g.Links {
		k := pair{l.From, l.To}
		if len(byPair[k]) == 0 {
			order = append(order, k)
		}
		byPair[k] = append(byPair[k], l)
	}
	for _, k := range order {
		links := byPair[k]
		var kinds, defs []string
		for _, l := range links {
			if !slices.Contains(kinds, l.Kind) {
				kinds = append(kinds, l.Kind)
			}
			if !slices.Contains(defs, l.Definition) {
				defs = append(defs, l.Definition)
			}
		}
		edges = append(edges, object{
			"from": ids[k.from], "to": ids[k.to], "label": fmt.Sprintf("%s ×%d", strings.Join(kinds, "/"), len(links)),
			"file": links[0].Site, "definitions": defs, "flows": append([]string{"all"}, kinds...),
		})
	}
	return object{
		"schemaVersion": "2.3.0", "specVersion": "2.3", "locale": "en", "readOnly": true,
		"project":     object{"id": "wallcheck", "name": "Wallcheck", "org": "th3nolo", "subtitle": "Service source at " + sha[:12], "repos": []object{{"name": "th3nolo/ethical-walls-poc", "head": sha, "stack": "Go / SQLite"}}},
		"reviewScope": object{"role": "service", "sections": object{"topology": object{"status": "assessed", "evidence": "Static service references at " + sha}}},
		"defaultEnv":  "source", "defaultNode": "http",
		"flowLabels":   object{"all": "All", "route": "HTTP routes", "call": "Go calls", "embed": "Embedded files", "sql": "SQL references"},
		"environments": object{"source": object{"name": "Service source", "shortName": "Source", "bannerTone": "warning", "bannerText": "Static references only. Confirm runtime behavior with tests.", "zones": zones, "nodes": nodes, "edges": edges}},
		"wallcheck":    g,
	}, nil
}
