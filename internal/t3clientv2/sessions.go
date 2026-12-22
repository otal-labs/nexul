package t3clientv2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

const subscribeShell = "orchestration.subscribeShell"

// workingActivity are the shell's activityRunStatus values of a run still doing work; waiting is a reply T3 has.
var workingActivity = []string{"preparing", "starting", "running"}

// shellItem is one orchestration.subscribeShell item, read only for its threads.
type shellItem struct {
	Kind     string `json:"kind"`
	Snapshot struct {
		Threads []shellThread `json:"threads"`
		// ArchivedThreads are read only as the roots of threads still open.
		ArchivedThreads []shellThread `json:"archivedThreads"`
	} `json:"snapshot"`
	Thread   shellThread `json:"thread"`
	ThreadID string      `json:"threadId"`
}

// shellThread is the slice of T3's sidebar row for a thread that says whether it has news.
type shellThread struct {
	ID                string  `json:"id"`
	LatestRunID       *string `json:"latestRunId"`
	ActivityRunStatus *string `json:"activityRunStatus"`
	DeletedAt         *string `json:"deletedAt"`
	// Status is the latest run's status, "idle" without one.
	Status                 string            `json:"status"`
	LatestRunStartedAt     *string           `json:"latestRunStartedAt"`
	PendingBackgroundTasks []json.RawMessage `json:"pendingBackgroundTasks"`

	Title              string `json:"title"`
	ProjectID          string `json:"projectId"`
	Branch             string `json:"branch"`
	ProviderInstanceID string `json:"providerInstanceId"`
	CreatedBy          string `json:"createdBy"`
	Lineage            struct {
		RelationshipToParent string `json:"relationshipToParent"`
		RootThreadID         string `json:"rootThreadId"`
	} `json:"lineage"`
	ActivityRunStartedAt  string          `json:"activityRunStartedAt"`
	PendingRuntimeRequest *map[string]any `json:"pendingRuntimeRequest"`
}

func (t shellThread) update() harness.SessionUpdate {
	u := harness.SessionUpdate{SessionID: t.ID, Gone: t.DeletedAt != nil, Background: len(t.PendingBackgroundTasks) > 0}
	if t.LatestRunID != nil && t.ran() {
		u.Latest = *t.LatestRunID
	}
	if t.ActivityRunStatus != nil {
		u.Working = slices.Contains(workingActivity, *t.ActivityRunStatus)
	}
	u.Row = harness.SessionRow{
		Title: t.Title, ProjectID: t.ProjectID, Branch: t.Branch, Asking: t.PendingRuntimeRequest != nil,
		Subagent: t.Lineage.RelationshipToParent == "subagent",
	}
	if at, err := time.Parse(time.RFC3339Nano, t.ActivityRunStartedAt); err == nil {
		u.Row.Since = at.UTC()
	}
	return u
}

// ran is T3's latestExecutedRun rule for the latest run: a queued one, or one cancelled before it started, never ran.
func (t shellThread) ran() bool {
	return t.Status != runQueued && (t.Status != "cancelled" || t.LatestRunStartedAt != nil)
}

// WatchSessions implements harness.SessionWatcher on the shell stream T3's own apps keep their sidebar on.
func (h *Harness) WatchSessions(ctx context.Context, s harness.Session, onUpdate func(harness.SessionUpdate)) (harness.Conn, error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return nil, err
	}
	stream, err := c.Stream(ctx, subscribeShell, nil)
	if err != nil {
		_ = c.Close() //nolint:errcheck // the subscribe error is the one worth reporting
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &sessionsConn{conn: c, cancel: cancel, done: make(chan struct{})}
	logging.Go(h.log(), "t3 sessions", func() {
		defer close(w.done)
		defer stream.Close()
		readShell(ctx, stream, h.log(), onUpdate)
	})
	return w, nil
}

// ListSessions implements harness.SessionLister: the shell stream opens on a snapshot of every thread.
func (h *Harness) ListSessions(ctx context.Context, s harness.Session) (out []harness.SessionUpdate, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, c.Close()) }()
	stream, err := c.Stream(ctx, subscribeShell, nil)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	for {
		values, err := stream.Next(ctx)
		if err != nil {
			return nil, fmt.Errorf("read the threads of T3 Code: %w", err)
		}
		for _, raw := range values {
			var item shellItem
			if json.Unmarshal(raw, &item) == nil && item.Kind == "snapshot" {
				return lines{}.updates(item), nil
			}
		}
	}
}

