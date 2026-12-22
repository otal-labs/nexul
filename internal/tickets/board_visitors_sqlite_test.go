package tickets_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/publicweb"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// outbox is the instance's mail: off, or taking each mail, or failing with err.
type outbox struct {
	off  bool
	err  error
	sent chan mail.Message
}

func (o *outbox) Ready(context.Context) bool { return !o.off }
func (o *outbox) Send(_ context.Context, m mail.Message) error {
	if o.off {
		return mail.ErrOff
	}
	if o.err == nil {
		o.sent <- m
	}
	return o.err
}

func (o *outbox) next(t *testing.T) mail.Message {
	t.Helper()
	select {
	case m := <-o.sent:
		return m
	case <-t.Context().Done():
		t.Fatal("no mail came")
		return mail.Message{}
	}
}

type mailedBoard struct {
	svc  *tickets.Service
	db   *sql.DB
	mail *outbox
	site string
	h    http.Handler
}

func newMailedBoard(t *testing.T) mailedBoard {
	t.Helper()
	db := migrated.DB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	b := mailedBoard{svc: tickets.NewService(s.Tickets, s.Statuses, nil), db: db, mail: &outbox{sent: make(chan mail.Message, 100)}}
	b.svc.SetGate(openGate{})
	b.svc.SetMerges(s.Tickets)
	b.svc.SetBoards(s.FeedbackBoards, []byte("board key"), func(context.Context) (string, error) { return "https://nexul.example.com/", nil })
	b.svc.SetBoardMail(b.mail)
	b.site = b.save(t, true, true).URL[len("https://nexul.example.com"+tickets.BoardPath):]
	b.h = tickets.NewBoardHandler(b.svc, publicweb.NewGate(), slog.New(slog.DiscardHandler)).Routes()
	go b.svc.RunBoardLinks(t.Context(), slog.New(slog.DiscardHandler))
	return b
}

func (b mailedBoard) save(t *testing.T, signIn, shipMail bool) *tickets.Board {
	t.Helper()
	out, err := b.svc.SaveFeedbackBoard(identitytest.OwnDevice(person()), "project-general", tickets.BoardInput{Title: "Acme ideas", Public: true, SignIn: &signIn, ShipMail: &shipMail})
	require.NoError(t, err)
	return out
}

func (b mailedBoard) count(t *testing.T, query string, args ...any) (n int) {
	t.Helper()
	require.NoError(t, b.db.QueryRowContext(t.Context(), query, args...).Scan(&n))
	return n
}

// post sends a form as a browser at ip holding cookie does, and returns the answer.
func (b mailedBoard) post(path, ip string, cookie *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = ip + ":1234"
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	return rec
}

func (b mailedBoard) get(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.RemoteAddr = "198.51.100.99:1"
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	return rec
}

var mailedLink = regexp.MustCompile(`https://nexul\.example\.com(/pub/feedback/\S+)`)

func linkIn(t *testing.T, text string) *url.URL {
	t.Helper()
	m := mailedLink.FindAllStringSubmatch(text, -1)
	require.NotEmpty(t, m, text)
	u, err := url.Parse(m[len(m)-1][1])
	require.NoError(t, err)
	return u
}

// signIn walks the mailed link and returns the visitor's cookie.
func (b mailedBoard) signIn(t *testing.T, address, ip string) *http.Cookie {
	t.Helper()
	require.Equal(t, http.StatusSeeOther, b.post(tickets.BoardPath+b.site+"/sign-in", ip, nil, url.Values{"email": {address}}).Code)
	token := linkIn(t, b.mail.next(t).Text).Query().Get("t")
	rec := b.post(tickets.BoardPath+b.site+"/session", ip, nil, url.Values{"t": {token}})
	require.Equal(t, http.StatusSeeOther, rec.Code, rec.Body.String())
	require.Len(t, rec.Result().Cookies(), 1)
	return rec.Result().Cookies()[0]
}

