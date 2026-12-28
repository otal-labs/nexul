package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// Config wires the repository use-cases.
type Config struct {
	Gate Gate
	// People reads GitHub as the person asking, with their own token: every list, search and scan (ADR 0147).
	People People
	// Hosts reads the other git hosts workspaces connected; nil has none.
	Hosts         Hosts
	Installations InstallationLister
	// Accounts reads GitHub as the App, for background work on attached repositories only.
	Accounts AccountResolver
	Store    InstallationStore
}

// Service is the repository use-case layer: the wizard's list and scan, what attaching a repository links, and the
// installations a person sees.
type Service struct {
	cfg     Config
	planner Planner
}

// Planner has machine read owner/name at ref for how it would be built without a Dockerfile, once the caller may deploy there.
type Planner interface {
	PlanBuild(ctx context.Context, workspaceID, machine, owner, name, ref string) (*BuildPlan, error)
}

// SetPlanner gives the service the runners, which exist only after it.
func (s *Service) SetPlanner(p Planner) { s.planner = p }

// NewService wires the repository use-cases.
func NewService(cfg Config) *Service {
	return &Service{cfg: cfg}
}

// view is GitHub as the caller's own token shows it; a caller with no GitHub link gets the error saying how to connect.
// Someone viewing as them never reads through their token.
func (s *Service) view(ctx context.Context) (GitHubView, error) {
	if identity.InView(ctx) {
		return nil, fmt.Errorf("%w: another member's GitHub account is theirs alone", apperrors.ErrNotFound)
	}
	return s.cfg.People.GitHubView(ctx, actorID(ctx))
}

// Scan reads owner/name with the caller's own GitHub token, so a scan reaches only what they can open themselves.
// With a machine, a repository that has neither a compose file nor a Dockerfile is also read there, for its build plan.
func (s *Service) Scan(ctx context.Context, workspaceID, owner, name, ref, machine string) (*ScanResult, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return nil, err
	}
	if _, key := repohost.Split(owner); key != "" {
		v, err := s.hostView(ctx, workspaceID, key)
		if err != nil {
			return nil, err
		}
		return s.scanAndPlan(ctx, v, workspaceID, owner, name, ref, machine)
	}
	if _, err := s.wizardWorkspaces(ctx, workspaceID); err != nil {
		return nil, err
	}
	v, err := s.view(ctx)
	if err != nil {
		return nil, err
	}
	return s.scanAndPlan(ctx, v, workspaceID, owner, name, ref, machine)
}

func (s *Service) scanAndPlan(ctx context.Context, v Scanner, workspaceID, owner, name, ref, machine string) (*ScanResult, error) {
	result, err := Scan(ctx, s.cfg.Gate, v, owner, name, ref)
	if err != nil || machine == "" || s.planner == nil {
		return result, err
	}
	for i := range result.Candidates {
		if result.Candidates[i].Kind != KindRailpack {
			continue
		}
		plan, err := s.planner.PlanBuild(ctx, workspaceID, machine, owner, name, result.DefaultBranch)
		if err != nil {
			return nil, err
		}
		plan.Port = DefaultPort
		result.Candidates[i].Plan = plan
	}
	return result, nil
}

// hostView opens a workspace's connected host for whoever may create projects there: its list is the bot account's, so
// it is shown to the people who could attach from it and nobody else.
func (s *Service) hostView(ctx context.Context, workspaceID, key string) (HostView, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: a workspace_id is required for a repository on %s, since each workspace connects its own hosts", apperrors.ErrInvalid, key)
	}
	if _, err := s.wizardWorkspaces(ctx, workspaceID); err != nil {
		return nil, err
	}
	if s.cfg.Hosts == nil {
		return nil, fmt.Errorf("%w: git hosts are not set up on this server", apperrors.ErrInvalid)
	}
	return s.cfg.Hosts.HostView(ctx, workspaceID, key)
}

// ConnectedHosts lists the git hosts workspaceID connected, for whoever may create projects there.
func (s *Service) ConnectedHosts(ctx context.Context, workspaceID string) ([]ConnectedHost, error) {
	if workspaceID == "" {
		return nil, fmt.Errorf("%w: a workspace_id is required, since each workspace connects its own git hosts", apperrors.ErrInvalid)
	}
	if _, err := s.wizardWorkspaces(ctx, workspaceID); err != nil || s.cfg.Hosts == nil {
		return []ConnectedHost{}, err
	}
	return s.cfg.Hosts.Connected(ctx, workspaceID)
}

