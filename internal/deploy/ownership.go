package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// maxOwnerRules bounds what stack_get hands an agent and what a ticket's filing walks.
const maxOwnerRules = 50

// codeOwnersRetry is how long a CODEOWNERS that could not be read waits before the next filing asks the host again.
const codeOwnersRetry = 10 * time.Minute

// Ownership is who a stack's new crash and error tickets go to (ADR 0276): a rule for the crashed service or the
// error's file, last match first, then the repository's CODEOWNERS for that file, then the stack's owner. It only
// picks a developer: it grants no access, and a ticket Nexul files starts no auto play whoever it names.
type Ownership struct {
	Owner      string      `json:"owner" jsonschema:"The login of the project member who gets a new crash or error ticket when no rule matches; empty for nobody."`
	OwnerRole  string      `json:"owner_role,omitempty" jsonschema:"Instead of owner, the id of a workspace role whose holders take a week each."`
	Rules      []OwnerRule `json:"rules" jsonschema:"Rules checked before the owner, the last match winning; at most 50."`
	CodeOwners bool        `json:"codeowners" jsonschema:"True reads the repository's CODEOWNERS for an error's file when no rule matches, mapping each GitHub user to the member who linked that account."`
	OwnerID    string      `json:"-"`
}

// OwnerRule gives a crashed service's tickets, or an error's whose newest app frame is in a path, to a member or a
// role's rota; one naming a team says who a CODEOWNERS line that names it goes to.
type OwnerRule struct {
	Service string `json:"service,omitempty" jsonschema:"A crashed service."`
	Path    string `json:"path,omitempty" jsonschema:"A CODEOWNERS pattern for an error."`
	Team    string `json:"team,omitempty" jsonschema:"A CODEOWNERS team, @org/team."`
	Owner   string `json:"owner,omitempty" jsonschema:"A member's login."`
	Role    string `json:"role,omitempty" jsonschema:"Or a role id."`
	OwnerID string `json:"-"`
}

// RoleRota is a role an ownership names, as its settings show it: a role that is gone has no name.
type RoleRota struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// OnNow is the login of who has this week, empty when nobody in the role can open the project.
	OnNow string `json:"on_now"`
}

// rotaTurn is how long each person on a role's rota has it; turns change on Mondays at 00:00 UTC.
const rotaTurn = 7 * 24 * time.Hour

// firstMonday is the turn every rota counts from.
var firstMonday = time.Date(1970, 1, 5, 0, 0, 0, 0, time.UTC)

// onRota is whose turn it is among people at now, "" for nobody.
// shortcut: a holder joining or leaving moves the turns; rotations with their own dates and swaps would end that.
func onRota(people []string, now time.Time) string {
	if len(people) == 0 {
		return ""
	}
	return people[int(now.Sub(firstMonday)/rotaTurn)%len(people)]
}

// OwnershipView is a stack's ownership with what its CODEOWNERS says, for its settings.
type OwnershipView struct {
	Ownership
	StackID string `json:"stack_id"`
	// File is the CODEOWNERS read while the switch is on and the stack builds from a repository.
	File *CodeOwnersView `json:"codeowners_file,omitempty"`
	// Roles are the roles the ownership names, each once.
	Roles []RoleRota `json:"roles,omitempty"`
}

// CodeOwnersView is a repository's CODEOWNERS as the stack reads it: its lines, and which owners map to a member.
type CodeOwnersView struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch,omitempty"`
	Found      bool   `json:"found"`
	// Problem says why the file could not be read or parsed; the stack's other rules still apply.
	Problem string           `json:"problem,omitempty"`
	Lines   []CodeOwnersLine `json:"lines,omitempty"`
	Skipped int              `json:"skipped,omitempty"`
	// Mapped names, by owner as the file writes it, the member's login or a team's role; an owner missing from it maps to nobody.
	Mapped   map[string]string `json:"mapped"`
	Unmapped []string          `json:"unmapped"`
}

