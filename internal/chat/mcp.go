package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type conversationListIn struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace, from workspace_list."`
	Kinds       []Kind `json:"kinds,omitempty" jsonschema:"Only these kinds."`
	mcptool.PageArgs
}

// messageTarget names a conversation directly, or through the doc, ticket, or project interview it belongs to.
type messageTarget struct {
	ConversationID string `json:"conversation_id,omitempty" jsonschema:"A conversation's id, from conversation_list."`
	DocID          string `json:"doc_id,omitempty" jsonschema:"A doc's id, from doc_list, for that doc's thread."`
	TicketID       string `json:"ticket_id,omitempty" jsonschema:"A ticket's id (a UUID, not its key such as REF-102; ticket_get returns the id), for that ticket's thread."`
	ProjectID      string `json:"project_id,omitempty" jsonschema:"A project's id, from project_list, for that project's interview thread."`
}

// ticketKey matches a ticket's human key; chat cannot resolve one, and a missing ticket's thread would list as empty.
var ticketKey = regexp.MustCompile(`(?i)^[a-z][a-z0-9]{1,4}-\d+$`)

type messageListIn struct {
	messageTarget
	Scheduled bool   `json:"scheduled,omitempty" jsonschema:"true lists your own messages scheduled to post there instead, soonest first."`
	Comments  string `json:"comments,omitempty" jsonschema:"open: a doc thread's unresolved comments and replies; all adds resolved."`
	mcptool.PageArgs
}

type messagePostIn struct {
	messageTarget
	WorkspaceID string      `json:"workspace_id,omitempty" jsonschema:"The workspace of the doc, ticket, or project; needed only when its thread does not exist yet."`
	Body        string      `json:"body,omitempty" jsonschema:"The message as markdown, required for a post. @login mentions a member and @Agent starts an agent turn."`
	File        *noteFileIn `json:"file,omitempty" jsonschema:"A markdown file, which makes the post a note; only a ticket's thread takes one. Lasting context on a ticket goes here, since its body is the person's spec."`
	Reaction    *reactionIn `json:"reaction,omitempty" jsonschema:"Reacts to a message instead of posting; leave out the target, body, and file."`
	Queue       bool        `json:"queue,omitempty" jsonschema:"True makes the @Agent turn wait behind the one under way instead of steering into it."`
	ComputerID  string      `json:"computer_id,omitempty" jsonschema:"Runs that turn on this computer, from computer_list."`
	Ask         string      `json:"ask,omitempty" jsonschema:"A member's user id: asks their agent body, answered here once they agree; see ask in message_list."`
	Schedule    *scheduleIn `json:"schedule,omitempty" jsonschema:"Posts the body later instead, once or on a repeat; with id changes one of yours."`
	Anchor      string      `json:"anchor,omitempty" jsonschema:"Comments on this quoted doc text."`
	ReplyTo     string      `json:"reply_to,omitempty" jsonschema:"Replies to this doc comment."`
	DiffLine    string      `json:"diff_line,omitempty" jsonschema:"Comments on a line of the ticket's linked pull request: owner/name#number@head_sha:line:path, with -line for a removed one."`
	Resolve     *resolveIn  `json:"resolve,omitempty" jsonschema:"Resolves a doc comment instead of posting."`
}

type resolveIn struct {
	MessageID string `json:"message_id" jsonschema:"The comment's id."`
	Reopen    bool   `json:"reopen,omitempty" jsonschema:"true reopens it."`
}

type reactionIn struct {
	MessageID string `json:"message_id" jsonschema:"The message's id, from message_list."`
	Emoji     string `json:"emoji" jsonschema:"One emoji, such as 👍."`
	Remove    bool   `json:"remove,omitempty" jsonschema:"true removes your reaction instead of adding it."`
}

type noteFileIn struct {
	NoteID   string `json:"note_id,omitempty" jsonschema:"A note's message id: replaces its file with markdown instead of posting; leave out the target, body, and name."`
	Name     string `json:"name,omitempty" jsonschema:"The new note's file name, such as handoff.md; it always ends in .md."`
	Markdown string `json:"markdown" jsonschema:"The file's content as markdown."`
}

type noteFileResult struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Markdown string `json:"markdown"`
}

