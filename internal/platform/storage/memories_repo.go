package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ memories.Repo = (*MemoriesRepo)(nil)

type MemoriesRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *MemoriesRepo) Create(ctx context.Context, m *memories.Memory, authorVia string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := insertMemory(ctx, r.q.WithTx(tx), m, authorVia); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// insertMemory writes a new memory and its first version inside the caller's transaction.
func insertMemory(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory, authorVia string) error {
	err := q.CreateMemory(ctx, sqlcgen.CreateMemoryParams{
		ID:             m.ID,
		WorkspaceID:    m.WorkspaceID,
		ProjectID:      sql.NullString{String: m.ProjectID, Valid: m.ProjectID != ""},
		Kind:           m.Kind,
		Title:          m.Title,
		WhenToUse:      m.WhenToUse,
		Body:           m.Body,
		AlwaysIncluded: boolToInt(m.AlwaysIncluded),
		Footer:         boolToInt(m.Footer),
		Version:        int64(m.Version),
		CreatedBy:      m.CreatedBy,
		CreatedAt:      m.CreatedAt.Unix(),
		UpdatedBy:      m.UpdatedBy,
		UpdatedAt:      m.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert memory %s: %w", m.ID, classifyWriteErr(err))
	}
	if err := insertMemoryVersion(ctx, q, m, authorVia); err != nil {
		return err
	}
	holdForReview(ctx, q, m)
	return publishOnSave(ctx, q, m)
}

// holdForReview turns a publishing save into a draft when the project's review is on as the write runs and the save
// may not publish under it. The use-case read the switch before this write began; a flip in between must not send an agent's
// text out (ADR 0294). A switch that can't be read counts as on.
func holdForReview(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory) {
	if !m.Publish || m.MayPublish {
		return
	}
	if on, err := q.MemoryReviewRequired(ctx, m.ProjectID); err != nil || on {
		m.Publish = false
	}
}

// publishOnSave publishes the copy a save just wrote when the use-case asked it to (ADR 0294).
func publishOnSave(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory) error {
	if !m.Publish {
		var at time.Time
		if m.PublishedAt != nil {
			at = *m.PublishedAt
		}
		m.SetPublished(m.PublishedVersion, m.PublishedBy, at, m.Published)
		return nil
	}
	if err := publishWorking(ctx, q, m.ID, m.UpdatedBy, m.UpdatedAt); err != nil {
		return err
	}
	m.MarkPublished(m.UpdatedBy, m.UpdatedAt)
	return nil
}

// publishWorking makes a memory's working copy, which its newest kept version holds, the published one.
func publishWorking(ctx context.Context, q *sqlcgen.Queries, id, by string, at time.Time) error {
	if _, err := q.PublishMemory(ctx, sqlcgen.PublishMemoryParams{PublishedBy: by, PublishedAt: at.Unix(), ID: id}); err != nil {
		return fmt.Errorf("publish memory %s: %w", id, err)
	}
	if err := q.PublishNewestMemoryVersion(ctx, id); err != nil {
		return fmt.Errorf("mark the published version of memory %s: %w", id, err)
	}
	return nil
}

// Publish makes a memory's working copy the one agents read; it refuses with ErrConflict, inside the write, once the
// memory has moved past expectedVersion, so what a person reviewed is what goes out (ADR 0269).
func (r *MemoriesRepo) Publish(ctx context.Context, id string, expectedVersion int, by string, at time.Time, evts ...eventbus.OutboxEvent) (*memories.Memory, error) {
	var out *memories.Memory
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		cur, err := q.GetMemory(ctx, id)
		if err != nil {
			return fmt.Errorf("publish memory %s: %w", id, notFoundIfNoRows(err))
		}
		if int(cur.Memory.Version) != expectedVersion {
			return fmt.Errorf("%w: version %d was saved after the version %d you reviewed; review it again before publishing", apperrs.ErrConflict, cur.Memory.Version, expectedVersion)
		}
		if err := publishWorking(ctx, q, id, by, at); err != nil {
			return err
		}
		if out, err = withLastRead(cur.Memory, cur.LastReadAt); err != nil {
			return err
		}
		out.MarkPublished(by, at)
		return insertOutboxRows(ctx, tx, evts)
	})
	return out, err
}

