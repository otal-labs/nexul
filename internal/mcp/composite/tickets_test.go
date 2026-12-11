package composite

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/codereview"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

func TestTicketList_Errors(t *testing.T) {
	for name, args := range map[string]string{
		"an unknown filter is invalid":  `{"status":"st-todo"}`,
		"a limit of the wrong type":     `{"limit":"ten"}`,
		"arguments must be JSON object": `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call(t, t.Context(), newFixture(t).ticketTools(), "ticket_list", args)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
	t.Run("a missing project is not found, not an empty list", func(t *testing.T) {
		_, err := call(t, t.Context(), newFixture(t).ticketTools(), "ticket_list", `{"project_id":"nope"}`)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		assert.Contains(t, err.Error(), "project_list")
	})
}

func TestTicketList(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-2", Title: "Web login", Status: "st-web", DocID: "doc-1"})
	f.w.links = append(f.w.links, tickets.TicketLink{TicketID: "t-1", Kind: tickets.LinkBlockedBy, TargetID: "t-3"},
		tickets.TicketLink{TicketID: "t-1", Kind: tickets.LinkBlockedBy, TargetID: "t-2"})
	list := func(args string) mcptool.Page[ticketResult] {
		t.Helper()
		got, err := call(t, t.Context(), f.ticketTools(), "ticket_list", args)
		require.NoError(t, err)
		return got.(mcptool.Page[ticketResult])
	}
	keys := func(p mcptool.Page[ticketResult]) []string {
		var out []string
		for _, r := range p.Items {
			out = append(out, r.Key)
		}
		return out
	}

	assert.Equal(t, []string{"REF-1", "REF-2", "WEB-1"}, keys(list(`{}`)))

	blocked := list(`{"blocked_only":true}`)
	require.Len(t, blocked.Items, 1)
	first := blocked.Items[0]
	assert.Equal(t, []string{"WEB-1"}, first.WaitingOn, "a done blocker no longer holds the ticket")
	assert.Empty(t, first.Body, "a list leaves bodies to ticket_get")
	assert.Equal(t, "Todo", first.Status)
	assert.Equal(t, "task", first.Type)
	assert.Equal(t, "Sprint 1", first.Category)
	assert.Equal(t, []string{"urgent"}, first.Labels)

	page := list(`{"limit":2}`)
	assert.Equal(t, 3, page.Total)
	assert.True(t, page.HasMore)
	assert.Equal(t, []string{"WEB-1"}, keys(list(`{"limit":2,"offset":2}`)))
}

func TestTicketGet_Errors(t *testing.T) {
	tests := []struct {
		name    string
		args    string
		wantErr error
		hint    string
	}{
		{"missing id is invalid", `{}`, apperrs.ErrInvalid, ""},
		{"a missing ticket is not found", `{"id":"nope"}`, apperrs.ErrNotFound, "ticket_list"},
		{"a missing key is not found", `{"id":"REF-99"}`, apperrs.ErrNotFound, "ticket_list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := call(t, t.Context(), newFixture(t).ticketTools(), "ticket_get", tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			assert.Contains(t, err.Error(), tt.hint)
		})
	}
}

func TestTicketGet_BodyIsMarkdownWithPeopleAsAtLogin(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-9", ProjectID: "p-1", Title: "Pair on it", Status: "st-todo",
		Body: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ask "},{"type":"mention","attrs":{"type":"person","id":"u-nor","label":"norwooddev"}}]}]}`})

	got, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-9"}`)
	require.NoError(t, err)
	assert.Equal(t, "ask [@norwooddev](/people/u-nor)", got.(ticketDetail).Body)
}

