package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/exports"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/newservice"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/plays/traces"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/secretscan"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/templates"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/topology"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/workspace"
)

// RegistryOptions wires every domain use-case layer the MCP adapter exposes (ADR 0019).
type RegistryOptions struct {
	Docs          *docs.Service
	Attachments   *attachments.Service
	Memories      *memories.Service
	Templates     *templates.Service
	Tickets       *tickets.Service
	Topology      *topology.Service
	Deploy        *deploy.Service
	Reviews       *codereview.Service
	Workspace     *workspace.Service
	IssueSync     *issuesync.Service
	SecretScan    *secretscan.Service
	StackSync     *stacksync.Service
	NewService    *newservice.Service
	Notifications *workspace.NotificationService
	Git           gitprovider.GitProvider
	ChangeContext gitprovider.ChangeContextReader
	GitGate       gitprovider.Gate
	Repository    *repository.Service
	Runner        *runner.Service
	License       *license.Service
	SSO           *sso.Service
	Branding      *branding.Service
	AuditLog      *auditlog.Service
	Email         *email.Service
	Backups       *backups.Service
	PlayTraces    *traces.Service
	ImageScans    *deploy.Service
	// Hosts adapts each host kind (runner, automations host, machine) to the shared host_create and host_delete tools.
	Hosts          map[string]composite.HostKind
	DNS            *dns.Service
	Automations    *automations.Service
	AutomationRuns *automations.RunsService
	// AutomationVersions and AutomationSecrets back the code and secret fields of automation_list and automation_update.
	AutomationVersions *automations.VersionsService
	AutomationSecrets  *automations.SecretsService
	AutomationDryRuns  *automations.DryRunService
	AutomationsByHand  *automations.ByHandService
	Access             *access.Service
	Auth               *auth.Service
	Invitations        *tenancy.InvitationService
	Workspaces         *tenancy.Service
	Roles              *roles.Service
	Mentions           *mentions.Service
	Chat               *chat.Service
	Botwebhooks        *botwebhook.Service
	Errors             *crashintake.Service
	Imports            *imports.Service
	Exports            *exports.Service
	Calendar           *calendar.Service
	Transcripts        *transcripts.Service
	Plays              *plays.Service
	PlayRuns           *plays.Runner
	Pairing            *pairing.Service
	DeadLetter         DeadLetterStore
	// DeadLetterReads decides whose payloads dead_letter_list shows; nil shows none.
	DeadLetterReads eventbus.PayloadReader
	// Deliveries are the integrations' failed deliveries, which dead_letter_replay sends again.
	Deliveries IntegrationDeliveries
	Publisher  deadletter.Publisher
	// InstanceURL is the configured public URL; a browser request from any other origin is refused.
	InstanceURL func(context.Context) (string, error)
	// Audit records a call to a tool that changes state.
	Audit func(ctx context.Context, tool string)
	// Gate holds a call its token asks before until its owner approves it; nil lets every call through.
	Gate Gate
	// Outside serves the tools of the outside MCP servers a run's play lists; nil serves none.
	Outside OutsideTools
	Logger  *slog.Logger
}

// New assembles the MCP endpoint: every domain's tools, the resources and prompts, behind the SDK's stateless handler.
// Mount it behind authentication; tools act as the identity the request context carries.
func New(opts RegistryOptions) http.Handler {
	return server{
		tools:        registryTools(opts),
		resources:    []resource{docResource(opts.Docs), ticketResource(opts.Tickets), topologyResource(opts.Topology)},
		prompts:      workflowPrompts(),
		instructions: instructions,
		logger:       opts.Logger,
		memo:         accessMemo(opts.Access),
		audit:        opts.Audit,
		projectID:    projectResolver(opts.Workspace),
		gate:         opts.Gate,
		outside:      opts.Outside,
	}.handler(opts.InstanceURL)
}

// AskableTools names the tools a token may ask before: every tool that changes something.
func AskableTools(opts RegistryOptions) []string {
	var names []string
	for _, t := range registryTools(opts) {
		if !t.Hints.ReadOnly {
			names = append(names, t.Name)
		}
	}
	return names
}

// projectResolver turns a project key into its id; with no workspace service wired, tools take ids only.
func projectResolver(w *workspace.Service) func(context.Context, string) (string, error) {
	if w == nil {
		return nil
	}
	return w.ResolveID
}

// accessMemo starts a fresh access memo per request; with no access service wired there is nothing to remember.
func accessMemo(a *access.Service) func(context.Context) context.Context {
	if a == nil {
		return nil
	}
	return func(ctx context.Context) context.Context {
		return access.WithMemo(ctx, a.NewMemo())
	}
}

