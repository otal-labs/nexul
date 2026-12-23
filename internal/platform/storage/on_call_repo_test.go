package storage

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

var (
	onCallWeek = time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	rotationP1 = deploy.Rotation{ProjectID: "p-1", RoleID: "r-ops"}
)

// newOnCallStore is newBoardStore with role r-ops on call for p-1 since boardAt, and stack shop in p-1.
func newOnCallStore(t *testing.T) *Store {
	t.Helper()
	s := newBoardStore(t)
	require.NoError(t, s.OnCall.SetRotation(t.Context(), rotationP1, "alice", boardAt, noticeOf("e-on", deploy.TopicOnCallChanged)))
	addStack(t, s, "shop", "p-1", "")
	execSQL(t, s, `DELETE FROM outbox`)
	return s
}

func addStack(t *testing.T, s *Store, id, projectID, derivedFrom string) {
	t.Helper()
	execSQL(t, s, `INSERT INTO stacks (id, project_id, name, slug, machine, strategy, derived_from, created_at, updated_at) VALUES (?, ?, ?, ?, 'm-1', 'compose', ?, 1, 1)`, id, projectID, id, id, derivedFrom)
}

func offerOf(from, to string) deploy.Handover {
	return deploy.Handover{ProjectID: "p-1", Week: onCallWeek, FromID: from, ToID: to, OfferEnds: boardAt.Add(24 * time.Hour)}
}

// offerWeek has alice ask bob to take onCallWeek.
func offerWeek(t *testing.T, s *Store) deploy.Handover {
	t.Helper()
	h := offerOf("alice", "bob")
	asked, err := s.OnCall.Offer(t.Context(), rotationP1, h, noticeOf("e-offer", deploy.TopicOnCallHandover))
	require.NoError(t, err)
	require.True(t, asked)
	return h
}

func handedOver(t *testing.T, s *Store) []deploy.Handover {
	t.Helper()
	got, err := s.OnCall.Handovers(t.Context(), []string{"p-1"}, onCallWeek)
	require.NoError(t, err)
	return got
}

func openOutage(t *testing.T, s *Store, id, stackID, service string, at time.Time) {
	t.Helper()
	require.NoError(t, s.Outages.Open(t.Context(), &deploy.Outage{ID: id, StackID: stackID, Service: service, Container: service, StartedAt: at}))
}

func pageable(t *testing.T, s *Store, limit int) map[string]deploy.PageableOutage {
	t.Helper()
	got, err := s.OnCall.Pageable(t.Context(), limit, boardAt)
	require.NoError(t, err)
	out := map[string]deploy.PageableOutage{}
	for _, o := range got {
		out[o.ID] = o
	}
	return out
}

func pageFor(t *testing.T, s *Store, id string, at time.Time) {
	t.Helper()
	require.NoError(t, s.OnCall.MarkPaged(t.Context(), []deploy.PageableOutage{{Outage: deploy.Outage{ID: id}}}, "bob", at, boardAt, noticeOf("e-page-"+id+at.String(), deploy.TopicOnCallPaged)))
}

