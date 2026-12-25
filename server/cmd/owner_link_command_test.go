package main

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

var ownerLinkToken = regexp.MustCompile(`/login/owner#(nxo_\S+)`)

// TestOwnerLink_MadeBesideARunningServer_SignsItsOwnerInOnce runs the command on the file a server has open: the page's
// address uses nothing up, the button's request does, both ends are in the audit log, and no row or log holds the token.
func TestOwnerLink_MadeBesideARunningServer_SignsItsOwnerInOnce(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "nexul.db")
	migrated.Copy(t, dbPath)
	db, err := storage.OpenDB(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	h, store, svc := routerOver(t, db)
	userID, _ := signedInOwner(t, store, svc)
	owner, err := store.Users.GetUserByID(t.Context(), userID)
	require.NoError(t, err)
	run := func(args ...string) string {
		var out bytes.Buffer
		require.NoError(t, ownerLinkCommand(append([]string{"--db", dbPath}, args...), &out))
		return out.String()
	}
	redeem := func(token string) int {
		return callAPI(t, h, http.MethodPost, "/api/auth/owner-links/redeem", "", `{"token":"`+token+`"}`).Code
	}
	before := len(auditRows(t, store))

	assert.Equal(t, owner.Login+"\n", run("--list"))
	assert.Len(t, auditRows(t, store), before, "naming the Owners makes no link")
	first := ownerLinkToken.FindStringSubmatch(run())
	require.Len(t, first, 2)
	printed := run("--owner", owner.Login)
	second := ownerLinkToken.FindStringSubmatch(printed)
	require.Len(t, second, 2)

	assert.NotEqual(t, http.StatusOK, callAPI(t, h, http.MethodGet, "/api/auth/owner-links/redeem", "", "").Code)
	callAPI(t, h, http.MethodGet, "/login/owner", "", "")
	assert.Equal(t, http.StatusBadRequest, redeem(first[1]), "the newer link ended it")
	rec := callAPI(t, h, http.MethodPost, "/api/auth/owner-links/redeem", "", `{"token":"`+second[1]+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	session := decodeBody[struct {
		Token string `json:"token"`
	}](t, rec).Token
	assert.Equal(t, http.StatusOK, callAPI(t, h, http.MethodGet, "/api/instance/backups", session, "").Code, "it is the Owner's ordinary session")
	assert.Equal(t, http.StatusBadRequest, redeem(second[1]), "it works once")

	var rows []string
	for _, r := range auditRows(t, store)[:3] {
		rows = append(rows, r.ActorType+" "+r.Via+" "+r.Action)
	}
	assert.ElementsMatch(t, []string{
		"user owner_link POST /api/auth/owner-links/redeem", "server server nexul server owner-link for " + owner.Login, "server server nexul server owner-link for " + owner.Login,
	}, rows)
	for table, content := range rowsByTable(t, db) {
		assert.NotContains(t, content, strings.TrimPrefix(second[1], "nxo_"), "%s holds the token", table)
	}
}

func TestOwnerLink_WithoutADatabaseOfThisRelease_ChangesNothing(t *testing.T) {
	t.Parallel()
	none := filepath.Join(t.TempDir(), "nexul.db")
	require.ErrorContains(t, ownerLinkCommand([]string{"--db", none}, &bytes.Buffer{}), "no database at")
	_, err := os.Stat(none)
	require.ErrorIs(t, err, os.ErrNotExist, "it made an empty one")

	for name, sql := range map[string]string{
		"earlier release":        `DELETE FROM schema_migrations WHERE version = (SELECT max(version) FROM schema_migrations)`,
		"newer than this binary": `INSERT INTO schema_migrations (version, applied_at) VALUES ('9999_later', 1)`,
	} {
		path := filepath.Join(t.TempDir(), "nexul.db")
		migrated.Copy(t, path)
		db, err := storage.OpenDB(path)
		require.NoError(t, err)
		_, err = db.Exec(sql)
		require.NoError(t, err)
		require.NoError(t, db.Close())
		require.ErrorContains(t, ownerLinkCommand([]string{"--db", path}, &bytes.Buffer{}), name)
	}
}

// TestOwnerLink_IsForAnActiveOwnerOfTheInstanceAlone: an Owner of another workspace, and one whose account is disabled,
// get none.
func TestOwnerLink_IsForAnActiveOwnerOfTheInstanceAlone(t *testing.T) {
	t.Parallel()
	v := newViewAsFixture(t)
	logins := func() []string {
		owners, err := v.f.svc.authSvc.OwnersToLink(t.Context())
		require.NoError(t, err)
		var out []string
		for _, o := range owners {
			out = append(out, o.ID)
		}
		return out
	}
	now := time.Now()
	require.NoError(t, v.f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-other-owner", WorkspaceID: wsOther, Name: "Owner", IsOwnerRole: true, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, v.f.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: uWriter, WorkspaceID: wsOther, RoleID: "role-other-owner", CreatedAt: now}))
	assert.ElementsMatch(t, []string{uOwner, uOwnerToo}, logins())
	require.NoError(t, v.f.store.Users.SetAccountStatus(t.Context(), uOwnerToo, auth.AccountDisabled))
	assert.Equal(t, []string{uOwner}, logins())
}
