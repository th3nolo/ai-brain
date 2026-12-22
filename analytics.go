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
	`^(?:how many|count|total) (files|projects|chats|resources|events|minutes)(?: (?:by|per) (kind|matter|day|owner email))?` +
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

func parseQuestion(question string) (plan, error) {
	if len(question) > 512 {
		return plan{}, invalid
	}
	m := questionSyntax.FindStringSubmatch(normalize(question))
	if m == nil {
		return plan{}, failure{422, "unsupported question, try total minutes by matter"}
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
	SQL       string     `json:"sql"`
	Version   int64      `json:"version"`
	AsOf      int64      `json:"as_of"`
	Redacted  bool       `json:"redacted"`
	Truncated bool       `json:"truncated"`
	Rows      []queryRow `json:"rows"`
}

// Validate every referenced field (including predicates) before constructing
// the query. No raw email ever enters the masked grouping or sort.
func authorizePlan(r *request, p plan, raw bool) (access, error) {
	d, err := lookupDataset(p.dataset)
	if err != nil {
		return access{}, err
	}
	a, err := datasetAccess(r, d)
	if err != nil {
		return access{}, err
	}
	if a.Expires == 0 || len(a.Approved) == 0 {
		return a, forbidden
	}
	if p.metric == "sum(minutes)" && !slices.Contains(a.Approved, "minutes") {
		return a, forbidden
	}
	if p.from != "" && !slices.Contains(a.Approved, "day") {
		return a, forbidden
	}
	if p.kind != "" && !slices.Contains(a.Approved, "kind") {
		return a, forbidden
	}
	if p.group != "" && (p.group == "minutes" || !slices.Contains(a.Approved, p.group)) {
		return a, forbidden
	}
	if raw && (!a.PII || p.group != "owner_email") {
		return a, forbidden
	}
	return a, nil
}

func runPlan(r *request, p plan, raw bool, origin string) (any, error) {
	a, err := authorizePlan(r, p, raw)
	if err != nil {
		return nil, err
	}
	result := queryResult{SQL: p.String(), Version: a.Version, Rows: []queryRow{}}
	d, _ := lookupDataset(p.dataset)
	measure := "count(*)"
	if p.metric == "sum(minutes)" {
		measure = "coalesce(sum(e.minutes),0)"
	}
	group := "''"
	if p.group != "" {
		c, ok := d.field(p.group)
		if !ok {
			return nil, forbidden
		}
		group = c.expr
		if c.Sensitive && !raw {
			group = "'[redacted]'"
			result.Redacted = true
		}
	}
	stmt := "SELECT " + group + "," + measure + " FROM readable a JOIN resources r ON r.id=a.resource"
	if p.dataset == "worklog" {
		stmt += " JOIN work_events e ON e.resource=r.id"
	}
	if raw {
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
	result.AsOf = time.Now().Unix()
	if a.Expires <= result.AsOf {
		return nil, forbidden
	}
	err = audit(r.tx, r.user, "analytics.query", p.dataset, map[string]any{
		"sql": result.SQL, "version": a.Version, "raw_pii": raw, "origin": origin,
	})
	return result, err
}

func queryAnalytics(r *request) (any, error) {
	var input struct {
		SQL, Question string
		IncludePII    bool `json:"include_pii"`
	}
	if r.decode(&input) != nil || (input.Question == "") == (input.SQL == "") {
		return nil, invalid
	}
	var p plan
	var err error
	origin := "sql"
	if input.Question != "" {
		p, err = parseQuestion(input.Question)
		origin = "question"
	} else {
		p, err = parseSQL(input.SQL)
	}
	if err != nil {
		return nil, err
	}
	return runPlan(r, p, input.IncludePII, origin)
}

func saveReport(r *request) (any, error) {
	var input struct{ SQL, Team string }
	if r.decode(&input) != nil || !identifier.MatchString(input.Team) {
		return nil, invalid
	}
	p, err := parseSQL(input.SQL)
	if err != nil {
		return nil, err
	}
	if _, err = authorizePlan(r, p, false); err != nil {
		return nil, err
	}
	var one int
	if err = r.tx.QueryRowContext(r.Context(), "SELECT 1 FROM teams WHERE person=? AND team=?", r.user, input.Team).Scan(&one); err != nil {
		return nil, err
	}
	var key [16]byte
	rand.Read(key[:])
	id := hex.EncodeToString(key[:])
	if _, err = r.tx.ExecContext(r.Context(), "INSERT INTO reports VALUES(?,?,?,?)", id, r.user, input.Team, p.String()); err != nil {
		return nil, err
	}
	err = audit(r.tx, r.user, "analytics.save", id, map[string]string{"team": input.Team, "sql": p.String()})
	return map[string]string{"id": id}, err
}

func viewReport(r *request) (any, error) {
	var statement string
	id := r.PathValue("report")
	err := r.tx.QueryRowContext(r.Context(), `SELECT statement FROM reports s WHERE s.id=? AND
 (s.owner=? OR EXISTS(SELECT 1 FROM teams t WHERE t.team=s.team AND t.person=?))`, id, r.user, r.user).Scan(&statement)
	if err != nil {
		return nil, err
	}
	p, err := parseSQL(statement)
	if err != nil {
		return nil, err
	}
	return runPlan(r, p, false, "report/"+id)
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