func (r *MemoriesRepo) GetByID(ctx context.Context, id string) (*memories.Memory, error) {
	row, err := r.q.GetMemory(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get memory %s: %w", id, notFoundIfNoRows(err))
	}
	return withLastRead(row.Memory, row.LastReadAt)
}

func (r *MemoriesRepo) GetByProjectKind(ctx context.Context, projectID, kind string) (*memories.Memory, error) {
	row, err := r.q.GetMemoryByProjectKind(ctx, sqlcgen.GetMemoryByProjectKindParams{ProjectID: nullString(projectID), Kind: kind})
	if err != nil {
		return nil, fmt.Errorf("get %s memory for project %s: %w", kind, projectID, notFoundIfNoRows(err))
	}
	return toMemory(row), nil
}

func (r *MemoriesRepo) GetInterviewTemplate(ctx context.Context, workspaceID string) (*memories.InterviewTemplate, error) {
	row, err := r.q.GetInterviewTemplate(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("get interview template for workspace %s: %w", workspaceID, notFoundIfNoRows(err))
	}
	return &memories.InterviewTemplate{
		WorkspaceID: row.WorkspaceID, Body: row.Body, UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func (r *MemoriesRepo) SaveInterviewTemplate(ctx context.Context, t *memories.InterviewTemplate, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertInterviewTemplate(ctx, sqlcgen.UpsertInterviewTemplateParams{
			WorkspaceID: t.WorkspaceID, Body: t.Body, UpdatedBy: t.UpdatedBy, UpdatedAt: t.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save interview template for workspace %s: %w", t.WorkspaceID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MemoriesRepo) DeleteInterviewTemplate(ctx context.Context, workspaceID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteInterviewTemplate(ctx, workspaceID); err != nil {
			return fmt.Errorf("delete interview template for workspace %s: %w", workspaceID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MemoriesRepo) ListByWorkspace(ctx context.Context, workspaceID string) ([]*memories.Memory, error) {
	rows, err := r.q.ListMemoriesByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list memories for workspace %s: %w", workspaceID, err)
	}
	return readMemories(rows, func(row sqlcgen.ListMemoriesByWorkspaceRow) (sqlcgen.Memory, any) { return row.Memory, row.LastReadAt })
}

// ListTitles reads what a search by name needs of each memory in workspaceID, never its text.
func (r *MemoriesRepo) ListTitles(ctx context.Context, workspaceID string) ([]*memories.Memory, error) {
	rows, err := r.q.ListMemoryTitles(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list memory titles for workspace %s: %w", workspaceID, err)
	}
	out := make([]*memories.Memory, 0, len(rows))
	for _, row := range rows {
		m := &memories.Memory{ID: row.ID, WorkspaceID: workspaceID, ProjectID: row.ProjectID.String, Title: row.Title, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC()}
		m.SetPublished(int(row.PublishedVersion), "", time.Time{}, memories.PublishedCopy{Title: row.PublishedTitle})
		out = append(out, m)
	}
	return out, nil
}

func (r *MemoriesRepo) ListByProject(ctx context.Context, projectID string) ([]*memories.Memory, error) {
	rows, err := r.q.ListMemoriesByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, fmt.Errorf("list memories for project %s: %w", projectID, err)
	}
	return readMemories(rows, func(row sqlcgen.ListMemoriesByProjectRow) (sqlcgen.Memory, any) { return row.Memory, row.LastReadAt })
}

// PageByProject reads one window of a project's memories, oldest first and with empty bodies, and how many it has.
func (r *MemoriesRepo) PageByProject(ctx context.Context, projectID string, w paging.Window) ([]*memories.Memory, int, error) {
	rows, err := r.q.ListMemoriesPage(ctx, sqlcgen.ListMemoriesPageParams{ProjectID: nullString(projectID), Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, 0, fmt.Errorf("page memories for project %s: %w", projectID, err)
	}
	total, err := r.q.CountMemoriesByProject(ctx, nullString(projectID))
	if err != nil {
		return nil, 0, fmt.Errorf("count memories for project %s: %w", projectID, err)
	}
	ms, err := readMemories(rows, func(row sqlcgen.ListMemoriesPageRow) (sqlcgen.Memory, any) {
		return sqlcgen.Memory{
			ID: row.ID, WorkspaceID: row.WorkspaceID, ProjectID: row.ProjectID, Title: row.Title, WhenToUse: row.WhenToUse, AlwaysIncluded: row.AlwaysIncluded,
			Version: row.Version, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt, Kind: row.Kind, Footer: row.Footer,
			PublishedVersion: row.PublishedVersion, PublishedTitle: row.PublishedTitle, PublishedWhenToUse: row.PublishedWhenToUse,
			PublishedAlwaysIncluded: row.PublishedAlwaysIncluded, PublishedFooter: row.PublishedFooter, PublishedBy: row.PublishedBy, PublishedAt: row.PublishedAt,
		}, row.LastReadAt
	})
	for i, m := range ms {
		m.UnpublishedChanges = m.UnpublishedChanges || rows[i].BodyAhead != 0
	}
	return ms, int(total), err
}

func (r *MemoriesRepo) Update(ctx context.Context, m *memories.Memory, authorVia string, expectedVersion int, events memories.SavedEvents) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// Two saves that read the same version would both claim the next one; numbering inside the write keeps both.
		cur, err := q.GetMemory(ctx, m.ID)
		if err != nil {
			return fmt.Errorf("update memory %s: %w", m.ID, notFoundIfNoRows(err))
		}
		if err := admitSave(cur.Memory, m, expectedVersion); err != nil {
			return err
		}
		m.Onto(toMemory(cur.Memory))
		holdForReview(ctx, q, m)
		m.Version = int(cur.Memory.Version) + 1
		n, err := q.UpdateMemory(ctx, sqlcgen.UpdateMemoryParams{
			Title: m.Title, WhenToUse: m.WhenToUse, Body: m.Body,
			AlwaysIncluded: boolToInt(m.AlwaysIncluded),
			Footer:         boolToInt(m.Footer),
			Version:        int64(m.Version),
			UpdatedBy:      m.UpdatedBy, UpdatedAt: m.UpdatedAt.Unix(), ID: m.ID,
		})
		if err := affectedOne(n, err, "update memory %s", m.ID); err != nil {
			return err
		}
		if err := writeSaveMemoryVersion(ctx, q, m, authorVia); err != nil {
			return err
		}
		if m.Discard {
			if err := discardDrafts(ctx, q, m, int(cur.Memory.PublishedVersion)); err != nil {
				return err
			}
		}
		if err := publishOnSave(ctx, q, m); err != nil {
			return err
		}
		if events == nil {
			return nil
		}
		return insertOutboxRows(ctx, tx, events(m))
	})
}

// staleSave refuses a save built on a version the memory has moved past. ownDraft names the newest version, the
// caller's own waiting draft: memory_get answers the published copy, so "read it again" alone would show the same one.
func staleSave(cur sqlcgen.Memory, expectedVersion int, ownDraft bool) error {
	saved := time.Unix(cur.UpdatedAt, 0).UTC().Format(time.RFC3339)
	if ownDraft {
		return fmt.Errorf("%w: version %d, your unpublished draft, was saved at %s, after the version %d you read; read it with memory_get and version %d, then reapply your change",
			apperrs.ErrConflict, cur.Version, saved, expectedVersion, cur.Version)
	}
	return fmt.Errorf("%w: version %d was saved at %s, after the version %d you read; read it again and reapply your change",
		apperrs.ErrConflict, cur.Version, saved, expectedVersion)
}

// admitSave holds a save to the stored row, read inside the write: it refuses one built on a version the memory has
// moved past or one that would replace another author's draft its caller was not shown, and keeps a reviewed save that
// would carry a pending draft out a draft (ADR 0294).
func admitSave(cur sqlcgen.Memory, m *memories.Memory, expectedVersion int) error {
	pending := toMemory(cur).UnpublishedChanges
	if m.KeepOthersDraft && pending && cur.UpdatedBy != m.UpdatedBy {
		return fmt.Errorf("%w: version %d is someone else's unpublished draft, waiting for a person to publish or discard it; your save would replace text you were not shown, so try again once they have",
			apperrs.ErrConflict, cur.Version)
	}
	if expectedVersion > 0 && int(cur.Version) != expectedVersion {
		return staleSave(cur, expectedVersion, m.KeepOthersDraft && pending)
	}
	if m.PublishIfClean && pending {
		m.Publish = false
	}
	return nil
}

// discardDrafts deletes the versions saved after the published copy, the one this save restores, and publishes it.
func discardDrafts(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory, published int) error {
	if err := q.DeleteMemoryVersionsBetween(ctx, sqlcgen.DeleteMemoryVersionsBetweenParams{ForMemory: m.ID, After: int64(published), Before: int64(m.Version)}); err != nil {
		return fmt.Errorf("drop discarded drafts of memory %s: %w", m.ID, err)
	}
	m.Publish = true
	return nil
}

func (r *MemoriesRepo) Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteMemory(ctx, id)
		if err := affectedOne(n, err, "delete memory %s", id); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *MemoriesRepo) ListVersionSummaries(ctx context.Context, memoryID string) ([]memories.VersionSummary, error) {
	rows, err := r.q.ListMemoryVersionSummaries(ctx, memoryID)
	if err != nil {
		return nil, fmt.Errorf("list memory version summaries %s: %w", memoryID, err)
	}
	out := make([]memories.VersionSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, memories.VersionSummary{
			Version: int(row.Version), CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), Title: row.Title,
			EditorIDs: decodeJSON(row.EditorIds, []string{}), Via: row.AuthorVia,
			WordsAdded: nullableInt(row.WordsAdded), WordsRemoved: nullableInt(row.WordsRemoved), RestoredFrom: nullableInt(row.RestoredFrom), Draft: row.Draft != 0,
		})
	}
	return out, nil
}

