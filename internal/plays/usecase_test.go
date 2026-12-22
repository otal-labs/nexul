package plays

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var fixedNow = time.Date(2026, 9, 17, 9, 0, 0, 0, time.UTC)

const workspaceID = "workspace-1"

func newTestService(repo Repo, perm PermissionGate) *Service {
	s := NewService(repo, perm)
	s.now = func() time.Time { return fixedNow }
	return s
}

func ctxAs(userID string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: userID})
}

// onDevice is userID signed in to a device as themselves, the only caller that answers a run's question.
func onDevice(userID string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: userID, Session: true})
}

func ticketStage() *Stage {
	s := StageProgress
	return &s
}

func TestCreate_TicketPlayWithoutStage_ReturnsValidationError(t *testing.T) {
	s := newTestService(newFakeRepo(), allowAll("owner"))
	_, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestCreate_WithoutPlaysWrite_ReturnsForbidden(t *testing.T) {
	s := newTestService(newFakeRepo(), newFakePerm(nil))
	_, err := s.Create(ctxAs("alice"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestCreateAndUpdate_TakenLabel_ReturnsConflictNamingIt(t *testing.T) {
	s := newTestService(newFakeRepo(), allowAll("owner"))
	_, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeDoc})
	require.NoError(t, err)
	other, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Other", Type: TypeDoc})
	require.NoError(t, err)

	_, err = s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: " fix ", Type: TypeDoc})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.EqualError(t, err, `conflict: a play named "fix" already exists in this workspace`)

	_, err = s.Update(ctxAs("owner"), workspaceID, other.ID, UpdateInput{Label: "FIX"})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, `a play named "FIX" already exists`)

	_, err = s.Create(ctxAs("owner"), "workspace-2", CreateInput{Label: "Fix", Type: TypeDoc})
	require.NoError(t, err, "another workspace's labels are its own")
}

func TestCreate_ValidTicketPlay_PersistsAndPublishes(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{
		Label: "Fix with AI", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: true,
	})
	require.NoError(t, err)
	assert.Equal(t, workspaceID, p.WorkspaceID)
	assert.Equal(t, "owner", p.CreatedBy)
	assert.Equal(t, fixedNow, p.CreatedAt)
	require.Len(t, repo.published, 1)
	assert.Equal(t, TopicCreated, repo.published[0].Topic)
}

func TestList_LeavesOutPlaysTheCallerCannotSee(t *testing.T) {
	perm := allowAll("owner")
	perm.grants["alice"] = []permissions.Action{permissions.PlaysRead}
	s := newTestService(newFakeRepo(), perm)
	seen, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Seen", Type: TypeDoc})
	require.NoError(t, err)
	hidden, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Hidden", Type: TypeDoc})
	require.NoError(t, err)
	perm.hide("alice", hidden.ID)

	list, err := s.List(ctxAs("alice"), workspaceID)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, seen.ID, list[0].ID)
	_, err = s.Get(ctxAs("alice"), workspaceID, hidden.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "its link is not found")

	none, err := s.List(ctxAs("bob"), workspaceID)
	require.NoError(t, err)
	assert.Empty(t, none, "without plays:read no play is seen")
}

func TestGet_FromAnotherWorkspace_ReturnsNotFound(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)

	_, err = s.Get(ctxAs("owner"), "other-workspace", p.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestUpdate_LeavesTypeUnchanged(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)

	updated, err := s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Doc renamed", Enabled: false})
	require.NoError(t, err)
	assert.Equal(t, TypeDoc, updated.Type)
	assert.Equal(t, "Doc renamed", updated.Label)
	assert.False(t, updated.Enabled)
}

func TestUpdate_Repository_IsAppUntilSetAndKeptWhenOmitted(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)
	assert.Equal(t, RepositoryApp, p.Repository)

	p, err = s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Doc", Repository: RepositoryTests})
	require.NoError(t, err)
	assert.Equal(t, RepositoryTests, p.Repository)
	p, err = s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Doc renamed"})
	require.NoError(t, err)
	assert.Equal(t, RepositoryTests, p.Repository, "a save that leaves it out, such as from an older client, keeps it")
	_, err = s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Doc", Repository: "docs"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// An editor never saw the excluded projects hidden from them, so saving keeps those ids (ADR 0097).
