package attachments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// MaxSize caps one upload; ponytail: bytes live in SQLite, move to object storage before raising this.
const MaxSize = 10 << 20

const maxNameLen = 255

// What a scoped token must hold for a file in a conversation, which no other permission names.
const (
	filesRead   permissions.Action = "attachments:read"
	filesWrite  permissions.Action = "attachments:write"
	filesDelete permissions.Action = "attachments:delete"
)

// AccessChecker lets attachments check inherited doc read/edit bits.
type AccessChecker interface {
	Can(ctx context.Context, userID, docID string, action permissions.Action) (bool, error)
}

// MemoryAccessChecker lets attachments check the memories domain's permission bits for memory-owned files
// (ADR 0017: attachments never imports memories); memoryID resolves to its project on the other side of the gate.
type MemoryAccessChecker interface {
	Can(ctx context.Context, userID, memoryID string, action permissions.Action) (bool, error)
}

// ConversationReader checks a conversation-owned file through reading the conversation (ADR 0098), and names the
// files that are notes', which go only with their message (ADR 0108).
type ConversationReader interface {
	RequireRead(ctx context.Context, conversationID string) error
	// RequireFileManager lets whoever manages the conversation's bots remove a file the server stored there for no person.
	RequireFileManager(ctx context.Context, conversationID string) error
	IsNoteFile(ctx context.Context, conversationID, attachmentID string) (bool, error)
}

// TicketAccess lets attachments check a ticket's own bits, in its project, for ticket-owned files (ADR 0017).
type TicketAccess interface {
	RequireTicket(ctx context.Context, ticketID string, action permissions.Action) error
}

// Service runs permission checks so HTTP and any later MCP adapter inherit them (ADR 0019).
type Service struct {
	repo          Repo
	access        AccessChecker
	memoryAccess  MemoryAccessChecker
	conversations ConversationReader
	tickets       TicketAccess
	now           func() time.Time
}

// SetConversations wires the conversation read check; unset, a conversation's files are refused.
func (s *Service) SetConversations(c ConversationReader) { s.conversations = c }

// SetTicketAccess wires the ticket check; unset, a ticket's files are refused.
func (s *Service) SetTicketAccess(t TicketAccess) { s.tickets = t }

// NewService wires the attachments use-cases over the given repo, doc access checker, and memory access checker.
func NewService(repo Repo, access AccessChecker, memoryAccess MemoryAccessChecker) *Service {
	return &Service{repo: repo, access: access, memoryAccess: memoryAccess, now: time.Now}
}

// Upload sniffs content type from the bytes, never trusting the client-provided type.
func (s *Service) Upload(ctx context.Context, owner Owner, name string, data []byte) (*Attachment, error) {
	actor, err := s.requireOwner(ctx, owner, permissions.DocsWrite, permissions.MemoriesWrite, filesWrite)
	if err != nil {
		return nil, err
	}
	return s.store(ctx, owner, actor.ID, name, data)
}

// Attach stores a file on a ticket for the server's own intake, such as a received mail; a person's call is refused.
func (s *Service) Attach(ctx context.Context, ticketID, name string, data []byte) (*Attachment, error) {
	if err := permissions.Ungated(ctx); err != nil {
		return nil, err
	}
	return s.store(ctx, Owner{TicketID: ticketID}, "", name, data)
}

// requireRemover lets a conversation's file go by its uploader's hand, or a mailed file, which no person uploaded, by
// whoever manages the conversation's bots.
func (s *Service) requireRemover(ctx context.Context, a *Attachment, actorID string) error {
	if a.ConversationID == "" || a.UploadedBy == actorID {
		return nil
	}
	if a.UploadedBy == "" && s.conversations != nil {
		return s.conversations.RequireFileManager(ctx, a.ConversationID)
	}
	return fmt.Errorf("%w: only the uploader may delete this file", apperrs.ErrForbidden)
}

// MailedFilesSince is how many bytes the server stored in a conversation for no person since then, for mail's daily cap.
func (s *Service) MailedFilesSince(ctx context.Context, conversationID string, since time.Time) (int64, error) {
	if err := permissions.Ungated(ctx); err != nil {
		return 0, err
	}
	return s.repo.ServerFilesSince(ctx, conversationID, since)
}

// AttachToConversation stores a file in a conversation for the server's own intake, such as mail to a channel's address.
func (s *Service) AttachToConversation(ctx context.Context, conversationID, name string, data []byte) (*Attachment, error) {
	if err := permissions.Ungated(ctx); err != nil {
		return nil, err
	}
	return s.store(ctx, Owner{ConversationID: conversationID}, "", name, data)
}

