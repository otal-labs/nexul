package deploy

import (
	"context"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// CheckKind is what a check watches (ADR 0240): one of the stack's hostnames over HTTPS, or a ping from an outside job.
type CheckKind string

const (
	CheckHTTP      CheckKind = "http"
	CheckHeartbeat CheckKind = "heartbeat"
)

// CheckStatus is a check's newest result: all a person learns of a probe is up or down with the answer's status code,
// or that the address could not be reached, so nothing about the network behind it shows.
type CheckStatus string

const (
	CheckPending     CheckStatus = "pending"
	CheckUp          CheckStatus = "up"
	CheckDown        CheckStatus = "down"
	CheckUnreachable CheckStatus = "unreachable"
)

// The bounds a check lives in (ADR 0240).
const (
	// MaxWorkspaceChecks caps the checks across a workspace's stacks, so its probes stay a few a second at most.
	MaxWorkspaceChecks = 50
	// MinCheckInterval is the shortest a check waits between probes, and the shortest heartbeat period.
	MinCheckInterval = time.Minute
	// MaxHTTPInterval and MaxHeartbeatInterval are the longest; a daily or weekly job is a heartbeat.
	MaxHTTPInterval      = time.Hour
	MaxHeartbeatInterval = 7 * 24 * time.Hour
	// MaxCheckGrace is the longest a late heartbeat is waited for past its period.
	MaxCheckGrace = 24 * time.Hour
	// FailuresToOpen probes failing in a row open an episode and SuccessesToClose passing in a row close it, so a
	// blip of one or two minutes tells nobody; a heartbeat's grace is its tolerance, so one miss opens and one ping closes.
	FailuresToOpen   = 3
	SuccessesToClose = 2
	// checkHistory is how many results a check keeps, on its own row.
	checkHistory = 30
	// pingEvery is how often a heartbeat records a ping; more frequent pings are answered and dropped.
	pingEvery = 10 * time.Second
	// HeartbeatPath is where an outside job pings, followed by its check's token.
	HeartbeatPath = "/api/heartbeats/"
)

// certWarnDays are the days before a certificate expires at which its check warns, each once per certificate.
var certWarnDays = []int{21, 7}

// ErrCheckUnchanged is what a change to a check returns to leave the row as it was.
var ErrCheckUnchanged = errors.New("check unchanged")

// CheckResult is one probe or ping, as a check's history keeps it; how long an answer took is never kept.
type CheckResult struct {
	At     time.Time   `json:"at"`
	Status CheckStatus `json:"status"`
	Code   int         `json:"code,omitempty"`
}

// Check watches one thing about a stack from outside it. Its row holds its current state and its newest results, and an
// open episode is FailingSince: one opens after FailuresToOpen failures in a row and closes after SuccessesToClose.
type Check struct {
	ID       string    `json:"id"`
	StackID  string    `json:"stack_id"`
	Kind     CheckKind `json:"kind"`
	Name     string    `json:"name"`
	Hostname string    `json:"hostname,omitempty"`
	Path     string    `json:"path,omitempty"`
	// TokenHash is the SHA-256 of a heartbeat's token; the token itself is shown once and never kept.
	TokenHash       string        `json:"-"`
	IntervalSeconds int           `json:"interval_seconds"`
	GraceSeconds    int           `json:"grace_seconds"`
	Enabled         bool          `json:"enabled"`
	Status          CheckStatus   `json:"status"`
	StatusCode      int           `json:"status_code,omitempty"`
	CheckedAt       *time.Time    `json:"checked_at,omitempty"`
	NextRunAt       *time.Time    `json:"-"`
	FailStreak      int           `json:"-"`
	OkStreak        int           `json:"-"`
	FailingSince    *time.Time    `json:"failing_since,omitempty"`
	EpisodeID       string        `json:"-"`
	CertExpiresAt   *time.Time    `json:"cert_expires_at,omitempty"`
	CertWarned      int           `json:"-"`
	History         []CheckResult `json:"history"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
	// WorkspaceArchived is read with the due checks only.
	WorkspaceArchived bool `json:"-"`
}

func (c *Check) interval() time.Duration { return time.Duration(c.IntervalSeconds) * time.Second }
func (c *Check) grace() time.Duration    { return time.Duration(c.GraceSeconds) * time.Second }

// target is the address an HTTP check probes: always HTTPS on the stack's own hostname.
func (c *Check) target() string { return "https://" + c.Hostname + c.Path }

// CheckInput is a new check, or with Patch a change to one: nil fields keep their value.
type CheckInput struct {
	Kind            CheckKind `json:"kind,omitempty" enum:"http,heartbeat" jsonschema:"http probes a hostname; heartbeat waits on pings."`
	Name            *string   `json:"name,omitempty" jsonschema:"A label."`
	Hostname        *string   `json:"hostname,omitempty" jsonschema:"From check_hostnames."`
	Path            *string   `json:"path,omitempty" jsonschema:"Default /."`
	IntervalSeconds *int      `json:"interval_seconds,omitempty" jsonschema:"Seconds, 60 up."`
	GraceSeconds    *int      `json:"grace_seconds,omitempty" jsonschema:"Seconds a ping may be late."`
	Enabled         *bool     `json:"enabled,omitempty" jsonschema:"Starts false."`
	RotateToken     bool      `json:"rotate_token,omitempty" jsonschema:"New ping_url."`
}

// CheckSaved is a check after a create or change, with a heartbeat's ping URL when it was just made: shown this once.
type CheckSaved struct {
	*Check
	PingURL string `json:"ping_url,omitempty"`
}

// StackChecks is a stack's checks and the hostnames a new HTTP check may probe.
type StackChecks struct {
	Checks    []*Check `json:"checks"`
	Hostnames []string `json:"hostnames"`
	// PausedSince is set while the episodes of unreachable uptime checks are held back, on any stack (ADR 0360).
	PausedSince *time.Time `json:"paused_since,omitempty"`
}

// CheckEvent is the stack.check_failed and stack.check_recovered payload: an episode of a check opening or closing.
type CheckEvent struct {
	WorkspaceID string      `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string      `json:"project_id" jsonschema:"The stack's project."`
	StackID     string      `json:"stack_id" jsonschema:"The stack the check watches."`
	StackName   string      `json:"stack_name" jsonschema:"The stack's name."`
	CheckID     string      `json:"check_id" jsonschema:"The check."`
	CheckName   string      `json:"check_name" jsonschema:"The check's label."`
	Kind        CheckKind   `json:"kind" enum:"http,heartbeat" jsonschema:"What the check watches."`
	Hostname    string      `json:"hostname,omitempty" jsonschema:"The hostname an http check probes."`
	EpisodeID   string      `json:"episode_id" jsonschema:"The episode this event opens or closes."`
	Status      CheckStatus `json:"status" enum:"up,down,unreachable" jsonschema:"The newest result: up, down with status_code, or unreachable when no answer came."`
	StatusCode  int         `json:"status_code,omitempty" jsonschema:"The HTTP status of the newest answer; absent when none came."`
	StartedAt   time.Time   `json:"started_at" jsonschema:"When the episode opened."`
	EndedAt     *time.Time  `json:"ended_at,omitempty" jsonschema:"When it closed; sent only with stack.check_recovered."`
}

// CertificateEvent is the stack.check_certificate_expiring payload, sent once at 21 and once at 7 days per certificate.
type CertificateEvent struct {
	WorkspaceID string    `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string    `json:"project_id" jsonschema:"The stack's project."`
	StackID     string    `json:"stack_id" jsonschema:"The stack the check watches."`
	StackName   string    `json:"stack_name" jsonschema:"The stack's name."`
	CheckID     string    `json:"check_id" jsonschema:"The check that read the certificate."`
	Hostname    string    `json:"hostname" jsonschema:"The hostname the certificate was served for."`
	ExpiresAt   time.Time `json:"expires_at" jsonschema:"When the certificate expires."`
	DaysLeft    int       `json:"days_left" jsonschema:"Whole days until then."`
}

// CheckOffEvent is the stack.check_switched_off payload: a check switched itself off because its hostname no longer
// routes to its stack.
type CheckOffEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack the check watched."`
	StackName   string `json:"stack_name" jsonschema:"The stack's name."`
	CheckID     string `json:"check_id" jsonschema:"The check."`
	CheckName   string `json:"check_name" jsonschema:"The check's label."`
	Hostname    string `json:"hostname" jsonschema:"The hostname that no longer routes to the stack."`
}

// ChecksChangedEvent is the stack.checks_changed payload: a stack's checks were added, changed or removed, or one's
// status flipped; open pages refetch on it.
type ChecksChangedEvent struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace of the stack's project."`
	ProjectID   string `json:"project_id" jsonschema:"The stack's project."`
	StackID     string `json:"stack_id" jsonschema:"The stack whose checks changed."`
}

