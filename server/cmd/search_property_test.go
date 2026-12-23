package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// wholeChannels and wholeMemories find by name in the lists a person's own pages show, the slow way that is right by
// construction: whatever a page shows them, search may find.
type wholeChannels struct{ svc *chat.Service }

func (a wholeChannels) Find(ctx context.Context, workspaceID string, _ []string) ([]mentions.Named, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	all, err := a.svc.ListConversations(ctx, workspaceID, actor.ID)
	var out []mentions.Named
	for _, c := range all {
		if c.Kind == chat.KindChannel {
			out = append(out, mentions.Named{ID: c.ID, Title: c.Name, UpdatedAt: c.UpdatedAt})
		}
	}
	return out, err
}

type wholeMemories struct{ svc *memories.Service }

func (a wholeMemories) Find(ctx context.Context, workspaceID string, _ []string) ([]mentions.Named, error) {
	all, err := a.svc.List(ctx, workspaceID)
	var out []mentions.Named
	for _, m := range all {
		out = append(out, mentions.Named{ID: m.ID, Title: m.Title, ProjectID: m.ProjectID, UpdatedAt: m.UpdatedAt})
	}
	return out, err
}

var searchNames = rapid.SampledFrom([]string{"login", "login page", "Login Flow", "logs", "deploys"})

// drawSearchable leaves the workspace with a few channels, public and private, and memories, published, drafted and
// published under an older title, and rules that keep people and roles out of channels and projects.
func drawSearchable(t *rapid.T, f permFixture) {
	ctx, now := context.Background(), time.Now()
	for _, stmt := range []string{`DELETE FROM conversations WHERE kind IN ('channel', 'voice_channel')`, `DELETE FROM memories`, `DELETE FROM permission_overwrites WHERE resource_type = 'channel'`} {
		_, err := f.db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	for i := range rapid.IntRange(1, 5).Draw(t, "channels") {
		name := fmt.Sprintf("%s %d", searchNames.Draw(t, "channel"), i)
		kind := rapid.SampledFrom([]chat.Kind{chat.KindChannel, chat.KindChannel, chat.KindVoiceChannel}).Draw(t, "kind")
		c := &chat.Conversation{ID: fmt.Sprintf("c-%d", i), WorkspaceID: wsDefault, Kind: kind, Name: name, CreatedBy: uOwner, Private: rapid.Bool().Draw(t, "private"), CreatedAt: now, UpdatedAt: now}
		require.NoError(t, f.store.Chat.CreateConversation(ctx, c, rapid.SliceOfNDistinct(rapid.SampledFrom(people), 1, 3, rapid.ID[string]).Draw(t, "in it")))
		if rapid.IntRange(0, 2).Draw(t, "ruled") == 0 {
			require.NoError(t, f.store.Access.Set(ctx, "channel", c.ID, rapid.SampledFrom(people).Draw(t, "kept out"), nil, permissions.SetOf(permissions.ChannelsRead)))
		}
	}
	for i := range rapid.IntRange(1, 4).Draw(t, "memories") {
		m := &memories.Memory{ID: fmt.Sprintf("m-%d", i), WorkspaceID: wsDefault, ProjectID: pGeneral, Title: searchNames.Draw(t, "memory"), Body: "login everywhere", Version: 1, CreatedAt: now, UpdatedAt: now, Publish: rapid.Bool().Draw(t, "published")}
		require.NoError(t, f.store.Memories.Create(ctx, m, ""))
		if rapid.Bool().Draw(t, "renamed since") {
			later := *m
			later.Title, later.Publish = searchNames.Draw(t, "new name"), false
			require.NoError(t, f.store.Memories.Update(ctx, &later, "", 0, func(*memories.Memory) []eventbus.OutboxEvent { return nil }))
		}
	}
}

// TestSearch_FindsTheChannelsAndMemoriesTheirPagesShow: whoever asks, and through whatever credential, a search by name
// finds the channels and memories their own lists hold, a draft or a private channel no more and no less.
func TestSearch_FindsTheChannelsAndMemoriesTheirPagesShow(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	svc := f.svc
	quick := searchSources(svc.deploySvc, svc.automationsSvc, svc.chatSvc, svc.memoriesSvc, svc.calendarSvc, f.store, svc.accessSvc)
	whole := maps.Clone(quick)
	whole[mentions.KindChannel], whole[mentions.KindMemory] = wholeChannels{svc.chatSvc}, wholeMemories{svc.memoriesSvc}
	rapid.Check(t, func(rt *rapid.T) {
		drawSearchable(rt, f)
		for range 6 {
			who := identity.Actor{ID: rapid.SampledFrom(people).Draw(rt, "who")}
			switch rapid.IntRange(0, 3).Draw(rt, "as") {
			case 0:
				who.Session = true
			case 1:
				who.Projects = []string{pGeneral}
			case 2:
				who.Viewer = &identity.ViewerRef{ID: uOwner, WorkspaceID: wsDefault}
			}
			ctx := access.WithMemo(identity.WithActor(context.Background(), who), svc.accessSvc.NewMemo())
			kind := rapid.SampledFrom([]mentions.Kind{mentions.KindChannel, mentions.KindMemory}).Draw(rt, "kind of hit")
			query := rapid.SampledFrom([]string{"log", "login", "deploys"}).Draw(rt, "query")
			svc.mentionsSvc.SetNamed(whole)
			want, wantErr := svc.mentionsSvc.Find(ctx, query, wsDefault, string(kind), 50, meaning.Quick)
			svc.mentionsSvc.SetNamed(quick)
			got, err := svc.mentionsSvc.Find(ctx, query, wsDefault, string(kind), 50, meaning.Quick)
			require.Equal(rt, wantErr, err)
			require.Equal(rt, want, got)
		}
	})
}

// TestRows_SearchByNameReadsNoThreadAndNoMemorysText: the threads of 40 more tickets cost a search no row, and a memory is
// found by its title without its text being read.
func TestRows_SearchByNameReadsNoThreadAndNoMemorysText(t *testing.T) {
	t.Parallel()
	cost := func(n int) (rows int64) {
		f, st := newCountedFixture(t)
		ctx := access.WithMemo(as(uOwner), f.svc.accessSvc.NewMemo())
		for i := range n {
			ticket, err := f.svc.ticketsSvc.Create(ctx, pGeneral, fmt.Sprintf("Login times out %d", i), "", "", "")
			require.NoError(t, err)
			_, err = f.svc.chatSvc.GetOrCreateTicketThread(ctx, wsDefault, ticket.ID, uOwner)
			require.NoError(t, err)
		}
		st.Reset()
		for _, kind := range []mentions.Kind{mentions.KindChannel, mentions.KindMemory} {
			_, err := f.svc.mentionsSvc.Find(ctx, "eng", wsDefault, string(kind), 50, meaning.Quick)
			require.NoError(t, err)
		}
		assert.False(t, slices.ContainsFunc(st.Texts(), func(text string) bool {
			return strings.Contains(text, "FROM memories") && strings.Contains(text, "body")
		}), "a memory's text is read")
		return st.Rows()
	}
	assert.Equal(t, cost(2), cost(42))
}
