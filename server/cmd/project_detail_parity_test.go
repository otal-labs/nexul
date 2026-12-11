package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// partRoutes is the HTTP route each part of project_get comes from, which answers the same person the same way.
var partRoutes = map[string]string{
	"repositories":      "/api/projects/{id}/repos",
	"statuses":          "/api/statuses?project_id={id}",
	"labels":            "/api/tickets/labels?project_id={id}",
	"doc_folders":       "/api/docs/folders?project_id={id}",
	"docs_mirror":       "/api/docs/mirror?project_id={id}",
	"github_issue_sync": "/api/projects/{id}/issue-sync",
	"secret_scans":      "/api/projects/{id}/secret-scans",
	"views":             "/api/ticket-views?project_id={id}",
	"mail_address":      "/api/projects/{id}/mail-address",
	"releases":          "/api/releases?project_id={id}",
	"delete_impact":     "/api/projects/{id}/impact",
}

// TestProjectDetail_EachCallerGetsOverMCPThePartsHTTPAnswersThem: for an Owner, a member holding projects:read, one
// in the project without it, one denied a folder and an outsider, project_get, GET /api/projects/{id}/detail and the
// part's own route agree part by part on what is given and what is left out, and on what a list part holds. A token
// held to the project, which only MCP takes, answers as its person.
func TestProjectDetail_EachCallerGetsOverMCPThePartsHTTPAnswersThem(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	h, _, svc := routerOver(t, f.db)
	ctx := t.Context()
	folder, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Sales")
	require.NoError(t, err)
	require.NoError(t, f.store.Access.Set(ctx, "project", pGeneral, uReader, grant("projects:read"), nil))
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "folder", []string{folder.ID}, access.Targets{UserIDs: []string{uReader}},
		[]permissions.Action{permissions.DocsRead}, access.StateDeny))
	token := map[string]string{}
	for _, user := range []string{uOwner, uReader, uWriter, uOutsider} {
		token[user], _, err = svc.authSvc.MintPAT(ctx, user, "parity")
		require.NoError(t, err)
	}
	session, err := svc.authSvc.CreateSession(ctx, uOwner)
	require.NoError(t, err)
	scoped := decodeBody[struct {
		Token string `json:"token"`
	}](t, callAPI(t, h, http.MethodPost, "/api/auth/tokens", session, `{"name":"held","project_ids":["`+pGeneral+`"]}`)).Token
	require.NotEmpty(t, scoped)

	detail := func(raw string) map[string]any {
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &out), raw)
		return out
	}
	viaMCP := func(tok string) (map[string]any, bool) {
		text, failed := toolText(t, h, tok, "project_get", `{"id":"`+pGeneral+`"}`)
		if failed {
			return nil, false
		}
		return detail(text), true
	}
	viaHTTP := func(tok string) (map[string]any, bool) {
		rec := callAPI(t, h, http.MethodGet, "/api/projects/"+pGeneral+"/detail", tok, "")
		if rec.Code != http.StatusOK {
			return nil, false
		}
		return detail(rec.Body.String()), true
	}
	omitted := func(d map[string]any) []string {
		out := []string{}
		for _, v := range asList(d["omitted"]) {
			out = append(out, v.(string))
		}
		slices.Sort(out)
		return out
	}
	for name, who := range map[string]struct{ user, mcp string }{
		"the Owner": {uOwner, token[uOwner]}, "a member with projects:read and a folder denied": {uReader, token[uReader]},
		"a member without projects:read": {uWriter, token[uWriter]}, "an outsider": {uOutsider, token[uOutsider]},
		"a token held to the project": {uOwner, scoped},
	} {
		httpDetail, httpOK := viaHTTP(token[who.user])
		mcpDetail, mcpOK := viaMCP(who.mcp)
		require.Equal(t, httpOK, mcpOK, "%s: both doors give the project or neither does", name)
		if !httpOK {
			continue
		}
		assert.Equal(t, omitted(httpDetail), omitted(mcpDetail), "%s: the same parts left out", name)
		for part, route := range partRoutes {
			rec := callAPI(t, h, http.MethodGet, strings.ReplaceAll(route, "{id}", pGeneral), token[who.user], "")
			assert.Equal(t, rec.Code == http.StatusOK, !slices.Contains(omitted(mcpDetail), part), "%s: %s against its route (%d)", name, part, rec.Code)
			if rec.Code != http.StatusOK {
				continue
			}
			var fromRoute any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &fromRoute))
			if list, ok := fromRoute.([]any); ok {
				assert.Len(t, asList(mcpDetail[part]), len(list), "%s: %s holds what its route lists", name, part)
			}
		}
	}
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
