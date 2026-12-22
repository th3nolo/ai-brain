package main

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
)

// The catalog is also the compiler's allowlist. SQL fragments are constants.
// An added field remains unavailable until it is explicitly reviewed.
type column struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Sensitive   bool   `json:"sensitive"`
	expr        string
}

type dataset struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Lineage     []string           `json:"lineage"`
	Columns     []column           `json:"columns"`
	Metrics     []metricDefinition `json:"metrics"`
}

var resourceFields = []column{
	{"matter", "Primary matter code. Inherited walls are checked separately.", false, "r.matter"},
	{"kind", "Resource type: file, chat or project.", false, "r.kind"},
	{"owner_email", "Resource owner's email address.", true, "p.email"},
}

var datasets = []dataset{
	{Name: "inventory", Description: "One row per currently readable resource.", Lineage: []string{"fact_inventory", "dim_resource", "readable"}, Columns: resourceFields},
	{Name: "worklog", Description: "One event per (resource, event ID) on a currently readable resource.", Lineage: []string{"fact_worklog", "dim_resource", "dim_calendar", "readable"},
		Columns: append(slices.Clone(resourceFields),
			column{"day", "UTC work date, YYYY-MM-DD.", false, "d.day"},
			column{"month", "Calendar month, YYYY-MM.", false, "d.month"},
			column{"quarter", "Calendar quarter, YYYY-Q1 through YYYY-Q4.", false, "d.quarter"},
			column{"year", "Four-digit calendar year.", false, "d.year"},
			column{"minutes", "Whole minutes per event, 1 through 1440.", false, "e.minutes"})},
}

func lookupDataset(name string) (dataset, error) {
	for _, d := range datasets {
		if d.Name == name {
			return d, nil
		}
	}
	return dataset{}, missing
}

func (d dataset) field(name string) (column, bool) {
	for _, c := range d.Columns {
		if c.Name == name {
			return c, true
		}
	}
	return column{}, false
}

type access struct {
	Steward  string   `json:"steward,omitempty"`
	Version  int64    `json:"version"`
	Approved []string `json:"approved"`
	Expires  int64    `json:"expires_at"`
	PII      bool     `json:"pii_allowed"`
}

func datasetAccess(r *request, d dataset) (access, error) {
	a := access{Approved: []string{}}
	ctx := r.Context()
	err := r.tx.QueryRowContext(ctx, `SELECT coalesce(v.steward,''),v.version,coalesce(g.expires,0),coalesce(g.pii,0)
 FROM dataset_reviews v LEFT JOIN dataset_grants g
 ON v.dataset=g.dataset AND g.person=? AND g.expires>unixepoch()
 WHERE v.dataset=?`, r.user, d.Name).Scan(&a.Steward, &a.Version, &a.Expires, &a.PII)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	rows, err := r.tx.QueryContext(ctx, "SELECT field FROM approved_columns WHERE dataset=? ORDER BY field", d.Name)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return a, err
		}
		if _, ok := d.field(name); ok {
			a.Approved = append(a.Approved, name)
		}
	}
	return a, rows.Err()
}

func catalog(r *request) (any, error) {
	type entry struct {
		dataset
		access
	}
	entries := []entry{}
	q := strings.ToLower(r.URL.Query().Get("q"))
	for _, d := range datasets {
		a, err := datasetAccess(r, d)
		if err != nil {
			return nil, err
		}
		// Filter before searching so a search hit cannot reveal a pending field.
		if !r.admin {
			if a.Expires == 0 {
				a.Steward = ""
			}
			d.Columns = slices.DeleteFunc(slices.Clone(d.Columns), func(c column) bool { return !slices.Contains(a.Approved, c.Name) })
		}
		d.Metrics = visibleMetrics(d.Name, a)
		match := strings.Contains(strings.ToLower(d.Name+" "+d.Description), q)
		for _, c := range d.Columns {
			match = match || strings.Contains(strings.ToLower(c.Name+" "+c.Description), q)
		}
		for _, m := range d.Metrics {
			match = match || strings.Contains(strings.ToLower(m.ID+" "+m.Definition), q)
		}
		if match {
			entries = append(entries, entry{d, a})
		}
	}
	return entries, nil
}

