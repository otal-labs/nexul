package storage

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/tickets"
)

var visitedAt = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)

func saveBoard(t *testing.T, s *Store, projectID string, change func(*tickets.Board)) {
	t.Helper()
	b := &tickets.Board{ProjectID: projectID, Site: projectID + "-ideas", Title: "Ideas", SignIn: true, ShipMail: true, UpdatedBy: "alice", UpdatedAt: visitedAt}
	if change != nil {
		change(b)
	}
	require.NoError(t, s.FeedbackBoards.SaveBoard(t.Context(), b))
}

func newFeedbackStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	seedProject(t, s, "p-2", "workspace-default", "TWO")
	saveBoard(t, s, "project-general", nil)
	saveBoard(t, s, "p-2", nil)
	return s
}

func signInAsk(id, projectID, asker, mailbox string, at time.Time) tickets.SignInAsk {
	return tickets.SignInAsk{ID: id, ProjectID: projectID, Asker: asker, Mailbox: mailbox, At: at}
}

// signedIn puts client on the project's board as address.
func signedIn(t *testing.T, s *Store, projectID, client, address string, at time.Time) {
	t.Helper()
	id := "ask-" + projectID + client
	_, err := s.FeedbackBoards.AskSignIn(t.Context(), signInAsk(id, projectID, client, address, at))
	require.NoError(t, err)
	require.NoError(t, s.FeedbackBoards.SignIn(t.Context(), id, at, projectID, client, address, at))
}

func TestFeedbackBoardsRepo_AskSignIn_BoundsWhatOneMailboxOneAskerAndOneBoardMayAsk(t *testing.T) {
	t.Parallel()
	s := newFeedbackStore(t)
	ask := func(a tickets.SignInAsk) (bool, error) { return s.FeedbackBoards.AskSignIn(t.Context(), a) }
	for i := range tickets.SignInsPerAddressDay {
		mailIt, err := ask(signInAsk(fmt.Sprintf("a-%d", i), "project-general", fmt.Sprintf("asker-%d", i), "bob@example.com", visitedAt))
		require.NoError(t, err)
		assert.True(t, mailIt)
	}
	for i := range tickets.SignInsPerAddressDay {
		mailIt, err := ask(signInAsk(fmt.Sprintf("a-over-%d", i), "project-general", fmt.Sprintf("late-%d", i), "bob@example.com", visitedAt.Add(time.Hour)))
		require.NoError(t, err, "the asker is not told the mailbox had enough")
		assert.False(t, mailIt)
	}
	mailIt, err := ask(signInAsk("a-next", "project-general", "asker-9", "bob@example.com", visitedAt.Add(24*time.Hour)))
	require.NoError(t, err)
	assert.True(t, mailIt, "the asks that mailed nothing do not hold the mailbox for longer")
	mailIt, err = ask(signInAsk("a-two", "p-2", "asker-9", "bob@example.com", visitedAt))
	require.NoError(t, err)
	assert.True(t, mailIt, "each board counts its own")

	for i := range tickets.SignInsPerClientDay {
		_, err := ask(signInAsk(fmt.Sprintf("b-%d", i), "p-2", "eager", fmt.Sprintf("m%d@example.com", i), visitedAt))
		require.NoError(t, err)
	}
	mailIt, err = ask(signInAsk("b-over", "p-2", "eager", "new@example.com", visitedAt))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.False(t, mailIt, "a refused ask mails nobody")

	for i := range tickets.SignInsPerBoardDay {
		_, err = ask(signInAsk(fmt.Sprintf("c-%d", i), "p-2", fmt.Sprintf("crowd-%d", i), fmt.Sprintf("c%d@example.com", i), visitedAt))
	}
	require.ErrorIs(t, err, apperrs.ErrConflict, "the board's own bound counts everybody")
	require.ErrorIs(t, ign(ask(signInAsk("d-1", "project-gone", "x", "x@example.com", visitedAt))), apperrs.ErrConflict)
}