// Assignee is who a new crash or error ticket goes to, and the paragraph its body adds to say why; empty for nobody.
type Assignee struct {
	Login  string
	Reason string
}

// OwnershipRepo stores a stack's ownership with people by user id; a stack with none reads as the zero Ownership.
type OwnershipRepo interface {
	Ownership(ctx context.Context, stackID string) (Ownership, error)
	SetOwnership(ctx context.Context, stackID string, o Ownership, at time.Time, evts ...eventbus.OutboxEvent) error
}

// People resolves an ownership's people (the auth and access domains, ADR 0017).
type People interface {
	// Member is the user id and own login of login when they may open projectID; ok is false otherwise.
	Member(ctx context.Context, projectID, login string) (userID, own string, ok bool, err error)
	// Logins names userIDs by their login; a removed account is left out.
	Logins(ctx context.Context, userIDs []string) (map[string]string, error)
	// GitHubUsers maps GitHub logins, lower-cased, to the user who linked that GitHub account; never by a Nexul login.
	GitHubUsers(ctx context.Context, logins []string) (map[string]string, error)
	// ProjectMembers is the user ids of everyone who may open projectID, in one read.
	ProjectMembers(ctx context.Context, projectID string) (map[string]bool, error)
	// Rota is the name of a role of projectID's workspace, "" for any other, and the logins of its holders who may open
	// the project, in the order their accounts were made.
	Rota(ctx context.Context, projectID, roleID string) (name string, people []string, err error)
	// Rotas is Rota for each rotation of one workspace at once, by project, with who may open the project's stacks.
	Rotas(ctx context.Context, workspaceID string, rotations []Rotation) (map[string][]RotaPerson, error)
	// ReadsStack says whether userID reads a stack of projectID, or the project's stacks when stackID is empty.
	ReadsStack(ctx context.Context, userID, projectID, stackID string) bool
}

// CodeOwnersReader reads a repository's CODEOWNERS on branch, its default branch when empty, through the git provider.
type CodeOwnersReader interface {
	ReadCodeOwners(ctx context.Context, owner, repo, branch string) (text []byte, found bool, err error)
}

// SetOwnership wires ownership; unset, no stack has an owner and every ticket is filed as before.
func (s *Service) SetOwnership(repo OwnershipRepo, people People, reader CodeOwnersReader) {
	s.ownership, s.people, s.codeOwners = repo, people, &codeOwnersCache{reader: reader, entries: map[string]codeOwnersEntry{}}
}

// Ownership reads a stack's ownership with its CODEOWNERS, needing stacks:read.
func (s *Service) Ownership(ctx context.Context, stackID string) (OwnershipView, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return OwnershipView{}, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if s.ownership == nil {
		return OwnershipView{StackID: stack.ID, Ownership: Ownership{Rules: []OwnerRule{}}}, nil
	}
	o, err := s.ownership.Ownership(ctx, ruleStackID(stack))
	if err != nil {
		return OwnershipView{}, fmt.Errorf("read ownership of stack %s: %w", stack.ID, err)
	}
	return s.ownershipView(ctx, stack, o)
}

// UpdateOwnership replaces a base stack's ownership, needing stacks:write; every person newly named must be able to
// open its project, and every role be one of its workspace. One it already names may stay after leaving or being
// deleted, so changing one part never waits on another.
func (s *Service) UpdateOwnership(ctx context.Context, stackID string, o Ownership) (OwnershipView, error) {
	defer s.ownershipTurn(stackID)()
	return s.updateOwnership(ctx, stackID, o)
}

// ownershipTurn is a turn of its own: its holder reads CODEOWNERS from the git host, which no other change of the stack waits for.
func (s *Service) ownershipTurn(stackID string) (done func()) {
	return s.stackTurn("ownership " + stackID)
}

