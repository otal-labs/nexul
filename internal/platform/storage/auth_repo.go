package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tenancy"
)

var (
	_ auth.UserStore      = (*UsersRepo)(nil)
	_ auth.AllowlistStore = (*AllowlistRepo)(nil)
	_ auth.SettingsStore  = (*SettingsRepo)(nil)
)

type UsersRepo struct {
	db       *sql.DB
	w        *Serializer
	q        *sqlcgen.Queries
	pictures *pictureLinks
}

// UpsertUser syncs a known identity, and the user's profile when that identity is their first, else creates the user.
func (r *UsersRepo) UpsertUser(ctx context.Context, id *auth.Identity) (*auth.User, bool, error) {
	created := false
	var persisted *auth.User
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		existing, err := q.GetUserByIdentity(ctx, sqlcgen.GetUserByIdentityParams{
			Provider: string(id.Provider), ProviderUserID: id.ProviderUserID,
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("query user: %w", err)
		}
		now := time.Now()
		if err != nil {
			created = true
			if err := insertUserWithIdentity(ctx, q, id, now); err != nil {
				return err
			}
			persisted, err = r.getByProvider(ctx, q, id.Provider, id.ProviderUserID)
			return err
		}
		if err := q.SyncIdentity(ctx, sqlcgen.SyncIdentityParams{
			Login: id.Login, Name: id.Name, Username: id.Username, AvatarUrl: id.AvatarURL, Provider: string(id.Provider), ProviderUserID: id.ProviderUserID,
		}); err != nil {
			return fmt.Errorf("sync identity: %w", err)
		}
		if err := q.SyncUserFromFirstIdentity(ctx, sqlcgen.SyncUserFromFirstIdentityParams{
			Login: id.Login, Name: id.Name, AvatarUrl: id.AvatarURL, UpdatedAt: now.Unix(), UserID: existing.ID, Provider: string(id.Provider),
		}); err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		persisted, err = r.getByProvider(ctx, q, id.Provider, id.ProviderUserID)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return persisted, created, nil
}

// CreateFirstUser admits the first identity while holding the shared write serializer.
func (r *UsersRepo) CreateFirstUser(ctx context.Context, id *auth.Identity, events ...eventbus.OutboxEvent) (*auth.User, error) {
	var persisted *auth.User
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		count, err := q.CountUsers(ctx)
		if err != nil {
			return fmt.Errorf("count users: %w", err)
		}
		if count != 0 {
			return apperrs.ErrConflict
		}
		if err := insertUserWithIdentity(ctx, q, id, time.Now()); err != nil {
			return err
		}
		if err := insertOutboxRows(ctx, tx, events); err != nil {
			return fmt.Errorf("write first-user event: %w", err)
		}
		persisted, err = r.getByProvider(ctx, q, id.Provider, id.ProviderUserID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return persisted, nil
}

// insertUserWithIdentity creates the user row from the identity's profile and the identity row that resolves it.
func insertUserWithIdentity(ctx context.Context, q *sqlcgen.Queries, id *auth.Identity, now time.Time) error {
	if err := q.InsertUser(ctx, sqlcgen.InsertUserParams{
		ID: id.UserID, Login: id.Login, Name: id.Name, AvatarUrl: id.AvatarURL, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
	}); err != nil {
		return fmt.Errorf("insert user: %w", classifyWriteErr(err))
	}
	if err := claimTicketPeople(ctx, q, id.UserID, id.Login); err != nil {
		return err
	}
	return insertIdentity(ctx, q, id, now)
}

// claimTicketPeople makes a new user the developer or tester of the tickets that named their login before they signed in.
func claimTicketPeople(ctx context.Context, q *sqlcgen.Queries, userID, login string) error {
	if login == "" {
		return nil
	}
	if err := q.ClaimTicketDeveloperLogin(ctx, sqlcgen.ClaimTicketDeveloperLoginParams{UserID: userID, Login: login}); err != nil {
		return fmt.Errorf("claim tickets developed by %s: %w", login, err)
	}
	if err := q.ClaimTicketTesterLogin(ctx, sqlcgen.ClaimTicketTesterLoginParams{UserID: userID, Login: login}); err != nil {
		return fmt.Errorf("claim tickets tested by %s: %w", login, err)
	}
	return nil
}

func insertIdentity(ctx context.Context, q *sqlcgen.Queries, id *auth.Identity, now time.Time) error {
	if err := q.InsertIdentity(ctx, sqlcgen.InsertIdentityParams{
		UserID: id.UserID, Provider: string(id.Provider), ProviderUserID: id.ProviderUserID,
		Login: id.Login, Name: id.Name, Username: id.Username, AvatarUrl: id.AvatarURL, CreatedAt: now.Unix(),
	}); err != nil {
		return fmt.Errorf("insert identity: %w", classifyWriteErr(err))
	}
	return nil
}

func (r *UsersRepo) ListIdentities(ctx context.Context, userID string) ([]auth.Identity, error) {
	rows, err := r.q.ListIdentitiesByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities of %s: %w", userID, err)
	}
	out := make([]auth.Identity, 0, len(rows))
	for _, row := range rows {
		out = append(out, auth.Identity{
			UserID: row.UserID, Provider: auth.Provider(row.Provider), ProviderUserID: row.ProviderUserID,
			Login: row.Login, Name: row.Name, AvatarURL: row.AvatarUrl, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
			Username: auth.PublicUsername(auth.Provider(row.Provider), row.Login, row.Name, row.Username),
		})
	}
	return out, nil
}

func (r *UsersRepo) ListIdentityProviders(ctx context.Context) (map[string][]auth.Identity, error) {
	rows, err := r.q.ListIdentityProviders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list identity providers: %w", err)
	}
	out := make(map[string][]auth.Identity)
	for _, row := range rows {
		provider := auth.Provider(row.Provider)
		out[row.UserID] = append(out[row.UserID], auth.Identity{
			UserID: row.UserID, Provider: provider, Username: auth.PublicUsername(provider, row.Login, row.Name, row.Username),
		})
	}
	return out, nil
}