func TestTicketGet(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Timeout crash", Status: "st-todo"})
	f.w.links = append(f.w.links,
		tickets.TicketLink{TicketID: "t-3", Kind: tickets.LinkFoundIn, TargetID: "t-1"},
		tickets.TicketLink{TicketID: "t-1", Kind: tickets.LinkBlockedBy, TargetID: "t-2"})
	f.w.prs["t-1"] = []tickets.PRLink{{PRRef: tickets.PRRef{Owner: "otal-labs", Repo: "nexul", Number: 42, Title: "Fix", SHA: "abc123"}, State: tickets.PRStateOpen}}
	f.w.branches["t-1"] = []tickets.BranchLink{{Owner: "otal-labs", Repo: "nexul", Branch: "fix/login"}}
	failed := codereview.CheckRun{ID: 9, Name: "build", HeadSHA: "abc123", Status: "completed", Conclusion: "failure"}
	f.w.reviews["t-1"] = []*codereview.CodeReview{{ID: "r-1", Repo: "otal-labs/nexul", PRNumber: 42, Status: codereview.StatusApproved, Reviewer: "lena", CheckRuns: []codereview.CheckRun{failed}}}
	f.w.target = tickets.TestTarget{URL: "https://fix-login.example.com", Kind: "preview", Branch: "fix/login"}

	got, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"ref-1"}`)
	require.NoError(t, err)
	d := got.(ticketDetail)
	assert.Equal(t, "t-1", d.ID)
	assert.Equal(t, "REF-1", d.Key)
	assert.Equal(t, "On slow networks.", d.Body)
	assert.Equal(t, []pullRequestResult{{Owner: "otal-labs", Repo: "nexul", Number: 42, Title: "Fix", State: tickets.PRStateOpen}}, d.PullRequests)
	assert.Equal(t, []tickets.BranchLink{{Owner: "otal-labs", Repo: "nexul", Branch: "fix/login"}}, d.Branches)
	assert.Equal(t, []linkedResult{{ID: "t-3", Key: "REF-3", Title: "Timeout crash", StatusID: "st-todo"}}, d.BugsFound)
	assert.Equal(t, []linkedResult{{ID: "t-2", Key: "REF-2", Title: "Sign-in page", StatusID: "st-done", Done: true}}, d.BlockedBy)
	assert.False(t, d.Blocked, "its only blocker is done")
	assert.Equal(t, []reviewResult{{
		ID: "r-1", Repo: "otal-labs/nexul", PRNumber: 42, Status: codereview.StatusApproved, Reviewer: "lena",
		Checks: codereview.ChecksFailing, CheckRuns: []codereview.CheckRun{failed},
	}}, d.Reviews, "the checks are read from the runs")
	assert.Equal(t, f.w.target, d.TestTarget)

	got, err = call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-3"}`)
	require.NoError(t, err)
	require.NotNil(t, got.(ticketDetail).FoundIn)
	assert.Equal(t, "REF-1", got.(ticketDetail).FoundIn.Key)
	assert.Empty(t, got.(ticketDetail).PullRequests)
}

func TestTicketCreate_Errors(t *testing.T) {
	tests := []struct {
		name    string
		args    string
		wantErr error
		hint    string
	}{
		{"missing title is invalid", `{"project_id":"p-1"}`, apperrs.ErrInvalid, ""},
		{"a reporter field is not an argument", `{"project_id":"p-1","title":"Crash","reporter":"lena"}`, apperrs.ErrInvalid, ""},
		{"an origin that is not a ticket is invalid", `{"project_id":"p-1","title":"Crash","type_id":"tt-bug","origin_id":"REF-99"}`, apperrs.ErrInvalid, "ticket_list"},
		{"a blank title is invalid", `{"project_id":"p-1","title":"  "}`, apperrs.ErrInvalid, "project_get lists"},
		{"a bug without an origin is invalid", `{"project_id":"p-1","title":"Crash","type_id":"tt-bug"}`, apperrs.ErrInvalid, "project_get lists"},
		{"an unknown ticket type is invalid", `{"project_id":"p-1","title":"Crash","type_id":"tt-nope"}`, apperrs.ErrInvalid, "project_get lists"},
		{"an origin and unknown together are invalid", `{"project_id":"p-1","title":"Crash","origin_id":"REF-1","origin_unknown":true}`, apperrs.ErrInvalid, "project_get lists"},
		{"a title and tickets together are invalid", `{"project_id":"p-1","title":"One","tickets":[{"title":"Two"}]}`, apperrs.ErrInvalid, "not both"},
		{"a blank title in a batch creates nothing", `{"project_id":"p-1","tickets":[{"title":"Fine"},{"title":" "}]}`, apperrs.ErrInvalid, "tickets[1]"},
		{"a batch item without a title is invalid", `{"project_id":"p-1","tickets":[{"body":"No title"}]}`, apperrs.ErrInvalid, ""},
		{"a batch of a bug without an origin is invalid", `{"project_id":"p-1","type_id":"tt-bug","tickets":[{"title":"Crash"}]}`, apperrs.ErrInvalid, "nothing was created"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			assert.Contains(t, err.Error(), tt.hint)
			assert.Len(t, f.w.tickets, 2)
		})
	}
}

func TestTicketCreate_ABatchSharesEveryOtherField(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create",
		`{"project_id":"p-1","type_id":"tt-task","category_id":"c-1","developer":"lena","tickets":[{"title":"Parse"},{"title":"Store","body":"In SQLite."}]}`)
	require.NoError(t, err)
	created := got.(ticketsCreateResult).Tickets
	require.Len(t, created, 2)
	assert.Equal(t, []string{"REF-3", "REF-4"}, []string{created[0].Key, created[1].Key}, "in the order sent")
	for _, c := range created {
		tk := f.w.tickets[c.ID]
		assert.Equal(t, "tt-task", tk.TypeID)
		assert.Equal(t, "c-1", tk.CategoryID)
		assert.Equal(t, "lena", tk.Developer)
	}
	assert.Equal(t, "## What needs doing\n", f.w.tickets[created[0].ID].Body, "a ticket sent without a body starts from the type's template")
	assert.Equal(t, "In SQLite.", f.w.tickets[created[1].ID].Body)
}

