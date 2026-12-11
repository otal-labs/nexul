package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Sweep is what one access change can reach; an empty field reaches everything along it.
type Sweep struct {
	// WorkspaceID keeps the sweep to rooms of one workspace.
	WorkspaceID string
	// UserIDs keeps it to these people in each room.
	UserIDs []string
	// Rooms keeps it to these conversations.
	Rooms []string
}

// sweepWindow is how long a requested sweep waits for others to land with it: one save of many rules publishes an
// event for each.
const sweepWindow = 250 * time.Millisecond

type sweepQueue struct {
	mu      sync.Mutex
	pending map[string]Sweep
	wake    chan struct{}
}

// RequestSweep queues sw for the next pass of RunSweeps, folded into any queued sweep of the same shape; nothing is
// queued while nobody is in a call.
func (s *Service) RequestSweep(sw Sweep) {
	if s.occupancy.isEmpty() {
		return
	}
	key := sw.WorkspaceID + "\x00" + strings.Repeat("u", min(len(sw.UserIDs), 1)) + strings.Repeat("r", min(len(sw.Rooms), 1))
	q := &s.sweeps
	q.mu.Lock()
	if queued, ok := q.pending[key]; ok {
		sw = Sweep{WorkspaceID: sw.WorkspaceID, UserIDs: either(queued.UserIDs, sw.UserIDs), Rooms: either(queued.Rooms, sw.Rooms)}
	}
	q.pending[key] = sw
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// either is both lists' ids once each; an empty list means everyone, so it stays empty.
func either(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	out := slices.Clone(a)
	for _, id := range b {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// RunSweeps runs the queued sweeps a short window after the first lands, until ctx ends.
func (s *Service) RunSweeps(ctx context.Context, log *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.sweeps.wake:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(sweepWindow):
		}
		if err := s.FlushSweeps(ctx); err != nil {
			log.Warn("voice: take people who lost access out of calls", "error", err)
		}
	}
}

// FlushSweeps runs every queued sweep now, each once.
func (s *Service) FlushSweeps(ctx context.Context) error {
	q := &s.sweeps
	q.mu.Lock()
	pending := q.pending
	q.pending = map[string]Sweep{}
	q.mu.Unlock()
	var errs []error
	for _, sw := range pending {
		errs = append(errs, s.SweepCalls(ctx, sw))
	}
	return errors.Join(errs...)
}

// SweepCalls takes whoever sw reaches out of each call whose conversation they can no longer read. A room that fails is
// reported with the rest, and never stops the rooms after it.
func (s *Service) SweepCalls(ctx context.Context, sw Sweep) error {
	var errs []error
	for room, occupants := range s.occupancy.snapshot() {
		if len(sw.Rooms) > 0 && !slices.Contains(sw.Rooms, room) {
			continue
		}
		userIDs := s.reached(occupants, sw.UserIDs)
		if len(userIDs) == 0 {
			continue
		}
		if sw.WorkspaceID != "" {
			ws, err := s.conversations.WorkspaceOf(ctx, room)
			if errors.Is(err, apperrs.ErrNotFound) {
				continue // gone with its ticket or doc, and CloseGoneRooms ends its call
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("workspace of room %s: %w", room, err))
				continue
			}
			if ws != sw.WorkspaceID {
				continue
			}
		}
		if err := s.RemoveFromCall(ctx, room, userIDs); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// reached is the people in a room, a listener counted as its person, kept to only when it names anyone.
func (s *Service) reached(occupants []Occupant, only []string) []string {
	var out []string
	for _, o := range occupants {
		id := strings.TrimPrefix(o.Identity, livekit.ListenerIdentity(""))
		if !slices.Contains(out, id) && (len(only) == 0 || slices.Contains(only, id)) {
			out = append(out, id)
		}
	}
	return out
}
