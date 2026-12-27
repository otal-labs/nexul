package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/livekit"
	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/transcripts"
)

// transcriptCalls seats the note taker in a call through the same LiveKit credential voice uses.
type transcriptCalls struct {
	credentials voiceCredentials
	log         *slog.Logger
}

// Join asks LiveKit who is in the room first: the caller must be, and an address netguard refuses never reaches the SDK.
func (c transcriptCalls) Join(ctx context.Context, conversationID, userID string, ev notetaker.Events) (transcripts.Seat, error) {
	client, err := c.credentials.LiveKit(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: calls need a LiveKit connector: %v", apperrs.ErrInvalid, err)
	}
	in, err := client.ListParticipants(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(in, func(p livekit.Participant) bool { return p.Identity == userID }) {
		return nil, fmt.Errorf("%w: only someone in the call can switch its notes on; join it first", apperrs.ErrInvalid)
	}
	seat, err := notetaker.Join(ctx, client, conversationID, ev, c.log)
	if err != nil {
		return nil, err
	}
	return seat, nil
}

// transcriptThreads is chat's own read rule, as the caller.
type transcriptThreads struct{ svc *chat.Service }

func (t transcriptThreads) Reads(ctx context.Context, conversationID string) error {
	_, err := t.svc.GetConversation(ctx, conversationID)
	return err
}

// transcriptLineHandler leaves one line in the call's conversation once its transcript is complete. A meeting's transcript
// is on the meeting instead, since the channel's readers may not open it.
func transcriptLineHandler(chatSvc *chat.Service, links workspaceLinks) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e transcripts.NotesReadyEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", transcripts.TopicNotesReady, err))
		}
		if e.MeetingID != "" || e.Lines == 0 {
			return nil
		}
		c, err := chatSvc.GetConversation(ctx, e.ConversationID)
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		base, err := links.WorkspaceURL(ctx, c.WorkspaceID)
		if err != nil {
			return err
		}
		body := fmt.Sprintf("Call notes ended. The transcript is kept for 90 days: %s/transcripts/%s", base, e.TranscriptID)
		return chatSvc.PostNamesNotice(ctx, e.ConversationID, e.StartedBy, "transcript\x00"+e.TranscriptID, body)
	}
}

// transcriptMeetings reads the calendar as the caller, so a transcript opens to whoever the meeting's call notes open to.
type transcriptMeetings struct {
	calendar *calendar.Service
	chat     *chat.Service
}

func (m transcriptMeetings) OfCall(ctx context.Context, conversationID string) (string, error) {
	c, err := m.chat.GetConversation(ctx, conversationID)
	if err != nil || c.Kind != chat.KindVoiceChannel {
		return "", err
	}
	meeting, err := m.calendar.MeetingOfCall(ctx, c.WorkspaceID, conversationID)
	if err != nil || meeting == nil {
		return "", err
	}
	return meeting.ID, nil
}

func (m transcriptMeetings) AddNotes(ctx context.Context, id, before, text string) (bool, error) {
	return m.calendar.AddCallNotes(ctx, id, before, text)
}

func (m transcriptMeetings) DropNotes(ctx context.Context, id, text string) (bool, error) {
	return m.calendar.DropCallNotes(ctx, id, text)
}

// transcriptSummaries is the workspace's play that summarises calls, run as one turn on a person's own computer.
type transcriptSummaries struct {
	chat    *chat.Service
	plays   *plays.Service
	pairing *pairing.Service
	tickets *storage.TicketsRepo
	docs    *storage.DocsRepo
}

func (t transcriptSummaries) Instructions(ctx context.Context, conversationID string) (string, error) {
	c, err := t.chat.GetConversation(ctx, conversationID)
	if err != nil {
		return "", err
	}
	play, err := t.plays.CallSummaryPlay(ctx, c.WorkspaceID)
	if err != nil {
		return "", err
	}
	return play.Instructions, nil
}

func (t transcriptSummaries) Write(ctx context.Context, userID, conversationID, title, prompt string) (string, error) {
	c, err := t.chat.GetConversation(ctx, conversationID)
	if err != nil {
		return "", err
	}
	projectID, err := t.projectOf(ctx, c)
	if err != nil {
		return "", err
	}
	play, err := t.plays.CallSummaryPlay(ctx, c.WorkspaceID)
	if err != nil {
		return "", err
	}
	turn := pairing.TextTurn{UserID: userID, WorkspaceID: c.WorkspaceID, ProjectID: projectID, Title: title, Prompt: prompt}
	if m := play.Model; m != nil {
		turn.Provider, turn.Model, turn.ModelOptions = m.Provider, m.Model, m.Options
	}
	return t.pairing.RunText(ctx, turn)
}

// projectOf is the project of the thread a huddle was in, whose rules for agents add to the workspace's; "" outside any.
func (t transcriptSummaries) projectOf(ctx context.Context, c *chat.Conversation) (string, error) {
	switch c.Kind {
	case chat.KindTicketThread:
		return fieldOf(ctx, c.TicketID, t.tickets.GetByID, func(ticket *tickets.Ticket) string { return ticket.ProjectID })
	case chat.KindDocThread:
		return fieldOf(ctx, c.DocID, t.docs.GetByID, func(doc *docs.Doc) string { return doc.ProjectID })
	}
	return c.ProjectID, nil
}

func (m transcriptMeetings) Open(ctx context.Context, id string) (transcripts.Meeting, error) {
	meeting, err := m.calendar.Get(ctx, id)
	if err != nil {
		return transcripts.Meeting{}, err
	}
	return transcripts.Meeting{OrganiserID: meeting.OrganiserID, Repeating: meeting.Repeating()}, nil
}
