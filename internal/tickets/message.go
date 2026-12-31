package tickets

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"
)

// MaxMessageFiles caps the files a ticket made from a message copies; any more stay links to the conversation's.
const MaxMessageFiles = 10

// SourceMessages reads a chat message for a ticket made from it and links the two, without importing chat (ADR 0017).
type SourceMessages interface {
	// SourceMessage is the live message, when the caller may read it.
	SourceMessage(ctx context.Context, messageID string) (SourceMessage, error)
	// WorkspaceOf is the workspace a project belongs to.
	WorkspaceOf(ctx context.Context, projectID string) (string, error)
	// CopyFile copies a file of the conversation onto the ticket as the caller and returns the copy's id; not found
	// when the file belongs to anything else.
	CopyFile(ctx context.Context, fileID, conversationID, ticketID string) (string, error)
	// TicketLinked is the event that shows the message's readers its new ticket.
	TicketLinked(ctx context.Context, messageID, ticketID string) (eventbus.OutboxEvent, error)
}

// SourceMessage is what a ticket made from a chat message carries of it.
type SourceMessage struct {
	ID             string
	ConversationID string
	// WorkspaceID is the conversation's workspace, which the ticket's project must share.
	WorkspaceID string
	Body        string
	// Author is markdown naming who wrote it: a person mention, or the name a bot or outside sender showed.
	Author string
	// AuthorID is the person who wrote it, "" when no person did; a ticket made from such a message is a stranger's
	// text (ADR 0262).
	AuthorID string
	// Link is the message's conversation in the web app.
	Link string
	// TicketID is the ticket already made from it, "" for none.
	TicketID string
	// Via is how it arrived; email marks a mailed post or a reply by email, whose text sits fenced under a note.
	Via string
}

// SetSourceMessages wires the chat message seam; unset, CreateFromMessage refuses.
func (s *Service) SetSourceMessages(m SourceMessages) { s.messages = m }

// MessageTicket asks for a ticket in ProjectID made from a chat message; an empty Title takes the message's first line
// and an empty Body quotes it.
type MessageTicket struct {
	MessageID  string
	ProjectID  string
	Title      string
	Body       string
	TypeID     string
	CategoryID string
	Developer  string
	Tester     string
	ViaMCP     bool
}

var fileRef = regexp.MustCompile(`/api/attachments/([\w-]+)`)

// CreateFromMessage files a chat message as a ticket in a project of its workspace and links the message to it; a
// message that already has a ticket answers that one, joined. The caller must read the message and write tickets in
// the project.
func (s *Service) CreateFromMessage(ctx context.Context, in MessageTicket) (FeedbackResult, error) {
	in.MessageID, in.ProjectID, in.Title = strings.TrimSpace(in.MessageID), strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.Title)
	if in.MessageID == "" || in.ProjectID == "" {
		return FeedbackResult{}, fmt.Errorf("%w: message id and project id are required", apperrs.ErrInvalid)
	}
	if s.messages == nil {
		return FeedbackResult{}, fmt.Errorf("ticket from message %s: chat is not wired", in.MessageID)
	}
	if err := s.require(ctx, in.ProjectID, permissions.TicketsWrite); err != nil {
		return FeedbackResult{}, fmt.Errorf("ticket from message %s: %w", in.MessageID, err)
	}
	// One at a time, so two clicks on a message make one ticket between them.
	s.feedbackMu.Lock()
	defer s.feedbackMu.Unlock()
	m, err := s.messages.SourceMessage(ctx, in.MessageID)
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("ticket from message %s: %w", in.MessageID, err)
	}
	if existing, err := s.messageTicket(ctx, m); existing != nil || err != nil {
		return FeedbackResult{Ticket: existing, Joined: true}, err
	}
	if err := s.checkMessage(ctx, in, m); err != nil {
		return FeedbackResult{}, fmt.Errorf("ticket from message %s: %w", in.MessageID, err)
	}
	created, err := s.fileMessage(ctx, in, m)
	if errors.Is(err, apperrs.ErrConflict) {
		// Someone's automation filed the message first; theirs is the ticket.
		if m, err := s.messages.SourceMessage(ctx, in.MessageID); err == nil && m.TicketID != "" {
			existing, err := s.messageTicket(ctx, m)
			return FeedbackResult{Ticket: existing, Joined: true}, err
		}
	}
	if err != nil {
		return FeedbackResult{}, fmt.Errorf("ticket from message %s: %w", in.MessageID, err)
	}
	return FeedbackResult{Ticket: created}, nil
}