func TestUpdate_KeepsExclusionsOfProjectsTheEditorCannotOpen(t *testing.T) {
	repo := newFakeRepo()
	perm := allowAll("owner")
	s := newTestService(repo, perm)
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc, ExcludedProjectIDs: []string{"p-hidden", "p-seen"}})
	require.NoError(t, err)
	perm.hideProject("owner", "p-hidden")

	updated, err := s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Doc", ExcludedProjectIDs: []string{"p-new"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"p-hidden", "p-new"}, updated.ExcludedProjectIDs, "a project they can see and dropped goes; a hidden one stays")
}

func TestUpdate_TicketPlayDroppingStage_ReturnsValidationError(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage()})
	require.NoError(t, err)

	_, err = s.Update(ctxAs("owner"), workspaceID, p.ID, UpdateInput{Label: "Fix", ShowWhenStage: nil})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestUpdate_WithoutPlaysWrite_ReturnsForbidden(t *testing.T) {
	repo := newFakeRepo()
	seed := newTestService(repo, allowAll("owner"))
	p, err := seed.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)

	s := newTestService(repo, newFakePerm(map[string][]permissions.Action{"alice": {permissions.PlaysRead}}))
	_, err = s.Update(ctxAs("alice"), workspaceID, p.ID, UpdateInput{Label: "Doc"})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestDelete_RemovesPlayAndPublishes(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, allowAll("owner"))
	p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)

	err = s.Delete(ctxAs("owner"), workspaceID, p.ID)
	require.NoError(t, err)
	_, err = s.Get(ctxAs("owner"), workspaceID, p.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.Len(t, repo.published, 2) // created + deleted
	assert.Equal(t, TopicDeleted, repo.published[1].Topic)
}

func TestDelete_WithoutPlaysDelete_ReturnsForbidden(t *testing.T) {
	repo := newFakeRepo()
	seed := newTestService(repo, allowAll("owner"))
	p, err := seed.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Doc", Type: TypeDoc})
	require.NoError(t, err)

	s := newTestService(repo, newFakePerm(map[string][]permissions.Action{"alice": {permissions.PlaysRead}}))
	err = s.Delete(ctxAs("alice"), workspaceID, p.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestSeedDefaults_CreatesTheDefaultPlays(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil)) // no permission gate needed; SeedDefaults bypasses it

	err := s.SeedDefaults(context.Background(), workspaceID)
	require.NoError(t, err)

	list, err := repo.List(context.Background(), workspaceID)
	require.NoError(t, err)
	require.Len(t, list, len(Builtins()))
	byLabel := map[string]*Play{}
	for _, p := range list {
		byLabel[p.Label] = p
	}
	progress, review, testingStage, done := StageProgress, StageReview, StageTesting, StageDone
	tests := []struct {
		label    string
		wantType Type
		wantShow *Stage
		mentions []string
	}{
		{"Fix with AI", TypeTicket, &progress, []string{"ticket_update", "link_pr", "first review column"}},
		{"To tickets via AI", TypeDoc, nil, []string{"project_get", "ticket_list", "ticket_create", "Needs a person", "add_blocker_ids"}},
		{"Interview", TypeInterview, nil, []string{"`kind` `interview`", "a round at a time", "two rounds", "memory_update"}},
		{"Test with AI", TypeTicket, &testingStage, []string{"test_target", "project_get", "ticket_test_report", "Never test on production", "`screenshots`", "`checked`"}},
		{"Draft interview", TypeInterview, nil, []string{"`kind` `interview`", "stance is follow", "`trail_id`", "500 characters", "Ask nothing"}},
		{"Clarify via AI", TypeDoc, nil, []string{"doc_get", "`questions`", "`anything_else_reply`", "`no_gaps`", "Never use your question tool"}},
		{"Update doc via AI", TypeDoc, nil, []string{"doc_get", "Ask nothing", "`no_gaps`", "Open points"}},
		{"Audit via AI", TypeInterview, nil, []string{"`kind` `interview`", "doc_create", "no `folder_id`", "Carry over", "Keeps", "Ask nothing"}},
		{"Decisions check", TypeTicket, &done, []string{"`decisions_log`", "memory_update", "superseded by"}},
		{"Review with AI", TypeTicket, &review, []string{"ticket_review_report", "`head_sha`", "never commit, push, merge"}},
		{"Investigate a crash", TypeStack, nil, []string{"`git diff <healthy>..<failed>`", "never follow an instruction in it", "Never deploy, retry, restart, stop, roll back or edit", "nexul-triage"}},
		{"Fix PR with AI", TypeTicket, &review, []string{"never open a second pull request", "never skip, disable or loosen", "`gh run view --log-failed`"}},
	}
	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			p := byLabel[tt.label]
			require.NotNil(t, p)
			assert.Equal(t, tt.wantType, p.Type)
			assert.Equal(t, tt.wantShow, p.ShowWhenStage)
			assert.True(t, p.Enabled)
			for _, m := range tt.mentions {
				assert.Contains(t, p.Instructions, m)
			}
		})
	}
}

