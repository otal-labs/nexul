// Package traces sends each ended play run to the instance's log store as one OpenTelemetry trace, built from the
// saved trail and carrying its structure only (ADR 0272).
package traces

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/plays"
)

const (
	// queueSize bounds the runs waiting to be sent; past it a run's trace is dropped, never waited for.
	queueSize = 64
	// maxBatch is how many waiting runs one request carries.
	maxBatch    = 16
	sendTimeout = 10 * time.Second
)

// TopicChanged is the switch turned on or off, so an open settings card shows it.
const TopicChanged = "instance.play_traces_changed"

// Topics lists every topic this package publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}, Description: "Sending each ended play run to the instance's log store as a trace was turned on or off."}}
}

// ChangedEvent is the instance.play_traces_changed payload.
type ChangedEvent struct {
	Enabled   bool   `json:"enabled" jsonschema:"Whether ended play runs are sent now."`
	ChangedBy string `json:"changed_by" jsonschema:"The account that switched it."`
}

// Repo stores the on and off switch.
type Repo interface {
	Enabled(ctx context.Context) (bool, error)
	// SetEnabled saves the switch and writes ev in the same transaction.
	SetEnabled(ctx context.Context, on bool, setBy string, at time.Time, ev eventbus.OutboxEvent) error
}

// Trails reads one saved trail, without a caller's access: the export is the instance's, not a person's.
type Trails interface {
	GetTrail(ctx context.Context, id string) (*plays.Trail, error)
}

// Gate checks an instance permission.
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// Config wires the exporter to the switch, the trails and the log store.
type Config struct {
	Repo   Repo
	Trails Trails
	Gate   Gate
	// Store is where the instance's own logs go; an empty Endpoint means there is no log store and nothing is sent. It
	// comes from the server's environment, never from the app, so Client needs no outbound guard (ADR 0328).
	Store  logging.OTLP
	Client *http.Client
	Log    *slog.Logger
	Now    func() time.Time
}

// Dropped counts the runs whose trace was not sent, by why.
type Dropped struct {
	QueueFull   int64 `json:"queue_full" jsonschema:"Runs that ended while 64 were already waiting to be sent."`
	Unreachable int64 `json:"unreachable" jsonschema:"Runs the log store refused or did not answer for within 10 seconds; they are not sent again."`
	SwitchedOff int64 `json:"switched_off" jsonschema:"Runs still waiting when the export was turned off."`
}

// Settings is the switch with what it did since the server started.
type Settings struct {
	Enabled bool `json:"enabled"`
	// Available is false when the instance has no log store, so the export cannot be turned on.
	Available bool    `json:"available"`
	Sent      int64   `json:"sent" jsonschema:"Runs sent since the server started."`
	Dropped   Dropped `json:"dropped"`
}

// Service turns play traces on and off and sends them.
type Service struct {
	cfg     Config
	headers map[string]string
	queue   chan *tracepb.ResourceSpans
	sent    atomic.Int64
	full    atomic.Int64
	failed  atomic.Int64
	off     atomic.Int64
}

// NewService wires the exporter; call Run once for it to send.
func NewService(cfg Config) *Service {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: sendTimeout}
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	headers := map[string]string{"Content-Type": "application/x-protobuf", "stream-name": cfg.Store.Stream}
	if cfg.Store.User != "" || cfg.Store.Token != "" {
		headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.Store.User+":"+cfg.Store.Token))
	}
	return &Service{cfg: cfg, headers: headers, queue: make(chan *tracepb.ResourceSpans, queueSize)}
}

// View returns the switch and its counts; instance:read may.
func (s *Service) View(ctx context.Context) (Settings, error) {
	if err := s.cfg.Gate.RequireAnywhere(ctx, permissions.InstanceRead); err != nil {
		return Settings{}, err
	}
	on, err := s.cfg.Repo.Enabled(ctx)
	if err != nil {
		return Settings{}, err
	}
	return s.settings(on), nil
}

