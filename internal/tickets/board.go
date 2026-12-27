package tickets

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// BoardPath is where a public feedback board is served, followed by its address (ADR 0287).
const BoardPath = "/pub/feedback/"

// ReporterKindPublic files a ticket promoted from a feedback board request: a stranger wrote its text (ADR 0287).
const ReporterKindPublic = "public"

// Size caps in characters, and the daily bounds a stranger's writes are counted against inside each write.
const (
	MaxBoardTitle        = 80
	MaxRequestTitle      = 120
	MaxRequestBody       = 2000
	MaxComment           = 1000
	PostsPerClientDay    = 3
	PostsPerBoardDay     = 100
	VotesPerClientDay    = 50
	VotesPerBoardDay     = 1000
	CommentsPerClientDay = 10
	CommentsPerBoardDay  = 300
	// NewBoardKeepDays is how long a new board keeps an archived request and the ids of its visitors, and Min and Max what
	// an Owner may pick; 0 keeps them for good.
	NewBoardKeepDays = 90
	MinBoardKeepDays = 30
	MaxBoardKeepDays = 3650
	// boardPruneEvery is how often what is past its time is looked for.
	boardPruneEvery = time.Hour
	// publicRequests and staffRequests bound one read of a board's list; commentsShown bounds one request's page.
	publicRequests = 100
	staffRequests  = 200
	commentsShown  = 100
)

// RequestState is how far a request has come, as strangers read it: from its ticket's stage, never its column's name.
type RequestState string

const (
	RequestOpen     RequestState = "open"
	RequestPlanned  RequestState = "planned"
	RequestProgress RequestState = "progress"
	RequestShipped  RequestState = "shipped"
)

// RequestStateOf reads a linked ticket's stage; no ticket, or a deleted one, is open.
func RequestStateOf(stage string) RequestState {
	switch stage {
	case "":
		return RequestOpen
	case "backlog":
		return RequestPlanned
	case "done":
		return RequestShipped
	}
	return RequestProgress
}

