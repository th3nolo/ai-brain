package engineering

import (
	"crypto/sha256"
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

// The evidence schema is shared with the offline infra-lens retriever. It never
// contains source excerpts, arguments, quoted values or arbitrary test output.
type behaviorIndex struct {
	Contracts map[string]*goContract `json:"contracts,omitempty"`
	Digests   map[string]string      `json:"digests,omitempty"`
	Version   int                    `json:"version"`
	Revision  string                 `json:"revision"`
	Symbols   map[string]int         `json:"symbols"`
	Facts     []behaviorFact         `json:"facts"`
}
type goRule struct {
	Kind        string `json:"kind"`
	Line        int    `json:"line"`
	End         int    `json:"end"`
	Expectation string `json:"expectation"`
}
type goContract struct {
	Path  string   `json:"path"`
	SHA   string   `json:"sha256"`
	Name  string   `json:"name"`
	Line  int      `json:"line"`
	End   int      `json:"end"`
	Rules []goRule `json:"rules"`
}

var goTestName = regexp.MustCompile(`^Test[A-Z0-9_][A-Za-z0-9_]*$`)

// Bind a redacted expectation to its entire named test. Helper methods,
// benchmarks and arbitrary functions are never registered as commands.
func contractTest(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || fn.Type.Results != nil || fn.Type.TypeParams != nil ||
		!goTestName.MatchString(fn.Name.Name) || len(fn.Type.Params.List) != 1 {
		return false
	}
	param := fn.Type.Params.List[0]
	star, ok := param.Type.(*ast.StarExpr)
	if !ok || len(param.Names) > 1 {
		return false
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "T" {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	return ok && pkg.Name == "testing"
}

type behaviorFact struct {
	Contract string   `json:"contract,omitempty"`
	Rule     *int     `json:"rule,omitempty"`
	ID       int      `json:"id"`
	File     string   `json:"file"`
	Line     int      `json:"line"`
	End      int      `json:"end"`
	Kind     string   `json:"kind"`
	Owner    string   `json:"owner"`
	Text     string   `json:"text"`
	Links    []string `json:"links"`
}

// shape renders a restricted expression vocabulary. Unknown values are
// placeholders, never Go source or formatted ASTs.
func shape(x ast.Expr, depth int) string {
	if depth > 5 {
		return "…"
	}
	next := func(e ast.Expr) string { return shape(e, depth+1) }
	switch e := x.(type) {
	case *ast.Ident:
		if len(e.Name) <= 64 {
			return e.Name
		}
	case *ast.BinaryExpr:
		return "(" + next(e.X) + " " + e.Op.String() + " " + next(e.Y) + ")"
	case *ast.UnaryExpr:
		return e.Op.String() + next(e.X)
	case *ast.SelectorExpr:
		return next(e.X) + "." + next(e.Sel)
	case *ast.ParenExpr:
		return next(e.X)
	case *ast.CallExpr:
		return next(e.Fun) + "(…)"
	case *ast.IndexExpr:
		return next(e.X) + "[…]"
	case *ast.BasicLit:
		if e.Kind == token.INT && (e.Value == "0" || e.Value == "1") {
			return e.Value
		}
	}
	return "…"
}

// Match only a literal HTTP request with one unambiguous registered handler.
// Neither query values nor dynamic path fragments enter the graph.
func routeEvidence(method, target string, routes []link) string {
	path, _, _ := strings.Cut(target, "?")
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "%#") {
		return ""
	}
	parts := strings.Split("/v1"+path, "/")
	match := ""
	for _, l := range routes {
		if l.Kind != "route" {
			continue
		}
		key, name, ok := strings.Cut(l.Subject, " → ")
		if !ok || !strings.HasPrefix(key, method+" ") {
			continue
		}
		pattern := strings.Split(strings.TrimPrefix(key, method+" "), "/")
		if len(pattern) != len(parts) {
			continue
		}
		same := true
		for i, seg := range pattern {
			wildcard := strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && parts[i] != ""
			if !wildcard && seg != parts[i] {
				same = false
				break
			}
		}
		if !same {
			continue
		}
		ref := l.To + "#" + name
		if match != "" && match != ref {
			return ""
		}
		match = ref
	}
	return match
}

func callExpectation(c *ast.CallExpr, routes []link) (string, string) {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "call" || len(c.Args) != 5 {
		return "", ""
	}
	arg := func(i int) string {
		if v, ok := c.Args[i].(*ast.BasicLit); ok {
			return v.Value
		}
		return ""
	}
	method, _ := strconv.Unquote(arg(1))
	switch method {
	case "GET", "POST", "DELETE", "PUT", "PATCH":
	default:
		return "", ""
	}
	status, err := strconv.Atoi(arg(4))
	if err != nil || status < 100 || status > 599 {
		return "", ""
	}
	// Only use known public route families. Strip query strings and instance IDs.
	area := "request"
	target, err := strconv.Unquote(arg(2))
	if err == nil {
		first, _, _ := strings.Cut(strings.TrimPrefix(target, "/"), "/")
		first, _, _ = strings.Cut(first, "?")
		switch first {
		case "matters", "resources", "analytics", "accounts", "teams", "admin", "healthz":
			area = first
		}
	}
	return fmt.Sprintf("%s %s expects HTTP %d", method, area, status), routeEvidence(method, target, routes)
}
func behavioralIndex(sha string, files map[string]string, routes ...link) (*behaviorIndex, error) {
	result := &behaviorIndex{Contracts: map[string]*goContract{}, Digests: map[string]string{}, Version: 1, Revision: sha, Symbols: map[string]int{}, Facts: []behaviorFact{}}
	fset := token.NewFileSet()
	line := func(p token.Pos) int { return fset.PositionFor(p, false).Line }
	source := map[string]*ast.File{}
	defs := map[string]string{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		if !production.MatchString(path) || !strings.HasSuffix(path, ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, files[path], 0)
		if err != nil || f.Name.Name != "main" {
			return nil, fmt.Errorf("cannot parse behavior for %s", path)
		}
		source[path] = f
		if !candidate(path) {
			continue
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name != "init" {
				key := path + "#" + fn.Name.Name
				defs[fn.Name.Name] = key
				result.Symbols[key] = line(fn.Name.Pos())
			}
		}
	}
	total := 0
	for _, file := range slices.Sorted(maps.Keys(source)) {
		test := strings.HasSuffix(file, "_test.go")
		if test {
			result.Digests[file] = fmt.Sprintf("%x", sha256.Sum256([]byte(files[file])))
		}
		for _, d := range source[file].Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil || len(fn.Name.Name) > 128 || test && !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			refs := map[string]bool{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if id, ok := c.Fun.(*ast.Ident); ok && defs[id.Name] != "" && (id.Obj == nil || id.Obj.Kind == ast.Fun) {
						refs[defs[id.Name]] = true
					}
				}
				return true
			})
			links := slices.Sorted(maps.Keys(refs))
			if len(links) > 10 {
				links = links[:10]
			}
			if links == nil {
				links = []string{}
			}
			var key string
			if test && contractTest(fn) {
				hash := sha256.Sum256([]byte(file + "\x00" + result.Digests[file] + "\x00" + fn.Name.Name))
				key = fmt.Sprintf("C%x", hash[:6])
				if result.Contracts[key] != nil {
					return nil, fmt.Errorf("duplicate contract ID")
				}
			}
			add := func(n ast.Node, kind, text string, related []string) {
				if text == "" || len(text) > 384 || total > 1<<20 {
					return
				}
				total += len(file) + len(text) + len(fn.Name.Name) + len(related)*128 + 96
				fact := behaviorFact{ID: len(result.Facts), File: file, Line: line(n.Pos()), End: line(n.End()), Kind: kind, Owner: fn.Name.Name, Text: text, Links: related}
				if key != "" && kind == "assertion" && (strings.Contains(text, "expects HTTP ") || strings.HasPrefix(text, "fails when ")) {
					contract := result.Contracts[key]
					if contract == nil {
						contract = &goContract{Path: file, SHA: result.Digests[file], Name: fn.Name.Name, Line: line(fn.Pos()), End: line(fn.End())}
						result.Contracts[key] = contract
					}
					fact.Kind = "invariant"
					if strings.Contains(text, "HTTP 4") || strings.Contains(text, "HTTP 5") {
						fact.Kind = "counterexample"
					}
					pos := len(contract.Rules)
					fact.Contract, fact.Rule = key, &pos
					contract.Rules = append(contract.Rules, goRule{Kind: fact.Kind, Line: fact.Line, End: fact.End, Expectation: text})
				}
				result.Facts = append(result.Facts, fact)
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if total > 1<<20 {
					return false
				}
				switch v := n.(type) {
				case *ast.CallExpr:
					if test {
						text, ref := callExpectation(v, routes)
						hit := []string{}
						if result.Symbols[ref] > 0 {
							hit = append(hit, ref)
						}
						add(v, "assertion", text, hit)
					}
				case *ast.AssignStmt:
					if test && len(v.Lhs) == 1 && len(v.Rhs) == 1 {
						if id, ok := v.Lhs[0].(*ast.Ident); ok && (id.Name == "want" || id.Name == "expected") {
							if value := shape(v.Rhs[0], 0); value != "…" {
								add(v, "assertion", id.Name+" = "+value, links)
							}
						}
					}
				case *ast.IfStmt:
					if len(v.Body.List) == 0 {
						return true
					}
					cond := shape(v.Cond, 0)
					if cond == "…" || cond == "(err != nil)" {
						return true
					}
					if test {
						expr, ok := v.Body.List[0].(*ast.ExprStmt)
						if !ok {
							return true
						}
						c, ok := expr.X.(*ast.CallExpr)
						if !ok {
							return true
						}
						s, ok := c.Fun.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						switch s.Sel.Name {
						case "Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow":
							add(v, "assertion", "fails when "+cond, links)
						}
					} else if ret, ok := v.Body.List[0].(*ast.ReturnStmt); ok {
						parts := []string{}
						for _, arg := range ret.Results {
							parts = append(parts, shape(arg, 0))
						}
						add(v, "guard", "if "+cond+" → return "+strings.Join(parts, ", "), links)
					}
				}
				return true
			})
			if total > 1<<20 || len(result.Facts) > 4096 {
				return nil, fmt.Errorf("behavior index exceeds limit")
			}
		}
	}
	return result, nil
}
