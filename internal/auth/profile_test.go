package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/still"
)

// uploadsMeanwhile stores a new picture right after the first read of the person, as another of their devices would.
type uploadsMeanwhile struct {
	*fakeUserStore
	picture string
}

func (u *uploadsMeanwhile) GetUserByID(ctx context.Context, id string) (*User, error) {
	read, err := u.fakeUserStore.GetUserByID(ctx, id)
	if err != nil || u.picture == "" {
		return read, err
	}
	before, picture := *read, u.picture
	u.picture = ""
	return &before, u.SetProfileOverride(ctx, id, before.DisplayName, &picture)
}

func TestUpdateProfileOverride_ANameSavedBesideAnUploadKeepsTheUpload(t *testing.T) {
	first, second := "data:image/png;base64,YWxpY2U=", "data:image/png;base64,Ym9iYnk="
	for name, sent := range map[string]string{"the link it was given": still.PersonLink("alice", first), "the same picture again": first} {
		t.Run(name, func(t *testing.T) {
			s, users, _, _ := newTestHarness(&fakeGitHub{user: ghUser("1", "alice")})
			_, _, err := users.UpsertUser(t.Context(), &Identity{UserID: "alice", Provider: ProviderGitHub, ProviderUserID: "1", Login: "alice"})
			require.NoError(t, err)
			require.NoError(t, users.SetProfileOverride(t.Context(), "alice", nil, &first))
			s.cfg.Users = &uploadsMeanwhile{fakeUserStore: users, picture: second}

			saved, err := s.UpdateProfileOverride(t.Context(), "alice", "Alice", sent)
			require.NoError(t, err)
			assert.Equal(t, "Alice", *saved.DisplayName)
			assert.Equal(t, second, users.pictures["alice"])
		})
	}
}
