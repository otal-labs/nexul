package deploy

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// probeTimeout bounds one probe, dial to the last byte read.
	probeTimeout = 10 * time.Second
	// probeReadCap is the most of an answer's body a probe reads before it hangs up; nothing of it is kept.
	probeReadCap = 64 << 10
	// probeBatch is how many due checks one pass takes, and probeParallel how many of them probe at once.
	probeBatch    = 50
	probeParallel = 8
	// checkIdle is how long the loop sleeps with no check switched on; switching one on wakes it sooner.
	checkIdle = time.Hour
	// checkRetry is how long the loop waits after a pass failed to read or write.
	checkRetry = 30 * time.Second
)

// CheckAgent is the User-Agent a probe names itself by.
const CheckAgent = "Nexul-Check/1"

// probeProofKey carries the proof a probe sends to the hostname it asks.
type probeProofKey struct{}

func signProbe(req *http.Request) {
	if proof, ok := req.Context().Value(probeProofKey{}).(string); ok {
		req.Header.Set(ProbeHeader, proof)
	}
}

// ProbeResult is what one probe learned: the status a person may read, the answer's code, and the expiry of the
// certificate it was served.
type ProbeResult struct {
	Status      CheckStatus
	Code        int
	CertExpires time.Time
}

// Prober probes one HTTPS address.
type Prober func(ctx context.Context, url string) ProbeResult

// NewProber probes public addresses only, checked after DNS at every dial through no proxy, follows no redirect (a
// 3xx is an answer), and reads at most probeReadCap of a body. Whatever kept an answer from coming is "unreachable",
// so a refused, filtered or private address all read the same.
func NewProber() Prober {
	dial := netguard.Dialer(probeTimeout, netguard.PublicAddr)
	client := &http.Client{
		Timeout: probeTimeout,
		Transport: &http.Transport{
			DialContext: dial.DialContext, Proxy: nil, TLSHandshakeTimeout: probeTimeout, ResponseHeaderTimeout: probeTimeout,
			DisableKeepAlives: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, url string) ProbeResult {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return ProbeResult{Status: CheckUnreachable}
		}
		req.Header.Set("User-Agent", CheckAgent)
		signProbe(req)
		resp, err := client.Do(req)
		if err != nil {
			return ProbeResult{Status: CheckUnreachable}
		}
		defer func() { _ = resp.Body.Close() }()                            //nolint:errcheck // a probe keeps nothing of the body, so a failed close loses nothing
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, probeReadCap)) //nolint:errcheck // drained to the cap only to end the exchange cleanly
		out := ProbeResult{Status: CheckDown, Code: resp.StatusCode}
		if resp.StatusCode < 400 {
			out.Status = CheckUp
		}
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			out.CertExpires = resp.TLS.PeerCertificates[0].NotAfter
		}
		return out
	}
}

// RunChecks resumes the checks once, then probes each switched-on check when it is due, sleeping until the soonest
// one or until a check is added or changed.
func (s *Service) RunChecks(ctx context.Context, logger *slog.Logger) {
	if s.checks == nil {
		return
	}
	if err := s.ResumeChecks(ctx); err != nil {
		logger.Warn("resume checks", "error", err)
	}
	var replanned time.Time
	for {
		if s.now().Sub(replanned) >= checkIdle {
			if err := s.checks.ReplanChecks(ctx, s.now().UTC()); err != nil {
				logger.Warn("plan the checks again by the clock as it is", "error", err)
			}
			replanned = s.now()
		}
		wait, err := s.RunDueChecks(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warn("run checks", "error", err)
			wait = checkRetry
		}
		if !wake.Sleep(ctx, wait, s.checkWake) {
			return
		}
	}
}

// ResumeChecks moves each heartbeat's deadline a full period and grace past now, since its job could not ping while
// the server was down, and spreads overdue uptime checks over the next minute.
func (s *Service) ResumeChecks(ctx context.Context) error {
	s.settleFrom = s.now().UTC().Add(runnersBack)
	return s.checks.ResumeChecks(ctx, s.now().UTC())
}

