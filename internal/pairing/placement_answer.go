package pairing

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
)

// maxPlacementAnswers bounds what a project page asks about in one read, one per distinct needs and model its plays name.
const maxPlacementAnswers = 20

// PlacementAsk is what a play asks of a computer: the labels it needs and its own model, empty for none (ADR 0609).
type PlacementAsk struct {
	Needs    []string
	Provider string
	Model    string
}

// PlacementAnswer is where a run in a project needing Needs would land now, or the refusal and every computer it
// passed over; it is read from stored facts and asks no computer (spec decision 7).
type PlacementAnswer struct {
	Needs      []string   `json:"needs"`
	ComputerID string     `json:"computer_id,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	PassedOver []PassOver `json:"passed_over"`
}

// PlacementAnswers answers, for userID's runs in projectID, where each ask would land now; no ask asks once for a play
// that needs nothing.
func (s *Service) PlacementAnswers(ctx context.Context, userID, projectID string, asks []PlacementAsk) ([]PlacementAnswer, error) {
	if len(asks) == 0 {
		asks = []PlacementAsk{{}}
	}
	if len(asks) > maxPlacementAnswers {
		return nil, fmt.Errorf("%w: ask about at most %d sets of needs at once", apperrs.ErrInvalid, maxPlacementAnswers)
	}
	out := make([]PlacementAnswer, 0, len(asks))
	for _, ask := range asks {
		needs, err := labels.Normalize(ask.Needs)
		if err != nil {
			return nil, err
		}
		ask.Needs = needs
		answer, err := s.placementAnswer(ctx, userID, projectID, ask)
		if err != nil {
			return nil, err
		}
		out = append(out, answer)
	}
	return out, nil
}

func (s *Service) placementAnswer(ctx context.Context, userID, projectID string, ask PlacementAsk) (PlacementAnswer, error) {
	answer := PlacementAnswer{Needs: ask.Needs, PassedOver: []PassOver{}}
	target, err := s.PreviewRun(ctx, RunRequest{UserID: userID, ProjectID: projectID, Needs: ask.Needs, Provider: ask.Provider, Model: ask.Model, Room: RoomPreferred, Person: true})
	var nc *NotConfiguredError
	if errors.As(err, &nc) {
		answer.Reason = string(nc.Reason)
		answer.PassedOver = append(answer.PassedOver, nc.PassedOver...)
		return answer, nil
	}
	if err != nil {
		return PlacementAnswer{}, err
	}
	answer.ComputerID = target.Computer.ID
	answer.PassedOver = append(answer.PassedOver, target.PassedOver...)
	return answer, nil
}