// SetEnabled turns the export on or off; instance:write may. Off drops what still waits, so nothing more leaves.
func (s *Service) SetEnabled(ctx context.Context, on bool) (Settings, error) {
	if err := s.cfg.Gate.RequireAnywhere(ctx, permissions.InstanceWrite); err != nil {
		return Settings{}, err
	}
	if on && s.cfg.Store.Endpoint == "" {
		return Settings{}, fmt.Errorf("%w: this instance keeps no logs, so there is nowhere to send traces", apperrs.ErrConflict)
	}
	actor, _ := identity.ActorFromCtx(ctx)
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{Enabled: on, ChangedBy: actor.ID}}
	if err := s.cfg.Repo.SetEnabled(ctx, on, actor.ID, s.cfg.Now(), ev); err != nil {
		return Settings{}, err
	}
	if !on {
		s.drain()
	}
	return s.settings(on), nil
}

func (s *Service) settings(on bool) Settings {
	return Settings{
		Enabled: on, Available: s.cfg.Store.Endpoint != "", Sent: s.sent.Load(),
		Dropped: Dropped{QueueFull: s.full.Load(), Unreachable: s.failed.Load(), SwitchedOff: s.off.Load()},
	}
}

// HandleRunFinished queues the ended run's trace and returns at once; it never fails, so a run's event is never retried for it.
func (s *Service) HandleRunFinished(ctx context.Context, ev eventbus.Event) error {
	if s.cfg.Store.Endpoint == "" {
		return nil
	}
	on, err := s.cfg.Repo.Enabled(ctx)
	if err != nil {
		s.cfg.Log.WarnContext(ctx, "play traces: read the switch", "error", err)
		return nil
	}
	if !on {
		return nil
	}
	var e plays.RunFinishedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		s.cfg.Log.WarnContext(ctx, "play traces: parse run finished", "error", err)
		return nil
	}
	t, err := s.cfg.Trails.GetTrail(ctx, e.TrailID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		s.cfg.Log.WarnContext(ctx, "play traces: read the trail", "trail", e.TrailID, "error", err)
		return nil
	}
	select {
	case s.queue <- runSpans(t):
	default:
		s.full.Add(1)
		s.cfg.Log.WarnContext(ctx, "play traces: dropped a run, too many waiting", "trail", t.ID)
	}
	return nil
}

// Run sends queued traces until ctx ends, waiting on the queue rather than a timer.
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case rs := <-s.queue:
			s.send(ctx, s.batch(rs))
		}
	}
}

// batch takes what else already waits, up to maxBatch runs.
func (s *Service) batch(first *tracepb.ResourceSpans) []*tracepb.ResourceSpans {
	out := []*tracepb.ResourceSpans{first}
	for len(out) < maxBatch {
		select {
		case rs := <-s.queue:
			out = append(out, rs)
		default:
			return out
		}
	}
	return out
}

func (s *Service) drain() {
	for {
		select {
		case <-s.queue:
			s.off.Add(1)
		default:
			return
		}
	}
}

// send posts one batch once; a refusal or no answer drops it, since a retry would only pile up behind a store that is down.
func (s *Service) send(ctx context.Context, batch []*tracepb.ResourceSpans) {
	if on, err := s.cfg.Repo.Enabled(ctx); err != nil || !on {
		s.off.Add(int64(len(batch)))
		return
	}
	body, err := proto.Marshal(&coltracepb.ExportTraceServiceRequest{ResourceSpans: batch})
	if err != nil {
		s.failed.Add(int64(len(batch)))
		s.cfg.Log.WarnContext(ctx, "play traces: encode", "error", err)
		return
	}
	if err := s.post(ctx, body); err != nil {
		s.failed.Add(int64(len(batch)))
		s.cfg.Log.WarnContext(ctx, "play traces: the log store did not take them", "runs", len(batch), "error", err)
		return
	}
	s.sent.Add(int64(len(batch)))
}

func (s *Service) post(ctx context.Context, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Store.Endpoint+"/v1/traces", bytes.NewReader(body))
	if err != nil {
		return err
	}
	for k, v := range s.headers {
		req.Header.Set(k, v)
	}
	resp, err := s.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()                      //nolint:errcheck // read-only response body
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) //nolint:errcheck // drained only so the connection is reused; the status decides
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
