package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// accessPlayWorkspaceResolver reads from the repo directly to avoid recursing into a permission check;
// unlike a doc, a play already carries its own workspace id (ticket 21).
type accessPlayWorkspaceResolver struct {
	plays *storage.PlaysRepo
}

func (a accessPlayWorkspaceResolver) WorkspaceIDForPlay(ctx context.Context, playID string) (string, error) {
	return fieldOf(ctx, playID, a.plays.Get, func(p *plays.Play) string { return p.WorkspaceID })
}

// accessChannelWorkspaceResolver reads a channel from the repo directly, past the chat domain's own checks; a DM or a
// thread carries no channel rules.
type accessChannelWorkspaceResolver struct {
	chat *storage.ChatRepo
}

func (a accessChannelWorkspaceResolver) ChannelScope(ctx context.Context, channelID string) (access.ChannelScope, error) {
	c, err := a.chat.GetConversation(ctx, channelID)
	if err != nil {
		return access.ChannelScope{}, err
	}
	if c.Kind != chat.KindChannel && c.Kind != chat.KindVoiceChannel {
		return access.ChannelScope{}, fmt.Errorf("%w: %s is not a channel", apperrs.ErrNotFound, channelID)
	}
	return access.ChannelScope{WorkspaceID: c.WorkspaceID, Private: c.Private, MemberIDs: c.ParticipantIDs}, nil
}

// accessRoleWorkspaceResolver reads a role's workspace from the repo directly, past the roles domain's own checks.
type accessRoleWorkspaceResolver struct {
	roles *storage.RolesRepo
}

func (a accessRoleWorkspaceResolver) WorkspaceIDForRole(ctx context.Context, roleID string) (string, error) {
	return fieldOf(ctx, roleID, a.roles.Get, func(r *roles.Role) string { return r.WorkspaceID })
}

func (a accessRoleWorkspaceResolver) HeldRole(ctx context.Context, roleID string) (access.HeldRole, error) {
	r, err := a.roles.Get(ctx, roleID)
	if err != nil {
		return access.HeldRole{}, err
	}
	return access.HeldRole{ID: r.ID, IsOwner: r.IsOwnerRole, Permissions: r.Permissions}, nil
}

// accessNames reads what a source sentence names from storage, past every permission check: the sentence is about
// an answer already given.
type accessNames struct {
	store *storage.Store
}

func (a accessNames) Name(ctx context.Context, entityType, id string) (string, error) {
	switch entityType {
	case "workspace":
		return fieldOf(ctx, id, a.store.Workspaces.Get, func(w *tenancy.Workspace) string { return w.Name })
	case "project":
		return fieldOf(ctx, id, a.store.Projects.Get, func(p *workspace.Project) string { return p.Name })
	case "doc":
		return fieldOf(ctx, id, a.store.Docs.GetByID, func(d *docs.Doc) string { return d.Title })
	case "folder":
		return fieldOf(ctx, id, a.store.Docs.GetFolder, func(f *docs.Folder) string { return f.Name })
	case "machine":
		return fieldOf(ctx, id, a.store.Machines.Get, func(m *runner.Machine) string { return m.Name })
	case "stack":
		return fieldOf(ctx, id, a.store.Stacks.GetByID, func(st *deploy.Stack) string { return st.Name })
	case "play":
		return fieldOf(ctx, id, a.store.Plays.Get, func(p *plays.Play) string { return p.Label })
	case "channel":
		return fieldOf(ctx, id, a.store.Chat.GetConversation, func(c *chat.Conversation) string { return "#" + c.Name })
	case access.TargetRole:
		return fieldOf(ctx, id, a.store.Roles.Get, func(r *roles.Role) string { return r.Name })
	case access.TargetPerson:
		return fieldOf(ctx, id, a.store.Users.GetUserByID, personName)
	}
	return "", nil
}

// personName is how someone is shown: the name they set, else their provider's, and their login only with neither,
// since that is the email of a Google or Discord account.
func personName(u *auth.User) string {
	if u.DisplayName != nil && *u.DisplayName != "" {
		return *u.DisplayName
	}
	if u.Name != "" {
		return u.Name
	}
	return u.Login
}

// fieldOf reads one record with get and returns the field asked for.
func fieldOf[T any](ctx context.Context, id string, get func(context.Context, string) (T, error), field func(T) string) (string, error) {
	v, err := get(ctx, id)
	if err != nil {
		return "", err
	}
	return field(v), nil
}

