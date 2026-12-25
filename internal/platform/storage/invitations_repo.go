package storage

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tenancy"
)

var _ tenancy.InvitationRepo = (*InvitationsRepo)(nil)

type InvitationsRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *InvitationsRepo) Create(ctx context.Context, invitation *tenancy.Invitation, tokenHash string, events ...eventbus.OutboxEvent) error {
	if invitation == nil || invitation.ID == "" || invitation.InvitedBy == "" || !validTokenHash(tokenHash) || !validInvitationLifetime(invitation.CreatedAt, invitation.ExpiresAt) {
		return fmt.Errorf("%w: invitation fields are required", apperrs.ErrInvalid)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := validateInvitationPackage(ctx, q, invitation, invitation.InvitedBy); err != nil {
			return err
		}
		if err := insertInvitation(ctx, q, invitation, tokenHash); err != nil {
			return fmt.Errorf("create invitation %s: %w", invitation.ID, classifyWriteErr(err))
		}
		for _, grant := range invitation.Grants {
			for _, roleID := range grant.Held() {
				if err := q.CreateInvitationGrant(ctx, sqlcgen.CreateInvitationGrantParams{InvitationID: invitation.ID, WorkspaceID: grant.WorkspaceID, RoleID: roleID}); err != nil {
					return fmt.Errorf("create invitation grant %s/%s: %w", invitation.ID, grant.WorkspaceID, classifyWriteErr(err))
				}
			}
		}
		return enqueueInvitationEvents(ctx, tx, events)
	})
}

func (r *InvitationsRepo) GetByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*tenancy.Invitation, error) {
	if !validTokenHash(tokenHash) {
		return nil, invalidInvitation()
	}
	var invitation *tenancy.Invitation
	var invalidated bool
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetInvitationByTokenHash(ctx, tokenHash)
		if errors.Is(err, sql.ErrNoRows) {
			return invalidInvitation()
		}
		if err != nil {
			return fmt.Errorf("get invitation: %w", err)
		}
		if row.RedeemedAt.Valid {
			return invalidInvitation()
		}
		candidate, err := readInvitation(ctx, q, row)
		if err != nil {
			if errors.Is(err, apperrs.ErrInvalid) {
				if endErr := endInvitation(ctx, q, tx, row.ID, "invalid grant", now); endErr != nil {
					return endErr
				}
				invalidated = true
				return nil
			}
			return err
		}
		if !now.Before(candidate.ExpiresAt) {
			invalidated = true
			return nil
		}
		if err := validateInvitationPackage(ctx, q, candidate, candidate.InvitedBy); err != nil {
			if !refusedPackage(err) {
				return err
			}
			if endErr := endInvitation(ctx, q, tx, candidate.ID, "creator authority or grant invalid", now); endErr != nil {
				return endErr
			}
			invalidated = true
			return nil
		}
		invitation = candidate
		return nil
	})
	if err != nil {
		return nil, err
	}
	if invalidated {
		return nil, invalidInvitation()
	}
	return invitation, nil
}

