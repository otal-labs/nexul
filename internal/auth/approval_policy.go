package auth

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// ToolClass is how a token with any ask-first tool treats an MCP tool (ADR 0236).
type ToolClass string

const (
	// Plain is asked before only when the token ticks it.
	Plain ToolClass = "plain"
	// Always is asked before by every token with any ask-first tool.
	Always ToolClass = "always asked"
	// Refused is refused outright for such a token.
	Refused ToolClass = "refused when gated"
	// Mapped is plain, except the arguments its rule names refuse it, always ask it, or count it as other tools.
	Mapped ToolClass = "has argument mappings"
)

// ToolRule is one tool's classification, reviewed by the question: can this call, alone or followed by something the
// agent can do without asking, give someone access, run code, deploy or expose something, send something outside, or
// destroy or hide data a ticked tool exists to guard?
type ToolRule struct {
	Class ToolClass
	// Why answers that question for every tool that is not plain.
	Why string
	// RefusedWith are argument paths ("email", "email.address") that refuse the call for a gated token when sent at all.
	RefusedWith []string
	// AskedWith are argument paths that make the call always asked when sent at all, false and empty included.
	AskedWith []string
	// Asks reports values that make the call always asked, where sending the field alone says too little.
	Asks func(a CallArgs) bool
	// RefusedWhen reports values that refuse the call for a gated token, where sending the field alone says too little.
	RefusedWhen func(a CallArgs) bool
	// StandsFor names the tools whose work the call does with these arguments, so ticking one asks before it.
	StandsFor func(a CallArgs) []string
}

