package pairing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// teamGate opens to each person the projects listed for them; "no-tickets:<id>" opens one without its tickets.
type teamGate map[string][]string

func (g teamGate) RequireProject(ctx context.Context, projectID string, action permissions.Action) error {
	a, _ := identity.ActorFromCtx(ctx)
	if slices.Contains(g[a.ID], projectID) || action == permissions.Member && slices.Contains(g[a.ID], "no-tickets:"+projectID) {
		return nil
	}
	return apperrs.ErrNotFound
}

type teamFixture struct {
	*sessionsFixture
	gate teamGate
}

// newTeamFixture is u1's laptop, connected and shown to their team, with a clone of acme/app, which is proj-1's.
func newTeamFixture(t *testing.T) *teamFixture {
	t.Helper()
	f := &teamFixture{sessionsFixture: newSessionsFixture(t), gate: teamGate{"u1": {"proj-1", "proj-2"}, "u2": {"proj-1"}}}
	f.svc.projects = f.gate
	f.repo.repositoryProjects = map[string]string{"acme/app": "proj-1"}
	f.svc.PublishPresence("u1", "laptop", "connected")
	f.show(t, true)
	return f
}

func (f *teamFixture) show(t *testing.T, on bool) {
	t.Helper()
	own := identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u1", Session: true}))
	_, err := f.svc.ShowSessions(own, "u1", "laptop", on)
	require.NoError(t, err)
}

func (f *teamFixture) note(id string, row harness.SessionRow) {
	if row.RootID == "" {
		row.RootID = id
	}
	if row.Title == "" {
		row.Title = id
	}
	row.ByPerson = !row.ByAgent
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: id, Working: true, Row: row})
}

func (f *teamFixture) seenBy(t *testing.T, reader string) []string {
	t.Helper()
	team, err := f.svc.TeamSessions(identity.WithActor(t.Context(), identity.Actor{ID: reader}))
	require.NoError(t, err)
	out := []string{}
	for _, s := range team {
		out = append(out, s.Title)
	}
	return out
}

func (f *teamFixture) pick(t *testing.T, projectID, harnessProjectID string) {
	t.Helper()
	require.NoError(t, f.repo.SaveCheckout(t.Context(), "u1", projectID, Checkout{ComputerID: "laptop", HarnessProjectID: harnessProjectID}))
}

func TestTeamSessions_CarryNothingButWhoWhereWhatAndHowItStands(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.note("busy", harness.SessionRow{ProjectID: "t3-app-laptop", Branch: "secret-branch", Asking: true,
		Title: "Rotate\nghp_" + strings.Repeat("a", 36) + " " + strings.Repeat("x", 300)})

	team, err := f.svc.TeamSessions(identity.WithActor(t.Context(), identity.Actor{ID: "u2"}))

	require.NoError(t, err)
	require.Len(t, team, 1)
	title := team[0].Title
	team[0].Title = ""
	assert.Equal(t, []TeamSession{{Person: "name of u1", Computer: "laptop", Projects: []string{"name of proj-1"}, State: SessionWaiting}}, team)
	assert.NotContains(t, title, "ghp_aaaa", "a token pasted into a first message is masked")
	assert.LessOrEqual(t, len([]rune(title)), teamTitleRunes+1)
	assert.Empty(t, f.seenBy(t, "u1"), "one's own are in one's own list")
}

func TestTeamSessions_NeedEveryProjectTheFolderBelongsTo(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.gate["u3"] = []string{"proj-1", "proj-2"}
	f.gate["u4"] = []string{}
	f.note("app", harness.SessionRow{ProjectID: "t3-app-laptop"})
	f.note("no project", harness.SessionRow{ProjectID: "t3-other-laptop"})
	f.note("no folder", harness.SessionRow{})
	assert.Equal(t, []string{"app"}, f.seenBy(t, "u2"))
	assert.Empty(t, f.seenBy(t, "u4"))

	f.pick(t, "proj-2", "t3-app-laptop")
	assert.Empty(t, f.seenBy(t, "u2"), "a folder two projects share may be at work on the one u2 can't open")
	assert.Equal(t, []string{"app"}, f.seenBy(t, "u3"))

	f.gate["u1"] = []string{"proj-1"}
	assert.Empty(t, f.seenBy(t, "u3"), "picked for a project its owner was taken out of")
	f.gate["u1"] = nil
	assert.Empty(t, f.seenBy(t, "u3"))
}