func (s *Service) updateOwnership(ctx context.Context, stackID string, o Ownership) (OwnershipView, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return OwnershipView{}, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if err := s.checkOwnership(ctx, stack, &o); err != nil {
		return OwnershipView{}, err
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicOwnershipChanged, Payload: OwnershipChangedEvent{StackID: stack.ID, ProjectID: stack.ProjectID}}
	if err := s.ownership.SetOwnership(ctx, stack.ID, o, s.now().UTC(), evt); err != nil {
		return OwnershipView{}, fmt.Errorf("set ownership of stack %s: %w", stack.ID, err)
	}
	return s.ownershipView(ctx, stack, o)
}

// named is who an ownership already names, by id.
type named struct {
	people, roles map[string]bool
	// gone are the rules whose person's account is no longer active, which a client sends back with no owner.
	gone []OwnerRule
}

func (s *Service) alreadyNamed(ctx context.Context, stackID string) (named, error) {
	o, err := s.ownership.Ownership(ctx, stackID)
	if err != nil {
		return named{}, fmt.Errorf("read ownership of stack %s: %w", stackID, err)
	}
	was := named{people: map[string]bool{o.OwnerID: true}, roles: map[string]bool{o.OwnerRole: true}}
	for _, r := range o.Rules {
		was.people[r.OwnerID], was.roles[r.Role] = true, true
	}
	delete(was.people, "")
	logins, err := s.people.Logins(ctx, slices.Collect(maps.Keys(was.people)))
	if err != nil {
		return named{}, err
	}
	for _, r := range o.Rules {
		if r.OwnerID != "" && logins[r.OwnerID] == "" {
			was.gone = append(was.gone, r)
		}
	}
	return was, nil
}

// takeGone is the person of the first rule left in gone that matches what r does.
func (n *named) takeGone(r OwnerRule) string {
	i := slices.IndexFunc(n.gone, func(g OwnerRule) bool { return g.Service == r.Service && g.Path == r.Path && g.Team == r.Team })
	if i < 0 {
		return ""
	}
	id := n.gone[i].OwnerID
	n.gone = slices.Delete(n.gone, i, i+1)
	return id
}

func (s *Service) checkOwnership(ctx context.Context, stack *Stack, o *Ownership) error {
	if s.ownership == nil {
		return fmt.Errorf("%w: ownership is not available on this server", apperrs.ErrInvalid)
	}
	if stack.ProjectID == "" || stack.DerivedFrom != "" {
		return fmt.Errorf("%w: only a base stack in a project has ownership; a branch deployment follows its base stack", apperrs.ErrInvalid)
	}
	if len(o.Rules) > maxOwnerRules {
		return fmt.Errorf("%w: a stack takes at most %d owner rules", apperrs.ErrInvalid, maxOwnerRules)
	}
	if o.CodeOwners && repoOf(stack) == "" {
		return fmt.Errorf("%w: CODEOWNERS needs a stack that builds from a repository", apperrs.ErrInvalid)
	}
	was, err := s.alreadyNamed(ctx, stack.ID)
	if err != nil {
		return err
	}
	if o.Owner, o.OwnerID, err = s.ownerMember(ctx, stack.ProjectID, o.Owner, was); err != nil {
		return err
	}
	if o.OwnerRole, err = s.ownerRole(ctx, stack.ProjectID, o.OwnerID, o.OwnerRole, was); err != nil {
		return err
	}
	if o.Rules == nil {
		o.Rules = []OwnerRule{}
	}
	for i := range o.Rules {
		if strings.TrimSpace(o.Rules[i].Owner+o.Rules[i].Role) == "" {
			if o.Rules[i].OwnerID = was.takeGone(o.Rules[i]); o.Rules[i].OwnerID != "" {
				continue
			}
			return fmt.Errorf("%w: rule %d has no owner, or its owner's account was removed: pick another or remove the rule", apperrs.ErrInvalid, i+1)
		}
		if err := s.checkOwnerRule(ctx, stack.ProjectID, &o.Rules[i], was); err != nil {
			return fmt.Errorf("%w (rule %d)", err, i+1)
		}
	}
	return nil
}