// CheckRepo is the persistence contract for checks; each write carries its events in the same transaction.
type CheckRepo interface {
	CreateCheck(ctx context.Context, c *Check, evts ...eventbus.OutboxEvent) error
	GetCheck(ctx context.Context, id string) (*Check, error)
	// CheckByToken is the check whose token hashes to hash, ErrNotFound when none does.
	CheckByToken(ctx context.Context, hash string) (*Check, error)
	ListChecks(ctx context.Context, stackID string) ([]*Check, error)
	CountChecksInWorkspace(ctx context.Context, workspaceID string) (int, error)
	// UpdateCheck reads the check inside one write transaction and hands it to change, then stores what change left
	// with the events it returns; ErrCheckUnchanged from change stores nothing. ErrNotFound when the check is gone.
	UpdateCheck(ctx context.Context, id string, change func(*Check) ([]eventbus.OutboxEvent, error)) (*Check, error)
	// DeleteCheck removes the check, keeping an open episode as ended at at.
	DeleteCheck(ctx context.Context, id string, at time.Time, evts ...eventbus.OutboxEvent) error
	// DueChecks are the enabled checks due by now, soonest first; NextCheckDue is when the soonest is, ok false with none.
	DueChecks(ctx context.Context, now time.Time, limit int) ([]*Check, error)
	NextCheckDue(ctx context.Context) (time.Time, bool, error)
	// ResumeChecks runs once at start: a heartbeat waits a full period and grace from now, since no ping could land
	// while the server was down, and an overdue uptime check is spread over the next minute instead of all at once.
	ResumeChecks(ctx context.Context, now time.Time) error
	// ReplanChecks brings back a check whose next time is further off than its own timing puts it, as one planned while the
	// machine's clock ran ahead: nothing would watch its stack until that date.
	ReplanChecks(ctx context.Context, now time.Time) error
	// UptimeReach is the newest result of every enabled uptime check, on every stack.
	UptimeReach(ctx context.Context) ([]CheckReach, error)
	// CheckPause is the stretch kept, nil outside one; SetCheckPause replaces it, or forgets it when p is nil.
	CheckPause(ctx context.Context) (*CheckPause, error)
	SetCheckPause(ctx context.Context, p *CheckPause, evts ...eventbus.OutboxEvent) error
}