func TestTicketCreate_ABatchStopsAtTheFirstFailureAndNamesWhatWasCreated(t *testing.T) {
	f := newFixture(t)
	f.w.capacity = 3
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","tickets":[{"title":"One"},{"title":"Two"},{"title":"Three"}]}`)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "tickets[1]: ")
	assert.Contains(t, err.Error(), "already applied: REF-3")
	assert.Len(t, f.w.tickets, 3, "nothing after the failure is tried")
}

func TestTicketCreate_ANarrowedRunsBatchPastTheSubTicketCapCreatesNothing(t *testing.T) {
	f := newFixture(t)
	for i := range tickets.MaxRunChildren - 2 {
		id := fmt.Sprintf("t-child-%d", i)
		f.w.addTicket(&tickets.Ticket{ID: id, ProjectID: "p-1", Title: "Piece", Status: "st-todo"})
		f.w.links = append(f.w.links, tickets.TicketLink{TicketID: id, Kind: tickets.LinkParent, TargetID: "t-1"})
	}
	before := len(f.w.tickets)
	run := identity.WithActor(t.Context(), identity.Actor{ID: "u-1", Toolset: string(mcptool.ToolsetTicketsDocs)})

	_, err := call(t, run, f.ticketTools(), "ticket_create", `{"project_id":"p-1","parent_id":"REF-1","tickets":[{"title":"A"},{"title":"B"},{"title":"C"}]}`)

	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "send at most 2; nothing was created")
	assert.Len(t, f.w.tickets, before)

	_, err = call(t, run, f.ticketTools(), "ticket_create", `{"project_id":"p-1","parent_id":"REF-1","tickets":[{"title":"A"},{"title":"B"}]}`)
	require.NoError(t, err, "a batch that fills the cap exactly")
	assert.Len(t, f.w.tickets, before+2)
}

func TestTicketCreate_ABatchTakesOnePage(t *testing.T) {
	items := make([]string, 101)
	for i := range items {
		items[i] = `{"title":"t"}`
	}
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","tickets":[`+strings.Join(items, ",")+`]}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "at most 100")
	assert.Len(t, f.w.tickets, 2)
}

func TestTicketCreate_FeedbackFilesThroughTheDocReport(t *testing.T) {
	f := newFixture(t)
	var posts []string
	docs := feedbackDocs{posts: &posts}
	f.tickets.SetSourceDocs(docs)
	f.tickets.SetTesting(tickets.Testing{Threads: docs})
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","feedback":true,"doc_id":"d-1"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a report needs a body")

	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create",
		`{"project_id":"p-2","feedback":true,"doc_id":"d-1","body":"Wrong flag","quote":"Run it"}`)
	require.NoError(t, err)
	opened := got.(feedbackResult)
	assert.False(t, opened.Joined)
	tk := f.w.tickets[opened.ID]
	assert.Equal(t, "p-1", tk.ProjectID, "the doc's project, whatever project_id says")
	assert.Equal(t, []string{tickets.FeedbackLabel}, tk.Labels)
	assert.Equal(t, "> Run it\n\nWrong flag", tk.Body)

	got, err = call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","feedback":true,"doc_id":"d-1","body":"Also step 4"}`)
	require.NoError(t, err)
	joined := got.(feedbackResult)
	assert.True(t, joined.Joined)
	assert.Equal(t, opened.ID, joined.ID)
	assert.Equal(t, []string{opened.ID + ": Also step 4"}, posts)
}

func TestTicketCreate(t *testing.T) {
	t.Run("a bug found in a ticket named by its key", func(t *testing.T) {
		f := newFixture(t)
		got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create",
			`{"project_id":"p-1","title":"Crash","body":"Boom","type_id":"tt-bug","origin_id":"REF-1","tester":"lena"}`)
		require.NoError(t, err)
		r := got.(ticketResult)
		assert.Equal(t, "REF-3", r.Key)
		assert.Equal(t, "bug", r.Type)
		assert.Equal(t, "lena", r.Tester)
		assert.Equal(t, tickets.Reporter{Kind: tickets.ActorKindUserMCP, Login: "u-1"}, r.Reporter)
		assert.Equal(t, []tickets.TicketLink{{TicketID: r.ID, Kind: tickets.LinkFoundIn, TargetID: "t-1", CreatedAt: f.w.links[0].CreatedAt}}, f.w.links)
	})
	t.Run("a typed ticket without a body starts from the type's template", func(t *testing.T) {
		f := newFixture(t)
		got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","title":"Chore","type_id":"tt-task"}`)
		require.NoError(t, err)
		assert.Equal(t, "## What needs doing\n", got.(ticketResult).Body)
	})
}