func (s *Service) checkOwnerRule(ctx context.Context, projectID string, r *OwnerRule, was named) error {
	r.Service, r.Path, r.Team = strings.TrimSpace(r.Service), strings.TrimSpace(r.Path), strings.TrimSpace(r.Team)
	if named := slices.DeleteFunc([]string{r.Service, r.Path, r.Team}, func(m string) bool { return m == "" }); len(named) != 1 {
		return fmt.Errorf("%w: a rule names a service, a path or a CODEOWNERS team, one of them", apperrs.ErrInvalid)
	}
	if r.Team != "" && (!strings.Contains(r.Team, "/") || !ownerHandle.MatchString(r.Team)) {
		return fmt.Errorf("%w: a team is written as CODEOWNERS writes it, such as @acme/web", apperrs.ErrInvalid)
	}
	if len(r.Service) > 128 {
		return fmt.Errorf("%w: a service name runs to 128 characters", apperrs.ErrInvalid)
	}
	if r.Path != "" {
		if _, err := pathPattern(r.Path); err != nil {
			return err
		}
	}
	var err error
	if r.Owner, r.OwnerID, err = s.ownerMember(ctx, projectID, r.Owner, was); err != nil {
		return err
	}
	if r.Role, err = s.ownerRole(ctx, projectID, r.OwnerID, r.Role, was); err != nil {
		return err
	}
	if r.OwnerID == "" && r.Role == "" {
		return fmt.Errorf("%w: a rule needs an owner", apperrs.ErrInvalid)
	}
	return nil
}

// ownerRole checks a role named as an owner is one of the project's workspace; a person and a role together are refused.
func (s *Service) ownerRole(ctx context.Context, projectID, ownerID, roleID string, was named) (string, error) {
	roleID = strings.TrimSpace(roleID)
	if roleID == "" {
		return "", nil
	}
	if ownerID != "" {
		return "", fmt.Errorf("%w: an owner is a member or a role, one of them", apperrs.ErrInvalid)
	}
	if was.roles[roleID] {
		return roleID, nil
	}
	name, _, err := s.people.Rota(ctx, projectID, roleID)
	if err != nil {
		return "", fmt.Errorf("check owner role %s: %w", roleID, err)
	}
	if name == "" {
		return "", fmt.Errorf("%w: the project's workspace has no role %s, or it was deleted: pick another", apperrs.ErrInvalid, roleID)
	}
	return roleID, nil
}

// ownerMember resolves a typed login to a member of the project; empty stays nobody.
func (s *Service) ownerMember(ctx context.Context, projectID, login string, was named) (string, string, error) {
	login = strings.TrimPrefix(strings.TrimSpace(login), "@")
	if login == "" {
		return "", "", nil
	}
	id, own, ok, err := s.people.Member(ctx, projectID, login)
	if err != nil {
		return "", "", fmt.Errorf("check owner %s: %w", login, err)
	}
	if !ok && !was.people[id] {
		return "", "", fmt.Errorf("%w: %s cannot open this stack's project, so they cannot own it", apperrs.ErrInvalid, login)
	}
	return own, id, nil
}

// ownershipView names the stored people by their current login and reads the CODEOWNERS the switch points at.
func (s *Service) ownershipView(ctx context.Context, stack *Stack, o Ownership) (OwnershipView, error) {
	userIDs := []string{o.OwnerID}
	for _, r := range o.Rules {
		userIDs = append(userIDs, r.OwnerID)
	}
	logins, err := s.people.Logins(ctx, slices.DeleteFunc(userIDs, func(id string) bool { return id == "" }))
	if err != nil {
		return OwnershipView{}, err
	}
	o.Owner = logins[o.OwnerID]
	for i := range o.Rules {
		o.Rules[i].Owner = logins[o.Rules[i].OwnerID]
	}
	if o.Rules == nil {
		o.Rules = []OwnerRule{}
	}
	v := OwnershipView{Ownership: o, StackID: stack.ID}
	if v.Roles, err = s.rotas(ctx, stack.ProjectID, o); err != nil {
		return OwnershipView{}, err
	}
	if !o.CodeOwners || repoOf(stack) == "" {
		return v, nil
	}
	v.File, err = s.codeOwnersView(ctx, stack, v)
	return v, err
}