type conversationCreateIn struct {
	WorkspaceID string   `json:"workspace_id" jsonschema:"The workspace it belongs to, from workspace_list."`
	Name        string   `json:"name" jsonschema:"The channel's name, without the leading #."`
	Voice       bool     `json:"voice,omitempty" jsonschema:"true makes a voice channel."`
	Private     bool     `json:"private,omitempty" jsonschema:"true shows it only to you and member_ids."`
	MemberIDs   []string `json:"member_ids,omitempty" jsonschema:"With private true: the user ids of the other members, from mention_search."`
}

type conversationUpdateIn struct {
	ID              string   `json:"id" jsonschema:"The channel id, from conversation_list."`
	Name            string   `json:"name,omitempty" jsonschema:"The new name, without the leading #."`
	Private         *bool    `json:"private,omitempty" jsonschema:"true makes it private; false makes it public and opens its history to the whole workspace."`
	MemberIDs       []string `json:"member_ids,omitempty" jsonschema:"With private true: the user ids, besides you, who stay in the channel; everyone else loses it. mention_search finds a person's user id."`
	AddMemberIDs    []string `json:"add_member_ids,omitempty" jsonschema:"User ids of workspace members to add to a private channel."`
	RemoveMemberIDs []string `json:"remove_member_ids,omitempty" jsonschema:"User ids to remove from a private channel; your own id leaves it."`
}

type conversationDeleteIn struct {
	ID string `json:"id" jsonschema:"The channel id, from conversation_list."`
}

type conversationResult struct {
	ID             string    `json:"id"`
	Kind           Kind      `json:"kind"`
	Name           string    `json:"name,omitempty"`
	TicketID       string    `json:"ticket_id,omitempty"`
	DocID          string    `json:"doc_id,omitempty"`
	DocTitle       string    `json:"doc_title,omitempty"`
	ProjectID      string    `json:"project_id,omitempty"`
	ParticipantIDs []string  `json:"participant_ids,omitempty"`
	Private        bool      `json:"private"`
	MemberIDs      []string  `json:"member_ids,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type messageResult struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	AuthorID       string     `json:"author_id"`
	AuthorKind     AuthorKind `json:"author_kind"`
	Body           string     `json:"body"`
	Mentions       []Mention  `json:"mentions,omitempty"`
	// File is a note's markdown file; only a note carries one.
	File      *noteFileResult `json:"file,omitempty"`
	EditedAt  *time.Time      `json:"edited_at,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	Reactions []Reaction      `json:"reactions,omitempty"`
	// Handoffs leave out each hand-off's steps, which would crowd an agent's context.
	Handoffs []handoffSummary `json:"handoffs,omitempty"`
	Via      string           `json:"via,omitempty"`
	// Anchor, ReplyTo and ResolvedAt mark a doc comment, a reply to one, and a resolved one.
	Anchor     string     `json:"anchor,omitempty"`
	DiffLine   *DiffLine  `json:"diff_line,omitempty"`
	ReplyTo    string     `json:"reply_to,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
	Ask        *Ask       `json:"ask,omitempty"`
	// TicketKey and TicketTitle name the ticket made from the message, when the caller reads it.
	TicketKey   string `json:"ticket_key,omitempty"`
	TicketTitle string `json:"ticket_title,omitempty"`
}

// maxSummaryReply keeps the 20 hand-off summaries of one reply under 10,000 tokens.
const maxSummaryReply = 1 << 10

type handoffSummary struct {
	ID        string `json:"id"`
	Driver    string `json:"driver"`
	Model     string `json:"model"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Reply     string `json:"reply"`
	StepCount int    `json:"step_count"`
}

// MCPTools returns the chat tools; each acts as the caller the identity context carries.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{conversationListTool(s), conversationCreateTool(s), conversationUpdateTool(s), conversationDeleteTool(s), messageListTool(s), messagePostTool(s)}
}

func conversationListTool(s *Service) mcptool.Tool {
	return mcptool.New("conversation_list", "List conversations",
		"Lists your conversations in a workspace: every public channel and the private channels you are in, the threads you take part in, "+
			"and your direct messages, each shown in every workspace all its people belong to. "+
			"Use it to find a conversation's id for message_list or message_post; a doc's, ticket's, or project interview's thread "+
			"can also be reached by doc_id, ticket_id, or project_id alone. "+
			"Each item has its kind (channel, dm, ticket_thread, doc_thread, interview_thread, voice_channel) and a private channel's member_ids.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in conversationListIn) (any, error) {
			caller, err := callerID(ctx)
			if err != nil {
				return nil, err
			}
			cs, total, err := s.PageConversations(ctx, in.WorkspaceID, caller, in.Window(), in.Kinds...)
			if err != nil {
				return nil, err
			}
			out := make([]conversationResult, 0, len(cs))
			for _, c := range cs {
				out = append(out, toConversationResult(c))
			}
			return mcptool.PageOf(out, total, in.Window()), nil
		})
}

