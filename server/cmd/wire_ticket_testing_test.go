package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestIntegration_TicketTesting runs Fail then Pass over real storage: both results land in the ticket's thread.
func TestIntegration_TicketTesting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	seedMentionsUser(t, s, "u-alice")
	// alice tests in her own browser, so her result is her own verdict.
	aliceCtx := identity.WithActor(ctx, identity.Actor{ID: "u-alice", Session: true})
	now := time.Now().UTC()
	require.NoError(t, s.Statuses.Create(ctx, &workspace.Status{ID: "qa", ProjectID: "project-general", Name: "QA", Kind: workspace.StatusKindTesting, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Stacks.Create(ctx, &deploy.Stack{
		ID: "st-1", ProjectID: "project-general", Name: "web", Slug: "web", Machine: "m1", Strategy: deploy.StrategyRun, DockerNetwork: "prod_net",
		BuildSource:       &deploy.BuildSource{RepoOwner: "otal", RepoName: "app", Branch: "main", Dockerfile: "Dockerfile"},
		BranchDeployRules: []deploy.BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "qa_net", HostnameTemplate: "{branch}.example.com", Port: 80}},
		CreatedAt:         now, UpdatedAt: now,
	}))

	require.NoError(t, s.Stacks.Create(ctx, &deploy.Stack{
		ID: "st-copy", ProjectID: "project-general", Name: "web-feature-login", Slug: "web-feature-login", Machine: "m1", Strategy: deploy.StrategyRun,
		DockerNetwork: "qa_net", DerivedFrom: "st-1", Branch: "feature/login", CreatedAt: now, UpdatedAt: now,
	}))
	require.NoError(t, s.Services.Create(ctx, &deploy.Container{ID: "c-copy", StackID: "st-copy", Name: "web-feature-login"}))
	require.NoError(t, s.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw", Kind: dns.GatewayProxy, Machine: "m1", DockerNetwork: "qa_net", CreatedAt: now, UpdatedAt: now}))
	exposure := dns.Exposure{ID: "e-login", GatewayID: "gw", Hostname: "login.example.com", ServiceID: "c-copy", Service: "web-feature-login", Port: 80, CreatedAt: now, UpdatedAt: now}
	deploySvc := deploy.NewService(s.Deploys, s.Stacks, s.Services, deployProjectStore{projects: s.Projects})
	deploySvc.SetExposureManager(deployExposureAdapter{dns: dns.NewService(dns.Config{Repo: s.DNS})})

	chatSvc := chat.NewService(s.Chat, allowTickets{})
	chatSvc.SetGate(allowTickets{})
	svc := tickets.NewService(s.Tickets, s.Statuses, workspaceUserStore{users: s.Users})
	svc.SetGate(allowTickets{})
	svc.SetTesting(tickets.Testing{
		Stages:  ticketStages{statuses: s.Statuses},
		Threads: ticketThreads{chat: chatSvc, projects: s.Projects},
		Targets: ticketTestTargets{deploy: deploySvc},
	})
	tk, err := svc.Create(ctx, "project-general", "Login page", "", "", "")
	require.NoError(t, err)
	require.NoError(t, svc.LinkBranch(ctx, tk.ID, "otal", "app", "feature/login"))
	_, err = svc.UpdateStatus(ctx, tk.ID, "qa")
	require.NoError(t, err)

	refused, err := svc.TestTarget(ctx, tk.ID)
	require.NoError(t, err)
	assert.Empty(t, refused.URL, "nothing leads there yet")
	assert.Contains(t, refused.Reason, "login.example.com does not lead to the copy of feature/login")
	require.NoError(t, s.DNS.SaveExposure(ctx, exposure))

	target, err := svc.TestTarget(ctx, tk.ID)
	require.NoError(t, err)
	assert.Equal(t, tickets.TestTarget{URL: "https://login.example.com", Kind: "preview", Branch: "feature/login"}, target)

	failed, err := svc.TestFail(aliceCtx, tk.ID, tickets.TestReport{Steps: "Open /login", Actual: "Blank page"}, false)
	require.NoError(t, err)
	assert.Equal(t, tickets.Status("in_progress"), failed.Status)
	thread, err := s.Chat.GetTicketThread(ctx, tk.ID)
	require.NoError(t, err)
	assert.Equal(t, "workspace-default", thread.WorkspaceID)
	msgs, err := s.Chat.ListMessages(ctx, thread.ID, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	assert.Equal(t, "u-alice", msgs[0].AuthorID)
	assert.Equal(t, "Test failed\n\n## Steps to reproduce\nOpen /login\n\n## Actual result\nBlank page", msgs[0].Body)

	_, err = svc.UpdateStatus(ctx, tk.ID, "qa")
	require.NoError(t, err)
	passed, err := svc.TestPass(aliceCtx, tk.ID, tickets.TestReport{}, false)
	require.NoError(t, err)
	assert.Equal(t, tickets.Status("done"), passed.Status)
	assert.Equal(t, "u-alice", passed.Tester)
	msgs, err = s.Chat.ListMessages(ctx, thread.ID, 10)
	require.NoError(t, err)
	require.Len(t, msgs, 2)
	bodies := []string{msgs[0].Body, msgs[1].Body}
	assert.Contains(t, bodies, "Passed by u-alice on https://login.example.com")

	_, err = svc.TestFail(aliceCtx, tk.ID, tickets.TestReport{Actual: "Still blank"}, false)
	require.ErrorContains(t, err, "never reopened")
}
