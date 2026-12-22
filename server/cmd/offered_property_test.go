package main

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// offeredWorld is one person with two roles, and one of everything a rule can sit on.
type offeredWorld struct {
	permFixture
	stack         *deploy.Stack
	folder, doc   string
	play          *plays.Play
	runner        *plays.Runner
	machines      *runner.Service
	pendingDeploy string
	// answers are explain's to the person in this case, by the kind of item, since several controls read one.
	answers map[string]*access.Explanation
	// folders and listed are what the folder tree and the play list hold in this case, read once as a screen reads them.
	folders *[]docs.FolderView
	listed  *[]plays.Listed
}

const offeredRole, offeredSecondRole = "role-shipper", "role-hosting"

func newOfferedWorld(t *testing.T) *offeredWorld {
	t.Helper()
	f := machinesFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	require.NoError(t, f.svc.tenancySvc.SetMemberRoles(as(uOwner), uOwner, wsDefault, uShipper, offeredRole, offeredSecondRole))
	folder, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Runbooks")
	require.NoError(t, err)
	require.NoError(t, f.store.Docs.Create(ctx, &docs.Doc{ID: "doc-runbook", ProjectID: pGeneral, FolderID: folder.ID, Title: "Restart", Body: `{"type":"doc","content":[]}`, Version: 1, CreatedAt: now, UpdatedAt: now}))
	play := &plays.Play{ID: "play-notes", WorkspaceID: wsDefault, Label: "Release notes", Type: plays.TypeDoc, Instructions: "Write them.", Enabled: true, ExcludedProjectIDs: []string{}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, f.store.Plays.Create(ctx, play, plays.Revision{}))
	w := &offeredWorld{permFixture: f, stack: newStackOn(t, f, "m2"), folder: folder.ID, doc: "doc-runbook", play: play,
		machines: runner.NewService(f.store.Runners, nil).WithMachines(f.store.Machines).WithGate(f.svc.accessSvc),
		runner: plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Perm: f.svc.accessSvc,
			Targets: playsTargetReader{tickets: f.svc.ticketsSvc, docs: f.svc.docsSvc, workspace: f.svc.workspaceSvc}, Projects: playsProjectLookup{memoriesProjectLookup{projects: f.store.Projects}}, Harness: playsHarnessResolver{svc: f.svc.pairingSvc}})}
	d, err := f.svc.deploySvc.Deploy(as(uOwner), deploy.DeployRequest{StackID: w.stack.ID, Image: "api:1"})
	require.NoError(t, err)
	w.pendingDeploy = d.ID
	return w
}

// request is one call by a person, with the memo of access answers the server gives each request.
func (w *offeredWorld) request(userID string) context.Context {
	return access.WithMemo(as(userID), w.svc.accessSvc.NewMemo())
}

// drawRules gives the person's two roles random permissions, and every place random rules for each role and the person.
func (w *offeredWorld) drawRules(t *rapid.T) {
	ctx := context.Background()
	granted := func(label string, actions []permissions.Action) permissions.Set {
		has := rapid.SliceOfN(rapid.Bool(), len(actions), len(actions)).Draw(t, label)
		var out []permissions.Action
		for i, a := range actions {
			if has[i] {
				out = append(out, a)
			}
		}
		return permissions.SetOf(out...)
	}
	// Most actions of a rule say nothing, so roles, projects and the rules further out decide too.
	state := rapid.SampledFrom([]string{access.StateFallback, access.StateFallback, access.StateFallback, access.StateAllow, access.StateAllow, access.StateDeny})
	ruled := func(label string, actions []permissions.Action) (allow, deny permissions.Set) {
		for i, st := range rapid.SliceOfN(state, len(actions), len(actions)).Draw(t, label) {
			if st == access.StateAllow {
				allow = allow.With(actions[i])
			}
			if st == access.StateDeny {
				deny = deny.With(actions[i])
			}
		}
		return allow, deny
	}
	for _, id := range []string{offeredRole, offeredSecondRole} {
		role := &roles.Role{ID: id, WorkspaceID: wsDefault, Name: id, Permissions: granted(id+" holds", offeredRoleActions), UpdatedAt: time.Now()}
		require.NoError(t, w.store.Roles.Update(ctx, role))
	}
	for _, p := range []struct {
		kind, id string
		actions  []permissions.Action
	}{
		{"project", pGeneral, []permissions.Action{permissions.ProjectsOpen, permissions.StacksRead, permissions.StacksWrite, permissions.DeploysWrite, permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete, permissions.DocsPublish, permissions.TicketsWrite}},
		{"stack", w.stack.ID, []permissions.Action{permissions.StacksRead, permissions.StacksWrite, permissions.StacksDelete, permissions.DeploysRead, permissions.DeploysWrite}},
		{"machine", machineM2, []permissions.Action{permissions.MachinesSee, permissions.MachinesDeploy, permissions.MachinesWrite}},
		{"folder", w.folder, []permissions.Action{permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete, permissions.DocsPublish, permissions.PermissionsWrite}},
		{"doc", w.doc, []permissions.Action{permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete, permissions.PermissionsWrite}},
		{"play", w.play.ID, []permissions.Action{permissions.PlaysRead, permissions.PlaysRun, permissions.PlaysWrite}},
		{"channel", w.channel.ID, []permissions.Action{permissions.ChannelsRead, permissions.ChannelsPost}},
	} {
		for _, who := range []string{offeredRole, offeredSecondRole, uShipper} {
			allow, deny := ruled(p.kind+" for "+who, p.actions)
			var err error
			if who == uShipper {
				err = w.store.Access.Set(ctx, p.kind, p.id, who, allow, deny)
			}
			if who != uShipper {
				err = w.store.Access.SetRole(ctx, p.kind, p.id, who, allow, deny)
			}
			// A rule that says nothing is a row deleted, and there may have been none.
			if !errors.Is(err, apperrs.ErrNotFound) {
				require.NoError(t, err)
			}
		}
	}
}

