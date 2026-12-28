package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// NotificationService is the notifications use-case layer (ADR 0019): the inbox plus v1's fan-out generation rules.
type NotificationService struct {
	repo     NotificationRepo
	users    UserStore
	members  WorkspaceMemberStore
	access   PermissionChecker
	projects ProjectReader
	tickets  TicketProjects
	threads  ThreadSubjects
	watchers DocWatchers
	unwatch  StackUnwatchers
	managers TokenAudience
	mail     MailPreferences
	dest     *destinations
	digests  ShippedDigestRepo
	bus      Publisher
	stacks   ShippedStacks
	now      func() time.Time
}

// MailPreference is someone's missed-item mail: where it goes, how much (off, mentions or all), and whether the
// instance sends mail at all.
type MailPreference struct {
	Address string `json:"address"`
	Level   string `json:"level"`
	MailOn  bool   `json:"mail_on"`
}

// MailPreferences changes someone's missed-item mail without workspace importing email (ADR 0017).
type MailPreferences interface {
	SetMailPreference(ctx context.Context, userID string, address, level *string) (MailPreference, error)
}

// WithMailPreferences sets where notification_update's email goes; without it that field is refused.
func (s *NotificationService) WithMailPreferences(m MailPreferences) *NotificationService {
	s.mail = m
	return s
}

// SetMailPreference changes userID's own missed-item mail; nil fields keep their value.
func (s *NotificationService) SetMailPreference(ctx context.Context, userID string, address, level *string) (MailPreference, error) {
	if s.mail == nil {
		return MailPreference{}, fmt.Errorf("%w: this server cannot send mail", apperrs.ErrInvalid)
	}
	return s.mail.SetMailPreference(ctx, userID, address, level)
}

// SetTicketProjects wires the ticket lookup a ticket notice whose event names no project is checked through.
func (s *NotificationService) SetTicketProjects(t TicketProjects) { s.tickets = t }

// WithThreadSubjects sets what a thread is about; without it a mention in a message notifies nobody.
func (s *NotificationService) WithThreadSubjects(t ThreadSubjects) *NotificationService {
	s.threads = t
	return s
}

// NewNotificationService wires the notification use-cases; delivery goes through the outbox, not a direct
// publish. members and access back memory.updated's permission-gated fan-out to a workspace's members, and
// projects resolves a ticket's or doc's workspace.
func NewNotificationService(repo NotificationRepo, users UserStore, members WorkspaceMemberStore, access PermissionChecker, projects ProjectReader) *NotificationService {
	return &NotificationService{repo: repo, users: users, members: members, access: access, projects: projects, now: time.Now}
}

// Publisher sends an event that is not stored: one lost in a restart costs a badge, not a record.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// WithBus sets where a read mark is announced; without it a person's other tabs keep their count until they read again.
func (s *NotificationService) WithBus(b Publisher) *NotificationService {
	s.bus = b
	return s
}

func (s *NotificationService) readChanged(ctx context.Context, userID string) {
	if s.bus == nil {
		return
	}
	if err := s.bus.Publish(ctx, TopicNotificationReadChanged, NotificationReadChangedEvent{UserID: userID, MembersOnly: true}); err != nil {
		logging.FromCtx(ctx).Warn("publish inbox read change", "user_id", userID, "error", err)
	}
}

// WithDocWatchers sets who a doc's changes notify; without it a doc save notifies only the people it mentions.
func (s *NotificationService) WithDocWatchers(w DocWatchers) *NotificationService {
	s.watchers = w
	return s
}

// WithTokenAudience sets who hears a rejected secrets manager token; without it that notice has nobody to tell.
func (s *NotificationService) WithTokenAudience(a TokenAudience) *NotificationService {
	s.managers = a
	return s
}

// WithStackUnwatchers sets who opted out of a stack's notices; without it a stack notice has nobody to tell.
func (s *NotificationService) WithStackUnwatchers(u StackUnwatchers) *NotificationService {
	s.unwatch = u
	return s
}

// Page returns one window of a user's inbox, newest first, and how many notifications it shows in all. It shows only
// the workspaces they still belong to, the projects they may open and the docs and stacks they may read; SQL leaves the
// rest out, so the total counts only what the pages hold (ADR 0140).
func (s *NotificationService) Page(ctx context.Context, userID string, f InboxFilter, w paging.Window) ([]*Notification, int, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, 0, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	f.WorkspaceID = strings.TrimSpace(f.WorkspaceID)
	if f.WorkspaceID != "" {
		if err := s.requireMember(ctx, userID, f.WorkspaceID); err != nil {
			return nil, 0, err
		}
	}
	reach, err := s.inboxReach(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	ns, total, err := s.repo.Page(ctx, userID, f, reach, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("list notifications: %w", err)
	}
	return ns, total, nil
}

// inboxReach is what userID's inbox may show; nil, showing everything, only when no access checker is wired.
func (s *NotificationService) inboxReach(ctx context.Context, userID string) (*permissions.InboxReach, error) {
	if s.access == nil {
		return nil, nil
	}
	reach, err := s.access.InboxReach(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("inbox access of %s: %w", userID, err)
	}
	return &reach, nil
}

// UnreadByWorkspace returns the user's unread notification count per workspace that has any, the switcher's badges,
// counting only what their inbox shows; a row left out stays, so access given back brings it back.
func (s *NotificationService) UnreadByWorkspace(ctx context.Context, userID, workspaceID string) (map[string]int, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	reach, err := s.inboxReach(ctx, userID)
	if err != nil {
		return nil, err
	}
	out, err := s.repo.UnreadByWorkspace(ctx, userID, strings.TrimSpace(workspaceID), reach)
	if err != nil {
		return nil, fmt.Errorf("unread count: %w", err)
	}
	return out, nil
}

// MarkRead marks one of the user's notifications as read.
func (s *NotificationService) MarkRead(ctx context.Context, userID, id string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: notification id is required", apperrs.ErrInvalid)
	}
	if err := s.repo.MarkRead(ctx, userID, id, s.now().UTC()); err != nil {
		return fmt.Errorf("mark notification %s read: %w", id, err)
	}
	s.readChanged(ctx, userID)
	return nil
}

// MarkUnread puts one of the user's notifications back to unread, so it counts in their badge again.
func (s *NotificationService) MarkUnread(ctx context.Context, userID, id string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: notification id is required", apperrs.ErrInvalid)
	}
	if err := s.repo.MarkUnread(ctx, userID, id); err != nil {
		return fmt.Errorf("mark notification %s unread: %w", id, err)
	}
	s.readChanged(ctx, userID)
	return nil
}

// MarkAllRead marks every notification the user's inbox shows, in one workspace (or every workspace), as read.
func (s *NotificationService) MarkAllRead(ctx context.Context, userID, workspaceID string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	reach, err := s.inboxReach(ctx, userID)
	if err != nil {
		return err
	}
	if err := s.repo.MarkAllRead(ctx, userID, strings.TrimSpace(workspaceID), reach, s.now().UTC()); err != nil {
		return fmt.Errorf("mark all read: %w", err)
	}
	s.readChanged(ctx, userID)
	return nil
}

// Retention keeps the inbox bounded, since nothing else ever deletes a notification (ADR 0100).
const (
	readNotificationRetention   = 90 * 24 * time.Hour
	notificationRetention       = 180 * 24 * time.Hour
	notificationCleanupDelay    = time.Minute
	notificationCleanupInterval = 24 * time.Hour
)

// CleanupExpired applies the retention rule (ADR 0100), unchecked because it runs from a background loop, not a request.
func (s *NotificationService) CleanupExpired(ctx context.Context) (read, old int64, err error) {
	now := s.now()
	read, old, err = s.repo.DeleteExpired(ctx, now.Add(-readNotificationRetention), now.Add(-notificationRetention))
	if err != nil {
		return 0, 0, fmt.Errorf("clean up expired notifications: %w", err)
	}
	return read, old, nil
}