// toolRules classifies every MCP tool that changes something; a tool missing here is always asked, and a test in
// internal/mcp fails until it is classified.
var toolRules = map[string]ToolRule{
	// The table can't tell which folders are published, and a doc put in one is public, so any folder choice asks.
	"doc_create": {Class: Mapped, Why: "a doc created in, or cloned beside a doc of, a published folder is public on the internet.",
		AskedWith: []string{"folder_id", "clone_from_id"}},
	"error_group_update": {Class: Refused, Why: "switching tracking on issues a DSN, a credential, so the minting hint refuses it whole."},
	"doc_update": {Class: Mapped, Why: "archiving a doc hides it as a delete would; moving it into a published folder, or restoring it from the archive or the trash, makes it public.",
		AskedWith: []string{"folder_id"},
		Asks:      func(a CallArgs) bool { return a.is("archived", "false") || a.is("restore", "true") },
		StandsFor: func(a CallArgs) []string { return when(a.is("archived", "true"), "doc_delete") }},
	"doc_delete":        {Class: Plain},
	"attachment_create": {Class: Plain},
	"memory_create":     {Class: Plain},
	"memory_update":     {Class: Plain},
	"memory_delete":     {Class: Plain},
	"template_update": {Class: Mapped, Why: "play instruction and agent prompt templates change what agents do; a role template grants permissions.",
		StandsFor: func(a CallArgs) []string {
			switch a.str("kind") {
			case "play_instructions", "agent_prompt":
				return []string{"play_run"}
			case "role":
				return []string{"permission_overwrite_update"}
			}
			return nil
		}},
	"ticket_create": {Class: Mapped,
		Why:       "a doc feedback report joins its open ticket's thread as a message from the caller, where an @Agent mention starts a turn.",
		StandsFor: func(a CallArgs) []string { return when(a.given("feedback") && a.mentionsAgent(), "play_run") }},
	"ticket_update": {Class: Plain},
	"ticket_delete": {Class: Plain},
	"release_update": {Class: Mapped, Why: "draft_notes writes a new doc of the release's project, as doc_create would; delete can't be undone.",
		StandsFor: func(a CallArgs) []string {
			return append(when(a.is("draft_notes", "true"), "doc_create"), when(a.is("delete", "true"), "ticket_delete")...)
		}},
	"ticket_test_report": {Class: Mapped,
		Why: "a result moves the ticket as ticket_update would, and its text posts to the ticket's thread as the caller, where an " +
			"@Agent mention starts a turn.",
		StandsFor: func(a CallArgs) []string {
			return append([]string{"ticket_update"}, when(a.mentionsAgent(), "play_run")...)
		}},
	// The agent can comment on a pull request from its own shell unasked, so asking here would guard nothing.
	"ticket_review_report": {Class: Plain},
	"project_update": {Class: Mapped, Why: "issue sync copies tickets to GitHub; an added repository is checked out and worked in by plays; " +
		"publishing a doc folder puts its docs on the internet; a secret scan reads a repository's code, and dismissing a finding " +
		"hides a pushed key, even one the agent pushed itself.",
		AskedWith: []string{"github_issue_sync", "add_repos", "secret_scan.enabled", "secret_scan.dismiss"},
		Asks:      publishesFolder},
	"project_create": {Class: Plain},
	"project_delete": {Class: Plain},
	"notification_update": {Class: Mapped, Why: "an email address sends the owner's missed items to any mailbox.",
		AskedWith: []string{"email.address"}},
	"topology_update": {Class: Plain},
	"deploy_cancel":   {Class: Plain},
	"stack_create": {Class: Mapped,
		Why: "deploy starts a deploy; branch rules deploy on a later push with no stack_deploy call; link_repository adds a repository " +
			"to the project, as project_update's add_repos does.",
		Asks:      func(a CallArgs) bool { return a.given("link_repository") },
		StandsFor: func(a CallArgs) []string { return when(a.given("deploy", "branch_deploy_rules"), "stack_deploy") }},
	"stack_update": {Class: Mapped,
		Why: "what a deploy runs and exposes takes effect on the next deploy, which a push to a branch rule starts unasked; moving it to " +
			"another project changes who may deploy it and read its env and logs; a check added or changed makes the server send " +
			"requests on a schedule, and a job runs a command in a container on one; a database is dumped, copied out and handed to an app.",
		AskedWith: []string{"add_check", "update_check", "job", "database"},
		StandsFor: func(a CallArgs) []string {
			return when(a.given("command", "mounts", "env", "build_source", "branch_deploy_rules", "ports", "machine", "build_machine", "docker_network",
				"compose_path", "strategy", "project_id"), "stack_deploy")
		}},
	"campaign_update": {Class: Mapped, Why: "switched on, it files a ticket for each stack failing the rule, now and later.",
		StandsFor: func(a CallArgs) []string { return when(a.is("enabled", "true"), "ticket_create") }},
	"stack_delete": {Class: Plain},
	"stack_deploy": {Class: Plain},
	"stack_sync": {Class: Mapped, Why: "apply creates and changes stacks and adds hostnames; without it the tool only reads.",
		StandsFor: func(a CallArgs) []string {
			return when(a.given("apply"), "stack_create", "stack_update", "stack_deploy", "exposure_create")
		}},
	"service_create": {Class: Mapped, Why: "makes a repository on GitHub as the person, deploys its code on a machine and routes a public name to it; plan and a list make nothing.",
		Asks: func(a CallArgs) bool {
			return !a.is("plan", "true") && a.given("template", "owner", "name", "public", "machine", "path", "hostname", "service", "port", "id", "dismiss")
		}},
	"machine_import":   {Class: Plain},
	"machine_update":   {Class: Plain},
	"instance_upgrade": {Class: Always, Why: "replaces the server's own code."},
	"instance_update": {Class: Mapped,
		Why: "single sign-on and SAML let the provider the agent names sign in as an account; mail and the audit stream send to an outside server; " +
			"branding styles every page, approval cards included; the license calls home; image scans take disk and bandwidth of every machine, and off hides what they found.",
		RefusedWith: []string{"sso", "saml", "email", "audit", "backups"},
		AskedWith:   []string{"branding", "license_key", "license_auto_refresh", "image_scans"}},
	"host_create": {Class: Refused, Why: "returns a host's enrollment credential."},
	"host_delete": {Class: Plain},
	"dns_record_create": {Class: Mapped, Why: "a record points a name at a server, exposing or redirecting it.",
		StandsFor: func(CallArgs) []string { return []string{"exposure_create"} }},
	"dns_record_update": {Class: Mapped, Why: "a record points a name at a server, exposing or redirecting it.",
		StandsFor: func(CallArgs) []string { return []string{"exposure_create"} }},
	"dns_record_delete": {Class: Plain},
	"gateway_create": {Class: Mapped, Why: "deploys the gateway's stack and can route the instance's own domain.",
		StandsFor: func(CallArgs) []string { return []string{"stack_deploy", "exposure_create"} }},
	"gateway_delete": {Class: Plain},
	"exposure_create": {Class: Mapped, Why: "reuses or deploys a gateway to expose a service.",
		StandsFor: func(CallArgs) []string { return []string{"stack_deploy"} }},
	"exposure_delete":   {Class: Plain},
	"dns_tunnel_create": {Class: Plain},
	"dns_tunnel_update": {Class: Mapped, Why: "a hostname, its zone or an origin routes a public name to a service and redeploys the tunnel.",
		StandsFor: func(a CallArgs) []string {
			if a.given("hostname", "origin_url", "zone_id", "zone") {
				return []string{"exposure_create", "stack_deploy"}
			}
			return nil
		}},
	"dns_tunnel_delete": {Class: Plain},
	"automation_create": {Class: Refused, Why: "returns the automation's token."},
	"automation_update": {Class: Mapped, Why: "code it activates runs on the automations host, which holds other automations' tokens and secrets, and a pushed " +
		"version is what a person would merge next; a secret, config values, a host, or switching it on change what that code " +
		"does; a dry run runs a version's code on that host; switching off or revoking its token is safe.",
		AskedWith: []string{"push_version", "activate_version", "set_secrets", "delete_secrets", "config_values", "host_id", "dry_run"},
		Asks:      func(a CallArgs) bool { return a.is("enabled", "true") }},
	"automation_run":              {Class: Always, Why: "runs an automation's code with the values the caller gives, under the automation's own permissions."},
	"automation_delete":           {Class: Plain},
	"automation_token_create":     {Class: Refused, Why: "returns an automation token."},
	"permission_overwrite_update": {Class: Always, Why: "grants people and roles access."},
	"account_delete":              {Class: Plain},
	"account_update": {Class: Mapped,
		Why: "expect_sign_in and sso_from let a provider sign in as the account; status or removal from workspaces locks a person out, " +
			"and status back to active or workspaces gives access back.",
		RefusedWith: []string{"expect_sign_in", "sso_from"},
		AskedWith:   []string{"workspaces", "status"},
		StandsFor:   func(a CallArgs) []string { return when(a.given("status", "remove_workspace_ids"), "account_delete") }},
	"workspace_update": {Class: Mapped,
		Why: "archiving a workspace hides every project in it; a destination's URL, events or scope decide what alerts go to an outside " +
			"address; rotating its secret returns a credential; an export packs a project's tickets, docs and files to leave; caps on " +
			"automatic runs bound how much agents run unwatched (ADR 0242); a rule for agents stops other people's runs.",
		RefusedWith: []string{"update_destination.rotate_secret"},
		AskedWith: []string{"add_destination", "update_destination.url", "update_destination.events", "update_destination.project_id",
			"update_destination.enabled", "export_project_id", "auto_run_caps", "add_agent_rule"},
		StandsFor: func(a CallArgs) []string { return when(a.is("archived", "true"), "project_delete") }},
	"role_update": {Class: Mapped, Why: "permissions, set or cloned, grant access to the role's holders.",
		AskedWith: []string{"permissions", "clone_from_id"}},
	"role_delete":         {Class: Plain},
	"invitation_create":   {Class: Refused, Why: "returns an invitation link, a way in."},
	"invitation_delete":   {Class: Plain},
	"conversation_create": {Class: Plain},
	"conversation_update": {Class: Mapped, Why: "adding members or opening a private conversation shows its history to others.",
		AskedWith: []string{"add_member_ids", "member_ids"},
		Asks:      func(a CallArgs) bool { return a.is("private", "false") }},
	"conversation_delete": {Class: Plain},
	"message_post": {Class: Mapped,
		Why: "an @Agent mention starts or steers an agent turn; a scheduled one would start it later from a loop no ask " +
			"follows, so a gated token is refused it.",
		RefusedWhen: func(a CallArgs) bool { return a.sent("schedule") && a.mentionsAgent() },
		StandsFor:   func(a CallArgs) []string { return when(a.mentionsAgent(), "play_run") }},
	"botwebhook_create": {Class: Refused, Why: "returns the bot's webhook URL, a credential."},
	"botwebhook_update": {Class: Refused, Why: "can return or regenerate the bot's webhook URL."},
	"import_run": {Class: Mapped, Why: "an import fills a folder that already has its name, and a published one puts its docs on the internet; its progress is a read, and stopping it writes nothing.",
		AskedWith: []string{"source", "project_id", "from", "credential"},
		Asks:      func(a CallArgs) bool { return a.is("confirm", "true") }},
	"meeting_create": {Class: Plain},
	"meeting_update": {Class: Plain},
	"booking_page_update": {Class: Mapped, Why: "enabling publishes the person's free times to anyone; email sends bookings to an address.",
		AskedWith: []string{"enabled", "email"}},
	"command_run":               {Class: Always, Why: "runs a shell as root on a machine or on a computer holding other tokens."},
	"computer_pair":             {Class: Always, Why: "changes where and how agents run on a computer, under its own credential."},
	"computer_delete":           {Class: Plain},
	"computer_project_create":   {Class: Always, Why: "clones a repository onto a computer that agents then work in."},
	"computer_setup_run":        {Class: Refused, Why: "writes a token into the computer's provider configs."},
	"computer_setup_update":     {Class: Plain},
	"computer_mcp_token_create": {Class: Refused, Why: "returns a token."},
	"computer_mcp_token_delete": {Class: Plain},
	"play_create":               {Class: Plain},
	"play_update": {Class: Mapped, Why: "instructions, toolset, writing memories and auto plays decide what later runs do, unasked; switched on, or " +
		"excluded from fewer projects, its auto plays start runs.",
		StandsFor: func(a CallArgs) []string {
			// A dry run saves and starts nothing, whatever else it names (ADR 0252).
			return when(!a.is("dry_run", "true") && (a.is("enabled", "true") || a.sent("excluded_project_ids") ||
				a.given("instructions", "edits", "revert_to_version", "toolset", "writes_memories", "add_auto_plays", "update_auto_plays")), "play_run")
		}},
	"play_delete":     {Class: Plain},
	"pipeline_update": {Class: Always, Why: "decides what runs, in what order and past which gates, on the computer of whoever starts it."},
	"pipeline_delete": {Class: Plain},
	"play_run":        {Class: Always, Why: "starts an agent with the instructions the caller writes."},
	"trail_update": {Class: Mapped, Why: "continuing a run steers an agent; resetting a loop breaker lets a play run " +
		"by itself again, which a run acting as its person could do for itself (ADR 0242).",
		AskedWith: []string{"reset_breaker"},
		StandsFor: func(a CallArgs) []string { return when(a.given("continue"), "play_run") }},
	"dead_letter_replay": {Class: Always, Why: "replays a failed event, whose consumers may deploy, send, or run again."},
}