func TestOnCallRepo_SetRotation_OneRoleAProjectAndNoneWithAnEmptyOne(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	ctx := t.Context()
	seedProjectIn := `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-2', 'Beta', 'beta', 1, 1);
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-beta', 'Beta', 'BET', 0, 'ws-2', 1, 1)`
	execSQL(t, s, seedProjectIn)
	require.NoError(t, s.OnCall.SetRotation(ctx, deploy.Rotation{ProjectID: "p-2", RoleID: "r-dev"}, "bob", boardAt, noticeOf("e-1", deploy.TopicOnCallChanged)))
	require.NoError(t, s.OnCall.SetRotation(ctx, deploy.Rotation{ProjectID: "p-beta", RoleID: "r-beta"}, "bob", boardAt, noticeOf("e-2", deploy.TopicOnCallChanged)))
	offerWeek(t, s)

	require.NoError(t, s.OnCall.SetRotation(ctx, deploy.Rotation{ProjectID: "p-1", RoleID: "r-dev"}, "bob", boardAt.Add(time.Hour), noticeOf("e-3", deploy.TopicOnCallChanged)))
	assert.Empty(t, handedOver(t, s), "the weeks were the other role's")
	list, err := s.OnCall.Rotations(ctx, "ws-1")
	require.NoError(t, err)
	assert.Equal(t, []deploy.Rotation{{ProjectID: "p-2", RoleID: "r-dev", SetBy: "bob"}, {ProjectID: "p-1", RoleID: "r-dev", SetBy: "bob"}}, list, "by project name")
	openOutage(t, s, "o-1", "shop", "web", boardAt.Add(time.Minute))
	assert.Contains(t, pageable(t, s, 3), "o-1", "one open since before the role changed is still paged")

	off := deploy.Rotation{ProjectID: "p-1"}
	require.NoError(t, s.OnCall.SetRotation(ctx, off, "bob", boardAt, noticeOf("e-4", deploy.TopicOnCallChanged)))
	_, err = s.OnCall.Rotation(ctx, "p-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	got, err := s.OnCall.Rotation(ctx, "p-2")
	require.NoError(t, err)
	assert.Equal(t, "r-dev", got.RoleID)
	assert.Len(t, outboxTopicsOf(t, s), 5)
	require.ErrorIs(t, s.OnCall.SetRotation(ctx, deploy.Rotation{ProjectID: "gone", RoleID: "r-dev"}, "bob", boardAt, noticeOf("e-5", deploy.TopicOnCallChanged)), apperrs.ErrConflict)
}

func TestOnCallRepo_MarkEmpty_IsToldOnceUntilSomeoneIsOnItAgain(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	ctx := t.Context()
	told := func() bool {
		watched, err := s.OnCall.WatchedRotations(ctx, "ws-1")
		require.NoError(t, err)
		require.Len(t, watched, 1)
		assert.Equal(t, "ws-1", watched[0].WorkspaceID)
		return watched[0].EmptyTold
	}
	for i, c := range []struct {
		name string
		role string
		at   time.Time
		told bool
		news int
	}{
		{"another role is empty", "r-dev", boardAt, false, 0},
		{"somebody is on it, as before", "r-ops", time.Time{}, false, 0},
		{"nobody is", "r-ops", boardAt, true, 1},
		{"still nobody", "r-ops", boardAt.Add(time.Hour), true, 1},
		{"somebody is again", "r-ops", time.Time{}, false, 2},
	} {
		require.NoError(t, s.OnCall.MarkEmpty(ctx, deploy.Rotation{ProjectID: "p-1", RoleID: c.role}, c.at, noticeOf("e-"+string(rune('a'+i)), deploy.TopicOnCallEmpty)), c.name)
		assert.Equal(t, c.told, told(), c.name)
		assert.Len(t, outboxTopicsOf(t, s), c.news, c.name)
	}
	execSQL(t, s, `UPDATE workspaces SET archived_at = 1 WHERE id = 'ws-1'`)
	watched, err := s.OnCall.WatchedRotations(ctx, "")
	require.NoError(t, err)
	assert.Empty(t, watched, "an archived workspace is not watched")
}

func TestOnCallRepo_AWeekGoesToWhoTookItAndBack(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	ctx := t.Context()
	note := noticeOf("e-1", deploy.TopicOnCallHandover)
	h := offerWeek(t, s)
	offered := h
	offered.From, offered.To = "alice", "bob"
	assert.Equal(t, []deploy.Handover{offered}, handedOver(t, s))
	taken, err := s.OnCall.Take(ctx, h, boardAt, note)
	require.NoError(t, err)
	assert.True(t, taken)
	assert.Equal(t, []deploy.Handover{{ProjectID: "p-1", Week: onCallWeek, HolderID: "bob", Holder: "bob", ForID: "alice", For: "alice"}}, handedOver(t, s))

	back := offerOf("bob", "alice")
	back.HolderID = "bob"
	asked, err := s.OnCall.Offer(ctx, rotationP1, back, noticeOf("e-2", deploy.TopicOnCallHandover))
	require.NoError(t, err)
	assert.True(t, asked)
	taken, err = s.OnCall.Take(ctx, back, boardAt, noticeOf("e-3", deploy.TopicOnCallHandover))
	require.NoError(t, err)
	assert.True(t, taken)
	assert.Equal(t, []deploy.Handover{{ProjectID: "p-1", Week: onCallWeek, HolderID: "alice", Holder: "alice"}}, handedOver(t, s), "theirs again, for nobody")

	returned, err := s.OnCall.Return(ctx, deploy.Handover{ProjectID: "p-1", Week: onCallWeek, HolderID: "alice"}, noticeOf("e-4", deploy.TopicOnCallHandover))
	require.NoError(t, err)
	assert.True(t, returned)
	assert.Equal(t, []deploy.Handover{{ProjectID: "p-1", Week: onCallWeek}}, handedOver(t, s))
	assert.Len(t, outboxTopicsOf(t, s), 5)
}

func TestOnCallRepo_AWriteOnAWeekThatChangedSinceItWasReadDoesNothing(t *testing.T) {
	t.Parallel()
	note := noticeOf("e-late", deploy.TopicOnCallHandover)
	late := offerOf("alice", "bob")
	late.OfferEnds = boardAt
	for _, c := range []struct {
		name string
		call func(ctx context.Context, s *Store) (bool, error)
	}{
		{"asking about a week asked about already", func(ctx context.Context, s *Store) (bool, error) {
			return s.OnCall.Offer(ctx, rotationP1, offerOf("alice", "carol"), note)
		}},
		{"asking for another role's rotation", func(ctx context.Context, s *Store) (bool, error) {
			h := offerOf("alice", "bob")
			h.Week = onCallWeek.AddDate(0, 0, 7)
			return s.OnCall.Offer(ctx, deploy.Rotation{ProjectID: "p-1", RoleID: "r-dev"}, h, note)
		}},
		{"taking one offered to someone else", func(ctx context.Context, s *Store) (bool, error) {
			return s.OnCall.Take(ctx, offerOf("alice", "carol"), boardAt, note)
		}},
		{"taking one whose time to answer is over", func(ctx context.Context, s *Store) (bool, error) {
			return s.OnCall.Take(ctx, offerOf("alice", "bob"), boardAt.Add(24*time.Hour), note)
		}},
		{"ending an offer nobody made", func(ctx context.Context, s *Store) (bool, error) {
			return s.OnCall.EndOffer(ctx, offerOf("bob", "alice"), note)
		}},
		{"returning a week somebody else holds", func(ctx context.Context, s *Store) (bool, error) {
			return s.OnCall.Return(ctx, deploy.Handover{ProjectID: "p-1", Week: onCallWeek, HolderID: "bob"}, note)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newOnCallStore(t)
			offerWeek(t, s)
			was := rowsOf(t, s, []string{"on_call_handovers"})
			done, err := c.call(t.Context(), s)
			require.NoError(t, err)
			assert.False(t, done)
			assert.Equal(t, was, rowsOf(t, s, []string{"on_call_handovers"}))
		})
	}
}

func TestOnCallRepo_Handovers_NameNobodyWhoseAccountIsClosed(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	offerWeek(t, s)
	execSQL(t, s, `UPDATE users SET account_status = 'disabled' WHERE id = 'bob'`)
	got := handedOver(t, s)
	require.Len(t, got, 1)
	assert.Equal(t, []string{"alice", "bob", ""}, []string{got[0].From, got[0].ToID, got[0].To})
	after, err := s.OnCall.Handovers(t.Context(), []string{"p-1"}, onCallWeek.AddDate(0, 0, 7))
	require.NoError(t, err)
	assert.Empty(t, after, "that week is over by then")
	other, err := s.OnCall.Handovers(t.Context(), []string{"p-2"}, onCallWeek)
	require.NoError(t, err)
	assert.Empty(t, other)
}

func TestOnCallRepo_EndedOffers_ThenDroppedOnceTheySayNothing(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	ctx := t.Context()
	_, waits, err := s.OnCall.NextOfferEnd(ctx)
	require.NoError(t, err)
	assert.False(t, waits)
	h := offerWeek(t, s)
	next, waits, err := s.OnCall.NextOfferEnd(ctx)
	require.NoError(t, err)
	assert.True(t, waits)
	assert.Equal(t, h.OfferEnds, next)

	ended, err := s.OnCall.EndedOffers(ctx, h.OfferEnds.Add(-time.Second))
	require.NoError(t, err)
	assert.Empty(t, ended)
	ended, err = s.OnCall.EndedOffers(ctx, h.OfferEnds)
	require.NoError(t, err)
	assert.Equal(t, []deploy.Handover{h}, ended)
	require.NoError(t, s.OnCall.DropSpent(ctx, onCallWeek.AddDate(0, 0, 7)))
	assert.Len(t, handedOver(t, s), 1, "an offer still to answer stays")
	done, err := s.OnCall.EndOffer(ctx, h)
	require.NoError(t, err)
	assert.True(t, done)
	require.NoError(t, s.OnCall.DropSpent(ctx, onCallWeek))
	assert.Empty(t, handedOver(t, s))
}

func TestOnCallRepo_Pageable_OnlyWhatIsDownOnARotationWithPagesLeft(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	addStack(t, s, "shop-pr-7", "p-1", "shop")
	addStack(t, s, "ops", "p-2", "")
	at := boardAt.Add(10 * time.Minute)
	openOutage(t, s, "o-web", "shop", "web", at)
	openOutage(t, s, "o-before", "shop", "worker", boardAt.Add(-time.Minute))
	openOutage(t, s, "o-preview", "shop-pr-7", "web", at)
	openOutage(t, s, "o-unwatched", "ops", "web", at)
	openOutage(t, s, "o-back", "shop", "api", at)
	pageFor(t, s, "o-back", at.Add(time.Minute))
	require.NoError(t, s.Outages.Close(t.Context(), "o-back", at.Add(2*time.Minute)))

	got := pageable(t, s, 1)
	require.Len(t, got, 1)
	want := deploy.PageableOutage{
		Outage:    deploy.Outage{ID: "o-web", StackID: "shop", Service: "web", Container: "web", StartedAt: at},
		StackName: "shop", ProjectID: "p-1", WorkspaceID: "ws-1", RoleID: "r-ops", StackPagedAt: at.Add(time.Minute),
	}
	assert.Equal(t, want, got["o-web"])
	execSQL(t, s, `UPDATE service_outages SET acknowledged_at = ? WHERE id = 'o-back'`, at.Add(time.Minute).Unix())
	assert.True(t, pageable(t, s, 1)["o-web"].StackPagedAt.IsZero(), "somebody took that one up")
	pageFor(t, s, "o-web", at)
	assert.Empty(t, pageable(t, s, 1))
	again := pageable(t, s, 2)["o-web"]
	assert.Equal(t, deploy.Outage{ID: "o-web", StackID: "shop", Service: "web", Container: "web", StartedAt: at, PageCount: 1, PagedAt: at, PagedUserID: "bob"}, again.Outage)
	execSQL(t, s, `UPDATE workspaces SET archived_at = 1 WHERE id = 'ws-1'`)
	assert.Empty(t, pageable(t, s, 2))
}

func TestOnCallRepo_MarkPaged_SendsNoPageOnceItIsOverOrTakenUp(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"over":     `UPDATE service_outages SET ended_at = started_at + 5`,
		"taken up": `UPDATE service_outages SET acknowledged_at = started_at + 5`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newOnCallStore(t)
			openOutage(t, s, "o-web", "shop", "web", boardAt.Add(time.Minute))
			execSQL(t, s, change)
			pageFor(t, s, "o-web", boardAt.Add(2*time.Minute))
			assert.Empty(t, outboxTopicsOf(t, s))
			assert.Zero(t, count(t, s.db, `SELECT SUM(page_count) FROM service_outages`))
		})
	}
	s := newOnCallStore(t)
	openOutage(t, s, "o-web", "shop", "web", boardAt.Add(time.Minute))
	execSQL(t, s, `UPDATE service_outages SET acknowledged_at = ?`, boardAt.Add(time.Minute).Unix())
	assert.Equal(t, boardAt.Add(time.Minute), pageable(t, s, 3)["o-web"].AckedAt)
}

