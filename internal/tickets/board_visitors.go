package tickets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	netmail "net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// How long a sign-in lasts, and how many links may be mailed a day, counted inside each ask (ADR 0357).
const (
	SignInLinkLife       = 30 * time.Minute
	VisitorSession       = 30 * 24 * time.Hour
	VisitorLife          = 365 * 24 * time.Hour
	SignInsPerClientDay  = 5
	SignInsPerAddressDay = 3
	SignInsPerBoardDay   = 100
	SignInsPerDay        = 300
	// shipMailWrite bounds the write after a send, which goes on when the server is told to stop.
	shipMailWrite = 10 * time.Second
	// shipMailTries is how often a mail the server asks to have later is sent, the waits doubling from shipMailRetry.
	shipMailTries = 10
	shipMailRetry = 5 * time.Minute
	shipMailBatch = 50
	// boardIdle is the loop's longest wait, so what is past its time goes within an hour of it.
	boardIdle = boardPruneEvery
	// linksWaiting bounds the sign-in links not yet handed to the mail server.
	linksWaiting = 20
)

// BoardMailer sends the board's mail through the instance's own; a send while it is off is mail.ErrOff.
type BoardMailer interface {
	Ready(ctx context.Context) bool
	Send(ctx context.Context, m mail.Message) error
}

// BoardVisitor is what a page shows about signing in: whether the board offers it, and the visitor's own address.
type BoardVisitor struct {
	SignIn   bool
	ShipMail bool
	Address  string
}

// SignInAsk is one ask for a link; Asker and Mailbox are keyed hashes of who asked and of the mailbox it is for.
type SignInAsk struct {
	ID, ProjectID, Asker, Mailbox string
	At                            time.Time
}

// ShipMailKey names one queued mail.
type ShipMailKey struct{ RequestID, ProjectID, Client string }

// ShipMail is one mail still to send about a shipped request, its address sealed.
type ShipMail struct {
	ShipMailKey
	Title, BoardTitle, Site, Address string
	Tries                            int
}

// VisitorRepo persists who signed in to a board, and the mail they are owed.
type VisitorRepo interface {
	// AskSignIn counts an ask and says whether its link may be mailed: not past the mailbox's own daily cap, which the
	// asker is never told. Past the asker's, the board's or the instance's it is ErrConflict and counts nothing.
	AskSignIn(ctx context.Context, a SignInAsk) (mailIt bool, err error)
	// SignIn spends the link asked for since and keeps the visitor; ErrNotFound when it was spent or is too old.
	SignIn(ctx context.Context, askID string, since time.Time, projectID, client, address string, at time.Time) error
	// Visitor is a signed-in visitor's sealed address, ErrNotFound once it is gone.
	Visitor(ctx context.Context, projectID, client string) (string, error)
	ForgetVisitor(ctx context.Context, projectID, client string) error
	// QueueShipped marks each request ticketID's stage ships as told, once for good, and with mailOn queues a mail for
	// each visitor who posted or voted on one, on boards that mail.
	QueueShipped(ctx context.Context, ticketID string, mailOn bool, at time.Time) error
	DueShipMails(ctx context.Context, now time.Time, limit int) ([]ShipMailKey, error)
	// ShipMail reads a queued mail as it stands now, ErrNotFound once its visitor, its request or its board no longer
	// wants it sent.
	ShipMail(ctx context.Context, k ShipMailKey) (ShipMail, error)
	DropShipMail(ctx context.Context, requestID, client string) error
	DelayShipMail(ctx context.Context, requestID, client string, next time.Time) error
	DropShipMails(ctx context.Context) error
	// NextShipMail is when the earliest queued mail is due, zero with none.
	NextShipMail(ctx context.Context) (time.Time, error)
	// PruneVisitors deletes visitors not seen since, and links asked for before asked.
	PruneVisitors(ctx context.Context, seen, asked time.Time) error
}

// SetBoardMail wires sign-in links and mail on ship; unset, no board offers either.
func (s *Service) SetBoardMail(m BoardMailer) {
	s.boardMail, s.boardLinks = m, make(chan mail.Message, linksWaiting)
}

