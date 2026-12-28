package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ docs.MirrorStore = (*DocsRepo)(nil)

// GetMirror is the project's docs mirror, ErrNotFound when it has none.
func (r *DocsRepo) GetMirror(ctx context.Context, projectID string) (*docs.Mirror, error) {
	row, err := r.q.GetDocsGitMirror(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("get docs mirror of project %s: %w", projectID, notFoundIfNoRows(err))
	}
	return mirrorFromRow(row), nil
}

// EnabledMirrors lists every mirror switched on.
func (r *DocsRepo) EnabledMirrors(ctx context.Context) ([]*docs.Mirror, error) {
	rows, err := r.q.ListEnabledDocsGitMirrors(ctx)
	if err != nil {
		return nil, fmt.Errorf("list enabled docs mirrors: %w", err)
	}
	out := make([]*docs.Mirror, 0, len(rows))
	for _, row := range rows {
		out = append(out, mirrorFromRow(row))
	}
	return out, nil
}

// SaveMirror writes the mirror's settings and asks for a push.
func (r *DocsRepo) SaveMirror(ctx context.Context, m *docs.Mirror, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertDocsGitMirror(ctx, sqlcgen.UpsertDocsGitMirrorParams{
			ProjectID: m.ProjectID, Repository: m.Repository, Path: m.Path, Enabled: boolToInt(m.Enabled), TriedHash: askedMark(),
			UpdatedBy: m.UpdatedBy, UpdatedAt: m.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save docs mirror of project %s: %w", m.ProjectID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// askedMark is a tried hash no file set has and no other request shares.
func askedMark() string { return "asked " + ids.New() }

// RequestMirrorPush marks the row so the next pass pushes, whatever one under way records.
func (r *DocsRepo) RequestMirrorPush(ctx context.Context, projectID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).RequestDocsGitMirrorPush(ctx, sqlcgen.RequestDocsGitMirrorPushParams{Asked: askedMark(), ProjectID: projectID}); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// RecordMirrorTry stores the outcome of a pass that began from the hash began, with its events.
func (r *DocsRepo) RecordMirrorTry(ctx context.Context, m *docs.Mirror, began string, evts ...eventbus.OutboxEvent) error {
	var at int64
	if m.PushedAt != nil {
		at = m.PushedAt.Unix()
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).RecordDocsGitMirrorTry(ctx, sqlcgen.RecordDocsGitMirrorTryParams{
			Began: began, TriedHash: m.TriedHash, LastError: m.Error, PushedAt: at, PushedDocs: int64(m.PushedDocs), PushedSha: m.PushedSHA, ProjectID: m.ProjectID,
		})
		if err != nil {
			return fmt.Errorf("record docs mirror try of project %s: %w", m.ProjectID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// DeleteMirror removes the project's mirror; the files already pushed stay in the repository.
func (r *DocsRepo) DeleteMirror(ctx context.Context, projectID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteDocsGitMirror(ctx, projectID); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// MirrorDocs reads the project's live, unarchived docs with their bodies in one query.
func (r *DocsRepo) MirrorDocs(ctx context.Context, projectID string) ([]*docs.Doc, error) {
	rows, err := r.q.ListMirrorDocs(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("list mirror docs of project %s: %w", projectID, err)
	}
	out := make([]*docs.Doc, 0, len(rows))
	for _, row := range rows {
		out = append(out, &docs.Doc{ID: row.ID, ProjectID: projectID, FolderID: row.FolderID, Title: row.Title, Body: row.Body, Version: int(row.Version)})
	}
	return out, nil
}

func mirrorFromRow(row sqlcgen.DocsGitMirror) *docs.Mirror {
	m := &docs.Mirror{
		ProjectID: row.ProjectID, Repository: row.Repository, Path: row.Path, Branch: docs.MirrorBranch, Enabled: row.Enabled != 0,
		PushedDocs: int(row.PushedDocs), Error: row.LastError, UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
		TriedHash: row.TriedHash, PushedSHA: row.PushedSha,
	}
	if row.PushedAt != 0 {
		at := time.Unix(row.PushedAt, 0).UTC()
		m.PushedAt = &at
	}
	return m
}
