package tickets

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/time/rate"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Limits on what a CI report stores and how often it lands (ADR 0280); everything in a report is any contributor's text.
const (
	CIReportMaxBytes = 10 << 20
	ciKeptPerProject = 500
	ciFailedKept     = 50
	ciNameRunes      = 300
	ciMessageRunes   = 1000
	ciSuiteRunes     = 60
	ciBranchRunes    = 255
	ciURLRunes       = 500
	ciReportsPerSec  = 2
	ciReportBurst    = 10
	// ciParses is how many reports the server parses at once; the next waits up to ciParseWait, then gets a 429.
	ciParses    = 2
	ciParseWait = 5 * time.Second
	// An agent reads each suite's newest report with its first failed tests, as the web shows, never all 50.
	ciAgentFailures = 5
	ciAgentReports  = 10
	ciMaxCount      = 10_000_000
	ciTokenPrefix   = "nxci_"
	ciCauseReport   = "report"
)

var (
	ciRepository = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}/[A-Za-z0-9_.-]{1,100}$`)
	ciCommit     = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// CIReport is one suite's test report on a commit, as a project's CI sent it: its counts and failed tests, never its
// passes or logs. Stale is set once the ticket's pull request heads moved past its commit.
type CIReport struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"-"`
	Repository  string         `json:"repository"`
	Commit      string         `json:"commit"`
	Branch      string         `json:"branch,omitempty"`
	Suite       string         `json:"suite"`
	Tests       int            `json:"tests"`
	Passed      int            `json:"passed"`
	Failed      int            `json:"failed"`
	Skipped     int            `json:"skipped"`
	Pending     int            `json:"pending"`
	Other       int            `json:"other"`
	DurationMS  int64          `json:"duration_ms"`
	RunURL      string         `json:"run_url,omitempty"`
	FailedTests []CIFailedTest `json:"failed_tests"`
	// MoreFailed counts the failed tests an agent's short form leaves out; the full form lists every one kept.
	MoreFailed int `json:"more_failed,omitempty"`
	// Ran names the tracked tests the report says passed: a test it does not list ran nowhere as far as Nexul knows.
	Ran       map[string]bool `json:"-"`
	CreatedAt time.Time       `json:"created_at"`
	Stale     bool            `json:"stale"`
}

// CIFailedTest is a failed test's name and message, plain text cut to length.
type CIFailedTest struct {
	Name    string `json:"name"`
	Message string `json:"message,omitempty"`
	// Flakiness is read from the test's kept runs when a ticket shows it (ADR 0284), never stored with the report.
	Flakiness *Flakiness `json:"flakiness,omitempty"`
}