// found reads the error of a lookup by id: not found is a no, any other failure stays one.
func found(err error) (bool, error) {
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func workspaceOfProject(p *workspace.Project) string { return p.WorkspaceID }

// accessDocWorkspaceResolver reads from the repo directly to avoid recursing into a permission check.
type accessDocWorkspaceResolver struct {
	docs *storage.DocsRepo
}

func (a accessDocWorkspaceResolver) DocScopes(ctx context.Context, docIDs []string) (map[string]access.DocScope, error) {
	return a.docs.ScopesOf(ctx, docIDs)
}

func (a accessDocWorkspaceResolver) FolderScope(ctx context.Context, folderID string) (access.DocScope, error) {
	return a.docs.FolderScope(ctx, folderID)
}

// accessStackScopes reads where a stack lives from the repo directly, past the deploy domain's own checks.
type accessStackScopes struct {
	stacks *storage.StacksRepo
}

func (a accessStackScopes) StackScope(ctx context.Context, stackID string) (access.StackScope, error) {
	return a.stacks.RuleScope(ctx, stackID)
}

// accessMachines lists the machines from storage, past the runner domain's own checks.
type accessMachines struct {
	machines *storage.MachinesRepo
}

func (a accessMachines) MachineIDs(ctx context.Context) ([]string, error) {
	ms, err := a.machines.List(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ms))
	for i, m := range ms {
		ids[i] = m.ID
	}
	return ids, nil
}

func (a accessMachines) MachineIDByName(ctx context.Context, name string) (string, error) {
	return fieldOf(ctx, name, a.machines.GetByName, func(m *runner.Machine) string { return m.ID })
}

// accessUsers adapts UsersRepo to access's Users interface, mapping auth.User to access.User (ADR 0017).
type accessUsers struct {
	users *storage.UsersRepo
}

func (a accessUsers) ListUsers(ctx context.Context) ([]*access.User, error) {
	us, err := a.users.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*access.User, 0, len(us))
	for _, u := range us {
		out = append(out, mapAccessUser(u))
	}
	return out, nil
}

func (a accessUsers) UsersByID(ctx context.Context, ids []string) ([]*access.User, error) {
	us, err := a.users.UsersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*access.User, 0, len(us))
	for _, u := range us {
		out = append(out, mapAccessUser(u))
	}
	return out, nil
}

func mapAccessUser(u *auth.User) *access.User {
	return &access.User{ID: u.ID, Login: u.Login, Name: u.Name}
}

// accessScopes reads projects and memberships from storage: a check that went through a gated use-case would
// ask itself for permission.
type accessScopes struct {
	projects *storage.ProjectsRepo
	members  *storage.WorkspaceMembersRepo
}

func (a accessScopes) WorkspaceIDForProject(ctx context.Context, projectID string) (string, error) {
	return fieldOf(ctx, projectID, a.projects.Get, workspaceOfProject)
}

func (a accessScopes) ProjectIDs(ctx context.Context, workspaceID string) ([]string, error) {
	ps, err := a.projects.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	return ids, nil
}

func (a accessScopes) ProjectIDsIn(ctx context.Context, workspaceIDs []string) (map[string][]string, error) {
	return a.projects.IDsByWorkspace(ctx, workspaceIDs)
}

func (a accessScopes) WorkspaceIDsForUser(ctx context.Context, userID string) ([]string, error) {
	return a.members.WorkspaceIDs(ctx, userID)
}

// workspaceTicketProjects reads a ticket's project from storage for the workspace domain's ticket moves (ADR 0017).
type workspaceTicketProjects struct {
	tickets *storage.TicketsRepo
}

func (a workspaceTicketProjects) ProjectOfTicket(ctx context.Context, ticketID string) (string, error) {
	return fieldOf(ctx, ticketID, a.tickets.GetByID, func(t *tickets.Ticket) string { return t.ProjectID })
}

// threadSubjects reads the ticket or doc a thread is about from storage, for the notices its messages' mentions give (ADR 0017).
type threadSubjects struct {
	chat    *storage.ChatRepo
	tickets *storage.TicketsRepo
	docs    *storage.DocsRepo
}

func (a threadSubjects) ThreadSubject(ctx context.Context, conversationID string) (workspace.ThreadSubject, error) {
	c, err := a.chat.GetConversation(ctx, conversationID)
	if err != nil {
		return workspace.ThreadSubject{}, err
	}
	switch c.Kind {
	case chat.KindTicketThread:
		t, err := a.tickets.GetByID(ctx, c.TicketID)
		if err != nil {
			return workspace.ThreadSubject{}, err
		}
		return workspace.ThreadSubject{Type: workspace.SubjectTicket, ID: t.ID, Title: t.ShownTitle(), ProjectID: t.ProjectID}, nil
	case chat.KindDocThread:
		d, err := a.docs.GetByID(ctx, c.DocID)
		if err != nil {
			return workspace.ThreadSubject{}, err
		}
		return workspace.ThreadSubject{Type: workspace.SubjectDoc, ID: d.ID, Title: d.Title, ProjectID: d.ProjectID}, nil
	}
	return workspace.ThreadSubject{}, nil
}