// SetChecks wires check storage, the probe and the instance's address the ping URL starts with; unset, a stack has no
// checks and nothing probes.
func (s *Service) SetChecks(repo CheckRepo, probe Prober, instanceURL func(context.Context) (string, error)) {
	s.checks, s.probe, s.instanceURL = repo, probe, instanceURL
	s.checkWake = make(chan struct{}, 1)
	s.unanswered = map[string]bool{}
}

// nudgeChecks wakes the scheduler after a check was added or changed, which may make one due sooner; the scheduler's
// own result writes wake nothing.
func (s *Service) nudgeChecks() {
	select {
	case s.checkWake <- struct{}{}:
	default:
	}
}

// refuseTokenToApp keeps a heartbeat's ping URL, which writes a check's state, from anything but a person's own web
// session: a signed-in app's or a token's access ends when it is revoked, while the URL would not.
func refuseTokenToApp(ctx context.Context) error {
	a, ok := identity.ActorFromCtx(ctx)
	if !ok || a.OnOwnDevice() {
		return nil
	}
	return fmt.Errorf("%w: a heartbeat's ping URL is handed only to a person signed in to the web app; create or rotate it there", apperrs.ErrForbidden)
}

func (s *Service) requireChecks() error {
	if s.checks == nil {
		return fmt.Errorf("%w: checks are not available on this server", apperrs.ErrInvalid)
	}
	return nil
}