// registryTools lists the tools in a fixed order, so tools/list is byte-stable across processes.
func registryTools(opts RegistryOptions) []mcptool.Tool {
	return slices.Concat(
		docs.MCPTools(opts.Docs),
		composite.AttachmentTools(opts.Attachments, opts.Tickets),
		memories.MCPTools(opts.Memories),
		templates.MCPTools(opts.Templates),
		composite.TicketTools(opts.Tickets, opts.Workspace, opts.Reviews),
		tickets.MCPTools(opts.Tickets),
		composite.ProjectTools(opts.Workspace, opts.Tickets, opts.Docs, opts.IssueSync, opts.Email, secretScans(opts.SecretScan), opts.Deploy),
		workspace.MCPTools(opts.Workspace),
		workspace.NotificationMCPTools(opts.Notifications),
		topology.MCPTools(opts.Topology),
		deploy.MCPTools(opts.Deploy),
		stacksync.MCPTools(opts.StackSync),
		newservice.MCPTools(opts.NewService),
		runner.MCPTools(opts.Runner),
		composite.InstanceTools(opts.License, opts.SSO, opts.SSO, opts.Branding, opts.AuditLog, opts.Email, opts.Backups, opts.PlayTraces, opts.ImageScans),
		composite.HostTools(opts.Hosts),
		gitprovider.MCPTools(opts.Git, opts.ChangeContext, opts.GitGate),
		repository.MCPTools(opts.Repository),
		dns.MCPTools(opts.DNS),
		automations.MCPTools(automations.MCPServices{
			Automations: opts.Automations, Runs: opts.AutomationRuns, Versions: opts.AutomationVersions, Secrets: opts.AutomationSecrets,
			DryRuns: opts.AutomationDryRuns, ByHand: opts.AutomationsByHand,
		}),
		access.MCPTools(opts.Access),
		auth.MCPTools(opts.Auth),
		composite.AccountTools(opts.Auth, opts.Workspaces, opts.SSO, opts.Notifications),
		composite.WorkspaceTools(opts.Workspaces, opts.Roles, opts.Repository, opts.Access, opts.Notifications, opts.Exports, opts.PlayRuns),
		roles.MCPTools(opts.Roles),
		tenancy.MCPTools(opts.Invitations),
		mentions.MCPTools(opts.Mentions),
		chat.MCPTools(opts.Chat),
		botwebhook.MCPTools(opts.Botwebhooks),
		crashintake.MCPTools(opts.Errors),
		imports.MCPTools(opts.Imports),
		calendar.MCPTools(opts.Calendar),
		transcripts.MCPTools(opts.Transcripts),
		composite.CommandTools(opts.Pairing, opts.Runner, opts.Deploy),
		pairing.MCPTools(opts.Pairing),
		plays.MCPTools(opts.Plays),
		plays.RunMCPTools(opts.PlayRuns),
		plays.PipelineMCPTools(opts.PlayRuns),
		deadLetterTools(opts.DeadLetter, opts.Publisher, opts.Access, opts.DeadLetterReads, opts.Deliveries),
	)
}

func docResource(s *docs.Service) resource {
	return resource{
		uri: "docs://{id}", name: "doc", title: "Doc", mimeType: "text/markdown",
		description: "A doc's title and full body as markdown, the same content doc_get returns.",
		read: func(ctx context.Context, id string) (string, error) {
			d, err := s.Get(ctx, id)
			if err != nil {
				return "", err
			}
			md, err := richtext.ToMarkdown(d.Body)
			if err != nil {
				return "", fmt.Errorf("render doc %s: %w", id, err)
			}
			return "# " + d.Title + "\n\n" + md, nil
		},
	}
}

func ticketResource(s *tickets.Service) resource {
	return resource{
		uri: "tickets://{id}", name: "ticket", title: "Ticket", mimeType: "text/markdown",
		description: "A ticket's title, status, and body as markdown, by id or key (REF-102); a key that two of your workspaces share needs the id instead, and ticket_get returns the full record.",
		read: func(ctx context.Context, id string) (string, error) {
			t, err := s.Resolve(ctx, "", id)
			if err != nil {
				return "", err
			}
			md, err := richtext.ToMarkdown(t.Body)
			if err != nil {
				return "", fmt.Errorf("render ticket %s: %w", id, err)
			}
			stranger, err := s.StrangerWrote(ctx, t.ID)
			if err != nil {
				return "", err
			}
			if stranger {
				return "status: " + string(t.Status) + "\n\n" + fencedText("# "+t.Title+"\n\n"+md), nil
			}
			return "# " + t.Title + "\n\nstatus: " + string(t.Status) + "\n\n" + md, nil
		},
	}
}

func topologyResource(s *topology.Service) resource {
	return resource{
		uri: "topology://{id}", name: "topology", title: "Topology", mimeType: "application/json",
		description: "A workspace's topology canvas, by the workspace's id, the same content topology_get returns.",
		read: func(ctx context.Context, workspaceID string) (string, error) {
			c, err := s.Get(ctx, workspaceID)
			if err != nil {
				return "", err
			}
			b, err := jsonx.Marshal(c)
			if err != nil {
				return "", fmt.Errorf("marshal topology: %w", err)
			}
			return string(b), nil
		},
	}
}

// secretScans keeps a missing service a nil interface, which project_get reads as no scans.
func secretScans(svc *secretscan.Service) composite.SecretScans {
	if svc == nil {
		return nil
	}
	return svc
}
