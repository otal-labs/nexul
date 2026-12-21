package plays

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

func rule(field Field, op Op, values ...string) Rule {
	return Rule{Field: field, Op: op, Values: values}
}

func when(rules ...Rule) Group {
	return Group{Match: MatchAll, Rules: rules}
}

func stagePtr(s Stage) *Stage { return &s }

func TestAutoPlayValidate_RefusesEveryInvalidShape(t *testing.T) {
	tooMany := make([]Rule, MaxAutoPlayRules+1)
	for i := range tooMany {
		tooMany[i] = rule(FieldBlocked, OpSet)
	}
	tooManyValues := make([]string, MaxAutoPlayRuleValues+1)
	tooManyMemories := make([]string, MaxAutoPlayMemories+1)
	for i := range tooManyMemories {
		tooManyMemories[i] = fmt.Sprintf("m-%d", i)
	}
	for i := range tooManyValues {
		tooManyValues[i] = string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	tests := []struct {
		name     string
		playType Type
		a        AutoPlay
		want     string
	}{
		{"an interview play", TypeInterview, AutoPlay{Moment: MomentTicketCreated}, "interview play takes no auto plays"},
		{"an unknown moment", TypeTicket, AutoPlay{Moment: "ticket.moved"}, "moment must be one of"},
		{"a doc moment on a ticket play", TypeTicket, AutoPlay{Moment: MomentDocChanged}, "belongs to doc plays"},
		{"a ticket moment on a doc play", TypeDoc, AutoPlay{Moment: MomentTicketUnblocked}, "belongs to ticket plays"},
		{"entering a stage with no stage", TypeTicket, AutoPlay{Moment: MomentTicketEnteredStage}, "needs moment_stage"},
		{"entering a stage that does not exist", TypeTicket, AutoPlay{Moment: MomentTicketEnteredStage, MomentStage: stagePtr("shipped")}, "needs moment_stage"},
		{"an unknown run_on", TypeTicket, AutoPlay{Moment: MomentTicketCreated, RunOn: "owner"}, "run_on must be"},
		{"a doc play run on its developer", TypeDoc, AutoPlay{Moment: MomentDocCreated, RunOn: RunOnDeveloper}, "runs on causer"},
		{"a stack play run on its causer", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed, RunOn: RunOnCauser}, "runs as a person"},
		{"a pull request moment run on its causer", TypeTicket, AutoPlay{Moment: MomentTicketCIFailed, RunOn: RunOnCauser}, "nobody in Nexul causes ticket.ci_failed"},
		{"a stack moment on a ticket play", TypeTicket, AutoPlay{Moment: MomentStackServiceCrashed}, "belongs to stack plays"},
		{"a switched-on run as a person nobody picked", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed, Enabled: true}, "pick the person it runs as"},
		{"a ticket field on a stack play", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed, Conditions: Conditions{Groups: []Group{when(rule(FieldLabel, OpIs, "bug"))}}}, `field "label" is not one a stack play reads`},
		{"a stack field on a ticket play", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldService, OpIs, "api"))}}}, `field "service" is not one a ticket play reads`},
		{"an op a stack field does not take", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed, Conditions: Conditions{Groups: []Group{when(rule(FieldService, OpSet))}}}, "takes the ops is, is_not"},
		{"computer ids on a run as the developer", TypeTicket, AutoPlay{Moment: MomentTicketCreated, ComputerRule: labels.ComputerRule{IDs: []string{"c-1"}}}, "set run_on to person"},
		{"a computer label that is not one", TypeTicket, AutoPlay{Moment: MomentTicketCreated, ComputerRule: labels.ComputerRule{LabelsIn: []string{"Bad Label"}}}, "computer_rule"},
		{"a negative limit", TypeTicket, AutoPlay{Moment: MomentTicketCreated, OnceWithinMinutes: -1}, "once_within_minutes"},
		{"a limit past 30 days", TypeTicket, AutoPlay{Moment: MomentTicketCreated, OnceWithinMinutes: MaxOnceWithinMinutes + 1}, "once_within_minutes"},
		{"a top match that is neither", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Match: "most"}}, "conditions match"},
		{"a group match that is neither", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{{Match: "most", Rules: []Rule{rule(FieldBlocked, OpSet)}}}}}, "match must be all or any"},
		{"an empty group", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{{}}}}, "has no rules"},
		{"a doc field on a ticket play", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldFolder, OpIs, "f-1"))}}}, `field "folder" is not one a ticket play reads`},
		{"a ticket field on a doc play", TypeDoc, AutoPlay{Moment: MomentDocCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldLabel, OpIs, "bug"))}}}, `field "label" is not one a doc play reads`},
		{"an op the field does not take", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldBlocked, OpIs, "yes"))}}}, "takes the ops set, unset"},
		{"set with values", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldDeveloper, OpSet, "u-1"))}}}, "set takes no values"},
		{"is with no values", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldType, OpIs, " "))}}}, "is needs at least one value"},
		{"too many memories", TypeTicket, AutoPlay{Moment: MomentTicketCreated, MemoryIDs: tooManyMemories}, "at most 50 memories"},
		{"too many values", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldLabel, OpIs, tooManyValues...))}}}, "at most 50 values"},
		{"a stage that does not exist", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldStage, OpIs, "shipped"))}}}, `stage "shipped" is not one of`},
		{"an unknown otherwise", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Priority: Priority{Otherwise: "urgent"}}, "priority otherwise"},
		{"an unknown rule level", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Priority: Priority{Rules: []PriorityRule{{Level: "urgent", When: when(rule(FieldBlocked, OpSet))}}}}, "level must be"},
		{"a priority rule with an empty group", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Priority: Priority{Rules: []PriorityRule{{Level: LevelHigh}}}}, "priority rule 1 has no rules"},
		{"more rules than the cap", TypeTicket, AutoPlay{Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(tooMany[:10]...)}}, Priority: Priority{Rules: []PriorityRule{{Level: LevelHigh, When: when(tooMany[10:]...)}}}}, "at most 20 rules"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.a
			a.normalize(tt.playType)
			err := a.Validate(tt.playType)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestAutoPlayValidate_AcceptsWhatTheComposerBuilds(t *testing.T) {
	tests := []struct {
		name     string
		playType Type
		a        AutoPlay
	}{
		{"a bare moment", TypeTicket, AutoPlay{Moment: MomentTicketUnblocked}},
		{"a stage moment", TypeTicket, AutoPlay{Moment: MomentTicketEnteredStage, MomentStage: stagePtr(StageDone), RunOn: RunOnCauser}},
		{"a doc moment", TypeDoc, AutoPlay{Moment: MomentDocChanged, Conditions: Conditions{Match: MatchAny, Groups: []Group{when(rule(FieldFolder, OpIsNot, "f-1"))}}}},
		{"a doc moment as a person", TypeDoc, AutoPlay{Moment: MomentDocCreated, Enabled: true, RunOn: RunOnPerson, RunAs: "u-alice"}},
		{"a doc moment on the older computer spelling", TypeDoc, AutoPlay{Moment: MomentDocCreated, Enabled: true, RunOn: RunOnComputer, RunAs: "u-alice"}},
		{"a stack moment as a person", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed, Enabled: true, RunAs: "u-alice"}},
		{"a stack moment off until a person is picked", TypeStack, AutoPlay{Moment: MomentStackServiceCrashed}},
		{"an error-rate crossing as a person", TypeStack, AutoPlay{
			Moment: MomentStackErrorRateCrossed, Enabled: true, RunAs: "u-alice",
			Conditions: Conditions{Groups: []Group{when(rule(FieldStack, OpIs, "st-1"), rule(FieldProject, OpIs, "p-1"))}},
		}},
		{"a stack moment recovered as a person", TypeStack, AutoPlay{
			Moment: MomentStackServiceRecovered, Enabled: true, RunAs: "u-alice",
			Conditions: Conditions{Groups: []Group{when(rule(FieldService, OpIs, "api"), rule(FieldStack, OpIsNot, "st-2"), rule(FieldProject, OpIs, "p-1"))}},
		}},
		{"two levels of conditions and a priority", TypeTicket, AutoPlay{
			Moment: MomentTicketTestFailed, RunOn: RunOnTester, OnceWithinMinutes: 60,
			Conditions: Conditions{Match: MatchAll, Groups: []Group{
				when(rule(FieldType, OpIs, "Bug"), rule(FieldStage, OpIsNot, "done")),
				{Match: MatchAny, Rules: []Rule{rule(FieldLinkedPR, OpSet), rule(FieldSourceDoc, OpUnset)}},
			}},
			Priority: Priority{Rules: []PriorityRule{{Level: LevelHigh, When: when(rule(FieldLabel, OpIs, "urgent"))}}, Otherwise: LevelLow},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.a
			a.normalize(tt.playType)
			require.NoError(t, a.Validate(tt.playType))
		})
	}
}

