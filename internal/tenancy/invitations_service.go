package tenancy

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	netmail "net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Mailer sends one mail through the instance's SMTP server without tenancy importing email (ADR 0017).
type Mailer interface {
	Send(ctx context.Context, m mail.Message) error
}

type InstanceURLGate interface {
	InstanceURL(ctx context.Context) string
}

type CreateInvitationInput struct {
	Grants        []*InvitationGrant
	ExpiresInDays int
	// Email, when set, is where the link is mailed once the invitation exists.
	Email string
}

type CreatedInvitation struct {
	Invitation *Invitation `json:"invitation"`
	URL        string      `json:"url"`
	EmailedTo  string      `json:"emailed_to,omitempty"`
	// EmailError says why the link was not mailed; the invitation and its link stand either way.
	EmailError string `json:"email_error,omitempty"`
}

// InvitationGrantPreview is one workspace an invitation admits to and its role; EveryProject and Projects are removed
// fields that read as empty (ADR 0148).
type InvitationGrantPreview struct {
	WorkspaceID   string                     `json:"workspace_id"`
	WorkspaceName string                     `json:"workspace_name"`
	RoleID        string                     `json:"role_id"`
	RoleName      string                     `json:"role_name"`
	Roles         []*TeamRole                `json:"roles"`
	EveryProject  string                     `json:"every_project"`
	Projects      []InvitationProjectPreview `json:"projects"`
}

type InvitationProjectPreview struct {
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
}

// InvitationProject is a project an invitation's roles let in, named only to someone who has signed in.
type InvitationProject struct {
	WorkspaceID string
	ID          string
	Name        string
}

// InvitationPreview is what anyone holding the link may read: no project names, so a forwarded link reveals only the roles.
type InvitationPreview struct {
	InstanceName string                    `json:"instance_name"`
	InstanceURL  string                    `json:"instance_url"`
	ExpiresAt    time.Time                 `json:"expires_at"`
	Grants       []*InvitationGrantPreview `json:"grants"`
}

type InvitationService struct {
	repo        InvitationRepo
	instanceURL InstanceURLGate
	roleNames   RoleNameGate
	perms       WorkspacePermissionGate
	mailer      Mailer
	now         func() time.Time
}

// SetMailer wires where invitation links are mailed; without it Send refuses.
func (s *InvitationService) SetMailer(m Mailer) { s.mailer = m }

// SetRoleGrants wires the reads that hold an invitation's roles to what its creator holds at instance level (ADR 0151);
// unset, only the storage rules apply.
func (s *InvitationService) SetRoleGrants(roleNames RoleNameGate, perms WorkspacePermissionGate) {
	s.roleNames, s.perms = roleNames, perms
}

// requireRolesHeld refuses an invitation giving a role that carries an instance-area action actorID does not hold at
// instance level, whatever they own (ADR 0088, ADR 0151), or whose rules reach beyond the workspace where they don't (ADR 0148).
func (s *InvitationService) requireRolesHeld(ctx context.Context, actorID string, grants []*InvitationGrant) error {
	if s.perms == nil || s.roleNames == nil {
		return nil
	}
	for _, g := range grants {
		if g == nil {
			continue
		}
		held := permissions.SetOfStrings(s.perms.GrantablePermissions(ctx, actorID, g.WorkspaceID))
		for _, roleID := range g.Held() {
			given, err := s.roleNames.RolePermissions(ctx, g.WorkspaceID, roleID)
			if errors.Is(err, apperrs.ErrNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("read role %s: %w", roleID, err)
			}
			if err := permissions.RequireHeld(instanceAreaActions(given), held); err != nil {
				return err
			}
		}
		if err := s.perms.RequireRoleRules(ctx, actorID, g.WorkspaceID, g.Held(), false); err != nil {
			return err
		}
	}
	return nil
}

// instanceAreaActions is the part of set that belongs to an instance area.
func instanceAreaActions(set permissions.Set) permissions.Set {
	var out permissions.Set
	for _, a := range set {
		if permissions.AreaOf(a) == permissions.AreaInstance {
			out = append(out, a)
		}
	}
	return out
}

func NewInvitationService(repo InvitationRepo, instanceURL InstanceURLGate) *InvitationService {
	return &InvitationService{repo: repo, instanceURL: instanceURL, now: time.Now}
}

func (s *InvitationService) InstanceURL(ctx context.Context) string {
	return strings.TrimRight(strings.TrimSpace(s.instanceURL.InstanceURL(ctx)), "/")
}

