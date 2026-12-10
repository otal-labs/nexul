package plays

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/otal-labs/nexul/internal/agent"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// agentMention finds the first @Agent in a message and the spaces after it, as chat's own mention parsing would.
var agentMention = regexp.MustCompile(`(?i)(?:^|[^\w.])@agent\b[ \t]*`)

// startNamedPlay starts the ticket play a mention in a ticket's thread names right after @Agent, as the poster through
// the play queue, exactly as assigning it would (ADR 0298); false when it names none, which leaves today's behaviour.
// Chat keeps @Agent only on a post with its person's whole role, so the poster's id alone is never wider than who posted.
func (r *Runner) startNamedPlay(ctx context.Context, m agent.Mention) bool {
	if m.TicketID == "" || m.WorkspaceID == "" || m.MessageID == "" || r.queue == nil {
		return false
	}
	play := r.namedPlay(ctx, m.WorkspaceID, m.UserID, m.Message)
	if play == nil {
		return false
	}
	// The message's id names its queue row, so a redelivered mention finds it and queues and says nothing again.
	if _, err := r.queue.GetQueueItem(ctx, m.MessageID); err == nil {
		return true
	}
	ctx = identity.WithActor(ctx, identity.Actor{ID: m.UserID})
	wake := fmt.Sprintf("Started by @%s mentioning the Agent in the ticket's thread:\n\n%s", r.login(ctx, m.UserID), strings.TrimSpace(m.Message))
	reply := play.Label + " is queued on this ticket as you; it starts when one of your computers can take it."
	if _, err := r.assign(ctx, m.MessageID, play.ID, m.TicketID, ViaMention, wake); err != nil {
		r.log.Warn("plays: a mention's play didn't start", "conversation", m.ConversationID, "play", play.ID, "error", err)
		reply = play.Label + " didn't start: " + refusalLine(err)
	}
	if err := r.threads.PostSystemMessage(ctx, m.ConversationID, m.UserID, reply); err != nil {
		r.log.Warn("plays: answer a mention that named a play failed", "conversation", m.ConversationID, "error", err)
	}
	return true
}

// refusalLine is a refusal said for people: a refusal's own reason without its kind, and nothing of any other error.
func refusalLine(err error) string {
	for _, kind := range []error{apperrs.ErrConflict, apperrs.ErrForbidden, apperrs.ErrInvalid} {
		prefix := kind.Error() + ": "
		if msg := err.Error(); errors.Is(err, kind) && strings.HasPrefix(msg, prefix) {
			return strings.TrimPrefix(msg, prefix)
		}
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		return "the ticket or the play isn't available to you."
	}
	return "something went wrong; run it from the ticket instead."
}

// namedPlay is the workspace's enabled ticket play userID can see whose label opens the text after @Agent, the longest
// when labels share a start, so "Fix" never shadows "Fix with AI"; nil when none does, so a hidden play's name stays plain.
func (r *Runner) namedPlay(ctx context.Context, workspaceID, userID, message string) *Play {
	loc := agentMention.FindStringIndex(message)
	if loc == nil {
		return nil
	}
	rest := strings.ToLower(message[loc[1]:])
	list, err := r.plays.List(ctx, workspaceID)
	if err != nil {
		r.log.Warn("plays: list the plays a mention may name failed", "workspace", workspaceID, "error", err)
		return nil
	}
	var best *Play
	for _, p := range list {
		label := strings.ToLower(strings.TrimSpace(p.Label))
		if p.Type != TypeTicket || !p.Enabled || label == "" || !strings.HasPrefix(rest, label) || !wordEnds(rest, len(label)) {
			continue
		}
		if (best == nil || len(label) > len(strings.TrimSpace(best.Label))) && r.perm.HasPermission(ctx, userID, workspaceID, permissions.PlaysRead, resourceTypePlay, p.ID) {
			best = p
		}
	}
	return best
}

// wordEnds is whether s ends at i or breaks a word there, so "Fix" doesn't name a play from "Fixture".
func wordEnds(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	c := s[i]
	return c != '_' && c != '-' && (c < 'a' || c > 'z') && (c < '0' || c > '9')
}
