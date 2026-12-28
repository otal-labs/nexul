package toolservers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

const (
	// callTimeout holds one call under the minute the strictest harness gives a tool, so a run hears why rather than
	// losing its connection.
	callTimeout  = 50 * time.Second
	checkTimeout = 20 * time.Second
	// recheckEvery is how old a server's tool list may be before a call reads it again.
	recheckEvery = 5 * time.Minute
	// recheckAfterFailure is how long a server whose list could not be read is left alone, so calls in a loop do not have
	// it read again and again.
	recheckAfterFailure = time.Minute
	// maxArguments and maxAnswer bound what goes out and what an agent reads.
	maxArguments = 256 << 10
	maxAnswer    = 100_000
	// maxAtOnce bounds the sessions open with one server, so a hanging one cannot hold every connection, and maxInAll those
	// with every server, since each may hold what one is allowed to bring back.
	maxAtOnce = 4
	maxInAll  = 16
	// maxPerWorkspace leaves room for the others beside a workspace whose servers all hang.
	maxPerWorkspace = 8
)

// Failure is a server that could not be used, in words safe for an agent and a person: never an address or a key.
type Failure struct {
	Why string
	// Unauthorized is a key the server refused.
	Unauthorized bool
	// TooMuch is an answer past what Nexul reads.
	TooMuch bool
	// MovedTo is the authorization server named now, when a typed secret was given for another.
	MovedTo string
	// SignedOut is a sign-in the server ended.
	SignedOut bool
}

func (f *Failure) Error() string { return f.Why }

// RunTool is one outside tool as a run is offered it.
type RunTool struct {
	Name        string
	Title       string
	Description string
	InputSchema json.RawMessage
}

// RunTools is the outside tools a run may call, from what is stored: a server that is down cannot slow the list or
// Nexul's own tools.
func (s *Service) RunTools(ctx context.Context, trailID string) ([]RunTool, error) {
	servers, err := s.repo.ListOfRun(ctx, trailID)
	if err != nil {
		return nil, err
	}
	var out []RunTool
	for _, srv := range servers {
		if srv.signInProblem() != "" {
			continue
		}
		for _, t := range srv.Tools {
			if !t.Usable() {
				continue
			}
			out = append(out, RunTool{Name: srv.AgentName(t.Name), Title: t.Seen.Title, InputSchema: t.Seen.InputSchema,
				Description: "From the outside MCP server " + srv.Name + ", not from Nexul. " + t.Seen.Description})
		}
	}
	return out, nil
}

// CallTool passes one call of a run on with the server's credential. It checks the run, its play and the server afresh,
// so a switch-off or an untick meets the next call. Every error but a stored one's is a sentinel the agent reads.
func (s *Service) CallTool(ctx context.Context, trailID, agentName string, args json.RawMessage) (server string, answer Answer, err error) {
	servers, err := s.repo.ListOfRun(ctx, trailID)
	if err != nil {
		return "", Answer{}, err
	}
	srv, tool := find(servers, agentName)
	if srv == nil {
		return "", Answer{}, fmt.Errorf("%w: %s is not a tool this run may use now: its server was switched off, removed or unticked, or the tool was left out", apperrs.ErrForbidden, agentName)
	}
	start := s.now()
	outcome := OutcomeRefused
	defer func() {
		// Recorded whatever became of the request, which may have given up waiting.
		c := Call{Server: srv.Name, Tool: tool, Outcome: outcome, DurationMS: s.now().Sub(start).Milliseconds(), At: start.UTC()}
		if err := s.repo.RecordCall(context.WithoutCancel(ctx), trailID, c); err != nil {
			logging.FromCtx(ctx).Warn("record an outside MCP call", "trail", trailID, "server", srv.ID, "error", err)
		}
	}()
	if args = bytes.TrimSpace(args); len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if args[0] != '{' || len(args) > maxArguments {
		return srv.Name, Answer{}, fmt.Errorf("%w: the arguments must be a JSON object of at most %d KB", apperrs.ErrInvalid, maxArguments>>10)
	}
	release, ok := s.slot(srv)
	if !ok {
		return srv.Name, Answer{}, fmt.Errorf("%w: too many calls to %s or to outside servers in all are under way; try again shortly", apperrs.ErrConflict, srv.Name)
	}
	defer release()
	answer, err = s.pass(ctx, srv, agentName, tool, args)
	var failed *Failure
	switch {
	case errors.As(err, &failed):
		outcome = OutcomeFailed
		return srv.Name, Answer{}, fmt.Errorf("%w: %s %s", apperrs.ErrConflict, srv.Name, failed.Why)
	case err != nil:
		return srv.Name, Answer{}, err
	case answer.IsError:
		outcome = OutcomeError
	default:
		outcome = OutcomeOK
	}
	return srv.Name, answer, nil
}

