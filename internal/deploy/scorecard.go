package deploy

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ScorecardRule is one of the fixed pass-or-fail rules every stack is scored on (ADR 0292).
type ScorecardRule string

const (
	RuleOwner        ScorecardRule = "owner"
	RuleRunbook      ScorecardRule = "runbook"
	RuleHealthCheck  ScorecardRule = "health_check"
	RuleCrashTickets ScorecardRule = "crash_tickets"
	RuleErrorRate    ScorecardRule = "error_rate"
	RuleBackups      ScorecardRule = "backups"
	RuleStatusPage   ScorecardRule = "status_page"
)

// ScorecardRules is every rule in the order a scorecard lists them.
var ScorecardRules = []ScorecardRule{RuleOwner, RuleRunbook, RuleHealthCheck, RuleCrashTickets, RuleErrorRate, RuleBackups, RuleStatusPage}

// CatalogFacts is what the store derives about one stack from the records that hold it; nothing here is stored as such.
type CatalogFacts struct {
	StackID    string
	OwnerLogin string
	HasOwner   bool
	// RunbookDocIDs are the live docs of the stack's project linked as its runbooks, before the caller's doc access.
	RunbookDocIDs    []string
	HasCheck         bool
	CrashTickets     bool
	ErrorRate        bool
	BackupsOn        bool
	OnStatusPage     bool
	OpenTickets      int
	Down             bool
	Degraded         bool
	LastDeployStatus string
	LastDeployAt     time.Time
}

// CatalogRepo reads the catalog facts of the given stacks in one query, and counts over the stacks a filter keeps.
type CatalogRepo interface {
	Catalog(ctx context.Context, stackIDs []string) ([]CatalogFacts, error)
	// CountPassing counts the stacks f and scope keep that pass every one of rules.
	CountPassing(ctx context.Context, f StackFilter, scope DeployScope, rules []ScorecardRule) (int, error)
	// ReachedRunbooks is the live runbook docs linked to the stacks f and scope reach, by project.
	ReachedRunbooks(ctx context.Context, f StackFilter, scope DeployScope) (map[string][]string, error)
}

// StackFilter narrows the base stacks a caller reads; an empty field keeps every one.
type StackFilter struct {
	ProjectID   string
	WorkspaceID string
	// Query is text in the stack's name, its owner or its repository.
	Query string
	// Health is ok, degraded or down.
	Health string
	// Failing keeps the stacks that fail this rule.
	Failing ScorecardRule
	// OpenDocs are the runbook docs the caller may open, which the runbook rule counts.
	OpenDocs []string
	// Orphaned keeps the branch copies whose stack is gone, instead of the base stacks.
	Orphaned bool
}

// SetCatalog wires the catalog's reads; unset, the catalog fails and stack_list leaves scorecards out.
func (s *Service) SetCatalog(r CatalogRepo) { s.catalog = r }

// Scorecard is how many of the fixed rules a stack passes, and the ones it fails.
type Scorecard struct {
	Score   int             `json:"score"`
	Total   int             `json:"total"`
	Failing []ScorecardRule `json:"failing"`
}

// CatalogDeploy is a stack's newest deploy.
type CatalogDeploy struct {
	Status string    `json:"status"`
	At     time.Time `json:"at"`
}

