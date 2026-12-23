package main

import (
	"maps"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/hostcred"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// stopsWithMaker says a credential column's kind is tried by TestClosedAccount_CredentialsStopUntilItIsActiveAgain.
const (
	stopsWithMaker = "stopsWithMaker"
	sentOut        = "sent or signed with on the way out, never accepted here"
	notACredential = "a checksum or a name, which lets nobody in"
)

// credentialColumns is every column that holds a credential or its hash, with what a closed account does to it.
var credentialColumns = map[string]string{
	"automation_host_enrollment_codes.code_hash": stopsWithMaker,
	"automations.token_hash":                     stopsWithMaker,
	"calendar_feeds.secret_hash":                 stopsWithMaker,
	"ci_report_tokens.token_hash":                stopsWithMaker,
	"integration_tokens.token_hash":              stopsWithMaker,
	"invitations.token_hash":                     stopsWithMaker,
	"invitation_oauth_handoffs.acceptance_hash":  stopsWithMaker,
	"personal_access_tokens.token_hash":          stopsWithMaker,
	"runner_enrollment_codes.code_hash":          stopsWithMaker,
	"sessions.token_hash":                        stopsWithMaker,
	"stack_tokens.token_hash":                    stopsWithMaker,

	"botwebhooks.mail_token":                       "botwebhookPoster.Stopped reads the creator's account before a post or a mail",
	"botwebhooks.token":                            "as mail_token",
	"connect_codes.code_hash":                      "it signs its person in, and the session it makes is refused",
	"email_reply_tokens.token_hash":                "EmailReplyTokenOwner joins the active account",
	"preview_sessions.token_hash":                  "the Nexul session it came from must still be good and its account active, asked at each request",
	"personal_access_tokens.previous_refresh_hash": "a refresh reads the account first",
	"personal_access_tokens.refresh_hash":          "a refresh reads the account first",

	"automation_host_credentials.credential_hash": "a machine's own, held by no person",
	"runner_credentials.credential_hash":          "a machine's own; a person's computers are revoked when their account closes",
	"setup_codes.code_hash":                       "first run, before any account exists",
	"stack_checks.token_hash":                     "a stack's heartbeat address; it says a job ran and reads nothing",
	"doc_share_links.token_hash":                  "a public page whoever has the link reads, ended by its expiry or a revoke (ADR 0261)",
	"email_project_addresses.token":               "a project's public mail address, which no person holds",
	"email_preferences.unsubscribe_token":         "it only turns its person's mail off",

	"connector_credentials.access_token":      sentOut,
	"connector_credentials.refresh_token":     sentOut,
	"dns_tunnels.token":                       sentOut,
	"github_user_links.access_token":          sentOut,
	"github_user_links.refresh_token":         sentOut,
	"sso_grants.refresh_token":                sentOut,
	"pairing_computers.bearer_token":          "sent out to the person's computer, never accepted here",
	"pairing_computers.setup_mcp_token":       "a copy of a personal access token",
	"sessions.push_token":                     "a phone's push address, never accepted here",
	"github_manifest_requests.state_hash":     "one browser round trip of setup",
	"github_manifest_requests.initiator_hash": "one browser round trip of setup",

	"user_passkeys.credential":                   "a passkey sign-in reads the account first",
	"invitation_oauth_handoffs.oauth_state_hash": "one browser round trip, ending in acceptance_hash",
	"error_dsns.public_key":                      "a stack's error address; it files errors and reads nothing",
	"email_settings.inbound_secret":              "the mail relay's, held by no person",

	"audit_settings.stream_secret":                  sentOut,
	"backup_settings.secret_access_key":             sentOut,
	"search_index_settings.api_key":                 sentOut,
	"connector_app_config.client_secret":            sentOut,
	"connector_app_config.private_key":              sentOut,
	"dns_access_service_token.client_secret":        sentOut,
	"git_hosts.clone_token":                         sentOut,
	"git_hosts.token":                               sentOut,
	"imports.credential_encrypted":                  sentOut,
	"instance_settings.discord_oauth_client_secret": sentOut,
	"instance_settings.github_oauth_client_secret":  sentOut,
	"instance_settings.google_oauth_client_secret":  sentOut,
	"integration_installs.webhook_secret":           sentOut,
	"mcp_servers.secret":                            sentOut,
	"mcp_servers.sign_in_secret":                    sentOut,
	"notification_destinations.secret":              sentOut,
	"saml_settings.sp_key":                          sentOut,
	"speech_service.api_key":                        sentOut,
	"sso_settings.client_secret":                    sentOut,

	"audit_chain_checkpoint.hash":           notACredential,
	"git_hosts.key":                         notACredential,
	"audit_log.chain_hash":                  notACredential,
	"docs_git_mirrors.tried_hash":           notACredential,
	"github_issue_links.last_inbound_hash":  notACredential,
	"github_issue_links.last_outbound_hash": notACredential,
	"github_issue_links.last_ticket_hash":   notACredential,
	"instance_templates.key":                notACredential,
	"license_key.key":                       notACredential,
	"memory_proposals.ticket_key":           notACredential,
	"notification_deliveries.event_key":     notACredential,
	"play_cases.ticket_key":                 notACredential,
	"play_queue.lock_key":                   notACredential,
	"plays.builtin_key":                     notACredential,
	"tool_approvals.arguments_hash":         notACredential,
}

// credentialColumn is what a column holding a credential, or the hash or key that proves one, is named like.
var credentialColumn = regexp.MustCompile(`(token|hash|key|secret|digest|credential|password|encrypted)$`)

// A new kind of token brings a new column, which fails here until someone says what a closed account does to it.
func TestCredentialColumns_SayWhatAClosedAccountDoesToEach(t *testing.T) {
	t.Parallel()
	_, db := newPrivacyCast(t)
	rows, err := db.Query(`SELECT m.name || '.' || c.name FROM sqlite_schema m, pragma_table_info(m.name) c WHERE m.type = 'table' ORDER BY 1`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read
	var columns []string
	for rows.Next() {
		var c string
		require.NoError(t, rows.Scan(&c))
		if credentialColumn.MatchString(c) {
			columns = append(columns, c)
		}
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, columns, slices.Sorted(maps.Keys(credentialColumns)), "say what disabling an account does to a new credential, and probe it when it acts for a person")
}

// Every credential someone made is refused while their account is disabled or removed, and works again once it is active.
func TestClosedAccount_CredentialsStopUntilItIsActiveAgain(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	probes := danasCredentials(t, c)
	kinds := map[string]bool{}
	for column := range probes {
		kinds[column] = true
	}
	for column, why := range credentialColumns {
		assert.Equal(t, why == stopsWithMaker, kinds[column], "%s is listed as %q", column, why)
	}

	require.NoError(t, c.svc.authSvc.DisableAccount(as("u-bob"), "u-bob", "u-dana"))
	for column, accepted := range probes {
		assert.False(t, accepted(), "%s is accepted while its maker's account is disabled", column)
	}
	require.NoError(t, c.svc.authSvc.ReactivateAccount(as("u-bob"), "u-bob", "u-dana"))
	for column, accepted := range probes {
		assert.True(t, accepted(), "%s works again once the account is active", column)
	}
}

// danasCredentials makes dana, a second instance Owner, with one credential of each probed kind; a probe says whether
// hers is accepted.
func danasCredentials(t *testing.T, c privacyCast) map[string]func() bool {
	t.Helper()
	ctx, now := t.Context(), time.Now()
	const dana, home = "u-dana", "workspace-default"
	_, err := c.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	_, _, err = c.store.Users.UpsertUser(ctx, &auth.Identity{UserID: dana, Provider: auth.ProviderGitHub, ProviderUserID: dana, Login: "dana"})
	require.NoError(t, err)
	require.NoError(t, c.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: dana, WorkspaceID: home, RoleID: "role-owner", CreatedAt: now}))
	own := identitytest.OwnDevice(signedIn(dana))

	pat, _, err := c.svc.authSvc.MintPAT(ctx, dana, "laptop")
	require.NoError(t, err)
	session, err := c.svc.authSvc.CreateSession(ctx, dana)
	require.NoError(t, err)
	automation, automationToken, err := c.svc.automationsSvc.Create(as(dana), dana, home, "Nightly", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as(dana), dana, automation.ID, true)
	require.NoError(t, err)
	integrationToken, _, _, err := c.svc.integrationsSvc.Install(own, dana, "CRM", integrations.TrustCommunity, "https://example.com/hook", []integrations.Scope{"tickets:read"})
	require.NoError(t, err)
	project := toolJSON(t, c.h, pat, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	_, _, stackToken := stackWithToken(t, c.svc.deploySvc, own, project, permissions.TicketsRead)
	ci, err := c.svc.ticketsSvc.SetCIReportsOn(signedIn(dana), project, true)
	require.NoError(t, err)
	feed, err := c.svc.calendarSvc.MakeFeed(own)
	require.NoError(t, err)
	host, err := c.svc.automationHostsSvc.CreateEnrollment(as(dana), "edge-host", "m9")
	require.NoError(t, err)
	runnerCode, runnerHash := hostcred.MintCode()
	require.NoError(t, c.store.Runners.CreateEnrollment(ctx, &runner.EnrollmentCode{ID: "code-1", CodeHash: runnerHash, Name: "edge-runner", Machine: "m9", EnrolledBy: dana, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	runners := runner.NewService(c.store.Runners, fakeUpgradeDispatch{}).WithMachines(c.store.Machines).WithGate(c.svc.accessSvc)
	invited, err := c.svc.invitationSvc.Create(as(dana), dana, tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: home, RoleID: "role-member"}}})
	require.NoError(t, err)

	// Someone opened the link and signed in, but has not accepted yet.
	state, acceptance := strings.Repeat("a", 64), strings.Repeat("b", 64)
	require.NoError(t, c.store.OAuthHandoffs.StartOAuthHandoff(ctx, &auth.OAuthHandoff{ID: "handoff-1", InvitationID: invited.Invitation.ID, OAuthStateHash: state, Provider: auth.ProviderGitHub, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	_, err = c.store.OAuthHandoffs.CompleteOAuthCallback(ctx, state, acceptance, auth.OAuthHandoffIdentity{Provider: auth.ProviderGitHub, ProviderUserID: "mallory", Login: "mallory"}, now.Add(time.Hour), now)
	require.NoError(t, err)

	reads := func(token string) func() bool {
		return func() bool { return callAPI(t, c.h, http.MethodGet, "/api/tickets", token, "").Code == http.StatusOK }
	}
	works := func(try func() error) func() bool { return func() bool { return try() == nil } }
	return map[string]func() bool{
		"personal_access_tokens.token_hash": reads(pat),
		"sessions.token_hash":               reads(session),
		"automations.token_hash":            reads(automationToken),
		"integration_tokens.token_hash":     reads(integrationToken),
		"stack_tokens.token_hash":           reads(stackToken),
		"ci_report_tokens.token_hash": works(func() error {
			_, err := c.svc.ticketsSvc.ReportCI(ctx, ci.Token, tickets.CIReportTarget{Repository: "acme/app", Commit: "0123456789abcdef0123456789abcdef01234567", Suite: "unit"},
				strings.NewReader(`{"results":{"tool":{"name":"go"},"summary":{"tests":0,"passed":0,"failed":0,"skipped":0,"pending":0,"other":0,"start":1,"stop":2},"tests":[]}}`))
			return err
		}),
		"calendar_feeds.secret_hash": works(func() error {
			_, err := c.svc.calendarSvc.FeedICS(ctx, strings.TrimSuffix(path.Base(feed.URL), ".ics"))
			return err
		}),
		"automation_host_enrollment_codes.code_hash": works(func() error {
			_, err := c.svc.automationHostsSvc.Enroll(ctx, automations.HostEnrollRequest{Code: host.Code, Name: "edge-host"})
			return err
		}),
		"runner_enrollment_codes.code_hash": works(func() error {
			_, err := runners.Enroll(ctx, runner.EnrollRequest{Code: runnerCode, Name: "edge-runner"})
			return err
		}),
		"invitation_oauth_handoffs.acceptance_hash": works(func() error {
			_, err := c.svc.invitationSvc.AcceptanceFromHash(ctx, acceptance)
			return err
		}),
		"invitations.token_hash": works(func() error {
			_, err := c.svc.invitationSvc.Preview(ctx, invited.URL[strings.LastIndex(invited.URL, "#")+1:])
			return err
		}),
	}
}
