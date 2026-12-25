package automations

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/auditnote"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// maxDryRunsPerHost is how many dry runs one automations host has waiting and running at once.
	maxDryRunsPerHost = 2
	// dryRunPickup is how long a host may take to fetch a dry run: two of its polls and some.
	dryRunPickup = 25 * time.Second
	// dryRunLength is how long after that its report may take: the host ends the code after 33 seconds.
	dryRunLength = 50 * time.Second
	// dryRunEvents is how many past events the picker lists, out of the newest dryRunScan of their topics.
	dryRunEvents = 20
	dryRunScan   = 200
	// What a report may hold; the host keeps to less.
	maxDryRunCalls = 200
	maxDryRunText  = 16 << 10
	maxDryRunLogs  = 128 << 10
)

// DryRunWarning is what every answer says about how far a dry run holds the code back (ADR 0500).
const DryRunWarning = "Not a full lock: this stops and lists Nexul calls, web requests and the usual ways to open a connection or start a program. " +
	"Code that finds another way out is not stopped, and could use the automations' own sign-in on that computer."

// DryRunRequest names what to dry run: a version, the active one when empty, on a past event or a topic's sample.
type DryRunRequest struct {
	VersionID string `json:"version_id,omitempty" jsonschema:"Omitted, the active version."`
	EventID   string `json:"event_id,omitempty" jsonschema:"From automation_list with events."`
	Topic     string `json:"topic,omitempty" jsonschema:"Instead of event_id: runs on its sample."`
}

// DryRunJob is a dry run as its host is handed it. It holds the secrets' names, never a value.
type DryRunJob struct {
	ID           string `json:"id"`
	Token        string `json:"token"`
	AutomationID string `json:"automation_id"`
	// WorkspaceID is what the host checks its secrets manager token against, as it does for a worker (ADR 0182).
	WorkspaceID  string          `json:"workspace_id"`
	Code         string          `json:"code"`
	Topic        string          `json:"topic"`
	Sample       bool            `json:"sample"`
	Payload      json.RawMessage `json:"payload,omitempty"`
	ConfigValues json.RawMessage `json:"config_values"`
	SecretNames  []string        `json:"secret_names"`
}

// DryRunCall is one call the code made: a real read of the API, or one that was listed and answered with a made-up answer.
type DryRunCall struct {
	// Kind is api, web, connection or program.
	Kind   string `json:"kind"`
	Method string `json:"method"`
	Target string `json:"target"`
	Body   string `json:"body,omitempty"`
	Status int    `json:"status,omitempty"`
	MadeUp bool   `json:"made_up"`
	// OutOfScope marks a listed API call the automation's scopes refuse, so a real run would get a 403 there.
	OutOfScope bool `json:"out_of_scope,omitempty"`
}

// DryRunReport is what the host says the code did.
type DryRunReport struct {
	// Outcome is success, or failure for a handler that threw, timed out or returned anything but true.
	Outcome    RunOutcome   `json:"outcome"`
	Returned   string       `json:"returned,omitempty"`
	Error      string       `json:"error,omitempty"`
	DurationMS int64        `json:"duration_ms"`
	Logs       string       `json:"logs"`
	Calls      []DryRunCall `json:"calls"`
	// Truncated says the code logged or called more than is kept.
	Truncated bool `json:"truncated"`
}

// DryRun is a dry run's answer. Nothing of it is stored.
type DryRun struct {
	Version VersionInfo `json:"version"`
	Event   DryRunEvent `json:"event"`
	DryRunReport
	Warning string `json:"warning"`
}