// CatalogEntry is one row of the service catalog: who owns a stack, where it builds from, its state and its score.
type CatalogEntry struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"project_id,omitempty"`
	Name        string         `json:"name"`
	Machine     string         `json:"machine"`
	BuildSource *BuildSource   `json:"build_source,omitempty"`
	Owner       string         `json:"owner"`
	Health      string         `json:"health"`
	LastDeploy  *CatalogDeploy `json:"last_deploy"`
	// LastDeployHidden is that the caller may not read the stack's deploys, said whether or not there is one.
	LastDeployHidden bool      `json:"last_deploy_hidden,omitempty"`
	OpenTickets      int       `json:"open_tickets"`
	Runbooks         int       `json:"runbooks"`
	Scorecard        Scorecard `json:"scorecard"`
}

// CatalogPage is one window of the catalog: its rows, how many stacks the filter keeps, and how many of those pass
// every rule the caller is scored on.
type CatalogPage struct {
	Items   []CatalogEntry `json:"items"`
	Total   int            `json:"total"`
	Passing int            `json:"passing"`
}

// Catalog lists every base stack the caller reads in f with its catalog facts and scorecard.
func (s *Service) Catalog(ctx context.Context, f StackFilter) ([]CatalogEntry, error) {
	page, err := s.readCatalog(ctx, f, paging.Everything)
	if err == nil {
		err = s.hideDeploys(ctx, page)
	}
	return page.entries, err
}

// hideDeploys leaves the last deploy out of each entry whose stack's deploys the caller may not read.
func (s *Service) hideDeploys(ctx context.Context, page catalogRead) error {
	if len(page.stacks) == 0 {
		return nil
	}
	reads, err := s.stackScope(ctx, page.filter, permissions.DeploysRead)
	if err != nil {
		return fmt.Errorf("read the catalog: %w", err)
	}
	for i, st := range page.stacks {
		if !reads.covers(st) {
			page.entries[i].LastDeploy, page.entries[i].LastDeployHidden = nil, true
		}
	}
	return nil
}

// PageCatalog reads one window of the catalog, filtered and paged in SQL (ADR 0140).
func (s *Service) PageCatalog(ctx context.Context, f StackFilter, w paging.Window) (CatalogPage, error) {
	page, err := s.readCatalog(ctx, f, w)
	if err != nil || page.total == 0 {
		return CatalogPage{Items: page.entries}, err
	}
	if err := s.hideDeploys(ctx, page); err != nil {
		return CatalogPage{}, err
	}
	passing, err := s.catalog.CountPassing(ctx, page.filter, page.scope, page.rules)
	return CatalogPage{Items: page.entries, Total: page.total, Passing: passing}, err
}

// catalogRead is one window of the stacks a filter keeps, scored, with what it was read by.
type catalogRead struct {
	stacks  []*Stack
	entries []CatalogEntry
	total   int
	filter  StackFilter
	scope   DeployScope
	rules   []ScorecardRule
}

// readCatalog reads the caller's reach over stacks and their runbooks once, then the window's stacks and their facts. A
// caller who may not know whether backups are on finds no stack failing that rule.
func (s *Service) readCatalog(ctx context.Context, f StackFilter, w paging.Window) (catalogRead, error) {
	out := catalogRead{stacks: []*Stack{}, entries: []CatalogEntry{}, filter: f}
	err := s.checkCatalog(f)
	if err != nil {
		return out, err
	}
	if out.rules, err = s.callerRules(ctx); err != nil {
		return out, err
	}
	if f.Failing != "" && !slices.Contains(out.rules, f.Failing) {
		return out, nil
	}
	if out.scope, err = s.stackScope(ctx, f, permissions.StacksRead); err != nil {
		return out, fmt.Errorf("read the catalog: %w", err)
	}
	docs, err := s.catalog.ReachedRunbooks(ctx, f, out.scope)
	if err != nil {
		return out, err
	}
	open, err := s.openRunbooks(ctx, docs)
	if err != nil {
		return out, fmt.Errorf("read the catalog: %w", err)
	}
	out.filter.OpenDocs = slices.Collect(maps.Keys(open))
	if out.stacks, out.total, err = s.stacks.Page(ctx, out.filter, out.scope, w); err != nil || len(out.stacks) == 0 {
		return out, err
	}
	stackIDs := make([]string, 0, len(out.stacks))
	for _, st := range out.stacks {
		stackIDs = append(stackIDs, st.ID)
	}
	facts, err := s.catalog.Catalog(ctx, stackIDs)
	if err != nil {
		return out, fmt.Errorf("read the catalog: %w", err)
	}
	byID := make(map[string]CatalogFacts, len(facts))
	for _, f := range facts {
		byID[f.StackID] = f
	}
	for _, st := range out.stacks {
		out.entries = append(out.entries, catalogEntry(st, byID[st.ID], out.rules, open))
	}
	return out, nil
}

func (s *Service) checkCatalog(f StackFilter) error {
	if f.Failing != "" && !slices.Contains(ScorecardRules, f.Failing) {
		return fmt.Errorf("%w: failing is one of %v", apperrs.ErrInvalid, ScorecardRules)
	}
	if f.Health != "" && !slices.Contains(catalogHealths, f.Health) {
		return fmt.Errorf("%w: health is one of %v", apperrs.ErrInvalid, catalogHealths)
	}
	if s.catalog == nil {
		return fmt.Errorf("%w: the catalog is not wired", apperrs.ErrFatal)
	}
	return nil
}

// callerRules is every rule but backups for a caller who can't read the instance's settings, where backups are kept.
func (s *Service) callerRules(ctx context.Context) ([]ScorecardRule, error) {
	err := permissions.Ungated(ctx)
	if s.gate != nil {
		err = s.gate.RequireAnywhere(ctx, permissions.InstanceRead)
	}
	if err == nil {
		return ScorecardRules, nil
	}
	if !permissions.Refused(err) {
		return nil, fmt.Errorf("read the catalog: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(ScorecardRules), func(r ScorecardRule) bool { return r == RuleBackups }), nil
}

// openRunbooks is which linked runbook docs the caller may open, asked once per project, as a stack's own runbooks
// are: a doc they can't open leaves no trace.
func (s *Service) openRunbooks(ctx context.Context, byProject map[string][]string) (map[string]bool, error) {
	out := map[string]bool{}
	if s.runbookAccess == nil {
		return out, nil
	}
	for p, docIDs := range byProject {
		if p == "" || len(docIDs) == 0 {
			continue
		}
		can, err := s.runbookAccess.Readable(ctx, p, docIDs)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, can)
	}
	maps.DeleteFunc(out, func(_ string, open bool) bool { return !open })
	return out, nil
}

func catalogEntry(st *Stack, f CatalogFacts, rules []ScorecardRule, readable map[string]bool) CatalogEntry {
	runbooks := 0
	for _, id := range f.RunbookDocIDs {
		if readable[id] {
			runbooks++
		}
	}
	failing := failingRules(f, runbooks, rules)
	card := Scorecard{Score: len(rules) - len(failing), Total: len(rules), Failing: failing}
	entry := CatalogEntry{
		ID: st.ID, ProjectID: st.ProjectID, Name: st.Name, Machine: st.Machine, BuildSource: st.BuildSource,
		Owner: f.OwnerLogin, Health: catalogHealth(f), OpenTickets: f.OpenTickets, Runbooks: runbooks, Scorecard: card,
	}
	if f.LastDeployStatus != "" {
		entry.LastDeploy = &CatalogDeploy{Status: f.LastDeployStatus, At: f.LastDeployAt}
	}
	return entry
}

// failingRules is which of rules the stack fails, in their order, with runbooks the linked docs that count.
func failingRules(f CatalogFacts, runbooks int, rules []ScorecardRule) []ScorecardRule {
	passes := map[ScorecardRule]bool{
		RuleOwner: f.HasOwner, RuleRunbook: runbooks > 0, RuleHealthCheck: f.HasCheck, RuleCrashTickets: f.CrashTickets,
		RuleErrorRate: f.ErrorRate, RuleBackups: f.BackupsOn, RuleStatusPage: f.OnStatusPage,
	}
	failing := []ScorecardRule{}
	for _, rule := range rules {
		if !passes[rule] {
			failing = append(failing, rule)
		}
	}
	return failing
}

var catalogHealths = []string{"ok", "degraded", "down"}

// catalogHealth is down while a service is down or an enabled check fails, degraded while the error rate is over its
// rule or a container runs unhealthy, and ok otherwise.
func catalogHealth(f CatalogFacts) string {
	if f.Down {
		return "down"
	}
	if f.Degraded {
		return "degraded"
	}
	return "ok"
}