func (r *InvitationsRepo) GetByAcceptanceHash(ctx context.Context, acceptanceHash string, now time.Time) (*tenancy.Invitation, error) {
	if !validTokenHash(acceptanceHash) {
		return nil, invalidInvitation()
	}
	handoff, err := r.q.GetOAuthHandoffByAcceptanceHash(ctx, sql.NullString{String: acceptanceHash, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, invalidInvitation()
	}
	if err != nil {
		return nil, fmt.Errorf("get OAuth handoff by acceptance hash: %w", err)
	}
	if handoff.ExpiresAt <= now.Unix() || handoff.CompletedAt.Valid {
		return nil, invalidInvitation()
	}
	row, err := r.q.GetAdmittingInvitationByID(ctx, handoff.InvitationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, invalidInvitation()
	}
	if err != nil {
		return nil, fmt.Errorf("get invitation for acceptance: %w", err)
	}
	if row.RedeemedAt.Valid || row.ExpiresAt <= now.Unix() {
		return nil, invalidInvitation()
	}
	invitation, err := readInvitation(ctx, r.q, row)
	if err != nil {
		if errors.Is(err, apperrs.ErrInvalid) {
			return nil, invalidInvitation()
		}
		return nil, err
	}
	return invitation, nil
}

func (r *InvitationsRepo) List(ctx context.Context, actorID string, now time.Time) ([]*tenancy.Invitation, error) {
	if actorID == "" {
		return nil, fmt.Errorf("%w: actor is required", apperrs.ErrInvalid)
	}
	var invitations []*tenancy.Invitation
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListManageableInvitationHeaders(ctx, sqlcgen.ListManageableInvitationHeadersParams{ExpiresAt: now.Unix(), UserID: actorID, Limit: maxInvitationList})
		if err != nil {
			return fmt.Errorf("list invitations: %w", err)
		}
		for _, listed := range rows {
			row := listed.Invitation
			if row.RedeemedAt.Valid {
				continue
			}
			invitation, err := readInvitation(ctx, q, row)
			if err != nil {
				if errors.Is(err, apperrs.ErrInvalid) {
					if endErr := endInvitation(ctx, q, tx, row.ID, "invalid grant", now); endErr != nil {
						return endErr
					}
					continue
				}
				return err
			}
			if err := validateInvitationPackage(ctx, q, invitation, invitation.InvitedBy); err != nil {
				if !refusedPackage(err) {
					return err
				}
				if err := endInvitation(ctx, q, tx, invitation.ID, "creator authority or grant invalid", now); err != nil {
					return err
				}
				continue
			}
			invitation.CreatorInactive = listed.CreatorInactive
			invitations = append(invitations, invitation)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return invitations, nil
}

// History is the links actorID may manage that were accepted, or expired or ended early, since since, newest first.
// A link whose role or workspace is gone keeps who made it and when, without its grants.
func (r *InvitationsRepo) History(ctx context.Context, actorID string, since, now time.Time) (accepted, ended []*tenancy.Invitation, err error) {
	rows, err := r.q.ListManageableInvitationHistory(ctx, sqlcgen.ListManageableInvitationHistoryParams{
		Since: sql.NullInt64{Int64: since.Unix(), Valid: true}, Now: now.Unix(), UserID: actorID, Limit: maxInvitationList,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list invitation history: %w", err)
	}
	for _, row := range rows {
		invitation, err := readInvitation(ctx, r.q, row)
		if errors.Is(err, apperrs.ErrInvalid) {
			invitation, err = invitationHeader(row), nil
		}
		if err != nil {
			return nil, nil, err
		}
		if invitation.RedeemedAt != nil {
			accepted = append(accepted, invitation)
			continue
		}
		ended = append(ended, invitation)
	}
	return accepted, ended, nil
}

func (r *InvitationsRepo) GrantWorkspaces(ctx context.Context, invitationID string) ([]string, error) {
	rows, err := r.q.ListInvitationGrantsByInvitation(ctx, invitationID)
	if err != nil {
		return nil, fmt.Errorf("list grants of invitation %s: %w", invitationID, err)
	}
	var out []string
	for _, row := range rows {
		if !slices.Contains(out, row.WorkspaceID) {
			out = append(out, row.WorkspaceID)
		}
	}
	return out, nil
}

// Joins is the first invitation each person accepted, read in one statement.
func (r *InvitationsRepo) Joins(ctx context.Context) (map[string]*tenancy.Joined, error) {
	rows, err := r.q.ListInvitationJoins(ctx)
	if err != nil {
		return nil, fmt.Errorf("list invitation joins: %w", err)
	}
	out := make(map[string]*tenancy.Joined, len(rows))
	for _, row := range rows {
		at, _, err := optionalInt(row.RedeemedAt)
		if err != nil {
			return nil, fmt.Errorf("read when %s joined: %w", row.RedeemedBy.String, err)
		}
		out[row.RedeemedBy.String] = &tenancy.Joined{InvitedBy: row.InvitedBy, AcceptedAt: time.Unix(at, 0).UTC()}
	}
	return out, nil
}

func (r *InvitationsRepo) Revoke(ctx context.Context, actorID, invitationID string, now time.Time, events ...eventbus.OutboxEvent) error {
	if actorID == "" || invitationID == "" {
		return fmt.Errorf("%w: actor and invitation are required", apperrs.ErrInvalid)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetInvitationByID(ctx, invitationID)
		if errors.Is(err, sql.ErrNoRows) {
			return apperrs.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get invitation %s: %w", invitationID, err)
		}
		if err := requireInvitationManager(ctx, q, actorID, invitationID); err != nil {
			return err
		}
		return revokeInvitationRow(ctx, q, tx, row, now, events)
	})
}

func requireInvitationManager(ctx context.Context, q *sqlcgen.Queries, actorID, invitationID string) error {
	grantRows, err := q.ListInvitationGrantsByInvitation(ctx, invitationID)
	if err != nil {
		return fmt.Errorf("list invitation grants %s: %w", invitationID, err)
	}
	grants := make([]*tenancy.InvitationGrant, 0, len(grantRows))
	for _, grant := range grantRows {
		grants = append(grants, &tenancy.InvitationGrant{WorkspaceID: grant.WorkspaceID, RoleID: grant.RoleID})
	}
	allowed, err := actorCanManage(ctx, q, actorID, grants)
	if err != nil {
		return err
	}
	if len(grants) == 0 || !allowed {
		return fmt.Errorf("%w: members:write required in every invited workspace", apperrs.ErrForbidden)
	}
	return nil
}

func revokeInvitationRow(ctx context.Context, q *sqlcgen.Queries, tx *sql.Tx, row sqlcgen.Invitation, now time.Time, events []eventbus.OutboxEvent) error {
	if row.RedeemedAt.Valid || row.ExpiresAt <= now.Unix() {
		return apperrs.ErrNotFound
	}
	invitation, err := readInvitation(ctx, q, row)
	if err != nil {
		if errors.Is(err, apperrs.ErrInvalid) {
			return endInvitation(ctx, q, tx, row.ID, "invalid grant", now)
		}
		return err
	}
	err = validateInvitationPackage(ctx, q, invitation, invitation.InvitedBy)
	if err != nil && !refusedPackage(err) {
		return err
	}
	if err != nil {
		return endInvitation(ctx, q, tx, row.ID, "creator authority or grant invalid", now)
	}
	if _, err := q.EndInvitation(ctx, sqlcgen.EndInvitationParams{Now: now.Unix(), ID: row.ID}); err != nil {
		return fmt.Errorf("end invitation %s: %w", row.ID, err)
	}
	return enqueueInvitationEvents(ctx, tx, events)
}

func (r *InvitationsRepo) ProjectsListingRoles(ctx context.Context, roleIDs []string) ([]tenancy.InvitationProject, error) {
	rows, err := r.q.ListInvitationRoleProjects(ctx, idsJSON(roleIDs))
	if err != nil {
		return nil, fmt.Errorf("list projects listing roles: %w", err)
	}
	out := make([]tenancy.InvitationProject, len(rows))
	for i, row := range rows {
		out[i] = tenancy.InvitationProject{WorkspaceID: row.WorkspaceID, ID: row.ID, Name: row.Name}
	}
	return out, nil
}

//nolint:gocyclo // Redemption stays in one transaction so every identity, membership, receipt, and outbox write rolls back together.
func (r *InvitationsRepo) Redeem(ctx context.Context, acceptanceHash string, identity tenancy.InvitationIdentity, now time.Time, events ...eventbus.OutboxEvent) (*tenancy.InvitationAdmission, error) {
	if !validTokenHash(acceptanceHash) || identity.Provider == "" || identity.ProviderUserID == "" || identity.ID == "" || identity.Login == "" {
		return nil, invalidInvitation()
	}
	var admission *tenancy.InvitationAdmission
	var invalidatedInvitationID string
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		handoff, err := q.GetOAuthHandoffByAcceptanceHash(ctx, sql.NullString{String: acceptanceHash, Valid: true})
		if errors.Is(err, sql.ErrNoRows) {
			return invalidInvitation()
		}
		if err != nil {
			return fmt.Errorf("get OAuth handoff: %w", err)
		}
		if handoff.ExpiresAt <= now.Unix() || handoff.Provider != identity.Provider || !handoff.ProviderUserID.Valid || handoff.ProviderUserID.String != identity.ProviderUserID {
			return invalidInvitation()
		}
		if handoff.CompletedAt.Valid {
			user, err := q.GetUserByIdentity(ctx, sqlcgen.GetUserByIdentityParams{Provider: identity.Provider, ProviderUserID: identity.ProviderUserID})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("get the account the invitation made: %w", err)
			}
			if err != nil || user.AccountStatus != "active" || !handoff.AdmittedUserID.Valid || handoff.AdmittedUserID.String != user.ID {
				return invalidInvitation()
			}
			admission = &tenancy.InvitationAdmission{UserID: user.ID, Created: false}
			return nil
		}
		invitationRow, err := q.GetAdmittingInvitationByID(ctx, handoff.InvitationID)
		if errors.Is(err, sql.ErrNoRows) {
			return invalidInvitation()
		}
		if err != nil {
			return fmt.Errorf("get invitation: %w", err)
		}
		if invitationRow.RedeemedAt.Valid {
			return invalidInvitation()
		}
		if invitationRow.ExpiresAt <= now.Unix() {
			return invalidInvitation()
		}
		invitation, err := readInvitation(ctx, q, invitationRow)
		if err != nil {
			if !errors.Is(err, apperrs.ErrInvalid) {
				return err
			}
			if endErr := endInvitation(ctx, q, tx, handoff.InvitationID, "invalid grant", now); endErr != nil {
				return endErr
			}
			invalidatedInvitationID = handoff.InvitationID
			return nil
		}
		if err := validateInvitationPackage(ctx, q, invitation, invitation.InvitedBy); err != nil {
			if !refusedPackage(err) {
				return err
			}
			if endErr := endInvitation(ctx, q, tx, invitation.ID, "creator authority or grant invalid", now); endErr != nil {
				return endErr
			}
			invalidatedInvitationID = invitation.ID
			return nil
		}
		existing, err := identityHasAccount(ctx, q, identity)
		if err != nil {
			return err
		}
		if existing {
			return tenancy.ErrExistingAccount
		}
		userID := identity.ID
		changed, err := q.MarkInvitationRedeemed(ctx, sqlcgen.MarkInvitationRedeemedParams{RedeemedAt: sql.NullInt64{Int64: now.Unix(), Valid: true}, ID: invitation.ID, ExpiresAt: now.Unix()})
		if err != nil {
			return fmt.Errorf("mark invitation redeemed: %w", err)
		}
		if changed != 1 {
			return invalidInvitation()
		}
		if err := insertInvitationUser(ctx, q, identity, now); err != nil {
			return err
		}
		redemptionEvents := append([]eventbus.OutboxEvent{{ID: ids.New(), Topic: tenancy.TopicInvitationRedeemed, Payload: tenancy.InvitationEvent{InvitationID: invitation.ID, UserID: userID}}}, events...)
		redemptionEvents = append(redemptionEvents, eventbus.OutboxEvent{ID: ids.New(), Topic: tenancy.TopicAccountAdmitted, Payload: tenancy.InvitationEvent{InvitationID: invitation.ID, UserID: userID}})
		for _, grant := range invitation.Grants {
			if err := q.AddInvitationMember(ctx, sqlcgen.AddInvitationMemberParams{UserID: userID, WorkspaceID: grant.WorkspaceID, CreatedAt: now.Unix()}); err != nil {
				return fmt.Errorf("add invitation membership: %w", classifyWriteErr(err))
			}
			for _, roleID := range grant.Held() {
				if err := addMemberRole(ctx, q, grant.WorkspaceID, userID, roleID, now); err != nil {
					return err
				}
			}
			redemptionEvents = append(redemptionEvents, eventbus.OutboxEvent{ID: ids.New(), Topic: tenancy.TopicWorkspaceMemberAdded, Payload: tenancy.InvitationEvent{InvitationID: invitation.ID, UserID: userID, WorkspaceID: grant.WorkspaceID, RoleIDsAdded: grant.Held()}})
		}
		if _, err := q.SetInvitationRedeemedBy(ctx, sqlcgen.SetInvitationRedeemedByParams{RedeemedBy: sql.NullString{String: userID, Valid: true}, ID: invitation.ID}); err != nil {
			return fmt.Errorf("record invitation redeemer: %w", err)
		}
		completed, err := q.CompleteOAuthHandoffRedemption(ctx, sqlcgen.CompleteOAuthHandoffRedemptionParams{AdmittedUserID: sql.NullString{String: userID, Valid: true}, CompletedAt: sql.NullInt64{Int64: now.Unix(), Valid: true}, AcceptanceHash: sql.NullString{String: acceptanceHash, Valid: true}, ExpiresAt: now.Unix()})
		if err != nil {
			return fmt.Errorf("complete OAuth handoff: %w", err)
		}
		if completed != 1 {
			return invalidInvitation()
		}
		if err := enqueueInvitationEvents(ctx, tx, redemptionEvents); err != nil {
			return err
		}
		admission = &tenancy.InvitationAdmission{UserID: userID, Created: true}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if invalidatedInvitationID != "" {
		return nil, invalidInvitation()
	}
	return admission, nil
}

func identityHasAccount(ctx context.Context, q *sqlcgen.Queries, identity tenancy.InvitationIdentity) (bool, error) {
	_, err := q.GetUserByIdentity(ctx, sqlcgen.GetUserByIdentityParams{Provider: identity.Provider, ProviderUserID: identity.ProviderUserID})
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("get invitation user: %w", err)
	}
	return false, nil
}

