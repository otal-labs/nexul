package collab

import (
	"context"
	"errors"
	"time"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// UpdateKind: snapshot rows are full-state commits; update rows are incremental deltas.
type UpdateKind string

const (
	KindUpdate   UpdateKind = "update"
	KindSnapshot UpdateKind = "snapshot"
)

// ErrSnapshotBehind refuses a snapshot whose base is below the stored snapshot's seq: its author has not applied that
// snapshot, so it may lack increments that snapshot trimmed (NEXUL-512).
var ErrSnapshotBehind = errors.New("snapshot is based below the stored snapshot")

// StoredUpdate's JSON tags matter: the browser's protocol.ts reads these keys verbatim off the wire.
type StoredUpdate struct {
	Seq       int64      `json:"seq"`
	Kind      UpdateKind `json:"kind"`
	ActorID   string     `json:"actor_id"`
	Payload   string     `json:"payload"`
	CreatedAt time.Time  `json:"created_at"`
}

// Replay is safe with overlap since Y.js updates are idempotent under apply.
type Replay struct {
	Snapshot   *StoredUpdate
	Increments []StoredUpdate
	Seq        int64
}

// Store is the consumer-side persistence contract for collab sessions; collab never imports storage (ADR 0017).
type Store interface {
	// AppendUpdate persists one payload and returns its seq; snapshot seqs and update seqs share one counter per doc. A
	// snapshot replaces the older snapshots and the increments at or below baseSeq, the highest seq its author had
	// applied; an increment above it may be missing from the snapshot, so it stays. A snapshot whose baseSeq is below the
	// stored snapshot's seq is not stored: ErrSnapshotBehind. An increment's baseSeq is unused.
	AppendUpdate(ctx context.Context, docID, actorID string, kind UpdateKind, payload string, baseSeq int64) (int64, error)
	// LoadReplay returns the stored state for a doc (newest snapshot + every increment it may not hold) plus the current
	// seq.
	LoadReplay(ctx context.Context, docID string) (Replay, error)
	// Reset drops a doc's stored state and returns a seq above every seq it held, which the next replay reports.
	Reset(ctx context.Context, docID string) (int64, error)
}

// AccessChecker enforces the matching permission bit per participant; access is never frontend-only (ADR 0042).
type AccessChecker interface {
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
}

// EditGate is a DocWriter that can refuse an edit-mode join the caller's role allows, such as an agent's on a doc whose
// folder requires review, so the shared state never takes a commit the doc would refuse.
type EditGate interface {
	RefuseEdit(ctx context.Context, docID string) error
}

// DocWriter commits skip heavyweight version rows: no version per keystroke or save.
type DocWriter interface {
	// titled is whether the title is stored, which it can be when the body is refused: past the length limit (ADR 0604).
	CommitCollab(ctx context.Context, docID, title, body string) (titled bool, err error)
	// CommitLeftover writes a body a crash kept from being saved: the caller's rights are asked, and typedBy is recorded.
	CommitLeftover(ctx context.Context, docID, body, typedBy string) error
	// SavedText is the canonical body, and whether it is blank: a room for a blank one is never seeded.
	SavedText(ctx context.Context, docID string) (body string, blank bool, err error)
	// CommitSitting writes the version a sitting ends with, crediting editorIDs in first-edit order, when the body changed.
	CommitSitting(ctx context.Context, docID string, editorIDs []string) error
	// Locked reports a doc that refuses edits, so the relay drops its updates instead of storing them.
	Locked(ctx context.Context, docID string) (bool, error)
}
