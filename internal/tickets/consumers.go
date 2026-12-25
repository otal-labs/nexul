package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// prEvent is declared consumer-side so tickets stays decoupled from gitprovider (ADR 0017).
type prEvent struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
	PR    prRef  `json:"pr"`
}

type prRef struct {
	Number          int      `json:"number"`
	Title           string   `json:"title"`
	HeadSHA         string   `json:"head_sha"`
	LinkedTicketIDs []string `json:"linked_ticket_ids"`
}

// HandlePRMerged is registered on git.pr_merged; re-evaluates each linked ticket for completion.
func (s *Service) HandlePRMerged(ctx context.Context, ev eventbus.Event) error {
	return s.handlePRState(ctx, ev, PRStateMerged)
}

// HandlePRClosed is registered on git.pr_closed; all-closed-unmerged never finishes a ticket.
func (s *Service) HandlePRClosed(ctx context.Context, ev eventbus.Event) error {
	return s.handlePRState(ctx, ev, PRStateClosed)
}

// HandlePROpened is registered on git.pr_opened: a closed pull request opened again is open on its tickets too.
func (s *Service) HandlePROpened(ctx context.Context, ev eventbus.Event) error {
	e, err := unmarshalPREvent(ev)
	if err != nil {
		return err
	}
	ids, err := s.repo.ListIDsByPR(ctx, e.Owner, e.Repo, e.PR.Number)
	if err != nil {
		return apperrs.Retryable(err)
	}
	links, err := s.repo.ListPRLinksBatch(ctx, ids)
	if err != nil {
		return apperrs.Retryable(err)
	}
	ref := PRRef{Owner: e.Owner, Repo: e.Repo, Number: e.PR.Number}
	closed := func(l PRLink) bool {
		return l.Owner == ref.Owner && l.Repo == ref.Repo && l.Number == ref.Number && l.State == PRStateClosed
	}
	for _, id := range ids {
		if slices.ContainsFunc(links[id], closed) {
			// Asked of the host, since this event may arrive after the close it came before.
			state, _ := s.currentPRState(ctx, ref)
			return s.setPRState(ctx, ref, state)
		}
	}
	return nil
}

func (s *Service) handlePRState(ctx context.Context, ev eventbus.Event, state PRState) error {
	e, err := unmarshalPREvent(ev)
	if err != nil {
		return err
	}
	ref := PRRef{Owner: e.Owner, Repo: e.Repo, Number: e.PR.Number, Title: e.PR.Title, SHA: e.PR.HeadSHA}
	for _, id := range e.PR.LinkedTicketIDs {
		if err := s.repo.LinkPR(ctx, id, ref, state); err != nil {
			return apperrs.Retryable(err)
		}
	}
	return s.setPRState(ctx, ref, state)
}

// setPRState marks a pull request on every ticket it is linked to and holds each to the rule that finishes it.
func (s *Service) setPRState(ctx context.Context, ref PRRef, state PRState) error {
	affected, err := s.repo.MarkPRState(ctx, ref.Owner, ref.Repo, ref.Number, state)
	if err != nil {
		return apperrs.Retryable(err)
	}
	for _, id := range affected {
		if err := s.evaluateCompletion(ctx, id); err != nil {
			return apperrs.Retryable(err)
		}
		// A closed pull request leaves the ticket's evidence and one opened again is back in it, so its open pages read it again.
		t, err := s.repo.GetByID(ctx, id)
		if err != nil {
			return apperrs.Retryable(err)
		}
		if err := s.announceEvidence(ctx, t); err != nil {
			return apperrs.Retryable(err)
		}
	}
	return nil
}

func unmarshalPREvent(ev eventbus.Event) (prEvent, error) {
	var e prEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return prEvent{}, apperrs.Fatal(err)
	}
	if e.Owner == "" || e.Repo == "" || e.PR.Number < 1 {
		return prEvent{}, apperrs.Fatal(fmt.Errorf("git event missing owner, repo, or number"))
	}
	return e, nil
}
