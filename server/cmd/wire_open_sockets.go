package main

import (
	"context"
	"log/slog"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/workspace"
)

// openSocketMoves put an open doc or ticket where other rules hold. Their tables are written by every save, so the
// event says it, not the commit.
var openSocketMoves = []string{docs.TopicMoved, docs.TopicFolderUpdated, docs.TopicFolderDeleted, workspace.TopicTicketProjectChanged}

// watchOpenSockets asks every open socket again after what could end its sign-in or take what it shows from its person.
func watchOpenSockets(ctx context.Context, bus *inprocess.Bus, store *storage.Store, svc *coreServices, logger *slog.Logger) {
	sockets := svc.authSvc.Sockets()
	sockets.Watch(opensocket.Changes{
		SignIns: store.Sessions,
		SignIn:  store.CommitsTo(storage.SocketHolderWrites...),
		Access:  store.CommitsTo(storage.AccessPeopleWrites...),
		Share: func() func(context.Context) context.Context {
			memo := svc.accessSvc.NewMemo()
			return func(ctx context.Context) context.Context { return access.WithMemo(ctx, memo) }
		},
		Log: logger,
	})
	logging.Loop(ctx, logger, "open sockets", sockets.Run)
	for _, topic := range openSocketMoves {
		mustSubscribe(ctx, bus, "sockets.ask_access", topic, " to close editors a move takes from their person", func(context.Context, eventbus.Event) error {
			sockets.AskAccess()
			return nil
		})
	}
}
