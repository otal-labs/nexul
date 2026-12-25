package main

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// subjects are an event's fields that name a thing, each pointed at one the fixture holds.
func subjects(t *testing.T, f permFixture) map[string]string {
	t.Helper()
	now := time.Now()
	require.NoError(t, f.store.Machines.Create(t.Context(), &runner.Machine{ID: "m-edge", Name: "edge", FirstSeen: now, LastSeen: now}))
	require.NoError(t, f.store.Access.SetRole(t.Context(), "machine", "m-edge", "role-reader", permissions.SetOf(permissions.MachinesSee), permissions.Set{}))
	_, err := f.db.Exec(`INSERT INTO doc_folders (id, project_id, name, created_at, updated_at) VALUES ('folder-1', 'project-general', 'Plans', 1, 1)`)
	require.NoError(t, err)
	return map[string]string{
		"workspace_id": wsDefault, "project_id": pGeneral, "previous_project_id": pGeneral, "ticket_id": f.ticket.ID, "ticket.id": f.ticket.ID,
		"doc_id": f.doc, "doc.id": f.doc, "folder_id": "folder-1", "folder.id": "folder-1", "conversation_id": f.channel.ID,
		"conversation.id": f.channel.ID, "stack_id": f.stack, "stack.id": f.stack, "deploy_id": f.deploy, "machine_id": "m-edge", "machine": "edge",
		"target_type": "ticket", "target_id": f.ticket.ID, "resource_type": "machine", "resource_id": "m-edge", "role_id": "role-reader",
		"owner": "acme", "repo": "app", "repository.name": "app",
	}
}

// eventsAbout is one event of each of topics, each field that names a thing filled from ids.
func eventsAbout(t *testing.T, f permFixture, topics []string, ids map[string]string) map[string]automations.LogEvent {
	t.Helper()
	events := map[string]automations.LogEvent{}
	for _, topic := range topics {
		var payload any
		require.NoError(t, json.Unmarshal(filled(t, topic), &payload))
		prefix, _, _ := strings.Cut(topic, ".")
		named := maps.Clone(ids)
		named["id"] = map[string]string{"doc": f.doc, "deploy": f.deploy, "ticket": f.ticket.ID}[prefix]
		if prefix == "review" {
			named["repo"] = ids["owner"] + "/" + ids["repo"]
		}
		raw, err := json.Marshal(about(payload, "", named))
		require.NoError(t, err)
		events[topic] = automations.LogEvent{Topic: topic, Payload: raw}
	}
	return events
}

func audienceOf(f permFixture) automationAudience {
	return automationAudience{liveAudienceOf(f.svc), projectEntityGate{access: f.svc.accessSvc, projects: f.store.Projects, tickets: f.store.Tickets}}
}

// listener is whether one kind of code a person made is sent ev, as the server decides when it is about to send it.
type listener func(ctx context.Context, userID string, ev automations.LogEvent) (bool, error)

// listenersOf is an automation of a person's, and an integration they installed whose delivery of ev is due.
func listenersOf(t *testing.T, f permFixture, users ...string) map[string]listener {
	t.Helper()
	a := audienceOf(f)
	f.svc.integrationsSvc.SetAudience(integrationAudience{a}, nil)
	var every []integrations.Scope
	for _, action := range permissions.AllActions() {
		every = append(every, integrations.Scope(action))
	}
	for _, user := range users {
		require.NoError(t, f.store.IntegrationInstalls.Create(t.Context(), &integrations.Install{
			ID: "install-of-" + user, Name: "Relay", TrustTier: integrations.TrustCommunity, WebhookURL: "https://hooks.example.com", WebhookSecret: "s", Scopes: every, CreatedBy: user, CreatedAt: time.Now(),
		}, nil))
	}
	return map[string]listener{
		"an automation": func(ctx context.Context, userID string, ev automations.LogEvent) (bool, error) {
			_, ok, err := a.Shown(ctx, userID, heardBefore, ev)
			return ok, err
		},
		"an integration": func(ctx context.Context, userID string, ev automations.LogEvent) (bool, error) {
			envelope, err := json.Marshal(map[string]any{"event_id": "ev-1", "topic": ev.Topic, "data": json.RawMessage(ev.Payload)})
			if err != nil {
				return false, err
			}
			refused, err := f.svc.integrationsSvc.Release(ctx, &integrations.Delivery{InstallID: "install-of-" + userID, EventID: "ev-1", Topic: ev.Topic, Payload: envelope})
			return refused == "", err
		},
	}
}