// ToolRuleOf returns a tool's classification; false for a tool nobody classified, which the gate always asks before.
func ToolRuleOf(tool string) (ToolRule, bool) {
	r, ok := toolRules[tool]
	return r, ok
}

// ClassifiedTools lists every tool the policy names, sorted.
func ClassifiedTools() []string {
	return slices.Sorted(maps.Keys(toolRules))
}

// AlwaysAsked lists the tools every token with an ask-first tool asks before, whatever its own list says.
func AlwaysAsked() []string {
	var out []string
	for _, name := range ClassifiedTools() {
		if toolRules[name].Class == Always {
			out = append(out, name)
		}
	}
	return out
}

// CallArgs is a call's top-level arguments.
type CallArgs map[string]json.RawMessage

func parseArgs(args json.RawMessage) CallArgs {
	var a CallArgs
	if json.Unmarshal(args, &a) != nil {
		return CallArgs{}
	}
	return a
}

// field reads a path such as "email.address".
func (a CallArgs) field(path string) json.RawMessage {
	head, rest, nested := strings.Cut(path, ".")
	if !nested {
		return a[head]
	}
	var inner CallArgs
	if json.Unmarshal(a[head], &inner) != nil {
		return nil
	}
	return inner.field(rest)
}

// given reports whether any of the paths was sent with a value that does something: not absent, null, false, zero or empty.
func (a CallArgs) given(paths ...string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		s := string(bytes.TrimSpace(a.field(p)))
		return s != "" && !slices.Contains([]string{"null", "false", "0", `""`, "[]", "{}"}, s)
	})
}