// projectEntityGate resolves a repository or a ticket to its project from storage, then asks access for the action
// in that project's workspace; a repository no project links, or an unknown ticket, is not found.
type projectEntityGate struct {
	access   *access.Service
	projects *storage.ProjectsRepo
	tickets  *storage.TicketsRepo
}

func (g projectEntityGate) RequireRepo(ctx context.Context, owner, name string, action permissions.Action) error {
	if identity.Internal(ctx) {
		return nil
	}
	ref, err := g.projects.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return err
	}
	return g.access.RequireProject(ctx, ref.ProjectID, action)
}

func (g projectEntityGate) RequireTicket(ctx context.Context, ticketID string, action permissions.Action) error {
	if identity.Internal(ctx) {
		return nil
	}
	t, err := g.tickets.GetByID(ctx, ticketID)
	if err != nil {
		return err
	}
	return g.access.RequireProject(ctx, t.ProjectID, action)
}

// RequireProject is RequireTicket for a caller that has loaded the ticket and so knows its project.
func (g projectEntityGate) RequireProject(ctx context.Context, projectID string, action permissions.Action) error {
	if identity.Internal(ctx) {
		return nil
	}
	return g.access.RequireProject(ctx, projectID, action)
}

// RequireTickets is RequireTicket for many tickets, asking access once per project rather than once per ticket.
func (g projectEntityGate) RequireTickets(ctx context.Context, ticketIDs []string, action permissions.Action) (map[string]bool, error) {
	out := make(map[string]bool, len(ticketIDs))
	if identity.Internal(ctx) {
		for _, id := range ticketIDs {
			out[id] = true
		}
		return out, nil
	}
	projectOf, err := g.tickets.ProjectsOf(ctx, ticketIDs)
	if err != nil {
		return nil, err
	}
	known := slices.Collect(maps.Keys(projectOf))
	allowed, err := permissions.Filter(known, func(id string) string { return projectOf[id] }, func(projectID string) error {
		return g.access.RequireProject(ctx, projectID, action)
	})
	if err != nil {
		return nil, err
	}
	for _, id := range allowed {
		out[id] = true
	}
	return out, nil
}

// chatPullRequests answers whether a line comment may name a pull request: linked to the thread's ticket, in a repository
// whose source code the caller may read.
type chatPullRequests struct {
	gate projectEntityGate
}

func (a chatPullRequests) Commentable(ctx context.Context, ticketID, repo string, number int) error {
	links, err := a.gate.tickets.ListPRLinks(ctx, ticketID)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.Number == number && strings.EqualFold(l.Owner+"/"+l.Repo, repo) {
			return a.gate.RequireRepo(ctx, l.Owner, l.Repo, permissions.ReposCode)
		}
	}
	return fmt.Errorf("%w: pull request %s#%d is not linked to the ticket", apperrs.ErrInvalid, repo, number)
}

// chatTicketRefs names the tickets a message list links to, only those the caller reads, in one lookup per list.
type chatTicketRefs struct {
	gate projectEntityGate
}

func (a chatTicketRefs) TicketRefs(ctx context.Context, ticketIDs []string) (map[string]chat.TicketRef, error) {
	readable, err := a.gate.RequireTickets(ctx, ticketIDs, permissions.TicketsRead)
	if err != nil {
		return nil, err
	}
	refs, err := a.gate.tickets.RefsOf(ctx, slices.Collect(maps.Keys(readable)))
	if err != nil {
		return nil, err
	}
	out := make(map[string]chat.TicketRef, len(refs))
	for id, ref := range refs {
		out[id] = chat.TicketRef(ref)
	}
	return out, nil
}

// ticketProjectPeople resolves a ticket person's login to their account and asks access whether they may open the
// project; a login nobody signed in with stays accepted as typed, as before people were checked.
type ticketProjectPeople struct {
	users  userLookupGate
	access *access.Service
}

func (g ticketProjectPeople) MayOpen(ctx context.Context, login, projectID string) (tickets.Person, bool, error) {
	userID, found, err := g.users.UserIDForLogin(ctx, login)
	if err != nil || !found {
		return tickets.Person{Login: login}, !found, err
	}
	own, err := g.users.LoginForUserID(ctx, userID)
	if err != nil {
		return tickets.Person{}, false, fmt.Errorf("read the login of %s: %w", userID, err)
	}
	opens, err := mayOpen(ctx, g.access, userID, projectID)
	return tickets.Person{ID: userID, Login: own}, opens, err
}

// mayOpen is whether userID may open the project, for a caller that keeps the answer: a failed read is no "no" to it.
func mayOpen(ctx context.Context, svc *access.Service, userID, projectID string) (bool, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) (bool, error) {
		return svc.CanInProject(ctx, userID, projectID, permissions.Member), nil
	})
}
