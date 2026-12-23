package main

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// effects logs what each write leaves behind, through a trigger on every table, so a table added later is watched too.
type effects struct {
	t  *testing.T
	db *sql.DB
}

func watchEffects(t *testing.T, db *sql.DB) effects {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE effect_log (tbl TEXT NOT NULL, held TEXT NOT NULL, delta INTEGER NOT NULL)`)
	require.NoError(t, err)
	// When something was saved, and how many saves a doc, a memory or a ticket has had, follow each save by design; a time counts
	// only as set or not.
	rows, err := db.Query(`SELECT m.name, p.name FROM sqlite_master m, pragma_table_info(m.name) p
WHERE m.type = 'table' AND m.name <> 'effect_log' AND m.name NOT LIKE 'sqlite_%' AND m.name NOT LIKE '%\_fts%' ESCAPE '\'
  AND NOT (m.name IN ('docs', 'memories') AND p.name IN ('version', 'published_version'))
  AND NOT (m.name = 'tickets' AND p.name = 'revision') ORDER BY m.name, p.cid`)
	require.NoError(t, err)
	columns := map[string][]string{}
	for rows.Next() {
		var table, column string
		require.NoError(t, rows.Scan(&table, &column))
		columns[table] = append(columns[table], column)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	held := func(row string, names []string) string {
		parts := make([]string, len(names))
		for i, name := range names {
			parts[i] = fmt.Sprintf(`'%s=' || quote(%s."%s")`, name, row, name)
			if strings.HasSuffix(name, "_at") {
				parts[i] = fmt.Sprintf(`'%s=' || (COALESCE(%s."%s", 0) <> 0)`, name, row, name)
			}
		}
		return strings.Join(parts, ` || ' ' || `)
	}
	var triggers strings.Builder
	for table, names := range columns {
		gone := fmt.Sprintf(`INSERT INTO effect_log VALUES ('%s', %s, -1);`, table, held("OLD", names))
		come := fmt.Sprintf(`INSERT INTO effect_log VALUES ('%s', %s, 1);`, table, held("NEW", names))
		for event, body := range map[string]string{"INSERT": come, "UPDATE": gone + come, "DELETE": gone} {
			fmt.Fprintf(&triggers, "CREATE TRIGGER \"effect_%s_%s\" AFTER %s ON \"%s\" BEGIN %s END;\n", table, event, event, table, body)
		}
	}
	_, err = db.Exec("BEGIN;\n" + triggers.String() + "COMMIT")
	require.NoError(t, err)
	return effects{t: t, db: db}
}

// of runs do and returns the rows it added or took away, leaving out the tables in except.
func (e effects) of(do func() error, except ...string) (left []string, refused error) {
	e.t.Helper()
	_, err := e.db.Exec(`DELETE FROM effect_log`)
	require.NoError(e.t, err)
	refused = do()
	rows, err := e.db.Query(`SELECT tbl, held, SUM(delta) FROM effect_log GROUP BY tbl, held HAVING SUM(delta) <> 0 ORDER BY tbl, held`)
	require.NoError(e.t, err)
	defer rows.Close() //nolint:errcheck // a close error says nothing about what the test checks
	for rows.Next() {
		var table, held string
		var delta int
		require.NoError(e.t, rows.Scan(&table, &held, &delta))
		if !slices.Contains(except, table) {
			left = append(left, fmt.Sprintf("%+d %s %s", delta, table, held))
		}
	}
	require.NoError(e.t, rows.Err())
	return left, refused
}

// request is one thing sent to the server. One that carries its own name, like a webhook delivery, may arrive again at
// any later time; any other, like a save, is only sent again straight after, since a save in between is a new one.
type request struct {
	what  string
	named bool
	send  func() error
}

// twiceWorld is one case's own doc, tickets, memory and channel, and the ways to change them.
type twiceWorld struct {
	permFixture
	n                              int
	doc, folder, memory            string
	ticket, blocker, channel, note string
	automation, invitation         string
	hook                           *gitprovider.WebhookHandler
	recorded                       []string
}

func (f permFixture) newTwiceWorld(t *testing.T, n int) *twiceWorld {
	t.Helper()
	owner, s, now := as(uOwner), f.svc, time.Now().UTC()
	w := &twiceWorld{permFixture: f, n: n, automation: fmt.Sprintf("auto-%d", n), invitation: fmt.Sprintf("inv-%d", n)}
	d, err := s.docsSvc.Create(owner, pGeneral, "Plan", "")
	require.NoError(t, err)
	folder, err := s.docsSvc.CreateFolder(owner, pGeneral, "", fmt.Sprintf("Runbooks %d", n))
	require.NoError(t, err)
	m, err := s.memoriesSvc.Create(owner, pGeneral, "Style", "always", "Short.", false, "")
	require.NoError(t, err)
	one, err := s.ticketsSvc.Create(owner, pGeneral, "Login", "", "", "")
	require.NoError(t, err)
	two, err := s.ticketsSvc.Create(owner, pGeneral, "Mail", "", "", "")
	require.NoError(t, err)
	c, err := s.chatSvc.CreateChannel(owner, wsDefault, uOwner, fmt.Sprintf("ops-%d", n))
	require.NoError(t, err)
	msg, err := s.chatSvc.PostMessage(owner, c.ID, uOwner, "hello")
	require.NoError(t, err)
	require.NoError(t, f.store.Automations.Create(owner, &automations.Automation{ID: w.automation, Name: w.automation, Kind: automations.KindCustom, Scopes: []string{}, TokenHash: w.automation, CreatedAt: now, UpdatedAt: now}))
	hash := newInvitationToken(t)
	require.NoError(t, f.store.Invitations.Create(owner, &tenancy.Invitation{ID: w.invitation, InvitedBy: uOwner, CreatedAt: now, ExpiresAt: now.Add(24 * time.Hour),
		Grants: []*tenancy.InvitationGrant{{WorkspaceID: wsDefault, RoleID: "role-reader"}}}, hash))
	w.doc, w.folder, w.memory, w.ticket, w.blocker, w.channel, w.note = d.ID, folder.ID, m.ID, one.ID, two.ID, c.ID, msg.ID
	w.hook = gitprovider.NewWebhookHandler("shhh", f.store.Outbox)
	return w
}

// newInvitationToken is the hash of a fresh link, which is all the store ever keeps of it.
func newInvitationToken(t *testing.T) string {
	t.Helper()
	hash, err := tenancy.HashInvitationToken(uuid.NewString())
	require.NoError(t, err)
	return hash
}

// evenly draws one of from with the same chance each; rapid's own choice favours the first ones.
func evenly[T any](t *rapid.T, label string, from []T) T {
	at := 0
	for _, bit := range rapid.SliceOfN(rapid.Bool(), 8, 8).Draw(t, label) {
		at *= 2
		if bit {
			at++
		}
	}
	return from[at%len(from)]
}

// save draws one change a person or an agent makes to a record.
func (w *twiceWorld) save(t *rapid.T) request {
	o, s := as(uOwner), w.svc
	on := rapid.Bool().Draw(t, "on")
	text := rapid.SampledFrom([]string{"", "Steps", "Steps to see it"}).Draw(t, "text")
	title := rapid.SampledFrom([]string{"Plan", "Login", "Style"}).Draw(t, "title")
	ref := tickets.PRRef{Owner: "acme", Repo: "app", Number: rapid.IntRange(20, 21).Draw(t, "pull request")}
	toggled := func(yes, no func() error) func() error {
		if on {
			return yes
		}
		return no
	}
	saves := map[string]func() error{
		"save the doc":      func() error { _, err := s.docsSvc.Update(o, w.doc, title, text); return err },
		"archive the doc":   toggled(func() error { _, err := s.docsSvc.Archive(o, w.doc); return err }, func() error { _, err := s.docsSvc.Restore(o, w.doc); return err }),
		"lock the doc":      toggled(func() error { _, err := s.docsSvc.Lock(o, w.doc); return err }, func() error { _, err := s.docsSvc.Unlock(o, w.doc); return err }),
		"watch the doc":     func() error { _, err := s.docsSvc.SetWatching(o, w.doc, on); return err },
		"file the doc":      func() error { _, err := s.docsSvc.MoveToFolder(o, w.doc, w.folder); return err },
		"rename the folder": func() error { _, err := s.docsSvc.RenameFolder(o, w.folder, fmt.Sprint(title, w.n)); return err },
		"save the memory":   func() error { _, err := s.memoriesSvc.Update(o, w.memory, title, "always", text, on, ""); return err },
		"save the ticket":   func() error { _, err := s.ticketsSvc.UpdateTicket(o, w.ticket, title, text); return err },
		"move the ticket": func() error {
			_, err := s.ticketsSvc.UpdateStatus(o, w.ticket, tickets.Status(map[bool]string{true: "in_progress", false: "open"}[on]))
			return err
		},
		"set the priority": func() error {
			_, err := s.ticketsSvc.SetPriority(o, w.ticket, map[bool]string{true: "high"}[on])
			return err
		},
		"set the due day": func() error {
			_, err := s.ticketsSvc.SetDueOn(o, w.ticket, map[bool]string{true: "2027-01-02"}[on])
			return err
		},
		"set the developer": func() error {
			_, err := s.ticketsSvc.SetPerson(o, w.ticket, tickets.RoleDeveloper, map[bool]string{true: uOwner}[on])
			return err
		},
		"label the ticket":    toggled(func() error { _, err := s.ticketsSvc.AddLabel(o, w.ticket, "bug"); return err }, func() error { _, err := s.ticketsSvc.RemoveLabel(o, w.ticket, "bug"); return err }),
		"block the ticket":    toggled(func() error { _, err := s.ticketsSvc.AddBlocker(o, w.ticket, w.blocker); return err }, func() error { _, err := s.ticketsSvc.RemoveBlocker(o, w.ticket, w.blocker); return err }),
		"link a pull request": toggled(func() error { return s.ticketsSvc.LinkPR(o, w.ticket, ref) }, func() error { return s.ticketsSvc.UnlinkPR(o, w.ticket, ref) }),
		"link a branch":       toggled(func() error { return s.ticketsSvc.LinkBranch(o, w.ticket, "acme", "app", "fix") }, func() error { return s.ticketsSvc.UnlinkBranch(o, w.ticket, "acme", "app", "fix") }),
		"rename the channel": func() error {
			_, err := s.chatSvc.RenameChannel(o, w.channel, strings.ToLower(fmt.Sprint(title, w.n)))
			return err
		},
		"close the channel":    func() error { _, err := s.chatSvc.SetChannelPrivate(o, w.channel, on, []string{uOwner}); return err },
		"add a member":         func() error { _, err := s.chatSvc.AddChannelMembers(o, w.channel, []string{uWriter}); return err },
		"read the channel":     func() error { return s.chatSvc.MarkRead(o, w.channel, uOwner) },
		"edit the message":     func() error { _, err := s.chatSvc.EditMessage(o, w.note, uOwner, title); return err },
		"react to the message": func() error { _, err := s.chatSvc.React(o, w.note, uOwner, "👍", on); return err },
		"let someone see a doc": func() error {
			return s.accessSvc.SetGrants(o, uOwner, []string{w.doc}, []string{uWriter}, []permissions.Action{permissions.DocsRead}, map[bool]string{true: "allow", false: "fallback"}[on])
		},
	}
	what := evenly(t, "save", slices.Sorted(maps.Keys(saves)))
	return request{what: what, send: saves[what]}
}

// What arrives from outside, each kind named as a failure reads.
const (
	deliveredWebhook = "a GitHub delivery"
	deliveredReport  = "a run's report of the event it handled"
	deliveredCount   = "a tunnel's count of a minute"
	deliveredNotice  = "a notice"
	deliveredMessage = "a message written in T3 Code"
	deliveredGuest   = "an invitation accepted"
)

// delivery draws one thing that arrives from outside under a name of its own.
func (w *twiceWorld) delivery(t *testing.T, rt *rapid.T, what string) request {
	ctx := context.Background()
	key := fmt.Sprintf("%d-%d", w.n, rapid.IntRange(0, 3).Draw(rt, "key"))
	count := rapid.Int64Range(0, 9).Draw(rt, "count")
	text := rapid.SampledFrom([]string{"Done.", "Say hello @u-writer"}).Draw(rt, "text")
	kinds := map[string]func() request{
		deliveredWebhook: func() request {
			return request{what: key, send: func() error {
				rec := httptest.NewRecorder()
				w.hook.ServeHTTP(rec, signedPROpened(t, "shhh", key))
				if rec.Code != http.StatusOK {
					return fmt.Errorf("answered %d", rec.Code)
				}
				return nil
			}}
		},
		deliveredReport: func() request {
			// Two events, so a report of the older one often comes after one of the newer.
			for len(w.recorded) < 2 {
				id := fmt.Sprintf("ev-%d-%d", w.n, len(w.recorded))
				require.NoError(t, w.store.Outbox.Record(ctx, "", eventbus.OutboxEvent{ID: id, Topic: "ticket.updated", Payload: map[string]string{}}))
				w.recorded = append(w.recorded, id)
			}
			at := automations.Cursor{CreatedAt: time.Now().UTC(), ID: evenly(rt, "event", w.recorded)}
			return request{what: at.ID, send: func() error { return w.store.AutomationCursors.Set(ctx, w.automation, at) }}
		},
		deliveredCount: func() request {
			minute := time.Date(2026, 1, 2, 3, w.n%60, 0, 0, time.UTC).AddDate(0, 0, w.n)
			return request{what: minute.String(), send: func() error {
				return w.store.RequestMinutes.Set(ctx, []deploy.RequestAdd{{StackID: w.stack, Minute: minute, Requests: 5 + int64(w.n), Errors: 1}})
			}}
		},
		deliveredNotice: func() request {
			return request{what: key, send: func() error { return w.svc.chatSvc.PostSystemNotice(as(uOwner), w.channel, uOwner, key, text) }}
		},
		deliveredMessage: func() request {
			return request{what: key, send: func() error {
				return w.svc.chatSvc.PostHarnessMessage(as(uOwner), w.channel, uOwner, text, "t3", key, time.Unix(1767323045+count, 0))
			}}
		},
		deliveredGuest: func() request {
			// Half the time the person already has an account, which is refused and leaves the link unused.
			who := rapid.SampledFrom([]string{fmt.Sprintf("u-new-%d", w.n), uPlain}).Draw(rt, "who")
			accepted := w.signedInWith(t, who)
			return request{what: who, send: func() error {
				_, err := w.store.Invitations.Redeem(ctx, accepted, tenancy.InvitationIdentity{ID: who, Provider: string(auth.ProviderGitHub), ProviderUserID: who, Login: who}, time.Now())
				return err
			}}
		},
	}
	r := kinds[what]()
	r.what, r.named = what+" "+r.what, true
	return r
}

// signedInWith is the sign-in a person came back from with the invitation's link in hand.
func (w *twiceWorld) signedInWith(t *testing.T, who string) (accepted string) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	state := newInvitationToken(t)
	accepted = newInvitationToken(t)
	require.NoError(t, w.store.OAuthHandoffs.StartOAuthHandoff(ctx, &auth.OAuthHandoff{ID: uuid.NewString(), InvitationID: w.invitation, OAuthStateHash: state, Provider: auth.ProviderGitHub, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}))
	_, err := w.store.OAuthHandoffs.CompleteOAuthCallback(ctx, state, accepted, auth.OAuthHandoffIdentity{Provider: auth.ProviderGitHub, ProviderUserID: who, Login: who}, now.Add(time.Hour), now)
	require.NoError(t, err)
	return accepted
}

// TestHandledTwice_TheSecondTimeLeavesNothingBehind sends saves and deliveries in any order over the server's own wiring,
// and some of them again: the second time adds, changes and takes away no row, and a refused one never does. A save's
// event still goes out each time, so its outbox row is left aside; a delivery's event is what it is for, so it counts.
func TestHandledTwice_TheSecondTimeLeavesNothingBehind(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	log := watchEffects(t, f.db)
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		w := f.newTwiceWorld(t, n)
		// Two kinds of delivery to a case, so the same one comes more than once, and always a run's reports, which go wrong
		// only when an older one comes again after a newer one.
		kinds := append(rapid.Permutation([]string{deliveredWebhook, deliveredCount, deliveredNotice, deliveredMessage, deliveredGuest}).Draw(rt, "deliveries")[:2:2], deliveredReport)
		var arrived []request
		handle := func(r request, again bool) {
			var aside []string
			if !r.named {
				aside = []string{"outbox"}
			}
			left, refused := log.of(r.send, aside...)
			if (again || refused != nil) && len(left) > 0 {
				rt.Fatalf("%s, again %v, refused %v, left behind:\n%s", r.what, again, refused, strings.Join(left, "\n"))
			}
		}
		for range rapid.IntRange(6, 14).Draw(rt, "requests") {
			switch rapid.SampledFrom([]string{"delivery", "again", "save"}).Draw(rt, "kind") {
			case "save":
				r := w.save(rt)
				handle(r, false)
				handle(r, true)
			case "delivery":
				r := w.delivery(t, rt, rapid.SampledFrom(kinds).Draw(rt, "delivery"))
				handle(r, slices.ContainsFunc(arrived, func(a request) bool { return a.what == r.what }))
				arrived = append(arrived, r)
			case "again":
				if len(arrived) > 0 {
					handle(rapid.SampledFrom(arrived).Draw(rt, "again"), true)
				}
			}
		}
	})
}
