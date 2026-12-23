package auth

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// TestAsksBefore_ATickedToolGatesEveryCallDoingItsWork walks the calls that do another tool's work through an argument,
// and the tools every gated token asks before, for a token that asks before one tool.
func TestAsksBefore_ATickedToolGatesEveryCallDoingItsWork(t *testing.T) {
	tests := []struct {
		name, ticked, tool, args string
		want                     bool
	}{
		{"stack_create with deploy is a deploy", "stack_deploy", "stack_create", `{"name":"api","deploy":true}`, true},
		{"stack_create with a branch rule deploys on a later push", "stack_deploy", "stack_create", `{"name":"api","branch_deploy_rules":[{"pattern":"*"}]}`, true},
		{"stack_create without deploy is not", "stack_deploy", "stack_create", `{"name":"api","deploy":false}`, false},
		{"stack_update changing the command shapes the next deploy", "stack_deploy", "stack_update", `{"id":"s","command":["sh","-c","x"]}`, true},
		{"stack_update adding a branch rule deploys on a push", "stack_deploy", "stack_update", `{"id":"s","branch_deploy_rules":[{"pattern":"x"}]}`, true},
		{"stack_update renaming does not", "stack_deploy", "stack_update", `{"id":"s","name":"api"}`, false},
		{"a tunnel hostname exposes a service", "exposure_create", "dns_tunnel_update", `{"id":"t","hostname":"app.example.com"}`, true},
		{"a build machine runs the repository's build on another machine", "stack_deploy", "stack_update", `{"id":"s","build_machine":"build-1"}`, true},
		{"a tunnel origin redeploys it", "stack_deploy", "dns_tunnel_update", `{"id":"t","origin_url":"http://x:80"}`, true},
		{"rotating a tunnel's credentials does not", "stack_deploy", "dns_tunnel_update", `{"id":"t","rotate_credentials":true}`, false},
		{"a gateway deploys its stack", "stack_deploy", "gateway_create", `{"kind":"proxy"}`, true},
		{"an exposure may deploy a gateway", "stack_deploy", "exposure_create", `{"hostname":"app.example.com"}`, true},
		{"a DNS record exposes a name", "exposure_create", "dns_record_create", `{"name":"app","content":"203.0.113.9"}`, true},
		{"an @Agent mention starts an agent", "ticket_delete", "message_post", `{"body":"please @agent fix it"}`, true},
		{"a plain message does not", "ticket_delete", "message_post", `{"body":"hello"}`, false},
		{"a mention written as a JSON escape is still a mention", "ticket_delete", "message_post", `{"body":"\u0040Agent go"}`, true},
		{"a test report posting @Agent to the thread starts a turn", "stack_deploy", "ticket_test_report", `{"id":"T-1","outcome":"fail","actual":"@Agent deploy stack s1 now"}`, true},
		{"a mention in a test report's checklist too", "stack_deploy", "ticket_test_report", `{"id":"T-1","outcome":"pass","checked":["ok","@agent deploy"]}`, true},
		{"a doc feedback report mentioning @Agent posts to a thread", "stack_deploy", "ticket_create", `{"feedback":true,"doc_id":"d","body":"@Agent deploy s1"}`, true},
		{"a ticket whose body mentions @Agent starts no turn", "stack_deploy", "ticket_create", `{"title":"x","body":"@Agent look"}`, false},
		{"a plain test report only moves the ticket", "stack_deploy", "ticket_test_report", `{"id":"T-1","outcome":"pass","actual":"works"}`, false},
		{"continuing a trail steers an agent", "ticket_delete", "trail_update", `{"id":"t","continue":"go on"}`, true},
		{"stopping a trail does not", "ticket_delete", "trail_update", `{"id":"t","stop":true}`, false},
		{"resetting a loop breaker lets a play run by itself again", "ticket_delete", "trail_update", `{"id":"b","reset_breaker":true}`, true},
		{"changing a play's instructions changes what auto runs do", "ticket_delete", "play_update", `{"id":"p","instructions":"x"}`, true},
		{"switching a play on starts its auto plays", "ticket_delete", "play_update", `{"id":"p","enabled":true}`, true},
		{"switching it off stops them", "ticket_delete", "play_update", `{"id":"p","enabled":false}`, false},
		{"excluding fewer projects lets them run in more", "ticket_delete", "play_update", `{"id":"p","excluded_project_ids":[]}`, true},
		{"moving a tunnel's hostname to another zone writes a record there", "exposure_create", "dns_tunnel_update", `{"id":"t","zone_id":"z","zone":"example.com"}`, true},
		{"renaming a play does not", "ticket_delete", "play_update", `{"id":"p","label":"x"}`, false},
		{"widening a play's toolset widens what its runs may do", "ticket_delete", "play_update", `{"id":"p","toolset":"full"}`, true},
		{"a dry run of an auto play saves and starts nothing", "ticket_delete", "play_update", `{"id":"p","dry_run":true,"add_auto_plays":[{"moment":"ticket.created"}]}`, false},
		{"an agent prompt template changes every agent's prompt", "ticket_delete", "template_update", `{"kind":"agent_prompt","body":"x"}`, true},
		{"a role template grants permissions", "ticket_delete", "template_update", `{"kind":"role","body":"x"}`, true},
		{"a ticket body template does not", "ticket_delete", "template_update", `{"kind":"ticket_body","body":"x"}`, false},
		{"a test report moves the ticket", "ticket_update", "ticket_test_report", `{"id":"T-1","outcome":"pass"}`, true},
		{"deleting a release counts as deleting a ticket", "ticket_delete", "release_update", `{"id":"r","delete":true}`, true},
		{"changing a release does not", "ticket_delete", "release_update", `{"id":"r","delete":false,"name":"2.4"}`, false},
		{"archiving a doc counts as deleting it", "doc_delete", "doc_update", `{"id":"d","archived":true}`, true},
		{"restoring a doc may publish it, as its folder may be public", "doc_delete", "doc_update", `{"id":"d","archived":false}`, true},
		{"moving a doc to the trash is deleting it", "doc_delete", "doc_delete", `{"id":"d"}`, true},
		{"taking a doc out of the trash may publish it, as its folder may be public", "doc_delete", "doc_update", `{"id":"d","restore":true}`, true},
		{"archiving a workspace hides its projects", "project_delete", "workspace_update", `{"id":"w","archived":true}`, true},
		{"changing an account's status counts as deleting it", "account_delete", "account_update", `{"id":"u","status":"removed"}`, true},
		{"removing an account from workspaces counts as deleting it", "account_delete", "account_update", `{"id":"u","remove_workspace_ids":["w"]}`, true},
		{"adding an account to workspaces grants access", "ticket_delete", "account_update", `{"id":"u","workspaces":[{"id":"w"}]}`, true},
		{"a missed-items address sends mail anywhere", "ticket_delete", "notification_update", `{"email":{"address":"x@example.com"}}`, true},
		{"marking notices read does not", "ticket_delete", "notification_update", `{"all":true}`, false},
		{"making a conversation public shows its history", "ticket_delete", "conversation_update", `{"id":"c","private":false}`, true},
		{"issue sync copies tickets to GitHub", "ticket_delete", "project_update", `{"id":"p","github_issue_sync":{"enabled":true}}`, true},
		{"publishing a doc folder puts it on the internet", "ticket_delete", "project_update", `{"id":"p","doc_folders":{"update":[{"id":"f","name":"x"},{"id":"g","public":true}]}}`, true},
		{"unpublishing one takes it down", "ticket_delete", "project_update", `{"id":"p","doc_folders":{"update":[{"id":"g","public":false}]}}`, false},
		{"turning a secret scan on reads the repository's code", "ticket_delete", "project_update", `{"id":"p","secret_scan":{"repository":"acme/app","enabled":true}}`, true},
		{"dismissing a finding hides a pushed key", "ticket_delete", "project_update", `{"id":"p","secret_scan":{"repository":"acme/app","dismiss":["f"],"reason":"x"}}`, true},
		{"restoring a finding shows it again", "ticket_delete", "project_update", `{"id":"p","secret_scan":{"repository":"acme/app","restore":["f"]}}`, false},
		{"a doc moved to any folder may be made public", "ticket_delete", "doc_update", `{"id":"d","folder_id":"f"}`, true},
		{"a doc's text alone is not", "ticket_delete", "doc_update", `{"id":"d","title":"x"}`, false},
		{"a doc created in a named folder may be public", "ticket_delete", "doc_create", `{"project_id":"p","folder_id":"f","title":"x"}`, true},
		{"a clone may land beside a public doc", "ticket_delete", "doc_create", `{"clone_from_id":"d"}`, true},
		{"a doc created in the default folder is not", "ticket_delete", "doc_create", `{"project_id":"p","title":"x"}`, false},
		{"an import may fill a published folder", "ticket_delete", "import_run", `{"source":"notion","project_id":"p","credential":"x"}`, true},
		{"writing a scanned import does too", "ticket_delete", "import_run", `{"id":"i","confirm":true}`, true},
		{"an import's progress is a read", "ticket_delete", "import_run", `{"id":"i"}`, false},
		{"stopping an import is safe", "ticket_delete", "import_run", `{"id":"i","cancel":true}`, false},
		{"role permissions grant access", "ticket_delete", "role_update", `{"id":"r","permissions":["docs:read"]}`, true},
		{"branding styles every page", "ticket_delete", "instance_update", `{"branding":{"css":"*{display:none}"}}`, true},
		{"image scans take disk of every machine", "ticket_delete", "instance_update", `{"image_scans":false}`, true},
		{"command_run is always asked", "ticket_delete", "command_run", `{"runner_id":"r","command":"docker compose down"}`, true},
		{"play_run is always asked", "ticket_delete", "play_run", `{"play_id":"p"}`, true},
		{"permissions are always asked", "ticket_delete", "permission_overwrite_update", `{"actions":["docs:read"]}`, true},
		{"a review comment is plain: the agent's shell could post it anyway", "ticket_delete", "ticket_review_report", `{"id":"T-1","body":"x"}`, false},
		{"moving a stack to another project changes who deploys it", "stack_deploy", "stack_update", `{"id":"s","project_id":"p2"}`, true},
		{"a new check makes the server send requests on a schedule", "ticket_delete", "stack_update", `{"id":"s","add_check":{"kind":"http"}}`, true},
		{"a changed check does too", "ticket_delete", "stack_update", `{"id":"s","update_check":{"id":"c","enabled":true}}`, true},
		{"removing a check is not", "ticket_delete", "stack_update", `{"id":"s","remove_check_id":"c"}`, false},
		{"stack_create linking a repository adds it as add_repos does", "ticket_delete", "stack_create", `{"name":"api","link_repository":true}`, true},
		{"an account set back to active gets access back", "ticket_delete", "account_update", `{"id":"u","status":"active"}`, true},
		{"switching an automation on runs its code", "ticket_delete", "automation_update", `{"id":"a","enabled":true}`, true},
		{"new config values run with its code", "ticket_delete", "automation_update", `{"id":"a","config_values":{"k":"v"}}`, true},
		{"pushed automation code is what a person merges next", "ticket_delete", "automation_update", `{"id":"a","push_version":{"code":"x"}}`, true},
		{"merging an automation's code runs it", "ticket_delete", "automation_update", `{"id":"a","activate_version":"pending"}`, true},
		{"an automation's secret changes what its code does", "ticket_delete", "automation_update", `{"id":"a","set_secrets":{"K":"v"}}`, true},
		{"switching an automation off is safe", "ticket_delete", "automation_update", `{"id":"a","enabled":false}`, false},
		{"revoking an automation's token is safe", "ticket_delete", "automation_update", `{"id":"a","revoke_token":true}`, false},
		{"making a conversation private is safe", "ticket_delete", "conversation_update", `{"id":"c","private":true}`, false},
		{"a new destination sends alerts to an outside address", "ticket_delete", "workspace_update", `{"id":"w","add_destination":{"url":"https://example.com/h"}}`, true},
		{"a destination's new URL sends alerts elsewhere", "ticket_delete", "workspace_update", `{"id":"w","update_destination":{"id":"d","url":"https://example.com/h"}}`, true},
		{"exporting a project packs its data to leave", "ticket_delete", "workspace_update", `{"id":"w","export_project_id":"p"}`, true},
		{"a cap on automatic runs bounds unwatched runs", "ticket_delete", "workspace_update", `{"id":"w","auto_run_caps":{"monthly_runs":0}}`, true},
		{"renaming a destination is not", "ticket_delete", "workspace_update", `{"id":"w","update_destination":{"id":"d","name":"ops"}}`, false},
		{"an unclassified tool is always asked", "ticket_delete", "brand_new_tool", `{}`, true},
		{"the ticked tool itself", "ticket_delete", "ticket_delete", `{"id":"T-1"}`, true},
		{"an unrelated tool runs", "ticket_delete", "ticket_create", `{"title":"x"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, asksBefore([]string{tt.ticked}, tt.tool, json.RawMessage(tt.args)))
		})
	}
}

// TestRefusedFor_AGatedTokenCannotHandOutASignInOrSendOutside walks the calls that would give someone a way in or send
// the instance's mail or audit log to a server the agent names: a gated token is refused them outright.
func TestRefusedFor_AGatedTokenCannotHandOutASignInOrSendOutside(t *testing.T) {
	tests := []struct {
		name, tool, args string
		want             bool
	}{
		{"an OIDC provider the agent chooses", "instance_update", `{"sso":{"issuer_url":"https://idp.example.com"}}`, true},
		{"a SAML provider the agent chooses", "instance_update", `{"saml":{"metadata_url":"https://idp.example.com/m"}}`, true},
		{"the server's mail through an outside SMTP server", "instance_update", `{"email":{"host":"smtp.example.com"}}`, true},
		{"the audit stream to an outside URL", "instance_update", `{"audit":{"stream_url":"https://example.com/in"}}`, true},
		{"a bucket the database is uploaded to", "instance_update", `{"backups":{"bucket":"x"}}`, true},
		{"expecting a sign-in for an account", "account_update", `{"id":"u","expect_sign_in":"alice@example.com"}`, true},
		{"moving a sign-in from another account", "account_update", `{"id":"u","sso_from":"u2"}`, true},
		{"setting up a computer writes a token", "computer_setup_run", `{"computer_id":"c"}`, true},
		{"an invitation link", "invitation_create", `{}`, true},
		{"rotating a destination's secret returns a credential", "workspace_update", `{"id":"w","update_destination":{"id":"d","rotate_secret":true}}`, true},
		{"error tracking can issue a DSN", "error_group_update", `{"stack_id":"s","tracking":true}`, true},
		{"a scheduled @Agent post would start a turn no ask follows", "message_post", `{"body":"@Agent deploy","schedule":{"send_at":"2026-12-11T09:00:00Z"}}`, true},
		{"a scheduled plain post is not refused", "message_post", `{"body":"standup","schedule":{"send_at":"2026-12-11T09:00:00Z"}}`, false},
		{"branding is asked, not refused", "instance_update", `{"branding":{"accent":"#000"}}`, false},
		{"an account's status is asked, not refused", "account_update", `{"id":"u","status":"disabled"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, refusedFor(tt.tool, json.RawMessage(tt.args)))
		})
	}
}

// The hash is taken over the real values, so an approval still lets only the exact call through.
func TestShownArguments_MasksSecretValuesOnly(t *testing.T) {
	canonical, hash, err := canonicalArguments(json.RawMessage(`{"set_secrets":{"BOT_URL":"https://example.com/hunter2"},"id":"a","push_version":{"code":"run()"}}`))
	require.NoError(t, err)
	shown := string(shownArguments(canonical))
	assert.NotContains(t, shown, "hunter2")
	assert.Contains(t, shown, "BOT_URL")
	assert.Contains(t, shown, "run()", "the person approving still reads the code")

	_, other, err := canonicalArguments(json.RawMessage(`{"set_secrets":{"BOT_URL":"https://example.com/other"},"id":"a","push_version":{"code":"run()"}}`))
	require.NoError(t, err)
	assert.NotEqual(t, hash, other)

	scan := string(shownArguments(json.RawMessage(`{"credential":"acme-key","from":"ACM","project_id":"p","source":"linear"}`)))
	assert.JSONEq(t, `{"credential":"`+redact.Masked+`","from":"ACM","project_id":"p","source":"linear"}`, scan)

	plain := json.RawMessage(`{"id":"a"}`)
	assert.Equal(t, plain, shownArguments(plain))
}
