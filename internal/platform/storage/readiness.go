package storage

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// ErrSchemaBehind is Ready's answer for a database missing one of this binary's migrations.
var ErrSchemaBehind = errors.New("the database schema is behind this release")

// Ready reports whether every embedded migration is applied and the core tables read in this binary's columns, writing nothing.
func (s *Store) Ready(ctx context.Context) (err error) {
	versions, err := embeddedVersions()
	if err != nil {
		return err
	}
	// hand-written: schema_migrations is created outside the migrations sqlc reads, so it has no generated query
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	applied := make(map[string]bool, len(versions))
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return fmt.Errorf("scan schema_migrations: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	for _, v := range versions {
		if !applied[v] {
			return fmt.Errorf("%w: %s is not applied", ErrSchemaBehind, v)
		}
	}
	return readCoreTables(ctx, sqlcgen.New(reads{s.db}))
}

func readCoreTables(ctx context.Context, q *sqlcgen.Queries) error {
	checks := []struct {
		table string
		read  func(context.Context) error
	}{
		{"users", func(ctx context.Context) error { _, err := q.ReadinessUsers(ctx); return err }},
		{"workspaces", func(ctx context.Context) error { _, err := q.ReadinessWorkspaces(ctx); return err }},
		{"projects", func(ctx context.Context) error { _, err := q.ReadinessProjects(ctx); return err }},
		{"tickets", func(ctx context.Context) error { _, err := q.ReadinessTickets(ctx); return err }},
		{"docs", func(ctx context.Context) error { _, err := q.ReadinessDocs(ctx); return err }},
		{"messages", func(ctx context.Context) error { _, err := q.ReadinessMessages(ctx); return err }},
	}
	for _, r := range checks {
		if err := r.read(ctx); err != nil {
			return fmt.Errorf("read %s: %w", r.table, err)
		}
	}
	return nil
}