// boardMailOn says whether a board could mail now: the instance's mail is on and its address, which every link needs, is
// set. A link never takes its host from the request, which a stranger writes.
func (s *Service) boardMailOn(ctx context.Context) bool {
	return s.boardMail != nil && s.boardMail.Ready(ctx) && s.boardBase(ctx) != ""
}

func (s *Service) boardBase(ctx context.Context) string {
	if s.instanceURL == nil {
		return ""
	}
	base, err := s.instanceURL(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimRight(base, "/")
}

// SecureBoardCookies says whether visitors reach the instance over https, and yes when its address cannot be read: a cookie the
// browser drops on plain http costs one more sign-in, one sent in the clear cannot be taken back.
func (s *Service) SecureBoardCookies(ctx context.Context) bool {
	if s.instanceURL == nil {
		return false
	}
	base, err := s.instanceURL(ctx)
	return err != nil || strings.HasPrefix(strings.ToLower(base), "https://")
}

// setBoardMail applies the two switches an Owner sends, a client from before them keeping what the board has. Only
// switching one on needs mail to be on, so a title still saves while it is off.
func (s *Service) setBoardMail(ctx context.Context, b *Board, in BoardInput) error {
	signIn, shipMail := b.SignIn, b.ShipMail
	if in.SignIn != nil {
		signIn = *in.SignIn
	}
	if in.ShipMail != nil {
		shipMail = *in.ShipMail
	}
	if !signIn && in.ShipMail == nil {
		shipMail = false
	}
	if shipMail && !signIn {
		return fmt.Errorf("%w: mail on ship goes to visitors who signed in, so switch sign-in on with it", apperrs.ErrInvalid)
	}
	if (signIn && !b.SignIn || shipMail && !b.ShipMail) && !s.boardMailOn(ctx) {
		return fmt.Errorf("%w: set the instance's address and turn its mail on first, under Settings, Connectors, Email", apperrs.ErrInvalid)
	}
	b.SignIn, b.ShipMail = signIn, shipMail
	return nil
}

// visitorToken is what a link or a cookie carries, sealed with the instance key. Use keeps one kind from serving as another.
type visitorToken struct {
	Use       string    `json:"use"`
	ProjectID string    `json:"project_id"`
	Client    string    `json:"client"`
	AskID     string    `json:"ask_id,omitempty"`
	Address   string    `json:"address,omitempty"`
	Until     time.Time `json:"until,omitzero"`
}

const (
	useSignIn  = "sign-in"
	useSession = "session"
	useStop    = "stop"
)

func (s *Service) visitorKey() []byte {
	return crypto.DeriveKey("feedback board visitors\x00" + string(s.boardKey))
}

func (s *Service) seal(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return crypto.Encrypt(s.visitorKey(), raw)
}

// open reads a token made for use, ErrNotFound for any other text, one of another use, or one past its time.
func (s *Service) open(raw, use string) (visitorToken, error) {
	var t visitorToken
	plain, err := crypto.Decrypt(s.visitorKey(), raw)
	if err != nil || json.Unmarshal(plain, &t) != nil || t.Use != use || (!t.Until.IsZero() && s.now().After(t.Until)) {
		return visitorToken{}, apperrs.ErrNotFound
	}
	return t, nil
}

type sealedAddress struct {
	Address string `json:"address"`
}

func (s *Service) openAddress(sealed string) (string, error) {
	var a sealedAddress
	plain, err := crypto.Decrypt(s.visitorKey(), sealed)
	if err != nil {
		return "", err
	}
	err = json.Unmarshal(plain, &a)
	return a.Address, err
}

// signedIn is how client counts a signed-in visitor: by email address, whatever network they are on.
func signedIn(address string) string { return "mail:" + address }

// AskFeedbackSignIn mails a one-use sign-in link to address. Nothing keeps the address: the link carries it, sealed.
// The answer is the same for every address, one past its own limit too, and a mail that fails is told to the instance's
// admins, not the stranger.
func (s *Service) AskFeedbackSignIn(ctx context.Context, site, addr, address string) error {
	b, err := s.signInBoard(ctx, site)
	if err != nil {
		return err
	}
	if !s.boardMailOn(ctx) {
		return fmt.Errorf("%w: this board can't mail a link right now; you can still post without signing in", apperrs.ErrInvalid)
	}
	parsed, err := netmail.ParseAddress(strings.TrimSpace(address))
	if err != nil || len(parsed.Address) > 254 || parsed.Name != "" || checkVisible("address", parsed.Address) != nil {
		return fmt.Errorf("%w: that is not an email address", apperrs.ErrInvalid)
	}
	address = strings.ToLower(parsed.Address)
	now := s.now().UTC()
	ask := SignInAsk{ID: ids.New(), ProjectID: b.ProjectID, Asker: s.client(b.ProjectID, addr), Mailbox: s.client(b.ProjectID, "mailbox:"+mailbox(address)), At: now}
	token, err := s.seal(visitorToken{Use: useSignIn, ProjectID: b.ProjectID, Client: s.client(b.ProjectID, signedIn(address)), AskID: ask.ID, Address: address, Until: now.Add(SignInLinkLife)})
	if err != nil {
		return err
	}
	m := mail.Message{To: address, Kind: "feedback_sign_in", Subject: "Sign in to " + b.Title,
		Text: fmt.Sprintf("Open this link to sign in to the feedback board %s. It works once, for %d minutes:\n\n%s\n\nIf you didn't ask for it, ignore this mail: nothing is stored until the link is used.\n",
			b.Title, int(SignInLinkLife.Minutes()), s.boardBase(ctx)+BoardPath+site+"/sign-in?t="+url.QueryEscape(token))}
	return s.queueLink(ctx, ask, m)
}

// queueLink counts the ask and hands its mail to RunBoardLinks. Only asks add to the queue and one at a time, so room
// seen here is still there after the count, and an ask a full queue turns away counts nothing.
func (s *Service) queueLink(ctx context.Context, ask SignInAsk, m mail.Message) error {
	s.boardLinkMu.Lock()
	defer s.boardLinkMu.Unlock()
	if len(s.boardLinks) == cap(s.boardLinks) {
		return fmt.Errorf("%w: too many links are on their way", apperrs.ErrConflict)
	}
	mailIt, err := s.boards.AskSignIn(ctx, ask)
	if err != nil || !mailIt {
		return err
	}
	s.boardLinks <- m
	return nil
}

// mailbox is address without a +tag, so one inbox can't be sent a day's links for each tag. Only the limit on links
// reads it: some providers give a + no meaning, so a visitor is still their whole address.
func mailbox(address string) string {
	at := strings.LastIndex(address, "@")
	name, _, _ := strings.Cut(address[:at], "+")
	if name == "" {
		return address
	}
	return name + address[at:]
}

// signInBoard is a public board that takes sign-ins; any other reads as one that never existed.
func (s *Service) signInBoard(ctx context.Context, site string) (*Board, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return nil, err
	}
	if !b.SignIn {
		return nil, apperrs.ErrNotFound
	}
	return b, nil
}