// StrangerWrote reports a ticket whose text a stranger wrote, whose title every prompt fences (ADR 0253, ADR 0262);
// the server's own read, so unchecked.
func (s *Service) StrangerWrote(ctx context.Context, id string) (bool, error) {
	stranger, err := s.StrangerWritten(ctx, []string{id})
	return stranger[id], err
}

// StrangerWritten names which of the tickets ids name StrangerWrote reports.
func (s *Service) StrangerWritten(ctx context.Context, ids []string) (map[string]bool, error) {
	return s.repo.StrangerWritten(ctx, ids)
}

// checkMessage refuses a message with no text, and a project outside the message's workspace, whose readers the
// conversation was never shown to.
func (s *Service) checkMessage(ctx context.Context, in MessageTicket, m SourceMessage) error {
	if strings.TrimSpace(m.Body) == "" {
		return fmt.Errorf("%w: message %s has no text to file", apperrs.ErrInvalid, m.ID)
	}
	ws, err := s.messages.WorkspaceOf(ctx, in.ProjectID)
	if err != nil {
		return err
	}
	if ws != m.WorkspaceID {
		return fmt.Errorf("%w: project %s is not in the message's workspace", apperrs.ErrInvalid, in.ProjectID)
	}
	return nil
}

// messageTicket is the ticket already made from m; nil when it has none or that ticket was deleted.
func (s *Service) messageTicket(ctx context.Context, m SourceMessage) (*Ticket, error) {
	if m.TicketID == "" {
		return nil, nil
	}
	if _, err := s.repo.GetByID(ctx, m.TicketID); errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	t, err := s.load(ctx, m.TicketID, permissions.TicketsRead)
	if permissions.Refused(err) {
		return nil, fmt.Errorf("%w: message %s already has a ticket in a project you cannot read", apperrs.ErrConflict, m.ID)
	}
	if err != nil {
		return nil, fmt.Errorf("ticket of message %s: %w", m.ID, err)
	}
	return t, nil
}

// fileMessage files the ticket linked to the message and gives it its files; a copy that fails takes the ticket and its
// link back out, so a retry files it whole.
func (s *Service) fileMessage(ctx context.Context, in MessageTicket, m SourceMessage) (*Ticket, error) {
	typeID, err := s.typeOrDefault(ctx, in.ProjectID, in.TypeID)
	if err != nil {
		return nil, err
	}
	bug, err := s.isBug(ctx, typeID)
	if err != nil {
		return nil, err
	}
	title := in.Title
	if title == "" {
		title = firstLine(messageText(m))
	}
	// The message's own mentions are not told, since a stranger's post could name anyone; only its author and people the filer added are.
	mentioned := []string{}
	if m.AuthorID != "" {
		mentioned = []string{m.AuthorID}
	}
	body := messageMarkdown(m)
	if strings.TrimSpace(in.Body) != "" {
		body = withSource(in.Body, m)
		for _, id := range richtext.AddedPersonMentions(m.Body, in.Body) {
			if id != m.AuthorID {
				mentioned = append(mentioned, id)
			}
		}
	}
	t, err := s.Create(ctx, in.ProjectID, title, body, "", in.Developer, CreateOptions{
		TypeID: typeID, CategoryID: in.CategoryID, Tester: in.Tester, ViaMCP: in.ViaMCP, OriginUnknown: bug, Quiet: m.AuthorID == "", Mentioned: mentioned, FromMessage: m.ID,
	})
	if err != nil {
		return nil, err
	}
	if err := s.copyFiles(ctx, t, m); err != nil {
		return nil, s.discard(ctx, t, err)
	}
	return t, nil
}

// discard deletes a ticket its filing could not finish, even once the request is gone, and returns cause.
func (s *Service) discard(ctx context.Context, t *Ticket, cause error) error {
	ctx = context.WithoutCancel(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDeleted, Payload: DeletedEvent{ID: t.ID, Title: t.Title, ProjectID: t.ProjectID}}
	if err := s.repo.Delete(ctx, t.ID, unblockedEvents(t.ID, UnblockedByBlockerDeleted, ActorOf(ctx)), evt); err != nil {
		return errors.Join(cause, fmt.Errorf("discard ticket %s: %w", t.ID, err))
	}
	return cause
}

