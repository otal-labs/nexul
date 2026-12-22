package storage_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestTicketEvents_CarryTheTicketAsAFreshReadShowsIt: a client writes a frame's ticket over the copy it holds, so any
// field that differs from the row stays wrong on an open board until something else reads it.
func TestTicketEvents_CarryTheTicketAsAFreshReadShowsIt(t *testing.T) {
	t.Parallel()
	f := newTicketHistoryFixture(t)
	ctx := actor("alice")
	columns, err := f.store.Statuses.Columns(ctx, "project-general")
	require.NoError(t, err)
	seen := map[string]bool{}
	id, claimID := f.ticket.ID, ""

	check := func(t *testing.T, topic string) {
		t.Helper()
		evts, err := f.store.Outbox.Unpublished(ctx, 1000)
		require.NoError(t, err)
		found := false
		for _, evt := range evts {
			if seen[evt.ID] {
				continue
			}
			seen[evt.ID] = true
			var got struct {
				Ticket json.RawMessage `json:"ticket"`
			}
			require.NoError(t, json.Unmarshal(evt.Payload, &got))
			if evt.Topic != topic {
				continue
			}
			found = true
			var carried struct {
				ID string `json:"id"`
			}
			require.NoError(t, json.Unmarshal(got.Ticket, &carried))
			fresh, err := f.svc.Get(ctx, carried.ID)
			require.NoError(t, err)
			want, err := jsonx.Marshal(fresh)
			require.NoError(t, err)
			assert.JSONEq(t, string(want), string(got.Ticket), topic)
		}
		assert.True(t, found, "%s was published", topic)
	}
	check(t, tickets.TopicCreated)

	for _, step := range []struct {
		topic string
		do    func() (*tickets.Ticket, error)
	}{
		{tickets.TopicStatusChanged, func() (*tickets.Ticket, error) {
			return f.svc.UpdateStatus(ctx, f.other.ID, tickets.Status(columns[1].ID))
		}},
		{tickets.TopicStatusChanged, func() (*tickets.Ticket, error) { return f.svc.UpdateStatus(ctx, id, tickets.Status(columns[1].ID)) }},
		{tickets.TopicUpdated, func() (*tickets.Ticket, error) { return f.svc.UpdateTicket(ctx, id, "Login hangs", "second") }},
		{tickets.TopicUpdated, func() (*tickets.Ticket, error) { return f.svc.SetPriority(ctx, id, "high") }},
		{tickets.TopicDeveloperChanged, func() (*tickets.Ticket, error) { return f.svc.SetPerson(ctx, id, tickets.RoleDeveloper, "sam") }},
		{tickets.TopicDueDateChanged, func() (*tickets.Ticket, error) { return f.svc.SetDueOn(ctx, id, "2026-10-30") }},
		{tickets.TopicLabelsChanged, func() (*tickets.Ticket, error) { return f.svc.AddLabel(ctx, id, "urgent") }},
		{tickets.TopicClaimed, func() (claimed *tickets.Ticket, err error) {
			claimed, claimID, err = f.svc.Claim(ctx, id, 30, "")
			return claimed, err
		}},
		{tickets.TopicClaimed, func() (renewed *tickets.Ticket, err error) {
			renewed, _, err = f.svc.Claim(ctx, id, 60, claimID)
			return renewed, err
		}},
	} {
		_, err := step.do()
		require.NoError(t, err, step.topic)
		check(t, step.topic)
	}
}

// TestTicketEvents_ATestResultCarriesTheStoredTicket: a result's events are built from a copy read before it was written,
// and one published on its own can come after the ticket's delete.
func TestTicketEvents_ATestResultCarriesTheStoredTicket(t *testing.T) {
	t.Parallel()
	f := newTicketHistoryFixture(t)
	ctx := actor("alice")
	repo, stale := f.store.Tickets, *f.ticket
	_, err := f.svc.SetPriority(ctx, stale.ID, "high")
	require.NoError(t, err)
	event := func(id string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: id, Topic: tickets.TopicTestClassified, Payload: tickets.ClassifiedEvent{Ticket: stale, ResultID: "r-1"}}
	}
	result := tickets.EvidenceItem{ID: "r-1", TicketID: stale.ID, Kind: tickets.EvidenceTest, CreatedAt: time.Now()}
	require.NoError(t, repo.RecordEvidence(ctx, result, nil, event("recorded")))
	require.NoError(t, repo.ClassifyTest(ctx, stale.ID, "r-1", tickets.TestLabel{Label: "flaky", By: "alice"}, nil, event("classified")))
	require.NoError(t, repo.Publish(ctx, event("published")))
	require.NoError(t, f.svc.Delete(ctx, stale.ID))
	require.NoError(t, repo.Publish(ctx, event("after the delete")))

	evts, err := f.store.Outbox.Unpublished(ctx, 1000)
	require.NoError(t, err)
	got := map[string]string{}
	for _, evt := range evts {
		if evt.Topic != tickets.TopicTestClassified {
			continue
		}
		var carried tickets.ClassifiedEvent
		require.NoError(t, json.Unmarshal(evt.Payload, &carried))
		assert.Equal(t, stale.ID, carried.Ticket.ID, evt.ID)
		got[evt.ID] = string(carried.Ticket.Priority)
	}
	assert.Equal(t, map[string]string{"recorded": "high", "classified": "high", "published": "high", "after the delete": ""}, got)
}

// TestTicketEvents_NameTheirTicketWhereTheWriteFillsIt keeps an event added later inside that rule: the write finds the
// ticket as a field called Ticket, held by value.
func TestTicketEvents_NameTheirTicketWhereTheWriteFillsIt(t *testing.T) {
	t.Parallel()
	ticket := reflect.TypeFor[tickets.Ticket]()
	carrying := 0
	for _, topic := range tickets.Topics() {
		payload := reflect.TypeOf(topic.Payload)
		for i := range payload.NumField() {
			field := payload.Field(i)
			if field.Type != ticket && field.Type != reflect.PointerTo(ticket) && field.Tag.Get("json") != "ticket" {
				continue
			}
			carrying++
			assert.Equal(t, "Ticket", field.Name, topic.Name)
			assert.Equal(t, ticket, field.Type, topic.Name)
		}
	}
	assert.Greater(t, carrying, 10)
}