func insertInvitationUser(ctx context.Context, q *sqlcgen.Queries, identity tenancy.InvitationIdentity, now time.Time) error {
	id := &auth.Identity{
		UserID: identity.ID, Provider: auth.Provider(identity.Provider), ProviderUserID: identity.ProviderUserID,
		Login: identity.Login, Name: identity.Name, AvatarURL: identity.AvatarURL,
	}
	if err := insertUserWithIdentity(ctx, q, id, now); err != nil {
		return fmt.Errorf("admit invitation user: %w", err)
	}
	return nil
}

// refusedPackage is validateInvitationPackage's no, which ends the link for good. Any other error is a read that failed, and
// ends nothing.
func refusedPackage(err error) bool {
	return errors.Is(err, apperrs.ErrInvalid) || errors.Is(err, apperrs.ErrForbidden)
}

func validateInvitationPackage(ctx context.Context, q *sqlcgen.Queries, invitation *tenancy.Invitation, actorID string) error {
	if len(invitation.Grants) == 0 {
		return fmt.Errorf("%w: invitation has no grants", apperrs.ErrInvalid)
	}
	seen := make(map[string]struct{}, len(invitation.Grants))
	granted := make(map[string]permissions.Set, len(invitation.Grants))
	for _, grant := range invitation.Grants {
		if grant == nil || grant.WorkspaceID == "" || len(grant.Held()) == 0 {
			return fmt.Errorf("%w: invitation grant is incomplete", apperrs.ErrInvalid)
		}
		if _, ok := seen[grant.WorkspaceID]; ok {
			return fmt.Errorf("%w: invitation contains duplicate workspaces", apperrs.ErrInvalid)
		}
		seen[grant.WorkspaceID] = struct{}{}
		actions, err := invitationGrantActions(ctx, q, grant)
		if err != nil {
			return err
		}
		granted[grant.WorkspaceID] = actions
	}
	allowed, err := actorCanManage(ctx, q, actorID, invitation.Grants)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("%w: members:write required in every invited workspace", apperrs.ErrForbidden)
	}
	// The package's roles may carry only what its creator holds in that workspace (ADR 0088).
	for _, grant := range invitation.Grants {
		access, err := creatorAccess(ctx, q, actorID, grant.WorkspaceID)
		if err != nil {
			return err
		}
		if access.owner {
			continue
		}
		if err := permissions.RequireHeld(granted[grant.WorkspaceID], access.held); err != nil {
			return err
		}
	}
	return nil
}