// TestTicketUpdate_ClaimReturnsItsIdOnlyBesideTheTicket: the claim call is the one place its id comes back, so only its
// holder can renew it; the ticket in the same result carries no id, and claim_minutes 0 releases it.
func TestTicketUpdate_ClaimReturnsItsIdOnlyBesideTheTicket(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","claim_minutes":30}`)
	require.NoError(t, err)
	res := got.(ticketUpdateResult)
	assert.NotEmpty(t, res.ClaimID)
	require.NotNil(t, res.Ticket.Claim)
	raw, err := json.Marshal(res.Ticket)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), res.ClaimID)

	got, err = call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","claim_minutes":0}`)
	require.NoError(t, err)
	assert.Nil(t, got.(ticketUpdateResult).Ticket.Claim)
	assert.Empty(t, got.(ticketUpdateResult).ClaimID)
}

// TestTicketUpdate_StaleRead_TakesNoClaim: a stale expected_updated_at refuses the whole call, the claim step included.
func TestTicketUpdate_StaleRead_TakesNoClaim(t *testing.T) {
	f := newFixture(t)
	f.w.tickets["t-1"].UpdatedAt = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update",
		`{"id":"t-1","claim_minutes":30,"title":"Renamed","expected_updated_at":"2026-12-10T11:00:00Z"}`)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Nil(t, f.w.tickets["t-1"].Claim)
	assert.Equal(t, "Login times out", f.w.tickets["t-1"].Title)
}

func TestTicketUpdate_Errors(t *testing.T) {
	tests := []struct {
		name    string
		args    string
		wantErr error
	}{
		{"missing id is invalid", `{"title":"x"}`, apperrs.ErrInvalid},
		{"an unknown field is invalid", `{"id":"t-1","assignee":"lena"}`, apperrs.ErrInvalid},
		{"two found-in fields are invalid", `{"id":"t-1","found_in_id":"REF-2","clear_found_in":true}`, apperrs.ErrInvalid},
		{"a pull request without a number is invalid", `{"id":"t-1","link_pr":{"owner":"o","repo":"r"}}`, apperrs.ErrInvalid},
		{"unlinking a pull request without a number is invalid", `{"id":"t-1","unlink_pr":{"owner":"o","repo":"r"}}`, apperrs.ErrInvalid},
		{"a missing ticket is not found", `{"id":"REF-99","title":"x"}`, apperrs.ErrNotFound},
		{"a blank title is invalid", `{"id":"t-1","title":" "}`, apperrs.ErrInvalid},
		{"an unknown status is invalid", `{"id":"t-1","status_id":"st-nope"}`, apperrs.ErrInvalid},
		{"a missing category is not found", `{"id":"t-1","category_id":"c-nope"}`, apperrs.ErrNotFound},
		{"a missing blocker is not found", `{"id":"t-1","add_blocker_ids":["REF-99"]}`, apperrs.ErrNotFound},
		{"a blocker cycle is a conflict", `{"id":"t-2","add_blocker_ids":["REF-1"]}`, apperrs.ErrConflict},
		{"id and ids together are invalid", `{"id":"t-1","ids":["t-2"],"developer":"lena"}`, apperrs.ErrInvalid},
		{"a title for many tickets is invalid", `{"ids":["t-1","t-2"],"title":"x"}`, apperrs.ErrInvalid},
		{"edits for many tickets are invalid", `{"ids":["t-1"],"edits":[{"find":"slow","replace":"fast"}]}`, apperrs.ErrInvalid},
		{"a position for many tickets is invalid", `{"ids":["t-1"],"position":0}`, apperrs.ErrInvalid},
		{"a missing ticket in ids is not found", `{"ids":["t-1","REF-99"],"category_id":""}`, apperrs.ErrNotFound},
		{"a claim id without claim_minutes is invalid", `{"id":"t-1","claim_id":"c-1"}`, apperrs.ErrInvalid},
		{"a claim on many tickets is invalid, its ids would go nowhere", `{"ids":["t-1","t-2"],"claim_minutes":30}`, apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.w.links = append(f.w.links, tickets.TicketLink{TicketID: "t-1", Kind: tickets.LinkBlockedBy, TargetID: "t-2"})
			before := *f.w.tickets["t-1"]
			_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, before.Title, f.w.tickets["t-1"].Title)
			assert.Equal(t, before.CategoryID, f.w.tickets["t-1"].CategoryID)
		})
	}
}