func reviewDataset(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	d, err := lookupDataset(r.PathValue("dataset"))
	if err != nil {
		return nil, err
	}
	var change struct {
		Expected *int64 `json:"expected_version"`
		Columns  []string
	}
	if r.decode(&change) != nil || change.Expected == nil || change.Columns == nil || len(change.Columns) > len(d.Columns) {
		return nil, invalid
	}
	for i, name := range change.Columns {
		if _, ok := d.field(name); !ok || slices.Contains(change.Columns[:i], name) {
			return nil, invalid
		}
	}
	old, err := datasetAccess(r, d)
	if err != nil {
		return nil, err
	}
	if old.Version != *change.Expected {
		return nil, failure{409, "dataset version conflict"}
	}
	ctx := r.Context()
	if _, err = r.tx.ExecContext(ctx, `INSERT INTO dataset_reviews(dataset,version,steward) VALUES(?,1,?)
 ON CONFLICT(dataset) DO UPDATE SET version=version+1,steward=excluded.steward`, d.Name, r.user); err != nil {
		return nil, err
	}
	// A reviewer cannot silently broaden any outstanding grant.
	if _, err = r.tx.ExecContext(ctx, "DELETE FROM dataset_grants WHERE dataset=?", d.Name); err != nil {
		return nil, err
	}
	if _, err = r.tx.ExecContext(ctx, "DELETE FROM approved_columns WHERE dataset=?", d.Name); err != nil {
		return nil, err
	}
	for _, name := range change.Columns {
		if _, err = r.tx.ExecContext(ctx, "INSERT INTO approved_columns VALUES(?,?)", d.Name, name); err != nil {
			return nil, err
		}
	}
	result := map[string]any{"version": old.Version + 1, "approved": change.Columns, "steward": r.user}
	if err = audit(r.tx, r.user, "analytics.review", d.Name, result); err != nil {
		return nil, err
	}
	return result, nil
}

func datasetGrant(r *request) (any, error) {
	if !r.admin {
		return nil, forbidden
	}
	d, err := lookupDataset(r.PathValue("dataset"))
	if err != nil {
		return nil, err
	}
	person := r.PathValue("person")
	if !identifier.MatchString(person) {
		return nil, invalid
	}
	ctx := r.Context()
	if r.Method == "DELETE" {
		if len(r.body) != 0 {
			return nil, invalid
		}
		if _, err = r.tx.ExecContext(ctx, "DELETE FROM dataset_grants WHERE dataset=? AND person=?", d.Name, person); err != nil {
			return nil, err
		}
		return r.event("analytics.revoke", d.Name, person)
	}
	var input struct {
		TTL     int   `json:"ttl_seconds"`
		Version int64 `json:"version"`
		PII     bool
	}
	if r.decode(&input) != nil || input.TTL < 1 || input.TTL > 86400 {
		return nil, invalid
	}
	a, err := datasetAccess(r, d)
	if err != nil {
		return nil, err
	}
	if len(a.Approved) == 0 || a.Version != input.Version {
		return nil, failure{409, "review this dataset version first"}
	}
	if input.PII && !slices.Contains(a.Approved, "owner_email") {
		return nil, invalid
	}
	var expiry int64
	err = r.tx.QueryRowContext(ctx, `INSERT INTO dataset_grants(dataset,person,expires,pii)
 SELECT ?,id,unixepoch()+?,? FROM people WHERE id=? AND digest IS NOT NULL
 ON CONFLICT(dataset,person) DO UPDATE SET expires=excluded.expires,pii=excluded.pii
 RETURNING expires`, d.Name, input.TTL, input.PII, person).Scan(&expiry)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"person": person, "expires_at": expiry, "pii": input.PII, "version": input.Version}
	if err = audit(r.tx, r.user, "analytics.grant", d.Name, result); err != nil {
		return nil, err
	}
	return result, nil
}

func ingestWork(r *request) (any, error) {
	if _, err := owned(r); err != nil {
		return nil, err
	}
	id, key := r.PathValue("id"), r.PathValue("event")
	var event struct {
		Day     string
		Minutes int
	}
	if r.decode(&event) != nil || !identifier.MatchString(key) || event.Minutes < 1 || event.Minutes > 1440 {
		return nil, invalid
	}
	if _, err := time.Parse(time.DateOnly, event.Day); err != nil {
		return nil, invalid
	}
	result, err := r.tx.ExecContext(r.Context(), `INSERT INTO work_events VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, id, key, event.Day, event.Minutes)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		var same bool
		err = r.tx.QueryRowContext(r.Context(), "SELECT day=? AND minutes=? FROM work_events WHERE resource=? AND event=?", event.Day, event.Minutes, id, key).Scan(&same)
		if err != nil {
			return nil, err
		}
		if !same {
			return nil, failure{409, "event key already has different data"}
		}
		return map[string]bool{"ok": true}, nil
	}
	return r.event("analytics.ingest", id, key)
}