// sent reports whether any of the paths was sent at all, with any value but null.
func (a CallArgs) sent(paths ...string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		s := string(bytes.TrimSpace(a.field(p)))
		return s != "" && s != "null"
	})
}

func (a CallArgs) is(path, raw string) bool {
	return string(bytes.TrimSpace(a.field(path))) == raw
}

func (a CallArgs) str(path string) string {
	var s string
	_ = json.Unmarshal(a.field(path), &s) //nolint:errcheck // a value that is not a string reads as none
	return s
}

// mentionsAgent reports an @Agent mention in any text of the call, matched as chat matches it: case aside, after JSON
// escapes are read, in any field, since a post's text can come from more than one.
func (a CallArgs) mentionsAgent() bool {
	var walk func(v any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			return strings.Contains(strings.ToLower(x), "@agent")
		case []any:
			return slices.ContainsFunc(x, walk)
		case map[string]any:
			return slices.ContainsFunc(slices.Collect(maps.Values(x)), walk)
		}
		return false
	}
	for _, raw := range a {
		var v any
		if json.Unmarshal(raw, &v) == nil && walk(v) {
			return true
		}
	}
	return false
}

// publishesFolder reports a project_update that sets public true on any doc folder.
func publishesFolder(a CallArgs) bool {
	var folders struct {
		Update []struct {
			Public *bool `json:"public"`
		} `json:"update"`
	}
	_ = json.Unmarshal(a.field("doc_folders"), &folders) //nolint:errcheck // a malformed block publishes nothing the tool would accept
	return slices.ContainsFunc(folders.Update, func(u struct {
		Public *bool `json:"public"`
	}) bool {
		return u.Public != nil && *u.Public
	})
}

func when(cond bool, tools ...string) []string {
	if !cond {
		return nil
	}
	return tools
}

// refusedFor reports whether a gated token is refused tool with args outright.
func refusedFor(tool string, args json.RawMessage) bool {
	r, ok := toolRules[tool]
	a := parseArgs(args)
	return ok && (r.Class == Refused || a.sent(r.RefusedWith...) || r.RefusedWhen != nil && r.RefusedWhen(a))
}

// asksBefore reports whether a call to tool with args waits on an approval for a token asking before ask: an unclassified
// tool always does.
func asksBefore(ask []string, tool string, args json.RawMessage) bool {
	r, ok := toolRules[tool]
	if !ok || r.Class == Always || slices.Contains(ask, tool) {
		return true
	}
	a := parseArgs(args)
	if a.sent(r.AskedWith...) || r.Asks != nil && r.Asks(a) {
		return true
	}
	if r.StandsFor == nil {
		return false
	}
	return slices.ContainsFunc(r.StandsFor(a), func(n string) bool {
		return slices.Contains(ask, n) || toolRules[n].Class == Always
	})
}
