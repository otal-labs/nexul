package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/searchindex"
)

var _ searchindex.Repo = (*SearchIndexRepo)(nil)

// SearchIndexRepo stores the one address search by meaning uses, its key sealed, with the vectors and what waits to be
// sent. Triggers on tickets and docs keep the last two to the text as it is (migration 0520).
type SearchIndexRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// Settings returns the zero Settings when the instance has none. A key sealed under another auth secret, as after a
// restore onto a new machine, reads as lost, so the Owner can enter it again.
func (r *SearchIndexRepo) Settings(ctx context.Context) (searchindex.Settings, error) {
	row, err := r.q.GetSearchIndexSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return searchindex.Settings{}, nil
	}
	if err != nil {
		return searchindex.Settings{}, fmt.Errorf("get search index settings: %w", err)
	}
	st := searchindex.Settings{
		Settings:   modelservice.Settings{URL: row.Url, Model: row.Model},
		Generation: row.Generation, Dims: int(row.Dims), Problem: row.Problem, UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.ApiKey == "" {
		return st, nil
	}
	key, err := crypto.Decrypt(r.encKey, row.ApiKey)
	if err != nil {
		slog.WarnContext(ctx, "the search address's key cannot be unsealed with this auth secret; enter it again", "error", err)
		st.KeyLost = true
		return st, nil
	}
	st.Key = string(key)
	return st, nil
}

// Save stores the setting, and with remake starts the index over in the same transaction.
func (r *SearchIndexRepo) Save(ctx context.Context, s searchindex.Settings, remake bool, evts ...eventbus.OutboxEvent) error {
	sealed := ""
	if s.Key != "" {
		var err error
		if sealed, err = crypto.Encrypt(r.encKey, []byte(s.Key)); err != nil {
			return fmt.Errorf("encrypt search index key: %w", err)
		}
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.SetSearchIndexSettings(ctx, sqlcgen.SetSearchIndexSettingsParams{
			Url: s.URL, Model: s.Model, ApiKey: sealed, Generation: s.Generation, Dims: int64(s.Dims), UpdatedBy: s.UpdatedBy, UpdatedAt: s.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("set search index settings: %w", err)
		}
		steps := []func(context.Context) error{q.RetryRefusedSearchIndexItems}
		if remake {
			steps = []func(context.Context) error{q.DeleteSearchVectors, q.DeleteSearchIndexQueue, q.QueueEveryTicket, q.QueueEveryDoc}
		}
		for _, step := range steps {
			if err := step(ctx); err != nil {
				return fmt.Errorf("queue the search index: %w", err)
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Remove deletes the setting, every vector and the queue, with its events in the same transaction.
func (r *SearchIndexRepo) Remove(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, step := range []func(context.Context) error{q.DeleteSearchIndexSettings, q.DeleteSearchVectors, q.DeleteSearchIndexQueue} {
			if err := step(ctx); err != nil {
				return fmt.Errorf("remove the search index: %w", err)
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Counts reads how much is indexed and how much waits, without reading a vector.
func (r *SearchIndexRepo) Counts(ctx context.Context) (searchindex.Counts, error) {
	row, err := r.q.CountSearchIndex(ctx)
	if err != nil {
		return searchindex.Counts{}, fmt.Errorf("count the search index: %w", err)
	}
	return searchindex.Counts{Items: int(row.Items), Parts: int(row.Parts), Held: int(row.Held), Waiting: int(row.Waiting), Refused: int(row.Refused)}, nil
}

// Due reads the next items to send with their texts; in a full index, only those that hold a place in it.
func (r *SearchIndexRepo) Due(ctx context.Context, now time.Time, full bool, limit int) ([]searchindex.Item, error) {
	rows, err := r.q.ListDueSearchIndexItems(ctx, sqlcgen.ListDueSearchIndexItemsParams{Now: now.Unix(), Holding: boolToInt(full), Max: int64(limit)})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ids := map[string][]string{searchindex.KindTicket: {}, searchindex.KindDoc: {}}
	for _, row := range rows {
		ids[row.Kind] = append(ids[row.Kind], row.ItemID)
	}
	texts := map[string]searchindex.Item{}
	ts, err := r.q.ListTicketTexts(ctx, ids[searchindex.KindTicket])
	if err != nil {
		return nil, fmt.Errorf("read ticket texts: %w", err)
	}
	for _, t := range ts {
		texts[searchindex.KindTicket+t.ID] = searchindex.Item{Title: t.Title, Body: t.Body}
	}
	ds, err := r.q.ListDocTexts(ctx, ids[searchindex.KindDoc])
	if err != nil {
		return nil, fmt.Errorf("read doc texts: %w", err)
	}
	for _, d := range ds {
		texts[searchindex.KindDoc+d.ID] = searchindex.Item{Title: d.Title, Body: d.BodyMd}
	}
	out := make([]searchindex.Item, len(rows))
	for i, row := range rows {
		out[i] = texts[row.Kind+row.ItemID]
		out[i].Kind, out[i].ID, out[i].Held = row.Kind, row.ItemID, int(row.Held)
	}
	return out, nil
}

// NextDue is when the next item may be sent; in a full index, the next that holds a place in it.
func (r *SearchIndexRepo) NextDue(ctx context.Context, full bool) (time.Time, bool, error) {
	at, err := r.q.NextSearchIndexDue(ctx, boolToInt(full))
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next search index item: %w", err)
	}
	return time.Unix(at, 0), true, nil
}

// Store keeps each item's vectors only while its text is what they were made of; one changed since is queued already.
func (r *SearchIndexRepo) Store(ctx context.Context, generation string, items []searchindex.Item) error {
	return r.ofGeneration(ctx, generation, func(q *sqlcgen.Queries) error {
		for _, it := range items {
			n, err := insertVectors(ctx, q, it)
			if err != nil {
				return fmt.Errorf("store the vectors of %s %s: %w", it.Kind, it.ID, err)
			}
			if n > 0 {
				err = q.DeleteSearchIndexItem(ctx, sqlcgen.DeleteSearchIndexItemParams{Kind: it.Kind, ItemID: it.ID})
			}
			if n == 0 {
				err = q.DeleteGoneSearchIndexItem(ctx, sqlcgen.DeleteGoneSearchIndexItemParams{Kind: it.Kind, ID: it.ID})
			}
			if err != nil {
				return fmt.Errorf("unqueue %s %s: %w", it.Kind, it.ID, err)
			}
		}
		return nil
	})
}

func insertVectors(ctx context.Context, q *sqlcgen.Queries, it searchindex.Item) (int64, error) {
	if it.Kind == searchindex.KindDoc {
		return q.InsertDocVector(ctx, sqlcgen.InsertDocVectorParams{ID: it.ID, Title: it.Title, Body: it.Body, Parts: int64(it.Parts), Vector: it.Vectors})
	}
	return q.InsertTicketVector(ctx, sqlcgen.InsertTicketVectorParams{ID: it.ID, Title: it.Title, Body: it.Body, Parts: int64(it.Parts), Vector: it.Vectors})
}

// Refuse keeps why the address would not take the item's text, while that is still its text, and gives up its room.
func (r *SearchIndexRepo) Refuse(ctx context.Context, generation string, it searchindex.Item, why string) error {
	return r.ofGeneration(ctx, generation, func(q *sqlcgen.Queries) error {
		return q.RefuseSearchIndexItem(ctx, sqlcgen.RefuseSearchIndexItemParams{Refused: why, Kind: it.Kind, ID: it.ID, Title: it.Title, Body: it.Body})
	})
}

// ofGeneration runs write only while the setting is still the one generation names, so an answer that comes in after
// the address or model changed stores nothing.
func (r *SearchIndexRepo) ofGeneration(ctx context.Context, generation string, write func(*sqlcgen.Queries) error) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetSearchIndexSettings(ctx)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Generation != generation) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("get search index settings: %w", err)
		}
		return write(q)
	})
}

// SetProblem records why the address failed, and reports whether that changed.
func (r *SearchIndexRepo) SetProblem(ctx context.Context, generation, problem string) (changed bool, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetSearchIndexProblem(ctx, sqlcgen.SetSearchIndexProblemParams{Problem: problem, Generation: generation})
		changed = n > 0
		return err
	})
	if err != nil {
		return false, fmt.Errorf("set search index problem: %w", err)
	}
	return changed, nil
}