// LinkIdentity looks up the owner first so each conflict gets its own message; the PRIMARY KEY still guards the race.
func (r *UsersRepo) LinkIdentity(ctx context.Context, id *auth.Identity, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		owner, err := q.GetUserByIdentity(ctx, sqlcgen.GetUserByIdentityParams{Provider: string(id.Provider), ProviderUserID: id.ProviderUserID})
		if err == nil && owner.ID == id.UserID {
			return fmt.Errorf("%w: that %s account is already linked to you", apperrs.ErrConflict, id.Provider)
		}
		if err == nil {
			return fmt.Errorf("%w: that %s account is already linked to another user", apperrs.ErrConflict, id.Provider)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("query identity: %w", err)
		}
		if err := insertIdentity(ctx, q, id, time.Now()); err != nil {
			if errors.Is(err, apperrs.ErrConflict) {
				return fmt.Errorf("%w: a %s account is already linked; unlink it first", apperrs.ErrConflict, id.Provider)
			}
			return err
		}
		return insertOutboxRows(ctx, tx, events)
	})
}

func (r *UsersRepo) UnlinkIdentity(ctx context.Context, userID string, provider auth.Provider, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.CountIdentitiesByUser(ctx, userID)
		if err != nil {
			return fmt.Errorf("count identities of %s: %w", userID, err)
		}
		if n <= 1 {
			return fmt.Errorf("%w: this is your only sign-in", apperrs.ErrConflict)
		}
		deleted, err := q.DeleteIdentity(ctx, sqlcgen.DeleteIdentityParams{UserID: userID, Provider: string(provider)})
		if err != nil {
			return fmt.Errorf("delete %s identity of %s: %w", provider, userID, err)
		}
		if deleted == 0 {
			return fmt.Errorf("%w: no %s account is linked", apperrs.ErrNotFound, provider)
		}
		return insertOutboxRows(ctx, tx, events)
	})
}