func TestBoardSignIn_IsOffUntilAnOwnerSwitchesItOnWhereMailIsOn(t *testing.T) {
	b := newMailedBoard(t)
	on, off := true, false
	save := func(in tickets.BoardInput) (*tickets.Board, error) {
		in.Title, in.Public = "Acme ideas", true
		return b.svc.SaveFeedbackBoard(identitytest.OwnDevice(person()), "project-general", in)
	}
	_, err := save(tickets.BoardInput{SignIn: &off, ShipMail: &on})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "mail on ship has nobody to go to without sign-in")
	b.save(t, false, false)
	assert.Equal(t, http.StatusNotFound, b.post(tickets.BoardPath+b.site+"/sign-in", "203.0.113.7", nil, url.Values{"email": {"bob@example.com"}}).Code)
	assert.NotContains(t, b.get(tickets.BoardPath+b.site, nil).Body.String(), "Mail me a link")

	b.mail.off = true
	_, err = save(tickets.BoardInput{SignIn: &on})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	b.mail.off = false
	b.save(t, true, true)
	b.mail.off = true
	kept, err := save(tickets.BoardInput{})
	require.NoError(t, err, "a title saves while mail is off, from a client that sends neither switch")
	assert.True(t, kept.SignIn && kept.ShipMail)
	assert.NotContains(t, b.get(tickets.BoardPath+b.site, nil).Body.String(), "Mail me a link", "no form that can't work")
	assert.Equal(t, http.StatusBadRequest, b.post(tickets.BoardPath+b.site+"/sign-in", "203.0.113.7", nil, url.Values{"email": {"bob@example.com"}}).Code)
}

// TestBoardSignIn_AMailedLinkSignsInOnceAndStoresTheAddressOnlyThen walks a link from the form to the vote.
func TestBoardSignIn_AMailedLinkSignsInOnceAndStoresTheAddressOnlyThen(t *testing.T) {
	b := newMailedBoard(t)
	board := tickets.BoardPath + b.site
	for _, bad := range []string{"", "bob", "Bob <bob@example.com>", "bob@example.com\u200b", strings.Repeat("a", 250) + "@example.com"} {
		assert.Equal(t, http.StatusBadRequest, b.post(board+"/sign-in", "203.0.113.9", nil, url.Values{"email": {bad}}).Code, bad)
	}

	require.Equal(t, http.StatusSeeOther, b.post(board+"/sign-in", "203.0.113.7", nil, url.Values{"email": {" Bob@Example.com "}}).Code)
	m := b.mail.next(t)
	assert.Equal(t, "bob@example.com", m.To)
	assert.Zero(t, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`), "asking stores no address")
	link := linkIn(t, m.Text)
	token := link.Query().Get("t")
	page := b.get(link.String(), nil)
	assert.Contains(t, page.Body.String(), "As bob@example.com.")
	assert.Zero(t, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`), "a scanner that opens the link signs nobody in")

	rec := b.post(board+"/session", "203.0.113.7", nil, url.Values{"t": {token}})
	require.Equal(t, http.StatusSeeOther, rec.Code)
	cookie := rec.Result().Cookies()[0]
	assert.True(t, cookie.HttpOnly && cookie.Secure && cookie.SameSite == http.SameSiteLaxMode)
	assert.Equal(t, board, cookie.Path)
	assert.Equal(t, http.StatusBadRequest, b.post(board+"/session", "203.0.113.7", nil, url.Values{"t": {token}}).Code, "a link works once")
	assert.Equal(t, http.StatusBadRequest, b.post(board+"/session", "203.0.113.7", nil, url.Values{"t": {cookie.Value}}).Code, "a session is no link")
	var stored string
	require.NoError(t, b.db.QueryRow(`SELECT address || client FROM feedback_visitors`).Scan(&stored))
	assert.NotContains(t, stored, "bob")
	assert.Contains(t, b.get(board, cookie).Body.String(), "Signed in as bob@example.com")
	assert.NotContains(t, b.get(board, nil).Body.String(), "bob@example.com", "nobody else is shown the address")
	view, err := b.svc.FeedbackBoard(person(), "project-general")
	require.NoError(t, err)
	raw, err := json.Marshal(view)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "bob", "the team's own view names no visitor")

	id, err := b.svc.PostFeedbackRequest(t.Context(), b.site, "198.51.100.1", "Dark mode", "")
	require.NoError(t, err)
	vote := func(ip string, c *http.Cookie) {
		require.Equal(t, http.StatusSeeOther, b.post(board+"/r/"+id+"/vote", ip, c, nil).Code)
	}
	vote("203.0.113.7", cookie)
	vote("198.51.100.77", cookie)
	assert.Equal(t, 1, b.count(t, `SELECT votes FROM feedback_requests`), "one vote for the address, whatever the network")
	vote("203.0.113.7", b.signIn(t, "carol@example.com", "203.0.113.8"))
	vote("203.0.113.7", nil)
	assert.Equal(t, 3, b.count(t, `SELECT votes FROM feedback_requests`), "another address and an anonymous visitor on the same network each count")

	require.Equal(t, http.StatusSeeOther, b.post(board+"/forget", "203.0.113.7", cookie, nil).Code)
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`))
	assert.NotContains(t, b.get(board, cookie).Body.String(), "Signed in", "a kept cookie signs nobody in once the address is gone")
	b.save(t, false, false)
	assert.Zero(t, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`), "switching sign-in off deletes every address")
}