func TestTicketUpdate_StopsAtTheFirstFailureAndSaysWhatApplied(t *testing.T) {
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update",
		`{"id":"t-1","title":"Renamed","status_id":"st-nope","type_id":"tt-bug"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "status_id: ")
	assert.Contains(t, err.Error(), "already applied: title")
	assert.Contains(t, err.Error(), "project_get lists")
	assert.Equal(t, "Renamed", f.w.tickets["t-1"].Title)
	assert.Equal(t, "tt-task", f.w.tickets["t-1"].TypeID, "nothing after the failure runs")
}

func TestTicketUpdate_AnOmittedFieldKeepsItsValue(t *testing.T) {
	tests := []struct {
		name  string
		args  string
		check func(t *testing.T, got ticketResult)
	}{
		{"a title keeps the body", `{"id":"t-1","title":"Renamed"}`, func(t *testing.T, got ticketResult) {
			assert.Equal(t, "Renamed", got.Title)
			assert.Equal(t, "On slow networks.", got.Body)
		}},
		{"a body keeps the title", `{"id":"t-1","body":""}`, func(t *testing.T, got ticketResult) {
			assert.Equal(t, "Login times out", got.Title)
			assert.Empty(t, got.Body)
		}},
		{"a status keeps everything else", `{"id":"t-1","status_id":"st-doing"}`, func(t *testing.T, got ticketResult) {
			assert.Equal(t, "Doing", got.Status)
			assert.Equal(t, "On slow networks.", got.Body)
			assert.Equal(t, "c-1", got.CategoryID)
			assert.Equal(t, "onik97", got.Developer)
			assert.Equal(t, []string{"urgent"}, got.Labels)
		}},
		{"an empty category uncategorizes and keeps the type", `{"id":"t-1","category_id":""}`, func(t *testing.T, got ticketResult) {
			assert.Empty(t, got.CategoryID)
			assert.Equal(t, "tt-task", got.TypeID)
		}},
		{"a tester keeps the developer", `{"id":"t-1","tester":"lena"}`, func(t *testing.T, got ticketResult) {
			assert.Equal(t, "lena", got.Tester)
			assert.Equal(t, "onik97", got.Developer)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := call(t, asUser(t.Context()), newFixture(t).ticketTools(), "ticket_update", tt.args)
			require.NoError(t, err)
			tt.check(t, got.(ticketUpdateResult).Ticket)
		})
	}
}

func TestTicketUpdate_AStatusMovePublishesUserMCP(t *testing.T) {
	f := newFixture(t)

	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","status_id":"st-doing"}`)
	require.NoError(t, err)

	require.Len(t, f.w.moves, 1)
	assert.Equal(t, tickets.ActorKindUserMCP, f.w.moves[0].Payload.(tickets.StatusChangedEvent).Actor.Kind)
}

func TestTicketUpdate_EveryField(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Blocker", Status: "st-todo"})
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","found_in_unknown":true,"add_blocker_ids":["t-2"]}`)
	require.NoError(t, err)

	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{
		"id":"REF-1","title":"New","body":"Body","status_id":"st-doing","position":0,"type_id":"tt-bug","category_id":"",
		"developer":"","tester":"lena","due_on":"2026-10-30","doc_id":"doc-1","add_labels":["backend"],"remove_labels":["urgent"],"found_in_id":"REF-2",
		"add_blocker_ids":["REF-3"],"remove_blocker_ids":["REF-2"],
		"link_pr":{"owner":"otal-labs","repo":"nexul","number":7},"link_branch":{"owner":"otal-labs","repo":"nexul","branch":"fix/x"}}`)
	require.NoError(t, err)
	res := got.(ticketUpdateResult)
	assert.Equal(t, []string{"title, body", "status_id", "type_id", "category_id", "position", "developer", "tester", "due_on", "doc_id",
		"add_labels[0]", "remove_labels[0]", "found_in", "add_blocker_ids[0]", "remove_blocker_ids[0]", "link_pr", "link_branch"}, res.Applied)
	tk := res.Ticket
	assert.Equal(t, "New", tk.Title)
	assert.Equal(t, "Doing", tk.Status)
	assert.Equal(t, "bug", tk.Type)
	assert.Empty(t, tk.CategoryID)
	assert.Empty(t, tk.Developer)
	assert.Equal(t, "lena", tk.Tester)
	assert.Equal(t, "2026-10-30", tk.DueOn)
	assert.Equal(t, "doc-1", tk.DocID)
	assert.Equal(t, []string{"backend"}, tk.Labels)

	detail, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-1"}`)
	require.NoError(t, err)
	d := detail.(ticketDetail)
	require.NotNil(t, d.FoundIn)
	assert.Equal(t, "REF-2", d.FoundIn.Key)
	assert.False(t, d.OriginUnknown)
	require.Len(t, d.BlockedBy, 1)
	assert.Equal(t, "REF-3", d.BlockedBy[0].Key)
	assert.Equal(t, 7, d.PullRequests[0].Number)
	assert.Equal(t, "fix/x", d.Branches[0].Branch)

	got, err = call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","clear_found_in":true,"project_id":"p-2"}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"project_id", "clear_found_in"}, got.(ticketUpdateResult).Applied)
	assert.Equal(t, "p-2", got.(ticketUpdateResult).Ticket.ProjectID)
	assert.Equal(t, "WEB-1", got.(ticketUpdateResult).Ticket.Key, "the key follows the ticket's new project")
}