func conversationCreateTool(s *Service) mcptool.Tool {
	return mcptool.New("conversation_create", "Create channel",
		"Creates a channel or voice channel in a workspace, public to its people or private to you and member_ids. "+
			"A doc's, ticket's, or project interview's thread needs no create: message_post starts it. "+
			"Returns the channel with its id, which botwebhook_create and message_post take.",
		mcptool.Hints{Additive: true, Local: true},
		func(ctx context.Context, in conversationCreateIn) (any, error) {
			caller, err := callerID(ctx)
			if err != nil {
				return nil, err
			}
			if len(in.MemberIDs) > 0 && !in.Private {
				return nil, fmt.Errorf("%w: member_ids names who else is in a private channel; everyone in the workspace sees a public one", apperrs.ErrInvalid)
			}
			kind, public := KindChannel, s.CreateChannel
			if in.Voice {
				kind, public = KindVoiceChannel, s.CreateVoiceChannel
			}
			var c *Conversation
			if in.Private {
				c, err = s.CreatePrivateChannel(ctx, in.WorkspaceID, caller, in.Name, kind, in.MemberIDs)
			} else {
				c, err = public(ctx, in.WorkspaceID, caller, in.Name)
			}
			if err != nil {
				return nil, err
			}
			return toConversationResult(c), nil
		})
}

func conversationUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("conversation_update", "Update channel",
		"Renames a channel or voice channel, makes it private or public, and adds or removes a private channel's members; "+
			"direct messages and doc, ticket, or interview threads have none of these to change. "+
			"Going private keeps you and member_ids and everyone else loses the channel. "+
			"Anyone in a private channel may add workspace members; removing yourself leaves it. "+
			"The changes apply in the order name, private, add, remove, and an error says which applied.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in conversationUpdateIn) (any, error) {
			if len(in.MemberIDs) > 0 && (in.Private == nil || !*in.Private) {
				return nil, fmt.Errorf("%w: member_ids names who stays when private is true; add_member_ids adds people to a private channel", apperrs.ErrInvalid)
			}
			c, err := s.GetConversation(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			steps := []struct {
				field string
				set   bool
				apply func() (*Conversation, error)
			}{
				{"name", in.Name != "", func() (*Conversation, error) { return s.RenameChannel(ctx, in.ID, in.Name) }},
				{"private", in.Private != nil, func() (*Conversation, error) { return s.SetChannelPrivate(ctx, in.ID, *in.Private, in.MemberIDs) }},
				{"add_member_ids", len(in.AddMemberIDs) > 0, func() (*Conversation, error) { return s.AddChannelMembers(ctx, in.ID, in.AddMemberIDs) }},
				{"remove_member_ids", len(in.RemoveMemberIDs) > 0, func() (*Conversation, error) { return s.RemoveChannelMembers(ctx, in.ID, in.RemoveMemberIDs) }},
			}
			var applied []string
			for _, step := range steps {
				if !step.set {
					continue
				}
				next, err := step.apply()
				if err != nil && len(applied) > 0 {
					return nil, fmt.Errorf("%w (already applied: %s)", err, strings.Join(applied, ", "))
				}
				if err != nil {
					return nil, err
				}
				c, applied = next, append(applied, step.field)
			}
			return toConversationResult(c), nil
		})
}

func conversationDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("conversation_delete", "Delete channel",
		"Deletes a channel or voice channel and every message in it, for good; a voice channel's call ends for everyone in it. "+
			"Direct messages and doc, ticket, or interview threads are not deleted here. "+
			"Returns the deleted id.",
		mcptool.Hints{Idempotent: true},
		func(ctx context.Context, in conversationDeleteIn) (any, error) {
			c, err := s.DeleteChannel(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": c.ID, "deleted": true}, nil
		})
}

