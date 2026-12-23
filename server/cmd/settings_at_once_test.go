package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestChangesAtOnce_ToOneSetting_BothStay is TestChangesAtOnce_ToOneRecord_BothStay for what else is saved whole: an auto
// play, a board column, a doc folder, an issue sync, inbound mail and a person's missed-item mail.
func TestChangesAtOnce_ToOneSetting_BothStay(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	ownerID, owner := signedInOwner(t, store, svc)
	ctx := identity.WithActor(t.Context(), identity.Actor{ID: ownerID, Session: true})
	own := identitytest.OwnDevice(ctx)
	project := toolJSON(t, h, owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	columns, err := svc.workspaceSvc.ListStatusesByProject(ctx, project)
	require.NoError(t, err)
	column := columns[len(columns)-1].ID
	require.NoError(t, store.Projects.AddRepo(ctx, project, workspace.RepoRef{Owner: "acme", Name: "shop", FullName: "acme/shop"}))
	parent, err := svc.docsSvc.CreateFolder(ctx, project, "", "Parent")
	require.NoError(t, err)
	folder, err := svc.docsSvc.CreateFolder(ctx, project, "", "Racing")
	require.NoError(t, err)
	play := toolJSON(t, h, owner, "play_create", `{"workspace_id":"workspace-default","label":"Race","type":"ticket","description":"d","instructions":"i","show_when_stage":"backlog"}`)["id"].(string)
	auto, err := svc.playsSvc.CreateAutoPlay(ctx, "workspace-default", play, plays.AutoPlayInput{Moment: plays.MomentTicketCreated})
	require.NoError(t, err)
	address, level := "alice@example.com", email.LevelMentions
	_, err = svc.emailSvc.SetPreference(ctx, ownerID, email.PreferencePatch{Address: &address, Level: &level})
	require.NoError(t, err)

	for i := range 6 {
		on, name, into := i%2 == 0, fmt.Sprintf("Name %d", i), ""
		if on {
			into = parent.ID
		}
		address, secret, mode := fmt.Sprintf("tickets%d@example.com", i), strings.Repeat(fmt.Sprint(i), 32), issuesync.ModeAll
		level := email.LevelMentions
		if on {
			mode, level = issuesync.ModeLabel, email.LevelAll
		}
		tool := func(name, args string) func() error {
			return func() error {
				if text, failed := toolText(t, h, owner, name, args); failed {
					return fmt.Errorf("%s: %s", name, text)
				}
				return nil
			}
		}
		autoPlay := func(field string) func() error {
			return tool("play_update", fmt.Sprintf(`{"workspace_id":"workspace-default","id":%q,"update_auto_plays":[{"id":%q,%s}]}`, play, auto.ID, field))
		}
		status := func(field string) func() error {
			return tool("project_update", fmt.Sprintf(`{"id":%q,"statuses":{"update":[{"id":%q,%s}]}}`, project, column, field))
		}
		icon := []string{"Circle", "CircleDot"}[i%2]
		var wg sync.WaitGroup
		for _, change := range []func() error{
			autoPlay(fmt.Sprintf(`"enabled":%t`, on)),
			autoPlay(fmt.Sprintf(`"once_within_minutes":%d`, i+1)),
			status(fmt.Sprintf(`"name":%q`, name)),
			status(fmt.Sprintf(`"icon":%q`, icon)),
			func() error { _, err := svc.docsSvc.RenameFolder(ctx, folder.ID, name); return err },
			func() error { _, err := svc.docsSvc.SetFolderReview(own, folder.ID, on); return err },
			func() error { _, err := svc.docsSvc.MoveFolder(ctx, folder.ID, into); return err },
			func() error {
				_, err := svc.issueSyncSvc.Set(ctx, project, issuesync.Change{Owner: "acme", Repo: "shop", Label: &name})
				return err
			},
			func() error {
				_, err := svc.issueSyncSvc.Set(ctx, project, issuesync.Change{Owner: "acme", Repo: "shop", Mode: &mode})
				return err
			},
			func() error { _, err := svc.emailSvc.Update(own, email.Patch{InboundAddress: &address}); return err },
			func() error { _, err := svc.emailSvc.Update(own, email.Patch{InboundSecret: &secret}); return err },
			func() error {
				_, err := svc.emailSvc.SetPreference(ctx, ownerID, email.PreferencePatch{Address: &address})
				return err
			},
			func() error {
				_, err := svc.emailSvc.SetPreference(ctx, ownerID, email.PreferencePatch{Level: &level})
				return err
			},
		} {
			wg.Go(func() { assert.NoError(t, change()) })
		}
		wg.Wait()

		a, err := store.Plays.GetAutoPlay(ctx, auto.ID)
		require.NoError(t, err)
		assert.Equal(t, []any{on, i + 1}, []any{a.Enabled, a.OnceWithinMinutes}, "round %d: the auto play", i)
		c, err := store.Statuses.Get(ctx, column)
		require.NoError(t, err)
		assert.Equal(t, []string{name, icon}, []string{c.Name, string(c.Icon)}, "round %d: the column", i)
		f, err := store.Docs.GetFolder(ctx, folder.ID)
		require.NoError(t, err)
		assert.Equal(t, []any{name, on, into}, []any{f.Name, f.ReviewRequired, f.ParentID}, "round %d: the folder", i)
		syncs, err := svc.issueSyncSvc.Syncs(ctx, project)
		require.NoError(t, err)
		assert.Equal(t, []string{name, string(mode)}, []string{syncs[0].Label, string(syncs[0].Mode)}, "round %d: the issue sync", i)
		in, err := store.Email.Inbound(ctx)
		require.NoError(t, err)
		assert.Equal(t, []string{address, secret}, []string{in.Address, in.Secret}, "round %d: inbound mail", i)
		p, err := store.Email.Preference(ctx, ownerID)
		require.NoError(t, err)
		assert.Equal(t, []string{address, string(level)}, []string{p.Address, string(p.Level)}, "round %d: missed-item mail", i)
	}
}
