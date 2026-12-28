package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
)

// TestPlays_ATicketsRunsAreItsReadersAndTheirStarters: someone in the project who sees a play but reads no ticket there gets,
// of its runs and queue on a ticket, their own alone, on every surface that lists, counts or pushes them.
func TestPlays_ATicketsRunsAreItsReadersAndTheirStarters(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	now := time.Now()
	queueRuns(t, f, []string{f.ticket.ID})
	require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-plays", WorkspaceID: wsDefault, Name: "Plays",
		Permissions: permissions.SetOf(permissions.PlaysRead, permissions.AutoplaysRead, permissions.AutoplaysWrite), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.svc.tenancySvc.SetMemberRoles(as(uOwner), uOwner, wsDefault, uReader, "role-plays"))
	require.NoError(t, f.store.Access.Set(t.Context(), "project", pGeneral, uReader, grant("projects:open"), nil))
	seedRow(t, f.db, "play_queue", map[string]any{"id": "q-own", "workspace_id": wsDefault, "project_id": pGeneral, "target_type": "ticket", "target_id": f.ticket.ID,
		"play_id": guardPlay, "play_label": "Fix it", "auto_play_id": "ap-own", "person_id": uReader, "run_on": "developer", "moment": "ticket.unblocked", "via": "web",
		"priority": 0, "status": "queued", "queued_at": now.Unix() - 60, "not_before": now.Unix()})
	seedRow(t, f.db, "play_breakers", map[string]any{"id": "br-1", "workspace_id": wsDefault, "project_id": pGeneral, "play_id": guardPlay, "play_label": "Fix it",
		"target_type": "ticket", "target_id": f.ticket.ID, "tripped": 1, "reason": "5 automatic runs in 24 hours", "tripped_at": now.Unix()})
	var otherItem string
	require.NoError(t, f.db.QueryRow(`SELECT id FROM play_queue WHERE person_id = ?`, uWriter).Scan(&otherItem))
	for id, starter := range map[string]string{"tr-own": uReader, "tr-other": uWriter} {
		trail := &plays.Trail{ID: id, WorkspaceID: wsDefault, PlayID: guardPlay, PlayLabel: "Fix it", TargetType: plays.TargetTicket, TargetID: f.ticket.ID,
			ProjectID: pGeneral, StarterID: starter, Via: plays.ViaWeb, State: plays.TrailDone, StartedAt: now, EndedAt: &now, ComputerID: "pc-1", Activity: []plays.ActivityEntry{}}
		if id == "tr-other" {
			trail.State, trail.EndedAt = plays.TrailRunning, nil
		}
		require.NoError(t, f.store.PlayTrails.CreateTrail(t.Context(), trail))
	}
	runner := plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Queue: f.store.PlayQueue, Perm: f.svc.accessSvc, Facts: playsFacts{store: f.store},
		Targets:  playsTargetReader{tickets: f.svc.ticketsSvc, workspace: f.svc.workspaceSvc},
		Projects: playsProjectLookup{memoriesProjectLookup{projects: f.store.Projects}}})
	routes := plays.NewRunHandler(runner, nil).Routes()
	trailList := tool(t, plays.RunMCPTools(runner), "trail_list")
	live := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc}
	_, err := f.svc.ticketsSvc.Get(as(uReader), f.ticket.ID)
	require.Error(t, err, "the ticket is not theirs to read")

	onTicket := "target_type=ticket&target_id=" + f.ticket.ID
	for _, tt := range []struct {
		user          string
		trails, items []string
		breakers      int
	}{
		{uReader, []string{"tr-own"}, []string{"q-own"}, 0},
		{uOwner, []string{"tr-own", "tr-other"}, []string{"q-own", otherItem}, 1},
	} {
		t.Run(tt.user, func(t *testing.T) {
			ids := func(path, key string) []string {
				rec := serveAs(routes, tt.user, http.MethodGet, path, "")
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				raw := json.RawMessage(rec.Body.Bytes())
				if key != "" {
					var body map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(raw, &body))
					raw = body[key]
				}
				var rows []struct {
					ID string `json:"id"`
				}
				require.NoError(t, json.Unmarshal(raw, &rows))
				out := []string{}
				for _, r := range rows {
					out = append(out, r.ID)
				}
				return out
			}
			assert.ElementsMatch(t, tt.trails, ids("/api/plays/runs?"+onTicket, ""), "the ticket's runs")
			assert.ElementsMatch(t, tt.trails, ids("/api/plays/runs?play_id="+guardPlay, "items"), "the play's runs")
			assert.ElementsMatch(t, tt.items, ids("/api/plays/queue?"+onTicket, "items"), "the ticket's queue")
			assert.Len(t, ids("/api/plays/queue?"+onTicket, "breakers"), tt.breakers)
			assert.ElementsMatch(t, tt.items, ids("/api/plays/queued?play_id="+guardPlay, ""), "what waits for the play")
			assert.ElementsMatch(t, tt.items, ids("/api/plays/queued?workspace_id="+wsDefault, ""), "what waits in the workspace")

			queued, err := runner.PageQueue(as(tt.user), plays.TargetTicket, f.ticket.ID, paging.Window{})
			require.NoError(t, err)
			assert.Len(t, queued.Breakers, tt.breakers, "a page of the ticket's queue")

			for args, want := range map[string][]string{
				`{"target_type":"ticket","target_id":"` + f.ticket.ID + `"}`:              tt.trails,
				`{"target_type":"ticket","target_id":"` + f.ticket.ID + `","queue":true}`: tt.items,
				`{"play_id":"` + guardPlay + `"}`:                                         tt.trails,
			} {
				got, page := callPage(t, f.svc.accessSvc, trailList, tt.user, args)
				assert.ElementsMatch(t, want, got, args)
				assert.Equal(t, len(want), page.Total, args)
			}

			running, err := runner.RunningByWorkspace(as(tt.user))
			require.NoError(t, err)
			assert.Equal(t, len(tt.trails)-1, running[wsDefault], "tr-other alone is running")
			active, err := runner.ActiveTrails(as(tt.user), plays.TargetTicket, []string{f.ticket.ID})
			require.NoError(t, err)
			assert.Len(t, active, len(tt.trails)-1)
			stats, err := f.svc.playsSvc.RunStats(as(tt.user), wsDefault, guardPlay)
			require.NoError(t, err)
			assert.Equal(t, len(tt.trails), stats.Week.Runs)
			list, err := f.svc.playsSvc.List(as(tt.user), wsDefault)
			require.NoError(t, err)
			for _, p := range list {
				if p.ID == guardPlay {
					assert.Equal(t, len(tt.trails), p.Runs7d)
				}
			}

			for id, starter := range map[string]string{"tr-own": uReader, "tr-other": uWriter} {
				frame := plays.RunFrame{TrailID: id, PlayID: guardPlay, TargetType: plays.TargetTicket, TargetID: f.ticket.ID, StarterID: starter, WorkspaceID: wsDefault, ProjectID: pGeneral}
				assert.Equal(t, slices.Contains(tt.trails, id), live.allows(as(tt.user), plays.TopicPlayRun, frame), "the run frame of %s", id)
			}
			for id, person := range map[string]string{"q-own": uReader, otherItem: uWriter} {
				it := plays.QueueItem{ID: id, PlayID: guardPlay, TargetType: plays.TargetTicket, TargetID: f.ticket.ID, PersonID: person, WorkspaceID: wsDefault, ProjectID: pGeneral}
				assert.Equal(t, slices.Contains(tt.items, id), live.allows(as(tt.user), plays.TopicQueueUpdated, it), "the queue frame of %s", id)
			}
		})
	}

	_, err = runner.GetTrail(as(uReader), "tr-other")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = runner.CancelQueued(as(uReader), otherItem)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = runner.ResetBreaker(as(uReader), "br-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = runner.CancelQueued(as(uReader), "q-own")
	require.NoError(t, err)

	writer, err := f.store.Roles.Get(t.Context(), "role-writer")
	require.NoError(t, err)
	writer.Permissions = writer.Permissions.With(permissions.PlaysRead)
	require.NoError(t, f.store.Roles.Update(t.Context(), writer))
	globex, err := f.svc.tenancySvc.Create(as(uOwner), uOwner, "Globex")
	require.NoError(t, err)
	shop, err := f.svc.workspaceSvc.Create(as(uOwner), globex.ID, "Shop", "SHOP", "")
	require.NoError(t, err)
	_, err = runner.GetTrail(as(uWriter), "tr-own")
	require.NoError(t, err, "the writer reads the ticket")
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(as(uOwner), f.ticket.ID, shop.ID))
	_, err = runner.GetTrail(as(uWriter), "tr-own")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "not where it is now")
	_, total, err := runner.ListPlayRuns(as(uWriter), guardPlay, false, paging.Window{Limit: 50})
	require.NoError(t, err)
	assert.Equal(t, 1, total, "their own run stays theirs")
}