// InstanceName is how an invitation names the instance: the host of its URL.
func (s *InvitationService) InstanceName(ctx context.Context) string {
	instanceURL := s.InstanceURL(ctx)
	parsed, err := url.Parse(instanceURL)
	if err != nil || parsed.Host == "" {
		return instanceURL
	}
	return parsed.Host
}

// GrantProjects is the projects each grant's roles let in today, by workspace, read in one statement for every role.
func (s *InvitationService) GrantProjects(ctx context.Context, invitation *Invitation) (map[string][]InvitationProject, error) {
	var roleIDs []string
	for _, grant := range invitation.Grants {
		roleIDs = append(roleIDs, grant.Held()...)
	}
	if len(roleIDs) == 0 {
		return nil, nil
	}
	projects, err := s.repo.ProjectsListingRoles(ctx, roleIDs)
	if err != nil {
		return nil, fmt.Errorf("list invitation projects: %w", err)
	}
	byWorkspace := map[string][]InvitationProject{}
	for _, project := range projects {
		byWorkspace[project.WorkspaceID] = append(byWorkspace[project.WorkspaceID], project)
	}
	return byWorkspace, nil
}

func (s *InvitationService) Create(ctx context.Context, actorID string, input CreateInvitationInput) (*CreatedInvitation, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return nil, fmt.Errorf("%w: actor is required", apperrs.ErrInvalid)
	}
	if len(input.Grants) == 0 {
		return nil, fmt.Errorf("%w: at least one workspace grant is required", apperrs.ErrInvalid)
	}
	for _, g := range input.Grants {
		if g == nil {
			continue
		}
		if err := RefusePerPersonAccess(g.Allow, g.Deny, g.EveryProject, len(g.ProjectAccess)); err != nil {
			return nil, err
		}
	}
	if err := s.requireRolesHeld(ctx, actorID, input.Grants); err != nil {
		return nil, err
	}
	duration, err := invitationDuration(input.ExpiresInDays)
	if err != nil {
		return nil, err
	}
	emailTo := ""
	if input.Email != "" {
		if emailTo, err = mailAddress(input.Email); err != nil {
			return nil, err
		}
	}
	baseURL := strings.TrimRight(strings.TrimSpace(s.instanceURL.InstanceURL(ctx)), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("%w: instance URL is not configured", apperrs.ErrInvalid)
	}
	rawToken, err := uuid.NewRandom()
	if err != nil {
		return nil, fmt.Errorf("generate invitation token: %w", err)
	}
	token := rawToken.String()
	redact.Learn(token)
	tokenHash, err := HashInvitationToken(token)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	invitation := &Invitation{ID: ids.New(), InvitedBy: actorID, CreatedAt: now, ExpiresAt: now.Add(duration), Grants: cloneInvitationGrants(input.Grants)}
	if err := s.repo.Create(ctx, invitation, tokenHash, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicInvitationCreated, Payload: InvitationEvent{InvitationID: invitation.ID, ActorID: actorID}}); err != nil {
		return nil, err
	}
	created := &CreatedInvitation{Invitation: invitation, URL: baseURL + "/invite#" + token}
	if emailTo != "" {
		s.mailCreated(ctx, actorID, created, token, emailTo)
	}
	return created, nil
}

// mailCreated mails a new link and says on created how it went; the invitation stands either way.
func (s *InvitationService) mailCreated(ctx context.Context, actorID string, created *CreatedInvitation, token, to string) {
	if err := s.Send(ctx, actorID, created.Invitation.ID, token, to); err != nil {
		created.EmailError = strings.TrimPrefix(err.Error(), apperrs.ErrInvalid.Error()+": ")
		return
	}
	created.EmailedTo = to
}

// Send mails an open invitation's link to one address. The caller proves they hold the link with its token, since only
// its hash is kept, and must be someone who may manage the invitation, who is told why a link that admits nobody does not.
func (s *InvitationService) Send(ctx context.Context, actorID, invitationID, rawToken, to string) error {
	if s.mailer == nil {
		return fmt.Errorf("%w: this server cannot send mail", apperrs.ErrInvalid)
	}
	addr, err := mailAddress(to)
	if err != nil {
		return err
	}
	tokenHash, err := HashInvitationToken(rawToken)
	if err != nil {
		return invalidInvitation()
	}
	now := s.now().UTC()
	mine, err := s.repo.List(ctx, strings.TrimSpace(actorID), now)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(mine, func(i *Invitation) bool { return i.ID == invitationID })
	if i < 0 {
		return fmt.Errorf("%w: invitation %s", apperrs.ErrNotFound, invitationID)
	}
	stopped, err := s.whyStopped(ctx, mine[i])
	if err != nil {
		return err
	}
	if stopped != "" {
		return fmt.Errorf("%w: this link lets nobody in right now: %s", apperrs.ErrConflict, stopped)
	}
	invitation, err := s.byToken(ctx, tokenHash)
	if err != nil {
		return invalidInvitationIfNeeded(err)
	}
	if invitation.ID != invitationID {
		return invalidInvitation()
	}
	if err := s.repo.ClaimMail(ctx, invitation.ID, InvitationMailLimit); err != nil {
		return err
	}
	name := s.InstanceName(ctx)
	link := s.InstanceURL(ctx) + "/invite#" + rawToken
	return s.mailer.Send(ctx, mail.Message{
		To: addr, Kind: "invitation", ID: "invitation." + invitation.ID, Subject: "You are invited to " + name,
		Text: "You have been invited to " + name + ".\n\nAccept the invitation: " + link + "\n\nThe link works once and expires on " +
			invitation.ExpiresAt.UTC().Format("2 January 2006 at 15:04 UTC") + ". If you did not expect it, ignore this mail.\n",
	})
}

