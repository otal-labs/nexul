package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// fakeRepo is an in-memory pairing.Repo for use-case tests.
type fakeRepo struct {
	runHoldMu   sync.Mutex
	runHolds    map[[2]string]RunHold
	mu          sync.Mutex
	orderShares map[string][]OrderShare
	// sessionStarters is who started the play run each harness session belongs to.
	sessionStarters map[string]string
	// sharedWithAnyone is whether every computer here is shared.
	sharedWithAnyone bool
	// targets are what the sessions Nexul started work on, repositoryProjects the project each repository is attached to.
	targets            []SessionTarget
	repositoryProjects map[string]string
	showingErr         error
	// disabled are the people whose account is.
	disabled     map[string]bool
	computers    map[string]Computer
	defaults     map[string]Defaults
	projectLinks map[string]ProjectLink
	setups       map[string][]ProviderSetup
	turns        map[string]SetupTurn
	outbox       []eventbus.OutboxEvent
	toMove       []Computer
	// sharedWith is, per person, the computers others share with them, as the list query returns them.
	sharedWith  map[string][]Computer
	moveNotices map[string]time.Time
	// running is how many play runs are going on each computer.
	running         map[string]int
	factWrites      int
	saveErr         error
	getErr          error
	listSetupErr    error
	listTurnsErr    error
	listOutdatedErr error
	// jobs are the shell jobs, by id.
	jobs map[string]shelljob.Job
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{computers: map[string]Computer{}, defaults: map[string]Defaults{}, projectLinks: map[string]ProjectLink{}, setups: map[string][]ProviderSetup{}, turns: map[string]SetupTurn{}, jobs: map[string]shelljob.Job{}}
}

func (f *fakeRepo) CreateComputer(_ context.Context, c Computer, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	if _, ok := f.computers[c.ID]; ok {
		return apperrs.ErrConflict
	}
	f.computers[c.ID] = c
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeRepo) SaveSession(_ context.Context, c Computer, evts ...eventbus.OutboxEvent) error {
	return f.updateComputer(c.UserID, c.ID, func(row *Computer) bool {
		row.Kind, row.ServerURL, row.BearerToken, row.TokenExpiresAt, row.HarnessVersion, row.UpdatedAt = c.Kind, c.ServerURL, c.BearerToken, c.TokenExpiresAt, c.HarnessVersion, c.UpdatedAt
		return true
	}, evts...)
}

func (f *fakeRepo) ForgetSession(_ context.Context, userID, computerID string, at time.Time) error {
	return f.updateComputer(userID, computerID, func(row *Computer) bool {
		row.BearerToken, row.TokenExpiresAt, row.UpdatedAt = "", time.Time{}, at
		return true
	})
}

func (f *fakeRepo) RenameComputer(_ context.Context, userID, computerID, name string, at time.Time) error {
	return f.updateComputer(userID, computerID, func(row *Computer) bool {
		row.Name, row.UpdatedAt = name, at
		return true
	})
}

func (f *fakeRepo) SetEnrolledHostname(_ context.Context, userID, computerID, hostname string, at time.Time) error {
	return f.updateComputer(userID, computerID, func(row *Computer) bool {
		row.EnrolledHostname, row.UpdatedAt = hostname, at
		return true
	})
}

func (f *fakeRepo) NameUnnamedComputer(_ context.Context, userID, computerID, name string, at time.Time) error {
	return f.updateComputer(userID, computerID, func(row *Computer) bool {
		if row.Name != "" {
			return false
		}
		row.Name, row.UpdatedAt = name, at
		return true
	})
}

func (f *fakeRepo) updateComputer(userID, computerID string, update func(row *Computer) bool, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	row, ok := f.computers[computerID]
	if !ok || row.UserID != userID || !update(&row) {
		return apperrs.ErrNotFound
	}
	f.computers[computerID] = row
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeRepo) SetFacts(_ context.Context, userID, computerID string, facts Facts, at time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.Facts, c.FactsAt = &facts, &at
	f.computers[computerID] = c
	f.factWrites++
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) GetComputer(_ context.Context, userID, id string) (*Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	c, ok := f.computers[id]
	if !ok || c.UserID != userID {
		return nil, apperrs.ErrNotFound
	}
	copied := c
	return &copied, nil
}