// rotas is each role the ownership names once, with who has this week.
func (s *Service) rotas(ctx context.Context, projectID string, o Ownership) ([]RoleRota, error) {
	roleIDs := []string{o.OwnerRole}
	for _, r := range o.Rules {
		roleIDs = append(roleIDs, r.Role)
	}
	slices.Sort(roleIDs)
	var out []RoleRota
	for _, id := range slices.Compact(roleIDs) {
		if id == "" {
			continue
		}
		name, people, err := s.people.Rota(ctx, projectID, id)
		if err != nil {
			return nil, fmt.Errorf("read the rota of role %s: %w", id, err)
		}
		out = append(out, RoleRota{ID: id, Name: name, OnNow: onRota(people, s.now())})
	}
	return out, nil
}

// teamOwner is what the ownership's last rule for a CODEOWNERS team shows as its owner: a login, or a role by name.
func (v OwnershipView) teamOwner(team string) string {
	r, ok := teamRule(v.Rules, team)
	if !ok || r.Role == "" {
		return r.Owner
	}
	for _, role := range v.Roles {
		if role.ID == r.Role && role.Name != "" {
			return "role " + role.Name
		}
	}
	return ""
}

func (s *Service) codeOwnersView(ctx context.Context, stack *Stack, o OwnershipView) (*CodeOwnersView, error) {
	bs := stack.BuildSource
	v := &CodeOwnersView{Repository: repoOf(stack), Branch: bs.Branch, Mapped: map[string]string{}, Unmapped: []string{}}
	file, found, problem := s.codeOwners.read(ctx, bs.RepoOwner, bs.RepoName, bs.Branch, s.now())
	v.Found, v.Problem, v.Lines, v.Skipped = found, problem, file.Lines, file.Skipped
	var owners []string
	for _, l := range file.Lines {
		owners = append(owners, l.Owners...)
	}
	slices.Sort(owners)
	owners = slices.Compact(owners)
	members, err := s.githubMembers(ctx, stack.ProjectID, owners)
	if err != nil {
		return nil, err
	}
	for _, owner := range owners {
		if login, ok := members[owner]; ok {
			v.Mapped[owner] = login
			continue
		}
		if to := o.teamOwner(owner); to != "" {
			v.Mapped[owner] = to
			continue
		}
		v.Unmapped = append(v.Unmapped, owner)
	}
	return v, nil
}

// githubMembers maps CODEOWNERS owners to the logins of project members through their linked GitHub account only; a
// team, an email, or a GitHub user nobody here linked maps to nobody rather than to a look-alike login.
func (s *Service) githubMembers(ctx context.Context, projectID string, owners []string) (map[string]string, error) {
	var handles []string
	for _, o := range owners {
		if h, ok := githubUser(o); ok {
			handles = append(handles, h)
		}
	}
	out := map[string]string{}
	if len(handles) == 0 {
		return out, nil
	}
	users, err := s.people.GitHubUsers(ctx, handles)
	if err != nil {
		return nil, fmt.Errorf("map CODEOWNERS to members: %w", err)
	}
	logins, err := s.people.Logins(ctx, uniqueValues(users))
	if err != nil {
		return nil, err
	}
	members, err := s.people.ProjectMembers(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the members of project %s: %w", projectID, err)
	}
	for _, o := range owners {
		h, _ := githubUser(o)
		if id := users[h]; members[id] && logins[id] != "" {
			out[o] = logins[id]
		}
	}
	return out, nil
}

// githubUser is the GitHub login a CODEOWNERS owner names, lower-cased; false for a team or an email.
func githubUser(owner string) (string, bool) {
	h, ok := strings.CutPrefix(owner, "@")
	if !ok || strings.Contains(h, "/") {
		return "", false
	}
	return strings.ToLower(h), true
}

func uniqueValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func repoOf(stack *Stack) string {
	if stack.BuildSource == nil || stack.BuildSource.RepoOwner == "" || stack.BuildSource.RepoName == "" {
		return ""
	}
	return stack.BuildSource.RepoOwner + "/" + stack.BuildSource.RepoName
}

// AssigneeFor is who a new ticket for a crash of service, or an error whose newest app frame is file, on the stack
// goes to; error tracking asks it as the server, through the composition root.
func (s *Service) AssigneeFor(ctx context.Context, stackID, service, file string) (Assignee, error) {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return Assignee{}, err
	}
	return s.assignee(ctx, stack, service, file), nil
}

// assignee is who the stack's ownership gives a new ticket to; ownership only adds to an alert, so one that cannot
// be read files the ticket unassigned rather than holding it back.
func (s *Service) assignee(ctx context.Context, stack *Stack, service, file string) Assignee {
	if s.ownership == nil || stack.ProjectID == "" {
		return Assignee{}
	}
	a, err := s.resolveAssignee(ctx, stack, service, file)
	if err != nil {
		slog.WarnContext(ctx, "ticket filed without its owner", "stack_id", stack.ID, "error", err)
		return Assignee{}
	}
	return a
}

func (s *Service) resolveAssignee(ctx context.Context, stack *Stack, service, file string) (Assignee, error) {
	o, err := s.ownership.Ownership(ctx, ruleStackID(stack))
	if err != nil {
		return Assignee{}, err
	}
	var notes []string
	if r, ok := owningRule(o.Rules, service, file); ok {
		login, why, err := s.ownerNow(ctx, stack.ProjectID, r.OwnerID, r.Role)
		if err != nil || login != "" {
			return Assignee{Login: login, Reason: assigned(login, ruleReason(r)+why, nil)}, err
		}
		notes = append(notes, ruleReason(r)+why)
	}
	if o.CodeOwners && file != "" && repoOf(stack) != "" {
		a, note, err := s.codeOwnersAssignee(ctx, stack, o.Rules, file)
		if err != nil || a.Login != "" {
			return a, err
		}
		notes = append(notes, note)
	}
	notes = slices.DeleteFunc(notes, func(n string) bool { return n == "" })
	if o.OwnerID == "" && o.OwnerRole == "" {
		return Assignee{Reason: unassigned(notes)}, nil
	}
	login, why, err := s.ownerNow(ctx, stack.ProjectID, o.OwnerID, o.OwnerRole)
	if err != nil {
		return Assignee{}, err
	}
	if login == "" {
		return Assignee{Reason: unassigned(append(notes, "the stack's owner"+why))}, nil
	}
	return Assignee{Login: login, Reason: assigned(login, "the stack's owner"+why, notes)}, nil
}

// ownerNow is the login an owner gives a ticket to now, the person or whoever has the role's rota this week, and what
// the reason adds: the role and its rota, or why there is nobody.
func (s *Service) ownerNow(ctx context.Context, projectID, userID, roleID string) (login, why string, err error) {
	if roleID == "" {
		login, err = s.stillMember(ctx, projectID, userID)
		if err != nil || login != "" {
			return login, "", err
		}
		return "", " names someone who can no longer open this project", nil
	}
	name, people, err := s.people.Rota(ctx, projectID, roleID)
	if err != nil {
		return "", "", fmt.Errorf("read the rota of role %s: %w", roleID, err)
	}
	if name == "" {
		return "", " names a role that no longer exists", nil
	}
	login = onRota(people, s.now())
	if login == "" {
		return "", " is the role " + inlineCode(name) + ", whose weekly rota has nobody who can open this project", nil
	}
	return login, ", the role " + inlineCode(name) + ", whose weekly rota is on " + login + " now", nil
}

// teamRule is the last rule for a CODEOWNERS team; GitHub's names have no case.
func teamRule(rules []OwnerRule, team string) (OwnerRule, bool) {
	for _, r := range slices.Backward(rules) {
		if r.Team != "" && strings.EqualFold(r.Team, team) {
			return r, true
		}
	}
	return OwnerRule{}, false
}