// invitationGrantActions checks one workspace's part of a package and returns every action its roles hand out.
func invitationGrantActions(ctx context.Context, q *sqlcgen.Queries, grant *tenancy.InvitationGrant) (permissions.Set, error) {
	_, err := q.GetWorkspaceForInvitationGrant(ctx, grant.WorkspaceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: workspace is unavailable", apperrs.ErrInvalid)
	}
	if err != nil {
		return nil, fmt.Errorf("read the invited workspace: %w", err)
	}
	var actions permissions.Set
	for _, roleID := range grant.Held() {
		role, err := q.GetRoleForInvitationGrant(ctx, sqlcgen.GetRoleForInvitationGrantParams{ID: roleID, WorkspaceID: grant.WorkspaceID})
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: role is unavailable", apperrs.ErrInvalid)
		}
		if err != nil {
			return nil, fmt.Errorf("read an invited role: %w", err)
		}
		if role.IsOwnerRole != 0 {
			return nil, fmt.Errorf("%w: Owner cannot be granted by invitation", apperrs.ErrInvalid)
		}
		rolePermissions, err := parseSet(role.Permissions)
		if err != nil {
			return nil, fmt.Errorf("decode role permissions: %w", err)
		}
		actions = permissions.SetOf(append(actions, rolePermissions...)...)
	}
	return actions, nil
}