func TestAutoPlayNormalize_FillsWhatAnOmittedPartMeans(t *testing.T) {
	a := AutoPlay{
		Moment: MomentTicketCreated, MomentStage: stagePtr(StageDone),
		Conditions: Conditions{Groups: []Group{{Rules: []Rule{rule(FieldLabel, OpIs, " bug ", "bug", "")}}}},
	}
	a.normalize(TypeTicket)
	assert.Equal(t, MatchAll, a.Conditions.Match)
	assert.Equal(t, MatchAll, a.Conditions.Groups[0].Match)
	assert.Equal(t, []string{"bug"}, a.Conditions.Groups[0].Rules[0].Values, "trimmed and deduped")
	assert.Equal(t, Priority{Rules: []PriorityRule{}, Otherwise: LevelNormal}, a.Priority)
	assert.Equal(t, RunOnDeveloper, a.RunOn)
	assert.Nil(t, a.MomentStage, "a stage only belongs to ticket.entered_stage")

	doc := AutoPlay{Moment: MomentDocCreated}
	doc.normalize(TypeDoc)
	assert.Equal(t, RunOnCauser, doc.RunOn, "a doc has no developer, so its auto plays run on whoever caused the moment")
	assert.Equal(t, []Group{}, doc.Conditions.Groups)

	stack := AutoPlay{Moment: MomentStackServiceCrashed, ComputerIDs: []string{"c-1"}, ComputerID: "c-1"}
	stack.normalize(TypeStack)
	assert.Equal(t, RunOnPerson, stack.RunOn, "a stack has no developer, tester or causer, so its auto plays run as a person")
	assert.Equal(t, []any{[]string{}, ""}, []any{stack.ComputerIDs, stack.ComputerID}, "the retired computer fields are always empty")

	older := AutoPlay{Moment: MomentTicketCreated, RunOn: RunOnComputer, RunAs: "u-alice"}
	older.normalize(TypeTicket)
	assert.Equal(t, []any{RunOnPerson, "u-alice"}, []any{older.RunOn, older.RunAs}, "the older computer spelling reads as person and keeps who it runs as")

	moved := AutoPlay{Moment: MomentTicketCreated, RunOn: RunOnTester, RunAs: "u-alice"}
	moved.normalize(TypeTicket)
	assert.Empty(t, moved.RunAs, "an auto play that no longer runs as a person forgets who")
}