// DryRunEvent is a past event to dry run on, or with no id a topic's sample.
type DryRunEvent struct {
	ID    string `json:"id,omitempty"`
	Topic string `json:"topic"`
	// Subject is what the event is about, by its key, title or name.
	Subject   string     `json:"subject,omitempty"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// DryRunEvents is what a version can be dry run on: the topics its code names, and the newest events of them.
type DryRunEvents struct {
	Topics []string      `json:"topics"`
	Events []DryRunEvent `json:"events"`
}

// PastEvents reads the event log backwards.
type PastEvents interface {
	// Newest returns up to limit of the newest events on any of topics, newest first.
	Newest(ctx context.Context, topics []string, limit int) ([]LogEvent, error)
	// Event returns the event with id, or apperrs.ErrNotFound.
	Event(ctx context.Context, id string) (*LogEvent, error)
}

// DryRunDeps are what a dry run reads besides the automation.
type DryRunDeps struct {
	Automations *Service
	Versions    VersionsRepo
	Events      PastEvents
	Scope       EventScope
	Audience    EventAudience
	// CallerShown is ev's payload as the caller on ctx is shown it, false when they may not read its subject.
	CallerShown func(ctx context.Context, ev LogEvent) (shown []byte, ok bool, err error)
	// Topics is the event catalog.
	Topics []string
}

// DryRunService runs a version's code on an event with every write listed and none made (ADR 0500).
type DryRunService struct {
	DryRunDeps
	jobs *dryRunJobs
}

// NewDryRunService wires the dry runs, and their tokens into the gateway.
func NewDryRunService(deps DryRunDeps) *DryRunService {
	jobs := &dryRunJobs{live: map[string]*dryRunJob{}}
	deps.Automations.dryRuns = jobs
	return &DryRunService{DryRunDeps: deps, jobs: jobs}
}

// dryRunJobs are the dry runs someone waits on, in memory only: a restart ends the wait and the token with it.
type dryRunJobs struct {
	mu   sync.Mutex
	live map[string]*dryRunJob
}

type dryRunJob struct {
	spec      DryRunJob
	tokenHash string
	hostID    string
	taken     chan struct{}
	isTaken   bool
	// done holds the host's report, or why there will be none.
	done chan dryRunEnd
}

type dryRunEnd struct {
	report DryRunReport
	err    error
}

// add registers a job unless its host has as many as it may.
func (j *dryRunJobs) add(job *dryRunJob) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	onHost := 0
	for _, other := range j.live {
		if other.hostID == job.hostID {
			onHost++
		}
	}
	if onHost >= maxDryRunsPerHost {
		return apperrs.WithCode("dry_runs_busy", fmt.Errorf("%w: this automations host already has %d dry runs going; try again when one ends", apperrs.ErrConflict, maxDryRunsPerHost))
	}
	j.live[job.spec.ID] = job
	return nil
}

// remove forgets a job, which ends its token.
func (j *dryRunJobs) remove(id string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.live, id)
}

// automationOf is the automation whose running dry run holds the token with this hash; "" for any other token, and for
// one no host has fetched yet.
func (j *dryRunJobs) automationOf(tokenHash string) string {
	if j == nil {
		return ""
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, job := range j.live {
		if job.isTaken && job.tokenHash == tokenHash {
			return job.spec.AutomationID
		}
	}
	return ""
}

// take hands the host its waiting jobs, once each. A host that runs none is too old, so its jobs end here.
func (j *dryRunJobs) take(host *Host, runsThem bool) []DryRunJob {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []DryRunJob
	for _, job := range j.live {
		if job.hostID != host.ID || job.isTaken {
			continue
		}
		job.isTaken = true
		if !runsThem {
			job.done <- dryRunEnd{err: fmt.Errorf("%w: the automations host %s is older than dry runs; update Nexul on %s", apperrs.ErrConflict, host.Name, host.Machine)}
			continue
		}
		close(job.taken)
		out = append(out, job.spec)
	}
	return out
}

// finish hands a report to whoever waits; false when nobody does, or the job is not this host's.
func (j *dryRunJobs) finish(hostID, id string, report DryRunReport) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	job := j.live[id]
	if job == nil || job.hostID != hostID || !job.isTaken {
		return false
	}
	select {
	case job.done <- dryRunEnd{report: report}:
		return true
	default:
		return false
	}
}

// Run dry runs a version on the automation's host and waits for the answer. It takes what merging the version takes, since
// it runs that version's code there. A switched-off automation can be dry run; one whose token would be refused for any
// other reason cannot.
func (s *DryRunService) Run(ctx context.Context, actorID, automationID string, req DryRunRequest) (*DryRun, error) {
	a, err := s.Automations.getChecked(ctx, actorID, automationID, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	host, err := s.hostFor(ctx, a)
	if err != nil {
		return nil, err
	}
	version, err := s.version(ctx, a.ID, req.VersionID, false)
	if err != nil {
		return nil, err
	}
	event, payload, err := s.event(ctx, a, req)
	if err != nil {
		return nil, err
	}
	secrets, err := s.secretNames(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	// The prefix and length are those of a token redact masks.
	token := tokenPrefix + "dry_" + crypto.RandomToken(32)
	job := &dryRunJob{
		spec: DryRunJob{
			ID: ids.New(), Token: token, AutomationID: a.ID, WorkspaceID: a.WorkspaceID, Code: version.Code, Topic: event.Topic, Sample: event.ID == "", Payload: payload,
			ConfigValues: a.ConfigValues, SecretNames: secrets,
		},
		tokenHash: crypto.Digest(token), hostID: host.ID, taken: make(chan struct{}), done: make(chan dryRunEnd, 1),
	}
	if err := s.jobs.add(job); err != nil {
		return nil, err
	}
	defer func() {
		s.jobs.remove(job.spec.ID)
		select {
		case <-job.taken:
			auditnote.Ran(ctx, fmt.Sprintf("version %s (code sha256 %s)", version.ID, crypto.Digest(version.Code)))
		default:
		}
	}()
	report, err := job.wait(ctx, host.Name)
	if err != nil {
		return nil, err
	}
	return &DryRun{Version: versionInfo(*version), Event: event, DryRunReport: s.shown(report, a.Scopes), Warning: DryRunWarning}, nil
}

func (job *dryRunJob) wait(ctx context.Context, hostName string) (DryRunReport, error) {
	timer := time.NewTimer(dryRunPickup)
	defer timer.Stop()
	taken := job.taken
	late := fmt.Errorf("%w: the automations host %s did not fetch the dry run; is it running?", apperrs.ErrConflict, hostName)
	for {
		select {
		case <-ctx.Done():
			return DryRunReport{}, ctx.Err()
		case <-taken:
			taken = nil
			timer.Reset(dryRunLength)
			late = fmt.Errorf("%w: the automations host %s did not answer the dry run", apperrs.ErrConflict, hostName)
		case end := <-job.done:
			return end.report, end.err
		case <-timer.C:
			return DryRunReport{}, late
		}
	}
}

// hostFor is the connected host the automation runs on, once nothing refuses the automation there.
func (s *DryRunService) hostFor(ctx context.Context, a *Automation) (*Host, error) {
	if a.WorkspaceArchived {
		return nil, fmt.Errorf("%w: the automation's workspace is archived", apperrs.ErrConflict)
	}
	if a.CreatorInactive {
		return nil, fmt.Errorf("%w: the account that made the automation is not active", apperrs.ErrConflict)
	}
	if a.TokenRevokedAt != nil {
		return nil, fmt.Errorf("%w: the automation's token is revoked; mint a new one first", apperrs.ErrConflict)
	}
	hosts := s.Automations.hosts
	if hosts == nil {
		return nil, fmt.Errorf("%w: automations hosts are not available", apperrs.ErrConflict)
	}
	// Switching an automation on checks this; a dry run takes its code to the host without that.
	if err := hosts.requirePlaceable(ctx, a.HostID, a.WorkspaceID); err != nil {
		return nil, err
	}
	host, err := hosts.hostOf(ctx, a.HostID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: no automations host is set up to run it", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, fmt.Errorf("read the automation's host: %w", err)
	}
	if hosts.now().Sub(host.LastSeen) >= hostOnlineWindow {
		return nil, fmt.Errorf("%w: the automations host %s is offline", apperrs.ErrConflict, host.Name)
	}
	return host, nil
}

// version is the one id names, else the active one. Without either, orPending picks the pending one, which is only read:
// running it takes its id, so whoever approves the call knows unmerged code runs, and which (ADR 0332).
func (s *DryRunService) version(ctx context.Context, automationID, id string, orPending bool) (*Version, error) {
	if id != "" {
		v, err := s.Versions.Get(ctx, automationID, id)
		if err != nil {
			return nil, fmt.Errorf("get version %s of automation %s: %w", id, automationID, err)
		}
		return v, nil
	}
	v, err := s.Versions.Active(ctx, automationID)
	if errors.Is(err, apperrs.ErrNotFound) && !orPending {
		return nil, fmt.Errorf("%w: this automation has no active version; pass a pending one's id as version_id", apperrs.ErrConflict)
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		v, err = s.Versions.Pending(ctx, automationID)
	}
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: no code was pushed to this automation yet", apperrs.ErrConflict)
	}
	if err != nil {
		return nil, fmt.Errorf("get the version to dry run: %w", err)
	}
	return v, nil
}

// event is the past event or the sample asked for, with the payload the automation would be handed.
func (s *DryRunService) event(ctx context.Context, a *Automation, req DryRunRequest) (DryRunEvent, json.RawMessage, error) {
	if (req.EventID == "") == (req.Topic == "") {
		return DryRunEvent{}, nil, fmt.Errorf("%w: pick a past event with event_id, or a topic to run on its sample", apperrs.ErrInvalid)
	}
	if req.Topic != "" {
		if !slices.Contains(s.Topics, req.Topic) {
			return DryRunEvent{}, nil, fmt.Errorf("%w: no event has the topic %q", apperrs.ErrInvalid, req.Topic)
		}
		return DryRunEvent{Topic: req.Topic}, nil, nil
	}
	ev, err := s.Events.Event(ctx, req.EventID)
	if err != nil {
		return DryRunEvent{}, nil, fmt.Errorf("get event %s: %w", req.EventID, err)
	}
	shown, err := s.showsBoth(ctx, a, ev)
	if err != nil {
		return DryRunEvent{}, nil, err
	}
	if !shown {
		return DryRunEvent{}, nil, fmt.Errorf("%w: event %s", apperrs.ErrNotFound, req.EventID)
	}
	return pastEvent(ev), ev.Payload, nil
}

// showsBoth reports whether the automation hears ev and the caller is shown the very same of it: the code can print what
// it is handed, and an event such as a comment on a doc can hold a quote only one of them may read. It leaves in ev the
// payload both see.
func (s *DryRunService) showsBoth(ctx context.Context, a *Automation, ev *LogEvent) (bool, error) {
	callers, ok, err := s.CallerShown(ctx, *ev)
	if err != nil || !ok {
		return false, err
	}
	heard, err := hears(ctx, s.Scope, s.Audience, a, ev)
	return heard && sameJSON(callers, ev.Payload), err
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// secretNames are the workspace's secrets by name: the values stay here.
func (s *DryRunService) secretNames(ctx context.Context, workspaceID string) ([]string, error) {
	if s.Automations.pool == nil {
		return []string{}, nil
	}
	pool, err := s.Automations.pool.Pool(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("read the workspace's secret names: %w", err)
	}
	names := make([]string, len(pool))
	for i, secret := range pool {
		names[i] = secret.Name
	}
	return names, nil
}

// ListEvents lists what a version can be dry run on. Its topics are those its code names, since a version that never ran
// has announced none; code that names none has what the automation announced.
func (s *DryRunService) ListEvents(ctx context.Context, actorID, automationID, versionID string) (*DryRunEvents, error) {
	a, err := s.Automations.getChecked(ctx, actorID, automationID, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	version, err := s.version(ctx, a.ID, versionID, true)
	if err != nil {
		return nil, err
	}
	out := &DryRunEvents{Topics: []string{}, Events: []DryRunEvent{}}
	for _, topic := range s.Topics {
		if strings.Contains(version.Code, `"`+topic+`"`) || strings.Contains(version.Code, `'`+topic+`'`) {
			out.Topics = append(out.Topics, topic)
		}
	}
	if len(out.Topics) == 0 {
		out.Topics = append(out.Topics, a.Subscriptions...)
	}
	newest, err := s.Events.Newest(ctx, out.Topics, dryRunScan)
	if err != nil {
		return nil, fmt.Errorf("list events to dry run on: %w", err)
	}
	for i := range newest {
		if len(out.Events) == dryRunEvents {
			break
		}
		shown, err := s.showsBoth(ctx, a, &newest[i])
		if err != nil {
			return nil, err
		}
		if shown {
			out.Events = append(out.Events, pastEvent(&newest[i]))
		}
	}
	return out, nil
}

func pastEvent(ev *LogEvent) DryRunEvent {
	at := ev.CreatedAt
	return DryRunEvent{ID: ev.ID, Topic: ev.Topic, Subject: eventSubject(ev.Payload), CreatedAt: &at}
}

// eventSubject reads what an event is about from its payload, "REF-12 Broken login": the payload's own fields, else those
// of the first record in it that has any.
func eventSubject(payload json.RawMessage) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil {
		return ""
	}
	if own := recordSubject(payload); own != "" {
		return own
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if nested := recordSubject(fields[name]); nested != "" {
			return nested
		}
	}
	return ""
}

func recordSubject(raw json.RawMessage) string {
	var p struct{ Key, Title, Name string }
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	return strings.TrimSpace(p.Key + " " + cmp.Or(p.Title, p.Name))
}

// Take authenticates a host by its credential and hands it the dry runs waiting for it.
func (s *DryRunService) Take(ctx context.Context, credential string, runsThem bool) ([]DryRunJob, error) {
	s.jobs.mu.Lock()
	none := len(s.jobs.live) == 0
	s.jobs.mu.Unlock()
	if none {
		return nil, nil
	}
	host, _, err := s.Automations.hosts.liveHost(ctx, credential)
	if err != nil {
		return nil, err
	}
	return s.jobs.take(host, runsThem), nil
}

// Report takes a host's report of one of its dry runs; one nobody waits for any more is not found.
func (s *DryRunService) Report(ctx context.Context, credential, id string, report DryRunReport) error {
	host, _, err := s.Automations.hosts.liveHost(ctx, credential)
	if err != nil {
		return err
	}
	if report.Outcome != RunOutcomeSuccess && report.Outcome != RunOutcomeFailure {
		return fmt.Errorf("%w: a dry run ends in success or failure", apperrs.ErrInvalid)
	}
	if !s.jobs.finish(host.ID, id, report) {
		return fmt.Errorf("%w: no dry run %s waits for a report", apperrs.ErrNotFound, id)
	}
	return nil
}

// shown is the report as a person reads it: cut to size, every secret masked, and each listed API call marked when the
// automation's scopes refuse it.
func (s *DryRunService) shown(r DryRunReport, scopes []string) DryRunReport {
	text := func(v string, most int) string {
		if len(v) > most {
			v, r.Truncated = strings.ToValidUTF8(v[:most], ""), true
		}
		return redact.Tokens(v)
	}
	r.Returned, r.Error, r.Logs = text(r.Returned, maxDryRunText), text(r.Error, maxDryRunText), text(r.Logs, maxDryRunLogs)
	if len(r.Calls) > maxDryRunCalls {
		r.Calls, r.Truncated = r.Calls[:maxDryRunCalls], true
	}
	calls := make([]DryRunCall, 0, len(r.Calls))
	for _, c := range r.Calls {
		path, _, _ := strings.Cut(c.Target, "?")
		c.OutOfScope = c.Kind == "api" && c.MadeUp && s.Automations.requireScope != nil && s.Automations.requireScope(c.Method, path, scopes) != nil
		c.Method, c.Target, c.Body = text(c.Method, 100), text(c.Target, maxDryRunText), text(c.Body, maxDryRunText)
		calls = append(calls, c)
	}
	r.Calls = calls
	return r
}
