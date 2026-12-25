package toolservers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// ErrOnOwnDevice refuses every change here to anything but a person's own session: a server is a way out for data and
// a way in for instructions, so no token or agent opens one.
var ErrOnOwnDevice = fmt.Errorf("%w: a person manages outside MCP servers and a play's list of them in Nexul's web app, signed in as themselves", apperrs.ErrForbidden)

// Service is the use-case layer over a workspace's outside MCP servers.
type Service struct {
	repo    Repo
	gate    Gate
	plays   Plays
	secrets Secrets
	dialer  Dialer
	now     func() time.Time

	mu sync.Mutex
	// busy counts the sessions open with each server and by each workspace, inAll every one.
	busy  map[string]int
	inAll int
	// restUntil is when a server whose list failed to read is asked for it again.
	restUntil map[string]time.Time
	// signIns are the sign-ins under way, by their state.
	signIns map[string]signInUnderWay
	// refreshes holds each server's grant while it is read and refreshed, since a second refresh with a spent token
	// makes a server end the sign-in.
	refreshes sync.Map
	// instanceURL is where a person comes back to from a sign-in.
	instanceURL func(context.Context) (string, error)
}

// NewService wires the use-cases.
func NewService(repo Repo, gate Gate, plays Plays, secrets Secrets, dialer Dialer, instanceURL func(context.Context) (string, error)) *Service {
	return &Service{repo: repo, gate: gate, plays: plays, secrets: secrets, dialer: dialer, now: time.Now, busy: map[string]int{}, restUntil: map[string]time.Time{},
		signIns: map[string]signInUnderWay{}, instanceURL: instanceURL}
}

// ToolView is one tool as the settings page shows it: the newest text, and the one read before when it changed.
type ToolView struct {
	Name string `json:"name"`
	// AgentName is what a run calls it by.
	AgentName string `json:"agent_name"`
	On        bool   `json:"on"`
	// State is seen, new (nobody has looked at it) or changed (its text is not the one a person read); only seen ones run.
	State string `json:"state" enum:"seen,new,changed"`
	Hash  string `json:"hash"`
	Definition
	// Before is the text a person read, for a changed tool.
	Before *Definition `json:"before,omitempty"`
}