func TestOnCallRepo_StretchStart_ReachesBackOverShortBreaksOnly(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	down := func(id string, from, to time.Duration, paged bool) {
		openOutage(t, s, id, "shop", id, boardAt.Add(from))
		if paged {
			pageFor(t, s, id, boardAt.Add(from))
		}
		require.NoError(t, s.Outages.Close(t.Context(), id, boardAt.Add(to)))
	}
	down("long-ago", 0, 10*time.Minute, true)
	down("first", time.Hour, 70*time.Minute, true)
	down("quiet", 50*time.Minute, 90*time.Minute, false)
	down("second", 90*time.Minute, 100*time.Minute, true)
	for _, c := range []struct {
		name  string
		stack string
		from  time.Duration
		want  time.Duration
	}{
		{"each less than half an hour after the last", "shop", 2 * time.Hour, time.Hour},
		{"after a longer break", "shop", 5 * time.Hour, 5 * time.Hour},
		{"another stack", "ops", 2 * time.Hour, 2 * time.Hour},
	} {
		got, err := s.OnCall.StretchStart(t.Context(), c.stack, boardAt.Add(c.from))
		require.NoError(t, err)
		assert.Equal(t, boardAt.Add(c.want), got, c.name)
	}
}

func TestOnCallRepo_AStepThatFailsLeavesNothing(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	h := offerWeek(t, s)
	openOutage(t, s, "o-web", "shop", "web", boardAt.Add(time.Minute))
	execSQL(t, s, `INSERT INTO on_call_handovers (project_id, week) VALUES ('p-1', 1)`)
	note := noticeOf("e-1", deploy.TopicOnCallChanged)
	set := func(role string) func(ctx context.Context) error {
		return func(ctx context.Context) error {
			return s.OnCall.SetRotation(ctx, deploy.Rotation{ProjectID: "p-1", RoleID: role}, "bob", boardAt, note)
		}
	}
	take := func(ctx context.Context) error {
		done, err := s.OnCall.Take(ctx, h, boardAt, note)
		assert.False(t, done)
		return err
	}
	empty := func(ctx context.Context) error { return s.OnCall.MarkEmpty(ctx, rotationP1, boardAt, note) }
	page := func(ctx context.Context) error {
		return s.OnCall.MarkPaged(ctx, []deploy.PageableOutage{{Outage: deploy.Outage{ID: "o-web"}}}, "bob", boardAt, boardAt, note)
	}
	assertNothingLeft(t, s, []string{"on_call_rotations", "on_call_handovers", "service_outages"}, []brokenWrite{
		{"another role", "DELETE ON on_call_handovers", set("r-dev")},
		{"another role", "UPDATE ON on_call_rotations", set("r-dev")},
		{"another role", "INSERT ON outbox", set("r-dev")},
		{"off", "DELETE ON on_call_rotations", set("")},
		{"off", "INSERT ON outbox", set("")},
		{"take", "UPDATE ON on_call_handovers", take},
		{"take", "INSERT ON outbox", take},
		{"empty", "UPDATE ON on_call_rotations", empty},
		{"empty", "INSERT ON outbox", empty},
		{"page", "UPDATE ON service_outages", page},
		{"page", "INSERT ON outbox", page},
		{"drop spent", "DELETE ON on_call_handovers", func(ctx context.Context) error { return s.OnCall.DropSpent(ctx, onCallWeek) }},
	})
}

func TestOnCallRepo_Announce_OneCauseIsToldOnce(t *testing.T) {
	t.Parallel()
	s := newOnCallStore(t)
	evt := eventbus.OutboxEvent{ID: "same-cause", Topic: deploy.TopicOnCallAssigned, Payload: deploy.OnCallAssignedEvent{}}
	require.NoError(t, s.OnCall.Announce(t.Context(), evt))
	require.ErrorIs(t, s.OnCall.Announce(t.Context(), evt), apperrs.ErrConflict)
	assert.Equal(t, []string{deploy.TopicOnCallAssigned}, outboxTopicsOf(t, s))
}
