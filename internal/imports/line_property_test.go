package imports

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// namedSource hands over one record of each kind, named as another tool's users named them.
type namedSource struct {
	fakeSource
	doc     Doc
	message Message
}

func (s namedSource) Import(ctx context.Context, job Job, sink Sink) error {
	if err := s.fakeSource.Import(ctx, job, sink); err != nil {
		return err
	}
	if err := sink.Doc(ctx, s.doc); err != nil {
		return err
	}
	return sink.Message(ctx, s.message)
}

// TestImport_WhateverARecordIsCalled_ArrivesAsOnePlainLine: another tool's titles and names are anyone's text there.
func TestImport_WhateverARecordIsCalled_ArrivesAsOnePlainLine(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		desk, shelf, chat, repo := newFakeDesk(), newFakeShelf(), &fakeChat{channels: map[string]string{"general": "conv-general"}}, newFakeRepo()
		src := namedSource{
			fakeSource: fakeSource{tickets: []Ticket{{
				SourceID: "1", Title: fencetest.Line(rt, "ticket"), Comments: []Comment{{SourceID: "c1", Body: "seen", Author: Person{Name: fencetest.Line(rt, "commenter")}}},
			}}},
			doc:     Doc{SourceID: "2", Title: fencetest.Line(rt, "doc"), Body: "text"},
			message: Message{SourceID: "3", Channel: "C1", ChannelName: "general", Author: fencetest.Line(rt, "author"), Body: "hi"},
		}
		runToEnd(t, NewService(Deps{
			Repo: repo, Owners: fakeOwners{owner: testOwner}, Projects: fakeProjects{testProject: testWorkspace}, Board: &fakeBoard{},
			People: fakePeople{}, Desk: desk, Shelf: shelf, Chat: chat, Files: fakeFiles{}, Sources: map[string]Source{"fake": src},
		}), repo)

		ticketID := derivedID(testWorkspace, "fake", KindTicket, "1")
		require.Len(rt, desk.comments[ticketID], 1)
		require.Len(rt, shelf.docs, 1)
		require.Len(rt, chat.posts, 1)
		for _, shown := range []string{
			desk.tickets[ticketID].Title, desk.comments[ticketID][0].Name, shelf.docs[derivedID(testWorkspace, "fake", KindDoc, "2")].Title, chat.posts[0].Name,
		} {
			require.NotEmpty(rt, shown)
			fencetest.OneLine(rt, shown, plainLine)
		}
	})
}