// FeedbackSignInLink is the board's title and the address a mailed link signs in as, for its page to ask before it does:
// a mail scanner that opens the link spends nothing.
func (s *Service) FeedbackSignInLink(ctx context.Context, site, token string) (title, address string, err error) {
	b, err := s.signInBoard(ctx, site)
	if err != nil {
		return "", "", err
	}
	t, err := s.open(token, useSignIn)
	if err != nil || t.ProjectID != b.ProjectID {
		return "", "", errSpentLink
	}
	return b.Title, t.Address, nil
}

var errSpentLink = fmt.Errorf("%w: this sign-in link was used or is too old; ask for a new one on the board", apperrs.ErrInvalid)

// SignInToFeedbackBoard spends a mailed link, keeps the visitor's address sealed, and returns the session their cookie holds.
func (s *Service) SignInToFeedbackBoard(ctx context.Context, site, token string) (string, error) {
	b, err := s.signInBoard(ctx, site)
	if err != nil {
		return "", err
	}
	t, err := s.open(token, useSignIn)
	if err != nil || t.ProjectID != b.ProjectID {
		return "", errSpentLink
	}
	sealed, err := s.seal(sealedAddress{Address: t.Address})
	if err != nil {
		return "", err
	}
	now := s.now().UTC()
	err = s.boards.SignIn(ctx, t.AskID, now.Add(-SignInLinkLife), t.ProjectID, t.Client, sealed, now)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", errSpentLink
	}
	if err != nil {
		return "", err
	}
	return s.seal(visitorToken{Use: useSession, ProjectID: t.ProjectID, Client: t.Client, Until: now.Add(VisitorSession)})
}