func (s *Service) store(ctx context.Context, owner Owner, uploadedBy, name string, data []byte) (*Attachment, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: file is empty", apperrs.ErrInvalid)
	}
	if len(data) > MaxSize {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", apperrs.ErrInvalid, MaxSize)
	}
	a := &Attachment{
		ID:             ids.New(),
		DocID:          owner.DocID,
		TicketID:       owner.TicketID,
		ConversationID: owner.ConversationID,
		MemoryID:       owner.MemoryID,
		Name:           cleanName(name),
		ContentType:    http.DetectContentType(data),
		Size:           int64(len(data)),
		UploadedBy:     uploadedBy,
		CreatedAt:      s.now().UTC(),
		Data:           data,
	}
	if err := s.repo.Create(ctx, a, events(TopicAdded, a, uploadedBy)...); err != nil {
		// The owner columns are FKs, so an unknown doc/ticket/conversation/memory surfaces as a constraint failure.
		if errors.Is(err, apperrs.ErrConflict) {
			return nil, fmt.Errorf("%w: doc, ticket, conversation, or memory does not exist", apperrs.ErrNotFound)
		}
		return nil, fmt.Errorf("create attachment: %w", err)
	}
	return a, nil
}

// Get returns an attachment with its bytes; requires read on the owning doc or memory.
func (s *Service) Get(ctx context.Context, id string) (*Attachment, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	a, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get attachment %s: %w", id, err)
	}
	if _, err := s.requireOwner(ctx, a.Owner(), permissions.DocsRead, permissions.MemoriesRead, filesRead); err != nil {
		return nil, err
	}
	return a, nil
}

// List returns an owner's attachments without bytes; requires read on the owning doc or memory.
func (s *Service) List(ctx context.Context, owner Owner) ([]*Attachment, error) {
	if _, err := s.requireOwner(ctx, owner, permissions.DocsRead, permissions.MemoriesRead, filesRead); err != nil {
		return nil, err
	}
	as, err := s.repo.ListByOwner(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list attachments: %w", err)
	}
	return as, nil
}

// Delete leaves bodies referencing it with a dangling image; a conversation's file goes only by its uploader's hand,
// and a note's file only with its message.
func (s *Service) Delete(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", apperrs.ErrInvalid)
	}
	a, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("delete attachment %s: %w", id, err)
	}
	actor, err := s.requireOwner(ctx, a.Owner(), permissions.DocsWrite, permissions.MemoriesWrite, filesDelete)
	if err != nil {
		return err
	}
	if err := s.refuseNoteFile(ctx, a); err != nil {
		return err
	}
	if err := s.requireRemover(ctx, a, actor.ID); err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id, events(TopicDeleted, a, actor.ID)...); err != nil {
		return fmt.Errorf("delete attachment %s: %w", id, err)
	}
	return nil
}

// requireOwner checks a conversation owner through reading the conversation and a ticket owner in its project.
// docAction gates a doc owner via the per-doc AccessChecker; memoryAction gates a memory owner via the
// MemoryAccessChecker on the memory's project (memories has no per-resource overwrite grid, unlike docs), and fileAction a
// scoped token on a conversation's file.
func (s *Service) requireOwner(ctx context.Context, owner Owner, docAction, memoryAction, fileAction permissions.Action) (identity.Actor, error) {
	actor, ok := identity.ActorFromCtx(ctx)
	if !ok || actor.ID == "" {
		return identity.Actor{}, fmt.Errorf("%w: an authenticated user is required", apperrs.ErrUnauthorized)
	}
	if ownersSet(owner) != 1 {
		return identity.Actor{}, fmt.Errorf("%w: exactly one of doc_id, ticket_id, conversation_id, or memory_id is required", apperrs.ErrInvalid)
	}
	if owner.MemoryID != "" {
		return actor, s.requireMemory(ctx, actor.ID, owner.MemoryID, memoryAction)
	}
	if owner.ConversationID != "" {
		return actor, s.requireConversation(ctx, actor.ID, owner.ConversationID, fileAction)
	}
	if owner.TicketID != "" {
		return actor, s.requireTicket(ctx, owner.TicketID, docAction)
	}
	if owner.DocID == "" {
		return actor, nil
	}
	// Fail closed: a service without a wired access checker must deny, never silently allow.
	if s.access == nil {
		return identity.Actor{}, fmt.Errorf("%w: no %s permission on doc %s", apperrs.ErrForbidden, docAction, owner.DocID)
	}
	allowed, err := s.access.Can(ctx, actor.ID, owner.DocID, docAction)
	if err != nil {
		return identity.Actor{}, fmt.Errorf("check doc %s: %w", owner.DocID, err)
	}
	if allowed {
		return actor, nil
	}
	// A doc they cannot read answers as one that does not exist, so a refusal never tells them a file is there.
	reads, err := s.access.Can(ctx, actor.ID, owner.DocID, permissions.DocsRead)
	if err != nil {
		return identity.Actor{}, fmt.Errorf("check doc %s: %w", owner.DocID, err)
	}
	if !reads {
		return identity.Actor{}, fmt.Errorf("%w: doc %s", apperrs.ErrNotFound, owner.DocID)
	}
	return identity.Actor{}, fmt.Errorf("%w: no %s permission on doc %s", apperrs.ErrForbidden, docAction, owner.DocID)
}