func TestTicketUpdate_UnlinksOnlyWhatItNames(t *testing.T) {
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1",
		"link_pr":{"owner":"acme","repo":"app","number":7},"link_branch":{"owner":"acme","repo":"app","branch":"fix/x"}}`)
	require.NoError(t, err)
	_, err = call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1","link_pr":{"owner":"acme","repo":"app","number":8},"link_branch":{"owner":"acme","repo":"app","branch":"fix/y"}}`)
	require.NoError(t, err)

	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-1",
		"unlink_pr":{"owner":"acme","repo":"app","number":7},"unlink_branch":{"owner":"acme","repo":"app","branch":"fix/x"}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"unlink_pr", "unlink_branch"}, got.(ticketUpdateResult).Applied)

	detail, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-1"}`)
	require.NoError(t, err)
	d := detail.(ticketDetail)
	require.Len(t, d.PullRequests, 1)
	assert.Equal(t, 8, d.PullRequests[0].Number)
	require.Len(t, d.Branches, 1)
	assert.Equal(t, "fix/y", d.Branches[0].Branch)
}

func TestTicketUpdate_NothingSentChangesNothing(t *testing.T) {
	got, err := call(t, t.Context(), newFixture(t).ticketTools(), "ticket_update", `{"id":"t-1"}`)
	require.NoError(t, err)
	assert.Empty(t, got.(ticketUpdateResult).Applied)
	assert.Equal(t, "Login times out", got.(ticketUpdateResult).Ticket.Title)
}

func TestTicketUpdate_IDsChangeEveryTicketTheSameWay(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"ids":["REF-1","t-2","t-1"],"developer":"lena","category_id":""}`)
	require.NoError(t, err)
	assert.Equal(t, ticketsUpdateResult{Applied: []string{"category_id", "developer"}, Tickets: []string{"REF-1", "REF-2"}}, got,
		"a ticket named twice changes once")
	for _, id := range []string{"t-1", "t-2"} {
		assert.Equal(t, "lena", f.w.tickets[id].Developer)
		assert.Empty(t, f.w.tickets[id].CategoryID)
	}
}

func TestTicketUpdate_IDsStopAtTheFirstTicketThatFails(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Retry", Status: "st-todo"})
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"ids":["REF-1","REF-2","REF-3"],"due_on":"2026-12-01","add_blocker_ids":["REF-2"]}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "REF-2: add_blocker_ids[0]: ")
	assert.Contains(t, err.Error(), "already applied: REF-1, REF-2 (due_on)")
	assert.Equal(t, "2026-12-01", f.w.tickets["t-2"].DueOn)
	assert.Empty(t, f.w.tickets["t-3"].DueOn, "tickets after the failure are not tried")
}

func TestTicketUpdate_AMissingTicketInIDsChangesNothing(t *testing.T) {
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"ids":["REF-2","REF-99"],"developer":"lena"}`)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Contains(t, err.Error(), "REF-99")
	assert.Contains(t, err.Error(), "nothing was changed")
	assert.Empty(t, f.w.tickets["t-2"].Developer)
}