// copyFiles gives the ticket its own copy of the first MaxMessageFiles files of the message's conversation its body
// links, so ticket readers who cannot read the conversation can open them; links to anything else stay as they are.
func (s *Service) copyFiles(ctx context.Context, t *Ticket, m SourceMessage) error {
	copies, seen := map[string]string{}, map[string]bool{}
	for _, ref := range fileRef.FindAllStringSubmatch(t.Body, -1) {
		if seen[ref[1]] || len(copies) == MaxMessageFiles {
			continue
		}
		seen[ref[1]] = true
		copyID, err := s.messages.CopyFile(ctx, ref[1], m.ConversationID, t.ID)
		if permissions.Refused(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("copy file %s: %w", ref[1], err)
		}
		copies[ref[1]] = copyID
	}
	if len(copies) == 0 {
		return nil
	}
	body := fileRef.ReplaceAllStringFunc(t.Body, func(ref string) string {
		if copyID, ok := copies[strings.TrimPrefix(ref, "/api/attachments/")]; ok {
			return "/api/attachments/" + copyID
		}
		return ref
	})
	if err := s.repo.UpdateTicket(ctx, t.ID, nil, &body, SaveGuard{}, nil, nil, nil); err != nil {
		return err
	}
	t.Body = body
	t.Revision++
	return nil
}

// messageText is what a message says: for mail, the fenced text under the note that nobody checked its sender, with the
// zero-width spaces that kept its links and fences from forming taken back out.
func messageText(m SourceMessage) string {
	if m.Via != "email" {
		return m.Body
	}
	_, text, ok := strings.Cut(m.Body, "```text\n")
	if !ok {
		return m.Body
	}
	text, _, _ = strings.Cut(text, "\n```")
	return strings.ReplaceAll(text, "\u200b", "")
}

// titleMarkup is the markdown a title drops, keeping its words; client-core/messageTicket.ts has the same list.
var titleMarkup = []struct {
	markup *regexp.Regexp
	words  string
}{
	{regexp.MustCompile(`^(?:#{1,6}|>|[-*+]) +`), ""},
	{regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`), "$1"},
	{regexp.MustCompile("`([^`]+)`"), "$1"},
	{regexp.MustCompile(`\*\*([^*]+)\*\*`), "$1"},
	{regexp.MustCompile(`~~([^~]+)~~`), "$1"},
	{regexp.MustCompile(`(^|[^\w*])\*([^ *](?:[^*]*[^ *])?)\*`), "$1$2"},
}

func plainLine(line string) string {
	plain := line
	for _, m := range titleMarkup {
		plain = m.markup.ReplaceAllString(plain, m.words)
	}
	return cmp.Or(strings.TrimSpace(plain), line)
}

func firstLine(body string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(body), "\n")
	line = plainLine(strings.TrimSpace(line))
	if utf8.RuneCountInString(line) > feedbackTitleLen {
		line = string([]rune(line)[:feedbackTitleLen-1]) + "…"
	}
	return line
}

// messageMarkdown quotes the message and says who wrote it and where, so the ticket keeps its author and way back.
func messageMarkdown(m SourceMessage) string {
	quote := "> " + strings.ReplaceAll(strings.TrimSpace(m.Body), "\n", "\n> ")
	// Quoting makes a long message longer.
	quote, _ = richtext.Fit(quote)
	return quote + "\n\n" + m.source()
}

func (m SourceMessage) source() string {
	return "From " + m.Author + " in [chat](" + m.Link + ")."
}

// withSource ends the filer's own text, markdown or the editor's, with who wrote the message and where.
func withSource(body string, m SourceMessage) string {
	doc, err := richtext.UnmarshalJSON(body)
	if err != nil {
		return strings.TrimSpace(body) + "\n\n" + m.source()
	}
	doc.Content = append(doc.Content, richtext.MarkdownToDoc(m.source()).Content...)
	return richtext.MarshalJSON(doc)
}
