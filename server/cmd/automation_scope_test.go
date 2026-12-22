package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// TestAutomationScope_EveryPublishedTopicHasARule keeps a new topic from silently reaching no automation.
func TestAutomationScope_EveryPublishedTopicHasARule(t *testing.T) {
	t.Parallel()
	for _, topic := range eventcatalog.AllTopics() {
		_, ok := scopeRules[topic]
		assert.True(t, ok, "topic %s has no workspace rule for automations", topic)
	}
}

// filledOnce keeps filled's payload of each topic, since reading 286 schemas again costs a property most of its time.
var filledOnce sync.Map

// filled is a payload with every field its schema names, optional ones included, so nothing an event can carry is left out.
func filled(t *testing.T, topic string) json.RawMessage {
	t.Helper()
	if raw, ok := filledOnce.Load(topic); ok {
		return raw.(json.RawMessage)
	}
	var schema jsonschema.Schema
	require.NoError(t, json.Unmarshal([]byte(eventcatalog.Schemas()[topic]), &schema), topic)
	raw, err := json.Marshal(fill(&schema))
	require.NoError(t, err, topic)
	filledOnce.Store(topic, json.RawMessage(raw))
	return raw
}

func fill(s *jsonschema.Schema) any {
	// A field whose schema allows anything takes an object.
	if s == nil {
		return map[string]any{}
	}
	kind := append(slices.Clone(s.Types), s.Type)
	switch {
	case len(s.Enum) > 0:
		return s.Enum[0]
	case slices.Contains(kind, "object"):
		object := map[string]any{}
		for name, field := range s.Properties {
			object[name] = fill(field)
		}
		return object
	case slices.Contains(kind, "array"):
		return []any{fill(s.Items)}
	case slices.Contains(kind, "string"):
		if s.Format == "date-time" {
			return "2026-12-01T09:00:00Z"
		}
		return "x"
	case slices.Contains(kind, "integer"), slices.Contains(kind, "number"):
		return 1
	case slices.Contains(kind, "boolean"):
		return true
	}
	return map[string]any{}
}

func same(a, b any) bool { return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() }

// An automation waits at an event its rule cannot read, and a live rule sends one to nobody (the check is then never).
func TestEventRules_APayloadWithEveryFieldFilled_IsReadByBothRules(t *testing.T) {
	t.Parallel()
	store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	scope := automationScope{lookup: store.EventWorkspaces}
	for _, topic := range eventcatalog.AllTopics() {
		payload := filled(t, topic)
		_, _, err := scope.Workspaces(t.Context(), topic, payload)
		assert.NoError(t, err, "automations")
		rule, pushed := liveRules[topic]
		if pushed && !same(rule, audienceOnly) {
			assert.False(t, same(rule(liveAudience{}, payload), never), "%s reaches no open page", topic)
		}
	}
}

func TestAutomationScope_Workspaces(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	_, err := db.Exec(`
INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-b', 'B', 'b', 1, 1);
INSERT INTO projects (id, name, position, workspace_id, created_at, updated_at) VALUES
    ('p-a', 'A', 1, 'workspace-default', 1, 1), ('p-b', 'B', 1, 'ws-b', 1, 1);
INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES
    ('s-a', 'p-a', 'Open', 0, 'backlog', '', 1, 1), ('s-b', 'p-b', 'Open', 0, 'backlog', '', 1, 1);
INSERT INTO tickets (id, project_id, title, status, created_at, updated_at) VALUES
    ('t-a', 'p-a', 'A', 's-a', 1, 1), ('t-b', 'p-b', 'B', 's-b', 1, 1);
INSERT INTO project_repos (project_id, owner, name, added_at) VALUES ('p-b', 'acme', 'web', 1);
INSERT INTO doc_folders (id, project_id, name, is_default, created_at, updated_at) VALUES ('f-b', 'p-b', 'Sales', 0, 1, 1);
INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES
    ('st-b', 'p-b', 'web', 'web', 'm', 'compose', 1, 1), ('st-instance', NULL, 'nexul', 'nexul', 'm', 'compose', 1, 1);
INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at) VALUES
    ('d-b', 'st-b', 'web', 'm', 'i', 'healthy', 'compose', 1, 1), ('d-instance', 'st-instance', 'nexul', 'm', 'i', 'healthy', 'compose', 1, 1);
`)
	require.NoError(t, err)
	scope := automationScope{lookup: storage.New(db, []byte("0123456789abcdef0123456789abcdef")).EventWorkspaces}

	tests := []struct {
		name, topic string
		payload     any
		want        []string
		every       bool
	}{
		{"a ticket event is its project's workspace", "ticket.finished", map[string]any{"ticket": map[string]any{"id": "t-b", "project_id": "p-b"}}, []string{"ws-b"}, false},
		{"a plain field beside the ticket changes nothing", "ticket.status_changed", map[string]any{"from": "Open", "quiet": true, "ticket": map[string]any{"project_id": "p-b"}}, []string{"ws-b"}, false},
		{"a doc folder event is its project's workspace", "doc.folder.deleted", map[string]any{"folder": map[string]any{"id": "f-b", "project_id": "p-b"}}, []string{"ws-b"}, false},
		{"a folder's rule is its project's workspace", "access.grant.changed", map[string]any{"resource_type": "folder", "resource_id": "f-b"}, []string{"ws-b"}, false},
		{"a deleted ticket names its project", "ticket.deleted", map[string]any{"id": "t-gone", "project_id": "p-a"}, []string{"workspace-default"}, false},
		{"a PR reaches every workspace among its linked tickets", "git.pr_opened", map[string]any{"owner": "acme", "repo": "web", "pr": map[string]any{"linked_ticket_ids": []string{"t-a", "t-b"}}}, []string{"workspace-default", "ws-b"}, false},
		{"a PR linking nothing is its repository's", "git.pr_merged", map[string]any{"owner": "acme", "repo": "web", "pr": map[string]any{}}, []string{"ws-b"}, false},
		{"a project stack's deploy is the project's", "deploy.status_changed", map[string]any{"id": "d-b"}, []string{"ws-b"}, false},
		{"an instance stack's deploy reaches every workspace", "deploy.status_changed", map[string]any{"id": "d-instance"}, nil, true},
		{"a notice names the workspace whose inbox holds it", "notification.created", map[string]any{"user_ids": []string{"u"}, "workspace_id": "ws-b"}, []string{"ws-b"}, false},
		{"a notice outside any workspace reaches every workspace", "notification.created", map[string]any{"user_ids": []string{"u"}, "workspace_id": ""}, nil, true},
		{"a runner event reaches every workspace", "runner.connected", map[string]any{"runner_id": "r"}, nil, true},
		{"a workspace's canvas change is that workspace's", "topology.updated", map[string]any{"environment": "ws-b", "workspace_id": "ws-b"}, []string{"ws-b"}, false},
		{"a service registry change reaches nobody", "topology.updated", map[string]any{"environment": "default"}, nil, false},
		{"a ticket that is gone reaches nobody", "ticket.link_created", map[string]any{"link": map[string]any{"ticket_id": "t-gone"}}, nil, false},
		{"an unknown topic reaches nobody", "made.up", map[string]any{}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(tt.payload)
			require.NoError(t, err)
			ids, every, err := scope.Workspaces(t.Context(), tt.topic, raw)
			require.NoError(t, err)
			assert.Equal(t, tt.every, every)
			assert.ElementsMatch(t, tt.want, ids)
		})
	}
}