func (f *fakeRepo) ListComputers(_ context.Context, userID string) ([]Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Computer, 0)
	for _, c := range f.computers {
		if c.UserID == userID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Computer) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), b.CreatedAt.Compare(a.CreatedAt), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (f *fakeRepo) ReorderComputers(_ context.Context, userID string, ids []string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, id := range ids {
		if j := slices.IndexFunc(f.orderShares[userID], func(s OrderShare) bool { return s.ComputerID == id }); j >= 0 {
			f.orderShares[userID][j].Position = i
			continue
		}
		c, ok := f.computers[id]
		if !ok || c.UserID != userID {
			return apperrs.ErrNotFound
		}
		c.Position = i
		f.computers[id] = c
	}
	return nil
}

func (f *fakeRepo) SetComputerLabels(_ context.Context, userID, computerID string, labels []string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.Labels = labels
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) SetComputerSkipWhenSpent(_ context.Context, userID, computerID string, on bool, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.SkipWhenSpent = on
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) SetComputerShowSessions(_ context.Context, userID, computerID string, on bool, at time.Time) error {
	return f.updateComputer(userID, computerID, func(row *Computer) bool {
		row.ShowSessions, row.UpdatedAt = on, at
		return true
	})
}

func (f *fakeRepo) ListShowingComputers(_ context.Context, computerIDs []string) ([]Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.showingErr != nil {
		return nil, f.showingErr
	}
	var out []Computer
	for _, id := range computerIDs {
		if c, ok := f.computers[id]; ok && c.ShowSessions && !f.disabled[c.UserID] {
			c.Shared = &SharedComputer{OwnerID: c.UserID, OwnerName: "name of " + c.UserID}
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeRepo) SessionTargets(_ context.Context, sessionIDs []string) ([]SessionTarget, error) {
	return slices.DeleteFunc(slices.Clone(f.targets), func(t SessionTarget) bool { return !slices.Contains(sessionIDs, t.SessionID) }), nil
}

func (f *fakeRepo) ComputerCheckouts(_ context.Context, ownerIDs, computerIDs []string) ([]PickedFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []PickedFolder
	for _, link := range f.projectLinks {
		for _, c := range link.Checkouts {
			if slices.Contains(ownerIDs, link.UserID) && slices.Contains(computerIDs, c.ComputerID) {
				out = append(out, PickedFolder{ComputerID: c.ComputerID, FolderID: c.HarnessProjectID, ProjectID: link.ProjectID})
			}
		}
	}
	return out, nil
}

func (f *fakeRepo) ProjectsOfRepositories(_ context.Context, repositories []string) (map[string]string, error) {
	out := maps.Clone(f.repositoryProjects)
	maps.DeleteFunc(out, func(repository, _ string) bool { return !slices.Contains(repositories, repository) })
	return out, nil
}

func (f *fakeRepo) ProjectNames(_ context.Context, projectIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range projectIDs {
		out[id] = "name of " + id
	}
	return out, nil
}

func (f *fakeRepo) SetComputerAutoPlaysOff(_ context.Context, userID, computerID string, off bool, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.AutoPlaysOff = off
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) SetComputerPlaysOff(_ context.Context, userID, computerID string, off bool, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.PlaysOff = off
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) SetComputerPlacement(_ context.Context, userID, computerID string, runsAtOnce int, chatProjectID string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.RunsAtOnce, c.ChatProjectID = runsAtOnce, chatProjectID
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) CountRunning(_ context.Context, computerIDs []string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]int{}
	for _, id := range computerIDs {
		if n := f.running[id]; n > 0 {
			out[id] = n
		}
	}
	return out, nil
}

func (f *fakeRepo) ListComputersFor(ctx context.Context, userID string) ([]Computer, error) {
	own, _ := f.ListComputers(ctx, userID) //nolint:errcheck // the in-memory fake never fails
	f.mu.Lock()
	defer f.mu.Unlock()
	return append(own, f.sharedWith[userID]...), nil
}

func (f *fakeRepo) DeleteComputer(_ context.Context, userID, id string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[id]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	delete(f.computers, id)
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeRepo) ListTunnelComputers(context.Context) ([]Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Computer, 0)
	for _, c := range f.computers {
		if c.Tunnel != nil {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeRepo) ClearTunnel(_ context.Context, userID, computerID string, at time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.Tunnel, c.UpdatedAt = nil, at
	f.computers[computerID] = c
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) ComputersToMove(context.Context) ([]Computer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.toMove, nil
}

func (f *fakeRepo) RecordMoveNotice(_ context.Context, userID string, at time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.moveNotices == nil {
		f.moveNotices = map[string]time.Time{}
	}
	if _, ok := f.moveNotices[userID]; ok {
		return nil
	}
	f.moveNotices[userID] = at
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) SwitchComputerKind(_ context.Context, id string, from, to harness.Kind, harnessVersion string, at time.Time, evt func(userID string) eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	c, ok := f.computers[id]
	if !ok || c.Kind != from {
		return nil
	}
	c.Kind, c.HarnessVersion, c.UpdatedAt = to, harnessVersion, at
	f.computers[id] = c
	f.outbox = append(f.outbox, evt(c.UserID))
	return nil
}

func (f *fakeRepo) GetDefaults(_ context.Context, userID string) (Defaults, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.defaults[userID], nil
}

func (f *fakeRepo) SaveDefaults(_ context.Context, d Defaults) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.defaults[d.UserID] = d
	return nil
}

func linkKey(userID, projectID string) string { return userID + "|" + projectID }

func (f *fakeRepo) GetProjectLink(_ context.Context, userID, projectID string) (ProjectLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.projectLinks[linkKey(userID, projectID)], nil
}

func (f *fakeRepo) ListProjectLinks(_ context.Context, userID string) ([]ProjectLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []ProjectLink{}
	for _, link := range f.projectLinks {
		if link.UserID == userID {
			out = append(out, link)
		}
	}
	slices.SortFunc(out, func(a, b ProjectLink) int { return strings.Compare(a.ProjectID, b.ProjectID) })
	return out, nil
}

func (f *fakeRepo) SaveProjectLink(_ context.Context, link ProjectLink) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.projectLinks[linkKey(link.UserID, link.ProjectID)] = link
	return nil
}