func TestBoardSignIn_LinksAreBoundedPerAskerAndPerAddress(t *testing.T) {
	b := newMailedBoard(t)
	for i := range tickets.SignInsPerAddressDay {
		require.NoError(t, b.svc.AskFeedbackSignIn(t.Context(), b.site, "203.0.113."+string(rune('1'+i)), "bob@example.com"))
		b.mail.next(t)
	}
	require.ErrorIs(t, b.svc.AskFeedbackSignIn(t.Context(), b.site, "203.0.113.9", "BOB@example.com"), apperrs.ErrConflict, "a stranger can't fill someone's inbox")
	for i := range tickets.SignInsPerClientDay {
		require.NoError(t, b.svc.AskFeedbackSignIn(t.Context(), b.site, "198.51.100.1", string(rune('a'+i))+"@example.com"))
		b.mail.next(t)
	}
	require.ErrorIs(t, b.svc.AskFeedbackSignIn(t.Context(), b.site, "198.51.100.1", "z@example.com"), apperrs.ErrConflict)
}

// TestBoardShipMail_TellsEachSignedInVisitorOnce: a poster and a voter hear once that their request shipped, an anonymous
// voter and one who asked to be forgotten don't, and the mail's link stops the next.
func TestBoardShipMail_TellsEachSignedInVisitorOnce(t *testing.T) {
	b := newMailedBoard(t)
	board := tickets.BoardPath + b.site
	bob, carol, dan := b.signIn(t, "bob@example.com", "203.0.113.1"), b.signIn(t, "carol@example.com", "203.0.113.2"), b.signIn(t, "dan@example.com", "203.0.113.3")
	rec := b.post(board, "203.0.113.1", bob, url.Values{"title": {"Dark mode"}})
	id := rec.Header().Get("Location")[len(board+"/r/"):]
	for _, c := range []*http.Cookie{carol, dan, nil} {
		require.Equal(t, http.StatusSeeOther, b.post(board+"/r/"+id+"/vote", "198.51.100.1", c, nil).Code)
	}
	require.Equal(t, http.StatusSeeOther, b.post(board+"/forget", "203.0.113.3", dan, nil).Code)
	tk, err := b.svc.PromoteFeedbackRequest(identitytest.OwnDevice(person()), "project-general", id)
	require.NoError(t, err)
	move := func(status string) {
		_, err := b.db.Exec(`UPDATE tickets SET status = ? WHERE id = ?`, status, tk.ID)
		require.NoError(t, err)
		raw, err := json.Marshal(map[string]any{"ticket": map[string]string{"id": tk.ID}})
		require.NoError(t, err)
		require.NoError(t, b.svc.HandleTicketShipped(t.Context(), eventbus.Event{Topic: tickets.TopicStatusChanged, Payload: raw}))
	}
	send := func() time.Duration {
		wait, err := b.svc.SendShipMail(t.Context())
		require.NoError(t, err)
		return wait
	}

	move("in_progress")
	send()
	assert.Empty(t, b.mail.sent, "nothing shipped yet")
	move("done")
	send()
	require.Len(t, b.mail.sent, 2)
	first, second := b.mail.next(t), b.mail.next(t)
	assert.ElementsMatch(t, []string{"bob@example.com", "carol@example.com"}, []string{first.To, second.To})
	assert.Equal(t, "Shipped: Dark mode", first.Subject)
	move("in_progress")
	move("done")
	assert.Equal(t, 24*time.Hour, send())
	assert.Empty(t, b.mail.sent, "one mail, however often the ticket is done")

	stop := linkIn(t, first.Text)
	assert.Equal(t, "https://nexul.example.com"+stop.String(), first.Unsubscribe)
	assert.Contains(t, b.get(stop.String(), nil).Body.String(), "Stop these mails?")
	assert.Equal(t, 2, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`), "opening the link changes nothing")
	require.Equal(t, http.StatusSeeOther, b.post(tickets.BoardPath+"unsubscribe", "203.0.113.1", nil, url.Values{"t": {stop.Query().Get("t")}}).Code)
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`))
	assert.Equal(t, http.StatusNotFound, b.post(tickets.BoardPath+"unsubscribe", "203.0.113.1", nil, url.Values{"t": {bob.Value}}).Code, "a session is no unsubscribe link")
}