// ListChecks is a stack's checks, oldest first, with the hostnames a new HTTP check may probe.
func (s *Service) ListChecks(ctx context.Context, stackID string) (*StackChecks, error) {
	if err := s.requireChecks(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	checks, err := s.checks.ListChecks(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	if permissions.Refused(s.requireStack(ctx, stack, permissions.StacksWrite)) {
		for _, c := range checks {
			c.Path, _, _ = strings.Cut(c.Path, "?")
		}
	}
	hosts, err := s.stackHostnames(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	out := &StackChecks{Checks: checks, Hostnames: hosts}
	pause, err := s.checks.CheckPause(ctx)
	if err != nil {
		return nil, err
	}
	if pause != nil && pause.EndedAt == nil {
		out.PausedSince = &pause.Since
	}
	return out, nil
}

// stackHostnames are the hostnames the instance routes to the stack's containers, which are all an HTTP check may probe.
func (s *Service) stackHostnames(ctx context.Context, stackID string) ([]string, error) {
	if s.requests == nil {
		return nil, nil
	}
	routes, err := s.stackRoutes(ctx, stackID)
	if err != nil {
		return nil, err
	}
	hosts := make([]string, 0, len(routes))
	for _, r := range routes {
		hosts = append(hosts, r.Hostname)
	}
	slices.Sort(hosts)
	return slices.Compact(hosts), nil
}

// hostnamesByStack is stackHostnames for several stacks in one read.
func (s *Service) hostnamesByStack(ctx context.Context, stacks []*Stack) (map[string][]string, error) {
	out := make(map[string][]string, len(stacks))
	if s.requests == nil || len(stacks) == 0 {
		return out, nil
	}
	ids := make([]string, len(stacks))
	for i, st := range stacks {
		ids[i] = st.ID
	}
	containers, err := s.services.ListByStacks(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	stackOf := make(map[string]string, len(containers))
	for _, c := range containers {
		stackOf[c.ID] = c.StackID
	}
	routes, err := s.requests.sources.Routes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list routes: %w", err)
	}
	for _, r := range routes {
		if id := stackOf[r.ContainerID]; id != "" {
			out[id] = append(out[id], r.Hostname)
		}
	}
	return out, nil
}

// CreateCheck adds a check to a stack of a project, switched off unless the input switches it on.
func (s *Service) CreateCheck(ctx context.Context, stackID string, in CheckInput) (*CheckSaved, error) {
	if err := s.requireChecks(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	if stack.ProjectID == "" {
		return nil, fmt.Errorf("%w: checks need a stack in a project, whose people they tell", apperrs.ErrInvalid)
	}
	if in.Kind == CheckHeartbeat {
		if err := refuseTokenToApp(ctx); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	c := &Check{ID: ids.New(), StackID: stack.ID, Kind: in.Kind, Status: CheckPending, CreatedAt: now, UpdatedAt: now}
	token, err := s.shapeNewCheck(ctx, stack, c, in)
	if err != nil {
		return nil, err
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return nil, err
	}
	defer s.adding.Take(place.WorkspaceID)()
	n, err := s.checks.CountChecksInWorkspace(ctx, place.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if n >= MaxWorkspaceChecks {
		return nil, fmt.Errorf("%w: a workspace keeps at most %d checks; remove one first", apperrs.ErrInvalid, MaxWorkspaceChecks)
	}
	if err := s.checks.CreateCheck(ctx, c, s.checksChanged(place)); err != nil {
		return nil, err
	}
	s.nudgeChecks()
	return s.saved(ctx, c, token)
}

// shapeNewCheck fills c from in and validates it, and answers a heartbeat's new token.
func (s *Service) shapeNewCheck(ctx context.Context, stack *Stack, c *Check, in CheckInput) (string, error) {
	switch in.Kind {
	case CheckHTTP:
		c.IntervalSeconds, c.Path = 60, "/"
		set(&c.Hostname, in.Hostname)
		c.Hostname = strings.ToLower(strings.TrimSpace(c.Hostname))
		hosts, err := s.stackHostnames(ctx, stack.ID)
		if err != nil {
			return "", err
		}
		if !slices.Contains(hosts, c.Hostname) {
			return "", fmt.Errorf("%w: an http check probes one of the stack's own hostnames (%s)", apperrs.ErrInvalid, hostList(hosts))
		}
	case CheckHeartbeat:
		c.IntervalSeconds, c.GraceSeconds = 3600, 300
	default:
		return "", fmt.Errorf("%w: kind is http or heartbeat", apperrs.ErrInvalid)
	}
	if in.Kind != CheckHTTP && (in.Hostname != nil || in.Path != nil) {
		return "", fmt.Errorf("%w: only an http check takes a hostname or a path", apperrs.ErrInvalid)
	}
	if err := applyCheckInput(c, in, s.now().UTC()); err != nil {
		return "", err
	}
	if c.Kind != CheckHeartbeat {
		return "", nil
	}
	return newCheckToken(c), nil
}

func hostList(hosts []string) string {
	if len(hosts) == 0 {
		return "it has none; expose it first"
	}
	return strings.Join(hosts, ", ")
}

// applyCheckInput overlays the fields in sets and validates the result; switching a check on or off resets its state.
func applyCheckInput(c *Check, in CheckInput, now time.Time) error {
	waited := c.interval() + c.grace()
	set(&c.Name, in.Name)
	set(&c.Path, in.Path)
	set(&c.IntervalSeconds, in.IntervalSeconds)
	set(&c.GraceSeconds, in.GraceSeconds)
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		c.Name = defaultCheckName(c)
	}
	if err := validateCheck(c); err != nil {
		return err
	}
	if in.Enabled != nil && *in.Enabled != c.Enabled {
		switchCheck(c, *in.Enabled, now)
		return nil
	}
	c.retime(waited, now)
	return nil
}

// retime gives a check whose timing changed from waited its next time by the new one: a heartbeat a whole period from now, as
// one just switched on, and a probe no later than one interval from now.
func (c *Check) retime(waited time.Duration, now time.Time) {
	wait := c.interval() + c.grace()
	if c.NextRunAt == nil || wait == waited {
		return
	}
	next := now.Add(wait)
	if c.Kind == CheckHeartbeat || next.Before(*c.NextRunAt) {
		c.NextRunAt = &next
	}
}

func defaultCheckName(c *Check) string {
	if c.Kind == CheckHeartbeat {
		return "Heartbeat"
	}
	path, _, _ := strings.Cut(c.Path, "?")
	return c.Hostname + strings.TrimSuffix(path, "/")
}

func validateCheck(c *Check) error {
	if len([]rune(c.Name)) > 80 {
		return fmt.Errorf("%w: a check's name is at most 80 characters", apperrs.ErrInvalid)
	}
	most := MaxHTTPInterval
	if c.Kind == CheckHeartbeat {
		most = MaxHeartbeatInterval
	}
	if c.interval() < MinCheckInterval || c.interval() > most {
		return fmt.Errorf("%w: interval_seconds is %d to %d", apperrs.ErrInvalid, int(MinCheckInterval.Seconds()), int(most.Seconds()))
	}
	if c.GraceSeconds < 0 || c.grace() > MaxCheckGrace || (c.Kind != CheckHeartbeat && c.GraceSeconds != 0) {
		return fmt.Errorf("%w: grace_seconds is 0 to %d, for a heartbeat only", apperrs.ErrInvalid, int(MaxCheckGrace.Seconds()))
	}
	if c.Kind == CheckHTTP {
		return validateCheckPath(c.Path)
	}
	return nil
}

// validateCheckPath takes a path and query on the stack's own host, never another host, scheme or fragment.
func validateCheckPath(path string) error {
	bad := fmt.Errorf("%w: path starts with / and holds a path and query only, at most 512 characters", apperrs.ErrInvalid)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || utf8.RuneCountInString(path) > 512 || strings.ContainsAny(path, "#\\") ||
		strings.ContainsFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad
	}
	u, err := url.ParseRequestURI(path)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return bad
	}
	return nil
}

// switchCheck turns c on, due now (a heartbeat a period and its grace from now), or off, which ends an open episode with
// no recovered event: it did not recover, nothing watches it any more.
func switchCheck(c *Check, on bool, now time.Time) {
	c.Enabled = on
	c.FailStreak, c.OkStreak, c.FailingSince, c.EpisodeID = 0, 0, nil, ""
	c.Status, c.StatusCode = CheckPending, 0
	c.NextRunAt = nil
	if !on {
		return
	}
	// Up to a minute's spread, so checks switched on together do not probe in lockstep.
	next := now.Add(mrand.N(time.Minute))
	if c.Kind == CheckHeartbeat {
		next = now.Add(c.interval() + c.grace())
	}
	c.NextRunAt = &next
}

// newCheckToken makes c a ping token and keeps only its hash.
func newCheckToken(c *Check) string {
	token := crypto.RandomToken(32)
	c.TokenHash = crypto.Digest(token)
	redact.Learn(token)
	return token
}

// saved answers c, with the ping URL of a token just made.
func (s *Service) saved(ctx context.Context, c *Check, token string) (*CheckSaved, error) {
	out := &CheckSaved{Check: c}
	if token == "" {
		return out, nil
	}
	out.PingURL = HeartbeatPath + token
	if s.instanceURL == nil {
		return out, nil
	}
	base, err := s.instanceURL(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the instance URL: %w", err)
	}
	out.PingURL = strings.TrimRight(base, "/") + out.PingURL
	return out, nil
}

// UpdateCheck changes a check of the stack: its name, path, timing, switch, or a heartbeat's token.
func (s *Service) UpdateCheck(ctx context.Context, stackID, checkID string, in CheckInput) (*CheckSaved, error) {
	if err := s.requireChecks(); err != nil {
		return nil, err
	}
	if in.RotateToken {
		if err := refuseTokenToApp(ctx); err != nil {
			return nil, err
		}
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return nil, err
	}
	var token string
	c, err := s.checks.UpdateCheck(ctx, checkID, func(c *Check) ([]eventbus.OutboxEvent, error) {
		if c.StackID != stack.ID {
			return nil, fmt.Errorf("%w: check %s", apperrs.ErrNotFound, checkID)
		}
		if err := patchAllowed(c, in); err != nil {
			return nil, err
		}
		now := s.now().UTC()
		if err := applyCheckInput(c, in, now); err != nil {
			return nil, err
		}
		if in.RotateToken {
			token = newCheckToken(c)
		}
		c.UpdatedAt = now
		return []eventbus.OutboxEvent{s.checksChanged(place)}, nil
	})
	if err != nil {
		return nil, err
	}
	s.nudgeChecks()
	return s.saved(ctx, c, token)
}

// patchAllowed refuses a change to what a check is: its kind and hostname, and fields its kind does not take.
func patchAllowed(c *Check, in CheckInput) error {
	if in.Kind != "" && in.Kind != c.Kind {
		return fmt.Errorf("%w: a check's kind never changes; add another", apperrs.ErrInvalid)
	}
	if c.Kind != CheckHTTP && (in.Hostname != nil || in.Path != nil) {
		return fmt.Errorf("%w: only an http check takes a hostname or a path", apperrs.ErrInvalid)
	}
	if in.Hostname != nil && *in.Hostname != c.Hostname {
		return fmt.Errorf("%w: a check's hostname never changes; add another", apperrs.ErrInvalid)
	}
	if in.RotateToken && c.Kind != CheckHeartbeat {
		return fmt.Errorf("%w: only a heartbeat has a ping URL to rotate", apperrs.ErrInvalid)
	}
	return nil
}

// DeleteCheck removes a check; its crash ticket, if any, stays as it is.
func (s *Service) DeleteCheck(ctx context.Context, stackID, checkID string) error {
	if err := s.requireChecks(); err != nil {
		return err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	c, err := s.checks.GetCheck(ctx, checkID)
	if err != nil {
		return err
	}
	if c.StackID != stack.ID {
		return fmt.Errorf("%w: check %s", apperrs.ErrNotFound, checkID)
	}
	place, err := s.checkPlace(ctx, stack)
	if err != nil {
		return err
	}
	if err := s.checks.DeleteCheck(ctx, c.ID, s.now().UTC(), s.checksChanged(place)); err != nil {
		return err
	}
	// One check fewer may end a pause.
	s.nudgeChecks()
	return nil
}

// RecordHeartbeat notes a ping on the check token belongs to. An unknown token, a switched-off check and a ping inside
// pingEvery of the last are all answered alike and change nothing, so a caller learns nothing about which it was.
func (s *Service) RecordHeartbeat(ctx context.Context, token string) error {
	if s.checks == nil || token == "" || len(token) > 128 {
		return nil
	}
	c, err := s.checks.CheckByToken(ctx, crypto.Digest(token))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := s.now().UTC()
	if !c.Enabled || (c.CheckedAt != nil && now.Sub(*c.CheckedAt).Abs() < pingEvery && c.Status == CheckUp) {
		return nil
	}
	err = s.updateCheck(ctx, c, func(c *Check, info *checkInfo) ([]eventbus.OutboxEvent, error) {
		if !c.Enabled || c.Kind != CheckHeartbeat {
			return nil, ErrCheckUnchanged
		}
		next := now.Add(c.interval() + c.grace())
		c.NextRunAt = &next
		return s.applyResult(c, CheckResult{At: now, Status: CheckUp}, info)
	})
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	return err
}

// checkPlace is where a stack's check events belong.
func (s *Service) checkPlace(ctx context.Context, stack *Stack) (ChecksChangedEvent, error) {
	p := ChecksChangedEvent{ProjectID: stack.ProjectID, StackID: stack.ID}
	if stack.ProjectID == "" || s.projects == nil {
		return p, nil
	}
	ws, err := s.projects.WorkspaceOf(ctx, stack.ProjectID)
	if err != nil {
		return p, fmt.Errorf("find workspace of project %s: %w", stack.ProjectID, err)
	}
	p.WorkspaceID = ws
	return p, nil
}

func (s *Service) checksChanged(place ChecksChangedEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChecksChanged, Payload: place}
}