func TestTicketUpdate_IDsTakeOnePageOfTickets(t *testing.T) {
	refs := make([]string, 101)
	for i := range refs {
		refs[i] = `"t-1"`
	}
	_, err := call(t, asUser(t.Context()), newFixture(t).ticketTools(), "ticket_update", `{"ids":[`+strings.Join(refs, ",")+`],"developer":"lena"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "at most 100")
}

func TestTickets_MeIsTheCaller(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_create", `{"project_id":"p-1","title":"Mine","developer":"me","tester":"me"}`)
	require.NoError(t, err)
	created := got.(ticketResult)
	assert.Equal(t, "u-1", created.Developer, "with no account lookup wired the caller's id stands in for their login")
	assert.Equal(t, "u-1", created.Tester)

	_, err = call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"ids":["REF-1","REF-2"],"developer":"me"}`)
	require.NoError(t, err)
	assert.Equal(t, "u-1", f.w.tickets["t-1"].Developer)
	assert.Equal(t, "u-1", f.w.tickets["t-2"].Developer)

	listed, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_list", `{"developer":"me"}`)
	require.NoError(t, err)
	assert.Equal(t, 3, listed.(mcptool.Page[ticketResult]).Total)

	_, err = call(t, t.Context(), f.ticketTools(), "ticket_update", `{"id":"t-1","tester":"me"}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "me needs a signed-in person")
	assert.Empty(t, f.w.tickets["t-1"].Tester)
}

func TestTicketList_CategoryAndStatusFilters(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Retry", Status: "st-todo"})
	keys := func(args string) []string {
		t.Helper()
		got, err := call(t, t.Context(), f.ticketTools(), "ticket_list", args)
		require.NoError(t, err)
		var out []string
		for _, r := range got.(mcptool.Page[ticketResult]).Items {
			out = append(out, r.Key)
		}
		return out
	}
	assert.Equal(t, []string{"REF-1"}, keys(`{"category_id":"c-1"}`))
	assert.Equal(t, []string{"REF-2", "REF-3"}, keys(`{"category_id":""}`))
	assert.Equal(t, []string{"REF-1", "REF-3"}, keys(`{"status_id":"st-todo"}`))
	assert.Equal(t, []string{"REF-3"}, keys(`{"category_id":"","status_id":"st-todo"}`))
	assert.Equal(t, []string{"REF-1"}, keys(`{"developer":"onik97"}`))
	assert.Equal(t, []string{"REF-2", "REF-3"}, keys(`{"developer":""}`))
}

// TestTools_StorageFailuresPropagate checks every read a composite tool makes stops the call instead of shaping a partial result.
func TestTools_StorageFailuresPropagate(t *testing.T) {
	tests := []struct {
		fail, tool, args string
	}{
		{"List", "ticket_list", `{}`},
		{"Search", "ticket_list", `{"query":"login"}`},
		{"UnclearedBlockers", "ticket_list", `{}`},
		{"ListStatuses", "ticket_list", `{}`},
		{"ListTypes", "ticket_list", `{}`},
		{"ListCategories", "ticket_list", `{}`},
		{"ListPRLinks", "ticket_get", `{"id":"t-1"}`},
		{"ListLinkEnds", "ticket_get", `{"id":"t-1"}`},
		{"ListReviews", "ticket_get", `{"id":"t-1"}`},
		{"ListStatuses", "ticket_create", `{"project_id":"p-1","title":"x"}`},
		{"UpdateTicket", "ticket_update", `{"id":"t-1","title":"x"}`},
		{"ListStatuses", "project_get", `{"id":"p-1"}`},
		{"ListCategories", "project_get", `{"id":"p-1"}`},
		{"ListTypes", "project_get", `{"id":"p-1"}`},
		{"ListRepos", "project_get", `{"id":"p-1"}`},
		{"ListLabelNames", "project_get", `{"id":"p-1"}`},
		{"LabelColors", "project_get", `{"id":"p-1"}`},
		{"CountTickets", "project_get", `{"id":"p-1"}`},
		{"ListProjects", "project_update", `{"id":"p-1","position":1}`},
		{"ListRepos", "project_update", `{"id":"p-1","remove_repos":[{"owner":"o","name":"n"}]}`},
		{"ListStatuses", "project_update", `{"id":"p-1","statuses":{"update":[{"id":"st-todo","position":1}]}}`},
		{"ListCategories", "project_update", `{"id":"p-1","categories":{"update":[{"id":"c-1","position":1}]}}`},
		{"ListTypes", "project_update", `{"id":"p-1","ticket_types":{"update":[{"id":"tt-task","position":1}]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.tool+" "+tt.fail, func(t *testing.T) {
			f := newFixture(t)
			f.w.fail = tt.fail
			tools := append(f.ticketTools(), f.projectTools()...)
			_, err := call(t, asUser(t.Context()), tools, tt.tool, tt.args)
			require.ErrorIs(t, err, errBoom)
		})
	}
}

func TestTicketUpdate_PositionIsAnIndexInTheCell(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Second", Status: "st-todo", CategoryID: "c-1", Position: 1})
	f.w.addTicket(&tickets.Ticket{ID: "t-4", ProjectID: "p-1", Title: "Third", Status: "st-todo", CategoryID: "c-1", Position: 1})
	f.w.addTicket(&tickets.Ticket{ID: "t-5", ProjectID: "p-1", Title: "Other lane", Status: "st-todo", Position: 7})

	_, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", `{"id":"t-4","position":0}`)
	require.NoError(t, err)

	positions := map[string]int{}
	for _, id := range []string{"t-1", "t-3", "t-4", "t-5"} {
		positions[id] = f.w.tickets[id].Position
	}
	assert.Equal(t, map[string]int{"t-4": 0, "t-1": 1, "t-3": 2, "t-5": 7}, positions,
		"the cell is renumbered so no two cards tie, and other cells are untouched")
}

func TestTicketKeys_ResolveWithinAWorkspace(t *testing.T) {
	f := newFixture(t)
	must(t, f.w.projects.put(&workspace.Project{ID: "p-9", Name: "Other backend", Prefix: "REF", WorkspaceID: "ws-2"}))
	f.w.addTicket(&tickets.Ticket{ID: "t-9", ProjectID: "p-9", Title: "Other login", Status: "st-todo"})
	f.w.addTicket(&tickets.Ticket{ID: "t-10", ProjectID: "p-9", Title: "Other sign-in", Status: "st-todo"})

	_, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"REF-1"}`)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ErrorContains(t, err, "REF-1 exists in ws-1 and ws-2; pass workspace")

	got, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"REF-1","workspace":"ws-2"}`)
	require.NoError(t, err)
	assert.Equal(t, "t-9", got.(ticketDetail).ID)

	_, err = call(t, t.Context(), f.ticketTools(), "ticket_update", `{"id":"t-9","add_blocker_ids":["REF-2"]}`)
	require.NoError(t, err, "a blocker key resolves in the updated ticket's own workspace")
	got, err = call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-9"}`)
	require.NoError(t, err)
	require.Len(t, got.(ticketDetail).BlockedBy, 1)
	assert.Equal(t, "t-10", got.(ticketDetail).BlockedBy[0].ID)
}

