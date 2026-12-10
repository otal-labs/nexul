package plays

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// agentMention finds the first @Agent in a message and the spaces after it, as chat's own mention parsing would.
var agentMention = regexp.MustCompile(`(?i)(?:^|[^\w.])@agent\b[ \t]*`)

// startNamedPlay starts the ticket play a mention in a ticket's thread names right after @Agent, as the poster through
// the play queue, exactly as assigning it would (ADR 0298); false when it names none, which leaves today's behaviour.
func (r *Runner) startNamedPlay(ctx context.Context, m agent.Mention) bool {
	if m.TicketID == "" || m.WorkspaceID == "" || r.queue == nil {
		return false
	}
	play := r.namedPlay(ctx, m.WorkspaceID, m.UserID, m.Message)
	if play == nil {
		return false
	}
	ctx = identity.WithActor(ctx, identity.Actor{ID: m.UserID})
	wake := fmt.Sprintf("Started by @%s mentioning the Agent in the ticket's thread:\n\n%s", r.login(ctx, m.UserID), strings.TrimSpace(m.Message))
	reply := play.Label + " is queued on this ticket as you; it starts when one of your computers can take it."
	if _, err := r.assign(ctx, play.ID, m.TicketID, ViaMention, wake); err != nil {
		reply = play.Label + " didn't start: " + err.Error()
	}
	if err := r.threads.PostSystemMessage(ctx, m.ConversationID, m.UserID, reply); err != nil {
		r.log.Warn("plays: answer a mention that named a play failed", "conversation", m.ConversationID, "error", err)
	}
	return true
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