// autoPlayFixture seeds a ticket play, a doc play, and an interview play; "editor" holds every autoplays bit.
func autoPlayFixture(t *testing.T) (*Service, *fakeRepo, map[Type]*Play) {
	t.Helper()
	repo := newFakeRepo()
	perm := newFakePerm(map[string][]permissions.Action{
		"owner":  {permissions.PlaysWrite},
		"editor": {permissions.PlaysRead, permissions.AutoplaysRead, permissions.AutoplaysWrite, permissions.AutoplaysDelete},
		"player": {permissions.PlaysRead, permissions.PlaysWrite, permissions.PlaysDelete},
		"reader": {permissions.AutoplaysRead},
		"writer": {permissions.AutoplaysWrite},
	})
	s := newTestService(repo, perm)
	out := map[Type]*Play{}
	for _, in := range []CreateInput{
		{Label: "Fix with AI", Type: TypeTicket, ShowWhenStage: ticketStage()},
		{Label: "To tickets", Type: TypeDoc},
		{Label: "Interview", Type: TypeInterview},
	} {
		p, err := s.Create(ctxAs("owner"), workspaceID, in)
		require.NoError(t, err)
		out[p.Type] = p
	}
	repo.published = nil
	return s, repo, out
}

func TestAutoPlays_EachVerbNeedsItsOwnBit(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	existing, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.NoError(t, err)
	playID := ps[TypeTicket].ID
	verbs := map[string]func(user string) error{
		"list": func(u string) error { _, err := s.ListAutoPlays(ctxAs(u), workspaceID, playID); return err },
		"list by play": func(u string) error {
			_, err := s.AutoPlaysByPlay(ctxAs(u), workspaceID, []string{playID})
			return err
		},
		"create": func(u string) error {
			_, err := s.CreateAutoPlay(ctxAs(u), workspaceID, playID, AutoPlayInput{Moment: MomentTicketCreated})
			return err
		},
		"update": func(u string) error {
			_, err := s.UpdateAutoPlay(ctxAs(u), workspaceID, playID, existing.ID, true, AutoPlayInput{Moment: MomentTicketCreated})
			return err
		},
		"delete": func(u string) error { return s.DeleteAutoPlay(ctxAs(u), workspaceID, playID, existing.ID) },
	}
	denied := map[string][]string{
		"player": {"list", "list by play", "create", "update", "delete"},
		"reader": {"create", "update", "delete"},
		"writer": {"list", "list by play", "delete"},
	}
	for user, names := range denied {
		for _, name := range names {
			err := verbs[name](user)
			assert.ErrorIs(t, err, apperrs.ErrForbidden, "%s as %s", name, user)
		}
	}
}