var offeredRoleActions = []permissions.Action{permissions.StacksRead, permissions.StacksWrite, permissions.StacksDelete, permissions.DeploysRead, permissions.DeploysWrite,
	permissions.DocsRead, permissions.DocsWrite, permissions.DocsDelete, permissions.DocsPublish, permissions.PermissionsWrite, permissions.TicketsRead, permissions.TicketsWrite,
	permissions.PlaysRead, permissions.PlaysRun, permissions.PlaysWrite, permissions.ChannelsPost, permissions.ProjectsCreate}

// explained is what explain answers the person for action on an item, and whether they can open it at all.
func (w *offeredWorld) explained(t *rapid.T, kind, id string, action permissions.Action) (shown, open bool) {
	if _, asked := w.answers[kind]; !asked {
		e, err := w.svc.accessSvc.Explain(w.request(uShipper), uShipper, kind, id, "")
		if !errors.Is(err, apperrs.ErrNotFound) {
			require.NoError(t, err)
		}
		w.answers[kind] = e
	}
	if w.answers[kind] == nil {
		return false, false
	}
	return allowedBy(t, w.answers[kind], action), true
}

func allowedBy(t *rapid.T, e *access.Explanation, action permissions.Action) bool {
	i := slices.IndexFunc(e.Effective, func(a access.Answer) bool { return a.Action == action })
	require.GreaterOrEqual(t, i, 0, "explain leaves out %s on a %s", action, e.ResourceType)
	return e.Effective[i].Allowed
}

func (w *offeredWorld) onFolder(t *rapid.T, action permissions.Action) (shown, open bool) {
	if w.folders == nil {
		folders, err := w.svc.docsSvc.ListFolderViews(w.request(uShipper), pGeneral)
		// Someone who can't open the project gets no tree.
		if !errors.Is(err, apperrs.ErrNotFound) {
			require.NoError(t, err)
		}
		w.folders = &folders
	}
	i := slices.IndexFunc(*w.folders, func(f docs.FolderView) bool { return f.ID == w.folder })
	return i >= 0 && (*w.folders)[i].Actions.Has(action), i >= 0
}

func (w *offeredWorld) listedPlay(t *rapid.T) (plays.Listed, bool) {
	if w.listed == nil {
		list, err := w.svc.playsSvc.List(w.request(uShipper), wsDefault)
		require.NoError(t, err)
		w.listed = &list
	}
	i := slices.IndexFunc(*w.listed, func(l plays.Listed) bool { return l.ID == w.play.ID })
	if i < 0 {
		return plays.Listed{}, false
	}
	return (*w.listed)[i], true
}

func (w *offeredWorld) onMachine(t *rapid.T, action permissions.Action) (shown, open bool) {
	ms, err := w.machines.ListMachineViews(w.request(uShipper))
	require.NoError(t, err)
	i := slices.IndexFunc(ms, func(m runner.MachineView) bool { return m.ID == machineM2 })
	return i >= 0 && ms[i].Actions.Has(action), i >= 0
}