func (r *UsersRepo) GetUserByID(ctx context.Context, id string) (*auth.User, error) {
	row, err := r.q.GetUserByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get user %s: %w", id, notFoundIfNoRows(err))
	}
	return r.user(ctx, r.q, row)
}

// GetUserPicture is the picture a person uploaded, as the data URI it is stored as, empty when they have none.
func (r *UsersRepo) GetUserPicture(ctx context.Context, id string) (string, error) {
	picture, err := r.q.GetUserPicture(ctx, id)
	if err != nil {
		return "", fmt.Errorf("get picture of %s: %w", id, notFoundIfNoRows(err))
	}
	return picture.String, nil
}

func (r *UsersRepo) GetUserByProvider(ctx context.Context, provider auth.Provider, providerUserID string) (*auth.User, error) {
	return r.getByProvider(ctx, r.q, provider, providerUserID)
}

func (r *UsersRepo) ListActiveOwnerIDs(ctx context.Context) ([]string, error) {
	ids, err := r.q.ListActiveOwnerIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active owners: %w", err)
	}
	return ids, nil
}

// ActiveOwnersOf is every active account holding workspaceID's Owner role.
func (r *UsersRepo) ActiveOwnersOf(ctx context.Context, workspaceID string) ([]*auth.User, error) {
	ids, err := r.q.ListActiveWorkspaceOwnerIDs(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list the active owners of workspace %s: %w", workspaceID, err)
	}
	return r.UsersByID(ctx, ids)
}

// FirstWorkspaceOwner is the active Owner of a workspace who has held the role longest; ErrNotFound when it has none.
func (r *UsersRepo) FirstWorkspaceOwner(ctx context.Context, workspaceID string) (string, error) {
	id, err := r.q.FirstActiveWorkspaceOwner(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("first owner of workspace %s: %w", workspaceID, notFoundIfNoRows(err))
	}
	return id, nil
}

func (r *UsersRepo) SetAccountStatus(ctx context.Context, id string, status auth.AccountStatus, events ...eventbus.OutboxEvent) error {
	if !validAccountStatus(status) {
		return fmt.Errorf("%w: invalid account status %q", apperrs.ErrInvalid, status)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		user, err := q.GetUserByID(ctx, id)
		if err != nil {
			return fmt.Errorf("get account %s: %w", id, notFoundIfNoRows(err))
		}
		if err := protectLastActiveOwner(ctx, q, user, status); err != nil {
			return err
		}
		return keepOwnerPasskey(ctx, q, anotherOwnersNeeds, func() error { return setAccountStatus(ctx, tx, q, user, status, events) })
	})
}

func setAccountStatus(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, user userRow, status auth.AccountStatus, events []eventbus.OutboxEvent) error {
	id := user.ID
	now := time.Now().Unix()
	if status == auth.AccountRemoved {
		if err := removeAccountAccess(ctx, q, id, now); err != nil {
			return err
		}
	}
	n, err := q.SetAccountStatus(ctx, sqlcgen.SetAccountStatusParams{
		AccountStatus: string(status), UpdatedAt: now, ID: id,
	})
	if err := affectedOne(n, err, "set account status %s", id); err != nil {
		return err
	}
	if err := endWhatActsForAccount(ctx, tx, q, id, time.Unix(now, 0).UTC()); err != nil {
		return err
	}
	if status == auth.AccountActive && user.AccountStatus != string(auth.AccountActive) {
		if err := passWhatAccountMissed(ctx, q, id, time.Unix(now, 0).UTC()); err != nil {
			return err
		}
	}
	return enqueueAccountEvents(ctx, tx, id, events)
}

// passWhatAccountMissed settles what fell due while the account was closed: the events its automations would have
// heard and the messages it had scheduled. None of it is caught up on.
func passWhatAccountMissed(ctx context.Context, q *sqlcgen.Queries, id string, now time.Time) error {
	made, err := q.ListAutomationIDsMadeBy(ctx, id)
	if err != nil {
		return fmt.Errorf("list automations %s made: %w", id, err)
	}
	if err := skipBacklogs(ctx, q, made, now); err != nil {
		return err
	}
	return passMissedSchedules(ctx, q, id, now)
}