// RunCleanupLoop runs CleanupExpired a minute after start and daily after that, until ctx is cancelled.
func (s *NotificationService) RunCleanupLoop(ctx context.Context, log *slog.Logger) {
	timer := time.NewTimer(notificationCleanupDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(notificationCleanupInterval)
		read, old, err := s.CleanupExpired(ctx)
		if err != nil {
			log.Warn("notification retention cleanup failed", "error", err)
		}
		if read+old > 0 {
			log.Info("notification retention cleanup", "read_deleted", read, "old_deleted", old)
		}
		if _, err := s.CleanupDestinationSends(ctx); err != nil {
			log.Warn("notification destination send cleanup failed", "error", err)
		}
	}
}

// requireMember keeps a person's inbox to the workspaces they still belong to; one they left reads as not found.
func (s *NotificationService) requireMember(ctx context.Context, userID, workspaceID string) error {
	if s.members == nil {
		return nil
	}
	ids, err := s.members.ListMemberUserIDs(ctx, workspaceID)
	if err != nil {
		return fmt.Errorf("list members of workspace %s: %w", workspaceID, err)
	}
	if !slices.Contains(ids, userID) {
		return fmt.Errorf("%w: workspace %s", apperrs.ErrNotFound, workspaceID)
	}
	return nil
}

// canOpen keeps a notice from naming something its recipient may not read.
func (s *NotificationService) canOpen(ctx context.Context, n notice, userID string) bool {
	if s.access == nil {
		return true
	}
	switch n.subjectType {
	case SubjectTicket:
		if projectID := s.ticketProject(ctx, n); projectID != "" {
			return s.access.CanInProject(ctx, userID, projectID, permissions.TicketsRead)
		}
		return s.access.HasPermission(ctx, userID, n.workspaceID, permissions.TicketsRead)
	case SubjectDoc:
		return s.access.CanReadDoc(ctx, userID, n.subjectID)
	case SubjectStack:
		return s.access.CanReadStack(ctx, userID, n.subjectID)
	case SubjectInterview:
		return s.access.CanInProject(ctx, userID, n.subjectID, permissions.MemoriesRead)
	case SubjectMemoryProposals:
		return s.access.CanInProject(ctx, userID, n.subjectID, permissions.MemoriesWrite)
	case SubjectSweep:
		return s.access.HasPermission(ctx, userID, n.workspaceID, permissions.PlaysRead)
	case SubjectShipped:
		return s.access.CanInProject(ctx, userID, n.subjectID, permissions.Member)
	case SubjectSecretFindings:
		return s.access.CanInProject(ctx, userID, n.subjectID, permissions.RepositoriesFindings)
	case SubjectOnCall, SubjectOnCallWeek:
		return s.access.CanInProject(ctx, userID, n.projectID, permissions.StacksRead)
	case SubjectAutomation:
		return s.access.HasPermission(ctx, userID, n.workspaceID, permissions.AutomationsWrite)
	case SubjectDocsMirror:
		return s.access.CanInProject(ctx, userID, n.subjectID, permissions.DocsRead)
	}
	return true
}

// ticketProject is the project a ticket notice is about: named by its event, else read from the ticket itself.
func (s *NotificationService) ticketProject(ctx context.Context, n notice) string {
	if n.projectID != "" || s.tickets == nil {
		return n.projectID
	}
	projectID, err := s.tickets.ProjectOfTicket(ctx, n.subjectID)
	if err != nil {
		permissions.NoteUnread(ctx, err)
		return ""
	}
	return projectID
}

// reached is those of userIDs may lets through. A read that failed fails them all, so the event is tried again: whoever a
// no left out would never hear of it.
func reached(ctx context.Context, userIDs []string, may func(ctx context.Context, userID string) bool) ([]string, error) {
	checked, unread := permissions.WithUnread(ctx)
	people := slices.DeleteFunc(slices.Clone(userIDs), func(id string) bool { return !may(checked, id) })
	if err := unread(); err != nil {
		return nil, fmt.Errorf("read who a notice reaches: %w", err)
	}
	return people, nil
}

// onTicketCreated fans out ticket.assigned to the developer and tester and ticket.mentioned to every @-mentioned user.
func (s *NotificationService) onTicketCreated(ctx context.Context, t ticketRef, mentionedIDs []string) error {
	actorID, err := s.userIDForLogin(ctx, t.Reporter.Login)
	if err != nil {
		return err
	}
	n, err := s.notice(ctx, SubjectTicket, t.ID, t.Title, t.ProjectID, actorID)
	if err != nil {
		return err
	}
	mentionTitle := s.mentionTitle(ctx, n)
	recipients := []recipient{
		{UserID: t.DeveloperID, Login: t.Developer, Kind: KindTicketAssigned}, {UserID: t.TesterID, Login: t.Tester, Kind: KindTicketAssigned},
	}
	for _, login := range t.textMentions() {
		recipients = append(recipients, recipient{Login: login, Kind: KindTicketMentioned, Title: mentionTitle})
	}
	for _, id := range mentionedIDs {
		recipients = append(recipients, recipient{UserID: id, Kind: KindTicketMentioned, Title: mentionTitle})
	}
	return s.fanOut(ctx, evtKey(ctx), n, recipients)
}

// onTicketUpdated fans out ticket.mentioned to the people an edit newly @-mentions.
func (s *NotificationService) onTicketUpdated(ctx context.Context, e ticketUpdatedEvent) error {
	if len(e.MentionedUserIDs) == 0 {
		return nil
	}
	n, err := s.notice(ctx, SubjectTicket, e.Ticket.ID, e.Ticket.Title, e.Ticket.ProjectID, e.ActorID)
	if err != nil {
		return err
	}
	mentionTitle := s.mentionTitle(ctx, n)
	recipients := make([]recipient, 0, len(e.MentionedUserIDs))
	for _, id := range e.MentionedUserIDs {
		recipients = append(recipients, recipient{UserID: id, Kind: KindTicketMentioned, Title: mentionTitle})
	}
	return s.fanOut(ctx, evtKey(ctx), n, recipients)
}

// onTicketPersonChanged tells the ticket's new developer or tester, as onTicketCreated tells the first ones.
func (s *NotificationService) onTicketPersonChanged(ctx context.Context, e ticketPersonChangedEvent) error {
	if e.To == "" && e.ToID == "" {
		return nil
	}
	n, err := s.notice(ctx, SubjectTicket, e.Ticket.ID, e.Ticket.Title, e.Ticket.ProjectID, e.Actor.UserID)
	if err != nil {
		return err
	}
	return s.fanOut(ctx, evtKey(ctx), n, []recipient{{UserID: e.ToID, Login: e.To, Kind: KindTicketAssigned}})
}

// onTicketStatusChanged fans out ticket.status_changed to the developer, tester, and @-mentioned users of the ticket.
func (s *NotificationService) onTicketStatusChanged(ctx context.Context, t ticketRef, actorID string) error {
	recipients := []recipient{
		{UserID: t.DeveloperID, Login: t.Developer, Kind: KindTicketStatus}, {UserID: t.TesterID, Login: t.Tester, Kind: KindTicketStatus},
	}
	for _, login := range t.textMentions() {
		if strings.EqualFold(login, t.Developer) || strings.EqualFold(login, t.Tester) {
			continue
		}
		recipients = append(recipients, recipient{Login: login, Kind: KindTicketStatus})
	}
	n, err := s.notice(ctx, SubjectTicket, t.ID, t.Title, t.ProjectID, actorID)
	if err != nil {
		return err
	}
	return s.fanOut(ctx, evtKey(ctx), n, recipients)
}