func TestTeamSessions_OneNexulOpenedIsShownOnlyForATicketItsReaderReads(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.gate["no-tickets"] = []string{"no-tickets:proj-1"}
	f.gate["u3"] = []string{"proj-1", "proj-2"}
	ticket, moved, doc := ids.New(), ids.New(), ids.New()
	f.repo.targets = []SessionTarget{
		{SessionID: ticket, StarterID: "u1", ComputerID: "laptop", TicketProjectID: "proj-1"}, {SessionID: moved, TicketProjectID: "proj-2"}, {SessionID: doc},
	}
	app := func(title, rootID string) harness.SessionRow {
		return harness.SessionRow{ProjectID: "t3-app-laptop", Title: title, RootID: rootID}
	}
	f.note(ticket, app("ticket", ""))
	f.note(moved, app("ticket of proj-2", ""))
	f.note(doc, app("private doc", ""))
	f.note("a fork typed in T3", app("fork of the private doc", doc))
	f.note("fork of the ticket's", app("fork of the ticket", ticket))
	f.note("typed", app("typed in T3", ""))

	assert.Equal(t, []string{"fork of the ticket", "ticket", "typed in T3"}, f.seenBy(t, "u2"))
	assert.Equal(t, []string{"fork of the ticket", "ticket", "ticket of proj-2", "typed in T3"}, f.seenBy(t, "u3"))
	assert.Equal(t, []string{"typed in T3"}, f.seenBy(t, "no-tickets"))
}

// TestTeamSessions_OneNexulOpenedAndKeepsNoRecordOfIsNobodys: what Nexul has on record of a session can go or never have
// been there, and none of these ways may make a private title read as one its owner typed in T3 Code.
func TestTeamSessions_OneNexulOpenedAndKeepsNoRecordOfIsNobodys(t *testing.T) {
	t.Parallel()
	row := harness.SessionRow{ProjectID: "t3-app-laptop", Title: "Layoff plan"}
	doc := ids.New()
	for name, open := range map[string]func(f *teamFixture){
		"an agreed ask, which no conversation keeps": func(f *teamFixture) { f.note(ids.New(), row) },
		"one from before the upgrade":                func(f *teamFixture) { f.note("019a0000-0000-7000-8000-000000000001", row) },
		"a setup session": func(f *teamFixture) {
			f.note(ids.New(), harness.SessionRow{ProjectID: "t3-app-laptop", Title: "Nexul setup: Claude"})
		},
		"a thread an agent opened, on a computer that isn't lent": func(f *teamFixture) {
			opened := row
			opened.ByAgent = true
			f.note("mcp:thread", opened)
		},
		"a thread T3 Code doesn't say a person opened": func(f *teamFixture) {
			opened := row
			opened.RootID = "system"
			f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "system", Working: true, Row: opened})
		},
		"one whose conversation moved to another thread": func(f *teamFixture) {
			f.repo.targets = []SessionTarget{{SessionID: doc}}
			f.note(doc, row)
			f.repo.targets = []SessionTarget{{SessionID: ids.New()}}
		},
		"one whose conversation was deleted": func(f *teamFixture) {
			f.repo.targets = []SessionTarget{{SessionID: doc}}
			f.note(doc, row)
			f.repo.targets = nil
		},
		"one of a deleted ticket": func(f *teamFixture) {
			f.repo.targets = []SessionTarget{{SessionID: doc, StarterID: "u1", ComputerID: "laptop"}}
			f.note(doc, row)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTeamFixture(t)
			open(f)
			assert.Empty(t, f.seenBy(t, "u2"))
			assert.Empty(t, f.bus.team, "and no frame says there is one")
		})
	}
}

func TestTeamSessions_LeaveOutWhatIsNotTheOwners(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	theirs, elsewhere, mine := ids.New(), ids.New(), ids.New()
	f.repo.targets = []SessionTarget{
		{SessionID: theirs, StarterID: "u3", ComputerID: "laptop", TicketProjectID: "proj-1"}, {SessionID: elsewhere, StarterID: "u1", ComputerID: "desk", TicketProjectID: "proj-1"},
		{SessionID: mine, StarterID: "u1", ComputerID: "laptop", TicketProjectID: "proj-1"},
	}
	lent := func(title string) harness.SessionRow {
		return harness.SessionRow{ProjectID: "t3-app-laptop", Title: title, OwnToken: true}
	}
	f.note(theirs, lent("theirs"))
	f.note(elsewhere, lent("elsewhere"))
	f.note("not recorded yet", lent("not recorded yet"))
	f.note(mine, lent("mine"))
	f.note("subagent", harness.SessionRow{ProjectID: "t3-app-laptop", Subagent: true})
	f.note("own", harness.SessionRow{ProjectID: "t3-app-laptop"})

	assert.Equal(t, []string{"mine", "own"}, f.seenBy(t, "u2"))
}

