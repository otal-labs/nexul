package storage

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
)

//go:embed invariants.sql
var invariantsSQL string

// Invariant is one rule of a healthy database: a statement returning the key of every row that breaks it.
type Invariant struct {
	Name  string
	Why   string
	Query string
	// Instance marks a rule about a whole instance built through its use-cases, skipped on a test's partial world.
	Instance bool
}

// Violation is an invariant with the rows that break it; Keys holds the first few.
type Violation struct {
	Invariant
	Count int
	Keys  []string
}

func (v Violation) String() string {
	return fmt.Sprintf("%s: %d rows, first %v (%s)", v.Name, v.Count, v.Keys, v.Why)
}

const violationKeys = 5

// Invariants lists the rules of invariants.sql, then the two read off the schema itself.
var Invariants = sync.OnceValue(func() []Invariant {
	var out []Invariant
	for _, block := range strings.Split(invariantsSQL, "\n-- name: ")[1:] {
		head, query, _ := strings.Cut(block, "\n-- why: ")
		name, scope, _ := strings.Cut(head, "\n")
		why, query, _ := strings.Cut(query, "\n")
		out = append(out, Invariant{Name: strings.TrimSpace(name), Why: why, Query: strings.TrimSuffix(strings.TrimSpace(query), ";"), Instance: strings.TrimSpace(scope) == "-- scope: instance"})
	}
	return out
})

// CheckInvariants returns the invariants db breaks, reading only; partial skips the rules about a whole instance.
func CheckInvariants(ctx context.Context, db *sql.DB, partial bool) ([]Violation, error) {
	schema, err := schemaInvariants(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []Violation
	// Concat, not append: Invariants() is one shared slice, and parallel checks appending into its spare room race.
	for _, inv := range slices.Concat(Invariants(), schema) {
		if partial && inv.Instance {
			continue
		}
		v, err := checkInvariant(ctx, db, inv)
		if err != nil {
			return nil, fmt.Errorf("invariant %s: %w", inv.Name, err)
		}
		if v.Count > 0 {
			out = append(out, v)
		}
	}
	return out, nil
}

func checkInvariant(ctx context.Context, db *sql.DB, inv Invariant) (Violation, error) {
	v := Violation{Invariant: inv}
	rows, err := db.QueryContext(ctx, inv.Query)
	if err != nil {
		return v, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read; closing read-only rows loses nothing
	cols, err := rows.Columns()
	if err != nil {
		return v, err
	}
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = new(any)
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return v, err
		}
		v.Count++
		if len(v.Keys) < violationKeys {
			v.Keys = append(v.Keys, fmt.Sprint(*dest[0].(*any)))
		}
	}
	return v, rows.Err()
}

// lastSecond is the end of year 9999; msColumns hold milliseconds, as their repositories write them.
const lastSecond = int64(253402300799)

var msColumns = map[string]bool{
	"github_issue_pushes.due_at": true, "github_issue_pushes.tried_at": true,
	"github_comment_pushes.due_at": true, "github_comment_pushes.tried_at": true,
	"github_issue_merges.due_at": true, "github_issue_merges.comment_tried_at": true, "github_issue_merges.close_tried_at": true,
	"automation_steps.started_at": true, "automation_steps.finished_at": true,
}

func unit(label string) int64 {
	if msColumns[label] {
		return 1000
	}
	return 1
}

// schemaInvariants derives the time and JSON rules from the schema, so a new column is covered the day it is added.
func schemaInvariants(ctx context.Context, db *sql.DB) ([]Invariant, error) {
	var schema string
	if err := db.QueryRowContext(ctx, `SELECT group_concat(sql, ';') FROM sqlite_schema WHERE type = 'table'`).Scan(&schema); err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	if cached, ok := schemaRules.Load(schema); ok {
		return cached.([]Invariant), nil
	}
	rules, err := deriveSchemaInvariants(ctx, db)
	if err != nil {
		return nil, err
	}
	schemaRules.Store(schema, rules)
	return rules, nil
}

// schemaRules caches the derived rules per schema text: every test database of a run shares one.
var schemaRules sync.Map

func deriveSchemaInvariants(ctx context.Context, db *sql.DB) ([]Invariant, error) {
	rows, err := db.QueryContext(ctx, `SELECT m.name, c.name, c.type, COALESCE(c.dflt_value, '')
		FROM sqlite_schema m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE '%fts%' ORDER BY m.name, c.cid`)
	if err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read; closing read-only rows loses nothing
	var times, jsons []string
	for rows.Next() {
		var table, col, typ, dflt string
		if err := rows.Scan(&table, &col, &typ, &dflt); err != nil {
			return nil, err
		}
		ref, label := fmt.Sprintf("%q.%q", table, col), table+"."+col
		switch {
		case strings.EqualFold(typ, "INTEGER") && strings.HasSuffix(col, "_at"):
			times = append(times, fmt.Sprintf("SELECT '%s' FROM %q WHERE %s < 0 OR %s > %d", label, table, ref, ref, lastSecond*unit(label)))
		case strings.EqualFold(typ, "TEXT") && (dflt == "'[]'" || dflt == "'{}'"):
			jsons = append(jsons, fmt.Sprintf("SELECT '%s' FROM %q WHERE %s IS NOT NULL AND NOT json_valid(%s) AND %s NOT LIKE '%s%%'", label, table, ref, ref, ref, sealedPrefix))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return []Invariant{
		{Name: "times_in_range", Why: "A time column holds a moment between 1970 and 9999, or 0 for unset; a year before 1970 is Go's zero time written by mistake.", Query: strings.Join(times, "\nUNION ALL ")},
		{Name: "json_columns_valid", Why: "A column that defaults to a JSON list or object is parsed on every read (once unsealed); text that is not JSON fails that read.", Query: strings.Join(jsons, "\nUNION ALL ")},
	}, nil
}