func actorCanManage(ctx context.Context, q *sqlcgen.Queries, actorID string, grants []*tenancy.InvitationGrant) (bool, error) {
	for _, grant := range grants {
		access, err := creatorAccess(ctx, q, actorID, grant.WorkspaceID)
		if err != nil {
			return false, err
		}
		if !access.member || (!access.owner && !access.held.Has(permissions.MembersWrite)) {
			return false, nil
		}
	}
	return true, nil
}

// workspaceAccess is what someone holds in one workspace: membership, the Owner bypass, and their grid there.
type workspaceAccess struct {
	member bool
	owner  bool
	held   permissions.Set
}

// creatorAccess resolves actorID's grid in workspaceID as the access domain does: the union of their roles' sets.
func creatorAccess(ctx context.Context, q *sqlcgen.Queries, actorID, workspaceID string) (workspaceAccess, error) {
	rows, err := q.ListInvitationCreatorWorkspaceAccess(ctx, sqlcgen.ListInvitationCreatorWorkspaceAccessParams{WorkspaceID: workspaceID, UserID: actorID})
	if err != nil {
		return workspaceAccess{}, fmt.Errorf("check workspace authority: %w", err)
	}
	if len(rows) == 0 {
		return workspaceAccess{}, nil
	}
	var held permissions.Set
	for _, role := range rows {
		if role.IsOwnerRole != 0 {
			return workspaceAccess{member: true, owner: true}, nil
		}
		perms, err := parseSet(role.Permissions)
		if err != nil {
			return workspaceAccess{}, fmt.Errorf("decode role permissions: %w", err)
		}
		held = permissions.SetOf(append(held, perms...)...)
	}
	return workspaceAccess{member: true, held: held}, nil
}