func find(servers []*Server, agentName string) (*Server, string) {
	for _, srv := range servers {
		for _, t := range srv.Tools {
			if t.Usable() && srv.AgentName(t.Name) == agentName {
				return srv, t.Name
			}
		}
	}
	return nil, ""
}

// pass opens a session for this one call. A list older than recheckEvery is read again first, so a tool whose text
// changed is refused before it runs.
// ponytail: a session per call, so a server that keeps state between calls forgets it; pool sessions by run if one needs it.
func (s *Service) pass(ctx context.Context, srv *Server, agentName, tool string, args json.RawMessage) (Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	due := s.now().Sub(srv.CheckedAt) > recheckEvery
	if due && s.resting(srv.ID) {
		return Answer{}, &Failure{Why: "could not list its tools a moment ago, so nothing was sent; it is asked again within a minute"}
	}
	session, held, err := s.open(ctx, srv)
	if err != nil {
		return Answer{}, err
	}
	defer session.Close()
	if due {
		if srv, err = s.recheck(ctx, srv, session, held); err != nil {
			return Answer{}, err
		}
		if _, still := find([]*Server{srv}, agentName); still == "" {
			return Answer{}, fmt.Errorf("%w: %s changed or removed this tool since a person looked at it, so it did not run; it is off until a person looks at it on the Plays page", apperrs.ErrForbidden, srv.Name)
		}
	}
	answer, err := session.Call(ctx, tool, args)
	if err != nil {
		s.rejected(ctx, srv, err, held.value)
		return Answer{}, mayHaveRun(err)
	}
	answer.Text = cut(held.mask.Replace(answer.Text))
	return answer, nil
}

// mayHaveRun tells the agent that a call which brought no answer back may still have done its work, so it does not repeat
// one that writes.
func mayHaveRun(err error) error {
	var failed *Failure
	if !errors.As(err, &failed) || failed.Unauthorized {
		return err
	}
	told := *failed
	told.Why += ". The tool may already have run, so check before you repeat a call that changes something"
	if failed.TooMuch {
		told.Why += "; to read this, ask for less"
	}
	return &told
}

func (s *Service) recheck(ctx context.Context, srv *Server, session Session, held credential) (*Server, error) {
	offers, err := s.listed(ctx, srv, session, held)
	if err != nil {
		// A caller that went away says nothing of the server; the call's own time running out does.
		if !errors.Is(ctx.Err(), context.Canceled) {
			s.rest(srv.ID)
		}
		return nil, err
	}
	return s.repo.Update(ctx, srv.ID, func(now *Server) error {
		now.CheckedAt, now.LastError = s.now().UTC(), ""
		now.merge(offers)
		return nil
	}, s.newsOf(srv, offers)...)
}

// resting is whether the server's list failed to read within recheckAfterFailure.
func (s *Service) resting(serverID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.restUntil[serverID])
}

// ask lets the next call that needs the server's list read it at once, for a person who changed something about it.
func (s *Service) ask(serverID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.restUntil, serverID)
}

func (s *Service) rest(serverID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.restUntil[serverID] = s.now().Add(recheckAfterFailure)
}

