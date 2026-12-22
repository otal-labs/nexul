package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The picture is stored in the row every request reads to know who made it, so a read that takes it takes megabytes.
func TestRequests_ReadThePersonWithoutTheirPicture(t *testing.T) {
	t.Parallel()
	db, st := countedDB(t)
	h, store, svc := routerOver(t, db)
	alice, token := signedInOwner(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), alice)
	require.NoError(t, err)
	picture := "data:image/png;base64," + strings.Repeat("R0lG", 512*1024)
	require.NoError(t, store.Users.SetProfileOverride(t.Context(), alice, nil, &picture))

	paths := []string{"/api/auth/me", "/api/team", "/api/workspaces/workspace-default/people", "/api/auth/access-review"}
	// The first read after a change to a person names the version of their picture, which takes all of it once.
	require.Equal(t, http.StatusOK, callAPI(t, h, http.MethodGet, paths[0], token, "").Code)
	for _, credential := range []string{session, token} {
		for _, path := range paths {
			st.Reset()
			rec := callAPI(t, h, http.MethodGet, path, credential, "")
			require.Equal(t, http.StatusOK, rec.Code, "%s: %s", path, rec.Body.String())
			assert.Less(t, st.Bytes(), int64(100_000), "%s reads a picture of %d bytes", path, len(picture))
		}
	}
}
