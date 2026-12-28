package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/botwebhook"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

var _ deploy.NoticeDesk = crashNoticeDesk{}

// crashNoticeDesk adapts chat and bots to deploy's NoticeDesk seam (ADR 0017). Without a bot a notice is a system
// message posted for the workspace's Owner, as a crash ticket's comment is.
type crashNoticeDesk struct {
	chat       *chat.Service
	bots       *botwebhook.Service
	tickets    *tickets.Service
	projects   *storage.ProjectsRepo
	workspaces *storage.WorkspacesRepo
	users      *storage.UsersRepo
	instance   dnsSettingsAdapter
}

func (d crashNoticeDesk) Check(ctx context.Context, workspaceID, conversationID, botID string) error {
	c, err := d.chat.GetConversation(ctx, conversationID)
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
		return fmt.Errorf("%w: a stack posts only in a conversation you can read", apperrs.ErrInvalid)
	}
	if err != nil {
		return err
	}
	if c.WorkspaceID != workspaceID || c.Kind != chat.KindChannel {
		return fmt.Errorf("%w: a stack posts only in a channel of its own workspace", apperrs.ErrInvalid)
	}
	if actor, ok := identity.ActorFromCtx(ctx); ok {
		stopped, _, err := d.chat.BotStopped(ctx, c.ID, actor.ID)
		if err != nil {
			return err
		}
		if stopped {
			return fmt.Errorf("%w: you can't post in that conversation, so a stack can't post there for you", apperrs.ErrForbidden)
		}
	}
	if botID == "" {
		return nil
	}
	bots, err := d.bots.List(ctx, c.ID, false)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(bots, func(b *botwebhook.Bot) bool { return b.ID == botID }) {
		return fmt.Errorf("%w: that bot isn't one of the conversation's", apperrs.ErrInvalid)
	}
	return nil
}

func (d crashNoticeDesk) Post(ctx context.Context, conversationID, botID, key, body string) error {
	if botID != "" {
		return d.bots.Notify(ctx, botID, ids.From("crash-notice\x00"+conversationID+"\x00"+key), body)
	}
	c, err := d.chat.GetConversation(ctx, conversationID)
	if err != nil {
		return err
	}
	owner, err := d.users.FirstWorkspaceOwner(ctx, c.WorkspaceID)
	if err != nil {
		return fmt.Errorf("find an owner of workspace %s to post for: %w", c.WorkspaceID, err)
	}
	return d.chat.PostSystemNotice(ctx, c.ID, owner, key, body)
}

// TicketURL is absolute once the instance has an address, which the web app shows as the ticket's pill.
func (d crashNoticeDesk) TicketURL(ctx context.Context, ticketID string) (string, error) {
	t, err := d.tickets.Get(ctx, ticketID)
	if err != nil {
		return "", err
	}
	return d.pageURL(ctx, t.ProjectID, "/tickets/"+t.ID)
}

func (d crashNoticeDesk) StackURL(ctx context.Context, projectID, path string) (string, error) {
	return d.pageURL(ctx, projectID, path)
}

// pageURL is absolute once the instance has an address, and workspace-rooted before it.
func (d crashNoticeDesk) pageURL(ctx context.Context, projectID, path string) (string, error) {
	project, err := d.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	root, err := workspaceLinks{workspaces: d.workspaces, instance: d.instance}.pageRoot(ctx, project.WorkspaceID)
	if err != nil {
		return "", err
	}
	return root + path, nil
}

// destinationPlaces adapts stacks and projects to workspace's StackPlaces seam (ADR 0017), for a failed deploy's message.
type destinationPlaces struct {
	stacks   *storage.StacksRepo
	projects *storage.ProjectsRepo
}

func (p destinationPlaces) StackPlace(ctx context.Context, stackID string) (name, projectID, workspaceID string, err error) {
	st, err := p.stacks.GetByID(ctx, stackID)
	if err != nil {
		return "", "", "", err
	}
	if st.ProjectID == "" {
		return st.Name, "", "", nil
	}
	project, err := p.projects.Get(ctx, st.ProjectID)
	if err != nil {
		return "", "", "", err
	}
	return st.Name, st.ProjectID, project.WorkspaceID, nil
}

// workspaceLinks is a workspace's address under the instance's, which a destination's message links into.
type workspaceLinks struct {
	workspaces *storage.WorkspacesRepo
	instance   dnsSettingsAdapter
}

func (l workspaceLinks) WorkspaceURL(ctx context.Context, workspaceID string) (string, error) {
	base, err := l.instance.GetInstanceURL(ctx)
	if err != nil || base == "" {
		return "", err
	}
	return l.pageRoot(ctx, workspaceID)
}

// pageRoot is where the workspace's pages start: its address, or its slug alone while the instance has none.
func (l workspaceLinks) pageRoot(ctx context.Context, workspaceID string) (string, error) {
	ws, err := l.workspaces.Get(ctx, workspaceID)
	if err != nil {
		return "", err
	}
	base, err := l.instance.GetInstanceURL(ctx)
	if err != nil {
		return "", fmt.Errorf("read the instance URL: %w", err)
	}
	return strings.TrimRight(base, "/") + "/" + ws.Slug, nil
}
