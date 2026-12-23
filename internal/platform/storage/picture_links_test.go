package storage

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/auth"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/still"
)

// Two pictures are the same size, so only the commit between them tells a kept link it is old.
var drawnPictures = []string{"data:image/png;base64,YWxpY2U=", "data:image/png;base64,Ym9iYnk=", "data:image/gif;base64,YSBsb25nZXIgb25l"}

func TestUsersRepo_EveryReadNamesThePictureStoredNow(t *testing.T) {
	t.Parallel()
	db := newTestDB(t)
	s, other := New(db, testEncKey), New(db, testEncKey)
	ctx := t.Context()
	people := []string{"alice", "bob"}
	for _, id := range people {
		_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
		require.NoError(t, err)
	}
	rapid.Check(t, func(t *rapid.T) {
		person := rapid.SampledFrom(people)
		t.Repeat(map[string]func(*rapid.T){
			"uploads": func(t *rapid.T) {
				picture := rapid.SampledFrom(drawnPictures).Draw(t, "picture")
				require.NoError(t, s.Users.SetProfileOverride(ctx, person.Draw(t, "person"), nil, &picture))
			},
			"removes it": func(t *rapid.T) {
				require.NoError(t, s.Users.SetProfileOverride(ctx, person.Draw(t, "person"), nil, nil))
			},
			"signs in again": func(t *rapid.T) {
				id := person.Draw(t, "person")
				_, _, err := s.Users.UpsertUser(ctx, newTestUser(id, id, id))
				require.NoError(t, err)
			},
			"another server's upload": func(t *rapid.T) {
				id := person.Draw(t, "person")
				old, err := other.Users.GetUserPicture(ctx, id)
				require.NoError(t, err)
				picture := drawnPictures[2]
				if old == picture {
					picture = drawnPictures[0]
				}
				require.NoError(t, other.Users.SetProfileOverride(ctx, id, nil, &picture))
			},
			"": func(t *rapid.T) {
				for _, id := range people {
					picture, err := s.Users.GetUserPicture(ctx, id)
					require.NoError(t, err)
					require.Equal(t, linkOf(id, picture), linksRead(t, s, id), "%s", id)
				}
			},
		})
	})
}

// linkOf is what each read should say of picture: the link a person is read with by id, login, sign-in, list and ids,
// and the one the access review shows.
func linkOf(id, picture string) []string {
	if picture == "" {
		return []string{"none", "none", "none", "none", "none", "https://avatar/" + id}
	}
	link := still.PersonLink(id, picture)
	return []string{link, link, link, link, link, link}
}

func linksRead(t *rapid.T, s *Store, id string) []string {
	ctx := t.Context()
	byID, err := s.Users.GetUserByID(ctx, id)
	require.NoError(t, err)
	byLogin, err := s.Users.GetUserByLogin(ctx, id)
	require.NoError(t, err)
	bySignIn, err := s.Users.GetUserByProvider(ctx, auth.ProviderGitHub, id)
	require.NoError(t, err)
	all, err := s.Users.ListUsers(ctx)
	require.NoError(t, err)
	named, err := s.Users.UsersByID(ctx, []string{id})
	require.NoError(t, err)
	out := []string{}
	for _, u := range append([]*auth.User{byID, byLogin, bySignIn}, append(all, named...)...) {
		if u.ID != id {
			continue
		}
		if u.AvatarOverrideURL == nil {
			out = append(out, "none")
			continue
		}
		out = append(out, *u.AvatarOverrideURL)
	}
	now := time.Now()
	reviewed, _, err := s.Users.AccessReview(ctx, now, now, now, paging.Window{Limit: 10})
	require.NoError(t, err)
	for _, p := range reviewed {
		if p.ID == id {
			out = append(out, p.AvatarURL)
		}
	}
	return out
}

func TestUsersRepo_APictureReadInATransactionThatIsUndone_LeavesNoLink(t *testing.T) {
	t.Parallel()
	s, ctx := newTestStore(t), t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("alice", "alice", "alice"))
	require.NoError(t, err)
	kept, undone := drawnPictures[0], drawnPictures[1]
	require.NoError(t, s.Users.SetProfileOverride(ctx, "alice", nil, &kept))
	err = s.w.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE user_pictures SET picture = ? WHERE user_id = 'alice'`, undone)
		require.NoError(t, err)
		u, err := s.Users.getByProvider(ctx, s.Users.q.WithTx(tx), auth.ProviderGitHub, "alice")
		require.NoError(t, err)
		require.Equal(t, still.PersonLink("alice", undone), *u.AvatarOverrideURL, "the transaction reads what it wrote")
		return context.Canceled
	})
	require.ErrorIs(t, err, context.Canceled)
	u, err := s.Users.GetUserByID(ctx, "alice")
	require.NoError(t, err)
	require.Equal(t, still.PersonLink("alice", kept), *u.AvatarOverrideURL)
}

func TestUsersRepo_SetDisplayName_LeavesThePicture(t *testing.T) {
	t.Parallel()
	s, ctx := newTestStore(t), t.Context()
	_, _, err := s.Users.UpsertUser(ctx, newTestUser("alice", "alice", "alice"))
	require.NoError(t, err)
	name, picture := "Alice", drawnPictures[0]
	require.NoError(t, s.Users.SetProfileOverride(ctx, "alice", nil, &picture))
	require.NoError(t, s.Users.SetDisplayName(ctx, "alice", &name))
	stored, err := s.Users.GetUserPicture(ctx, "alice")
	require.NoError(t, err)
	require.Equal(t, picture, stored)
	require.ErrorIs(t, s.Users.SetDisplayName(ctx, "nobody", &name), apperrs.ErrNotFound)
}