func TestTicketUpdate_DueOn(t *testing.T) {
	update := func(t *testing.T, f fixture, args string) (ticketResult, error) {
		t.Helper()
		got, err := call(t, asUser(t.Context()), f.ticketTools(), "ticket_update", args)
		if err != nil {
			return ticketResult{}, err
		}
		return got.(ticketUpdateResult).Ticket, nil
	}

	for _, bad := range []string{"tomorrow", "2026-1-5", "2026-02-30", "2026-10-30T10:00:00Z"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			f := newFixture(t)
			_, err := update(t, f, `{"id":"t-1","due_on":"`+bad+`"}`)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), "due_on: ")
			assert.Contains(t, err.Error(), "YYYY-MM-DD")
			assert.Empty(t, f.w.tickets["t-1"].DueOn)
		})
	}
	t.Run("sets the date, and a later update that omits it keeps it", func(t *testing.T) {
		f := newFixture(t)
		got, err := update(t, f, `{"id":"REF-1","due_on":"2026-10-30"}`)
		require.NoError(t, err)
		assert.Equal(t, "2026-10-30", got.DueOn)

		got, err = update(t, f, `{"id":"REF-1","title":"Renamed","tester":"lena"}`)
		require.NoError(t, err)
		assert.Equal(t, "2026-10-30", got.DueOn)
		assert.Equal(t, "Renamed", got.Title)
	})
	t.Run("an empty string clears it", func(t *testing.T) {
		f := newFixture(t)
		_, err := update(t, f, `{"id":"t-1","due_on":"2026-10-30"}`)
		require.NoError(t, err)
		got, err := update(t, f, `{"id":"t-1","due_on":""}`)
		require.NoError(t, err)
		assert.Empty(t, got.DueOn)
	})
}

func TestTicketList_DueFilter(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Late", Status: "st-todo", DueOn: "2026-11-02"})
	f.w.addTicket(&tickets.Ticket{ID: "t-4", ProjectID: "p-1", Title: "Early", Status: "st-todo", DueOn: "2026-10-01"})
	f.w.addTicket(&tickets.Ticket{ID: "t-5", ProjectID: "p-1", Title: "Middle", Status: "st-todo", DueOn: "2026-10-15"})
	list := func(args string) (mcptool.Page[ticketResult], error) {
		got, err := call(t, t.Context(), f.ticketTools(), "ticket_list", args)
		if err != nil {
			return mcptool.Page[ticketResult]{}, err
		}
		return got.(mcptool.Page[ticketResult]), nil
	}
	ids := func(p mcptool.Page[ticketResult]) []string {
		var out []string
		for _, r := range p.Items {
			out = append(out, r.ID)
		}
		return out
	}

	for name, args := range map[string]string{
		"a bad due_from is invalid":    `{"due_from":"soon"}`,
		"a bad due_to is invalid":      `{"due_to":"2026-13-01"}`,
		"a reversed range is invalid":  `{"due_from":"2026-11-01","due_to":"2026-10-01"}`,
		"due_from must be a string":    `{"due_from":20261001}`,
		"an unknown due filter is bad": `{"due_on":"2026-10-01"}`,
	} {
		_, err := list(args)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}

	got, err := list(`{"due_from":"2026-10-01","due_to":"2026-10-31"}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-4", "t-5"}, ids(got), "inclusive ends, by due date, tickets without one left out")
	assert.Equal(t, "2026-10-15", got.Items[1].DueOn)
	assert.Equal(t, 2, got.Total)

	got, err = list(`{"due_from":"2026-10-15"}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-5", "t-3"}, ids(got), "an open end")

	got, err = list(`{"due_to":"2026-10-01"}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-4"}, ids(got))

	got, err = list(`{}`)
	require.NoError(t, err)
	assert.Len(t, got.Items, 5, "no filter keeps tickets without a due date")
}

func TestTicketGet_ShowsTheDueDate(t *testing.T) {
	f := newFixture(t)
	f.w.addTicket(&tickets.Ticket{ID: "t-3", ProjectID: "p-1", Title: "Due soon", Status: "st-todo", DueOn: "2026-10-30"})
	got, err := call(t, t.Context(), f.ticketTools(), "ticket_get", `{"id":"t-3"}`)
	require.NoError(t, err)
	assert.Equal(t, "2026-10-30", got.(ticketDetail).DueOn)
}