func ownersSet(owner Owner) int {
	set := 0
	for _, id := range []string{owner.DocID, owner.TicketID, owner.ConversationID, owner.MemoryID} {
		if id != "" {
			set++
		}
	}
	return set
}

// requireMemory fails closed: a service without a wired memory access checker must deny, never silently allow.
func (s *Service) requireMemory(ctx context.Context, userID, memoryID string, action permissions.Action) error {
	if s.memoryAccess == nil {
		return fmt.Errorf("%w: no %s permission on memory %s", apperrs.ErrForbidden, action, memoryID)
	}
	allowed, err := s.memoryAccess.Can(ctx, userID, memoryID, action)
	if err != nil {
		return fmt.Errorf("check memory %s: %w", memoryID, err)
	}
	if !allowed {
		return fmt.Errorf("%w: no %s permission on memory %s", apperrs.ErrForbidden, action, memoryID)
	}
	return nil
}

func (s *Service) refuseNoteFile(ctx context.Context, a *Attachment) error {
	if a.ConversationID == "" {
		return nil
	}
	note, err := s.conversations.IsNoteFile(ctx, a.ConversationID, a.ID)
	if err != nil {
		return fmt.Errorf("delete attachment %s: %w", a.ID, err)
	}
	if note {
		return fmt.Errorf("%w: %s is a note's file; delete the note's message instead", apperrs.ErrInvalid, a.Name)
	}
	return nil
}

// requireConversation fails closed when no conversation read check is wired. Reading the conversation is all a person
// needs, so a scoped token is asked for the file permission itself: tickets:read is no word on what was said in private.
func (s *Service) requireConversation(ctx context.Context, userID, conversationID string, fileAction permissions.Action) error {
	if err := permissions.RequireGiven(ctx, userID, fileAction); err != nil {
		return err
	}
	if s.conversations == nil {
		return fmt.Errorf("%w: no read check for conversation %s", apperrs.ErrForbidden, conversationID)
	}
	return s.conversations.RequireRead(ctx, conversationID)
}

// requireTicket reads a ticket's file through tickets:read and changes one through tickets:write, so a ticket in a
// hidden project keeps its files hidden too.
func (s *Service) requireTicket(ctx context.Context, ticketID string, docAction permissions.Action) error {
	action := permissions.TicketsWrite
	if docAction == permissions.DocsRead {
		action = permissions.TicketsRead
	}
	if s.tickets == nil {
		return fmt.Errorf("%w: no %s permission on ticket %s", apperrs.ErrForbidden, action, ticketID)
	}
	return s.tickets.RequireTicket(ctx, ticketID, action)
}

// ListOwnerAttachmentIDs returns an owner's attachment ids with no permission check; a trusted cross-domain
// call used by memories Clone (ADR 0017), which has already authorized the clone itself.
func (s *Service) ListOwnerAttachmentIDs(ctx context.Context, owner Owner) ([]string, error) {
	as, err := s.repo.ListByOwner(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("list attachment ids: %w", err)
	}
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out, nil
}

// CopyAttachmentsWithIDs duplicates from's attachments as new rows owned by to, under the caller-assigned
// ids in idMap (so a cloned body's references can be rewritten before the clone row exists). Trusted, no
// permission check: the caller (memories Clone) has already authorized the action.
func (s *Service) CopyAttachmentsWithIDs(ctx context.Context, from, to Owner, idMap map[string]string) error {
	as, err := s.repo.ListByOwner(ctx, from)
	if err != nil {
		return fmt.Errorf("list attachments to copy: %w", err)
	}
	for _, a := range as {
		newID, ok := idMap[a.ID]
		if !ok {
			continue
		}
		full, err := s.repo.GetByID(ctx, a.ID)
		if err != nil {
			return fmt.Errorf("get attachment %s to copy: %w", a.ID, err)
		}
		clone := &Attachment{
			ID:             newID,
			DocID:          to.DocID,
			TicketID:       to.TicketID,
			ConversationID: to.ConversationID,
			MemoryID:       to.MemoryID,
			Name:           full.Name,
			ContentType:    full.ContentType,
			Size:           full.Size,
			UploadedBy:     full.UploadedBy,
			CreatedAt:      s.now().UTC(),
			Data:           full.Data,
		}
		if err := s.repo.Create(ctx, clone); err != nil {
			return fmt.Errorf("copy attachment %s: %w", a.ID, err)
		}
	}
	return nil
}

func cleanName(name string) string {
	name = path.Base(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")))
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	if len(name) > maxNameLen {
		name = strings.ToValidUTF8(name[len(name)-maxNameLen:], "")
	}
	return name
}
