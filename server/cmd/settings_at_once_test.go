package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/skills"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestChangesAtOnce_ToOneSetting_BothStay is TestChangesAtOnce_ToOneRecord_BothStay for what else is saved whole: an auto
// play, a board column, a doc folder, an issue sync, inbound mail, a person's missed-item mail, a workspace's mention chip, a
// built-in play's text, a workspace's run caps, an interview source, a stack's ownership, and a computer's placement and setup.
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

	runner := plays.NewRunner(plays.RunnerConfig{Plays: store.Plays, Trails: store.PlayTrails, Queue: store.PlayQueue, Perm: svc.accessSvc})
	builtin, err := svc.playsSvc.BuiltinPlay(ctx, "workspace-default", plays.UpdateDocKey)
	require.NoError(t, err)
	source, err := svc.memoriesSvc.AddSource(ctx, memories.InterviewSource{ProjectID: project, Kind: memories.SourceText, Label: "Notes", Body: "Ship on Fridays.", Stance: memories.StanceFollow})
	require.NoError(t, err)
	created := time.Now()
	require.NoError(t, store.Pairing.CreateComputer(ctx, pairing.Computer{ID: "c-laptop", UserID: ownerID, Name: "Laptop", Kind: harness.KindT3Code, ServerURL: "https://example.com", CreatedAt: created, UpdatedAt: created}))
	statusStacks(t, store)
	stackUpdate := tool(t, deploy.MCPTools(svc.deploySvc), "stack_update")
	me, err := store.Users.GetUserByID(ctx, ownerID)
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
		caps, stance, noFolder, runs := 10+i, []string{memories.StanceFollow, memories.StanceQuestion}[i%2], "", i%4+1
		require.NoError(t, store.Pairing.SetComputerPlacement(ctx, ownerID, "c-laptop", pairing.MaxRunsAtOnce, "t3-project", created))
		require.NoError(t, store.Pairing.SaveProviderSetup(ctx, "c-laptop", pairing.ProviderSetup{Provider: "codex", ConfirmedAt: &created, SkillsVersion: "old"}, created,
			eventbus.OutboxEvent{ID: fmt.Sprintf("setup-%d", i), Topic: "test.setup", Payload: map[string]string{}}))
		stackOwner := ""
		if on {
			stackOwner = me.Login
		}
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
			func() error {
				_, err := svc.tenancySvc.Rename(ctx, ownerID, "workspace-default", &name, nil)
				return err
			},
			func() error {
				_, err := svc.tenancySvc.SetMentionChipTemplate(ctx, ownerID, "workspace-default", "chip "+name)
				return err
			},
			tool("play_update", fmt.Sprintf(`{"workspace_id":"workspace-default","id":%q,"enabled":%t}`, builtin.ID, on)),
			func() error {
				_, err := stackUpdate.Call(ctx, json.RawMessage(fmt.Sprintf(`{"id":"stack-site","ownership":{"owner":%q}}`, stackOwner)))
				return err
			},
			func() error {
				_, err := stackUpdate.Call(ctx, json.RawMessage(fmt.Sprintf(`{"id":"stack-site","ownership":{"rules":[{"path":%q,"owner":%q}]}}`, name, me.Login)))
				return err
			},
			func() error {
				_, err := svc.playsSvc.SetBuiltinInstructions(ctx, "workspace-default", plays.UpdateDocKey, name)
				return err
			},
			func() error {
				_, err := runner.SetRunCaps(ctx, "workspace-default", plays.RunCapsPatch{MonthlyRuns: &caps})
				return err
			},
			func() error {
				_, err := runner.SetRunCaps(ctx, "workspace-default", plays.RunCapsPatch{BreakerRuns: &caps})
				return err
			},
			func() error {
				_, err := svc.memoriesSvc.UpdateSource(ctx, source.ID, memories.SourceChange{Label: &name})
				return err
			},
			func() error {
				_, err := svc.memoriesSvc.UpdateSource(ctx, source.ID, memories.SourceChange{Stance: &stance})
				return err
			},
			func() error {
				_, err := svc.pairingSvc.UpdateComputer(ctx, ownerID, "c-laptop", pairing.ComputerPatch{RunsAtOnce: &runs})
				return err
			},
			func() error {
				_, err := svc.pairingSvc.UpdateComputer(ctx, ownerID, "c-laptop", pairing.ComputerPatch{ChatProjectID: &noFolder})
				return err
			},
			func() error {
				_, err := svc.pairingSvc.UnconfirmProviderSetup(ctx, ownerID, "c-laptop", "codex")
				return err
			},
			func() error {
				// Coming after the confirmation is withdrawn, it has nothing to record.
				if _, err := svc.pairingSvc.RecordSkillsVersion(ctx, ownerID, "c-laptop", skills.SetVersion); err != nil && !errors.Is(err, apperrs.ErrInvalid) {
					return err
				}
				return nil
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
		ws, err := store.Workspaces.Get(ctx, "workspace-default")
		require.NoError(t, err)
		assert.Equal(t, []string{name, "chip " + name}, []string{ws.Name, ws.MentionChipTemplate}, "round %d: the workspace", i)
		b, err := store.Plays.Get(ctx, builtin.ID)
		require.NoError(t, err)
		assert.Equal(t, []any{on, name}, []any{b.Enabled, b.Instructions}, "round %d: the built-in play", i)
		rc, err := store.PlayQueue.RunCaps(ctx, "workspace-default")
		require.NoError(t, err)
		assert.Equal(t, []int{caps, caps}, []int{rc.MonthlyRuns, rc.BreakerRuns}, "round %d: the run caps", i)
		src, err := store.Memories.GetSource(ctx, source.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{name, stance}, []string{src.Label, src.Stance}, "round %d: the interview source", i)
		own, err := store.StackOwnership.Ownership(ctx, "stack-site")
		require.NoError(t, err)
		require.Len(t, own.Rules, 1, "round %d: the stack's ownership", i)
		assert.Equal(t, []any{on, name}, []any{own.OwnerID == ownerID, own.Rules[0].Path}, "round %d: the stack's ownership", i)
		computer, err := store.Pairing.GetComputer(ctx, ownerID, "c-laptop")
		require.NoError(t, err)
		assert.Equal(t, []any{runs, ""}, []any{computer.RunsAtOnce, computer.ChatProjectID}, "round %d: the computer's placement", i)
		setups, err := store.Pairing.ListProviderSetups(ctx, "c-laptop")
		require.NoError(t, err)
		assert.Nil(t, setups[0].ConfirmedAt, "round %d: the withdrawn setup", i)
	}
}
