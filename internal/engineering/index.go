package engineering

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type graph struct {
	Behavior *behaviorIndex      `json:"behavior,omitempty"`
	Symbols  map[string][]string `json:"symbols"`
	Links    []link              `json:"links"`
}

type link struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Kind       string `json:"kind"`
	Subject    string `json:"subject"`
	Site       string `json:"site"`
	Definition string `json:"definition"`
}

type position struct {
	file string
	line int
}

func (p position) String() string { return fmt.Sprintf("%s:%d", p.file, p.line) }

var (
	sqlDef = regexp.MustCompile(`(?i)\bCREATE\s+(?:TABLE|VIEW)\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z_][a-z0-9_]*)`)
	sqlUse = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|UPDATE|INTO|REFERENCES|ALTER\s+TABLE)\s+([a-z_][a-z0-9_]*)`)
	route  = regexp.MustCompile(`^(GET|POST|PUT|DELETE|PATCH) /v1/[a-zA-Z0-9_/{}/-]+$`)
)

// Index in two passes so results never depend on Go map iteration or file order.
// Do not include raw code, comments, SQL, or embedded document bodies in the graph.
func index(files map[string]string) (graph, error) {
	g := graph{Symbols: map[string][]string{}}
	functions := map[string]position{}
	tables := map[string]position{}
	paths := slices.Sorted(maps.Keys(files))
	parsed := map[string]*ast.File{}
	fset := token.NewFileSet()
	line := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	for _, path := range paths {
		if !candidate(path) {
			continue
		}
		src := files[path]
		g.Symbols[path] = []string{}
		if strings.HasSuffix(path, ".sql") {
			for _, m := range sqlDef.FindAllStringSubmatchIndex(src, -1) {
				name := strings.ToLower(src[m[2]:m[3]])
				tables[name] = position{path, 1 + strings.Count(src[:m[2]], "\n")}
				g.Symbols[path] = append(g.Symbols[path], name)
			}
			continue
		}
		f, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		if err != nil || f.Name.Name != "main" {
			return graph{}, fmt.Errorf("cannot index %s as a service file", path)
		}
		parsed[path] = f
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok {
				name := fn.Name.Name
				g.Symbols[path] = append(g.Symbols[path], name)
				if fn.Recv == nil {
					functions[name] = position{path, line(fn.Name.Pos())}
				}
			}
		}
	}
	seen := map[link]bool{}
	for _, path := range paths {
		if !candidate(path) {
			continue
		}
		add := func(n int, target position, kind, name string) {
			if target.file == "" || target.file == path {
				return
			}
			l := link{path, target.file, kind, name, position{path, n}.String(), target.String()}
			if !seen[l] {
				seen[l] = true
				g.Links = append(g.Links, l)
			}
		}
		sql := func(src string, start int) {
			for _, m := range sqlUse.FindAllStringSubmatchIndex(src, -1) {
				name := strings.ToLower(src[m[2]:m[3]])
				add(start+strings.Count(src[:m[2]], "\n"), tables[name], "sql", name)
			}
		}
		f := parsed[path]
		if f == nil {
			sql(files[path], 1)
			continue
		}
		for _, group := range f.Comments {
			for _, c := range group.List {
				if rest, ok := strings.CutPrefix(c.Text, "//go:embed "); ok {
					for _, embed := range strings.Fields(rest) {
						if _, exists := files[embed]; exists && (guide.MatchString(embed) || strings.HasSuffix(embed, ".sql")) {
							if guide.MatchString(embed) {
								g.Symbols[embed] = []string{}
							}
							add(line(c.Pos()), position{embed, 1}, "embed", embed)
						}
					}
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				id, ok := x.Fun.(*ast.Ident)
				if !ok {
					return true
				}
				if id.Obj == nil {
					add(line(id.Pos()), functions[id.Name], "call", id.Name)
				}
				if id.Name == "handle" && len(x.Args) == 2 {
					lit, literal := x.Args[0].(*ast.BasicLit)
					handler, named := x.Args[1].(*ast.Ident)
					if literal && named && handler.Obj == nil {
						if v, err := strconv.Unquote(lit.Value); err == nil && route.MatchString(v) {
							add(line(handler.Pos()), functions[handler.Name], "route", v+" → "+handler.Name)
						}
					}
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					sql(x.Value, line(x.Pos()))
				}
			}
			return true
		})
	}
	return g, verifyLinks(g, files)
}

// Check physical line anchors against the same immutable blobs that were parsed.
// This catches misplaced line numbers independently of the layout validator.
func verifyLinks(g graph, files map[string]string) error {
	lines := map[string][]string{}
	matches := func(path, ref, subject string) bool {
		name, n, ok := strings.Cut(ref, ":")
		line, err := strconv.Atoi(n)
		if !ok || name != path || err != nil || line < 1 {
			return false
		}
		if lines[path] == nil {
			lines[path] = strings.Split(files[path], "\n")
		}
		return line <= len(lines[path]) && strings.Contains(strings.ToLower(lines[path][line-1]), strings.ToLower(subject))
	}
	for _, l := range g.Links {
		subject := l.Subject
		if l.Kind == "route" {
			_, subject, _ = strings.Cut(subject, " → ")
		}
		_, exists := files[l.To]
		if !exists || !matches(l.From, l.Site, subject) || (l.Kind != "embed" && !matches(l.To, l.Definition, subject)) {
			return fmt.Errorf("unverified reference at %s", l.Site)
		}
	}
	return nil
}