func validAccountStatus(status auth.AccountStatus) bool {
	return status == auth.AccountActive || status == auth.AccountDisabled || status == auth.AccountRemoved
}

// protectLastActiveOwner keeps an active Owner on the default workspace, the one person holding the instance (ADR 0151),
// and one on any workspace, since with none left the owner wizard opens to whoever signs in.
func protectLastActiveOwner(ctx context.Context, q *sqlcgen.Queries, user userRow, status auth.AccountStatus) error {
	if user.AccountStatus != string(auth.AccountActive) || status == auth.AccountActive {
		return nil
	}
	instance, err := q.ListActiveWorkspaceOwnerIDs(ctx, tenancy.DefaultWorkspaceID)
	if err != nil {
		return fmt.Errorf("list active instance owners: %w", err)
	}
	anywhere, err := q.ListActiveOwnerIDs(ctx)
	if err != nil {
		return fmt.Errorf("list active owners: %w", err)
	}
	last := []string{user.ID}
	if slices.Equal(instance, last) || slices.Equal(anywhere, last) {
		return fmt.Errorf("%w: cannot disable or remove the last active Owner", apperrs.ErrConflict)
	}
	return nil
}

func removeAccountAccess(ctx context.Context, q *sqlcgen.Queries, id string, now int64) error {
	steps := []struct {
		name string
		run  func() error
	}{
		{"memberships", func() error { return q.DeleteAccountMemberships(ctx, id) }},
		{"overwrites", func() error { return q.DeleteAccountOverwrites(ctx, nullString(id)) }},
		{"private channels", func() error { return q.DeleteAccountPrivateChannels(ctx, id) }},
		{"tokens", func() error {
			return q.RevokeAccountPATs(ctx, sqlcgen.RevokeAccountPATsParams{RevokedAt: sql.NullInt64{Int64: now, Valid: true}, UserID: id})
		}},
		// A restore revives none of these, so the person signs in afresh and any socket they held closes with them.
		{"sessions", func() error { return q.DeleteAccountSessions(ctx, id) }},
		{"connect codes", func() error { return q.DeleteConnectCodesByUser(ctx, id) }},
		{"calendar feed", func() error { return q.CalendarFeedDelete(ctx, id) }},
		{"pairing defaults", func() error { return q.DeleteAccountPairingDefaults(ctx, id) }},
		{"pairing computers", func() error { return q.DeleteAccountPairingComputers(ctx, id) }},
		{"invitations", func() error {
			return q.EndAccountInvitations(ctx, sqlcgen.EndAccountInvitationsParams{Now: now, InvitedBy: id})
		}},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("remove account %s %s: %w", id, step.name, err)
		}
	}
	return nil
}

func enqueueAccountEvents(ctx context.Context, tx *sql.Tx, id string, events []eventbus.OutboxEvent) error {
	for _, event := range events {
		if err := insertOutboxRow(ctx, tx, event.ID, event.Topic, event.Payload); err != nil {
			return fmt.Errorf("write account event %s: %w", id, err)
		}
	}
	return nil
}

func (r *UsersRepo) CountUsers(ctx context.Context) (int, error) {
	n, err := r.q.CountUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return int(n), nil
}

func (r *UsersRepo) MarkFirstLoginDone(ctx context.Context, id string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).MarkFirstLoginDone(ctx, sqlcgen.MarkFirstLoginDoneParams{
			UpdatedAt: time.Now().Unix(), ID: id,
		})
		return affectedOne(n, err, "mark first login %s", id)
	})
}

// SetProfileOverride sets the manual name and picture, separate from the GitHub sync; nil clears back to none.
func (r *UsersRepo) SetProfileOverride(ctx context.Context, id string, displayName, avatarOverrideURL *string, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.SetDisplayName(ctx, sqlcgen.SetDisplayNameParams{DisplayName: nullStringPtr(displayName), UpdatedAt: time.Now().Unix(), ID: id})
		if err := affectedOne(n, err, "set profile override %s", id); err != nil {
			return err
		}
		if err := setPicture(ctx, q, id, avatarOverrideURL); err != nil {
			return fmt.Errorf("set picture of %s: %w", id, err)
		}
		return enqueueAccountEvents(ctx, tx, id, events)
	})
}

