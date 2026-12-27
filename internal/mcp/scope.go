package mcp

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// inProject classifies every MCP tool for a token held to projects (ADR 0249): true serves it, since everything it
// reaches sits in a project and the access layer holds the token to its own; false refuses it, since it reaches the
// workspace, the instance, a person's own things, or mints or widens a credential. A test fails for a tool left out.
var inProject = map[string]bool{
	"project_list": true, "project_get": true,
	"ticket_list": true, "ticket_get": true, "ticket_create": true, "ticket_update": true, "ticket_delete": true,
	"ticket_test_report": true, "ticket_review_report": true,
	// A release is its project's, and the tickets it lists come through the access-filtered ticket list.
	"release_update": true,
	"doc_list":       true, "doc_get": true, "doc_create": true, "doc_update": true, "doc_delete": true,
	"memory_list": true, "memory_get": true, "memory_create": true, "memory_update": true, "memory_delete": true,
	"attachment_create": true, "attachment_get": true,
	// A DM, a channel and a doc's thread are refused below the tool; a ticket's, interview's or stack's thread is its project's.
	"message_list": true, "message_post": true,
	"pull_request_list": true, "pull_request_get": true,
	// The skills Nexul ships, the same for everyone.
	"skill_get": true,

	// A project's settings, repositories and existence, and its stacks, deploys and machines, are left to an unscoped token.
	"project_update": false, "project_create": false, "project_delete": false,
	"stack_list": false, "stack_get": false, "stack_create": false, "stack_update": false, "campaign_update": false, "stack_delete": false, "stack_deploy": false, "stack_sync": false,
	// It makes a repository in an account outside every project.
	"service_create": false,
	"deploy_list":    false, "deploy_cancel": false, "error_group_list": false, "error_group_update": false,
	"repository_list": false, "repository_scan": false, "import_run": false,
	// Workspace-wide: people, chat, the inbox, meetings, plays and their runs, automations, bots, templates.
	"workspace_list": false, "workspace_update": false, "mention_search": false,
	"conversation_list": false, "conversation_create": false, "conversation_update": false, "conversation_delete": false,
	"notification_list": false, "notification_update": false,
	"transcript_list": false, "meeting_list": false, "meeting_create": false, "meeting_update": false, "booking_page_get": false, "booking_page_update": false,
	"play_list": false, "play_create": false, "play_update": false, "play_delete": false, "play_run": false,
	"trail_list": false, "trail_update": false,
	"pipeline_list": false, "pipeline_update": false, "pipeline_delete": false,
	"automation_list": false, "automation_create": false, "automation_update": false, "automation_run": false, "automation_delete": false, "automation_token_create": false,
	"botwebhook_list": false, "botwebhook_create": false, "botwebhook_update": false,
	"template_get": false, "template_update": false,
	"role_update": false, "role_delete": false, "permission_overwrite_list": false, "permission_overwrite_update": false,
	"invitation_create": false, "invitation_list": false, "invitation_delete": false,
	// Instance-wide: accounts, settings, topology, DNS, machines and hosts, failed events.
	"account_get": false, "account_list": false, "account_update": false, "account_delete": false,
	"instance_get": false, "instance_update": false, "instance_upgrade": false,
	"topology_get": false, "topology_update": false,
	"dns_zone_list": false, "dns_record_list": false, "dns_record_create": false, "dns_record_update": false, "dns_record_delete": false,
	"dns_tunnel_list": false, "dns_tunnel_create": false, "dns_tunnel_update": false, "dns_tunnel_delete": false,
	"gateway_list": false, "gateway_create": false, "gateway_delete": false,
	"exposure_list": false, "exposure_create": false, "exposure_delete": false,
	"machine_list": false, "machine_discover": false, "machine_import": false, "machine_update": false,
	"host_create": false, "host_delete": false, "command_run": false,
	"dead_letter_list": false, "dead_letter_replay": false,
	// A person's computers: pairing, setting up or minting there would hand out a token without the scope.
	"computer_list": false, "computer_create": false, "computer_pair": false, "computer_delete": false,
	"computer_project_create": false, "computer_setup_run": false, "computer_setup_update": false,
	"computer_mcp_token_create": false, "computer_mcp_token_delete": false,
}

// startsNoAgent are the served tools whose text can carry an @Agent mention, which toolRules counts as play_run: chat
// refuses a token held to projects that mention below the tool, since the turn would run on a computer holding its own
// unscoped token (ADR 0249). A test fails for a served tool that can stand for play_run and is not listed here.
var startsNoAgent = map[string]bool{"message_post": true, "ticket_create": true, "ticket_test_report": true}

// heldDocArgs are the only tools a token held to a doc is served, each with the only arguments it may send: it edits that
// doc's text and files one ticket a call, and moves, archives, unlocks or reads nothing else (ADR 0343).
var heldDocArgs = map[string][]string{
	"doc_get":       {"id"},
	"doc_update":    {"id", "edits"},
	"ticket_create": {"project_id", "title", "body", "type_id", "priority", "doc_id", "blocker_ids"},
}

// heldDocRefusal is why a token held to a doc may not make this call, or "" when it may or is held to none.
func heldDocRefusal(ctx context.Context, tool string, args json.RawMessage) string {
	held := eventbus.HeldDocs(ctx)
	if len(held) == 0 {
		return ""
	}
	allowed, ok := heldDocArgs[tool]
	if !ok {
		return tool + " is not served to this run: it may call only doc_get, doc_update and ticket_create."
	}
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(args, &sent); err != nil {
		return "The arguments are not a JSON object."
	}
	for name := range sent {
		if !slices.Contains(allowed, name) {
			return "This run may not send " + name + " to " + tool + "."
		}
	}
	if tool == "ticket_create" {
		return ""
	}
	var id string
	if err := json.Unmarshal(sent["id"], &id); err != nil || !slices.Equal(held, []string{id}) {
		return "This run reads and writes only the doc it was started on."
	}
	return ""
}