func toConversationResult(c *Conversation) conversationResult {
	out := conversationResult{
		ID: c.ID, Kind: c.Kind, Name: c.Name, TicketID: c.TicketID, DocID: c.DocID, DocTitle: c.DocTitle, ProjectID: c.ProjectID,
		Private: c.Private, UpdatedAt: c.UpdatedAt,
	}
	if c.Private {
		out.MemberIDs = c.ParticipantIDs
		return out
	}
	out.ParticipantIDs = c.ParticipantIDs
	return out
}

func messageListTool(s *Service) mcptool.Tool {
	return mcptool.New("message_list", "List messages",
		"Lists a conversation's messages newest first, so the first page is the latest; a message posted meanwhile moves the older pages back by one. "+
			"Name the conversation by conversation_id, or by exactly one of doc_id, ticket_id, or project_id for that doc's, ticket's, "+
			"or project interview's thread; a thread nobody has started yet lists as empty and is not created. "+
			"A note carries its markdown file in file, and an Agent reply that handed off work carries handoffs: each helper's provider, model, title, state and the first 1 KiB of its final reply. "+
			"Reply with message_post.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in messageListIn) (any, error) {
			caller, err := callerID(ctx)
			if err != nil {
				return nil, err
			}
			id, err := existingConversation(ctx, s, in.messageTarget, caller)
			if errors.Is(err, apperrs.ErrNotFound) && in.ConversationID == "" {
				return mcptool.PageOf([]messageResult{}, 0, in.Window()), nil
			}
			if err != nil {
				return nil, err
			}
			if in.Scheduled {
				return listScheduled(ctx, s, in, id, caller)
			}
			if in.Comments != "" {
				return listComments(ctx, s, in, id, caller)
			}
			ms, total, err := s.PageMessages(ctx, id, caller, in.Window())
			if err != nil {
				return nil, err
			}
			files, err := s.NoteFiles(ctx, ms)
			if err != nil {
				return nil, err
			}
			out := make([]messageResult, 0, len(ms))
			for _, m := range ms {
				out = append(out, toMessageResult(m, files[m.AttachmentID], caller))
			}
			return mcptool.PageOf(out, total, in.Window()), nil
		}).With(
		mcptool.Only("scheduled", "conversation_id", "doc_id", "ticket_id", "project_id"),
		mcptool.Only("comments", "conversation_id", "doc_id", "ticket_id", "project_id"),
	)
}