func setPicture(ctx context.Context, q *sqlcgen.Queries, id string, picture *string) error {
	if picture == nil {
		return q.DeleteUserPicture(ctx, id)
	}
	return q.SetUserPicture(ctx, sqlcgen.SetUserPictureParams{UserID: id, Picture: *picture})
}

// SetDisplayName sets the manual name alone, so the picture an upload stores at the same moment stays.
func (r *UsersRepo) SetDisplayName(ctx context.Context, id string, displayName *string, events ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetDisplayName(ctx, sqlcgen.SetDisplayNameParams{DisplayName: nullStringPtr(displayName), UpdatedAt: time.Now().Unix(), ID: id})
		if err != nil {
			return fmt.Errorf("set display name of %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("set display name of %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueAccountEvents(ctx, tx, id, events)
	})
}

// SetTimezone records the IANA timezone the person's app reported.
func (r *UsersRepo) SetTimezone(ctx context.Context, id, timezone string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetUserTimezone(ctx, sqlcgen.SetUserTimezoneParams{Timezone: timezone, ID: id})
		return affectedOne(n, err, "set timezone of %s", id)
	})
}

func (r *UsersRepo) getByProvider(ctx context.Context, q *sqlcgen.Queries, provider auth.Provider, providerUserID string) (*auth.User, error) {
	row, err := q.GetUserByIdentity(ctx, sqlcgen.GetUserByIdentityParams{Provider: string(provider), ProviderUserID: providerUserID})
	if err != nil {
		return nil, fmt.Errorf("get user: %w", notFoundIfNoRows(err))
	}
	return r.user(ctx, q, userRow(row))
}

// GetUserByLogin resolves a user by provider login, case-insensitive (GitHub usernames are case-insensitive).
func (r *UsersRepo) GetUserByLogin(ctx context.Context, login string) (*auth.User, error) {
	row, err := r.q.GetUserByLogin(ctx, login)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", notFoundIfNoRows(err))
	}
	return r.user(ctx, r.q, userRow(row))
}

// UserIDByIdentityLogin is the user who signs in with the provider account named login, ignoring case; found is false
// when nobody does.
func (r *UsersRepo) UserIDByIdentityLogin(ctx context.Context, provider auth.Provider, login string) (id string, found bool, err error) {
	id, err = r.q.GetUserIDByIdentityLogin(ctx, sqlcgen.GetUserIDByIdentityLoginParams{Provider: string(provider), Login: login})
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("find the %s account %s: %w", provider, login, err)
	}
	return id, true, nil
}

// ListUsers returns every workspace member, used by the notifications fan-out.
func (r *UsersRepo) ListUsers(ctx context.Context) ([]*auth.User, error) {
	rows, err := r.q.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	var out []*auth.User
	for _, row := range rows {
		u, err := r.user(ctx, r.q, userRow(row))
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// UsersByID reads the accounts with ids, so a list that names people reads only theirs.
func (r *UsersRepo) UsersByID(ctx context.Context, ids []string) ([]*auth.User, error) {
	rows, err := r.q.ListUsersByIDs(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list users by id: %w", err)
	}
	out := make([]*auth.User, 0, len(rows))
	for _, row := range rows {
		u, err := r.user(ctx, r.q, userRow(row))
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// userRow is a person as every query reads them: all but the uploaded picture itself.
type userRow = sqlcgen.GetUserByIDRow

// user is the row read through q as auth sees it, with the link to the uploaded picture.
func (r *UsersRepo) user(ctx context.Context, q *sqlcgen.Queries, row userRow) (*auth.User, error) {
	u := &auth.User{
		ID:             row.ID,
		Login:          row.Login,
		Name:           row.Name,
		AvatarURL:      row.AvatarUrl,
		FirstLoginDone: row.FirstLoginDone != 0,
		AccountStatus:  auth.AccountStatus(row.AccountStatus),
		Timezone:       row.Timezone,
		CreatedAt:      time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt:      time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.DisplayName.Valid {
		u.DisplayName = &row.DisplayName.String
	}
	if row.PictureBytes < 0 {
		return u, nil
	}
	link, err := r.pictures.of(ctx, q, row.ID, row.PictureBytes, row.UpdatedAt)
	if err != nil {
		return nil, err
	}
	u.AvatarOverrideURL = &link
	return u, nil
}

// nullStringPtr converts an optional override value to the column's nullable param type; nil clears back to SQL NULL.
func nullStringPtr(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *s, Valid: true}
}

type AllowlistRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *AllowlistRepo) Add(ctx context.Context, login string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).AddAllowlistMember(ctx, sqlcgen.AddAllowlistMemberParams{
			Login: login, AddedAt: time.Now().Unix(),
		})
		if err != nil {
			if errors.Is(classifyWriteErr(err), apperrs.ErrConflict) {
				return fmt.Errorf("%w: %s is already on the allowlist", apperrs.ErrConflict, login)
			}
			return fmt.Errorf("add member %s: %w", login, err)
		}
		return nil
	})
}