// myAccess is what /me says the person holds in the project, or in the workspace for an action outside every project.
func (w *offeredWorld) myAccess(t *rapid.T, action permissions.Action) (shown, open bool) {
	me, err := w.svc.tenancySvc.MyAccess(w.request(uShipper), wsDefault, uShipper)
	require.NoError(t, err)
	if permissions.AreaOf(action) != permissions.AreaProject {
		return slices.Contains(me.Permissions, string(action)), true
	}
	i := slices.IndexFunc(me.Projects, func(p tenancy.MeProject) bool { return p.ProjectID == pGeneral })
	return i >= 0 && me.Projects[i].Actions.Has(action), i >= 0
}

// offeredControl is a button: what a client shows it from, with whether the screen it sits on opens at all, and the
// call its click makes.
type offeredControl struct {
	shown func(t *rapid.T, w *offeredWorld) (shown, open bool)
	click func(ctx context.Context, t *rapid.T, w *offeredWorld) error
}

func explainedOn(kind string, id func(*offeredWorld) string, action permissions.Action) func(*rapid.T, *offeredWorld) (bool, bool) {
	return func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.explained(t, kind, id(w), action) }
}

var (
	theStack   = func(w *offeredWorld) string { return w.stack.ID }
	theDoc     = func(w *offeredWorld) string { return w.doc }
	theChannel = func(w *offeredWorld) string { return w.channel.ID }
)

var offeredControls = map[string]offeredControl{
	"Deploy": {explainedOn("stack", theStack, permissions.DeploysWrite), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.deploySvc.Deploy(ctx, deploy.DeployRequest{StackID: w.stack.ID, Image: "api:1"})
		return err
	}},
	"Cancel a deploy": {explainedOn("stack", theStack, permissions.DeploysWrite), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		return w.svc.deploySvc.Cancel(ctx, w.pendingDeploy)
	}},
	"Edit a stack": {explainedOn("stack", theStack, permissions.StacksWrite), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.deploySvc.UpdateStack(ctx, *w.stack)
		return err
	}},
	"Edit a doc": {explainedOn("doc", theDoc, permissions.DocsWrite), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.docsSvc.Update(ctx, w.doc, "Restart", `{"type":"doc","content":[]}`)
		return err
	}},
	"Delete a doc": {explainedOn("doc", theDoc, permissions.DocsDelete), func(ctx context.Context, t *rapid.T, w *offeredWorld) error {
		err := w.svc.docsSvc.Delete(ctx, w.doc)
		if err == nil {
			_, back := w.svc.docsSvc.RestoreFromTrash(w.request(uOwner), w.doc)
			require.NoError(t, back)
		}
		return err
	}},
	"A doc's permissions": {explainedOn("doc", theDoc, permissions.PermissionsWrite), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.accessSvc.ListRules(ctx, uShipper, "doc", w.doc)
		return err
	}},
	"Rename a folder": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.onFolder(t, permissions.DocsWrite) }, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.docsSvc.RenameFolder(ctx, w.folder, "Runbooks")
		return err
	}},
	"New doc in a folder": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.onFolder(t, permissions.DocsWrite) }, func(ctx context.Context, t *rapid.T, w *offeredWorld) error {
		made, err := w.svc.docsSvc.CreateFolder(ctx, pGeneral, w.folder, "Drafts")
		if err != nil {
			return err
		}
		// Left behind, every later case would read one more folder.
		require.NoError(t, w.svc.docsSvc.DeleteFolder(w.request(uOwner), made.ID))
		return nil
	}},
	"Unpublish a folder": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.onFolder(t, permissions.DocsPublish) }, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.docsSvc.UnpublishFolder(ctx, w.folder)
		return err
	}},
	// Its button sits on the doc, so the doc opens too.
	"Run a play": {func(t *rapid.T, w *offeredWorld) (bool, bool) {
		play, listed := w.listedPlay(t)
		_, open := w.explained(t, "doc", w.doc, permissions.DocsRead)
		return play.CanRun, listed && open
	}, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.runner.Run(ctx, plays.RunInput{PlayID: w.play.ID, TargetType: plays.TargetDoc, TargetID: w.doc})
		return err
	}},
	"Edit a play": {func(t *rapid.T, w *offeredWorld) (bool, bool) {
		play, listed := w.listedPlay(t)
		return play.CanWrite, listed
	}, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.playsSvc.Update(ctx, wsDefault, w.play.ID, plays.UpdateInput{Label: w.play.Label, Instructions: w.play.Instructions, Enabled: true, ExcludedProjectIDs: []string{}})
		return err
	}},
	"Post in a channel": {explainedOn("channel", theChannel, permissions.ChannelsPost), func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.chatSvc.PostMessage(ctx, w.channel.ID, uShipper, "Deployed.")
		return err
	}},
	"Edit a machine": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.onMachine(t, permissions.MachinesWrite) }, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.machines.UpdateMachine(ctx, machineM2, runner.MachinePatch{Name: "m2"})
		return err
	}},
	"New ticket": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.myAccess(t, permissions.TicketsWrite) }, func(ctx context.Context, _ *rapid.T, w *offeredWorld) error {
		_, err := w.svc.ticketsSvc.Create(ctx, pGeneral, "Login times out", "", "", "")
		return err
	}},
	"New project": {func(t *rapid.T, w *offeredWorld) (bool, bool) { return w.myAccess(t, permissions.ProjectsCreate) }, func(ctx context.Context, t *rapid.T, w *offeredWorld) error {
		// Making one costs more than every other click together, so most cases stop at a key already taken.
		if rapid.IntRange(1, 8).Draw(t, "makes a project at 1") > 1 {
			_, err := w.svc.workspaceSvc.Create(ctx, wsDefault, "Taken", "GEN", "")
			return err
		}
		me, err := w.svc.tenancySvc.MyAccess(ctx, wsDefault, uShipper)
		require.NoError(t, err)
		p, err := w.svc.workspaceSvc.Create(ctx, wsDefault, "Mobile", "MOB", "")
		if err != nil {
			return err
		}
		after, err := w.svc.tenancySvc.MyAccess(w.request(uShipper), wsDefault, uShipper)
		require.NoError(t, err)
		// Gone before anything is compared, or a failing case could not be run again.
		require.NoError(t, w.svc.workspaceSvc.Delete(w.request(uOwner), p.ID))
		i := slices.IndexFunc(after.Projects, func(a tenancy.MeProject) bool { return a.ProjectID == p.ID })
		// Managing its access is the creator's own, given with the project and not by a role, so /me leaves it out.
		if i < 0 || !slices.Equal(after.Projects[i].Actions.Without(permissions.ProjectsAccess), permissions.SetOfStrings(me.NewProjectActions)) {
			t.Fatalf("a new project was said to give %v, and gives %v", me.NewProjectActions, after.Projects)
		}
		return nil
	}},
}