// visitor is the signed-in visitor a session names on the board, "" for nobody: a session past its time, of another
// board, or whose address is gone signs nobody in.
func (s *Service) visitor(ctx context.Context, b *Board, session string) (client, address string, err error) {
	if session == "" || !b.SignIn {
		return "", "", nil
	}
	t, err := s.open(session, useSession)
	if err != nil || t.ProjectID != b.ProjectID {
		return "", "", nil
	}
	sealed, err := s.boards.Visitor(ctx, b.ProjectID, t.Client)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	address, err = s.openAddress(sealed)
	return t.Client, address, err
}

// FeedbackVisitor is what the board's pages show a visitor about signing in.
func (s *Service) FeedbackVisitor(ctx context.Context, site, session string) (BoardVisitor, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return BoardVisitor{}, err
	}
	_, address, err := s.visitor(ctx, b, session)
	return BoardVisitor{SignIn: b.SignIn && s.boardMailOn(ctx), ShipMail: b.ShipMail, Address: address}, err
}

// FeedbackCaller is whom a write counts against: the email address of a signed-in visitor, else their network address.
func (s *Service) FeedbackCaller(ctx context.Context, site, addr, session string) (string, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return "", err
	}
	_, address, err := s.visitor(ctx, b, session)
	if err != nil || address == "" {
		return addr, err
	}
	return signedIn(address), nil
}

// ForgetFeedbackVisitor deletes the signed-in visitor's address and any mail queued to it; their votes stay counted.
func (s *Service) ForgetFeedbackVisitor(ctx context.Context, site, session string) error {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return err
	}
	client, _, err := s.visitor(ctx, b, session)
	if err != nil || client == "" {
		return err
	}
	return s.boards.ForgetVisitor(ctx, b.ProjectID, client)
}

// StopFeedbackMail forgets the visitor an unsubscribe link names. It works on a board since switched off or moved to
// another address, and again after it worked.
func (s *Service) StopFeedbackMail(ctx context.Context, token string) error {
	if s.boards == nil {
		return apperrs.ErrNotFound
	}
	t, err := s.open(token, useStop)
	if err != nil {
		return err
	}
	return s.boards.ForgetVisitor(ctx, t.ProjectID, t.Client)
}