// RunDueChecks runs every check due by now and returns how long until the next one is.
func (s *Service) RunDueChecks(ctx context.Context) (time.Duration, error) {
	for {
		now := s.now().UTC()
		due, err := s.checks.DueChecks(ctx, now, probeBatch)
		if err != nil {
			return 0, err
		}
		if err := s.runChecks(ctx, due, now); err != nil {
			return 0, err
		}
		if len(due) < probeBatch {
			break
		}
	}
	ends, err := s.settleEpisodes(ctx)
	if err != nil {
		return 0, err
	}
	next, ok, err := s.checks.NextCheckDue(ctx)
	if err != nil || !ok {
		return min(ends, checkIdle), err
	}
	return min(max(next.Sub(s.now()), 0), ends, checkIdle), nil
}

// runChecks switches off an uptime check whose hostname no longer routes to its stack, probes the rest in parallel,
// then stores every result in turn, a heartbeat's miss included, and notes the uptime checks nothing answered.
func (s *Service) runChecks(ctx context.Context, due []*Check, now time.Time) error {
	routed, err := s.routedHostnames(ctx, due)
	if err != nil {
		return err
	}
	var errs []error
	due, err = s.passResting(ctx, due, now)
	if err != nil {
		errs = append(errs, err)
	}
	probing := make([]*Check, 0, len(due))
	for _, c := range due {
		if routed == nil || c.Kind != CheckHTTP || routed[c.StackID][c.Hostname] {
			probing = append(probing, c)
			continue
		}
		if err := s.switchOffUnrouted(ctx, c, now); err != nil {
			errs = append(errs, fmt.Errorf("check %s: %w", c.ID, err))
		}
	}
	results := make([]ProbeResult, len(probing))
	var wg sync.WaitGroup
	slots := make(chan struct{}, probeParallel)
	for i, c := range probing {
		if c.Kind != CheckHTTP {
			continue
		}
		wg.Go(func() {
			defer logging.Recover(logging.FromCtx(ctx), "deploy check")
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = s.probeCheck(ctx, c)
		})
	}
	wg.Wait()
	// A copy that fell asleep under its probe did not fail it.
	asleep, err := s.asleepAmong(ctx, checkedStacks(probing))
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for i, c := range probing {
		if asleep[c.StackID] {
			continue
		}
		if results[i].Status == CheckUnreachable {
			s.unanswered[c.ID] = true
		}
		if err := s.storeRun(ctx, c, results[i], now); err != nil {
			errs = append(errs, fmt.Errorf("check %s: %w", c.ID, err))
		}
	}
	return errors.Join(errs...)
}

// routedHostnames is, per stack of the batch's uptime checks, the hostnames the instance routes to its containers now;
// nil when the instance cannot tell, so nothing is switched off on a guess.
func (s *Service) routedHostnames(ctx context.Context, due []*Check) (map[string]map[string]bool, error) {
	if s.requests == nil || !slices.ContainsFunc(due, func(c *Check) bool { return c.Kind == CheckHTTP }) {
		return nil, nil
	}
	routes, err := s.requests.sources.Routes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	var stackIDs []string
	out := map[string]map[string]bool{}
	for _, c := range due {
		if _, seen := out[c.StackID]; seen || c.Kind != CheckHTTP {
			continue
		}
		out[c.StackID] = map[string]bool{}
		stackIDs = append(stackIDs, c.StackID)
	}
	containers, err := s.services.ListByStacks(ctx, stackIDs)
	if err != nil {
		return nil, fmt.Errorf("list containers of %d stacks: %w", len(stackIDs), err)
	}
	stackOf := make(map[string]string, len(containers))
	for _, ct := range containers {
		stackOf[ct.ID] = ct.StackID
	}
	for _, r := range routes {
		if stackID, ok := stackOf[r.ContainerID]; ok {
			out[stackID][strings.ToLower(r.Hostname)] = true
		}
	}
	return out, nil
}

// switchOffUnrouted switches off a check whose hostname was moved or unexposed, ending its episode with no recovery,
// and tells the stack's watchers why it went quiet.
func (s *Service) switchOffUnrouted(ctx context.Context, read *Check, now time.Time) error {
	return s.updateCheck(ctx, read, func(c *Check, info *checkInfo) ([]eventbus.OutboxEvent, error) {
		if !c.Enabled {
			return nil, ErrCheckUnchanged
		}
		if info == nil {
			return nil, errNeedStack
		}
		switchCheck(c, false, now)
		c.UpdatedAt = now
		return []eventbus.OutboxEvent{s.checksChanged(info.place), {ID: ids.New(), Topic: TopicCheckSwitchedOff, Payload: CheckOffEvent{
			WorkspaceID: info.place.WorkspaceID, ProjectID: info.place.ProjectID, StackID: info.stack.ID, StackName: info.stack.Name,
			CheckID: c.ID, CheckName: c.Name, Hostname: c.Hostname,
		}}}, nil
	})
}

