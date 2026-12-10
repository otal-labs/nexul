package deploy

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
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

// CatalogRepo reads the catalog facts of the given stacks in one query.
type CatalogRepo interface {
	Catalog(ctx context.Context, stackIDs []string) ([]CatalogFacts, error)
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
	OpenTickets int            `json:"open_tickets"`
	Runbooks    int            `json:"runbooks"`
	Scorecard   Scorecard      `json:"scorecard"`
}

// Catalog lists the base stacks the caller reads, as ListScopedStacks narrows them, with each one's catalog facts and
// scorecard; a failing rule keeps only the stacks that fail it.
func (s *Service) Catalog(ctx context.Context, projectID, workspaceID string, failing ScorecardRule) ([]CatalogEntry, error) {
	if err := s.checkCatalog(failing); err != nil {
		return nil, err
	}
	stacks, err := s.ListScopedStacks(ctx, projectID, workspaceID)
	if err != nil {
		return nil, err
	}
	return s.catalogOf(ctx, stacks, failing)
}

func (s *Service) checkCatalog(failing ScorecardRule) error {
	if failing != "" && !slices.Contains(ScorecardRules, failing) {
		return fmt.Errorf("%w: failing is one of %v", apperrs.ErrInvalid, ScorecardRules)
	}
	if s.catalog == nil {
		return fmt.Errorf("%w: the catalog is not wired", apperrs.ErrFatal)
	}
	return nil
}

func (s *Service) catalogOf(ctx context.Context, stacks []*Stack, failing ScorecardRule) ([]CatalogEntry, error) {
	ids := make([]string, 0, len(stacks))
	project := make(map[string]string, len(stacks))
	for _, st := range stacks {
		ids = append(ids, st.ID)
		project[st.ID] = st.ProjectID
	}
	facts, err := s.catalog.Catalog(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read the catalog: %w", err)
	}
	rules, err := s.callerRules(ctx)
	if err != nil {
		return nil, err
	}
	readable := s.readableRunbookDocs(ctx, facts, project)
	byID := make(map[string]CatalogFacts, len(facts))
	for _, f := range facts {
		byID[f.StackID] = f
	}
	out := make([]CatalogEntry, 0, len(stacks))
	for _, st := range stacks {
		entry := catalogEntry(st, byID[st.ID], rules, readable)
		if failing != "" && !slices.Contains(entry.Scorecard.Failing, failing) {
			continue
		}
		out = append(out, entry)
	}
	return out, nil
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

// readableRunbookDocs is which linked runbook docs the caller may open, asked once per project, as a stack's own
// runbooks are: a doc they can't open leaves no trace.
func (s *Service) readableRunbookDocs(ctx context.Context, facts []CatalogFacts, project map[string]string) map[string]bool {
	byProject := map[string][]string{}
	for _, f := range facts {
		if p := project[f.StackID]; p != "" {
			byProject[p] = append(byProject[p], f.RunbookDocIDs...)
		}
	}
	out := map[string]bool{}
	if s.runbookAccess == nil {
		return out
	}
	for p, docIDs := range byProject {
		if len(docIDs) == 0 {
			continue
		}
		maps.Copy(out, s.runbookAccess.Readable(ctx, p, docIDs))
	}
	return out
}

func catalogEntry(st *Stack, f CatalogFacts, rules []ScorecardRule, readable map[string]bool) CatalogEntry {
	runbooks := 0
	for _, id := range f.RunbookDocIDs {
		if readable[id] {
			runbooks++
		}
	}
	passes := map[ScorecardRule]bool{
		RuleOwner: f.HasOwner, RuleRunbook: runbooks > 0, RuleHealthCheck: f.HasCheck, RuleCrashTickets: f.CrashTickets,
		RuleErrorRate: f.ErrorRate, RuleBackups: f.BackupsOn, RuleStatusPage: f.OnStatusPage,
	}
	card := Scorecard{Total: len(rules), Failing: []ScorecardRule{}}
	for _, rule := range rules {
		if passes[rule] {
			card.Score++
			continue
		}
		card.Failing = append(card.Failing, rule)
	}
	entry := CatalogEntry{
		ID: st.ID, ProjectID: st.ProjectID, Name: st.Name, Machine: st.Machine, BuildSource: st.BuildSource,
		Owner: f.OwnerLogin, Health: catalogHealth(f), OpenTickets: f.OpenTickets, Runbooks: runbooks, Scorecard: card,
	}
	if f.LastDeployStatus != "" {
		entry.LastDeploy = &CatalogDeploy{Status: f.LastDeployStatus, At: f.LastDeployAt}
	}
	return entry
}

// catalogHealth is down while a service is down or an enabled check fails, degraded while the error rate is over its
// rule, and ok otherwise.
func catalogHealth(f CatalogFacts) string {
	if f.Down {
		return "down"
	}
	if f.Degraded {
		return "degraded"
	}
	return "ok"
}