// onDocActivity tells the doc's watchers but the actor, and newly mentioned members with doc.mentioned (ADR 0101).
func (s *NotificationService) onDocActivity(ctx context.Context, e docEvent, kind Kind) error {
	n, err := s.notice(ctx, SubjectDoc, e.Doc.ID, e.Doc.Title, e.Doc.ProjectID, e.ActorID)
	if err != nil {
		return err
	}
	if n.workspaceID == "" {
		return nil
	}
	recipients, err := s.docMentionRecipients(ctx, n, e.MentionedUserIDs)
	if err != nil {
		return err
	}
	if s.watchers != nil {
		ids, err := s.watchers.ListDocWatcherIDs(ctx, e.Doc.ID)
		if err != nil {
			return fmt.Errorf("list watchers of doc %s: %w", e.Doc.ID, err)
		}
		for _, id := range ids {
			recipients = append(recipients, recipient{UserID: id, Kind: kind})
		}
	}
	return s.fanOut(ctx, evtKey(ctx), n, recipients)
}

// onThreadMentions tells the people a message on a ticket's or a doc's thread mentions what a mention in its body tells
// them, once per message: the rows carry the message's id, so mentioning someone again in an edit finds theirs (ADR 0590).
func (s *NotificationService) onThreadMentions(ctx context.Context, m threadMessage, handles []string) error {
	if s.threads == nil || len(handles) == 0 {
		return nil
	}
	about, err := s.threads.ThreadSubject(ctx, m.ConversationID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && about.ID == "") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("what conversation %s is about: %w", m.ConversationID, err)
	}
	n, err := s.notice(ctx, about.Type, about.ID, about.Title, about.ProjectID, m.AuthorID)
	if err != nil {
		return err
	}
	var userIDs []string
	for _, handle := range handles {
		id, err := s.recipientID(ctx, recipient{Login: handle})
		if err != nil {
			return err
		}
		userIDs = append(userIDs, id)
	}
	key := "message:" + m.ID
	if about.Type == SubjectDoc {
		recipients, err := s.docMentionRecipients(ctx, n, userIDs)
		if err != nil {
			return err
		}
		return s.fanOut(ctx, key, n, recipients)
	}
	n.subjectTitle = s.mentionTitle(ctx, n)
	return s.fanOutByUserID(ctx, key, n, KindTicketMentioned, userIDs)
}

// onDocQuestionsPosted tells the doc's watchers but the round's starter; the starter's own post is no news to them.
func (s *NotificationService) onDocQuestionsPosted(ctx context.Context, e docQuestionsPostedEvent) error {
	if e.NoGaps || e.QuestionCount <= 0 || s.watchers == nil {
		return nil
	}
	n, err := s.notice(ctx, SubjectDoc, e.Doc.ID, "New questions on "+e.Doc.Title, e.Doc.ProjectID, e.StartedBy)
	if err != nil || n.workspaceID == "" {
		return err
	}
	ids, err := s.watchers.ListDocWatcherIDs(ctx, e.Doc.ID)
	if err != nil {
		return fmt.Errorf("list watchers of doc %s: %w", e.Doc.ID, err)
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDocQuestionsAsked, ids)
}

// onDocRoundAnswered tells the round's starter, unless the answer that finished it was their own.
func (s *NotificationService) onDocRoundAnswered(ctx context.Context, e docRoundAnsweredEvent) error {
	n, err := s.notice(ctx, SubjectDoc, e.Doc.ID, "Questions answered on "+e.Doc.Title, e.Doc.ProjectID, e.ActorID)
	if err != nil || n.workspaceID == "" {
		return err
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDocQuestionsAnswered, []string{e.StartedBy})
}

// onDocChange fans a new change request out to the doc's watchers and an accepted or declined one to its proposer.
func (s *NotificationService) onDocChange(ctx context.Context, e docChangeEvent) error {
	if e.State != "open" {
		n, err := s.notice(ctx, SubjectDoc, e.Doc.ID, "Change "+e.State+" on "+e.Doc.Title, e.Doc.ProjectID, e.ActorID)
		if err != nil || n.workspaceID == "" {
			return err
		}
		return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDocChangeDecided, []string{e.ProposedBy})
	}
	if s.watchers == nil {
		return nil
	}
	n, err := s.notice(ctx, SubjectDoc, e.Doc.ID, "Change requested on "+e.Doc.Title, e.Doc.ProjectID, e.ProposedBy)
	if err != nil || n.workspaceID == "" {
		return err
	}
	ids, err := s.watchers.ListDocWatcherIDs(ctx, e.Doc.ID)
	if err != nil {
		return fmt.Errorf("list watchers of doc %s: %w", e.Doc.ID, err)
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDocChangeProposed, ids)
}

// docMentionRecipients keeps the mentioned people who are members of the doc's workspace.
func (s *NotificationService) docMentionRecipients(ctx context.Context, n notice, mentioned []string) ([]recipient, error) {
	if len(mentioned) == 0 || s.members == nil {
		return nil, nil
	}
	members, err := s.members.ListMemberUserIDs(ctx, n.workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list members for doc mentions: %w", err)
	}
	mentionTitle := s.mentionTitle(ctx, n)
	var out []recipient
	for _, id := range mentioned {
		if slices.Contains(members, id) {
			out = append(out, recipient{UserID: id, Kind: KindDocMentioned, Title: mentionTitle})
		}
	}
	return out, nil
}

// mentionTitle words a mention as "<author> mentioned you in <title>"; with no known author it stays the title.
func (s *NotificationService) mentionTitle(ctx context.Context, n notice) string {
	if n.actorID == "" {
		return n.subjectTitle
	}
	name, err := s.users.NameForUserID(ctx, n.actorID)
	if err != nil || name == "" {
		return n.subjectTitle
	}
	return fmt.Sprintf("%s mentioned you in %s", name, n.subjectTitle)
}

// onMemoryUpdated fans out to every member of the memory's workspace who may read memories in its project, excluding
// the author; membership and Project access decide, not every registered user.
func (s *NotificationService) onMemoryUpdated(ctx context.Context, m memoryRef, authorID, authorVia string) error {
	if s.members == nil || s.access == nil {
		return nil
	}
	userIDs, err := s.members.ListMemberUserIDs(ctx, m.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list members for workspace %s: %w", m.WorkspaceID, err)
	}
	authorLabel := authorID
	if login, err := s.users.LoginForUserID(ctx, authorID); err == nil && login != "" {
		authorLabel = login
	}
	if authorVia == "mcp" {
		authorLabel = "Agent via " + authorLabel
	}
	subjectTitle := fmt.Sprintf("%s — v%d by %s", m.Title, m.Version, authorLabel)
	recipients, err := reached(ctx, userIDs, func(ctx context.Context, uid string) bool {
		return s.access.CanInProject(ctx, uid, m.ProjectID, permissions.MemoriesRead)
	})
	if err != nil {
		return err
	}
	n := notice{subjectType: SubjectMemory, subjectID: m.ID, subjectTitle: subjectTitle, workspaceID: m.WorkspaceID, actorID: authorID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindMemoryUpdated, recipients)
}

// onMemoryProposed fans out to the workspace's members who may write memories in the project, the ones who decide; the
// proposer is told too, since a run proposes on its person's behalf and that person decides like anyone else.
func (s *NotificationService) onMemoryProposed(ctx context.Context, e memoryProposedEvent) error {
	if s.members == nil || s.access == nil {
		return nil
	}
	userIDs, err := s.members.ListMemberUserIDs(ctx, e.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list members for workspace %s: %w", e.WorkspaceID, err)
	}
	recipients, err := reached(ctx, userIDs, func(ctx context.Context, uid string) bool {
		return s.access.CanInProject(ctx, uid, e.ProjectID, permissions.MemoriesWrite)
	})
	if err != nil {
		return err
	}
	by := "a person"
	if e.AuthorVia == "mcp" {
		by = "an agent run"
	}
	n := notice{subjectType: SubjectMemoryProposals, subjectID: e.ProjectID, subjectTitle: fmt.Sprintf("Memory proposed by %s: %s", by, e.Title), workspaceID: e.WorkspaceID, projectID: e.ProjectID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindMemoryProposed, recipients)
}