// HostRepo is owner/name on a host connected to workspaceID, for a project there to attach: the caller must be one its
// list is shown to, and its bot account an administrator of it. The server's own attaches have no person to check.
func (s *Service) HostRepo(ctx context.Context, workspaceID, owner, name string) (Repo, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return Repo{}, err
	}
	_, key := repohost.Split(owner)
	if identity.Internal(ctx) && s.cfg.Hosts != nil {
		v, err := s.cfg.Hosts.HostView(ctx, workspaceID, key)
		if err != nil {
			return Repo{}, err
		}
		return v.Repo(ctx, owner, name)
	}
	v, err := s.hostView(ctx, workspaceID, key)
	if err != nil {
		return Repo{}, err
	}
	return v.Repo(ctx, owner, name)
}

// hostRepos lists what a connected host's account administers.
func (s *Service) hostRepos(ctx context.Context, workspaceID, key string) ([]Repo, error) {
	v, err := s.hostView(ctx, workspaceID, key)
	if err != nil {
		return nil, err
	}
	return v.Repos(ctx)
}

// RequireAssigned holds background work on owner/name to its installation being linked to workspaceID, once Nexul
// reads GitHub as its App.
func (s *Service) RequireAssigned(ctx context.Context, workspaceID, owner, name string) error {
	visible, err := s.visibleAccounts(ctx, []string{workspaceID})
	if err != nil || visible == nil {
		return err
	}
	notAssigned := fmt.Errorf("%w: repository is not linked to this workspace", apperrors.ErrNotFound)
	if len(visible) == 0 {
		return notAssigned
	}
	id, err := s.cfg.Accounts.AccountOf(ctx, owner, name)
	if errors.Is(err, apperrors.ErrNotFound) {
		return notAssigned
	}
	if err != nil {
		return err
	}
	if !visible[id] {
		return notAssigned
	}
	return nil
}

// RequireAttach lets a person attach owner/name to a project in workspaceID only when their own GitHub token lists it,
// and links its installation's account to the workspace, so background work may read it as the App (ADR 0147). The
// server's own attaches, which have no person, keep RequireAssigned's check.
func (s *Service) RequireAttach(ctx context.Context, workspaceID, owner, name string) error {
	if identity.Internal(ctx) {
		return s.RequireAssigned(ctx, workspaceID, owner, name)
	}
	repo, err := s.personRepo(ctx, owner, name)
	if err != nil {
		return err
	}
	a := Assignment{AccountID: repo.AccountID, AccountLogin: strings.ToLower(repo.Owner), WorkspaceID: workspaceID}
	_, err = s.cfg.Store.AssignInstallation(ctx, a, installationEvent(TopicInstallationAssigned, a, actorID(ctx)))
	return err
}

// personRepo finds owner/name in the caller's own list, asking GitHub again once before refusing.
func (s *Service) personRepo(ctx context.Context, owner, name string) (Repo, error) {
	v, err := s.view(ctx)
	if err != nil {
		return Repo{}, err
	}
	for _, refresh := range []bool{false, true} {
		repos, err := v.Repos(ctx, refresh)
		if err != nil {
			return Repo{}, fmt.Errorf("list your repositories: %w", err)
		}
		if i := slices.IndexFunc(repos, func(r Repo) bool { return strings.EqualFold(r.FullName, owner+"/"+name) }); i >= 0 {
			return repos[i], nil
		}
	}
	return Repo{}, fmt.Errorf("%w: your GitHub account cannot open %s/%s where the GitHub App is installed; repository_list lists the ones it can", apperrors.ErrNotFound, owner, name)
}

// wizardWorkspaces checks projects:create in workspaceID, or in any workspace when none is named, and returns them.
func (s *Service) wizardWorkspaces(ctx context.Context, workspaceID string) ([]string, error) {
	if s.cfg.Gate == nil {
		return []string{workspaceID}, permissions.Ungated(ctx)
	}
	if workspaceID != "" {
		return []string{workspaceID}, s.cfg.Gate.Require(ctx, workspaceID, permissions.ProjectsCreate)
	}
	if err := s.cfg.Gate.RequireAnywhere(ctx, permissions.ProjectsCreate); err != nil {
		return nil, err
	}
	return s.cfg.Gate.WorkspacesWith(ctx, permissions.ProjectsCreate)
}

