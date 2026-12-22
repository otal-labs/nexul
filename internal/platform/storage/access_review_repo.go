package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var (
	_ auth.AccessReviewStore        = (*UsersRepo)(nil)
	_ auth.AccessReviewSignOffStore = (*UsersRepo)(nil)
)

// AccessReview reads one page in five statements however many people, tokens and projects it holds.
func (r *UsersRepo) AccessReview(ctx context.Context, now, cutoff, grantAfter time.Time, w paging.Window) ([]auth.AccessReviewPerson, int, error) {
	nowAt := sql.NullInt64{Int64: now.Unix(), Valid: true}
	grantAt := sql.NullInt64{Int64: grantAfter.Unix(), Valid: true}
	rows, err := r.q.ListAccessReviewPeople(ctx, sqlcgen.ListAccessReviewPeopleParams{
		Now: nowAt, GrantAfter: grantAt, Cutoff: cutoff.Unix(), Lim: int64(w.Limit), Off: int64(w.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list access review people: %w", err)
	}
	total, err := r.q.CountAccessReviewPeople(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count access review people: %w", err)
	}
	people := make([]auth.AccessReviewPerson, len(rows))
	at := make(map[string]*auth.AccessReviewPerson, len(rows))
	ids := make([]string, len(rows))
	for i, row := range rows {
		people[i] = toAccessReviewPerson(row)
		link, err := r.pictures.of(ctx, r.q, row.ID, row.PictureBytes, row.UpdatedAt)
		if err != nil {
			return nil, 0, err
		}
		if link != "" {
			people[i].AvatarURL = link
		}
		at[row.ID], ids[i] = &people[i], row.ID
	}
	if len(ids) == 0 {
		return people, int(total), nil
	}
	roles, err := r.q.ListAccessReviewRoles(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("list access review roles: %w", err)
	}
	for _, role := range roles {
		p := at[role.UserID]
		p.Roles = append(p.Roles, auth.AccessReviewRole{WorkspaceName: role.WorkspaceName, RoleName: role.RoleName, IsOwner: role.IsOwnerRole != 0})
	}
	tokens, err := r.q.ListAccessReviewTokens(ctx, sqlcgen.ListAccessReviewTokensParams{UserIds: ids, Now: nowAt, GrantAfter: grantAt})
	if err != nil {
		return nil, 0, fmt.Errorf("list access review tokens: %w", err)
	}
	for _, t := range tokens {
		token, err := toAccessReviewToken(t, cutoff)
		if err != nil {
			return nil, 0, err
		}
		p := at[t.UserID]
		p.Tokens = append(p.Tokens, token)
	}
	if err := r.nameProjects(ctx, people); err != nil {
		return nil, 0, err
	}
	return people, int(total), nil
}

// AccessReviewCredentials reads one page of every live credential no person signs in with, and their total, in one
// statement; the total rides on each row, so a page past the end reads zero.
func (r *UsersRepo) AccessReviewCredentials(ctx context.Context, now, cutoff time.Time, w paging.Window) ([]auth.AccessReviewCredential, int, error) {
	rows, err := r.q.ListAccessReviewCredentials(ctx, sqlcgen.ListAccessReviewCredentialsParams{
		Now: now.Unix(), Cutoff: cutoff.Unix(), Lim: int64(w.Limit), Off: int64(w.Offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list access review credentials: %w", err)
	}
	out := make([]auth.AccessReviewCredential, len(rows))
	total := 0
	for i, row := range rows {
		c := auth.AccessReviewCredential{
			Kind: row.Kind, ID: row.ID, Name: row.Name, Place: row.Place, WorkspaceSlug: row.WorkspaceSlug, ProjectID: row.ProjectID,
			TargetID: row.TargetID, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), TracksUse: row.TracksUse != 0, Stale: row.Stale != 0,
		}
		if row.MakerLogin != "" {
			c.MadeBy = &auth.AccessReviewMaker{ID: row.MakerID, Login: row.MakerLogin, Name: row.MakerName}
		}
		if row.LastUsedAt > 0 {
			used := time.Unix(row.LastUsedAt, 0).UTC()
			c.LastUsedAt = &used
		}
		out[i], total = c, int(row.Total)
	}
	return out, total, nil
}

// nameProjects fills each token's project keys from one read of every project the page's tokens hold.
func (r *UsersRepo) nameProjects(ctx context.Context, people []auth.AccessReviewPerson) error {
	projectIDs := map[string]bool{}
	for _, p := range people {
		for _, t := range p.Tokens {
			for _, id := range t.ProjectIDs {
				projectIDs[id] = true
			}
		}
	}
	if len(projectIDs) == 0 {
		return nil
	}
	rows, err := r.q.ListAccessReviewProjectKeys(ctx, slices.Collect(maps.Keys(projectIDs)))
	if err != nil {
		return fmt.Errorf("list access review projects: %w", err)
	}
	keys := make(map[string]string, len(rows))
	for _, row := range rows {
		keys[row.ID] = row.Prefix
	}
	for i := range people {
		for j := range people[i].Tokens {
			t := &people[i].Tokens[j]
			for _, id := range t.ProjectIDs {
				if key, ok := keys[id]; ok {
					t.ProjectKeys = append(t.ProjectKeys, key)
				}
			}
		}
	}
	return nil
}

func toAccessReviewPerson(row sqlcgen.ListAccessReviewPeopleRow) auth.AccessReviewPerson {
	p := auth.AccessReviewPerson{
		ID: row.ID, Login: row.Login, Name: row.Name, DisplayName: row.DisplayName, AvatarURL: row.AvatarUrl,
		Status: auth.AccountStatus(row.AccountStatus), CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), Stale: row.Stale != 0,
		Roles: []auth.AccessReviewRole{}, Tokens: []auth.AccessReviewToken{},
	}
	if row.SignedInAt > 0 {
		signedIn := time.Unix(row.SignedInAt, 0).UTC()
		p.SignedInAt = &signedIn
	}
	return p
}

func toAccessReviewToken(row sqlcgen.ListAccessReviewTokensRow, cutoff time.Time) (auth.AccessReviewToken, error) {
	t := auth.AccessReviewToken{
		ID: row.ID, Name: row.Name, Kind: "personal", CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), LastUsedAt: unixPtrFromNull(row.LastUsedAt),
		ProjectKeys: []string{},
	}
	if err := json.Unmarshal([]byte(row.ProjectIds), &t.ProjectIDs); err != nil {
		return t, fmt.Errorf("decode projects of token %s: %w", row.ID, err)
	}
	if row.ComputerID != "" {
		t.Kind = "computer"
	}
	if row.OauthClientID != "" {
		t.Kind = "oauth"
	}
	used := t.CreatedAt
	if t.LastUsedAt != nil {
		used = *t.LastUsedAt
	}
	t.Stale = used.Before(cutoff)
	return t, nil
}