// What a client shows a control from and what its click is checked against are two answers, and they agree under any
// roles and rules: a click offered is accepted, and one that would be accepted is offered wherever its screen opens.
// What the permissions panel says of a role holds for someone with that role alone.
func TestOffered_AControlIsShownExactlyWhenItsClickIsAccepted(t *testing.T) {
	t.Parallel()
	w := newOfferedWorld(t)
	names := slices.Sorted(maps.Keys(offeredControls))
	rapid.Check(t, func(t *rapid.T) {
		w.drawRules(t)
		w.answers, w.folders, w.listed = map[string]*access.Explanation{}, nil, nil
		for _, name := range names {
			c := offeredControls[name]
			shown, open := c.shown(t, w)
			if !open {
				continue
			}
			err := c.click(w.request(uShipper), t, w)
			refused := errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrNotFound)
			if err != nil && !refused && !errors.Is(err, apperrs.ErrConflict) && !errors.Is(err, apperrs.ErrInvalid) {
				t.Fatalf("%s failed on something else: %v", name, err)
			}
			if shown == refused {
				t.Fatalf("%s: shown=%v, the click answers: %v", name, shown, err)
			}
		}
		for kind, id := range map[string]string{"project": pGeneral, "stack": w.stack.ID, "doc": w.doc, "folder": w.folder, "play": w.play.ID, "channel": w.channel.ID} {
			role, err := w.svc.accessSvc.ExplainRole(w.request(uOwner), uOwner, kind, id, offeredSecondRole)
			require.NoError(t, err)
			holder, err := w.svc.accessSvc.Explain(w.request(uOwner), uOwner, kind, id, uHosting)
			require.NoError(t, err)
			for _, a := range role.Effective {
				if a.Allowed != allowedBy(t, holder, a.Action) {
					t.Fatalf("on the %s the panel says role %s holds %s: %v, its holder's own answer differs", kind, offeredSecondRole, a.Action, a.Allowed)
				}
			}
		}
	})
}
