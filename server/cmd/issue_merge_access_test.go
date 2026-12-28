package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestIssueMerge_WithNoAccessOnGitHub_KeepsTheLink: both states read as "not found" though the issue is there, so the
// merge holds, the thread says the issue is open, and the sync goes on once access is back.
func TestIssueMerge_WithNoAccessOnGitHub_KeepsTheLink(t *testing.T) {
	t.Parallel()
	for name, connect := range map[string]func(t *testing.T, f permFixture){
		"GitHub is disconnected and the App has no key": func(*testing.T, permFixture) {},
		"the App was taken off the repository": func(t *testing.T, f permFixture) {
			key, err := rsa.GenerateKey(rand.Reader, 2048)
			require.NoError(t, err)
			srv := httptest.NewServer(http.NotFoundHandler())
			t.Cleanup(srv.Close)
			require.NoError(t, f.store.ConnectorAppConfig.SetAppConfig(t.Context(), connectors.AppConfig{ConnectorID: githubConnectorID, ClientID: "Iv1.test", AppSlug: "nexul-app"}))
			f.store.ConnectorAppConfig.StubAPI = srv.URL
			pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
			require.NoError(t, f.store.ConnectorAppConfig.SetPrivateKey(t.Context(), githubConnectorID, string(pemKey)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx, on, now := t.Context(), true, time.Now()
			connect(t, f)
			require.NoError(t, f.store.Projects.AddRepo(ctx, pGeneral, workspace.RepoRef{Owner: "acme", Name: "tracker", FullName: "acme/tracker", ConnectorID: githubConnectorID, Role: workspace.RepoRoleApp}))
			_, err := f.svc.issueSyncSvc.Set(as(uOwner), pGeneral, issuesync.Change{Owner: "acme", Repo: "tracker", Enabled: &on})
			require.NoError(t, err)
			dup, err := f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Safari login", "", "", "")
			require.NoError(t, err)
			kept, err := f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Login fails", "", "", "")
			require.NoError(t, err)
			require.NoError(t, f.store.IssueSync.PutLink(ctx, issuesync.Link{Owner: "acme", Repo: "tracker", IssueNumber: 12, TicketID: dup.ID, IssueUpdatedAt: now, LinkedAt: now}))
			_, err = f.svc.ticketsSvc.Merge(signedIn(uOwner), dup.ID, kept.ID)
			require.NoError(t, err)

			require.NoError(t, f.svc.issueSyncSvc.MergeChanged(ctx, dup.ID))
			_, err = f.svc.issueSyncSvc.Push(ctx)
			require.ErrorContains(t, err, "left as it is")

			_, err = f.store.IssueSync.GetLinkByTicket(ctx, dup.ID)
			require.NoError(t, err)
			thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, wsDefault, dup.ID, uOwner)
			require.NoError(t, err)
			notes, err := f.svc.chatSvc.ListMessages(ctx, thread.ID, uOwner, 10)
			require.NoError(t, err)
			require.Len(t, notes, 1)
			assert.Contains(t, notes[0].Body, "acme/tracker#12 is still open: GitHub doesn't show it to the App.")
		})
	}
}