// HandleTicketShipped consumes ticket.status_changed and ticket.merged: a request whose ticket is now in a done stage
// owes everyone who posted or voted on it signed in one mail, while the board and the instance mail. One that ships while
// they don't is marked as told, so it never goes out later as news.
func (s *Service) HandleTicketShipped(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		Ticket struct {
			ID string `json:"id"`
		} `json:"ticket"`
		IntoID string `json:"into_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if s.boards == nil {
		return nil
	}
	if p.IntoID == "" {
		p.IntoID = p.Ticket.ID
	}
	return s.boards.QueueShipped(ctx, p.IntoID, s.boardMailOn(ctx), s.now().UTC())
}

// RunBoardLinks hands sign-in links to the mail server until ctx ends, off the public request that asked, which holds
// one of the few places strangers share. A restart drops the ones waiting; their visitors ask again.
func (s *Service) RunBoardLinks(ctx context.Context, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-s.boardLinks:
			// The error can quote the visitor's address, so the log only points at where the mail domain keeps it without one.
			if err := s.boardMail.Send(ctx, m); err != nil {
				logger.WarnContext(ctx, "feedback board sign-in link not sent; the Email connector shows why")
			}
		}
	}
}

// RunBoardMail mails about shipped requests and lets go of what boards and visitors are past their time for, until ctx ends.
func (s *Service) RunBoardMail(ctx context.Context, commits func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := commits()
		wait, err := s.SendShipMail(ctx)
		if err != nil {
			logger.ErrorContext(ctx, "send feedback board mail", "error", err)
			wait = shipMailRetry
		}
		if !wake.Sleep(ctx, wait, committed) {
			return
		}
	}
}

// SendShipMail sends what is due and returns how long until more is. Mail switched off drops what is queued: turned on
// again months later, it must not tell people about old news.
func (s *Service) SendShipMail(ctx context.Context) (time.Duration, error) {
	now := s.now().UTC()
	if err := s.boards.PruneVisitors(ctx, now.Add(-VisitorLife), now.Add(-24*time.Hour)); err != nil {
		return 0, err
	}
	if now.Sub(s.boardsPruned) >= boardPruneEvery {
		expired := func(projectID string) eventbus.OutboxEvent { return s.boardEvent(projectID, "", "expired") }
		if err := s.boards.PruneRequests(ctx, now, expired); err != nil {
			return 0, err
		}
		s.boardsPruned = now
	}
	due, err := s.boards.DueShipMails(ctx, now, shipMailBatch)
	if err != nil {
		return 0, err
	}
	if len(due) > 0 && !s.boardMailOn(ctx) {
		return boardIdle, s.boards.DropShipMails(ctx)
	}
	for _, k := range due {
		// Told to stop, the rest wait for the next start.
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if err := s.sendShipMail(ctx, k, now); err != nil {
			return 0, err
		}
	}
	if len(due) == shipMailBatch {
		return 0, nil
	}
	next, err := s.boards.NextShipMail(ctx)
	if err != nil || next.IsZero() {
		return boardIdle, err
	}
	return min(max(next.Sub(now), 0), boardIdle), nil
}

// sendShipMail sends one mail and takes it off the queue once it went or never will; one the server wants later waits,
// and a server that can't be used fails the pass, for every other mail would fail too. The mail is read just before it
// goes, so one stopped, archived or switched off since it was queued is dropped.
func (s *Service) sendShipMail(ctx context.Context, k ShipMailKey, now time.Time) error {
	m, err := s.boards.ShipMail(ctx, k)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.boards.DropShipMail(ctx, k.RequestID, k.Client)
	}
	if err != nil {
		return err
	}
	address, err := s.openAddress(m.Address)
	if err != nil {
		return s.boards.ForgetVisitor(ctx, m.ProjectID, m.Client)
	}
	stop, err := s.seal(visitorToken{Use: useStop, ProjectID: m.ProjectID, Client: m.Client})
	if err != nil {
		return err
	}
	base := s.boardBase(ctx) + BoardPath
	stop = base + "unsubscribe?t=" + url.QueryEscape(stop)
	text := fmt.Sprintf("A request you posted or voted on at %s has shipped:\n\n%s\n\n%s\n", m.BoardTitle, m.Title, base+m.Site+"/r/"+m.RequestID)
	err = s.boardMail.Send(ctx, mail.Message{To: address, Kind: "feedback_shipped", ID: shipMailID(k), Subject: "Shipped: " + m.Title, Unsubscribe: stop,
		Text: text + "\nStop these mails and delete your address from the board:\n" + stop + "\n"})
	// The mail may be gone, so what became of it is written down even as the server stops.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shipMailWrite)
	defer cancel()
	var undelivered *mail.Undelivered
	if errors.As(err, &undelivered) && !undelivered.Final && m.Tries+1 < shipMailTries {
		return s.boards.DelayShipMail(ctx, m.RequestID, m.Client, now.Add(shipMailRetry<<m.Tries))
	}
	if err != nil && undelivered == nil {
		return err
	}
	return s.boards.DropShipMail(ctx, m.RequestID, m.Client)
}

// shipMailID is the mail's Message-ID, the same each time this request is mailed to this visitor, so a mail client can
// tell a copy a killed server sent twice. It is a hash of both, since the mail events carry it.
func shipMailID(k ShipMailKey) string {
	return "feedback_shipped." + crypto.Digest(k.RequestID + "\x00" + k.Client)[:24]
}
