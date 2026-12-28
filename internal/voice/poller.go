package voice

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// pollInterval is the reconciliation poll's cadence while anyone is in a call; the sole presence feed on localhost/dev.
const pollInterval = 30 * time.Second

// RunReconciliation corrects occupancy drift from LiveKit until ctx is done: once at start, which finds the calls a
// restart forgot, then every pollInterval while anyone is in a call. With nobody in one it reads nothing until a join,
// since every call starts with a token this server mints, which tracks its caller at once.
func (s *Service) RunReconciliation(ctx context.Context, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	for {
		s.reconcileOnce(ctx, logger)
		joined := s.occupancy.joined.Next()
		if s.occupancy.isEmpty() {
			select {
			case <-ctx.Done():
				return
			case <-joined:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pollInterval):
		}
	}
}

func (s *Service) reconcileOnce(ctx context.Context, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	client, err := s.credentials.LiveKit(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return // no LiveKit connector configured yet; nothing to reconcile
	}
	if err != nil {
		logger.Warn("voice occupancy reconciliation could not read the LiveKit credentials", "error", err)
		return
	}
	asked := s.now()
	rooms, err := client.ListRooms(ctx)
	if err != nil {
		logger.Warn("voice occupancy reconciliation poll failed", "error", err)
	}
	if rooms == nil {
		return
	}
	// The listing lags on LiveKit Cloud, so a tracked room it leaves out is asked directly before it is dropped.
	listed := make(map[string]bool, len(rooms))
	for _, r := range rooms {
		listed[r.Name] = true
	}
	var unread []string
	for room := range s.occupancy.connected() {
		if listed[room] {
			continue
		}
		participants, err := client.ListParticipants(ctx, room)
		if err != nil {
			logger.Warn("voice occupancy reconciliation poll failed", "conversation_id", room, "error", err)
			unread = append(unread, room)
			continue
		}
		rooms = append(rooms, livekit.Room{Name: room, Participants: participants})
	}
	found := fromLiveKitRooms(rooms)
	for _, room := range unread {
		found[room] = nil
	}
	changed := s.occupancy.reconcile(found, asked, s.now())
	for _, room := range changed {
		s.dropLostReads(ctx, room, logger)
		if err := s.publish(ctx, room, s.occupancy.room(room)); err != nil {
			logger.Warn("voice occupancy change publish failed", "conversation_id", room, "error", err)
		}
	}
}

// fromLiveKitRooms converts the room listing into occupancy's input shape; ListRooms already omits empty rooms.
func fromLiveKitRooms(rooms []livekit.Room) map[string][]Occupant {
	out := make(map[string][]Occupant, len(rooms))
	for _, r := range rooms {
		if len(r.Participants) == 0 {
			continue
		}
		occupants := make([]Occupant, len(r.Participants))
		for i, p := range r.Participants {
			occupants[i] = Occupant{Identity: p.Identity, Name: p.Name}
		}
		out[r.Name] = occupants
	}
	return out
}

// dropLostReads takes out of room whoever the poll found in it who can no longer read its conversation, as a joined
// webhook would have.
func (s *Service) dropLostReads(ctx context.Context, room string, logger *slog.Logger) {
	for _, o := range s.occupancy.room(room) {
		removed, err := s.refuseLostRead(ctx, room, o.Identity)
		if err != nil {
			logger.Warn("voice: check a participant still reads the call's conversation", "conversation_id", room, "error", err)
			continue
		}
		if removed {
			s.occupancy.leave(room, o.Identity)
		}
	}
}