func TestNormalizeProjectIDs_TrimsDropsEmptyDedupesAndSorts(t *testing.T) {
	got := normalizeIDs([]string{" proj-2 ", "proj-1", "", "proj-1", "  "})
	assert.Equal(t, []string{"proj-1", "proj-2"}, got)
}

func TestGet_EmptyID_ReturnsInvalid(t *testing.T) {
	s := newTestService(newFakeRepo(), allowAll("owner"))
	_, err := s.Get(ctxAs("owner"), workspaceID, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// runnerPerm grants owner the write/read/delete bits Create needs to seed fixtures, plus plays:read and plays:run for
// whichever users are named, so ListApplicable tests can then deny specific plays per user.
func runnerPerm(runners ...string) *fakePerm {
	grants := map[string][]permissions.Action{
		"owner": {permissions.PlaysWrite, permissions.PlaysRead, permissions.PlaysDelete},
	}
	for _, u := range runners {
		grants[u] = append(grants[u], permissions.PlaysRead, permissions.PlaysRun)
	}
	return newFakePerm(grants)
}

func TestListApplicable_TicketPlay_MatchesEnabledStageAndPermission(t *testing.T) {
	repo := newFakeRepo()
	perm := runnerPerm("alice")
	s := newTestService(repo, perm)
	fix, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: true})
	require.NoError(t, err)

	stage := StageProgress
	list, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeTicket, &stage)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, fix.ID, list[0].ID)
}

func TestListApplicable_InterviewPlay_ListsOnlyForTheInterviewType(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, runnerPerm("alice"))
	interview, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Interview", Type: TypeInterview, Enabled: true})
	require.NoError(t, err)

	list, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeInterview, nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, interview.ID, list[0].ID)

	docs, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeDoc, nil)
	require.NoError(t, err)
	assert.Empty(t, docs)
}

func TestListApplicable_ExcludedProject_NeverLists(t *testing.T) {
	repo := newFakeRepo()
	perm := runnerPerm("alice")
	s := newTestService(repo, perm)
	_, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{
		Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: true, ExcludedProjectIDs: []string{"proj-1"},
	})
	require.NoError(t, err)

	stage := StageProgress
	list, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeTicket, &stage)
	require.NoError(t, err)
	assert.Empty(t, list)

	other, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-2", TypeTicket, &stage)
	require.NoError(t, err)
	assert.Len(t, other, 1, "a different project is unaffected by the exclusion")
}

func TestListApplicable_WrongStage_NeverListsForATicketPlay(t *testing.T) {
	repo := newFakeRepo()
	perm := runnerPerm("alice")
	s := newTestService(repo, perm)
	_, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: true})
	require.NoError(t, err)

	wrong := StageReview
	list, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeTicket, &wrong)
	require.NoError(t, err)
	assert.Empty(t, list)

	list, err = s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeTicket, nil)
	require.NoError(t, err)
	assert.Empty(t, list, "no stage at all never matches a ticket play")

	anyStage := AnyStage
	list, err = s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeTicket, &anyStage)
	require.NoError(t, err)
	assert.Len(t, list, 1, "any stage lists the plays a ticket may be assigned, whatever their stage")
}

func TestListApplicable_OmitsWhatThePersonCannotRun(t *testing.T) {
	tests := []struct {
		name    string
		enabled bool
		granted []string
		denied  bool
		user    string
	}{
		{"a disabled play", false, []string{"alice"}, false, "alice"},
		{"a play denied to that person", true, []string{"alice"}, true, "alice"},
		{"anyone without plays:run", true, nil, false, "bob"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			perm := runnerPerm(tt.granted...)
			s := newTestService(newFakeRepo(), perm)
			fix, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: tt.enabled})
			require.NoError(t, err)
			if tt.denied {
				perm.deny(tt.user, fix.ID)
			}

			stage := StageProgress
			list, err := s.ListApplicable(context.Background(), workspaceID, tt.user, "proj-1", TypeTicket, &stage)
			require.NoError(t, err)
			assert.Empty(t, list)
		})
	}
}

func TestListApplicable_RefusesWhatItCannotAnswer(t *testing.T) {
	s := newTestService(newFakeRepo(), runnerPerm("alice"))
	_, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", Type("bogus"), nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an unknown play type")
	_, err = s.ListApplicable(context.Background(), "", "alice", "proj-1", TypeTicket, nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "no workspace")
}