// View is a server as people who read plays see it. URL and Tools are set for whoever manages the servers.
type View struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"workspace_id"`
	Name        string     `json:"name"`
	Host        string     `json:"host"`
	URL         string     `json:"url,omitempty"`
	Header      string     `json:"header"`
	HasKey      bool       `json:"has_key"`
	Enabled     bool       `json:"enabled"`
	Problem     string     `json:"problem"`
	ToolsOn     int        `json:"tools_on"`
	ToReview    int        `json:"to_review"`
	LeftOut     int        `json:"left_out"`
	LastError   string     `json:"last_error"`
	CheckedAt   *time.Time `json:"checked_at"`
	Tools       []ToolView `json:"tools,omitzero"`
	// SignIn is a server a person signs in to; SignedInBy is who did, empty while nobody is signed in.
	SignIn     bool   `json:"sign_in"`
	SignedInBy string `json:"signed_in_by,omitempty"`
	// SignedInName names them once they are in no list of members any more; SignedInGone is that they can no longer use
	// the workspace, so nothing uses the server as them.
	SignedInName string     `json:"signed_in_name,omitempty"`
	SignedInGone bool       `json:"signed_in_gone,omitempty"`
	SignedInAt   *time.Time `json:"signed_in_at,omitempty"`
}

// Listing is a workspace's servers and which plays list which.
type Listing struct {
	Servers []View `json:"servers"`
	Ticks   []Tick `json:"ticks"`
	// CanManage is whether the caller may add and change servers.
	CanManage bool `json:"can_manage"`
}

func view(s *Server, manages bool) View {
	v := View{ID: s.ID, WorkspaceID: s.WorkspaceID, Name: s.Name, Host: s.Host(), Header: s.Header, HasKey: s.Key != "", Enabled: s.Enabled,
		Problem: s.Problem(), LeftOut: s.LeftOut, LastError: s.LastError}
	if s.SignIn != nil {
		v.SignIn = true
		if s.SignIn.Grant != nil {
			v.SignedInBy, v.SignedInAt, v.SignedInName, v.SignedInGone = s.SignedInBy, &s.SignedInAt, s.SignedInName, s.SignedInGone
		}
	}
	if !s.CheckedAt.IsZero() {
		v.CheckedAt = &s.CheckedAt
	}
	for _, t := range s.Tools {
		if t.Usable() {
			v.ToolsOn++
		}
		if t.Offered != nil {
			v.ToReview++
		}
	}
	if !manages {
		return v
	}
	v.URL, v.Tools = s.URL, make([]ToolView, 0, len(s.Tools))
	for _, t := range s.Tools {
		tv := ToolView{Name: t.Name, AgentName: s.AgentName(t.Name), On: t.On, State: "seen", Hash: t.newest().hash(), Definition: t.newest()}
		if t.Offered != nil {
			tv.State = "new"
			if t.Seen != nil {
				tv.State, tv.Before = "changed", t.Seen
			}
		}
		v.Tools = append(v.Tools, tv)
	}
	return v
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}

// requireManage asks for both: the servers' own permission, and the plays they are for.
func (s *Service) requireManage(ctx context.Context, workspaceID string) error {
	if err := s.gate.Require(ctx, workspaceID, permissions.PlaysWrite); err != nil {
		return err
	}
	return s.gate.Require(ctx, workspaceID, permissions.PlaysServers)
}

// List is a workspace's servers and the plays that list them, for whoever reads its plays.
func (s *Service) List(ctx context.Context, workspaceID string) (Listing, error) {
	if err := s.gate.Require(ctx, workspaceID, permissions.PlaysRead); err != nil {
		return Listing{}, err
	}
	out := Listing{Servers: []View{}, Ticks: []Tick{}, CanManage: s.requireManage(ctx, workspaceID) == nil}
	servers, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return Listing{}, err
	}
	for _, srv := range servers {
		out.Servers = append(out.Servers, view(srv, out.CanManage))
	}
	ticks, err := s.repo.Ticks(ctx, workspaceID)
	if err != nil {
		return Listing{}, err
	}
	playIDs := make([]string, 0, len(ticks))
	for _, t := range ticks {
		playIDs = append(playIDs, t.PlayID)
	}
	sees := s.gate.PlaysWith(ctx, actorID(ctx), workspaceID, permissions.PlaysRead, playIDs)
	out.Ticks = append(out.Ticks, slices.DeleteFunc(ticks, func(t Tick) bool { return !sees[t.PlayID] })...)
	return out, nil
}

// Create adds a server once it answered: its tools all wait for the person to read them, so none runs yet.
func (s *Service) Create(own identity.OwnDevice, workspaceID string, in CreateInput) (*View, error) {
	ctx := own.Context()
	if err := s.requireManage(ctx, workspaceID); err != nil {
		return nil, err
	}
	srv, err := newServer(in)
	if err != nil {
		return nil, err
	}
	if err := s.checkReference(ctx, srv.Key); err != nil {
		return nil, err
	}
	now := s.now().UTC()
	srv.ID, srv.WorkspaceID, srv.AddedBy, srv.CreatedAt, srv.UpdatedAt, srv.CheckedAt = ids.New(), workspaceID, actorID(ctx), now, now, now
	// One with a sign-in lists its tools only to whoever signed in, so it is asked then.
	if srv.SignIn == nil {
		offers, err := s.offers(ctx, srv)
		if err != nil {
			return nil, fmt.Errorf("%w: %s %w, so nothing was saved", apperrs.ErrInvalid, srv.Name, err)
		}
		srv.merge(offers)
	}
	if err := s.repo.Create(ctx, srv, changed(ChangedEvent{WorkspaceID: workspaceID, ServerID: srv.ID})); err != nil {
		return nil, err
	}
	if srv.SignIn != nil {
		redact.Learn(srv.SignIn.ClientSecret)
	}
	v := view(srv, true)
	return &v, nil
}

// checkReference holds a secret reference to whoever runs the instance: it names any item of the instance's own vault,
// and the server it is sent to is one its person picked.
func (s *Service) checkReference(ctx context.Context, key string) error {
	if err := secretref.Check("the key", key); err != nil {
		return err
	}
	if kind, _ := secretref.Parse(key); kind != secretref.Reference {
		return nil
	}
	err := s.gate.RequireAnywhere(ctx, permissions.InstanceWrite)
	if err != nil && !permissions.Refused(err) {
		return fmt.Errorf("check %s: %w", permissions.InstanceWrite, err)
	}
	if err != nil {
		return fmt.Errorf("%w: a secret reference reads the instance's secrets manager, so using one here takes %s; paste the key itself instead", apperrs.ErrForbidden, permissions.InstanceWrite)
	}
	if s.secrets == nil {
		return fmt.Errorf("%w: no secrets manager is connected", apperrs.ErrInvalid)
	}
	value, err := s.secrets.Read(ctx, key)
	if err != nil {
		return fmt.Errorf("%w: the key: %s", apperrs.ErrInvalid, err)
	}
	return checkKey(value)
}

// Patch changes a server; an omitted field keeps its value. The address and name are fixed: a key is never sent
// anywhere but where it was given for.
type Patch struct {
	Enabled *bool `json:"enabled"`
	// Key replaces the key; an empty one clears it.
	Key *string `json:"key"`
}

// Update switches a server on or off, which the next call of a run going on now meets, or replaces its key.
func (s *Service) Update(own identity.OwnDevice, id string, p Patch) (*View, error) {
	ctx := own.Context()
	srv, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Key != nil && srv.SignIn != nil {
		return nil, fmt.Errorf("%w: %s has a sign-in, not a key", apperrs.ErrInvalid, srv.Name)
	}
	if p.Key != nil {
		key := strings.TrimSpace(*p.Key)
		if err := checkKey(key); err != nil {
			return nil, err
		}
		if err := s.checkReference(ctx, key); err != nil {
			return nil, err
		}
	}
	s.ask(srv.ID)
	return s.save(ctx, srv, func(now *Server) error {
		if p.Enabled != nil {
			now.Enabled = *p.Enabled
		}
		if p.Key != nil {
			now.Key, now.LastError = strings.TrimSpace(*p.Key), ""
		}
		return nil
	})
}

func (s *Service) save(ctx context.Context, srv *Server, change func(*Server) error) (*View, error) {
	saved, err := s.repo.Update(ctx, srv.ID, func(now *Server) error {
		now.UpdatedAt = s.now().UTC()
		return change(now)
	}, changed(ChangedEvent{WorkspaceID: srv.WorkspaceID, ServerID: srv.ID}))
	if err != nil {
		return nil, err
	}
	v := view(saved, true)
	return &v, nil
}

// SaveTools records which tools runs may use, and that the person read the text each hash names.
func (s *Service) SaveTools(own identity.OwnDevice, id string, choices []ToolChoice) (*View, error) {
	ctx := own.Context()
	srv, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.save(ctx, srv, func(now *Server) error { return now.choose(choices) })
}

// Check asks the server for its tools now, switched off or not. A server that does not answer is no error of the call:
// the view says why.
func (s *Service) Check(own identity.OwnDevice, id string) (*View, error) {
	ctx := own.Context()
	srv, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	if why := srv.signInProblem(); why != "" {
		return nil, fmt.Errorf("%w: %s %s", apperrs.ErrConflict, srv.Name, why)
	}
	offers, failed := s.offers(ctx, srv)
	if errors.Is(failed, errBusy) {
		return nil, fmt.Errorf("%w: %s %w", apperrs.ErrConflict, srv.Name, errBusy)
	}
	return s.save(ctx, srv, func(now *Server) error {
		if failed != nil {
			now.LastError = failed.Error()
			return nil
		}
		// Only a list that was read counts as a look: a failed one gives the tools read before no more time.
		now.CheckedAt, now.LastError = s.now().UTC(), ""
		now.merge(offers)
		return nil
	})
}

// Delete removes a server and its key; a play that listed it says so at its next run.
func (s *Service) Delete(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	srv, err := s.managed(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, srv.ID, changed(ChangedEvent{WorkspaceID: srv.WorkspaceID, ServerID: srv.ID})); err != nil {
		return err
	}
	s.endSignIn(ctx, srv)
	return nil
}

// managed is a server the caller may change; one of a workspace they cannot see is not found.
func (s *Service) managed(ctx context.Context, id string) (*Server, error) {
	srv, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireManage(ctx, srv.WorkspaceID); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("MCP server %s: %w", id, apperrs.ErrNotFound)
		}
		return nil, err
	}
	return srv, nil
}

// SetPlayServers replaces the servers a play's runs may use (plays:write on the play). A removed server the play still
// lists may stay ticked or be unticked, never newly ticked.
func (s *Service) SetPlayServers(own identity.OwnDevice, workspaceID, playID string, serverIDs []string) ([]Tick, error) {
	ctx := own.Context()
	home, err := s.plays.WorkspaceOfPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	if home != workspaceID || !s.gate.PlaysWith(ctx, actorID(ctx), workspaceID, permissions.PlaysRead, []string{playID})[playID] {
		return nil, fmt.Errorf("play %s: %w", playID, apperrs.ErrNotFound)
	}
	if !s.gate.PlaysWith(ctx, actorID(ctx), workspaceID, permissions.PlaysWrite, []string{playID})[playID] {
		return nil, fmt.Errorf("%w: %s required on this play", apperrs.ErrForbidden, permissions.PlaysWrite)
	}
	servers, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, srv := range servers {
		names[srv.ID] = srv.Name
	}
	held, err := s.repo.TicksOfPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	for _, t := range held {
		if names[t.ServerID] == "" {
			names[t.ServerID] = t.Name
		}
	}
	ticks := []Tick{}
	for _, id := range serverIDs {
		if names[id] == "" {
			return nil, fmt.Errorf("%w: %q is not an MCP server of this workspace", apperrs.ErrInvalid, id)
		}
		if slices.ContainsFunc(ticks, func(t Tick) bool { return t.ServerID == id }) {
			continue
		}
		ticks = append(ticks, Tick{PlayID: playID, ServerID: id, Name: names[id]})
	}
	return ticks, s.repo.SetTicks(ctx, playID, ticks, changed(ChangedEvent{WorkspaceID: workspaceID, PlayID: playID}))
}

// PlayServer is one server a play lists; Problem is why its runs cannot use it now, "" when they can.
type PlayServer struct {
	ID      string
	Name    string
	Problem string
}

// OfPlay is the servers a play lists, each with why it cannot be used now; the caller has checked who reads the play.
func (s *Service) OfPlay(ctx context.Context, playID string) ([]PlayServer, error) {
	ticks, err := s.repo.TicksOfPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	if len(ticks) == 0 {
		return nil, nil
	}
	servers, err := s.repo.ListOfPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	problems := map[string]string{}
	for _, srv := range servers {
		problems[srv.ID] = srv.Problem()
	}
	out := make([]PlayServer, 0, len(ticks))
	for _, t := range ticks {
		problem, there := problems[t.ServerID]
		if !there {
			problem = "was removed"
		}
		out = append(out, PlayServer{ID: t.ServerID, Name: t.Name, Problem: problem})
	}
	return out, nil
}

// ReadyFor is the servers a run of playID starts with, or why it cannot start: one it lists is gone or unusable.
func (s *Service) ReadyFor(ctx context.Context, playID string) ([]PlayServer, error) {
	servers, err := s.OfPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	for _, srv := range servers {
		if srv.Problem != "" {
			return nil, fmt.Errorf("%w: this play uses the MCP server %s, which %s; fix it on the Plays page, or untick it on the play", apperrs.ErrInvalid, srv.Name, srv.Problem)
		}
	}
	return servers, nil
}

// CallsOf is what a run called, oldest first; the caller has checked who reads the run.
func (s *Service) CallsOf(ctx context.Context, trailID string) ([]Call, error) {
	return s.repo.Calls(ctx, trailID)
}