func TestFeedbackBoardsRepo_SignIn_SpendsALinkOnceInItsTimeOnItsBoard(t *testing.T) {
	t.Parallel()
	s := newFeedbackStore(t)
	_, err := s.FeedbackBoards.AskSignIn(t.Context(), signInAsk("ask-1", "project-general", "c-1", "bob@example.com", visitedAt))
	require.NoError(t, err)
	spend := func(id, projectID string, since time.Time) error {
		return s.FeedbackBoards.SignIn(t.Context(), id, since, projectID, "c-1", "bob@example.com", visitedAt.Add(time.Minute))
	}
	require.ErrorIs(t, spend("ask-9", "project-general", visitedAt), apperrs.ErrNotFound)
	require.ErrorIs(t, spend("ask-1", "p-2", visitedAt), apperrs.ErrNotFound, "another board's link")
	require.ErrorIs(t, spend("ask-1", "project-general", visitedAt.Add(time.Second)), apperrs.ErrNotFound, "a link past its time")
	_, err = s.FeedbackBoards.Visitor(t.Context(), "project-general", "c-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	require.NoError(t, spend("ask-1", "project-general", visitedAt))
	require.ErrorIs(t, spend("ask-1", "project-general", visitedAt), apperrs.ErrNotFound, "a link is spent once")
	address, err := s.FeedbackBoards.Visitor(t.Context(), "project-general", "c-1")
	require.NoError(t, err)
	assert.Equal(t, "bob@example.com", address)
	require.ErrorIs(t, ign(s.FeedbackBoards.Visitor(t.Context(), "p-2", "c-1")), apperrs.ErrNotFound, "signed in on the one board alone")

	signedIn(t, s, "project-general", "c-1", "robert@example.com", visitedAt)
	address, err = s.FeedbackBoards.Visitor(t.Context(), "project-general", "c-1")
	require.NoError(t, err)
	assert.Equal(t, "robert@example.com", address, "the newest sign-in is who they are")
	require.NoError(t, s.FeedbackBoards.ForgetVisitor(t.Context(), "project-general", "c-1"))
	require.ErrorIs(t, ign(s.FeedbackBoards.Visitor(t.Context(), "project-general", "c-1")), apperrs.ErrNotFound)
}

func TestFeedbackBoardsRepo_PruneVisitors_ForgetsWhoWasNotSeenSince(t *testing.T) {
	t.Parallel()
	s := newFeedbackStore(t)
	signedIn(t, s, "project-general", "old", "old@example.com", visitedAt)
	signedIn(t, s, "project-general", "new", "new@example.com", visitedAt.Add(time.Hour))
	left := func() (visitors, asks int) {
		require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM feedback_visitors), (SELECT COUNT(*) FROM feedback_sign_ins)`).Scan(&visitors, &asks))
		return visitors, asks
	}
	for _, step := range []struct {
		seen, asked    time.Time
		visitors, asks int
	}{{visitedAt, visitedAt, 2, 2}, {visitedAt, visitedAt.Add(time.Hour), 2, 1}, {visitedAt.Add(time.Hour), visitedAt, 1, 1}} {
		require.NoError(t, s.FeedbackBoards.PruneVisitors(t.Context(), step.seen, step.asked))
		visitors, asks := left()
		assert.Equal(t, []int{step.visitors, step.asks}, []int{visitors, asks})
	}
	_, err := s.FeedbackBoards.Visitor(t.Context(), "project-general", "new")
	require.NoError(t, err)
}

// newShippedStore has request r-1, posted by poster and voted for by voter, held by ticket t-dup that is merged into t-1, which is done.
func newShippedStore(t *testing.T) *Store {
	t.Helper()
	s := newFeedbackStore(t)
	for id, status := range map[string]tickets.Status{"t-1": "done", "t-dup": "closed", "t-open": "open"} {
		tk := newTestTicket(id, "")
		tk.Status = status
		require.NoError(t, s.Tickets.Create(t.Context(), tk))
	}
	_, err := s.db.ExecContext(t.Context(), `INSERT INTO ticket_merges (ticket_id, into_id, state, created_at) VALUES ('t-dup', 't-1', 'merged', 1)`)
	require.NoError(t, err)
	for _, client := range []string{"poster", "voter", "reader"} {
		signedIn(t, s, "project-general", client, client+"@example.com", visitedAt)
	}
	require.NoError(t, s.FeedbackBoards.PostRequest(t.Context(), tickets.NewBoardPost{ID: "r-1", ProjectID: "project-general", Title: "Dark mode", Client: "poster", At: visitedAt}))
	for _, client := range []string{"voter", "stranger"} {
		_, err := s.FeedbackBoards.VoteRequest(t.Context(), tickets.NewBoardPost{RequestID: "r-1", ProjectID: "project-general", Client: client, At: visitedAt})
		require.NoError(t, err)
	}
	require.NoError(t, s.FeedbackBoards.LinkRequest(t.Context(), "project-general", "r-1", "t-dup"))
	return s
}

func shipKey(client string) tickets.ShipMailKey {
	return tickets.ShipMailKey{RequestID: "r-1", ProjectID: "project-general", Client: client}
}

func TestFeedbackBoardsRepo_QueueShipped_MailsWhoAskedForItOnce(t *testing.T) {
	t.Parallel()
	s := newShippedStore(t)
	next, err := s.FeedbackBoards.NextShipMail(t.Context())
	require.NoError(t, err)
	assert.True(t, next.IsZero())

	require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-open", true, visitedAt))
	require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-1", true, visitedAt))
	due, err := s.FeedbackBoards.DueShipMails(t.Context(), visitedAt, 10)
	require.NoError(t, err)
	assert.Equal(t, []tickets.ShipMailKey{shipKey("poster"), shipKey("voter")}, due, "through the merge, and only those signed in who posted or voted")
	mail, err := s.FeedbackBoards.ShipMail(t.Context(), shipKey("voter"))
	require.NoError(t, err)
	assert.Equal(t, tickets.ShipMail{ShipMailKey: shipKey("voter"), Title: "Dark mode", BoardTitle: "Ideas", Site: "project-general-ideas", Address: "voter@example.com"}, mail)

	require.NoError(t, s.FeedbackBoards.DelayShipMail(t.Context(), "r-1", "voter", visitedAt.Add(time.Hour)))
	mail, err = s.FeedbackBoards.ShipMail(t.Context(), shipKey("voter"))
	require.NoError(t, err)
	assert.Equal(t, 1, mail.Tries)
	due, err = s.FeedbackBoards.DueShipMails(t.Context(), visitedAt.Add(time.Hour), 1)
	require.NoError(t, err)
	assert.Equal(t, []tickets.ShipMailKey{shipKey("poster")}, due, "the longest due first")
	require.NoError(t, s.FeedbackBoards.DropShipMail(t.Context(), "r-1", "poster"))
	next, err = s.FeedbackBoards.NextShipMail(t.Context())
	require.NoError(t, err)
	assert.Equal(t, visitedAt.Add(time.Hour), next)
	require.ErrorIs(t, ign(s.FeedbackBoards.ShipMail(t.Context(), shipKey("poster"))), apperrs.ErrNotFound)

	require.NoError(t, s.FeedbackBoards.DropShipMails(t.Context()))
	require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-1", true, visitedAt))
	due, err = s.FeedbackBoards.DueShipMails(t.Context(), visitedAt.Add(time.Hour), 10)
	require.NoError(t, err)
	assert.Empty(t, due, "a ticket done again mails nobody again")
}

func TestFeedbackBoardsRepo_QueueShipped_WithMailOffStillCountsAsShipped(t *testing.T) {
	t.Parallel()
	s := newShippedStore(t)
	require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-1", false, visitedAt))
	require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-1", true, visitedAt))
	due, err := s.FeedbackBoards.DueShipMails(t.Context(), visitedAt, 10)
	require.NoError(t, err)
	assert.Empty(t, due, "mail switched on later does not tell of what shipped before")
}

func TestFeedbackBoardsRepo_ShipMail_IsNoLongerOwedOnceThingsChange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*testing.T, *Store)
	}{
		{"the board stopped mailing", func(t *testing.T, s *Store) {
			saveBoard(t, s, "project-general", func(b *tickets.Board) { b.ShipMail = false })
		}},
		{"the board is no longer public", func(t *testing.T, s *Store) {
			saveBoard(t, s, "project-general", func(b *tickets.Board) { b.Site = "" })
		}},
		{"the board takes no sign-ins", func(t *testing.T, s *Store) {
			saveBoard(t, s, "project-general", func(b *tickets.Board) { b.SignIn = false })
		}},
		{"the request was archived", func(t *testing.T, s *Store) {
			require.NoError(t, s.FeedbackBoards.ArchiveRequest(t.Context(), "project-general", "r-1", &visitedAt))
		}},
		{"the work was taken back", func(t *testing.T, s *Store) {
			require.NoError(t, s.FeedbackBoards.LinkRequest(t.Context(), "project-general", "r-1", "t-open"))
		}},
		{"the visitor signed out", func(t *testing.T, s *Store) {
			require.NoError(t, s.FeedbackBoards.ForgetVisitor(t.Context(), "project-general", "voter"))
		}},
		{"the workspace was archived", func(t *testing.T, s *Store) {
			require.NoError(t, s.Workspaces.SetArchived(t.Context(), "workspace-default", &visitedAt, visitedAt))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newShippedStore(t)
			require.NoError(t, s.FeedbackBoards.QueueShipped(t.Context(), "t-1", true, visitedAt))
			require.NoError(t, ign(s.FeedbackBoards.ShipMail(t.Context(), shipKey("voter"))))
			tt.change(t, s)
			require.ErrorIs(t, ign(s.FeedbackBoards.ShipMail(t.Context(), shipKey("voter"))), apperrs.ErrNotFound)
		})
	}
}

// TestFeedbackBoards_PruneRequests_KeepsWhatAnOwnerJustChoseToKeep: the setting changes after the pass found the board and before
// it deletes.
func TestFeedbackBoards_PruneRequests_KeepsWhatAnOwnerJustChoseToKeep(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	execSQL(t, s, `
INSERT INTO feedback_boards (project_id, title, updated_by, updated_at, keep_days) VALUES ('project-general', 'Acme ideas', 'alice', 1, 30);
INSERT INTO feedback_requests (id, project_id, title, body, client, archived_at, created_at) VALUES ('r-1', 'project-general', 'Dark mode', '', 'x', 1, 1)`)
	left := func() (n int) {
		require.NoError(t, s.db.QueryRow(`SELECT COUNT(*) FROM feedback_requests`).Scan(&n))
		return n
	}
	evt := func(string) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: ids.New(), Topic: tickets.TopicFeedbackChanged, Payload: tickets.FeedbackChangedEvent{ProjectID: "project-general"}}
	}
	require.NoError(t, s.FeedbackBoards.PruneRequests(t.Context(), time.Now(), func(id string) eventbus.OutboxEvent {
		execSQL(t, s, `UPDATE feedback_boards SET keep_days = 0`)
		return evt(id)
	}))
	assert.Equal(t, 1, left())
	execSQL(t, s, `UPDATE feedback_boards SET keep_days = 30`)
	require.NoError(t, s.FeedbackBoards.PruneRequests(t.Context(), time.Now(), evt))
	assert.Zero(t, left())
}