func (r *MemoriesRepo) GetVersion(ctx context.Context, memoryID string, version int) (*memories.MemoryVersion, error) {
	row, err := r.q.GetMemoryVersion(ctx, sqlcgen.GetMemoryVersionParams{MemoryID: memoryID, Version: int64(version)})
	if err != nil {
		return nil, fmt.Errorf("get memory %s version %d: %w", memoryID, version, notFoundIfNoRows(err))
	}
	return toMemoryVersion(row), nil
}

func insertMemoryVersion(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory, authorVia string) error {
	size, err := memorySizer(q, m.ID).againstNewest(ctx, docVersionText(m.Title, m.Body))
	if err != nil {
		return fmt.Errorf("size memory version %s v%d: %w", m.ID, m.Version, err)
	}
	err = q.InsertMemoryVersion(ctx, sqlcgen.InsertMemoryVersionParams{
		ID:             ids.New(),
		MemoryID:       m.ID,
		Version:        int64(m.Version),
		Title:          m.Title,
		WhenToUse:      m.WhenToUse,
		Body:           m.Body,
		AlwaysIncluded: boolToInt(m.AlwaysIncluded),
		AuthorID:       m.UpdatedBy,
		AuthorVia:      authorVia,
		EditorIds:      idsJSON(soleEditor(m.UpdatedBy)),
		WordsAdded:     size.added,
		WordsRemoved:   size.removed,
		RestoredFrom:   restoredFromOf(m.RestoredFrom),
		CreatedAt:      m.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("insert memory version %s v%d: %w", m.ID, m.Version, classifyWriteErr(err))
	}
	return nil
}

// writeSaveMemoryVersion appends the version a save makes, unless the memory already reads as its newest version, then prunes.
func writeSaveMemoryVersion(ctx context.Context, q *sqlcgen.Queries, m *memories.Memory, authorVia string) error {
	same, err := q.MemoryMatchesLatestVersion(ctx, sqlcgen.MemoryMatchesLatestVersionParams{
		ForMemory: m.ID, WantTitle: m.Title, WantWhenToUse: m.WhenToUse, WantBody: m.Body, WantAlwaysIncluded: boolToInt(m.AlwaysIncluded),
	})
	if err != nil {
		return fmt.Errorf("compare memory %s with its newest version: %w", m.ID, err)
	}
	if same {
		return nil
	}
	if err := insertMemoryVersion(ctx, q, m, authorVia); err != nil {
		return err
	}
	err = memorySizer(q, m.ID).pruned(ctx, func() error {
		return q.PruneMemoryVersions(ctx, sqlcgen.PruneMemoryVersionsParams{ForMemory: m.ID, Keep: memories.KeptVersions})
	})
	if err != nil {
		return fmt.Errorf("prune memory %s versions: %w", m.ID, err)
	}
	return nil
}

func toMemoryVersion(row sqlcgen.GetMemoryVersionRow) *memories.MemoryVersion {
	return &memories.MemoryVersion{
		ID:             row.ID,
		MemoryID:       row.MemoryID,
		Version:        int(row.Version),
		Title:          row.Title,
		WhenToUse:      row.WhenToUse,
		Body:           row.Body,
		AlwaysIncluded: row.AlwaysIncluded != 0,
		AuthorID:       row.AuthorID,
		AuthorVia:      row.AuthorVia,
		EditorIDs:      decodeJSON(row.EditorIds, []string{}),
		CreatedAt:      time.Unix(row.CreatedAt, 0).UTC(),
		Draft:          row.Draft != 0,
	}
}

func toMemory(row sqlcgen.Memory) *memories.Memory {
	m := &memories.Memory{
		ID:             row.ID,
		WorkspaceID:    row.WorkspaceID,
		ProjectID:      row.ProjectID.String,
		Kind:           row.Kind,
		Title:          row.Title,
		WhenToUse:      row.WhenToUse,
		Body:           row.Body,
		AlwaysIncluded: row.AlwaysIncluded != 0,
		Footer:         row.Footer != 0,
		Version:        int(row.Version),
		CreatedBy:      row.CreatedBy,
		CreatedAt:      time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedBy:      row.UpdatedBy,
		UpdatedAt:      time.Unix(row.UpdatedAt, 0).UTC(),
	}
	m.SetPublished(int(row.PublishedVersion), row.PublishedBy, time.Unix(row.PublishedAt, 0).UTC(), memories.PublishedCopy{
		Title: row.PublishedTitle, WhenToUse: row.PublishedWhenToUse, Body: row.PublishedBody, AlwaysIncluded: row.PublishedAlwaysIncluded != 0, Footer: row.PublishedFooter != 0,
	})
	return m
}

// withLastRead is a memory row with its last read, the MAX a list reads beside it (NULL when no run has read it).
func withLastRead(row sqlcgen.Memory, lastRead any) (*memories.Memory, error) {
	m := toMemory(row)
	at, ok, err := optionalInt(lastRead)
	if err != nil {
		return nil, fmt.Errorf("last read of memory %s: %w", row.ID, err)
	}
	if ok {
		t := time.Unix(at, 0).UTC()
		m.LastReadAt = &t
	}
	return m, nil
}

func readMemories[R any](rows []R, split func(R) (sqlcgen.Memory, any)) ([]*memories.Memory, error) {
	out := make([]*memories.Memory, 0, len(rows))
	for _, row := range rows {
		m, err := withLastRead(split(row))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// ReviewRequired says whether the project's memory changes wait for a person to publish them (ADR 0294).
func (r *MemoriesRepo) ReviewRequired(ctx context.Context, projectID string) (bool, error) {
	on, err := r.q.MemoryReviewRequired(ctx, projectID)
	if err != nil {
		return false, fmt.Errorf("memory review for project %s: %w", projectID, err)
	}
	return on, nil
}

// SetReviewRequired turns the project's memory review on or off; drafts already waiting stay drafts either way.
func (r *MemoriesRepo) SetReviewRequired(ctx context.Context, projectID string, on bool, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.TurnOffMemoryReview(ctx, projectID)
		if on {
			err = q.TurnOnMemoryReview(ctx, sqlcgen.TurnOnMemoryReviewParams{ProjectID: projectID, TurnedOnBy: by, TurnedOnAt: at.Unix()})
		}
		if err != nil {
			return fmt.Errorf("set memory review for project %s: %w", projectID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}