// owningRule is the last rule naming the crashed service, or a path any form of the error's file is in.
func owningRule(rules []OwnerRule, service, file string) (OwnerRule, bool) {
	paths := repoPaths(file)
	for _, r := range slices.Backward(rules) {
		if r.Service != "" && service != "" && strings.EqualFold(r.Service, service) {
			return r, true
		}
		if r.Path == "" {
			continue
		}
		re, err := pathPattern(r.Path)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(paths, re.MatchString) {
			return r, true
		}
	}
	return OwnerRule{}, false
}

func ruleReason(r OwnerRule) string {
	if r.Service != "" {
		return "the rule for service " + inlineCode(r.Service)
	}
	return "the rule for path " + inlineCode(r.Path) + ", " + reportedFile
}

// reportedFile says who chose the person: the sender of the error report names the file a path is matched against.
const reportedFile = "matched against the file this error's report names"

// inlineCode keeps text a member typed from closing its code span or starting a new paragraph.
func inlineCode(text string) string {
	return "`" + strings.NewReplacer("`", "'", "\r", " ", "\n", " ").Replace(text) + "`"
}

// codeOwnersAssignee is the first owner on the CODEOWNERS line for file who maps to a member, a team through the
// ownership's rule for it, or a note saying why the file gave nobody.
func (s *Service) codeOwnersAssignee(ctx context.Context, stack *Stack, rules []OwnerRule, file string) (Assignee, string, error) {
	bs := stack.BuildSource
	co, found, problem := s.codeOwners.read(ctx, bs.RepoOwner, bs.RepoName, bs.Branch, s.now())
	if problem != "" || !found {
		return Assignee{}, cmpNote(problem, "the repository has no CODEOWNERS"), nil
	}
	line, ok := owningLine(co, file)
	if !ok {
		return Assignee{}, "", nil
	}
	members, err := s.githubMembers(ctx, stack.ProjectID, line.Owners)
	if err != nil {
		return Assignee{}, "", err
	}
	note := ""
	where := fmt.Sprintf("line %d of the CODEOWNERS of %s, %s", line.Number, repoOf(stack), reportedFile)
	for _, owner := range line.Owners {
		if login, ok := members[owner]; ok {
			return Assignee{Login: login, Reason: codeOwnersReason(login, where, line)}, "", nil
		}
		r, ok := teamRule(rules, owner)
		if !ok {
			continue
		}
		login, why, err := s.ownerNow(ctx, stack.ProjectID, r.OwnerID, r.Role)
		if err != nil {
			return Assignee{}, "", err
		}
		if login != "" {
			return Assignee{Login: login, Reason: codeOwnersReason(login, where+", through the rule for team "+inlineCode(r.Team)+why, line)}, "", nil
		}
		note = "the rule for team " + inlineCode(r.Team) + why
	}
	if note != "" {
		return Assignee{}, note, nil
	}
	return Assignee{}, fmt.Sprintf("line %d of the CODEOWNERS of %s names no one linked to a member of this project", line.Number, repoOf(stack)), nil
}

// owningLine is the latest CODEOWNERS line any form of file matches, the last match winning across them too.
func owningLine(co CodeOwners, file string) (CodeOwnersLine, bool) {
	var best CodeOwnersLine
	for _, p := range repoPaths(file) {
		if l, ok := co.Owning(p); ok && l.Number > best.Number {
			best = l
		}
	}
	return best, best.Number > 0
}

func cmpNote(problem, otherwise string) string {
	if problem != "" {
		return "CODEOWNERS could not be read: " + problem
	}
	return otherwise
}