func TestTeamSessions_AreNobodysWhileHiddenOrTheirOwnerIsDisabled(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.note("app", harness.SessionRow{ProjectID: "t3-app-laptop"})
	require.Equal(t, []string{"app"}, f.seenBy(t, "u2"))

	f.repo.disabled = map[string]bool{"u1": true}
	assert.Empty(t, f.seenBy(t, "u2"))
	f.repo.disabled = nil
	f.show(t, false)
	assert.Empty(t, f.seenBy(t, "u2"))
}

func TestTeamSessions_AreAPersonsToReadThemselves(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.note("app", harness.SessionRow{ProjectID: "t3-app-laptop"})
	for name, a := range map[string]identity.Actor{
		"view-as":     {ID: "u2", Viewer: &identity.ViewerRef{ID: "u3"}},
		"automation":  {ID: "u2", Automation: &identity.AutomationRef{ID: "au-1"}},
		"integration": {ID: "u2", Scopes: []string{"projects:read"}},
	} {
		team, err := f.svc.TeamSessions(identity.WithActor(t.Context(), a))
		require.NoError(t, err, name)
		assert.Empty(t, team, name)
	}
	_, err := f.svc.TeamSessions(t.Context())
	require.ErrorIs(t, err, apperrs.ErrUnauthorized, "a call with nobody behind it passes every project check, so it reads none")
}

func TestShowSessions_IsItsOwnersAlone(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	other := identitytest.OwnDevice(identity.WithActor(t.Context(), identity.Actor{ID: "u2", Session: true}))
	_, err := f.svc.ShowSessions(other, "u2", "laptop", false)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.True(t, f.repo.computers["laptop"].ShowSessions)
}

// TestTeamSessionsFrame_GoesOnlyWhenWhatATeammateReadsChanged: a frame says no more than the list, so whatever the list
// leaves out sends none, and each way a row can go sends one to those who read it.
func TestTeamSessionsFrame_GoesOnlyWhenWhatATeammateReadsChanged(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.repo.targets = []SessionTarget{{SessionID: "ticket", TicketProjectID: "proj-1"}}
	taken := func() []TeamSessionsChangedEvent {
		f.bus.mu.Lock()
		defer f.bus.mu.Unlock()
		out := f.bus.team
		f.bus.team = nil
		return out
	}
	proj1 := []TeamSessionsChangedEvent{{ProjectIDs: []string{"proj-1"}, MembersOnly: true}}
	app := harness.SessionRow{ProjectID: "t3-app-laptop"}
	f.note("no project", harness.SessionRow{ProjectID: "t3-other-laptop"})
	f.note(ids.New(), app)
	require.Empty(t, taken(), "nobody reads these")

	f.note("app", app)
	assert.Equal(t, proj1, taken(), "began")
	app.Branch = "another"
	f.note("app", app)
	assert.Empty(t, taken(), "a branch is not in what a teammate reads")
	f.note("ticket", app)
	assert.Equal(t, []TeamSessionsChangedEvent{{ProjectIDs: []string{"proj-1"}, TicketProjectID: "proj-1", MembersOnly: true}}, taken())
	f.svc.NoteSession("u1", "laptop", harness.SessionUpdate{SessionID: "ticket", Gone: true})
	require.Len(t, taken(), 1, "ended")

	require.NoError(t, f.svc.PickCheckout(identity.WithActor(t.Context(), identity.Actor{ID: "u1"}), "u1", "proj-1", Checkout{ComputerID: "laptop", HarnessProjectID: "t3-other-laptop"}))
	assert.Equal(t, proj1, taken(), "a folder picked for a project brings its session in")
	f.show(t, false)
	assert.Equal(t, proj1, taken(), "hidden")
	f.show(t, true)
	assert.Equal(t, proj1, taken(), "shown")
	f.svc.PublishPresence("u1", "laptop", "")
	assert.Equal(t, proj1, taken(), "the computer dropped")
	f.svc.PublishPresence("u1", "laptop", "connected")
	f.note("app", app)
	require.Equal(t, proj1, taken())
	f.repo.showingErr = errBoom
	f.svc.announceShown(t.Context(), "laptop")
	assert.Equal(t, proj1, taken(), "what can't be read is taken off, never left on")
}

func TestListLiveSessions_AFailedTeamReadKeepsTheCallersOwn(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	f.note("own", harness.SessionRow{ProjectID: "t3-app-laptop"})
	f.repo.showingErr = errBoom
	req := httptest.NewRequest(http.MethodGet, "/api/pairing/sessions", nil)
	rec := httptest.NewRecorder()
	NewHandler(f.svc).Routes().ServeHTTP(rec, req.WithContext(identity.WithUserID(identity.WithActor(req.Context(), identity.Actor{ID: "u1"}), "u1")))

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"title":"own"`)
	assert.Contains(t, rec.Body.String(), `"team_unread":true`)
}