func checkedStacks(checks []*Check) []string {
	out := make([]string, 0, len(checks))
	for _, c := range checks {
		out = append(out, c.StackID)
	}
	return out
}

func (s *Service) probeCheck(ctx context.Context, c *Check) ProbeResult {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	if proof := s.probeProof(c.Hostname); proof != "" {
		ctx = context.WithValue(ctx, probeProofKey{}, proof)
	}
	return s.probe(ctx, c.target())
}

// passResting moves the checks of sleeping copies and of archived workspaces on to their next time and answers the rest.
func (s *Service) passResting(ctx context.Context, due []*Check, now time.Time) ([]*Check, error) {
	asleep, err := s.asleepAmong(ctx, checkedStacks(due))
	if err != nil {
		return due, err
	}
	var errs []error
	awake := make([]*Check, 0, len(due))
	for _, c := range due {
		if !asleep[c.StackID] && !c.WorkspaceArchived {
			awake = append(awake, c)
			continue
		}
		if err := s.passOver(ctx, c, now); err != nil {
			errs = append(errs, fmt.Errorf("check %s: %w", c.ID, err))
		}
	}
	return awake, errors.Join(errs...)
}

// passOver moves a check on to its next time and records nothing: a sleeping copy is neither up nor down, and an outage
// that opened in an archived workspace would stay untold after its restore.
func (s *Service) passOver(ctx context.Context, read *Check, now time.Time) error {
	return s.updateCheck(ctx, read, func(c *Check, _ *checkInfo) ([]eventbus.OutboxEvent, error) {
		if !c.Enabled || c.NextRunAt == nil || c.NextRunAt.After(now) {
			return nil, ErrCheckUnchanged
		}
		next := now.Add(c.interval())
		c.NextRunAt = &next
		return nil, nil
	})
}

// storeRun records a due check's probe, or a heartbeat's missed deadline, unless it changed under the probe: switched
// off, or pinged since it was read.
func (s *Service) storeRun(ctx context.Context, read *Check, r ProbeResult, now time.Time) error {
	return s.updateCheck(ctx, read, func(c *Check, info *checkInfo) ([]eventbus.OutboxEvent, error) {
		if !c.Enabled || c.NextRunAt == nil || c.NextRunAt.After(now) {
			return nil, ErrCheckUnchanged
		}
		next := now.Add(c.interval())
		c.NextRunAt = &next
		if c.Kind == CheckHeartbeat {
			return s.applyResult(c, CheckResult{At: now, Status: CheckDown}, info)
		}
		evts, err := s.applyResult(c, CheckResult{At: now, Status: r.Status, Code: r.Code}, info)
		if err != nil {
			return nil, err
		}
		cert, err := s.certificateWarning(c, r.CertExpires, now, info)
		if err != nil || cert == nil {
			return evts, err
		}
		return append(evts, *cert), nil
	})
}

// checkInfo is the stack a check's events name and where it belongs, read outside the check's write transaction.
type checkInfo struct {
	stack *Stack
	place ChecksChangedEvent
}

// errNeedStack is a change asking for its stack's name and workspace before it can write its events.
var errNeedStack = errors.New("check change needs its stack")

// updateCheck runs change in the check's write transaction, first with no stack; a change that writes an event asks for
// it with errNeedStack, which is read outside the transaction before the change runs again on the row as it is then.
func (s *Service) updateCheck(ctx context.Context, read *Check, change func(*Check, *checkInfo) ([]eventbus.OutboxEvent, error)) error {
	var info *checkInfo
	for {
		_, err := s.checks.UpdateCheck(ctx, read.ID, func(c *Check) ([]eventbus.OutboxEvent, error) { return change(c, info) })
		if !errors.Is(err, errNeedStack) || info != nil {
			return err
		}
		stack, place, err := s.checkStack(ctx, read.StackID)
		if err != nil {
			return err
		}
		info = &checkInfo{stack: stack, place: place}
	}
}