func (r *AllowlistRepo) Remove(ctx context.Context, login string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RemoveAllowlistMember(ctx, login)
		if err != nil {
			return fmt.Errorf("remove member %s: %w", login, err)
		}
		if n == 0 {
			return fmt.Errorf("%w: %s is not on the allowlist", apperrs.ErrNotFound, login)
		}
		return nil
	})
}

func (r *AllowlistRepo) Contains(ctx context.Context, login string) (bool, error) {
	n, err := r.q.CountAllowlistMember(ctx, login)
	if err != nil {
		return false, fmt.Errorf("check allowlist %s: %w", login, err)
	}
	return n > 0, nil
}

func (r *AllowlistRepo) List(ctx context.Context) ([]string, error) {
	out, err := r.q.ListAllowlist(ctx)
	if err != nil {
		return nil, fmt.Errorf("list allowlist: %w", err)
	}
	return out, nil
}

type SettingsRepo struct {
	db     *sql.DB
	w      *Serializer
	encKey []byte
	q      *sqlcgen.Queries
}

func (r *SettingsRepo) Get(ctx context.Context) (auth.Settings, error) {
	return r.readSettings(ctx, r.q)
}

// Set bumps the settings version so connection tokens regenerate; OAuth columns untouched.
func (r *SettingsRepo) Set(ctx context.Context, instanceURL string, evts ...eventbus.OutboxEvent) (auth.Settings, error) {
	return r.update(ctx, "set settings", func(q *sqlcgen.Queries) (int64, error) {
		var n int64
		// A passkey works on the domain it was made on, so moving the instance to another one leaves it without any.
		err := keepOwnerPasskey(ctx, q, turnSwitchOffFirst, func() (err error) {
			n, err = q.SetInstanceURL(ctx, sqlcgen.SetInstanceURLParams{InstanceUrl: instanceURL, UpdatedAt: time.Now().Unix()})
			return err
		})
		return n, err
	}, evts...)
}

// SetGitHubOAuth persists the GitHub OAuth App client ID/secret, encrypted at rest with the repo's injected key.
func (r *SettingsRepo) SetGitHubOAuth(ctx context.Context, clientID, clientSecret string) (auth.Settings, error) {
	encSecret, err := r.encryptSecret("github", clientSecret)
	if err != nil {
		return auth.Settings{}, err
	}
	return r.update(ctx, "set github oauth", func(q *sqlcgen.Queries) (int64, error) {
		return q.SetSettingsGitHubOAuth(ctx, sqlcgen.SetSettingsGitHubOAuthParams{
			GithubOauthClientID: clientID, GithubOauthClientSecret: encSecret, UpdatedAt: time.Now().Unix(),
		})
	})
}

