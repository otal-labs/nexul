package voice

import (
	"context"
	"log/slog"
	"time"

	"github.com/otal-labs/nexul/internal/livekit"
)

// pollInterval is the reconciliation poll's cadence; the sole presence feed on localhost/dev.
const pollInterval = 30 * time.Second

// RunReconciliation polls LiveKit and corrects occupancy drift until ctx is done.
// ponytail: polls unconditionally, no subscriber-presence gate; live.Hub has no cheap count and volume is negligible.
func (s *Service) RunReconciliation(ctx context.Context, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.reconcileOnce(ctx, logger)
		}
	}
}

func (s *Service) reconcileOnce(ctx context.Context, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	client, err := s.credentials.LiveKit(ctx)
	if err != nil {
		return // no LiveKit connector configured yet; nothing to reconcile
	}
	rooms, err := client.ListRooms(ctx)
	if err != nil {
		logger.Warn("voice occupancy reconciliation poll failed", "error", err)
		return
	}
	// The listing lags on LiveKit Cloud, so a tracked room it leaves out is asked directly before it is dropped.
	listed := make(map[string]bool, len(rooms))
	for _, r := range rooms {
		listed[r.Name] = true
	}
	for room := range s.occupancy.snapshot() {
		if listed[room] {
			continue
		}
		participants, err := client.ListParticipants(ctx, room)
		if err != nil {
			logger.Warn("voice occupancy reconciliation poll failed", "conversation_id", room, "error", err)
			return
		}
		rooms = append(rooms, livekit.Room{Name: room, Participants: participants})
	}
	changed := s.occupancy.reconcile(fromLiveKitRooms(rooms), s.now())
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