// whyStopped is why an open link admits nobody right now, for the people who manage it; empty while it works. Someone
// opening the link is told only that it is gone.
func (s *InvitationService) whyStopped(ctx context.Context, invitation *Invitation) (string, error) {
	if invitation.CreatorInactive {
		return "the account that made it is not active", nil
	}
	err := s.requireRolesHeld(ctx, invitation.InvitedBy, invitation.Grants)
	if err == nil {
		return "", nil
	}
	if lacks, ok := errors.AsType[permissions.NotHeldError](err); ok {
		return fmt.Sprintf("whoever made it no longer holds %s, which its roles give", strings.ReplaceAll(lacks.Missing.String(), ",", ", ")), nil
	}
	if rule, ok := errors.AsType[permissions.RuleNotHeldError](err); ok {
		return fmt.Sprintf("whoever made it no longer holds %s on %s, which a rule of its roles allows", rule.Action, rule.On), nil
	}
	if errors.Is(err, apperrs.ErrForbidden) {
		return "whoever made it no longer holds everything its roles give", nil
	}
	return "", err
}

// InvitationMailLimit is how many times one link may be mailed, so a link cannot be sent to any number of addresses.
const InvitationMailLimit = 3

// mailAddress takes one bare address, such as alice@example.com.
func mailAddress(raw string) (string, error) {
	a, err := netmail.ParseAddress(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("%w: %q is not an email address such as alice@example.com", apperrs.ErrInvalid, raw)
	}
	return a.Address, nil
}

// InvitationList is the links someone may manage: those still open, and those accepted or ended in the last 30 days.
type InvitationList struct {
	Invitations []*Invitation `json:"invitations"`
	Accepted    []*Invitation `json:"accepted"`
	Ended       []*Invitation `json:"ended"`
}

// InvitationHistory is how far back the list reaches for accepted and ended links.
const InvitationHistory = 30 * 24 * time.Hour

func (s *InvitationService) List(ctx context.Context, actorID string) (*InvitationList, error) {
	actorID = strings.TrimSpace(actorID)
	now := s.now().UTC()
	open, err := s.repo.List(ctx, actorID, now)
	if err != nil {
		return nil, err
	}
	for _, invitation := range open {
		if invitation.Stopped, err = s.whyStopped(ctx, invitation); err != nil {
			return nil, err
		}
	}
	accepted, ended, err := s.repo.History(ctx, actorID, now.Add(-InvitationHistory), now)
	if err != nil {
		return nil, err
	}
	return &InvitationList{Invitations: open, Accepted: accepted, Ended: ended}, nil
}

// GrantWorkspaces is the workspaces the invitation lets someone into; whoever manages members in all of them manages it,
// as List shows it. The server's own read, so unchecked.
func (s *InvitationService) GrantWorkspaces(ctx context.Context, invitationID string) ([]string, error) {
	return s.repo.GrantWorkspaces(ctx, invitationID)
}

func (s *InvitationService) Revoke(ctx context.Context, actorID, invitationID string) error {
	return s.repo.Revoke(ctx, strings.TrimSpace(actorID), strings.TrimSpace(invitationID), s.now().UTC(), eventbus.OutboxEvent{ID: ids.New(), Topic: TopicInvitationRevoked, Payload: InvitationEvent{InvitationID: invitationID, ActorID: actorID}})
}

func (s *InvitationService) Preview(ctx context.Context, rawToken string) (*InvitationPreview, error) {
	tokenHash, err := HashInvitationToken(rawToken)
	if err != nil {
		return nil, invalidInvitation()
	}
	return s.previewHash(ctx, tokenHash)
}