// Whatever one read fails while the server decides, a wrong answer would pass an event over for good, so an answer that
// comes without an error has to be the true one.
func TestEventListeners_AnyOneReadFailing_GivesAnErrorOrTheTrueAnswer(t *testing.T) {
	parallel(t)
	f, statements, _ := newCountedFixtureDB(t)
	events := eventsAbout(t, f, eventcatalog.AllTopics(), subjects(t, f))
	users := []string{uOwner, uReader}
	for name, hears := range listenersOf(t, f, users...) {
		failed := 0
		for topic, ev := range events {
			for _, user := range users {
				statements.FailAt(0)
				truth, err := hears(t.Context(), user, ev)
				require.NoError(t, err, topic)
				for nth := range statements.Count() {
					failed++
					statements.FailAt(nth + 1)
					if got, err := hears(t.Context(), user, ev); err == nil {
						assert.Equal(t, truth, got, "%s for %s of %s, read %d failing", topic, name, user, nth+1)
					}
				}
			}
		}
		assert.Greater(t, failed, 500, "%s: the events no longer reach the database", name)
	}
}

// A deleted thing's list of readers is made once, just before its rules go, so a read that fails must fail the delete.
func TestDeletedReaders_AnyOneReadFailing_FailsTheDeleteInsteadOfLeavingSomeoneOut(t *testing.T) {
	parallel(t)
	f, statements, _ := newCountedFixtureDB(t)
	subjects(t, f)
	project, err := f.store.Projects.Get(t.Context(), pGeneral)
	require.NoError(t, err)
	stack, err := f.store.Stacks.GetByID(t.Context(), f.stack)
	require.NoError(t, err)
	// Someone who sees the machine through a role in another workspace, which only the check itself reads.
	_, err = f.db.Exec(`INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-b', 'B', 'b', 1, 1);
		INSERT INTO roles (id, workspace_id, name, created_at, updated_at) VALUES ('role-b', 'ws-b', 'Hosting', 1, 1)`)
	require.NoError(t, err)
	require.NoError(t, f.store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: uOutsider, WorkspaceID: "ws-b", RoleID: "role-b", CreatedAt: time.Now()}))
	require.NoError(t, f.store.Access.SetRole(t.Context(), "machine", "m-edge", "role-b", permissions.SetOf(permissions.MachinesSee), permissions.Set{}))
	onMachine := *stack
	onMachine.ProjectID, onMachine.Machine = "", "edge"

	for name, list := range map[string]func(context.Context) ([]string, error){
		"project": func(ctx context.Context) ([]string, error) {
			return projectReaders(f.svc.accessSvc, f.store)(ctx, *project)
		},
		"project stack": func(ctx context.Context) ([]string, error) {
			return stackReaders(f.svc.accessSvc, f.store)(ctx, *stack)
		},
		"instance stack": func(ctx context.Context) ([]string, error) {
			return stackReaders(f.svc.accessSvc, f.store)(ctx, onMachine)
		},
		"machine": func(ctx context.Context) ([]string, error) { return f.svc.accessSvc.MachineViewers(ctx, "m-edge") },
	} {
		statements.FailAt(0)
		readers, err := list(as(uOwner))
		require.NoError(t, err)
		require.Greater(t, len(readers), 1, name)
		reads := statements.Count()
		require.Positive(t, reads)
		for nth := range reads {
			statements.FailAt(nth + 1)
			_, err := list(as(uOwner))
			require.ErrorIs(t, err, testutil.ErrStatement, "%s, read %d of %d", name, nth+1, reads)
		}
	}
}

// Things are renamed and deleted before their events are read, and an error would hold every event behind this one.
func TestEventListeners_WhateverIsGoneOrRenamed_IsAnAnswerNotAnError(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	there, users := subjects(t, f), []string{uOwner, uReader, uPlain}
	listeners := listenersOf(t, f, users...)
	fields, all := slices.Sorted(maps.Keys(there)), eventcatalog.AllTopics()
	rapid.Check(t, func(rt *rapid.T) {
		ids := maps.Clone(there)
		for _, field := range fields {
			if strings.HasSuffix(field, "_type") {
				continue
			}
			ids[field] = rapid.SampledFrom([]string{there[field], "gone", ""}).Draw(rt, field)
		}
		user := rapid.SampledFrom(users).Draw(rt, "who made it")
		// Every tenth topic a round: about ten rounds each, and many topics share a rule.
		var topics []string
		for i := rapid.IntRange(0, 9).Draw(rt, "topics from"); i < len(all); i += 10 {
			topics = append(topics, all[i])
		}
		for topic, ev := range eventsAbout(t, f, topics, ids) {
			for name, hears := range listeners {
				if _, err := hears(t.Context(), user, ev); err != nil {
					rt.Fatalf("%s would wait for good for %s: %v\n%s", topic, name, err, ev.Payload)
				}
			}
		}
	})
}