func (f *fakeRepo) DeleteProjectLink(_ context.Context, userID, projectID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := linkKey(userID, projectID)
	link, ok := f.projectLinks[key]
	delete(f.projectLinks, key)
	if ok && len(link.Checkouts) > 0 {
		f.projectLinks[key] = ProjectLink{UserID: userID, ProjectID: projectID, Checkouts: link.Checkouts}
	}
	return nil
}

func (f *fakeRepo) SaveCheckout(_ context.Context, userID, projectID string, pick Checkout) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := linkKey(userID, projectID)
	link := f.projectLinks[key]
	link.UserID, link.ProjectID = userID, projectID
	link.Checkouts = slices.DeleteFunc(slices.Clone(link.Checkouts), func(c Checkout) bool {
		return c.ComputerID == pick.ComputerID && c.Repository == pick.Repository
	})
	link.Checkouts = append(link.Checkouts, pick)
	f.projectLinks[key] = link
	return nil
}

// fakeProjects hides the projects listed in hidden, the way access answers for a Restricted member (ADR 0097).
type fakeProjects struct {
	hidden []string
}

func (f fakeProjects) RequireProject(_ context.Context, projectID string, _ permissions.Action) error {
	if slices.Contains(f.hidden, projectID) {
		return apperrs.ErrNotFound
	}
	return nil
}

func (f *fakeRepo) SetSetupConfirmedAt(_ context.Context, userID, computerID string, at *time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.SetupConfirmedAt = at
	f.computers[computerID] = c
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) SaveSetupChoices(_ context.Context, userID, computerID string, choices SetupChoices) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.SetupChoices = choices
	f.computers[computerID] = c
	return nil
}

func (f *fakeRepo) ListProviderSetups(_ context.Context, computerID string) ([]ProviderSetup, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listSetupErr != nil {
		return nil, f.listSetupErr
	}
	return slices.Clone(f.setups[computerID]), nil
}