func (s *InvitationService) previewHash(ctx context.Context, tokenHash string) (*InvitationPreview, error) {
	invitation, err := s.byToken(ctx, tokenHash)
	if err != nil {
		return nil, invalidInvitationIfNeeded(err)
	}
	return s.preview(ctx, invitation), nil
}

func (s *InvitationService) AcceptanceFromToken(ctx context.Context, rawToken string) (*Invitation, error) {
	tokenHash, err := HashInvitationToken(rawToken)
	if err != nil {
		return nil, invalidInvitation()
	}
	return s.byToken(ctx, tokenHash)
}

func (s *InvitationService) AcceptanceFromHash(ctx context.Context, acceptanceHash string) (*Invitation, error) {
	if !validCredentialHash(acceptanceHash) {
		return nil, invalidInvitation()
	}
	invitation, err := s.repo.GetByAcceptanceHash(ctx, acceptanceHash, s.now().UTC())
	return s.stillGivable(ctx, invitation, err)
}

func (s *InvitationService) byToken(ctx context.Context, tokenHash string) (*Invitation, error) {
	invitation, err := s.repo.GetByTokenHash(ctx, tokenHash, s.now().UTC())
	return s.stillGivable(ctx, invitation, err)
}

// stillGivable refuses a link its creator could no longer make, the check Create makes. The
// link is not ended, since a permission read that fails also answers not held; it works again if they hold it again.
func (s *InvitationService) stillGivable(ctx context.Context, invitation *Invitation, err error) (*Invitation, error) {
	if err != nil {
		return nil, err
	}
	err = s.requireRolesHeld(ctx, invitation.InvitedBy, invitation.Grants)
	if errors.Is(err, apperrs.ErrForbidden) {
		return nil, invalidInvitation()
	}
	if err != nil {
		return nil, err
	}
	return invitation, nil
}

// Redeem admits identity on the invitation they are accepting, checked once more for what its creator may give now.
func (s *InvitationService) Redeem(ctx context.Context, acceptanceHash string, identity InvitationIdentity) (*InvitationAdmission, error) {
	invitation, err := s.AcceptanceFromHash(ctx, acceptanceHash)
	if err != nil {
		return nil, invalidInvitationIfNeeded(err)
	}
	admission, err := s.repo.Redeem(ctx, acceptanceHash, identity, s.now().UTC())
	if err != nil {
		return nil, invalidInvitationIfNeeded(err)
	}
	for _, grant := range invitation.Grants {
		admission.WorkspaceIDs = append(admission.WorkspaceIDs, grant.WorkspaceID)
	}
	return admission, nil
}

func (s *InvitationService) preview(ctx context.Context, invitation *Invitation) *InvitationPreview {
	preview := &InvitationPreview{InstanceName: s.InstanceName(ctx), InstanceURL: s.InstanceURL(ctx), ExpiresAt: invitation.ExpiresAt, Grants: make([]*InvitationGrantPreview, 0, len(invitation.Grants))}
	for _, grant := range invitation.Grants {
		preview.Grants = append(preview.Grants, &InvitationGrantPreview{WorkspaceID: grant.WorkspaceID, WorkspaceName: grant.WorkspaceName, RoleID: grant.RoleID, RoleName: grant.RoleName, Roles: grant.Roles, Projects: []InvitationProjectPreview{}})
	}
	return preview
}

func cloneInvitationGrants(grants []*InvitationGrant) []*InvitationGrant {
	out := make([]*InvitationGrant, 0, len(grants))
	for _, grant := range grants {
		if grant == nil {
			out = append(out, nil)
			continue
		}
		out = append(out, &InvitationGrant{WorkspaceID: grant.WorkspaceID, RoleID: grant.RoleID, RoleIDs: slices.Clone(grant.RoleIDs)})
	}
	return out
}

func invitationDuration(days int) (time.Duration, error) {
	if days == 0 {
		days = 7
	}
	if days == 1 {
		return 24 * time.Hour, nil
	}
	if days == 7 {
		return 7 * 24 * time.Hour, nil
	}
	return 0, fmt.Errorf("%w: invitation expiry must be one or seven days", apperrs.ErrInvalid)
}

func validCredentialHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// ErrExistingAccount refuses an identity that already has an account: an invitation is only for someone new.
var ErrExistingAccount = apperrs.WithCode("existing_account", fmt.Errorf("%w: you already have an account here; this invitation is for someone new", apperrs.ErrConflict))

func invalidInvitation() error {
	return fmt.Errorf("%w: invitation is invalid or expired", apperrs.ErrNotFound)
}

func invalidInvitationIfNeeded(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		return invalidInvitation()
	}
	return err
}