// CIReportsSetting says whether a project takes CI reports; Token is set only in the answer that turned them on.
type CIReportsSetting struct {
	Enabled   bool       `json:"enabled"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	Token     string     `json:"token,omitempty"`
}

// CIReportTarget names what a report is about, from the request's query or the report's own environment.
type CIReportTarget struct {
	Repository string
	Commit     string
	Branch     string
	Suite      string
	RunURL     string
	// watch names the tracked tests whose pass the parse notes, at most the project's kept tests (ADR 0284).
	watch map[string]bool
}

// CIReported is what a stored report answers: its id and how many of the project's tickets show it.
type CIReported struct {
	ID      string `json:"id"`
	Tickets int    `json:"tickets"`
}

// CIReportStore keeps a project's report token and its reports.
type CIReportStore interface {
	// CIReportsSince is when the project's token was made, or ErrNotFound when reports are off.
	CIReportsSince(ctx context.Context, projectID string) (time.Time, error)
	// SetCIReportToken replaces the project's token hash; an empty hash removes it.
	SetCIReportToken(ctx context.Context, projectID, hash, by string, at time.Time) error
	// ProjectOfCIReportToken is the project whose token hashes to hash, or ErrNotFound.
	ProjectOfCIReportToken(ctx context.Context, hash string) (string, error)
	// SaveCIReport replaces the report on the same commit and suite, keeps the project's newest keep, writes the suite's
	// test runs runs makes of its kept ones, keeping the project's newest ciTestsKept, and writes evts and runs' events.
	SaveCIReport(ctx context.Context, r CIReport, keep int, runs RunsStep, evts ...eventbus.OutboxEvent) error
	// CITestRunsOf reads a project's kept test runs by repository, branch, suite and name.
	CITestRunsOf(ctx context.Context, projectID string, keys [][4]string) ([]CITestRun, error)
	// CITestNames names the tests tracked on a repository's branch, which a report there watches for passes.
	CITestNames(ctx context.Context, projectID, repository, branch string) (map[string]bool, error)
	// CIReportsOn reads a project's reports on any of commits or branches of repositories, newest first.
	CIReportsOn(ctx context.Context, projectID string, repositories, commits, branches []string) ([]CIReport, error)
	// TicketsOnRepository names a project's tickets with a live pull request on repository whose head is commit, and
	// those linked to branch on it.
	TicketsOnRepository(ctx context.Context, projectID, repository, commit, branch string) (byHead, byBranch []string, err error)
}

// SetCIReports wires report storage; unwired, no project can turn reports on and the ingest route answers 401.
func (s *Service) SetCIReports(store CIReportStore) {
	s.ci = store
	s.ciLimits = map[string]*rate.Limiter{}
	s.ciParse = make(chan struct{}, ciParses)
}

// CIReports says whether a project takes CI reports.
func (s *Service) CIReports(ctx context.Context, projectID string) (*CIReportsSetting, error) {
	if err := s.require(ctx, projectID, permissions.ProjectsRead); err != nil {
		return nil, fmt.Errorf("ci reports of project %s: %w", projectID, err)
	}
	if s.ci == nil {
		return &CIReportsSetting{}, nil
	}
	at, err := s.ci.CIReportsSince(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &CIReportsSetting{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("ci reports of project %s: %w", projectID, err)
	}
	return &CIReportsSetting{Enabled: true, CreatedAt: &at}, nil
}

// SetCIReportsOn turns a project's CI reports on, answering a new token once, or off, revoking it. Turning on is a
// person's own web session's alone: the token outlives any app's or token's access, as a heartbeat's URL does.
func (s *Service) SetCIReportsOn(ctx context.Context, projectID string, on bool) (*CIReportsSetting, error) {
	if err := s.require(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return nil, fmt.Errorf("set ci reports of project %s: %w", projectID, err)
	}
	if s.ci == nil {
		return nil, fmt.Errorf("%w: CI reports are not available on this server", apperrs.ErrInvalid)
	}
	if !on {
		if err := s.ci.SetCIReportToken(ctx, projectID, "", "", time.Time{}); err != nil {
			return nil, fmt.Errorf("turn off ci reports of project %s: %w", projectID, err)
		}
		return &CIReportsSetting{}, nil
	}
	a, ok := identity.ActorFromCtx(ctx)
	if !ok || !a.OnOwnDevice() {
		return nil, fmt.Errorf("%w: a CI report token is handed only to a person signed in to the web app; turn reports on there", apperrs.ErrForbidden)
	}
	if current, err := s.CIReports(ctx, projectID); err != nil || current.Enabled {
		return current, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("make a ci report token: %w", err)
	}
	token := ciTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	at := s.now().UTC().Truncate(time.Second)
	if err := s.ci.SetCIReportToken(ctx, projectID, hashCIToken(token), a.ID, at); err != nil {
		return nil, fmt.Errorf("turn on ci reports of project %s: %w", projectID, err)
	}
	return &CIReportsSetting{Enabled: true, CreatedAt: &at, Token: token}, nil
}

func hashCIToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ReportCI stores a CTRF report sent with a project's token. The token is checked before body is read, so an unknown
// one costs one lookup; every ticket of the project the report lands on hears ticket.evidence_changed.
func (s *Service) ReportCI(ctx context.Context, token string, target CIReportTarget, body io.Reader) (*CIReported, error) {
	if s.ci == nil || !strings.HasPrefix(token, ciTokenPrefix) || len(token) > 128 {
		return nil, fmt.Errorf("%w: send the project's CI report token as a bearer token", apperrs.ErrUnauthorized)
	}
	projectID, err := s.ci.ProjectOfCIReportToken(ctx, hashCIToken(token))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: send the project's CI report token as a bearer token", apperrs.ErrUnauthorized)
	}
	if err != nil {
		return nil, fmt.Errorf("read ci report token: %w", err)
	}
	if !s.ciAllow(projectID) {
		return nil, fmt.Errorf("%w: at most %d reports a second per project", apperrs.ErrRateLimited, ciReportsPerSec)
	}
	at, err := reportAt(target)
	if err != nil {
		return nil, err
	}
	// Without a branch a report's runs can't be told from another branch's, so it keeps no flake record (ADR 0284).
	if at.Branch != "" {
		if target.watch, err = s.ci.CITestNames(ctx, projectID, at.Repository, at.Branch); err != nil {
			return nil, fmt.Errorf("tracked tests on %s: %w", at.Repository, err)
		}
	}
	r, err := s.parseGated(ctx, body, target)
	if err != nil {
		return nil, err
	}
	r.ID, r.ProjectID, r.CreatedAt = ids.New(), projectID, s.now().UTC()
	byHead, byBranch, err := s.ci.TicketsOnRepository(ctx, projectID, r.Repository, r.Commit, r.Branch)
	if err != nil {
		return nil, fmt.Errorf("tickets on %s@%s: %w", r.Repository, r.Commit, err)
	}
	matched := slices.Compact(slices.Sorted(slices.Values(append(byHead, byBranch...))))
	evts := make([]eventbus.OutboxEvent, 0, len(matched))
	for _, id := range matched {
		evts = append(evts, evidenceChanged(id, projectID, ciCauseReport, r.Commit))
	}
	var step RunsStep
	if r.Branch != "" {
		step = stepRuns(r, r.CreatedAt)
	}
	if err := s.ci.SaveCIReport(ctx, r, ciKeptPerProject, step, evts...); err != nil {
		return nil, fmt.Errorf("save ci report: %w", err)
	}
	return &CIReported{ID: r.ID, Tickets: len(matched)}, nil
}

// ciAllow spends one of a project's report slots, so a leaked token floods no more than its project's rows.
func (s *Service) ciAllow(projectID string) bool {
	s.ciMu.Lock()
	defer s.ciMu.Unlock()
	lim, ok := s.ciLimits[projectID]
	if !ok {
		lim = rate.NewLimiter(ciReportsPerSec, ciReportBurst)
		s.ciLimits[projectID] = lim
	}
	return lim.Allow()
}

// parseGated parses with one of the server's ciParses slots, waiting up to ciParseWait for one, so a burst of large
// reports from every project at once parses at most ciParses at a time.
func (s *Service) parseGated(ctx context.Context, body io.Reader, target CIReportTarget) (CIReport, error) {
	wait := time.NewTimer(ciParseWait)
	defer wait.Stop()
	select {
	case s.ciParse <- struct{}{}:
	case <-wait.C:
		return CIReport{}, fmt.Errorf("%w: the server is reading other reports; send it again shortly", apperrs.ErrRateLimited)
	case <-ctx.Done():
		return CIReport{}, ctx.Err()
	}
	defer func() { <-s.ciParse }()
	return parseCTRF(body, target)
}

// ciReportsOf reads the reports a ticket shows: those on its live pull requests' heads and on its linked branches.
func (s *Service) ciReportsOf(ctx context.Context, t *Ticket, e *Evidence) ([]CIReport, error) {
	if s.ci == nil {
		return nil, nil
	}
	branches, err := s.repo.ListBranchLinks(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	var repos, names []string
	for _, c := range e.Checks {
		repos = append(repos, strings.ToLower(c.Owner+"/"+c.Repo))
	}
	for _, b := range branches {
		repos, names = append(repos, strings.ToLower(b.Owner+"/"+b.Repo)), append(names, b.Branch)
	}
	if len(repos) == 0 {
		return nil, nil
	}
	rows, err := s.ci.CIReportsOn(ctx, t.ProjectID, repos, e.Heads, names)
	if err != nil {
		return nil, err
	}
	picked := pickReports(rows, e.Checks, branches, e.Heads)
	return picked, s.withFlakiness(ctx, t.ProjectID, picked)
}

// pickReports keeps each repository's suite's newest report on a pull request's head, else its newest on a linked
// branch, rows being newest first: an older commit's run that finished later never hides the head's own. One off the
// heads is stale once the ticket has any, and listed after the current ones.
func pickReports(rows []CIReport, checks []PRCheck, branches []BranchLink, heads []string) []CIReport {
	onHead := func(r CIReport) bool {
		return slices.ContainsFunc(checks, func(c PRCheck) bool {
			return strings.EqualFold(c.Owner+"/"+c.Repo, r.Repository) && c.HeadSHA == r.Commit
		})
	}
	onBranch := func(r CIReport) bool {
		return r.Branch != "" && slices.ContainsFunc(branches, func(b BranchLink) bool {
			return strings.EqualFold(b.Owner+"/"+b.Repo, r.Repository) && b.Branch == r.Branch
		})
	}
	out := []CIReport{}
	for _, on := range []func(CIReport) bool{onHead, onBranch} {
		for _, r := range rows {
			seen := slices.ContainsFunc(out, func(o CIReport) bool { return o.Repository == r.Repository && o.Suite == r.Suite })
			if seen || !on(r) {
				continue
			}
			r.Stale = len(heads) > 0 && !slices.Contains(heads, r.Commit)
			out = append(out, r)
		}
	}
	return out
}

// BriefReports is e for an agent's context, which every character of stranger text costs: at most ciAgentReports
// reports, each with its first ciAgentFailures failed tests and a count of the rest. A test's name and message are the
// code under test's text, so each is fenced as a stranger's, as message_list fences a stranger's message.
// ciReportVia is where a fenced test name or message says it was written.
const ciReportVia = "a CI report by the code under test"

func (e *Evidence) BriefReports() *Evidence {
	if e == nil {
		return nil
	}
	out := *e
	out.Reports = make([]CIReport, 0, min(len(e.Reports), ciAgentReports))
	for _, r := range e.Reports[:min(len(e.Reports), ciAgentReports)] {
		shown := min(len(r.FailedTests), ciAgentFailures)
		r.MoreFailed = max(r.Failed, len(r.FailedTests)) - shown
		tests := make([]CIFailedTest, shown)
		for i, ft := range r.FailedTests[:shown] {
			ft.Name = fence.External(ciReportVia, ft.Name)
			if ft.Message != "" {
				ft.Message = fence.External(ciReportVia, ft.Message)
			}
			tests[i] = ft
		}
		r.FailedTests = tests
		out.Reports = append(out.Reports, r)
	}
	return &out
}

// ctrfSummary is results.summary; a count left out stays nil and refuses the report.
type ctrfSummary struct {
	Tests   *int  `json:"tests"`
	Passed  *int  `json:"passed"`
	Failed  *int  `json:"failed"`
	Skipped *int  `json:"skipped"`
	Pending *int  `json:"pending"`
	Other   *int  `json:"other"`
	Start   int64 `json:"start"`
	Stop    int64 `json:"stop"`
}

// ctrfTest is the part of one element of results.tests Nexul reads; a report costs one test's memory at a time.
type ctrfTest struct {
	Name, Status, Message string
}

// ctrfWalk is what a walk of the document keeps: everything else in it is skipped token by token, never held.
type ctrfWalk struct {
	tool    string
	summary *ctrfSummary
	failed  []CIFailedTest
	// watch and ran hold only tracked names, so a report of millions of passes keeps none of them.
	watch, ran map[string]bool
}

// parseCTRF reads one CTRF JSON document of at most CIReportMaxBytes as a stream, refusing anything else whole. Where
// a report lands comes from target alone, the CI workflow's own query: the body is written by the code under test.
func parseCTRF(body io.Reader, target CIReportTarget) (CIReport, error) {
	r, err := reportAt(target)
	if err != nil {
		return CIReport{}, err
	}
	dec := json.NewDecoder(io.LimitReader(body, CIReportMaxBytes+1))
	w := ctrfWalk{failed: []CIFailedTest{}, watch: target.watch, ran: map[string]bool{}}
	if err := walkObject(dec, func(key string) error {
		if key != "results" {
			return skipValue(dec)
		}
		return w.results(dec)
	}); err != nil {
		return CIReport{}, ctrfDecodeErr(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return CIReport{}, fmt.Errorf("%w: send one CTRF JSON document and nothing after it", apperrs.ErrInvalid)
	}
	sum := w.summary
	if sum == nil {
		return CIReport{}, fmt.Errorf("%w: a CTRF report needs results.summary", apperrs.ErrInvalid)
	}
	if !counted(sum.Tests, sum.Passed, sum.Failed, sum.Skipped, sum.Pending, sum.Other) {
		return CIReport{}, fmt.Errorf("%w: results.summary needs tests, passed, failed, skipped, pending and other, each a count", apperrs.ErrInvalid)
	}
	if r.Suite == "" {
		r.Suite = fence.Line(w.tool, ciSuiteRunes)
	}
	if r.Suite == "" {
		return CIReport{}, fmt.Errorf("%w: name the suite, in suite or results.tool.name", apperrs.ErrInvalid)
	}
	r.Tests, r.Passed, r.Failed, r.Skipped, r.Pending, r.Other = *sum.Tests, *sum.Passed, *sum.Failed, *sum.Skipped, *sum.Pending, *sum.Other
	if sum.Stop >= sum.Start && sum.Start > 0 {
		r.DurationMS = sum.Stop - sum.Start
	}
	r.FailedTests, r.Ran = w.failed, w.ran
	return r, nil
}

func (w *ctrfWalk) results(dec *json.Decoder) error {
	return walkObject(dec, func(key string) error {
		switch key {
		case "tool":
			var tool struct {
				Name string `json:"name"`
			}
			err := dec.Decode(&tool)
			w.tool = tool.Name
			return err
		case "summary":
			return dec.Decode(&w.summary)
		case "tests":
			return w.tests(dec)
		}
		return skipValue(dec)
	})
}

// tests walks results.tests one element at a time, keeping the first ciFailedKept failed ones.
func (w *ctrfWalk) tests(dec *json.Decoder) error {
	if err := wantDelim(dec, '['); err != nil {
		return err
	}
	var t ctrfTest
	for dec.More() {
		t = ctrfTest{}
		if err := readTest(dec, &t); err != nil {
			return err
		}
		if t.Status == "passed" && len(w.watch) > 0 {
			if name := keptTestName(t.Name); w.watch[name] {
				w.ran[name] = true
			}
		}
		if t.Status == "failed" && len(w.failed) < ciFailedKept {
			w.failed = append(w.failed, CIFailedTest{Name: keptTestName(t.Name), Message: fence.Plain(t.Message, ciMessageRunes)})
		}
	}
	return wantDelim(dec, ']')
}

// keptTestName is the name a test is tracked under; a pass and a failure go through it alike, or one never meets the other.
func keptTestName(name string) string { return fence.Plain(name, ciNameRunes) }

// readTest reads one test into t token by token: a Decode per element, or a fresh element, allocates per test, which
// millions of empty tests would multiply, while tokens cost only the strings kept.
func readTest(dec *json.Decoder, t *ctrfTest) error {
	if err := wantDelim(dec, '{'); err != nil {
		return err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		var field *string
		switch key {
		case "name":
			field = &t.Name
		case "status":
			field = &t.Status
		case "message":
			field = &t.Message
		}
		if field == nil {
			if err := skipValue(dec); err != nil {
				return err
			}
			continue
		}
		if err := dec.Decode(field); err != nil {
			return err
		}
	}
	return wantDelim(dec, '}')
}

// walkObject reads one JSON object, handing each key to field, which must read its value.
func walkObject(dec *json.Decoder, field func(key string) error) error {
	if err := wantDelim(dec, '{'); err != nil {
		return err
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string) // inside an object the decoder hands only string keys
		if err := field(key); err != nil {
			return err
		}
	}
	return wantDelim(dec, '}')
}

func wantDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if tok != want {
		return fmt.Errorf("expected %s, found %v", want, tok)
	}
	return nil
}

// skipValue reads past one value token by token, so a field Nexul never reads is never held whole.
func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch tok {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

func counted(ns ...*int) bool {
	return !slices.ContainsFunc(ns, func(n *int) bool { return n == nil || *n < 0 || *n > ciMaxCount })
}

func ctrfDecodeErr(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: the report is cut short or over %d MiB; leave stdout, traces and attachments out of it", apperrs.ErrInvalid, CIReportMaxBytes>>20)
	}
	return fmt.Errorf("%w: the report is not CTRF JSON: %s", apperrs.ErrInvalid, err.Error())
}

// reportAt is the report's place from the query alone, refused before the body is read when it names none.
func reportAt(target CIReportTarget) (CIReport, error) {
	r := CIReport{
		Repository: strings.ToLower(strings.TrimSpace(target.Repository)), Commit: strings.ToLower(strings.TrimSpace(target.Commit)),
		Branch: fence.Plain(target.Branch, ciBranchRunes), Suite: fence.Line(target.Suite, ciSuiteRunes), RunURL: strings.TrimSpace(target.RunURL),
	}
	if !ciRepository.MatchString(r.Repository) {
		return CIReport{}, fmt.Errorf("%w: name the repository as owner/name in the query's repository; a report's own environment is never read for it", apperrs.ErrInvalid)
	}
	if !ciCommit.MatchString(r.Commit) {
		return CIReport{}, fmt.Errorf("%w: name the full commit SHA the tests ran on in the query's commit; a report's own environment is never read for it", apperrs.ErrInvalid)
	}
	if r.RunURL == "" {
		return r, nil
	}
	u, err := url.Parse(r.RunURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || utf8.RuneCountInString(r.RunURL) > ciURLRunes {
		return CIReport{}, fmt.Errorf("%w: run_url is an http or https link of at most %d characters, with no user or password", apperrs.ErrInvalid, ciURLRunes)
	}
	return r, nil
}

// ciState is the Service's CI report wiring; ciLimits holds one limiter per project that reported since the start.
type ciState struct {
	ci       CIReportStore
	ciMu     sync.Mutex
	ciLimits map[string]*rate.Limiter
	ciParse  chan struct{}
}