// readInvitation reads an invitation with one grant per workspace, holding every role it gives there.
func readInvitation(ctx context.Context, q *sqlcgen.Queries, row sqlcgen.Invitation) (*tenancy.Invitation, error) {
	grantRows, err := q.ListInvitationGrantsByInvitation(ctx, row.ID)
	if err != nil {
		return nil, fmt.Errorf("list invitation grants: %w", err)
	}
	invitation := invitationHeader(row)
	var grant *tenancy.InvitationGrant
	for _, grantRow := range grantRows {
		role, err := q.GetRoleForInvitationGrant(ctx, sqlcgen.GetRoleForInvitationGrantParams{ID: grantRow.RoleID, WorkspaceID: grantRow.WorkspaceID})
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("%w: invitation role is unavailable", apperrs.ErrInvalid)
			}
			return nil, fmt.Errorf("read invitation role: %w", err)
		}
		held := &tenancy.TeamRole{ID: role.ID, Name: role.Name, Description: role.Description, IsOwner: role.IsOwnerRole != 0}
		if grant != nil && grant.WorkspaceID == grantRow.WorkspaceID {
			grant.RoleIDs = append(grant.RoleIDs, grantRow.RoleID)
			grant.Roles = append(grant.Roles, held)
			continue
		}
		workspace, err := q.GetWorkspaceForInvitationGrant(ctx, grantRow.WorkspaceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("%w: invitation workspace is unavailable", apperrs.ErrInvalid)
			}
			return nil, fmt.Errorf("read invitation workspace: %w", err)
		}
		grant = &tenancy.InvitationGrant{WorkspaceID: grantRow.WorkspaceID, WorkspaceName: workspace.Name, RoleID: grantRow.RoleID, RoleName: role.Name, RoleIDs: []string{grantRow.RoleID}, Roles: []*tenancy.TeamRole{held}}
		invitation.Grants = append(invitation.Grants, grant)
	}
	return invitation, nil
}

