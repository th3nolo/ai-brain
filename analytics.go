package main

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Parse a deliberately small SELECT dialect into a plan. Never pass input SQL
// through to SQLite. The query and the question paths share the same compiler.
const dayPattern = `([0-9]{4}-[0-9]{2}-[0-9]{2})`

var selectSyntax = regexp.MustCompile(
	`^select (?:([a-z_]+) *, *)?(count\(\*\)|sum\(minutes\)) from (inventory|worklog)` +
		`(?: where kind *= *'(file|chat|project)')?(?: (where|and) day between '` + dayPattern + `' and '` + dayPattern + `')?` +
		`(?: group by ([a-z_]+))?(?: order by 2 desc)?(?: limit ([1-9][0-9]?|100))?$`)
var questionSyntax = regexp.MustCompile(
	`^(?:how many|count|total) (files|projects|chats|resources|events|minutes)(?: (?:by|per) (kind|matter|day|month|quarter|year|owner email))?` +
		`(?: from ` + dayPattern + ` to ` + dayPattern + `)?\??$`)

type plan struct {
	dataset  string
	metric   string
	group    string
	kind     string
	limit    int
	from, to string
}

func normalize(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func (p plan) validateDates() (plan, error) {
	if p.from == "" && p.to == "" {
		return p, nil
	}
	_, a := time.Parse(time.DateOnly, p.from)
	_, b := time.Parse(time.DateOnly, p.to)
	if a != nil || b != nil || p.from > p.to || p.dataset != "worklog" {
		return plan{}, invalid
	}
	return p, nil
}

func parseSQL(s string) (plan, error) {
	if len(s) > 512 {
		return plan{}, invalid
	}
	text := normalize(s)
	m := selectSyntax.FindStringSubmatch(text)
	if m == nil || m[1] != m[8] || (m[1] == "" && strings.Contains(text, "order by")) {
		return plan{}, invalid
	}
	p := plan{dataset: m[3], metric: m[2], group: m[1], kind: m[4], limit: 100}
	if m[5] != "" && (m[5] == "and") != (p.kind != "") {
		return plan{}, invalid
	}
	p.from, p.to = m[6], m[7]
	if m[9] != "" {
		p.limit, _ = strconv.Atoi(m[9])
	}
	return p.validateDates()
}

var ambiguousQuestion = regexp.MustCompile(`\b(active|billable|billing|fees|revenue|utilization|productivity|hours|clients|growth|profit)\b|^(count|total|how many) work\??$`)
var unsupportedQuestion = failure{422, "unsupported question, try total minutes by matter"}
var clarify = failure{422, "clarify the measure and period: choose visible resources, work events or logged minutes, optionally with a UTC date range"}

func parseQuestion(question string) (plan, error) {
	if len(question) > 512 {
		return plan{}, invalid
	}
	if ambiguousQuestion.MatchString(normalize(question)) {
		return plan{}, clarify
	}
	m := questionSyntax.FindStringSubmatch(normalize(question))
	if m == nil {
		return plan{}, unsupportedQuestion
	}
	p := plan{dataset: "inventory", metric: "count(*)", group: strings.ReplaceAll(m[2], " ", "_"), limit: 100}
	switch m[1] {
	case "files", "chats", "projects":
		p.kind = strings.TrimSuffix(m[1], "s")
	case "events":
		p.dataset = "worklog"
	case "minutes":
		p.dataset = "worklog"
		p.metric = "sum(minutes)"
	}
	p.from, p.to = m[3], m[4]
	return p.validateDates()
}

// The canonical string contains only validated schema names, metrics and enums.
// It can be saved and replayed without storing a prompt, a credential or a row.
func (p plan) String() string {
	fields := strings.ToUpper(p.metric)
	if p.group != "" {
		fields = p.group + ", " + fields
	}
	s := "SELECT " + fields + " FROM " + p.dataset
	if p.kind != "" {
		s += " WHERE kind = '" + p.kind + "'"
	}
	if p.from != "" {
		join := " WHERE "
		if p.kind != "" {
			join = " AND "
		}
		s += join + "day BETWEEN '" + p.from + "' AND '" + p.to + "'"
	}
	if p.group != "" {
		s += " GROUP BY " + p.group + " ORDER BY 2 DESC"
	}
	return s + " LIMIT " + strconv.Itoa(p.limit)
}

type queryRow struct {
	Group string `json:"group,omitempty"`
	Value int64  `json:"value"`
}
type queryResult struct {
	QueryID    string     `json:"query_id"`
	Provenance provenance `json:"provenance"`
	SQL        string     `json:"sql"`
	Version    int64      `json:"version"`
	AsOf       int64      `json:"as_of"`
	Redacted   bool       `json:"redacted"`
	Truncated  bool       `json:"truncated"`
	Rows       []queryRow `json:"rows"`
}

type authorization struct {
	access
	dataset dataset
	metric  metricDefinition
}

// Resolve the catalog once per transaction, including fields used only
// in predicates. All query, report and question paths meet here.
func authorizePlan(r *request, p plan, raw bool) (authorization, error) {
	d, err := lookupDataset(p.dataset)
	if err != nil {
		return authorization{}, err
	}
	a, err := datasetAccess(r, d)
	if err != nil {
		return authorization{}, err
	}
	m, err := p.definition(a)
	if err != nil {
		return authorization{}, err
	}
	if !p.permitted(a, raw) {
		return authorization{}, forbidden
	}
	return authorization{a, d, m}, nil
}

func (p plan) permitted(a access, raw bool) bool {
	return (p.from == "" || slices.Contains(a.Approved, "day")) &&
		(p.kind == "" || slices.Contains(a.Approved, "kind")) &&
		(p.group == "" || p.group != "minutes" && slices.Contains(a.Approved, p.group)) &&
		(!raw || a.PII && p.group == "owner_email")
}

const maxInputRows = 50000

var tooManyFacts = failure{422, "too many input records, narrow the period or kind"}

type execution struct {
	preview       bool
	guidance      *guidanceTrace
	origin        string
	raw, strict   bool
	pinnedVersion int
}

func runPlan(r *request, p plan, opts execution) (any, error) {
	a, err := authorizePlan(r, p, opts.raw)
	if err != nil {
		return nil, err
	}
	d, m := a.dataset, a.metric
	if opts.pinnedVersion != 0 && opts.pinnedVersion != m.Version {
		return nil, failure{409, "metric definition changed, review and recreate the report"}
	}
	result := queryResult{SQL: p.String(), Version: a.Version, Rows: []queryRow{}}
	var key [16]byte
	rand.Read(key[:])
	result.QueryID = hex.EncodeToString(key[:])
	route := opts.origin
	if strings.HasPrefix(route, "report/") {
		route = "report"
	}
	domainID := ""
	for _, d := range domains {
		if d.Metric == m.ID {
			domainID = d.ID
			break
		}
	}
	result.Provenance = provenance{Domain: domainID, Route: route, Guidance: opts.guidance, Metric: m, Steward: a.Steward, Grain: d.Description, Lineage: d.Lineage, Source: "semantic"}
	group := "''"
	if p.group != "" {
		c, ok := d.field(p.group)
		if !ok {
			return nil, forbidden
		}
		group = c.expr
		if c.Sensitive && !opts.raw {
			group = "'[redacted]'"
			result.Redacted = true
		}
	}
	fact := "fact_inventory"
	if p.dataset == "worklog" {
		fact = "fact_worklog"
	}
	stmt := " FROM readable a JOIN " + fact + " e ON e.resource=a.resource JOIN dim_resource r ON r.resource=e.resource"
	if p.dataset == "worklog" {
		stmt += " JOIN dim_calendar d ON d.day=e.day"
	}
	if opts.raw {
		result.Provenance.Lineage = append(slices.Clone(d.Lineage), "people")
		stmt += " JOIN people p ON p.id=r.owner"
	}
	stmt += " WHERE a.person=?"
	args := []any{r.user}
	if p.kind != "" {
		stmt += " AND r.kind=?"
		args = append(args, p.kind)
	}
	if p.from != "" {
		stmt += " AND e.day BETWEEN ? AND ?"
		args = append(args, p.from, p.to)
	}
	// Bound authorized input cardinality before aggregation. Both paths use
	// the same filtered relation in the same snapshot. No row counts are exposed.
	var over bool
	if err = r.tx.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT 1"+stmt+" LIMIT 1 OFFSET ?)", append(args, maxInputRows)...).Scan(&over); err != nil {
		return nil, err
	}
	if over {
		return nil, tooManyFacts
	}
	if opts.preview {
		if err = p.quality(r, &result.Provenance, time.Now().Unix()); err != nil {
			return nil, err
		}
		if a.Expires <= time.Now().Unix() {
			return nil, forbidden
		}
		if opts.strict && !result.Provenance.verified() {
			return nil, unverified
		}
		out := map[string]any{"sql": result.SQL, "max_input_rows": maxInputRows, "version": a.Version, "provenance": result.Provenance, "redacted": result.Redacted}
		return out, audit(r.tx, r.user, "analytics.preview", p.dataset, map[string]any{"domain": domainID, "route": route, "metric": m.ID})
	}
	stmt = "SELECT " + group + "," + m.expr + stmt
	if p.group != "" {
		stmt += " GROUP BY 1 ORDER BY 2 DESC,1"
	}
	stmt += " LIMIT ?"
	rows, err := r.tx.QueryContext(r.Context(), stmt, append(args, p.limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item queryRow
		if err = rows.Scan(&item.Group, &item.Value); err != nil {
			return nil, err
		}
		if len(result.Rows) == p.limit {
			result.Truncated = true
			continue
		}
		result.Rows = append(result.Rows, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// A long query must not return data under an expired grant.
	if err = p.quality(r, &result.Provenance, time.Now().Unix()); err != nil {
		return nil, err
	}
	if opts.strict && !result.Provenance.verified() {
		return nil, unverified
	}
	result.AsOf = time.Now().Unix()
	if a.Expires <= result.AsOf {
		return nil, forbidden
	}
	if route == "proposal" || route == "embedding" {
		opts.guidance.Generation = result.QueryID
		if err := remember(r, domainID, result.SQL, opts.guidance); err != nil {
			return nil, err
		}
	}
	err = audit(r.tx, r.user, "analytics.query", p.dataset, map[string]any{
		"route": route, "domain": domainID, "guidance": opts.guidance,
		"query_id": result.QueryID, "metric": m.ID, "metric_version": m.Version, "quality": result.Provenance.Quality, "require_verified": opts.strict,
		"sql": result.SQL, "version": a.Version, "raw_pii": opts.raw, "origin": opts.origin,
	})
	return result, err
}

func queryAnalytics(r *request) (any, error) { return analyze(r, false) }
func previewPlan(r *request) (any, error)    { return analyze(r, true) }

func analyze(r *request, preview bool) (any, error) {
	var input queryInput
	if r.decode(&input) != nil {
		return nil, invalid
	}
	p, origin, err := input.resolve()
	opts := execution{origin: origin, raw: input.IncludePII, strict: input.RequireVerified, preview: preview}
	if err == unsupportedQuestion {
		p, opts.guidance, err = resolveGuidance(r, input)
		if err == nil {
			opts.origin = opts.guidance.Method
		}
	} else if input.Match != "" || input.Proposal != "" || input.Revision != "" || input.ReviewVersion != 0 {
		return nil, invalid
	}
	if err != nil {
		return nil, err
	}
	return runPlan(r, p, opts)
}

func saveReport(r *request) (any, error) {
	var input struct {
		SQL, Team       string
		RequireVerified bool `json:"require_verified"`
	}
	if r.decode(&input) != nil || !identifier.MatchString(input.Team) {
		return nil, invalid
	}
	p, err := parseSQL(input.SQL)
	if err != nil {
		return nil, err
	}
	if input.RequireVerified && p.dataset == "worklog" && p.to == "" {
		return nil, invalid
	}
	a, err := authorizePlan(r, p, false)
	if err != nil {
		return nil, err
	}
	var one int
	if err = r.tx.QueryRowContext(r.Context(), "SELECT 1 FROM teams WHERE person=? AND team=?", r.user, input.Team).Scan(&one); err != nil {
		return nil, err
	}
	var key [16]byte
	rand.Read(key[:])
	id := hex.EncodeToString(key[:])
	if _, err = r.tx.ExecContext(r.Context(), "INSERT INTO reports(id,owner,team,statement,metric_version,require_verified) VALUES(?,?,?,?,?,?)", id, r.user, input.Team, p.String(), a.metric.Version, input.RequireVerified); err != nil {
		return nil, err
	}
	err = audit(r.tx, r.user, "analytics.save", id, map[string]any{"team": input.Team, "sql": p.String(), "require_verified": input.RequireVerified})
	return map[string]string{"id": id}, err
}

func viewReport(r *request) (any, error) {
	var statement string
	var strict bool
	var pinned int
	id := r.PathValue("report")
	err := r.tx.QueryRowContext(r.Context(), `SELECT statement,require_verified,metric_version FROM reports s WHERE s.id=? AND
 (s.owner=? OR EXISTS(SELECT 1 FROM teams t WHERE t.team=s.team AND t.person=?))`, id, r.user, r.user).Scan(&statement, &strict, &pinned)
	if err != nil {
		return nil, err
	}
	p, err := parseSQL(statement)
	if err != nil {
		return nil, err
	}
	return runPlan(r, p, execution{origin: "report/" + id, strict: strict, pinnedVersion: pinned})
}

func deleteReport(r *request) (any, error) {
	id := r.PathValue("report")
	var deleted string
	err := r.tx.QueryRowContext(r.Context(), "DELETE FROM reports WHERE id=? AND owner=? RETURNING id", id, r.user).Scan(&deleted)
	if err != nil {
		return nil, err
	}
	return r.event("analytics.delete", id, nil)
}