func TestBoardShipMail_WaitsForAServerAndDropsWhatMailOffLeavesBehind(t *testing.T) {
	b := newMailedBoard(t)
	b.signIn(t, "bob@example.com", "203.0.113.1")
	queue := func() {
		_, err := b.db.Exec(`INSERT OR IGNORE INTO feedback_requests (id, project_id, title, body, client, created_at) VALUES ('r-1', 'project-general', 'Dark mode', '', 'x', 1);
			INSERT INTO feedback_ship_mails (request_id, project_id, client, next_at) SELECT 'r-1', project_id, client, 1 FROM feedback_visitors`)
		require.NoError(t, err)
	}
	left := func() int { return b.count(t, `SELECT COUNT(*) FROM feedback_ship_mails`) }

	queue()
	b.mail.err = errors.New("connection refused")
	_, err := b.svc.SendShipMail(t.Context())
	require.Error(t, err, "a server that can't be used is tried again with nothing given up")
	assert.Equal(t, 1, left())
	b.mail.err = &mail.Undelivered{}
	wait, err := b.svc.SendShipMail(t.Context())
	require.NoError(t, err)
	assert.Positive(t, wait)
	assert.LessOrEqual(t, wait, 5*time.Minute)
	assert.Equal(t, 1, b.count(t, `SELECT tries FROM feedback_ship_mails`))
	_, err = b.db.Exec(`UPDATE feedback_ship_mails SET next_at = 1`)
	require.NoError(t, err)
	b.mail.err = &mail.Undelivered{Final: true}
	_, err = b.svc.SendShipMail(t.Context())
	require.NoError(t, err)
	assert.Zero(t, left(), "a refusal for good is not sent again")

	queue()
	b.mail.off = true
	_, err = b.svc.SendShipMail(t.Context())
	require.NoError(t, err)
	assert.Zero(t, left(), "mail switched on again must not tell old news")

	_, err = b.db.Exec(`UPDATE feedback_visitors SET seen_at = ?`, time.Now().Add(-tickets.VisitorLife-time.Hour).Unix())
	require.NoError(t, err)
	_, err = b.svc.SendShipMail(t.Context())
	require.NoError(t, err)
	assert.Zero(t, b.count(t, `SELECT COUNT(*) FROM feedback_visitors`), "an address goes a year after its last sign-in, mail on or off")
}