// Emit writes events that belong to no row.
func (r *SearchIndexRepo) Emit(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// vectorScans holds a place for each read of the vectors running now, over tickets and docs together. On a large index one
// takes a connection the whole server shares for a tenth of a second, so more at once would slow every other read.
type vectorScans chan struct{}

const maxVectorScans = 2

// enter takes a place, and reports false when none came free by until.
func (scans vectorScans) enter(ctx context.Context, until time.Time) bool {
	select {
	case scans <- struct{}{}:
		return true
	default:
	}
	timer := time.NewTimer(time.Until(until))
	defer timer.Stop()
	select {
	case scans <- struct{}{}:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	return false
}

func (scans vectorScans) leave() { <-scans }

// withoutWords drops the ids among matches, a list of ids whose placeholders args bind, and keeps the order.
func withoutWords(ctx context.Context, db *sql.DB, ids []string, matches string, args ...any) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// hand-written: sqlc cannot express an FTS5 table as the operand of MATCH or bm25
	q := pageQuery{from: "json_each(?) c", fromArgs: []any{idsJSON(ids)}, id: "c.value", order: "c.key"}
	q.where("c.value NOT IN "+matches, args...)
	return q.every(ctx, db)
}

// closest reads the ids of the kind's items nearest to near among the rows q keeps, access included, so an item the
// asker may not open neither shows nor moves which others do; none when no place to read them came free in time. table is the kind's table under q's alias.
func (scans vectorScans) closest(ctx context.Context, db *sql.DB, kind, table, alias string, q pageQuery, near *meaning.Query) (ids []string, err error) {
	if !scans.enter(ctx, near.Until) {
		return nil, ctx.Err()
	}
	defer scans.leave()
	q.from, q.fromArgs = "search_vectors v JOIN "+table+" "+alias+" ON "+alias+".id = v.item_id", nil
	q.conds, q.args = append([]string{}, q.conds...), append([]any{}, q.args...)
	q.where("v.kind = ?", kind)
	// Vectors of another address or model are gone with the setting they were made by; this read may still hold an older query.
	q.where("(SELECT generation FROM search_index_settings WHERE id = 1) = ?", near.Generation)
	// hand-written: sqlc cannot express a WHERE clause whose conditions are optional.
	rows, err := db.QueryContext(ctx, "SELECT v.item_id, v.vector FROM "+q.from+q.clause(), q.args...)
	if err != nil {
		return nil, fmt.Errorf("read vectors: %w", err)
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()
	var scored []meaning.Scored
	var id string
	var vector sql.RawBytes
	for rows.Next() {
		if err := rows.Scan(&id, &vector); err != nil {
			return nil, fmt.Errorf("read vectors: %w", err)
		}
		scored = append(scored, meaning.Scored{ID: id, Likeness: near.Likeness(vector)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read vectors: %w", err)
	}
	return meaning.Closest(scored), nil
}