// ListRepos lists the repositories the caller's own GitHub account can open where the App is installed, whose
// owner/name contains q; it never reads as the App or the connector (ADR 0147). Someone viewing as them gets none, and
// their GitHub token is not read, since reading it may refresh and save it. With host, the key of a git host the workspace
// connected, it lists that host's instead.
func (s *Service) ListRepos(ctx context.Context, workspaceID, host, q string, refresh bool) ([]Repo, error) {
	if _, err := s.wizardWorkspaces(ctx, workspaceID); err != nil {
		return nil, err
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if q != "" && utf8.RuneCountInString(q) < MinSearchLength {
		return nil, fmt.Errorf("%w: q needs at least %d characters", apperrors.ErrInvalid, MinSearchLength)
	}
	repos, err := s.reposOn(ctx, workspaceID, host, refresh)
	if err != nil {
		return nil, err
	}
	matches := []Repo{}
	for _, r := range repos {
		if q != "" && !strings.Contains(strings.ToLower(r.FullName), q) {
			continue
		}
		matches = append(matches, r)
	}
	return matches, nil
}

// reposOn lists a connected host's repositories, or with no host the caller's own on GitHub.
func (s *Service) reposOn(ctx context.Context, workspaceID, host string, refresh bool) ([]Repo, error) {
	if host != "" {
		return s.hostRepos(ctx, workspaceID, host)
	}
	if identity.InView(ctx) {
		return nil, nil
	}
	v, err := s.view(ctx)
	if err != nil {
		return nil, err
	}
	repos, err := v.Repos(ctx, refresh)
	if err != nil {
		return nil, fmt.Errorf("list your repositories: %w", err)
	}
	return repos, nil
}

// visibleAccounts is the ids of the accounts linked to workspaces, or nil for all while Nexul reads GitHub as the
// connected account.
func (s *Service) visibleAccounts(ctx context.Context, workspaces []string) (map[int64]bool, error) {
	asApp, err := s.cfg.Installations.ReadsAsApp(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the git provider's mode: %w", err)
	}
	if !asApp {
		return nil, nil
	}
	if err := s.resolveAccounts(ctx); err != nil {
		return nil, err
	}
	accounts, err := s.cfg.Store.AssignedAccountsIn(ctx, workspaces)
	if err != nil {
		return nil, err
	}
	visible := make(map[int64]bool, len(accounts))
	for _, id := range accounts {
		visible[id] = true
	}
	return visible, nil
}

// resolveAccounts records the account id of every link made before ids were kept, the first time one is read.
func (s *Service) resolveAccounts(ctx context.Context) error {
	pending, err := s.cfg.Store.HasUnresolvedAssignments(ctx)
	if err != nil || !pending {
		return err
	}
	live, err := s.cfg.Accounts.InstallationAccounts(ctx)
	if err != nil {
		return fmt.Errorf("resolve installation accounts: %w", err)
	}
	return s.sync(ctx, live)
}

// sync brings the links in line with the installations the App lists: ids recorded, renames followed, and an
// account no longer listed marked gone, with an unassigned event per workspace that loses it.
func (s *Service) sync(ctx context.Context, live []Installation) error {
	rows, err := s.cfg.Store.ListAssignments(ctx)
	if err != nil {
		return err
	}
	plan := planSync(rows, live)
	if plan.empty() {
		return nil
	}
	events := make([]eventbus.OutboxEvent, 0, len(plan.Gone))
	for _, a := range plan.Gone {
		events = append(events, installationEvent(TopicInstallationUnassigned, a, ""))
	}
	return s.cfg.Store.SyncAccounts(ctx, plan, events...)
}

func planSync(rows []Assignment, live []Installation) AccountSync {
	byID := make(map[int64]string, len(live))
	byLogin := make(map[string]int64, len(live))
	for _, inst := range live {
		login := strings.ToLower(inst.AccountLogin)
		byID[inst.AccountID] = login
		byLogin[login] = inst.AccountID
	}
	plan := AccountSync{Resolved: map[string]int64{}, Renamed: map[int64]string{}}
	for _, r := range rows {
		login, listed := byID[r.AccountID]
		switch {
		case r.AccountID == 0 && r.Gone:
		case r.AccountID == 0 && byLogin[r.AccountLogin] != 0:
			plan.Resolved[r.AccountLogin] = byLogin[r.AccountLogin]
		case r.Gone && listed:
			plan.Reinstalled = append(plan.Reinstalled, r.AccountID)
		case r.Gone:
		case !listed:
			r.Gone = true
			plan.Gone = append(plan.Gone, r)
		case login != r.AccountLogin:
			plan.Renamed[r.AccountID] = login
		}
	}
	return plan
}

// ListInstallations lists the installations the caller's own GitHub token sees, so another person's account never
// appears, each with the caller's workspaces that use it: a project there attaches one of its repositories. Someone
// viewing as them gets none, as in ListRepos.
func (s *Service) ListInstallations(ctx context.Context) ([]Installation, error) {
	if identity.InView(ctx) {
		return []Installation{}, nil
	}
	v, err := s.view(ctx)
	if err != nil {
		return nil, err
	}
	installs, err := v.Installations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list your installations: %w", err)
	}
	if err := s.syncAsApp(ctx); err != nil {
		return nil, err
	}
	readable, manageable, err := s.installationViewer(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.Store.AssignmentsIn(ctx, readable)
	if err != nil {
		return nil, err
	}
	out := make([]Installation, 0, len(installs))
	for _, inst := range installs {
		inst.Workspaces = usedBy(rows, inst, manageable)
		out = append(out, inst)
	}
	return out, nil
}

// syncAsApp marks uninstalled accounts gone, which only the App's own list can tell.
func (s *Service) syncAsApp(ctx context.Context) error {
	asApp, err := s.cfg.Installations.ReadsAsApp(ctx)
	if err != nil || !asApp {
		return err
	}
	live, err := s.cfg.Accounts.InstallationAccounts(ctx)
	if err != nil {
		return fmt.Errorf("list the App's installations: %w", err)
	}
	return s.sync(ctx, live)
}

// installationViewer is the caller's workspaces whose use of an account they may see, and those they may detach it
// from: both where they may create projects, since a project-area action asked of a workspace is held by nobody.
func (s *Service) installationViewer(ctx context.Context) (readable, manageable []string, err error) {
	if s.cfg.Gate == nil {
		return nil, nil, permissions.Ungated(ctx)
	}
	readable, err = s.cfg.Gate.WorkspacesWith(ctx, permissions.ProjectsCreate)
	return readable, readable, err
}

// usedBy is the workspaces among rows where a project attaches one of inst's repositories.
func usedBy(rows []Assignment, inst Installation, manageable []string) []InstallationWorkspace {
	out := []InstallationWorkspace{}
	for _, r := range rows {
		if r.Gone || !r.Attached || !r.sameAccount(inst.AccountID, inst.AccountLogin) {
			continue
		}
		out = append(out, InstallationWorkspace{ID: r.WorkspaceID, Name: r.WorkspaceName, CanDetach: slices.Contains(manageable, r.WorkspaceID)})
	}
	return out
}

// UnassignInstallation detaches the account from workspaceID: background work there stops reading its repositories
// as the App until someone attaches one of them again. It takes projects:create there.
func (s *Service) UnassignInstallation(ctx context.Context, account, workspaceID string) error {
	account = strings.ToLower(strings.TrimSpace(account))
	if account == "" || workspaceID == "" {
		return fmt.Errorf("%w: an account and a workspace are required", apperrors.ErrInvalid)
	}
	if err := s.requireDetacher(ctx, workspaceID); err != nil {
		return err
	}
	rows, err := s.cfg.Store.AssignmentsIn(ctx, []string{workspaceID})
	if err != nil {
		return err
	}
	rows = slices.DeleteFunc(rows, func(r Assignment) bool { return r.AccountLogin != account })
	if len(rows) == 0 {
		return nil
	}
	// An uninstalled account's login may be another's now, and the live one is what the caller sees.
	r := rows[max(slices.IndexFunc(rows, func(r Assignment) bool { return !r.Gone }), 0)]
	r.Gone = false
	_, err = s.cfg.Store.UnassignInstallation(ctx, r, installationEvent(TopicInstallationUnassigned, r, actorID(ctx)))
	return err
}

func (s *Service) requireDetacher(ctx context.Context, workspaceID string) error {
	if s.cfg.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.cfg.Gate.Require(ctx, workspaceID, permissions.ProjectsCreate)
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}

// InstallURL is GitHub's page for installing the App on an account the caller owns or administers. It links
// nothing: a workspace uses the account once someone attaches one of its repositories.
func (s *Service) InstallURL(ctx context.Context) (string, error) {
	base, err := s.cfg.Installations.InstallURL(ctx)
	if err != nil {
		return "", err
	}
	if base == "" {
		return "", fmt.Errorf("%w: the GitHub App has no slug registered", apperrors.ErrNotFound)
	}
	return base, nil
}