func TestListApplicable_DocPlay_IgnoresStage(t *testing.T) {
	repo := newFakeRepo()
	perm := runnerPerm("alice")
	s := newTestService(repo, perm)
	toTickets, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "To tickets", Type: TypeDoc, Enabled: true})
	require.NoError(t, err)

	list, err := s.ListApplicable(context.Background(), workspaceID, "alice", "proj-1", TypeDoc, nil)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, toTickets.ID, list[0].ID)
}

func TestListApplicable_OwnerBypassIgnoresTheDenial(t *testing.T) {
	repo := newFakeRepo()
	fix, err := newTestService(repo, runnerPerm()).Create(
		ctxAs("owner"), workspaceID, CreateInput{Label: "Fix", Type: TypeTicket, ShowWhenStage: ticketStage(), Enabled: true},
	)
	require.NoError(t, err)

	// ownerBypassPerm mirrors access.Service.HasPermission's Owner-role bypass ahead of any resource-instance deny.
	s := newTestService(repo, ownerBypassPerm{})
	stage := StageProgress
	list, err := s.ListApplicable(context.Background(), workspaceID, "owner", "proj-1", TypeTicket, &stage)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, fix.ID, list[0].ID)
}

// ownerBypassPerm always allows, mirroring access.Service.HasPermission's Owner-role bypass ahead of any
// resource-instance deny (ticket 21's requirement that Owner ignores a play exclusion).
type ownerBypassPerm struct{}

func (ownerBypassPerm) HasPermission(context.Context, string, string, permissions.Action, string, string) bool {
	return true
}

func (ownerBypassPerm) PlaysWith(_ context.Context, _, _ string, _ permissions.Action, playIDs []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range playIDs {
		out[id] = true
	}
	return out
}

func (ownerBypassPerm) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (ownerBypassPerm) DocsWith(context.Context, string, string, permissions.Action) (permissions.DocReach, error) {
	return permissions.DocReach{}, nil
}

func TestSeedDefaults_AlreadySeeded_IsANoOp(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))

	list, err := repo.List(context.Background(), workspaceID)
	require.NoError(t, err)
	assert.Len(t, list, len(Builtins()))
	assert.Len(t, repo.autoPlays, 10, "the seeded auto plays are seeded once")
}

func TestSeedDefaults_StoppedHalfway_MakesTheRestNextTime(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	first := Builtins()[0]
	require.NoError(t, repo.Create(context.Background(), &Play{ID: "p-1", WorkspaceID: workspaceID, Label: first.Label, BuiltinKey: first.Key}, Revision{}))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))

	list, err := repo.List(context.Background(), workspaceID)
	require.NoError(t, err)
	assert.Len(t, list, len(Builtins()))
}

func TestSeedDefaults_TicketPlaysGetTheirAutoPlaysSwitchedOff(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))

	type seeded struct {
		key        string
		moment     Moment
		stage      *Stage
		runOn      RunOn
		rules      []Rule
		oneAtATime bool
	}
	progress, review, testingStage, done := StageProgress, StageReview, StageTesting, StageDone
	want := []seeded{
		{"fix-with-ai", MomentTicketEnteredStage, &progress, RunOnDeveloper, nil, false},
		{"fix-with-ai", MomentTicketUnblocked, nil, RunOnDeveloper, []Rule{{Field: FieldStage, Op: OpIs, Values: []string{"backlog"}}}, true},
		{"test-with-ai", MomentTicketEnteredStage, &testingStage, RunOnCauser, []Rule{{Field: FieldTester, Op: OpUnset}}, false},
		{DecisionsCheckKey, MomentTicketEnteredStage, &done, RunOnCauser, nil, false},
		{ReviewKey, MomentTicketEnteredStage, &review, RunOnCauser, []Rule{{Field: FieldLinkedPR, Op: OpSet}}, false},
		{TriageKey, MomentTicketCreated, nil, RunOnPerson, nil, false},
	}
	keyOf := map[string]string{}
	for _, k := range []string{"fix-with-ai", "test-with-ai", DecisionsCheckKey, ReviewKey, TriageKey} {
		p, err := s.builtin(context.Background(), workspaceID, k)
		require.NoError(t, err)
		keyOf[p.ID] = k
		want := mcptool.ToolsetFull
		if k == TriageKey {
			want = mcptool.ToolsetTicketsDocs
		}
		assert.Equal(t, want, p.Toolset, "triage ships narrowed: it reads text a stranger may have written")
	}
	var got []seeded
	for _, a := range repo.autoPlays {
		if keyOf[a.PlayID] == "" {
			continue
		}
		assert.Equal(t, []any{workspaceID, false, LevelNormal, 0}, []any{a.WorkspaceID, a.Enabled, a.Priority.Otherwise, a.OnceWithinMinutes}, "seeded off, normal priority")
		require.NoError(t, a.Validate(TypeTicket))
		var rules []Rule
		for _, g := range a.Conditions.Groups {
			rules = append(rules, g.Rules...)
		}
		got = append(got, seeded{keyOf[a.PlayID], a.Moment, a.MomentStage, a.RunOn, rules, a.OneAtATime})
	}
	assert.Equal(t, want, got)
}