func TestCreateAutoPlay_StartsOffAndPublishes(t *testing.T) {
	s, repo, ps := autoPlayFixture(t)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketUnblocked})
	require.NoError(t, err)
	assert.False(t, a.Enabled, "a new auto play waits for someone to turn it on")
	assert.Equal(t, ps[TypeTicket].ID, a.PlayID)
	assert.Equal(t, workspaceID, a.WorkspaceID)
	assert.Equal(t, "editor", a.CreatedBy)
	require.Len(t, repo.published, 1)
	assert.Equal(t, TopicAutoPlayCreated, repo.published[0].Topic)
	assert.Equal(t, AutoPlayEvent{AutoPlay: *a}, repo.published[0].Payload)
}

func TestCreateAutoPlay_Refusals(t *testing.T) {
	s, repo, ps := autoPlayFixture(t)
	_, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeInterview].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an interview play takes none")
	_, err = s.CreateAutoPlay(ctxAs("editor"), "workspace-2", ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a play of another workspace is not found")
	repo.autoPlayErr = errors.New("disk full")
	_, err = s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.ErrorContains(t, err, "disk full")
	assert.Empty(t, repo.published)
}

func TestUpdateAutoPlay_SwitchesOnAndReplacesTheTrees(t *testing.T) {
	s, repo, ps := autoPlayFixture(t)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{
		Moment: MomentTicketCreated, Conditions: Conditions{Groups: []Group{when(rule(FieldBlocked, OpUnset))}},
	})
	require.NoError(t, err)
	updated, err := s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, true, AutoPlayInput{
		Moment: MomentTicketEnteredStage, MomentStage: stagePtr(StageReview), RunOn: RunOnTester,
	})
	require.NoError(t, err)
	assert.True(t, updated.Enabled)
	assert.Equal(t, []Group{}, updated.Conditions.Groups, "conditions are replaced whole")
	assert.Equal(t, StageReview, *updated.MomentStage)
	assert.Equal(t, TopicAutoPlayUpdated, repo.published[len(repo.published)-1].Topic)

	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, true, AutoPlayInput{Moment: MomentDocChanged})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeDoc].ID, a.ID, true, AutoPlayInput{Moment: MomentDocChanged})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an auto play under another play is not found")
	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, " ", true, AutoPlayInput{Moment: MomentTicketCreated})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	repo.autoPlayErr = errors.New("disk full")
	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, AutoPlayInput{Moment: MomentTicketCreated})
	require.Error(t, err)
}

