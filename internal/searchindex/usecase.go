package searchindex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// callTimeout bounds one request; a model an own service has to load first may take most of it.
const callTimeout = 30 * time.Second

// Owners says whether a person holds the instance's Owner role.
type Owners interface {
	IsInstanceOwner(ctx context.Context, userID string) (bool, error)
}

// Secrets resolves a key that is a secret reference; a nil Secrets takes each stored value as it is.
type Secrets interface {
	// Read asks the manager now, for a key being saved or tested.
	Read(ctx context.Context, stored string) (string, error)
	// Value may answer from a recent read.
	Value(ctx context.Context, stored string) (string, error)
}

// Config wires the use-cases.
type Config struct {
	Repo    Repo
	Owners  Owners
	Secrets Secrets
	Log     *slog.Logger
}

// Service is the setting, the background indexing and the query side of search by meaning.
type Service struct {
	cfg    Config
	client *modelservice.Client
	now    func() time.Time
	// saving holds one save at a time, so two never mix one address with the other's key.
	saving sync.Mutex
	// saved cuts short the indexer's wait for a new setting.
	saved wake.Broadcast
	idx   progress
	// doubted is set by a search the address failed, so the indexer looks at it with nothing to send.
	doubted atomic.Bool
	asked   asked
}

// NewService wires the use-cases over cfg.
func NewService(cfg Config) *Service {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Service{cfg: cfg, client: modelservice.NewClient(callTimeout), now: time.Now, asked: newAsked()}
}

// ErrOnOwnDevice refuses choosing where every ticket's and doc's text is sent to anything but a person's own session.
var ErrOnOwnDevice = fmt.Errorf("%w: change where search sends text in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

func (s *Service) requireOwner(ctx context.Context) error {
	actor, _ := identity.ActorFromCtx(ctx)
	owner, err := s.cfg.Owners.IsInstanceOwner(ctx, actor.ID)
	if err != nil {
		return err
	}
	if !owner {
		return fmt.Errorf("%w: only the Owner decides where search sends text", apperrs.ErrForbidden)
	}
	return nil
}

// View returns the setting and how far the index is; only the Owner may read it.
func (s *Service) View(ctx context.Context) (View, error) {
	if err := s.requireOwner(ctx); err != nil {
		return View{}, err
	}
	return s.view(ctx)
}

func (s *Service) view(ctx context.Context) (View, error) {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !st.On() {
		return viewOf(Settings{}, Counts{}), err
	}
	c, err := s.cfg.Repo.Counts(ctx)
	if err != nil {
		return View{}, err
	}
	return viewOf(st, c), nil
}

// Test sends one short text to the address as typed over the saved one, and stores nothing.
func (s *Service) Test(own identity.OwnDevice, p modelservice.Patch) (Tried, error) {
	ctx := own.Context()
	if err := s.requireOwner(ctx); err != nil {
		return Tried{}, err
	}
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return Tried{}, err
	}
	next, err := p.Over(cur.Settings)
	if err != nil {
		return Tried{}, err
	}
	return s.try(ctx, next)
}

// Update saves the setting once the address answers. Another address or model drops every vector in the same write and
// sends every ticket and doc again, so what is found is never compared across two models; a new key alone keeps them.
func (s *Service) Update(own identity.OwnDevice, p modelservice.Patch) (View, error) {
	ctx := own.Context()
	if err := s.requireOwner(ctx); err != nil {
		return View{}, err
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	cur, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return View{}, err
	}
	service, err := p.Over(cur.Settings)
	if err != nil {
		return View{}, err
	}
	tried, err := s.try(ctx, service)
	if err != nil {
		return View{}, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	next := Settings{Settings: service, Generation: cur.Generation, Dims: tried.Dims, UpdatedBy: actor.ID, UpdatedAt: s.now()}
	remake := service.URL != cur.URL || service.Model != cur.Model || tried.Dims != cur.Dims
	if remake {
		next.Generation = ids.New()
	}
	if err := s.cfg.Repo.Save(ctx, next, remake, changed(ChangedEvent{State: StateFilling, ChangedBy: actor.ID})); err != nil {
		return View{}, err
	}
	s.saved.Notify()
	return s.view(ctx)
}

// Remove switches search by meaning off: the address, its key, the vectors and what waits to be sent are deleted.
func (s *Service) Remove(own identity.OwnDevice) (View, error) {
	ctx := own.Context()
	if err := s.requireOwner(ctx); err != nil {
		return View{}, err
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	actor, _ := identity.ActorFromCtx(ctx)
	if err := s.cfg.Repo.Remove(ctx, changed(ChangedEvent{State: StateOff, ChangedBy: actor.ID})); err != nil {
		return View{}, err
	}
	s.saved.Notify()
	return s.view(ctx)
}

func changed(e ChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: e}
}

// try sends one short text; a failure is the Owner's to fix, so it comes back as invalid with the reason.
func (s *Service) try(ctx context.Context, service modelservice.Settings) (Tried, error) {
	if s.cfg.Secrets != nil {
		key, err := s.cfg.Secrets.Read(ctx, service.Key)
		if err != nil {
			return Tried{}, fmt.Errorf("%w: the key could not be read from its secrets manager", apperrs.ErrInvalid)
		}
		service.Key = key
	}
	start := s.now()
	got, err := s.embed(ctx, service, []string{probeText})
	if err != nil {
		return Tried{}, fmt.Errorf("%w: %s", apperrs.ErrInvalid, err.Error())
	}
	if _, err := meaning.Pack(got[0]); err != nil {
		return Tried{}, fmt.Errorf("%w: %s", apperrs.ErrInvalid, notEmbeddings)
	}
	return Tried{Dims: len(got[0]), TookMS: s.now().Sub(start).Milliseconds()}, nil
}

// probeText is a word any model for embeddings answers.
const probeText = "ticket"

const notEmbeddings = "the model answered without an embedding; pick one made for embeddings"

var errNotEmbeddings = errors.New(notEmbeddings)

// textRefused reports whether err is about the text that was sent rather than the address, as long as probeText still works.
func textRefused(err error) bool {
	var f *modelservice.Failure
	return errors.As(err, &f) && f.TextRefused() || errors.Is(err, meaning.ErrNoDirection) || errors.Is(err, errNotEmbeddings)
}

// resolved is the saved service with its key read.
func (s *Service) resolved(ctx context.Context, st Settings) (modelservice.Settings, error) {
	service := st.Settings
	if s.cfg.Secrets == nil {
		return service, nil
	}
	key, err := s.cfg.Secrets.Value(ctx, service.Key)
	if err != nil {
		return service, errors.New("the key could not be read from its secrets manager")
	}
	service.Key = key
	return service, nil
}

// embed asks the service for texts' embeddings, in their order.
func (s *Service) embed(ctx context.Context, service modelservice.Settings, texts []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": service.Model, "input": texts, "encoding_format": "float"})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := s.client.Post(ctx, service, "/embeddings", "application/json", bytes.NewReader(body), &answer); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	for _, d := range answer.Data {
		if d.Index >= 0 && d.Index < len(out) {
			out[d.Index] = d.Embedding
		}
	}
	if slices.ContainsFunc(out, func(e []float32) bool { return len(e) == 0 }) {
		return nil, errNotEmbeddings
	}
	return out, nil
}