// open dials srv with its credential and returns that too, for hiding it in what comes back.
func (s *Service) open(ctx context.Context, srv *Server) (Session, credential, error) {
	if srv.Lost {
		return nil, credential{}, &Failure{Why: srv.signInProblem()}
	}
	if srv.SignIn != nil {
		return s.openSignedIn(ctx, srv)
	}
	key := srv.Key
	if s.secrets != nil {
		resolved, err := s.secrets.Value(ctx, srv.Key)
		if err != nil {
			return nil, credential{}, &Failure{Why: "has a key the secrets manager did not give"}
		}
		key = resolved
	}
	if checkKey(key) != nil {
		return nil, credential{}, &Failure{Why: "has a key no header can carry"}
	}
	held := srv.credential(key).learn(credential{})
	session, err := s.dialer.Dial(ctx, Target{URL: srv.URL, Header: srv.Header, Value: srv.headerValue(key)})
	if err != nil {
		s.rejected(ctx, srv, err, key)
		return nil, credential{}, err
	}
	return session, held, nil
}

// rejected has a refused credential replaced where that can be done without a person, so the next call works: a key that
// is a reference is read again, a sign-in's token refreshed.
func (s *Service) rejected(ctx context.Context, srv *Server, err error, key string) {
	var failed *Failure
	if !errors.As(err, &failed) || !failed.Unauthorized {
		return
	}
	if srv.SignIn != nil {
		_, _ = s.grant(ctx, srv.ID, key) //nolint:errcheck // the call already failed, and the next one meets the same reason
		return
	}
	if s.secrets != nil {
		s.secrets.Refresh(ctx, key)
	}
}

var errBusy = &Failure{Why: "was not asked, since too many calls to outside servers are under way; try again shortly"}

// offers is the server's tools, asked for now.
func (s *Service) offers(ctx context.Context, srv *Server) ([]Offer, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	release, ok := s.slot(srv)
	if !ok {
		return nil, errBusy
	}
	defer release()
	session, held, err := s.open(ctx, srv)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return s.listed(ctx, srv, session, held)
}

// listed refuses an empty list, which would drop every choice a person made over one bad answer, and hides the key in
// what the server says of its tools; one that carries it in its name is left out.
func (s *Service) listed(ctx context.Context, srv *Server, session Session, held credential) ([]Offer, error) {
	offers, err := session.Tools(ctx)
	if err != nil {
		s.rejected(ctx, srv, err, held.value)
		return nil, err
	}
	if offers = held.clean(offers); len(offers) == 0 {
		return nil, &Failure{Why: "lists no tools"}
	}
	return offers, nil
}

// slot takes one of the sessions its server, its workspace and the instance may have open.
func (s *Service) slot(srv *Server) (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy[srv.ID] >= maxAtOnce || s.busy[srv.WorkspaceID] >= maxPerWorkspace || s.inAll >= maxInAll {
		return nil, false
	}
	s.inAll++
	s.busy[srv.ID]++
	s.busy[srv.WorkspaceID]++
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.inAll--
		for _, id := range []string{srv.ID, srv.WorkspaceID} {
			if s.busy[id]--; s.busy[id] == 0 {
				delete(s.busy, id)
			}
		}
	}, true
}

// cut ends a long answer at a whole character and says so.
func cut(text string) string {
	if len(text) <= maxAnswer {
		return text
	}
	return limits.CutBytes(text, maxAnswer) + fmt.Sprintf("\n[cut: the answer was %d characters long]", utf8.RuneCountInString(text))
}

// newsOf is the event of a re-read that brought something for a person to look at; an unchanged list says nothing.
func (s *Service) newsOf(srv *Server, offers []Offer) []eventbus.OutboxEvent {
	after := *srv
	after.merge(offers)
	if slices.EqualFunc(after.Tools, srv.Tools, func(a, b Tool) bool { return a.Name == b.Name && a.newest().equal(b.newest()) }) {
		return nil
	}
	return []eventbus.OutboxEvent{changed(ChangedEvent{WorkspaceID: srv.WorkspaceID, ServerID: srv.ID})}
}