func messagePostTool(s *Service) mcptool.Tool {
	return mcptool.New("message_post", "Post message",
		"Posts a markdown message as you to a conversation, or to a doc's, ticket's, or project interview's thread, "+
			"starting that thread if it does not exist yet (which needs workspace_id). "+
			"Name the target as in message_list. "+
			"Mentioning @Agent starts an agent turn on your own paired computer; while another is under way on the thread, the message steers into it unless queue is set. "+
			"With file, the post is a note on a ticket's thread: it shows as the Agent on your behalf and starts no turn. "+
			"With file.note_id it replaces that note's file instead; unsaved typing in it is dropped. "+
			"With reaction it adds or removes your emoji on a message instead. "+
			"With schedule it posts later as you, if you may still post there; only you see it until then. "+
			"Returns the posted, replaced, or reacted-to message and its conversation_id.",
		mcptool.Hints{},
		func(ctx context.Context, in messagePostIn) (any, error) {
			caller, err := callerID(ctx)
			if err != nil {
				return nil, err
			}
			if in.Schedule != nil {
				return schedule(ctx, s, in, caller)
			}
			if in.File != nil && in.File.NoteID != "" {
				return replaceNote(ctx, s, in, caller)
			}
			if in.Reaction != nil {
				return react(ctx, s, in, caller)
			}
			if in.Resolve != nil {
				return resolve(ctx, s, in, caller)
			}
			id, err := threadFor(ctx, s, in.messageTarget, in.WorkspaceID, caller)
			if err != nil {
				return nil, err
			}
			return postTo(ctx, s, id, in, caller)
		}).With(
		mcptool.Only("ask", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body"),
		mcptool.Only("file", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body"),
		mcptool.Only("anchor", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body", "reply_to"),
		mcptool.Only("reply_to", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body", "anchor"),
		mcptool.Only("diff_line", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body", "queue", "computer_id"),
		mcptool.Only("schedule", "conversation_id", "doc_id", "ticket_id", "project_id", "workspace_id", "body"),
		mcptool.Only("reaction"),
		mcptool.Only("resolve"),
	)
}

// postTo is message_post's post into conversation id: an ask, a doc comment, a note, or a plain message.
func postTo(ctx context.Context, s *Service, id string, in messagePostIn, caller string) (any, error) {
	if in.Ask != "" {
		m, err := s.AskAgent(ctx, id, caller, in.Ask, in.Body)
		if err != nil {
			return nil, err
		}
		return toMessageResult(m, nil, caller), nil
	}
	if in.Anchor != "" || in.ReplyTo != "" {
		m, err := s.PostComment(ctx, Comment{ConversationID: id, AuthorID: caller, Body: in.Body, Anchor: in.Anchor, ReplyTo: in.ReplyTo})
		if err != nil {
			return nil, err
		}
		return toMessageResult(m, nil, caller), nil
	}
	if in.DiffLine != "" {
		line, err := parseDiffLine(in.DiffLine)
		if err != nil {
			return nil, err
		}
		m, err := s.PostLineComment(ctx, id, caller, in.Body, line, AgentTurn{Queue: in.Queue, ComputerID: in.ComputerID})
		if err != nil {
			return nil, err
		}
		return toMessageResult(m, nil, caller), nil
	}
	if in.File == nil {
		m, err := s.PostMessageFor(ctx, id, caller, in.Body, AgentTurn{Queue: in.Queue, ComputerID: in.ComputerID})
		if err != nil {
			return nil, err
		}
		return toMessageResult(m, nil, caller), nil
	}
	m, file, err := s.PostNote(ctx, id, caller, in.Body, NoteFileInput{Name: in.File.Name, Markdown: in.File.Markdown})
	if err != nil {
		return nil, err
	}
	return toMessageResult(m, file, caller), nil
}

// replaceNote is message_post with file.note_id: the note's file changes, its message does not.
func replaceNote(ctx context.Context, s *Service, in messagePostIn, caller string) (any, error) {
	if in.Body != "" || in.File.Name != "" || in.messageTarget != (messageTarget{}) {
		return nil, fmt.Errorf("%w: with file.note_id, pass only file.markdown; a note's message, name, and thread stay as they are", apperrs.ErrInvalid)
	}
	m, file, err := s.ReplaceNote(ctx, in.File.NoteID, caller, in.File.Markdown)
	if err != nil {
		return nil, err
	}
	return toMessageResult(m, file, caller), nil
}

// react is message_post with reaction: the message gains or loses the caller's emoji, and nothing is posted.
func react(ctx context.Context, s *Service, in messagePostIn, caller string) (any, error) {
	if in.Body != "" || in.File != nil || in.messageTarget != (messageTarget{}) {
		return nil, fmt.Errorf("%w: with reaction, pass only reaction; the message already has its conversation", apperrs.ErrInvalid)
	}
	m, err := s.React(ctx, in.Reaction.MessageID, caller, in.Reaction.Emoji, !in.Reaction.Remove)
	if err != nil {
		return nil, err
	}
	return toMessageResult(m, nil, caller), nil
}

// resolve is message_post with resolve: the comment is resolved or reopened, and nothing is posted.
func resolve(ctx context.Context, s *Service, in messagePostIn, caller string) (any, error) {
	if in.Body != "" || in.File != nil || in.messageTarget != (messageTarget{}) {
		return nil, fmt.Errorf("%w: with resolve, pass only resolve; the comment already has its thread", apperrs.ErrInvalid)
	}
	m, err := s.ResolveComment(ctx, in.Resolve.MessageID, caller, !in.Resolve.Reopen)
	if err != nil {
		return nil, err
	}
	return toMessageResult(m, nil, caller), nil
}

// listComments is message_list with comments: one page of a doc thread's comments with their anchors, oldest first.
func listComments(ctx context.Context, s *Service, in messageListIn, id, caller string) (any, error) {
	if in.Comments != "open" && in.Comments != "all" {
		return nil, fmt.Errorf("%w: comments is open or all", apperrs.ErrInvalid)
	}
	ms, total, err := s.ListDocComments(ctx, id, caller, in.Comments == "open", in.Window())
	if err != nil {
		return nil, err
	}
	out := make([]messageResult, 0, len(ms))
	for _, m := range ms {
		out = append(out, toMessageResult(m, nil, caller))
	}
	return mcptool.PageOf(out, total, in.Window()), nil
}

// target returns the thread kind and id named, an empty kind for a conversation id, or ErrInvalid unless exactly one is set.
func (t messageTarget) target() (Kind, string, error) {
	var kind Kind
	var id string
	set := 0
	for _, c := range []struct {
		kind Kind
		id   string
	}{{"", t.ConversationID}, {KindDocThread, t.DocID}, {KindTicketThread, t.TicketID}, {KindInterviewThread, t.ProjectID}} {
		if c.id != "" {
			kind, id = c.kind, c.id
			set++
		}
	}
	if set != 1 {
		return "", "", fmt.Errorf("%w: pass exactly one of conversation_id, doc_id, ticket_id, or project_id (the project's interview thread)", apperrs.ErrInvalid)
	}
	if kind == KindTicketThread && ticketKey.MatchString(id) {
		return "", "", fmt.Errorf("%w: ticket_id takes the ticket's id, not its key %s; ticket_get returns the id", apperrs.ErrInvalid, id)
	}
	return kind, id, nil
}

// existingConversation resolves a target without creating anything; a thread nobody started is ErrNotFound.
func existingConversation(ctx context.Context, s *Service, t messageTarget, caller string) (string, error) {
	kind, id, err := t.target()
	if err != nil {
		return "", err
	}
	if kind == "" {
		return conversationByID(ctx, s, id)
	}
	c, err := s.ExistingThread(ctx, kind, id, caller)
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

// threadFor resolves a target, starting the doc's, ticket's, or interview's thread when it does not exist yet.
func threadFor(ctx context.Context, s *Service, t messageTarget, workspaceID, caller string) (string, error) {
	kind, id, err := t.target()
	if err != nil {
		return "", err
	}
	var c *Conversation
	switch kind {
	case "":
		return conversationByID(ctx, s, id)
	case KindDocThread:
		c, err = s.GetOrCreateDocThread(ctx, workspaceID, id, caller)
	case KindTicketThread:
		c, err = s.GetOrCreateTicketThread(ctx, workspaceID, id, caller)
	default:
		c, err = s.GetOrCreateInterviewThread(ctx, workspaceID, id, caller)
	}
	if err != nil {
		return "", err
	}
	return c.ID, nil
}

func conversationByID(ctx context.Context, s *Service, id string) (string, error) {
	c, err := s.GetConversation(ctx, id)
	if err != nil {
		return "", fmt.Errorf("%w; conversation_list lists the conversations you can see", err)
	}
	return c.ID, nil
}

// toMessageResult is m as reader, the caller, reads it.
func toMessageResult(m *Message, file *NoteFile, reader string) messageResult {
	out := messageResult{
		ID: m.ID, ConversationID: m.ConversationID, AuthorID: m.AuthorID, AuthorKind: m.AuthorKind, Body: m.Body,
		Mentions: m.Mentions, EditedAt: m.EditedAt, CreatedAt: m.CreatedAt, Reactions: m.Reactions, Via: m.Via,
		Anchor: m.Anchor, DiffLine: m.DiffLine, ReplyTo: m.ReplyTo, ResolvedAt: m.ResolvedAt, TicketKey: m.TicketKey, TicketTitle: m.TicketTitle,
	}
	// Mail, imported text and another member's agent's ask reach an agent fenced as a stranger's text (ADR 0253, 0302);
	// the reader's own agent's reply to an ask is named as theirs.
	out.Body = fence.MessageText(string(m.AuthorKind), m.Via, m.Body)
	out.Ask = m.Ask
	if m.Via == ViaAskReply && m.AuthorID == reader {
		out.Body = fence.Asked(fence.AskedOwnReply, m.Body)
	}
	if file != nil {
		out.File = &noteFileResult{ID: file.ID, Name: file.Name, Markdown: file.Markdown}
	}
	for _, h := range m.Handoffs {
		out.Handoffs = append(out.Handoffs, handoffSummary{ID: h.ID, Driver: h.Driver, Model: h.Model, Title: h.Title, State: h.State,
			Reply: limits.CutBytes(h.Reply, maxSummaryReply), StepCount: len(h.Steps)})
	}
	return out
}

// callerID is the authenticated user; an argument never names who reads or posts.
func callerID(ctx context.Context) (string, error) {
	a, ok := identity.ActorFromCtx(ctx)
	if !ok || a.ID == "" {
		return "", fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	return a.ID, nil
}