// readShell reports each thread's change in what Nexul follows it by, until the stream or ctx ends.
func readShell(ctx context.Context, stream *t3rpc.Stream, log *slog.Logger, onUpdate func(harness.SessionUpdate)) {
	last := map[string]harness.SessionUpdate{}
	seen := lines{}
	report := func(u harness.SessionUpdate) {
		was, known := last[u.SessionID]
		if u.SessionID == "" || known && was == u {
			return
		}
		last[u.SessionID] = u
		was.Row = u.Row
		u.RowOnly = known && was == u
		onUpdate(u)
	}
	for {
		values, err := stream.Next(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("t3clientv2: shell stream ended", "error", err)
			}
			return
		}
		for _, raw := range values {
			var item shellItem
			if json.Unmarshal(raw, &item) != nil {
				continue
			}
			for _, u := range seen.updates(item) {
				report(u)
			}
		}
	}
}

// line is what the thread at the root of a line says about whose every thread of it is.
type line struct{ ownToken, byAgent, byPerson bool }

func (t shellThread) line() line {
	return line{ownToken: strings.HasPrefix(t.ProviderInstanceID, guestInstancePrefix), byAgent: t.CreatedBy == "agent", byPerson: t.CreatedBy == "user"}
}

// lines are the threads a stream named so far, by id. They stay once their thread is gone: a child outlives its root.
type lines map[string]line

// updates are the thread changes one shell item carries, each judged by the root of its line: a thread a run delegates to
// or forks takes any instance, so its own says nothing of whose it is.
func (l lines) updates(item shellItem) []harness.SessionUpdate {
	threads := append(slices.Clone(item.Snapshot.Threads), item.Thread)
	for _, t := range append(slices.Clone(threads), item.Snapshot.ArchivedThreads...) {
		if t.ID != "" {
			l[t.ID] = t.line()
		}
	}
	out := shellUpdates(item)
	for i := range out {
		at := slices.IndexFunc(threads, func(t shellThread) bool { return t.ID == out[i].SessionID })
		if at < 0 {
			continue
		}
		root, known := l[threads[at].Lineage.RootThreadID]
		if !known {
			continue
		}
		row := &out[i].Row
		own := l[out[i].SessionID]
		row.RootID, row.OwnToken, row.ByAgent = threads[at].Lineage.RootThreadID, root.ownToken || own.ownToken, root.byAgent
		row.ByPerson = root.byPerson && own.byPerson
	}
	return out
}

// shellUpdates are the thread changes one shell item carries.
func shellUpdates(item shellItem) []harness.SessionUpdate {
	switch item.Kind {
	case "snapshot":
		out := make([]harness.SessionUpdate, 0, len(item.Snapshot.Threads))
		for _, t := range item.Snapshot.Threads {
			out = append(out, t.update())
		}
		return out
	case "thread.updated":
		return []harness.SessionUpdate{item.Thread.update()}
	case "thread.removed":
		return []harness.SessionUpdate{{SessionID: item.ThreadID, Gone: true}}
	}
	return nil
}

// sessionsConn is the held connection and its shell reader; Done fires once either ends.
type sessionsConn struct {
	conn   *t3rpc.Conn
	cancel context.CancelFunc
	done   chan struct{}
}

func (w *sessionsConn) Done() <-chan struct{} { return w.done }

func (w *sessionsConn) Close() error {
	w.cancel()
	return w.conn.Close()
}

var (
	_ harness.SessionWatcher = (*Harness)(nil)
	_ harness.SessionLister  = (*Harness)(nil)
)

// MarkerOrder implements harness.MarkerOrderer: a run's id ends with its place on its thread.
func (h *Harness) MarkerOrder(marker string) int {
	_, ordinal, _ := strings.Cut(marker, ":ordinal:")
	n, _ := strconv.Atoi(ordinal) //nolint:errcheck // 0 for an id of any other shape
	return n
}

var _ harness.MarkerOrderer = (*Harness)(nil)