// applyResult records r on c and opens or closes its episode: a heartbeat on its first miss and first ping, an HTTP
// check on FailuresToOpen failures and SuccessesToClose passes in a row, except that a hostname nothing answered on waits
// for settleEpisodes to tell its outage from the server's own. It answers the events the change makes, or
// errNeedStack while info is nil and it makes some.
func (s *Service) applyResult(c *Check, r CheckResult, info *checkInfo) ([]eventbus.OutboxEvent, error) {
	before := c.Status
	c.Status, c.StatusCode, c.CheckedAt = r.Status, r.Code, &r.At
	c.History = append(c.History, r)
	if len(c.History) > checkHistory {
		c.History = c.History[len(c.History)-checkHistory:]
	}
	toOpen, toClose := FailuresToOpen, SuccessesToClose
	if c.Kind == CheckHeartbeat {
		toOpen, toClose = 1, 1
	}
	if r.Status == CheckUp {
		c.OkStreak, c.FailStreak = c.OkStreak+1, 0
	} else {
		c.FailStreak, c.OkStreak = c.FailStreak+1, 0
	}
	topic := ""
	switch {
	case c.FailingSince == nil && c.FailStreak >= toOpen && r.Status != CheckUnreachable:
		topic = c.openEpisode()
	case c.FailingSince != nil && c.OkStreak >= toClose:
		topic = TopicCheckRecovered
	}
	if topic == "" && before == c.Status {
		return nil, nil
	}
	if info == nil {
		return nil, errNeedStack
	}
	evts := []eventbus.OutboxEvent{s.checksChanged(info.place)}
	if topic == "" {
		return evts, nil
	}
	e := c.episodeEvent(info)
	if topic == TopicCheckRecovered {
		e.EndedAt = &r.At
		c.FailingSince, c.EpisodeID = nil, ""
	}
	return append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: e}), nil
}

// openEpisode opens an episode from the failure that was enough for one, which is not the newest when it was held back.
func (c *Check) openEpisode() string {
	since := *c.CheckedAt
	if i := len(c.History) - c.FailStreak + FailuresToOpen - 1; c.Kind == CheckHTTP && i >= 0 && i < len(c.History) {
		since = c.History[i].At
	}
	c.FailingSince, c.EpisodeID = &since, ids.New()
	return TopicCheckFailed
}

func (c *Check) episodeEvent(info *checkInfo) CheckEvent {
	return CheckEvent{
		WorkspaceID: info.place.WorkspaceID, ProjectID: info.place.ProjectID, StackID: info.stack.ID, StackName: info.stack.Name,
		CheckID: c.ID, CheckName: c.Name, Kind: c.Kind, Hostname: c.Hostname, EpisodeID: c.EpisodeID, Status: c.Status,
		StatusCode: c.StatusCode, StartedAt: *c.FailingSince,
	}
}

// certificateWarning warns once when a certificate comes within 21 days of expiry and once more within 7, and forgets
// both once a renewed one is served; nil when there is nothing to say.
func (s *Service) certificateWarning(c *Check, expires, now time.Time, info *checkInfo) (*eventbus.OutboxEvent, error) {
	if expires.IsZero() {
		return nil, nil
	}
	c.CertExpiresAt = &expires
	days := int(expires.Sub(now).Hours() / 24)
	warn := 0
	for _, d := range certWarnDays {
		if days < d {
			warn = d
		}
	}
	if warn == 0 || warn == c.CertWarned {
		c.CertWarned = warn
		return nil, nil
	}
	if info == nil {
		return nil, errNeedStack
	}
	c.CertWarned = warn
	return &eventbus.OutboxEvent{ID: ids.New(), Topic: TopicCertificateExpiring, Payload: CertificateEvent{
		WorkspaceID: info.place.WorkspaceID, ProjectID: info.place.ProjectID, StackID: info.stack.ID, StackName: info.stack.Name,
		CheckID: c.ID, Hostname: c.Hostname, ExpiresAt: expires, DaysLeft: max(days, 0),
	}}, nil
}

// checkStack reads the stack a check event is about, read only when one is written.
func (s *Service) checkStack(ctx context.Context, stackID string) (*Stack, ChecksChangedEvent, error) {
	stack, err := s.stacks.GetByID(ctx, stackID)
	if err != nil {
		return nil, ChecksChangedEvent{}, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	place, err := s.checkPlace(ctx, stack)
	return stack, place, err
}