// onPlayRunFinished tells the starter how their run ended; the subject is the target so the inbox opens it.
func (s *NotificationService) onPlayRunFinished(ctx context.Context, e playRunFinishedEvent) error {
	outcome := "finished"
	if e.Outcome == "failed" || e.Outcome == "interrupted" {
		outcome = e.Outcome
	}
	// A stall is the run going quiet, not an error it reported: its starter learns that from the title (ADR 0260).
	if e.Outcome == "failed" && e.Stalled {
		outcome = "stalled"
	}
	return s.notifyPlayStarter(ctx, e, outcome, KindPlayRunFinished)
}

// onPlayRunWaiting tells the starter their run needs an answer, or its computer, before it can go on.
func (s *NotificationService) onPlayRunWaiting(ctx context.Context, e playRunFinishedEvent) error {
	if e.WaitsFor != "" {
		return s.notifyPlayStarter(ctx, e, "still waits for "+e.WaitsFor, KindPlayRunWaiting)
	}
	if e.Reminder {
		return s.notifyPlayStarter(ctx, e, "still needs your answer", KindPlayRunWaiting)
	}
	return s.notifyPlayStarter(ctx, e, "needs your answer", KindPlayRunWaiting)
}

// onPlayRunResumed rewords the newest run notice on the target from how the run ended to resumed, in place: a later
// notice on the target, or a redelivery that finds it reworded already, changes nothing.
func (s *NotificationService) onPlayRunResumed(ctx context.Context, e playRunFinishedEvent) error {
	if e.Was != "failed" && e.Was != "interrupted" {
		return nil
	}
	endings := []string{e.Was}
	// The resumed event cannot tell a stall from a failure, so a failed run's notice is looked for under both titles.
	if e.Was == "failed" {
		endings = append(endings, "stalled")
	}
	for _, was := range endings {
		ended := playNotice(e, was)
		live := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicNotificationCreated, Payload: NotificationCreatedEvent{UserIDs: []string{e.StarterID}, WorkspaceID: ended.workspaceID, ProjectID: ended.projectID}}
		if err := s.repo.Reword(ctx, e.StarterID, KindPlayRunFinished, ended.subjectType, ended.subjectID, ended.subjectTitle, playNotice(e, "resumed").subjectTitle, live); err != nil {
			return fmt.Errorf("reword resumed run notice: %w", err)
		}
	}
	return nil
}

// notifyPlayStarter has no actor to exclude: the run, not the starter, is what finished or asked.
func (s *NotificationService) notifyPlayStarter(ctx context.Context, e playRunFinishedEvent, outcome string, kind Kind) error {
	return s.fanOutByUserID(ctx, evtKey(ctx), playNotice(e, outcome), kind, []string{e.StarterID})
}

// playNotice words a run's notice as "<play> <outcome> on <target>", about the target so the inbox opens it.
func playNotice(e playRunFinishedEvent, outcome string) notice {
	subjectType := SubjectTicket
	if slices.Contains([]SubjectType{SubjectDoc, SubjectStack, SubjectInterview}, SubjectType(e.TargetType)) {
		subjectType = SubjectType(e.TargetType)
	}
	title := e.TargetTitle
	if title == "" {
		title = e.TargetID
	}
	n := notice{subjectType: subjectType, subjectID: e.TargetID, subjectTitle: fmt.Sprintf("%s %s on %s", e.PlayLabel, outcome, title), workspaceID: e.WorkspaceID}
	if subjectType == SubjectInterview {
		n.projectID = e.TargetID
	}
	return n
}

