package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRolesRead_GuardsARolesPermissionsOnBothDoors: every member reads a workspace's roles by name, which pickers and
// permission panels need, and only a holder of roles:read reads what each role grants, over HTTP and over MCP alike.
func TestRolesRead_GuardsARolesPermissionsOnBothDoors(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	h, _, svc := routerOver(t, f.db)
	grantRole(t, f, "role-steward", "roles:read")
	tok := func(user string) string {
		token, _, err := svc.authSvc.MintPAT(t.Context(), user, "roles read")
		require.NoError(t, err)
		return token
	}
	writer := map[string]string{"role-writer": "", "role-steward": ""}
	for user, wantsPermissions := range map[string]bool{uWriter: false, uSteward: true, uOwner: true} {
		token := tok(user)
		rec := callAPI(t, h, http.MethodGet, "/api/workspaces/"+wsDefault+"/roles", token, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var listed []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			Permissions []string `json:"permissions"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listed))
		viaMCP := toolJSON(t, h, token, "workspace_list", `{"id":"`+wsDefault+`"}`)["items"].([]any)[0].(map[string]any)["roles"].([]any)
		require.Len(t, viaMCP, len(listed), "%s: both doors list the same roles", user)
		for i, r := range listed {
			assert.NotEmpty(t, r.Name, "%s: every member reads a role's name", user)
			fromMCP := viaMCP[i].(map[string]any)
			assert.Equal(t, r.ID, fromMCP["id"])
			if _, ok := writer[r.ID]; ok {
				assert.Equal(t, wantsPermissions, len(r.Permissions) > 0, "%s: %s's permissions over HTTP", user, r.ID)
				assert.Equal(t, wantsPermissions, len(fromMCP["permissions"].([]any)) > 0, "%s: %s's permissions over MCP", user, r.ID)
			}
		}
		one := callAPI(t, h, http.MethodGet, "/api/workspaces/"+wsDefault+"/roles/role-writer", token, "")
		require.Equal(t, http.StatusOK, one.Code)
		assert.Equal(t, wantsPermissions, json.Valid(one.Body.Bytes()) && !emptyPermissions(t, one.Body.Bytes()), "%s: one role read", user)
	}
}

// TestMembersRead_TheMemberListTakesItBesideWrite: the member list with each member's role and the open invites is
// read with members:read; a role that manages members but was given no read no longer gets it.
func TestMembersRead_TheMemberListTakesItBesideWrite(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	h, _, svc := routerOver(t, f.db)
	read := func(user string) int {
		token, _, err := svc.authSvc.MintPAT(t.Context(), user, "members read")
		require.NoError(t, err)
		return callAPI(t, h, http.MethodGet, "/api/workspaces/"+wsDefault+"/members", token, "").Code
	}
	assert.Equal(t, http.StatusForbidden, read(uManager), "members:write without members:read")
	grantRole(t, f, "role-manager", "members:read")
	assert.Equal(t, http.StatusOK, read(uManager))
	assert.Equal(t, http.StatusForbidden, read(uWriter), "neither")
	assert.Equal(t, http.StatusOK, read(uOwner))
}

func emptyPermissions(t *testing.T, body []byte) bool {
	t.Helper()
	var r struct {
		Permissions []string `json:"permissions"`
	}
	require.NoError(t, json.Unmarshal(body, &r))
	return len(r.Permissions) == 0
}

func grantRole(t *testing.T, f permFixture, roleID, action string) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `UPDATE roles SET permissions = json_insert(permissions, '$[#]', ?) WHERE id = ?`, action, roleID)
	require.NoError(t, err)
}