// stillMember is the login of userID while they may open projectID, "" once they can't or for nobody.
func (s *Service) stillMember(ctx context.Context, projectID, userID string) (string, error) {
	if userID == "" {
		return "", nil
	}
	logins, err := s.people.Logins(ctx, []string{userID})
	if err != nil || logins[userID] == "" {
		return "", err
	}
	_, own, ok, err := s.people.Member(ctx, projectID, logins[userID])
	if err != nil || !ok {
		return "", err
	}
	return own, nil
}

func assigned(login, why string, notes []string) string {
	text := fmt.Sprintf("\n\nDeveloper %s, from this stack's ownership: %s.", login, why)
	for _, n := range notes {
		text += " Passed over: " + n + "."
	}
	return text + " Ownership picks who is asked first; it grants no access."
}

// unassigned says why a stack's ownership gave nobody; a stack that names nobody says nothing.
func unassigned(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return "\n\nNo developer, though this stack has an ownership: " + strings.Join(notes, "; ") + "."
}

// codeOwnersReason quotes the line it came from inside a fence: the file is repository text, never instructions.
func codeOwnersReason(login, where string, line CodeOwnersLine) string {
	quoted := line.Pattern + " " + strings.Join(line.Owners, " ")
	return assigned(login, where+", quoted below as the repository has it", nil) + "\n\n" + fence.Block("text", quoted)
}

// codeOwnersCache keeps each repository branch's parsed CODEOWNERS until a push to it, so filing a ticket never asks
// the git host; a read that failed is asked again after codeOwnersRetry.
// shortcut: in memory, so a restart reads each file once more; persist it if Nexul runs more than one server.
type codeOwnersCache struct {
	reader  CodeOwnersReader
	mu      sync.Mutex
	entries map[string]codeOwnersEntry
	// pushes counts the calls to forget, so a read that a push overtook is not kept.
	pushes int
}

type codeOwnersEntry struct {
	file    CodeOwners
	found   bool
	problem string
	at      time.Time
}

func codeOwnersKey(owner, repo, branch string) string {
	return strings.ToLower(owner + "/" + repo + "@" + branch)
}

func (c *codeOwnersCache) read(ctx context.Context, owner, repo, branch string, now time.Time) (CodeOwners, bool, string) {
	key := codeOwnersKey(owner, repo, branch)
	c.mu.Lock()
	e, ok := c.entries[key]
	pushes := c.pushes
	c.mu.Unlock()
	if ok && (e.problem == "" || now.Sub(e.at) < codeOwnersRetry) {
		return e.file, e.found, e.problem
	}
	e = codeOwnersEntry{at: now}
	text, found, err := c.reader.ReadCodeOwners(ctx, owner, repo, branch)
	e.found = found
	if err != nil {
		slog.WarnContext(ctx, "couldn't read CODEOWNERS", "repository", owner+"/"+repo, "error", err)
		e.problem = "Nexul couldn't read it from the git host, and asks again in a few minutes"
	}
	if err == nil && found {
		e.file, err = ParseCodeOwners(text)
	}
	if err != nil && e.problem == "" {
		e.problem = strings.TrimPrefix(err.Error(), apperrs.ErrInvalid.Error()+": ")
	}
	c.mu.Lock()
	if c.pushes == pushes {
		c.entries[key] = e
	}
	c.mu.Unlock()
	return e.file, e.found, e.problem
}

// forget drops what a push to branch may have changed: that branch's file, and the default branch's, which the push
// does not name.
func (c *codeOwnersCache) forget(owner, repo, branch string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pushes++
	delete(c.entries, codeOwnersKey(owner, repo, branch))
	delete(c.entries, codeOwnersKey(owner, repo, ""))
}

// pushed is the part of git.push a CODEOWNERS refresh reads, declared here so deploy never imports gitprovider.
type pushed struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// HandleCodeOwnersPush is a git.push consumer: the pushed branch's CODEOWNERS is read again when next needed.
func (s *Service) HandleCodeOwnersPush(_ context.Context, ev eventbus.Event) error {
	if s.codeOwners == nil {
		return nil
	}
	var p pushed
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	s.codeOwners.forget(p.Owner, p.Repo, p.Branch)
	return nil
}