func invitationHeader(row sqlcgen.Invitation) *tenancy.Invitation {
	invitation := &tenancy.Invitation{ID: row.ID, InvitedBy: row.InvitedBy, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ExpiresAt: time.Unix(row.ExpiresAt, 0).UTC()}
	if row.RedeemedAt.Valid {
		redeemedAt := time.Unix(row.RedeemedAt.Int64, 0).UTC()
		invitation.RedeemedAt = &redeemedAt
	}
	if row.RedeemedBy.Valid {
		invitation.RedeemedBy = row.RedeemedBy.String
	}
	return invitation
}

func insertInvitation(ctx context.Context, q *sqlcgen.Queries, invitation *tenancy.Invitation, tokenHash string) error {
	return q.CreateInvitation(ctx, sqlcgen.CreateInvitationParams{ID: invitation.ID, TokenHash: tokenHash, InvitedBy: invitation.InvitedBy, CreatedAt: invitation.CreatedAt.Unix(), ExpiresAt: invitation.ExpiresAt.Unix()})
}

// endInvitation stops a link that can no longer be honoured and keeps its row for the Invitations tab's history.
func endInvitation(ctx context.Context, q *sqlcgen.Queries, tx *sql.Tx, id, reason string, now time.Time) error {
	ended, err := q.EndInvitation(ctx, sqlcgen.EndInvitationParams{Now: now.Unix(), ID: id})
	if err != nil {
		return fmt.Errorf("end invitation %s: %w", id, err)
	}
	if ended == 0 {
		return nil
	}
	if err := insertOutboxRow(ctx, tx, ids.New(), tenancy.TopicInvitationDeleted, tenancy.InvitationEvent{InvitationID: id, Reason: reason}); err != nil {
		return fmt.Errorf("record invitation deletion %s: %w", id, err)
	}
	return nil
}

func enqueueInvitationEvents(ctx context.Context, tx *sql.Tx, events []eventbus.OutboxEvent) error {
	for _, event := range events {
		if err := insertOutboxRow(ctx, tx, event.ID, event.Topic, event.Payload); err != nil {
			return err
		}
	}
	return nil
}

func validTokenHash(tokenHash string) bool {
	if len(tokenHash) != sha256HexLength {
		return false
	}
	_, err := hex.DecodeString(tokenHash)
	return err == nil
}

func validInvitationLifetime(createdAt, expiresAt time.Time) bool {
	duration := expiresAt.Sub(createdAt)
	return duration == 24*time.Hour || duration == 7*24*time.Hour
}

const sha256HexLength = 64

const maxInvitationList = 100

func invalidInvitation() error {
	return fmt.Errorf("%w: invitation is invalid or expired", apperrs.ErrNotFound)
}

// ClaimMail counts one more mail of the invitation's link, or refuses once it has had limit; one transaction, so two
// sends at once cannot both take the last.
func (r *InvitationsRepo) ClaimMail(ctx context.Context, invitationID string, limit int) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		sent, err := q.CountInvitationMails(ctx, invitationID)
		if err != nil {
			return fmt.Errorf("count invitation mails %s: %w", invitationID, err)
		}
		if sent >= int64(limit) {
			return fmt.Errorf("%w: this invitation's link was already mailed %d times; copy the link instead, or make a new one", apperrs.ErrConflict, limit)
		}
		if err := q.AddInvitationMail(ctx, invitationID); err != nil {
			return fmt.Errorf("count invitation mail %s: %w", invitationID, classifyWriteErr(err))
		}
		return nil
	})
}