// providerOAuthColumns maps each sign-in provider to its credential
// columns; the SQL below is built from this table, never from request input.
var providerOAuthColumns = map[auth.Provider][2]string{
	auth.ProviderGitHub:  {"github_oauth_client_id", "github_oauth_client_secret"},
	auth.ProviderGoogle:  {"google_oauth_client_id", "google_oauth_client_secret"},
	auth.ProviderDiscord: {"discord_oauth_client_id", "discord_oauth_client_secret"},
}

// SetProviderOAuth persists a sign-in provider's client ID/secret
// (ADR 0040), encrypted at rest exactly like SetGitHubOAuth; both empty disables it.
func (r *SettingsRepo) SetProviderOAuth(ctx context.Context, provider auth.Provider, clientID, clientSecret string, evts ...eventbus.OutboxEvent) (auth.Settings, error) {
	cols, ok := providerOAuthColumns[provider]
	if !ok {
		return auth.Settings{}, fmt.Errorf("%w: no oauth columns for provider %q", apperrs.ErrInvalid, provider)
	}
	encSecret, err := r.encryptSecret(string(provider), clientSecret)
	if err != nil {
		return auth.Settings{}, err
	}
	op := "set " + string(provider) + " oauth"
	var st auth.Settings
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		// hand-written: sqlc cannot express column names chosen at runtime
		res, err := tx.ExecContext(ctx,
			fmt.Sprintf(`UPDATE instance_settings SET %s = ?, %s = ?, updated_at = ? WHERE id = 1`, cols[0], cols[1]),
			clientID, encSecret, time.Now().Unix())
		if err != nil {
			return fmt.Errorf("%s: %w", op, err)
		}
		if n, _ := res.RowsAffected(); n == 0 { //nolint:errcheck // the SQLite driver always counts rows affected
			return fmt.Errorf("%s: %w", op, apperrs.ErrNotFound)
		}
		if st, err = r.readSettings(ctx, q); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return auth.Settings{}, err
	}
	return st, nil
}

func (r *SettingsRepo) encryptSecret(provider, secret string) (string, error) {
	if secret == "" {
		return "", nil
	}
	enc, err := crypto.Encrypt(r.encKey, []byte(secret))
	if err != nil {
		return "", fmt.Errorf("encrypt %s oauth secret: %w", provider, err)
	}
	return enc, nil
}

// update runs one UPDATE against the singleton row and returns the resulting
// Settings read inside the same transaction.
func (r *SettingsRepo) update(ctx context.Context, op string, exec func(q *sqlcgen.Queries) (int64, error), evts ...eventbus.OutboxEvent) (auth.Settings, error) {
	var st auth.Settings
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := exec(q)
		if errors.Is(err, apperrs.ErrConflict) {
			return err
		}
		if err := affectedOne(n, err, "%s", op); err != nil {
			return err
		}
		if st, err = r.readSettings(ctx, q); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return auth.Settings{}, err
	}
	return st, nil
}

// readSettings scans the singleton row, decrypting whichever OAuth secrets are stored.
func (r *SettingsRepo) readSettings(ctx context.Context, q *sqlcgen.Queries) (auth.Settings, error) {
	row, err := q.GetSettings(ctx)
	if err != nil {
		return auth.Settings{}, fmt.Errorf("get settings: %w", err)
	}
	st := auth.Settings{
		InstanceURL:          row.InstanceUrl,
		SettingsVersion:      int(row.SettingsVersion),
		GitHubOAuthClientID:  row.GithubOauthClientID,
		GoogleOAuthClientID:  row.GoogleOauthClientID,
		DiscordOAuthClientID: row.DiscordOauthClientID,
	}
	for _, p := range []struct {
		provider, sealed string
		secret           *string
	}{
		{"GitHub", row.GithubOauthClientSecret, &st.GitHubOAuthClientSecret},
		{"Google", row.GoogleOauthClientSecret, &st.GoogleOAuthClientSecret},
		{"Discord", row.DiscordOauthClientSecret, &st.DiscordOAuthClientSecret},
	} {
		if *p.secret, _, err = openOrLost(ctx, r.encKey, p.sealed, "the "+p.provider+" sign-in secret"); err != nil {
			return auth.Settings{}, err
		}
	}
	return st, nil
}