func TestDeleteAutoPlay_PublishesWhatWasDeleted(t *testing.T) {
	s, repo, ps := autoPlayFixture(t)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.NoError(t, err)
	require.ErrorIs(t, s.DeleteAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, "missing"), apperrs.ErrNotFound)
	require.NoError(t, s.DeleteAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID))
	last := repo.published[len(repo.published)-1]
	assert.Equal(t, TopicAutoPlayDeleted, last.Topic)
	assert.Equal(t, AutoPlayDeletedEvent{ID: a.ID, PlayID: ps[TypeTicket].ID, WorkspaceID: workspaceID}, last.Payload)
	list, err := s.ListAutoPlays(ctxAs("editor"), workspaceID, ps[TypeTicket].ID)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestAutoPlaysByPlay_OneReadAndAnEntryPerPlay(t *testing.T) {
	s, repo, ps := autoPlayFixture(t)
	_, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.NoError(t, err)
	byPlay, err := s.AutoPlaysByPlay(ctxAs("editor"), workspaceID, []string{ps[TypeTicket].ID, ps[TypeDoc].ID})
	require.NoError(t, err)
	assert.Len(t, byPlay[ps[TypeTicket].ID], 1)
	assert.Equal(t, []*AutoPlay{}, byPlay[ps[TypeDoc].ID])
	assert.Equal(t, 1, repo.autoPlayLists)

	repo.autoPlayErr = errors.New("disk full")
	_, err = s.AutoPlaysByPlay(ctxAs("editor"), workspaceID, []string{ps[TypeTicket].ID})
	require.Error(t, err)
	_, err = s.ListAutoPlays(ctxAs("editor"), workspaceID, ps[TypeTicket].ID)
	require.Error(t, err)
}

type fakeComputerAccess map[string]bool

func (f fakeComputerAccess) MayRunOn(_ context.Context, userID, computerID string) bool {
	return f[userID+"/"+computerID]
}

func TestAutoPlay_ComputerRuleIDsMustBeComputersThePersonMayRunOn(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	s.SetComputerAccess(fakeComputerAccess{"editor/mine": true})
	input := func(ids ...string) AutoPlayInput {
		return AutoPlayInput{Moment: MomentTicketCreated, RunOn: RunOnPerson, RunAsMe: true, ComputerRule: &labels.ComputerRule{IDs: ids}}
	}

	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, input("mine"))
	require.NoError(t, err)
	assert.Equal(t, []string{"mine"}, a.ComputerRule.IDs)

	_, err = s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, input("mine", "theirs"))
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "computer theirs is not one the person it runs as owns or may run agents on")

	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, input("theirs"))
	require.ErrorIs(t, err, apperrs.ErrInvalid, "an update is checked as a create is")

	seeded, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{Moment: MomentTicketCreated})
	require.NoError(t, err)
	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, seeded.ID, false, AutoPlayInput{
		Moment: MomentTicketCreated, RunOn: RunOnPerson, ComputerRule: &labels.ComputerRule{IDs: []string{"mine"}},
	})
	assert.ErrorContains(t, err, "pick the person it runs as before naming computers")
}

func TestAutoPlay_AComputerGoneSinceItWasNamedNeverBlocksAnUpdate(t *testing.T) {
	s, _, ps := autoPlayFixture(t)
	access := fakeComputerAccess{"editor/laptop": true, "editor/desk": true}
	s.SetComputerAccess(access)
	a, err := s.CreateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, AutoPlayInput{
		Moment: MomentTicketCreated, RunOn: RunOnPerson, RunAsMe: true, ComputerRule: &labels.ComputerRule{IDs: []string{"laptop"}},
	})
	require.NoError(t, err)
	delete(access, "editor/laptop")

	off, err := s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, AutoPlayInput{Moment: MomentTicketCreated, RunOn: RunOnPerson, RunAsMe: true})
	require.NoError(t, err, "switching it off names no computer")
	assert.Equal(t, []string{"laptop"}, off.ComputerRule.IDs, "the stored id is kept for the editor to show as removed")

	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, AutoPlayInput{
		Moment: MomentTicketCreated, RunOn: RunOnPerson, RunAsMe: true, ComputerRule: &labels.ComputerRule{IDs: []string{"laptop", "desk"}},
	})
	require.NoError(t, err, "adding a computer checks only the one added")
	delete(access, "editor/desk")
	_, err = s.UpdateAutoPlay(ctxAs("editor"), workspaceID, ps[TypeTicket].ID, a.ID, false, AutoPlayInput{
		Moment: MomentTicketCreated, RunOn: RunOnPerson, RunAsMe: true, ComputerRule: &labels.ComputerRule{IDs: []string{"laptop", "elsewhere"}},
	})
	assert.ErrorContains(t, err, "computer elsewhere is not one", "an id the update adds is still checked")
}