// stackNotice is the stack a notice is about and where it lives.
type stackNotice struct {
	StackID     string `json:"stack_id"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
}

// notifyStackWatchers tells everyone in the stack's workspace who reads it and has not opted out; a stack outside every
// project has no workspace to tell. Access is checked at send time, as for every notice (canOpen).
func (s *NotificationService) notifyStackWatchers(ctx context.Context, st stackNotice, kind Kind, message string) error {
	return s.notifyStackPeople(ctx, st, kind, message, func(string) bool { return true })
}

// notifyStackPeople is notifyStackWatchers for those of them only names.
func (s *NotificationService) notifyStackPeople(ctx context.Context, st stackNotice, kind Kind, message string, only func(userID string) bool) error {
	if st.WorkspaceID == "" || s.members == nil || s.unwatch == nil {
		return nil
	}
	userIDs, err := s.members.ListMemberUserIDs(ctx, st.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list members for workspace %s: %w", st.WorkspaceID, err)
	}
	optedOut, err := s.unwatch.ListUnwatcherIDs(ctx, st.StackID)
	if err != nil {
		return fmt.Errorf("list opt-outs of stack %s: %w", st.StackID, err)
	}
	watchers := slices.DeleteFunc(slices.Clone(userIDs), func(id string) bool { return slices.Contains(optedOut, id) || !only(id) })
	n := notice{subjectType: SubjectStack, subjectID: st.StackID, subjectTitle: message, workspaceID: st.WorkspaceID, projectID: st.ProjectID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, kind, watchers)
}

// lostNoticesKey is one per stack and target rather than per event, so the notice comes once however often the stack crashes.
func lostNoticesKey(stackID, conversationID, botID string) string {
	return lostNoticesPrefix(stackID) + conversationID + ":" + botID
}

func lostNoticesPrefix(stackID string) string { return "crash-notices-lost:" + stackID + ":" }

func (s *NotificationService) onCrashNoticesLost(ctx context.Context, e crashNoticesLostEvent) error {
	why := "their channel was deleted"
	if e.BotID != "" {
		why = "their channel or bot was deleted, or the bot may no longer post there"
	}
	checked, unread := permissions.WithUnread(ctx)
	mayChange := func(userID string) bool {
		return s.access == nil || s.access.CanChangeStack(checked, userID, e.StackID)
	}
	err := s.notifyStackPeople(CtxWithEventKey(ctx, lostNoticesKey(e.StackID, e.ConversationID, e.BotID)), e.stackNotice, KindCrashNoticesLost,
		fmt.Sprintf("Crash notices of %s reach nobody: %s", e.StackName, why), mayChange)
	return errors.Join(unread(), err)
}

func (s *NotificationService) onStackChanged(ctx context.Context, e stackChangedEvent) error {
	keep := lostNoticesKey(e.Stack.ID, e.Stack.ConversationID, e.Stack.BotID) + ":"
	err := s.repo.Withdraw(ctx, lostNoticesPrefix(e.Stack.ID), keep, func(gone []*Notification) []eventbus.OutboxEvent {
		live, _ := noticeEvents(notice{workspaceID: gone[0].WorkspaceID}, gone)
		return []eventbus.OutboxEvent{live}
	})
	if err != nil {
		return fmt.Errorf("take back lost crash notices of stack %s: %w", e.Stack.ID, err)
	}
	return nil
}

// onServiceStopped tells a stack's watchers a service went down, with how it exited.
func (s *NotificationService) onServiceStopped(ctx context.Context, e serviceOutageEvent) error {
	message := fmt.Sprintf("%s crashed on %s: %s", e.Service, e.StackName, exitReason(e))
	return s.notifyStackWatchers(ctx, e.stackNotice, KindServiceStopped, message)
}

// onServiceRecovered tells a stack's watchers the service has stayed up.
func (s *NotificationService) onServiceRecovered(ctx context.Context, e serviceOutageEvent) error {
	message := fmt.Sprintf("%s came back on %s", e.Service, e.StackName)
	if e.Removed {
		message = fmt.Sprintf("%s was taken out of %s by a deploy", e.Service, e.StackName)
	}
	if e.Finished {
		message = fmt.Sprintf("%s ran to its end on %s", e.Service, e.StackName)
	}
	return s.notifyStackWatchers(ctx, e.stackNotice, KindServiceRecovered, message)
}

func (s *NotificationService) onDegradedStarted(ctx context.Context, e degradedEvent) error {
	return s.notifyStackWatchers(ctx, e.stackNotice, KindDegradedStarted, fmt.Sprintf("%s is unhealthy on %s: it runs, but its health check fails", e.Service, e.StackName))
}

// onDegradedEnded stays quiet about a container that crashed: the outage that takes over tells the same people.
func (s *NotificationService) onDegradedEnded(ctx context.Context, e degradedEvent) error {
	message := map[string]string{
		"healthy": "%s is healthy again on %s", "stopped": "%s was stopped on %s while unhealthy", "replaced": "%s was unhealthy on %s and has been replaced",
	}[e.EndedBy]
	if message == "" {
		return nil
	}
	return s.notifyStackWatchers(ctx, e.stackNotice, KindDegradedEnded, fmt.Sprintf(message, e.Service, e.StackName))
}

// onOnCallPaged pages the one person on call. The title says it all by itself, since a phone app from before pages shows
// nothing else of one.
func (s *NotificationService) onOnCallPaged(ctx context.Context, e onCallPagedEvent) error {
	n := notice{subjectType: SubjectStack, subjectID: e.StackID, subjectTitle: pageTitle(e), workspaceID: e.WorkspaceID, projectID: e.ProjectID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindOnCallPaged, []string{e.UserID})
}

// onOnCallOver closes the page in place rather than filing a second notice beside it, for everyone the outage paged: the week
// may have changed hands while it went on. One already closed stays as it is.
func (s *NotificationService) onOnCallOver(ctx context.Context, e onCallOverEvent) error {
	how := " is back on "
	if e.Removed {
		how = " was taken out of "
	}
	if e.Finished {
		how = " ran to its end on "
	}
	n := notice{subjectType: SubjectStack, subjectID: e.StackID, subjectTitle: "It's over: " + e.Service + how + e.StackName, workspaceID: e.WorkspaceID, projectID: e.ProjectID}
	people := []string{e.UserID}
	if !e.Since.IsZero() {
		paged, err := s.repo.PeopleNotifiedSince(ctx, KindOnCallPaged, n.subjectType, n.subjectID, e.Since)
		if err != nil {
			return err
		}
		people = append(people, paged...)
	}
	slices.Sort(people)
	people, err := reached(ctx, slices.Compact(people), func(ctx context.Context, userID string) bool { return s.canOpen(ctx, n, userID) })
	if err != nil {
		return err
	}
	for _, userID := range people {
		row := n.row(evtKey(ctx), userID, KindOnCallOver, s.now().UTC())
		created, push := noticeEvents(n, []*Notification{row})
		if err := s.repo.CloseNotice(ctx, row, KindOnCallPaged, created, push); err != nil {
			return fmt.Errorf("close the page of %s: %w", userID, err)
		}
	}
	return nil
}

// onOnCallAssigned names who did it, so whoever it doesn't suit knows whom to ask.
func (s *NotificationService) onOnCallAssigned(ctx context.Context, e onCallAssignedEvent) error {
	project, err := s.projects.Get(ctx, e.ProjectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project %s: %w", e.ProjectID, err)
	}
	by := "Someone"
	if name, err := s.users.NameForUserID(ctx, e.ActorID); err == nil && name != "" {
		by = name
	}
	now := s.now().UTC()
	recipients := make([]recipient, 0, len(e.People))
	for _, p := range e.People {
		when := "your first week starts " + p.StartsAt.UTC().Format("Mon 2 Jan")
		if !p.StartsAt.After(now) {
			when = "this week is yours, until " + p.StartsAt.UTC().AddDate(0, 0, 7).Format("Mon 2 Jan")
		}
		recipients = append(recipients, recipient{UserID: p.UserID, Kind: KindOnCallAssigned, Title: fmt.Sprintf("%s put you on call for %s, as %s: %s", by, project.Name, e.Role, when)})
	}
	return s.fanOut(ctx, evtKey(ctx), notice{subjectType: SubjectOnCall, subjectID: e.ProjectID, workspaceID: project.WorkspaceID, projectID: e.ProjectID}, recipients)
}

// onOnCallHandover tells everyone a week handed over concerns, but never the one who just acted.
func (s *NotificationService) onOnCallHandover(ctx context.Context, e onCallHandoverEvent) error {
	project, err := s.projects.Get(ctx, e.ProjectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project %s: %w", e.ProjectID, err)
	}
	name := func(userID string) string {
		if n, err := s.users.NameForUserID(ctx, userID); err == nil && n != "" {
			return n
		}
		return "Someone"
	}
	week := fmt.Sprintf("on-call week for %s, %s to %s", project.Name, e.StartsAt.UTC().Format("Mon 2 Jan"), e.EndsAt.UTC().Format("Mon 2 Jan"))
	var told []recipient
	tell := func(userID, title string) {
		told = append(told, recipient{UserID: userID, Kind: KindOnCallHandover, Title: title})
	}
	switch e.What {
	case "asked":
		tell(e.ToID, name(e.FromID)+" asks you to take an "+week)
	case "accepted":
		tell(e.FromID, name(e.ToID)+" took your "+week)
		if e.SetBy != e.ToID {
			tell(e.SetBy, fmt.Sprintf("%s took the %s, from %s", name(e.ToID), week, name(e.FromID)))
		}
	case "refused":
		tell(e.FromID, name(e.ToID)+" can't take your "+week+". It stays yours")
	case "withdrawn":
		tell(e.ToID, name(e.FromID)+" no longer asks you to take the "+week)
	case "unanswered":
		// One asked while the week ran ends with the week, when there is nothing left to know.
		if e.EndsAt.After(s.now()) {
			tell(e.FromID, name(e.ToID)+" didn't answer in time about your "+week+". It stays yours")
		}
	case "void":
		title := "The request about the " + week + " is off, since who holds the role on call has changed"
		tell(e.FromID, title)
		tell(e.ToID, title)
	case "returned":
		if e.HeldBy != "" {
			tell(e.HeldBy, name(e.FromID)+" is no longer on call, so this is yours: "+week)
			tell(e.SetBy, fmt.Sprintf("%s is no longer on call, so %s has the %s", name(e.FromID), name(e.HeldBy), week))
		}
	}
	subject := e.ProjectID + ":" + e.StartsAt.UTC().Format(time.DateOnly)
	return s.fanOut(ctx, evtKey(ctx), notice{subjectType: SubjectOnCallWeek, subjectID: subject, workspaceID: project.WorkspaceID, projectID: e.ProjectID}, told)
}

// onOnCallEmpty tells whoever set the rotation, or the instance's Owners once that person can't open the project any more:
// they may be the very one who left.
func (s *NotificationService) onOnCallEmpty(ctx context.Context, e onCallEmptyEvent) error {
	project, err := s.projects.Get(ctx, e.ProjectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get project %s: %w", e.ProjectID, err)
	}
	why := "the role was deleted"
	if e.Role != "" {
		why = "no one with the role " + e.Role + " can open its stacks"
	}
	n := notice{subjectType: SubjectOnCall, subjectID: e.ProjectID, workspaceID: project.WorkspaceID, projectID: e.ProjectID,
		subjectTitle: fmt.Sprintf("Nobody is on call for %s any more: %s", project.Name, why)}
	setBy, err := reached(ctx, []string{e.SetBy}, func(ctx context.Context, id string) bool { return id != "" && s.canOpen(ctx, n, id) })
	if err != nil {
		return err
	}
	if len(setBy) > 0 {
		return s.fanOutByUserID(ctx, evtKey(ctx), n, KindOnCallAssigned, setBy)
	}
	return s.tellOwners(ctx, KindOnCallAssigned, n)
}

// onAutomationSkipped tells the workspace's people who may change its automations; canOpen leaves out the rest.
func (s *NotificationService) onAutomationSkipped(ctx context.Context, e automationSkippedEvent) error {
	if s.members == nil {
		return nil
	}
	userIDs, err := s.members.ListMemberUserIDs(ctx, e.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list members for workspace %s: %w", e.WorkspaceID, err)
	}
	n := notice{subjectType: SubjectAutomation, subjectID: e.AutomationID, workspaceID: e.WorkspaceID,
		subjectTitle: fmt.Sprintf("%s skipped an event it couldn't read: %s", e.Name, e.EventTopic)}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindAutomationSkipped, userIDs)
}

// pageTitle reads "You're on call: api is down on shop, exit 137 (page 3)".
func pageTitle(e onCallPagedEvent) string {
	down := e.Services[0] + " is down on " + e.StackName
	if len(e.Services) > 1 {
		down = fmt.Sprintf("%d services are down on %s: %s", len(e.Services), e.StackName, strings.Join(e.Services[:min(len(e.Services), 3)], ", "))
	}
	if len(e.Services) > 3 {
		down += " and more"
	}
	if e.Reason != "" {
		down += ", " + e.Reason
	}
	if e.Last {
		return "You're on call: " + down + " (last page)"
	}
	if e.Page > 1 {
		return fmt.Sprintf("You're on call: %s (page %d)", down, e.Page)
	}
	return "You're on call: " + down
}

// onErrorRateCrossed tells a stack's watchers its share of 5xx answers went over the rule.
func (s *NotificationService) onErrorRateCrossed(ctx context.Context, e errorRateEvent) error {
	message := fmt.Sprintf("5xx at %s on %s over the last %d minutes, above %s", percentText(e.PeakPercent), e.StackName, e.WindowMinutes, percentText(e.LimitPercent))
	return s.notifyStackWatchers(ctx, e.stackNotice, KindErrorRateCrossed, message)
}

// onErrorRateRecovered tells a stack's watchers the share has stayed under the limit.
func (s *NotificationService) onErrorRateRecovered(ctx context.Context, e errorRateEvent) error {
	message := fmt.Sprintf("5xx on %s is back under %s", e.StackName, percentText(e.LimitPercent))
	return s.notifyStackWatchers(ctx, e.stackNotice, KindErrorRateRecovered, message)
}

// onScanCompleted tells a stack's watchers of its new critical findings in one notice; most scans have none.
func (s *NotificationService) onScanCompleted(ctx context.Context, e scanCompletedEvent) error {
	if e.NewCritical == 0 || len(e.NewCriticalIDs) == 0 {
		return nil
	}
	message := fmt.Sprintf("%s runs a critical vulnerability that has a fix: %s", e.StackName, e.NewCriticalIDs[0])
	if e.NewCritical > 1 {
		message = fmt.Sprintf("%s runs %d critical vulnerabilities that have a fix, %s among them", e.StackName, e.NewCritical, e.NewCriticalIDs[0])
	}
	return s.notifyStackWatchers(ctx, e.stackNotice, KindScanCompleted, message)
}

// percentText reads a share like "7.2%" or "5%".
func percentText(p float64) string {
	return strconv.FormatFloat(math.Round(p*10)/10, 'f', -1, 64) + "%"
}

// exitReason words how a container died: the exit code, and the kernel's out-of-memory kill when it was one.
func exitReason(e serviceOutageEvent) string {
	if e.OOM && e.ExitCode == 0 {
		return "out of memory"
	}
	if e.OOM {
		return fmt.Sprintf("exit %d, out of memory", e.ExitCode)
	}
	return fmt.Sprintf("exit %d", e.ExitCode)
}

// moveNoticeTitle is the inbox line that asks an owner to move their computers off a tunnel or an address.
const moveNoticeTitle = "Move your computers to the Nexul app"

// onComputerMoveRequested puts the move notice in the first workspace its owner joined: a computer belongs to no
// workspace, and the notice is one per owner.
func (s *NotificationService) onComputerMoveRequested(ctx context.Context, userID, computerID string) error {
	workspaceID, err := s.firstWorkspace(ctx, userID)
	if err != nil {
		return err
	}
	n := notice{subjectType: SubjectComputer, subjectID: computerID, subjectTitle: moveNoticeTitle, workspaceID: workspaceID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindComputerMove, []string{userID})
}

// firstWorkspace is the first workspace userID belongs to, empty for none: a notice about no workspace is filed there.
func (s *NotificationService) firstWorkspace(ctx context.Context, userID string) (string, error) {
	if s.access == nil {
		return "", nil
	}
	workspaceIDs, _, err := s.access.ProjectsAnywhere(ctx, userID, permissions.Member)
	if err != nil {
		return "", fmt.Errorf("workspaces of %s: %w", userID, err)
	}
	if len(workspaceIDs) == 0 {
		return "", nil
	}
	return workspaceIDs[0], nil
}

// onTokenRejected tells the people who can fix a refused secrets manager token: those who manage the runner's or host's
// machine, or the instance Owner for the server's. Each is filed in the first workspace they belong to.
func (s *NotificationService) onTokenRejected(ctx context.Context, e secretref.TokenRejectedEvent) error {
	if s.managers == nil {
		return nil
	}
	userIDs, err := s.tokenAudience(ctx, e)
	if err != nil {
		return err
	}
	return s.tellEach(ctx, userIDs, KindTokenRejected, notice{subjectType: SubjectSecretsManager, subjectID: e.Source + ":" + e.Name, subjectTitle: tokenRejectedTitle(e)})
}

// tellEach files n once per person, in the first workspace each belongs to: its subject belongs to no workspace.
func (s *NotificationService) tellEach(ctx context.Context, userIDs []string, kind Kind, n notice) error {
	key := evtKey(ctx)
	for _, userID := range userIDs {
		workspaceID, err := s.firstWorkspace(ctx, userID)
		if err != nil {
			return err
		}
		n.workspaceID = workspaceID
		if err := s.fanOutByUserID(ctx, key, n, kind, []string{userID}); err != nil {
			return err
		}
	}
	return nil
}

// onBackupFailed tells the instance Owners a backup failed, since nobody watches a nightly job.
func (s *NotificationService) onBackupFailed(ctx context.Context, e backupFailedEvent) error {
	return s.tellOwners(ctx, KindBackupFailed, notice{subjectType: SubjectBackups, subjectID: e.Name, subjectTitle: fmt.Sprintf("Backup %s failed: %s", e.Name, e.Error)})
}

// onAccessReviewDue reminds the instance Owners; every month shares one subject, so an unread notice is lifted, not doubled.
func (s *NotificationService) onAccessReviewDue(ctx context.Context, _ accessReviewDueEvent) error {
	return s.tellOwners(ctx, KindAccessReviewDue, notice{subjectType: SubjectAccessReview, subjectID: "access_review", subjectTitle: "This month's access review is due"})
}

// onChecksPaused tells the instance Owners alerts are held back; whoever watches one stack cannot fix the server's
// way out.
func (s *NotificationService) onChecksPaused(ctx context.Context, e checksPausedEvent) error {
	return s.tellOwners(ctx, KindChecksPaused, notice{subjectType: SubjectInstance, subjectID: "checks",
		subjectTitle: fmt.Sprintf("This server may be unable to reach its own hostnames: %d of %d did not answer, though their machines are up. Alerts about them wait 10 minutes at most.", e.Unreachable, e.Hostnames)})
}

// onRestoreChanged tells the instance Owners a restore replaced the database, or was refused; whoever asked is left
// out, as for every notice, and a restore still being prepared tells nobody.
func (s *NotificationService) onRestoreChanged(ctx context.Context, e restoreChangedEvent) error {
	title := ""
	switch e.State {
	case "applied":
		title = fmt.Sprintf("This instance was restored from %s.", e.Name)
		if e.KeptAs != "" {
			title += fmt.Sprintf(" The database from before is kept as %s in the backups directory.", e.KeptAs)
		}
	case "failed":
		title = fmt.Sprintf("Restoring from %s was refused and nothing changed: %s", e.Name, e.Error)
	default:
		return nil
	}
	return s.tellOwners(ctx, KindRestoreChanged, notice{subjectType: SubjectBackups, subjectID: e.Name, subjectTitle: title, actorID: e.RequestedBy})
}

// onBackupProposed names the token's own person too, unlike other notices: their agent acted, not they.
func (s *NotificationService) onBackupProposed(ctx context.Context, e backupProposalEvent) error {
	if s.managers == nil || e.State != "waiting" {
		return nil
	}
	people, err := s.managers.InstanceOwners(ctx)
	if err != nil {
		return err
	}
	if e.ProposedBy != "" && !slices.Contains(people, e.ProposedBy) {
		people = append(slices.Clone(people), e.ProposedBy)
	}
	by := "An agent"
	if e.TokenName != "" {
		by = fmt.Sprintf("The token \u201c%s\u201d", e.TokenName)
	}
	title := fmt.Sprintf("%s proposed a change to the backup settings. Nothing changes until you approve it.", by)
	return s.tellEach(ctx, people, KindBackupProposed, notice{subjectType: SubjectBackups, subjectID: "proposal", subjectTitle: title})
}

// onMailDropped tells whoever may change the project; the notice names why, never a sender or the mail.
func (s *NotificationService) onMailDropped(ctx context.Context, e mailDroppedEvent) error {
	if s.managers == nil {
		return nil
	}
	userIDs, err := s.managers.ProjectManagers(ctx, e.ProjectID)
	if err != nil {
		return fmt.Errorf("list managers of project %s: %w", e.ProjectID, err)
	}
	title := fmt.Sprintf("Mail to this project's address was dropped: %s. Its Mail card counts what this hour dropped.", e.Reason)
	n, err := s.notice(ctx, SubjectMailAddress, e.ProjectID, title, e.ProjectID, "")
	if err != nil {
		return err
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindMailDropped, userIDs)
}

// onSecretsFound tells whoever may change the project and see its findings; the notice counts, never names a file.
func (s *NotificationService) onSecretsFound(ctx context.Context, e secretsFoundEvent) error {
	if s.managers == nil {
		return nil
	}
	userIDs, err := s.managers.ProjectManagers(ctx, e.ProjectID)
	if err != nil {
		return fmt.Errorf("list managers of project %s: %w", e.ProjectID, err)
	}
	title := fmt.Sprintf("A push to %s/%s added %d possible secret(s); its findings list where.", e.Owner, e.Repo, e.Found)
	if e.Held > 0 {
		title = fmt.Sprintf("A push to %s/%s added %d secret(s) this instance holds; rotate them. Its findings list where.", e.Owner, e.Repo, e.Held)
	}
	n, err := s.notice(ctx, SubjectSecretFindings, e.ProjectID, title, e.ProjectID, "")
	if err != nil {
		return err
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindSecretsFound, userIDs)
}

// onDocsMirrorFailed tells whoever set up the mirror that it stopped pushing: a doc restricted since may still be in
// the repository, and nobody else watches the card.
func (s *NotificationService) onDocsMirrorFailed(ctx context.Context, e docsMirrorFailedEvent) error {
	title := fmt.Sprintf("Docs in git could not push to %s: %s", e.Repository, e.Error)
	n, err := s.notice(ctx, SubjectDocsMirror, e.ProjectID, title, e.ProjectID, "")
	if err != nil {
		return err
	}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDocsMirrorFailed, []string{e.UpdatedBy})
}

func (s *NotificationService) tellOwners(ctx context.Context, kind Kind, n notice) error {
	if s.managers == nil {
		return nil
	}
	owners, err := s.managers.InstanceOwners(ctx)
	if err != nil {
		return err
	}
	return s.tellEach(ctx, owners, kind, n)
}

func (s *NotificationService) tokenAudience(ctx context.Context, e secretref.TokenRejectedEvent) ([]string, error) {
	if e.Source == secretref.SourceServer {
		return s.managers.InstanceOwners(ctx)
	}
	return s.managers.MachineManagers(ctx, e.Machine)
}

// onMachineThreshold tells whoever manages the machine, each in the first workspace they joined: a machine belongs to none.
func (s *NotificationService) onMachineThreshold(ctx context.Context, e machineThresholdEvent, kind Kind) error {
	if s.managers == nil {
		return nil
	}
	// By id: the name may have changed, or passed to another machine, since the episode was written.
	userIDs, err := s.managers.MachineManagersByID(ctx, e.MachineID)
	if err != nil {
		return fmt.Errorf("list managers of machine %s: %w", e.MachineID, err)
	}
	title := fmt.Sprintf("Disk on %s at %s, over %s for %d minutes", e.MachineName, percentText(e.UsedPercent), percentText(e.LimitPercent), e.WindowMinutes)
	if kind == KindMachineRecovered {
		title = fmt.Sprintf("Disk on %s is back under %s", e.MachineName, percentText(e.LimitPercent))
	}
	return s.tellEach(ctx, userIDs, kind, notice{subjectType: SubjectMachine, subjectID: e.MachineID, subjectTitle: title})
}

// tokenRejectedTitle names what holds the token and the command that sets a new one; it never carries a token.
func tokenRejectedTitle(e secretref.TokenRejectedEvent) string {
	manager := secretref.ManagerName(e.Manager)
	arg := strings.ToLower(manager)
	switch e.Source {
	case secretref.SourceRunner:
		return fmt.Sprintf("The runner %s's %s token was rejected. Set a new one with `nexul runner %s %s`.", e.Name, manager, arg, e.Name)
	case secretref.SourceHost:
		return fmt.Sprintf("The automations host %s's %s token for workspace %s was rejected. Set a new one with `nexul automations %s %s --workspace %s`.", e.Name, manager, e.Workspace, arg, e.Name, e.Workspace)
	}
	return fmt.Sprintf("The server's %s token was rejected. Set a new one with `nexul server %s`.", manager, arg)
}

// onMeeting tells userIDs who still belong to the meeting's workspace about it; whoever made the change is left out, as
// for every notice.
func (s *NotificationService) onMeeting(ctx context.Context, e meetingEvent, kind Kind, title string, userIDs []string) error {
	return s.onMeetingTimes(ctx, e, kind, func(*time.Location) string { return title }, userIDs)
}

// onMeetingTimes is onMeeting with a title that tells a time, worded for each reader in their own timezone.
func (s *NotificationService) onMeetingTimes(ctx context.Context, e meetingEvent, kind Kind, title func(*time.Location) string, userIDs []string) error {
	if s.members != nil {
		members, err := s.members.ListMemberUserIDs(ctx, e.Meeting.WorkspaceID)
		if err != nil {
			return fmt.Errorf("list members of workspace %s: %w", e.Meeting.WorkspaceID, err)
		}
		userIDs = slices.DeleteFunc(slices.Clone(userIDs), func(id string) bool { return !slices.Contains(members, id) })
	}
	n := notice{subjectType: SubjectMeeting, subjectID: e.Meeting.ID, subjectTitle: e.Meeting.Title, workspaceID: e.Meeting.WorkspaceID, actorID: e.ActorID}
	zones, err := s.users.Timezones(ctx, userIDs)
	if err != nil {
		return fmt.Errorf("read the timezones of meeting %s's people: %w", e.Meeting.ID, err)
	}
	recipients := make([]recipient, 0, len(userIDs))
	for _, id := range userIDs {
		loc, err := time.LoadLocation(zones[id])
		if err != nil {
			loc = time.UTC
		}
		recipients = append(recipients, recipient{UserID: id, Kind: kind, Title: title(loc)})
	}
	return s.fanOut(ctx, evtKey(ctx), n, recipients)
}

// startsIn words how soon a meeting starts: "starts now", "starts in 10 minutes", "starts in 2 hours".
func startsIn(d time.Duration) string {
	minutes := int(math.Ceil(d.Minutes()))
	if minutes <= 0 {
		return "starts now"
	}
	if minutes == 1 {
		return "starts in 1 minute"
	}
	if minutes < 60 {
		return fmt.Sprintf("starts in %d minutes", minutes)
	}
	hours := int(math.Round(float64(minutes) / 60))
	if hours == 1 {
		return "starts in 1 hour"
	}
	if hours < 48 {
		return fmt.Sprintf("starts in %d hours", hours)
	}
	return fmt.Sprintf("starts in %d days", int(math.Round(float64(hours)/24)))
}

// notice is what one source event is about: its subject, the subject's workspace, and whose action it was.
type notice struct {
	subjectType  SubjectType
	subjectID    string
	subjectTitle string
	workspaceID  string
	projectID    string
	actorID      string
}

// notice resolves the subject's project to its workspace; a project deleted since the event leaves it unscoped.
func (s *NotificationService) notice(ctx context.Context, subjectType SubjectType, subjectID, subjectTitle, projectID, actorID string) (notice, error) {
	n := notice{subjectType: subjectType, subjectID: subjectID, subjectTitle: subjectTitle, projectID: projectID, actorID: actorID}
	if s.projects == nil || strings.TrimSpace(projectID) == "" {
		return n, nil
	}
	p, err := s.projects.Get(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return n, nil
	}
	if err != nil {
		return n, fmt.Errorf("resolve workspace of project %s: %w", projectID, err)
	}
	n.workspaceID = p.WorkspaceID
	return n, nil
}

// userIDForLogin resolves an event's actor login; an unknown login falls back to itself, since the tickets domain
// records the raw user id when its own lookup failed.
func (s *NotificationService) userIDForLogin(ctx context.Context, login string) (string, error) {
	login = strings.TrimSpace(login)
	if login == "" {
		return "", nil
	}
	u, err := s.users.GetUserByLogin(ctx, login)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && u == nil) {
		return login, nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve actor %s: %w", login, err)
	}
	return u.ID, nil
}

// recipient is one pending fan-out row: who by login or user id, the kind to create, and a title replacing the subject's.
type recipient struct {
	Login  string
	UserID string
	Kind   Kind
	Title  string
}

// fanOut creates one notification per known recipient in a single outbox transaction, idempotent per event; a
// person named twice keeps their first row.
func (s *NotificationService) fanOut(ctx context.Context, key string, n notice, recipients []recipient) error {
	now := s.now().UTC()
	seen := map[string]bool{}
	var toCreate []*Notification
	for _, r := range recipients {
		userID, err := s.recipientID(ctx, r)
		if err != nil {
			return err
		}
		if userID == "" || seen[userID] {
			continue
		}
		seen[userID] = true
		row := n.row(key, userID, r.Kind, now)
		if r.Title != "" {
			row.SubjectTitle = r.Title
		}
		toCreate = append(toCreate, row)
	}
	return s.create(ctx, n, toCreate)
}

// recipientID resolves a recipient to a user id; an unknown login is nobody to notify.
func (s *NotificationService) recipientID(ctx context.Context, r recipient) (string, error) {
	if id := strings.TrimSpace(r.UserID); id != "" {
		return id, nil
	}
	login := strings.TrimSpace(r.Login)
	if login == "" {
		return "", nil
	}
	user, err := s.users.GetUserByLogin(ctx, login)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve recipient %s: %w", login, err)
	}
	if user == nil {
		return "", nil
	}
	return strings.TrimSpace(user.ID), nil
}

// fanOutByUserID creates one notification per already-resolved user id, skipping fanOut's login lookup for
// recipient lists that came from a workspace-membership scan rather than a login.
func (s *NotificationService) fanOutByUserID(ctx context.Context, key string, n notice, kind Kind, userIDs []string) error {
	now := s.now().UTC()
	var toCreate []*Notification
	for _, uid := range userIDs {
		uid = strings.TrimSpace(uid)
		if uid == "" {
			continue
		}
		toCreate = append(toCreate, n.row(key, uid, kind, now))
	}
	return s.create(ctx, n, toCreate)
}

func (n notice) row(key, userID string, kind Kind, now time.Time) *Notification {
	return &Notification{
		ID:           key + ":" + userID,
		UserID:       userID,
		WorkspaceID:  n.workspaceID,
		Kind:         kind,
		SubjectType:  n.subjectType,
		SubjectID:    n.subjectID,
		SubjectTitle: n.subjectTitle,
		CreatedAt:    now,
	}
}

// create writes the rows with both outbox events; every fan-out passes through here, so the actor is dropped once for all kinds.
func (s *NotificationService) create(ctx context.Context, n notice, toCreate []*Notification) error {
	checked, unread := permissions.WithUnread(ctx)
	toCreate = slices.DeleteFunc(toCreate, func(row *Notification) bool {
		return row.UserID == n.actorID || !s.canOpen(checked, n, row.UserID)
	})
	if err := unread(); err != nil {
		return fmt.Errorf("read who a notice reaches: %w", err)
	}
	if len(toCreate) == 0 {
		return nil
	}
	tell := func(news []*Notification) []eventbus.OutboxEvent {
		created, push := noticeEvents(n, news)
		return []eventbus.OutboxEvent{created, push}
	}
	if err := s.repo.CreateMany(ctx, toCreate, tell); err != nil {
		return fmt.Errorf("create notifications: %w", err)
	}
	return nil
}

// noticeEvents are what rows' people hear: their open inboxes, and their phones.
func noticeEvents(n notice, rows []*Notification) (created, push eventbus.OutboxEvent) {
	items := make([]NotificationPushItem, 0, len(rows))
	userIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		items = append(items, NotificationPushItem{ID: row.ID, UserID: row.UserID, WorkspaceID: row.WorkspaceID, Page: row.Kind == KindOnCallPaged})
		userIDs = append(userIDs, row.UserID)
	}
	created = eventbus.OutboxEvent{ID: ids.New(), Topic: TopicNotificationCreated, Payload: NotificationCreatedEvent{UserIDs: userIDs, WorkspaceID: n.workspaceID, ProjectID: n.projectID}}
	push = eventbus.OutboxEvent{ID: ids.New(), Topic: TopicNotificationPushRequested, Payload: NotificationPushRequestedEvent{Notifications: items}}
	return created, push
}

// evtKey returns a stable per-event key for idempotent fan-out, injected by the composition root via the context.
func evtKey(ctx context.Context) string {
	if k, ok := ctx.Value(eventKeyCtx{}).(string); ok && k != "" {
		return k
	}
	return ids.New()
}

type eventKeyCtx struct{}

// CtxWithEventKey carries the source event ID the fan-out uses to derive idempotent notification IDs.
func CtxWithEventKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, eventKeyCtx{}, key)
}

// onSweepFinished words a sweep's counts as "Fix with AI swept 6 tickets: 4 finished, 1 asked, 1 failed"; a sweep
// with no runs has nobody to tell.
func (s *NotificationService) onSweepFinished(ctx context.Context, e sweepFinishedEvent) error {
	c := e.Sweep.Counts
	parts := []string{}
	for _, p := range []struct {
		n    int
		word string
	}{{c.Finished, "finished"}, {c.Asked, "asked"}, {c.Failed, "failed"}, {c.Skipped, "skipped"}, {c.DidntRun, "didn't run"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.word))
		}
	}
	total := c.Finished + c.Asked + c.Failed + c.Skipped + c.DidntRun
	noun := "tickets"
	if total == 1 {
		noun = "ticket"
	}
	title := fmt.Sprintf("%s swept %d %s: %s", e.Sweep.PlayLabel, total, noun, strings.Join(parts, ", "))
	n := notice{subjectType: SubjectSweep, subjectID: e.Sweep.ID, subjectTitle: title, workspaceID: e.Sweep.WorkspaceID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindSweepFinished, e.People)
}

// onApprovalRequested files the token owner's notice in the first workspace they belong to, as an instance notice is.
func (s *NotificationService) onApprovalRequested(ctx context.Context, e approvalRequestedEvent) error {
	workspaceID, err := s.firstWorkspace(ctx, e.UserID)
	if err != nil {
		return err
	}
	title := fmt.Sprintf("%s asks to run %s.", e.TokenName, e.Tool)
	n := notice{subjectType: SubjectApproval, subjectID: e.TokenID, subjectTitle: title, workspaceID: workspaceID}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindApprovalRequested, []string{e.UserID})
}