func (f *fakeRepo) ListOutdatedSkillsComputers(_ context.Context, userID, version string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listOutdatedErr != nil {
		return nil, f.listOutdatedErr
	}
	var ids []string
	for id, setups := range f.setups {
		stale := slices.ContainsFunc(setups, func(p ProviderSetup) bool { return p.ConfirmedAt != nil && p.SkillsVersion != version })
		if stale && f.computers[id].UserID == userID {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *fakeRepo) SaveProviderSetup(_ context.Context, computerID string, p ProviderSetup, _ time.Time, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	rows := slices.DeleteFunc(f.setups[computerID], func(existing ProviderSetup) bool { return existing.Provider == p.Provider })
	f.setups[computerID] = append(rows, p)
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) ForgetSetupProvider(_ context.Context, computerID, provider string, evt eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.setups[computerID] = slices.DeleteFunc(f.setups[computerID], func(p ProviderSetup) bool { return p.Provider == provider })
	maps.DeleteFunc(f.turns, func(_ string, t SetupTurn) bool { return t.ComputerID == computerID && t.Provider == provider })
	f.outbox = append(f.outbox, evt)
	return nil
}

func (f *fakeRepo) SaveSetupTurn(_ context.Context, t SetupTurn, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	t.Transcript = slices.Clone(t.Transcript)
	f.turns[t.ID] = t
	f.outbox = append(f.outbox, evts...)
	return nil
}

func (f *fakeRepo) ListLatestSetupTurns(_ context.Context, computerID string) ([]SetupTurnSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listTurnsErr != nil {
		return nil, f.listTurnsErr
	}
	latest := map[string]SetupTurn{}
	for _, t := range f.turns {
		if t.ComputerID != computerID {
			continue
		}
		if prev, ok := latest[t.Provider]; ok && (prev.StartedAt.After(t.StartedAt) || (prev.StartedAt.Equal(t.StartedAt) && prev.ID > t.ID)) {
			continue
		}
		latest[t.Provider] = t
	}
	out := []SetupTurnSummary{}
	for _, t := range latest {
		out = append(out, SetupTurnSummary{RunID: t.RunID, TurnID: t.ID, Provider: t.Provider, ProviderName: t.ProviderName, Model: t.Model, Kind: t.Kind, State: t.State, Status: t.Status, UpdatedAt: t.UpdatedAt})
	}
	slices.SortFunc(out, func(a, b SetupTurnSummary) int { return strings.Compare(a.Provider, b.Provider) })
	return out, nil
}

func (f *fakeRepo) ListRunningSetupTurns(context.Context) ([]SetupTurn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listTurnsErr != nil {
		return nil, f.listTurnsErr
	}
	var out []SetupTurn
	for _, t := range f.turns {
		if t.State == SetupTurnRunning {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeRepo) SetSetupMCPToken(_ context.Context, userID, computerID, sealed string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.computers[computerID]
	if !ok || c.UserID != userID {
		return apperrs.ErrNotFound
	}
	c.SetupMCPToken = sealed
	f.computers[computerID] = c
	return nil
}

// fakeExchanger scripts the pairing half of a harness.Client; the listing half comes from the embedded harnesstest.Client.
type fakeExchanger struct {
	harnesstest.Client
	result      harness.PairResult
	exchangeErr error
	version     string
	versionErr  error
	probedURL   string
	pairedURL   string
	pairedToken string
}

func (f *fakeExchanger) Pair(_ context.Context, serverURL, token string) (harness.PairResult, error) {
	f.pairedURL = serverURL
	f.pairedToken = token
	if f.exchangeErr != nil {
		return harness.PairResult{}, f.exchangeErr
	}
	if f.versionErr != nil {
		return harness.PairResult{}, f.versionErr
	}
	r := f.result
	r.Version = f.version
	return r, nil
}

func (f *fakeExchanger) Version(_ context.Context, serverURL string) (string, error) {
	f.probedURL = serverURL
	if f.versionErr != nil {
		return "", f.versionErr
	}
	return f.version, nil
}

// registry wraps exch as the only T3 client.
func registry(exch *fakeExchanger) harness.Registry {
	return harness.Registry{harness.KindT3Code: exch}
}

var errBoom = errors.New("boom")

// fakeTokens is an in-memory MCPTokens: one active token per user's computer, revoked on replace like auth's.
type fakeTokens struct {
	mu        sync.Mutex
	active    map[string]MCPToken
	seq       int
	revoked   []string
	mintErr   error
	revokeErr error
}

func newFakeTokens() *fakeTokens {
	return &fakeTokens{active: map[string]MCPToken{}}
}

func (f *fakeTokens) MintComputerToken(_ context.Context, userID, computerID, computerName string) (string, *MCPToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mintErr != nil {
		return "", nil, f.mintErr
	}
	if old, ok := f.active[userID+"/"+computerID]; ok {
		f.revoked = append(f.revoked, old.ID)
	}
	f.seq++
	raw := fmt.Sprintf("dep_%043d", f.seq)
	token := MCPToken{ID: fmt.Sprintf("pat-%d", f.seq), Name: "Nexul MCP on " + computerName, Prefix: raw[len(raw)-6:]}
	f.active[userID+"/"+computerID] = token
	return raw, &token, nil
}

func (f *fakeTokens) ComputerToken(_ context.Context, userID, computerID string) (*MCPToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	token, ok := f.active[userID+"/"+computerID]
	if !ok {
		return nil, nil
	}
	return &token, nil
}

func (f *fakeTokens) RevokeComputerToken(_ context.Context, userID, computerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.revokeErr != nil {
		return f.revokeErr
	}
	if old, ok := f.active[userID+"/"+computerID]; ok {
		f.revoked = append(f.revoked, old.ID)
		delete(f.active, userID+"/"+computerID)
	}
	return nil
}

// pairAt pairs a new computer of userID's at serverURL, the exchange pairing through a runner makes at the runner's address.
func pairAt(svc *Service, ctx context.Context, userID string, kind harness.Kind, name, serverURL, secret string) (*Computer, error) {
	c := Computer{ID: ids.New(), UserID: userID, Kind: kind, Name: name, CreatedAt: svc.now().UTC()}
	if err := svc.repo.CreateComputer(ctx, c); err != nil {
		return nil, err
	}
	return svc.pair(ctx, c, serverURL, secret)
}

func (f *fakeRepo) AddRunHold(_ context.Context, computerID, session string, at time.Time) error {
	f.runHoldMu.Lock()
	defer f.runHoldMu.Unlock()
	if f.runHolds == nil {
		f.runHolds = map[[2]string]RunHold{}
	}
	f.runHolds[[2]string{computerID, session}] = RunHold{Session: session, HeldAt: at}
	return nil
}

func (f *fakeRepo) EndRunHold(_ context.Context, computerID, session string) error {
	f.runHoldMu.Lock()
	defer f.runHoldMu.Unlock()
	h := f.runHolds[[2]string{computerID, session}]
	h.Ended = true
	f.runHolds[[2]string{computerID, session}] = h
	return nil
}

func (f *fakeRepo) DeleteRunHold(_ context.Context, computerID, session string) error {
	f.runHoldMu.Lock()
	defer f.runHoldMu.Unlock()
	delete(f.runHolds, [2]string{computerID, session})
	return nil
}

func (f *fakeRepo) HasRunHold(_ context.Context, computerID, session string) (bool, error) {
	f.runHoldMu.Lock()
	defer f.runHoldMu.Unlock()
	h, ok := f.runHolds[[2]string{computerID, session}]
	return ok && !h.Ended, nil
}

func (f *fakeRepo) ListRunHolds(_ context.Context, computerID string) ([]RunHold, error) {
	f.runHoldMu.Lock()
	defer f.runHoldMu.Unlock()
	var out []RunHold
	for key, h := range f.runHolds {
		if key[0] == computerID {
			out = append(out, h)
		}
	}
	return out, nil
}

func (f *fakeRepo) ListSharedRuns(context.Context, string, string, int) ([]SharedRun, error) {
	return nil, nil
}

func (f *fakeRepo) OwnSessions(_ context.Context, _, userID string, sessionIDs []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(sessionIDs), func(id string) bool { return f.sessionStarters[id] != userID }), nil
}

func (f *fakeRepo) SharedWithAnyone(_ context.Context, computerIDs []string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.sharedWithAnyone {
		return nil, nil
	}
	return computerIDs, nil
}

func (f *fakeRepo) SharedWith(_ context.Context, computerID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var people []string
	for userID, computers := range f.sharedWith {
		if slices.ContainsFunc(computers, func(c Computer) bool { return c.ID == computerID }) {
			people = append(people, userID)
		}
	}
	return people, nil
}

func (f *fakeRepo) ListOrderShares(_ context.Context, userID string) ([]OrderShare, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.orderShares[userID]), nil
}

func (f *fakeRepo) AddOrderShare(_ context.Context, userID, computerID string, position int, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.orderShares == nil {
		f.orderShares = map[string][]OrderShare{}
	}
	if slices.ContainsFunc(f.orderShares[userID], func(s OrderShare) bool { return s.ComputerID == computerID }) {
		return nil
	}
	f.orderShares[userID] = append(f.orderShares[userID], OrderShare{ComputerID: computerID, Position: position})
	return nil
}

func (f *fakeRepo) RemoveOrderShare(_ context.Context, userID, computerID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	before := len(f.orderShares[userID])
	f.orderShares[userID] = slices.DeleteFunc(f.orderShares[userID], func(s OrderShare) bool { return s.ComputerID == computerID })
	return len(f.orderShares[userID]) < before, nil
}