// Board is a project's feedback board; Site is its address while public, empty while off.
type Board struct {
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	Public    bool   `json:"public"`
	// SignIn lets a visitor sign in with a mailed link; ShipMail mails signed-in visitors when a request of theirs ships.
	SignIn   bool `json:"sign_in"`
	ShipMail bool `json:"ship_mail"`
	// KeepDays is how long an archived request, and what ties an anonymous post to its visitor, is kept; 0 is for good.
	KeepDays  int       `json:"keep_days"`
	URL       string    `json:"url,omitempty"`
	Site      string    `json:"-"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BoardInput is what an Owner saves; a switch left out keeps what the board has, for a client from before it.
type BoardInput struct {
	Title    string `json:"title"`
	Public   bool   `json:"public"`
	SignIn   *bool  `json:"sign_in"`
	ShipMail *bool  `json:"ship_mail"`
	KeepDays *int   `json:"keep_days"`
}

// BoardRequest is one request a visitor posted; Stage is its ticket's stage, read in the same statement.
type BoardRequest struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Body      string       `json:"body"`
	Votes     int          `json:"votes"`
	Comments  int          `json:"comments"`
	State     RequestState `json:"state"`
	TicketID  string       `json:"ticket_id,omitempty"`
	Archived  bool         `json:"archived"`
	CreatedAt time.Time    `json:"created_at"`
	Stage     string       `json:"-"`
}

// BoardComment is a visitor's comment; it carries no author, since no page names a visitor to anyone else.
type BoardComment struct {
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// BoardView is a board's settings and its requests for the team; Board is nil until an Owner saves one.
type BoardView struct {
	Board    *Board         `json:"board"`
	Requests []BoardRequest `json:"requests"`
	// MailReady says whether sign-in and mail on ship can be switched on: the instance's mail is on and its address set.
	MailReady bool `json:"mail_ready"`
}

// PublicBoard is all a stranger reads of a board.
type PublicBoard struct {
	Title    string
	Site     string
	Requests []BoardRequest
}

// PublicRequest is one request's page for a stranger.
type PublicRequest struct {
	Title    string
	Site     string
	Request  BoardRequest
	Comments []BoardComment
}

// NewBoardPost is one stranger write, already validated; Client is the keyed hash of the visitor's network address, or of
// their email address once signed in.
type NewBoardPost struct {
	ID, ProjectID, RequestID, Title, Body, Client string
	At                                            time.Time
}

// BoardRepo persists boards; each stranger write counts its daily bounds inside the write and answers ErrConflict past
// them, so parallel posts cannot pass a cap.
type BoardRepo interface {
	Board(ctx context.Context, projectID string) (*Board, error)
	// BoardBySite reads a public board in a live workspace, ErrNotFound for anything else.
	BoardBySite(ctx context.Context, site string) (*Board, error)
	SaveBoard(ctx context.Context, b *Board, evts ...eventbus.OutboxEvent) error
	BoardRequests(ctx context.Context, projectID string, withArchived bool, limit int) ([]BoardRequest, error)
	BoardRequest(ctx context.Context, projectID, id string) (*BoardRequest, error)
	RequestComments(ctx context.Context, requestID string, limit int) ([]BoardComment, error)
	PostRequest(ctx context.Context, p NewBoardPost, evts ...eventbus.OutboxEvent) error
	// VoteRequest records one vote per client; false when this client had voted already.
	VoteRequest(ctx context.Context, p NewBoardPost, evts ...eventbus.OutboxEvent) (bool, error)
	CommentRequest(ctx context.Context, p NewBoardPost, evts ...eventbus.OutboxEvent) error
	ArchiveRequest(ctx context.Context, projectID, id string, at *time.Time, evts ...eventbus.OutboxEvent) error
	LinkRequest(ctx context.Context, projectID, id, ticketID string, evts ...eventbus.OutboxEvent) error
	// PruneRequests deletes what each board's KeepDays has passed for: archived requests with their votes and comments, and
	// on the rest the id of every visitor who isn't signed in, whose vote stays counted; evt is each such board's event.
	PruneRequests(ctx context.Context, now time.Time, evt func(projectID string) eventbus.OutboxEvent) error
	VisitorRepo
}

// SetBoards wires feedback boards; key keys the hash a visitor's address is stored as, and instanceURL gives a public
// board's full address.
func (s *Service) SetBoards(r BoardRepo, key []byte, instanceURL func(context.Context) (string, error)) {
	s.boards, s.boardKey, s.instanceURL = r, key, instanceURL
}

// FeedbackBoard is a project's board and every request on it, archived ones last, for whoever reads its tickets.
func (s *Service) FeedbackBoard(ctx context.Context, projectID string) (*BoardView, error) {
	if err := s.requireBoards(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	b, err := s.boards.Board(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &BoardView{Requests: []BoardRequest{}, MailReady: s.boardMailOn(ctx)}, nil
	}
	if err != nil {
		return nil, err
	}
	s.withBoardURL(ctx, b)
	reqs, err := s.boards.BoardRequests(ctx, projectID, true, staffRequests)
	if err != nil {
		return nil, err
	}
	return &BoardView{Board: b, Requests: reqs, MailReady: s.boardMailOn(ctx)}, nil
}

// SaveFeedbackBoard saves the title and puts the board in front of strangers or takes it away; switching it on mints a
// new address, so an old link never comes back. Switching sign-in off deletes the addresses of everyone who signed in.
func (s *Service) SaveFeedbackBoard(own identity.OwnDevice, projectID string, in BoardInput) (*Board, error) {
	ctx := own.Context()
	if err := s.requireBoardWriter(ctx, projectID); err != nil {
		return nil, err
	}
	title, err := boardText(in.Title, "title", MaxBoardTitle)
	if err != nil {
		return nil, err
	}
	defer s.savingBoards.Take(projectID)()
	b, err := s.boards.Board(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		b, err = &Board{ProjectID: projectID, KeepDays: NewBoardKeepDays}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.setBoardMail(ctx, b, in); err != nil {
		return nil, err
	}
	if in.KeepDays != nil {
		if d := *in.KeepDays; d != 0 && (d < MinBoardKeepDays || d > MaxBoardKeepDays) {
			return nil, fmt.Errorf("%w: a board keeps what visitors leave %d to %d days, or 0 for good", apperrs.ErrInvalid, MinBoardKeepDays, MaxBoardKeepDays)
		}
		b.KeepDays = *in.KeepDays
	}
	b.Title, b.UpdatedBy, b.UpdatedAt = title, actorOf(ctx), s.now().UTC()
	switch {
	case !in.Public:
		b.Site = ""
	case b.Site == "":
		b.Site = crypto.RandomToken(16)
	}
	evt := s.boardEvent(projectID, "", "board")
	if err := s.boards.SaveBoard(ctx, b, evt); err != nil {
		return nil, err
	}
	s.withBoardURL(ctx, b)
	return b, nil
}

// ArchiveFeedbackRequest takes a request off the public board, or puts it back.
func (s *Service) ArchiveFeedbackRequest(own identity.OwnDevice, projectID, id string, archived bool) error {
	ctx := own.Context()
	if err := s.requireBoardWriter(ctx, projectID); err != nil {
		return err
	}
	var at *time.Time
	change := "restored"
	if archived {
		now := s.now().UTC()
		at, change = &now, "archived"
	}
	return s.boards.ArchiveRequest(ctx, projectID, id, at, s.boardEvent(projectID, id, change))
}

// PromoteFeedbackRequest files a request as a ticket in the board's project; the request then shows the ticket's stage.
// A stranger wrote its text, so the ticket is fenced in prompts and starts no auto play.
func (s *Service) PromoteFeedbackRequest(own identity.OwnDevice, projectID, id string) (*Ticket, error) {
	ctx := own.Context()
	if err := s.requireBoardWriter(ctx, projectID); err != nil {
		return nil, err
	}
	s.feedbackMu.Lock()
	defer s.feedbackMu.Unlock()
	r, err := s.boards.BoardRequest(ctx, projectID, id)
	if err != nil {
		return nil, err
	}
	if r.TicketID != "" {
		return nil, fmt.Errorf("%w: request %s is already a ticket", apperrs.ErrConflict, id)
	}
	// Filed and linked in two writes, so the ticket's id is the request's own: a try that stopped between them is taken up.
	ticketID := ids.From("feedback-request\x00" + id)
	t, err := s.load(ctx, ticketID, permissions.TicketsRead)
	if errors.Is(err, apperrs.ErrNotFound) {
		t, err = s.Create(ctx, projectID, r.Title, r.Body, "", "", CreateOptions{
			ID: ticketID, Reporter: &Reporter{Kind: ReporterKindPublic, Source: "feedback board"}, Quiet: true,
		})
	}
	if err != nil {
		return nil, err
	}
	if err := s.boards.LinkRequest(ctx, projectID, id, t.ID, s.boardEvent(projectID, id, "promoted")); err != nil {
		return nil, err
	}
	return t, nil
}

// PublicFeedbackBoard is what a stranger reads at a board's address: its title and its requests most voted first.
func (s *Service) PublicFeedbackBoard(ctx context.Context, site string) (*PublicBoard, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return nil, err
	}
	reqs, err := s.boards.BoardRequests(ctx, b.ProjectID, false, publicRequests)
	if err != nil {
		return nil, err
	}
	return &PublicBoard{Title: b.Title, Site: site, Requests: reqs}, nil
}

// PublicFeedbackRequest is one request's page; an archived request reads as one that never existed.
func (s *Service) PublicFeedbackRequest(ctx context.Context, site, id string) (*PublicRequest, error) {
	b, r, err := s.publicRequest(ctx, site, id)
	if err != nil {
		return nil, err
	}
	comments, err := s.boards.RequestComments(ctx, r.ID, commentsShown)
	if err != nil {
		return nil, err
	}
	return &PublicRequest{Title: b.Title, Site: site, Request: *r, Comments: comments}, nil
}

// PostFeedbackRequest is a stranger's new request; addr is whom it counts against, as FeedbackCaller names them.
func (s *Service) PostFeedbackRequest(ctx context.Context, site, addr, title, body string) (string, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return "", err
	}
	if title, err = boardText(title, "title", MaxRequestTitle); err != nil {
		return "", err
	}
	body = typedText(body)
	if utf8.RuneCountInString(body) > MaxRequestBody {
		return "", fmt.Errorf("%w: the details are longer than %d characters", apperrs.ErrInvalid, MaxRequestBody)
	}
	if err := checkVisible("details", body); err != nil {
		return "", err
	}
	p := NewBoardPost{ID: ids.New(), ProjectID: b.ProjectID, Title: title, Body: body, Client: s.client(b.ProjectID, addr), At: s.now().UTC()}
	if err := s.boards.PostRequest(ctx, p, s.boardEvent(b.ProjectID, p.ID, "posted")); err != nil {
		return "", err
	}
	return p.ID, nil
}

// VoteFeedbackRequest adds a stranger's vote, once per network address or signed-in email address per request.
func (s *Service) VoteFeedbackRequest(ctx context.Context, site, id, addr string) error {
	b, r, err := s.publicRequest(ctx, site, id)
	if err != nil {
		return err
	}
	p := NewBoardPost{ProjectID: b.ProjectID, RequestID: r.ID, Client: s.client(b.ProjectID, addr), At: s.now().UTC()}
	_, err = s.boards.VoteRequest(ctx, p, s.boardEvent(b.ProjectID, r.ID, "voted"))
	return err
}

// CommentFeedbackRequest adds a stranger's comment to a request.
func (s *Service) CommentFeedbackRequest(ctx context.Context, site, id, addr, body string) error {
	b, r, err := s.publicRequest(ctx, site, id)
	if err != nil {
		return err
	}
	if body, err = boardText(body, "comment", MaxComment); err != nil {
		return err
	}
	p := NewBoardPost{ID: ids.New(), ProjectID: b.ProjectID, RequestID: r.ID, Body: body, Client: s.client(b.ProjectID, addr), At: s.now().UTC()}
	return s.boards.CommentRequest(ctx, p, s.boardEvent(b.ProjectID, r.ID, "commented"))
}

func (s *Service) publicBoard(ctx context.Context, site string) (*Board, error) {
	if s.boards == nil || strings.TrimSpace(site) == "" {
		return nil, apperrs.ErrNotFound
	}
	return s.boards.BoardBySite(ctx, site)
}

func (s *Service) publicRequest(ctx context.Context, site, id string) (*Board, *BoardRequest, error) {
	b, err := s.publicBoard(ctx, site)
	if err != nil {
		return nil, nil, err
	}
	r, err := s.boards.BoardRequest(ctx, b.ProjectID, id)
	if err != nil {
		return nil, nil, err
	}
	if r.Archived {
		return nil, nil, apperrs.ErrNotFound
	}
	return b, r, nil
}

// client keys a visitor's address per board, so the stored value names nobody and cannot be matched across boards.
func (s *Service) client(projectID, addr string) string {
	m := hmac.New(sha256.New, s.boardKey)
	m.Write([]byte(projectID + "\x00" + addr))
	return hex.EncodeToString(m.Sum(nil)[:16])
}

func (s *Service) requireBoards(ctx context.Context, projectID string, action permissions.Action) error {
	if s.boards == nil {
		return fmt.Errorf("%w: feedback boards are not wired", apperrs.ErrNotFound)
	}
	return s.require(ctx, projectID, action)
}

var errBoardOnOwnDevice = fmt.Errorf("%w: a feedback board is changed only by a person signed in to the web or phone app; change it there", apperrs.ErrForbidden)

// requireBoardWriter holds every change to what strangers read, and to their requests, to a person in the web or phone app.
func (s *Service) requireBoardWriter(ctx context.Context, projectID string) error {
	return s.requireBoards(ctx, projectID, permissions.TicketsPublish)
}

func (s *Service) boardEvent(projectID, requestID, change string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFeedbackChanged, Payload: FeedbackChangedEvent{ProjectID: projectID, RequestID: requestID, Change: change}}
}

func (s *Service) withBoardURL(ctx context.Context, b *Board) {
	b.Public, b.URL = b.Site != "", ""
	if !b.Public {
		return
	}
	b.URL = BoardPath + b.Site
	b.URL = s.boardBase(ctx) + b.URL
}

func boardText(raw, what string, maxRunes int) (string, error) {
	v := typedText(raw)
	if v == "" {
		return "", fmt.Errorf("%w: a %s is required", apperrs.ErrInvalid, what)
	}
	if what == "title" && strings.ContainsAny(v, fence.LineBreaks) {
		return "", fmt.Errorf("%w: the title is one line", apperrs.ErrInvalid)
	}
	if utf8.RuneCountInString(v) > maxRunes {
		return "", fmt.Errorf("%w: the %s is longer than %d characters", apperrs.ErrInvalid, what, maxRunes)
	}
	return v, checkVisible(what, v)
}

// typedText is a form field as it was typed: a browser counts a line break as one character and sends it as two.
func typedText(raw string) string {
	return strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
}

// checkVisible refuses what a reader cannot see, as the intake form does: invalid UTF-8, control characters but line
// breaks and tabs, and format characters (zero-width, bidirectional overrides, tags), which a page draws as nothing or
// reorders the text around, so a reader would not see what an agent reading a promoted ticket is told.
func checkVisible(what, text string) error {
	if !utf8.ValidString(text) || strings.ContainsFunc(strings.ReplaceAll(text, "\r", ""), fence.Hidden) {
		return fmt.Errorf("%w: the %s holds an invisible character; remove it and try again", apperrs.ErrInvalid, what)
	}
	return nil
}

func actorOf(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