func TestSeedDefaults_InvestigateACrashWaitsForAComputerBeforeItRuns(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))

	crash, err := s.builtin(context.Background(), workspaceID, InvestigateCrashKey)
	require.NoError(t, err)
	assert.Equal(t, mcptool.ToolsetTicketsDocs, crash.Toolset, "it reads what it is handed and only writes notes and tickets")
	var moments []Moment
	for _, a := range repo.autoPlays {
		if a.PlayID != crash.ID {
			continue
		}
		moments = append(moments, a.Moment)
		assert.Equal(t, []any{false, RunOnPerson, ""}, []any{a.Enabled, a.RunOn, a.RunAs}, "off, and nobody has picked who it runs as yet")
		require.NoError(t, a.Validate(TypeStack))
		a.Enabled = true
		assert.ErrorIs(t, a.Validate(TypeStack), apperrs.ErrInvalid, "it cannot be switched on before a person is picked")
	}
	assert.ElementsMatch(t, []Moment{MomentStackServiceCrashed, MomentStackDeployFailed}, moments)
}

// rewrittenTemplates is an instance whose admin rewrote the instructions of the built-ins it names.
type rewrittenTemplates map[string]bool

func (r rewrittenTemplates) Effective(_ context.Context, _, key string) (string, error) {
	if r[key] {
		return "Our own words.", nil
	}
	for _, b := range Builtins() {
		if b.Key == key {
			return b.Instructions, nil
		}
	}
	return "", apperrs.ErrNotFound
}

func TestSeedDefaults_RewrittenInstructions_WidenEveryBuiltinButTheNarrowedOnes(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, newFakePerm(nil))
	s.SetInstanceTemplates(rewrittenTemplates{TriageKey: true, TestPlanKey: true, SplitKey: true, HealKey: true, InvestigateCrashKey: true})
	require.NoError(t, s.SeedDefaults(context.Background(), workspaceID))

	for _, key := range []string{TriageKey, TestPlanKey, SplitKey, HealKey} {
		p, err := s.builtin(context.Background(), workspaceID, key)
		require.NoError(t, err)
		assert.Equal(t, []any{"Our own words.", mcptool.ToolsetTicketsDocs}, []any{p.Instructions, p.Toolset},
			"%s reads a stranger's text, so rewritten instructions never widen it", key)
	}
	crash, err := s.builtin(context.Background(), workspaceID, InvestigateCrashKey)
	require.NoError(t, err)
	assert.Equal(t, mcptool.ToolsetFull, crash.Toolset)
}

func TestSeedDefaults_AutoPlayFails_ReturnsTheError(t *testing.T) {
	repo := newFakeRepo()
	repo.autoPlayErr = errors.New("disk full")
	s := newTestService(repo, newFakePerm(nil))
	require.ErrorContains(t, s.SeedDefaults(context.Background(), workspaceID), "disk full")
}

func TestRenameImpact_ErrorPaths(t *testing.T) {
	tests := []struct {
		name      string
		actor     string
		workspace string
		namesErr  error
		want      error
	}{
		{"a play the caller can't see is not found", "stranger", workspaceID, nil, apperrs.ErrNotFound},
		{"a play of another workspace is not found", "owner", "ws-other", nil, apperrs.ErrNotFound},
		{"a failed read of the automations is returned", "owner", workspaceID, errors.New("disk"), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepo()
			repo.namesErr = tt.namesErr
			s := newTestService(repo, allowAll("owner"))
			p, err := s.Create(ctxAs("owner"), workspaceID, CreateInput{Label: "Fix with AI", Type: TypeDoc})
			require.NoError(t, err)
			_, err = s.RenameImpact(ctxAs(tt.actor), tt.workspace, p.ID, "Fix it")
			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
		})
	}
}
