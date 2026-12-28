package pairing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// setupSessionTimeout bounds each setup session; an install still running after it is stuck, not slow.
const setupSessionTimeout = 15 * time.Minute

// InstanceSettings is pairing's seam onto the instance URL the setup turns point each provider's MCP entry at.
type InstanceSettings interface {
	GetInstanceURL(ctx context.Context) (string, error)
}

// StartSetup runs one setup turn per provider in the background, each on its models entry (by driver) with that entry's options,
// else the provider's default; only narrows the run to those drivers or instance ids, empty for every provider, and the drivers
// it leaves out are remembered as skipped. folder picks the harness project the turns run in, empty for the default.
func (s *Service) StartSetup(ctx context.Context, userID, computerID string, models map[string]string, options map[string][]harness.OptionSetting, folder string, only []string) (*SetupRun, error) {
	return s.startSetup(ctx, userID, computerID, only, models, options, folder, true)
}

// RetrySetupProvider runs one provider's setup turn alone on model and its options, empty for its default; on a confirmed provider it re-verifies.
func (s *Service) RetrySetupProvider(ctx context.Context, userID, computerID, provider, model string, options []harness.OptionSetting, folder string) (*SetupRun, error) {
	provider, err := validateProvider(provider)
	if err != nil {
		return nil, err
	}
	return s.startSetup(ctx, userID, computerID, []string{provider}, map[string]string{provider: model}, map[string][]harness.OptionSetting{provider: options}, folder, false)
}

// UpdateSkills rewrites Nexul's skills on the caller's computer in one turn on its first confirmed provider, in setup's order,
// on that provider's saved model and folder. The skills live in folders every provider reads, so the version the turn reports
// is recorded for every confirmed provider; it reconnects nothing and confirms no provider.
func (s *Service) UpdateSkills(ctx context.Context, userID, computerID string) (*SetupRun, error) {
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	setups, err := s.repo.ListProviderSetups(ctx, session.ID)
	if err != nil {
		return nil, fmt.Errorf("list provider setups for %s: %w", session.ID, err)
	}
	if !slices.ContainsFunc(setups, ProviderSetup.outdated) {
		return nil, fmt.Errorf("%w: no confirmed provider on %s has out-of-date skills; run setup to confirm a provider instead", apperrs.ErrInvalid, session.Name)
	}
	choices := session.SetupChoices
	projectID, err := s.setupProject(ctx, session, choices.Folder)
	// A saved folder deleted since would refuse the update with nothing to pick, so it runs in the default one.
	if errors.Is(err, errFolderNotOpened) {
		projectID, err = "", nil
	}
	if err != nil {
		return nil, err
	}
	p, err := s.firstConfirmedProvider(ctx, session, setups)
	if err != nil {
		return nil, err
	}
	driver := strings.ToLower(p.Driver)
	if !s.claimSetup(session.ID, []string{driver}) {
		return nil, fmt.Errorf("%w: setup is already running for %s on %s", apperrs.ErrConflict, p.Name, session.Name)
	}
	pick := SetupProvider{Provider: driver, Name: p.Name, Model: setupPick(choices.Models, p)}
	// A saved model the provider stopped listing would fail the turn, so it runs on the provider's default.
	if !slices.ContainsFunc(p.Models, func(m harness.ProviderModel) bool { return m.Slug == pick.Model }) {
		pick.Model = ""
	}
	if pick.Model != "" {
		pick.ModelOptions = setupPick(choices.ModelOptions, p)
	}
	run := &SetupRun{RunID: ids.New(), ComputerID: session.ID, Folder: choices.Folder, Providers: []SetupProvider{pick}, projectID: projectID}
	prompt := setupPrompt{ComputerID: session.ID, ComputerName: session.Name, Driver: p.Driver, ProviderName: p.Name}
	runCtx := context.WithoutCancel(ctx)
	s.setupRuns.Go(func() {
		defer logging.Recover(logging.FromCtx(runCtx), "setup run")
		defer s.releaseSetup(session.ID, driver)
		turn := s.endedByPanic(runCtx, userID, *run, p, SetupTurnSkills, func() SetupTurn {
			return s.runSkillsTurn(runCtx, userID, *run, p, pick, prompt)
		})
		if s.cutByShutdown(turn) {
			return
		}
		s.saveSetupTurn(runCtx, turn, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSetupFinished, Payload: SetupFinishedEvent{
			ComputerID: session.ID, UserID: userID, RunID: run.RunID, Confirmed: s.computerConfirmed(runCtx, userID, session.ID),
			Providers: []SetupTurnOutcome{{Provider: turn.Provider, State: turn.State, Status: turn.Status}}, MembersOnly: true,
		}})
	})
	return run, nil
}

// firstConfirmedProvider is the harness's first provider, one per driver as setup orders them, whose driver is confirmed.
func (s *Service) firstConfirmedProvider(ctx context.Context, session Computer, setups []ProviderSetup) (harness.Provider, error) {
	providers, err := s.harnessProviders(ctx, session)
	if err != nil {
		return harness.Provider{}, err
	}
	providers, err = setupProviders(providers, nil)
	if err != nil {
		return harness.Provider{}, err
	}
	for _, p := range providers {
		driver := strings.ToLower(p.Driver)
		if slices.ContainsFunc(setups, func(row ProviderSetup) bool { return row.Provider == driver && row.ConfirmedAt != nil }) {
			return p, nil
		}
	}
	return harness.Provider{}, fmt.Errorf("%w: T3 Code on %s lists none of its confirmed providers; run setup for the ones it lists instead", apperrs.ErrInvalid, session.Name)
}

// runSkillsTurn is one session that rewrites the skills from skill_get and reports their version through computer_setup_update.
func (s *Service) runSkillsTurn(ctx context.Context, userID string, run SetupRun, p harness.Provider, pick SetupProvider, prompt setupPrompt) SetupTurn {
	ctx, stop := s.stoppable(ctx, run.ComputerID, strings.ToLower(p.Driver))
	defer stop(nil)
	turn, client, ht, err := s.beginSetupTurn(ctx, userID, run, p, pick, SetupTurnSkills, "Updating skills")
	if err != nil {
		return s.endSetupTurn(turn, SetupTurnFailed, err.Error())
	}
	if reason := s.runSetupSession(ctx, client, ht, &turn, "Nexul skills update: "+p.Name, skillsUpdateInstructions(prompt)); reason != "" {
		return s.endSetupTurn(turn, SetupTurnFailed, reason)
	}
	setups, err := s.repo.ListProviderSetups(ctx, run.ComputerID)
	if err != nil {
		return s.endSetupTurn(turn, SetupTurnFailed, fmt.Sprintf("list provider setups for %s: %s", run.ComputerID, err))
	}
	// The update only starts while a provider is outdated, so none left outdated means this turn's report landed.
	if slices.ContainsFunc(setups, ProviderSetup.outdated) {
		return s.endSetupTurn(turn, SetupTurnFailed, "The turn ended without reporting the skills it wrote")
	}
	return s.endSetupTurn(turn, SetupTurnConfirmed, "Skills updated for every confirmed provider")
}

func (s *Service) startSetup(ctx context.Context, userID, computerID string, only []string, models map[string]string, options map[string][]harness.OptionSetting, folder string, remember bool) (*SetupRun, error) {
	choices, err := SetupChoices{Models: models, ModelOptions: options, Folder: folder}.clean()
	if err != nil {
		return nil, err
	}
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	folder = choices.Folder
	projectID, err := s.setupProject(ctx, session, folder)
	if err != nil {
		return nil, err
	}
	mcpURL, err := s.setupMCPURL(ctx)
	if err != nil {
		return nil, err
	}
	providers, err := s.harnessProviders(ctx, session)
	if err != nil {
		return nil, err
	}
	detected := detectedDrivers(providers)
	providers, err = setupProviders(providers, only)
	if err != nil {
		return nil, err
	}
	drivers := detectedDrivers(providers)
	if !s.claimSetup(session.ID, drivers) {
		return nil, fmt.Errorf("%w: setup is already running for %s on %s", apperrs.ErrConflict, strings.Join(drivers, " or "), session.Name)
	}
	release := func() {
		for _, driver := range drivers {
			s.releaseSetup(session.ID, driver)
		}
	}
	token, err := s.setupToken(ctx, session)
	if err != nil {
		release()
		return nil, err
	}
	if remember {
		choices.Skipped = skippedDrivers(detected, providers)
		if err := s.repo.SaveSetupChoices(ctx, userID, session.ID, choices); err != nil {
			release()
			return nil, err
		}
	}
	run := &SetupRun{RunID: ids.New(), ComputerID: session.ID, Folder: folder, Providers: make([]SetupProvider, 0, len(providers)), projectID: projectID}
	for _, p := range providers {
		model := setupPick(choices.Models, p)
		pick := SetupProvider{Provider: strings.ToLower(p.Driver), Name: p.Name, Model: model}
		if model != "" {
			pick.ModelOptions = setupPick(choices.ModelOptions, p)
		}
		run.Providers = append(run.Providers, pick)
	}
	prompt := setupPrompt{ComputerID: session.ID, ComputerName: session.Name, MCPURL: mcpURL, Token: token}
	runCtx := context.WithoutCancel(ctx)
	s.setupRuns.Go(func() {
		defer logging.Recover(logging.FromCtx(runCtx), "setup run")
		s.runSetup(runCtx, userID, *run, providers, prompt)
	})
	return run, nil
}

var errFolderNotOpened = errors.New("no T3 Code project")

// setupProject finds the harness project that opens folder, so setup never runs in a project whose folder is gone.
func (s *Service) setupProject(ctx context.Context, session Computer, folder string) (string, error) {
	if folder == "" {
		return "", nil
	}
	client, err := s.client(session.Kind)
	if err != nil {
		return "", err
	}
	projects, err := client.ListProjects(ctx, session.Session())
	if err != nil {
		return "", fmt.Errorf("list projects on %s: %w", session.Name, err)
	}
	folders := make([]string, 0, len(projects))
	for _, p := range projects {
		if p.Path == folder {
			return p.ID, nil
		}
		folders = append(folders, p.Path)
	}
	return "", fmt.Errorf("%w: %w on %s opens %s; add the folder in T3 Code first, or pick one it opens: %s",
		apperrs.ErrInvalid, errFolderNotOpened, session.Name, folder, strings.Join(folders, ", "))
}

// setupPick is the entry picked for p by driver kind or instance id, any case; the zero value leaves the provider on its own default.
func setupPick[T any](picks map[string]T, p harness.Provider) T {
	for key, pick := range picks {
		if strings.EqualFold(key, p.Driver) || strings.EqualFold(key, p.ID) {
			return pick
		}
	}
	var zero T
	return zero
}

// setupProviders keeps one instance per driver, since a confirmation is per driver; only narrows it to the named drivers or instances.
func setupProviders(providers []harness.Provider, only []string) ([]harness.Provider, error) {
	for _, name := range only {
		if !slices.ContainsFunc(providers, func(p harness.Provider) bool { return namesProvider(p, name) }) {
			return nil, fmt.Errorf("%w: provider %s is not available on this computer", apperrs.ErrInvalid, name)
		}
	}
	var out []harness.Provider
	for _, p := range providers {
		driver := strings.ToLower(p.Driver)
		if len(only) > 0 && !slices.ContainsFunc(only, func(name string) bool { return namesProvider(p, name) }) {
			continue
		}
		if slices.ContainsFunc(out, func(o harness.Provider) bool { return strings.ToLower(o.Driver) == driver }) {
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: the harness lists no usable provider to set up", apperrs.ErrInvalid)
	}
	return out, nil
}

// namesProvider is whether name, in any case, is p's driver kind or instance id.
func namesProvider(p harness.Provider, name string) bool {
	return strings.EqualFold(name, p.Driver) || strings.EqualFold(name, p.ID)
}

// detectedDrivers is the distinct driver kinds the harness lists, lowercase, in listed order.
func detectedDrivers(providers []harness.Provider) []string {
	var out []string
	for _, p := range providers {
		if driver := strings.ToLower(p.Driver); !slices.Contains(out, driver) {
			out = append(out, driver)
		}
	}
	return out
}

// skippedDrivers is every detected driver the run does not cover; never nil, so it stores as an empty list.
func skippedDrivers(detected []string, run []harness.Provider) []string {
	skipped := []string{}
	for _, driver := range detected {
		if !slices.ContainsFunc(run, func(p harness.Provider) bool { return strings.ToLower(p.Driver) == driver }) {
			skipped = append(skipped, driver)
		}
	}
	return skipped
}

func (s *Service) setupMCPURL(ctx context.Context) (string, error) {
	if s.instance == nil {
		return "", apperrs.Fatal(fmt.Errorf("%w: the instance URL reader is not wired", apperrs.ErrFatal))
	}
	instanceURL, err := s.instance.GetInstanceURL(ctx)
	if err != nil {
		return "", fmt.Errorf("read instance url: %w", err)
	}
	mcpURL := mcpURLFor(instanceURL)
	if mcpURL == "" {
		return "", fmt.Errorf("%w: set the instance URL first, the providers reach Nexul's MCP server through it", apperrs.ErrInvalid)
	}
	return mcpURL, nil
}

// setupToken reuses the token kept as it was minted while it is still the computer's active one, else mints its
// replacement, which only the person on their own device does (ADR 0567): an agent re-runs setup on that same token.
func (s *Service) setupToken(ctx context.Context, computer Computer) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	// Read again under the lock: a setup of another provider may have minted, or the computer gone, since computer was read.
	now, tokens, err := s.tokenComputer(ctx, computer.UserID, computer.ID)
	if err != nil {
		return "", err
	}
	computer = *now
	active, err := tokens.ComputerToken(ctx, computer.UserID, computer.ID)
	if err != nil {
		return "", fmt.Errorf("get mcp token for computer %s: %w", computer.ID, err)
	}
	if raw := s.storedSetupToken(computer); active != nil && raw != "" && strings.HasSuffix(raw, active.Prefix) {
		return raw, nil
	}
	if actor, _ := identity.ActorFromCtx(ctx); !actor.OnOwnDevice() {
		return "", errMintOnOwnDevice
	}
	raw, _, err := s.mintAndKeep(ctx, tokens, computer)
	return raw, err
}

// storedSetupToken is "" when there is no readable copy; an unreadable one is replaced by a fresh mint, not a failure.
func (s *Service) storedSetupToken(computer Computer) string {
	if computer.SetupMCPToken == "" {
		return ""
	}
	raw, err := crypto.Decrypt(s.key, computer.SetupMCPToken)
	if err != nil {
		return ""
	}
	return string(raw)
}

func setupKey(computerID, driver string) string { return computerID + "/" + driver }

// claimSetup claims every driver or none, so a driver runs one setup turn at a time while the others run beside it.
func (s *Service) claimSetup(computerID string, drivers []string) bool {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if slices.ContainsFunc(drivers, func(d string) bool { _, claimed := s.settingUp[setupKey(computerID, d)]; return claimed }) {
		return false
	}
	for _, d := range drivers {
		s.settingUp[setupKey(computerID, d)] = nil
	}
	return true
}

// errSetupStopped is why a turn the person stopped ends, so its session tells a stop from a timeout.
var errSetupStopped = errors.New("setup turn stopped")

// stoppable gives a driver's running turn a context that StopSetupProvider cancels; the turn calls the returned stop when it ends.
func (s *Service) stoppable(ctx context.Context, computerID, driver string) (context.Context, context.CancelCauseFunc) {
	ctx, stop := context.WithCancelCause(ctx)
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if _, claimed := s.settingUp[setupKey(computerID, driver)]; claimed {
		s.settingUp[setupKey(computerID, driver)] = stop
	}
	return ctx, stop
}

// ForgetSetupProvider removes a provider T3 Code no longer lists from the caller's computer: its confirmation and its setup turns.
// A provider T3 Code still lists is switched off instead, and one with a turn running is stopped first.
func (s *Service) ForgetSetupProvider(ctx context.Context, userID, computerID, provider string) error {
	provider, err := validateProvider(provider)
	if err != nil {
		return err
	}
	driver := strings.ToLower(provider)
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return err
	}
	s.setupMu.Lock()
	_, running := s.settingUp[setupKey(session.ID, driver)]
	s.setupMu.Unlock()
	if running {
		return fmt.Errorf("%w: %s has a setup turn running on %s; stop it first", apperrs.ErrInvalid, provider, session.Name)
	}
	listed, err := s.harnessProviders(ctx, session)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(listed, func(p harness.Provider) bool { return strings.EqualFold(p.Driver, driver) }) {
		return fmt.Errorf("%w: T3 Code on %s still lists %s; switch it off instead", apperrs.ErrInvalid, session.Name, provider)
	}
	evt := setupEvent(SetupChangedEvent{ComputerID: session.ID, UserID: userID, Provider: driver})
	if err := s.repo.ForgetSetupProvider(ctx, session.ID, driver, evt); err != nil {
		return fmt.Errorf("forget %s on %s: %w", driver, session.ID, err)
	}
	return nil
}

// StopSetupProvider ends a provider's running setup or skills turn on the caller's computer; the turn ends failed as Stopped.
func (s *Service) StopSetupProvider(ctx context.Context, userID, computerID, provider string) error {
	provider, err := validateProvider(provider)
	if err != nil {
		return err
	}
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return err
	}
	s.setupMu.Lock()
	stop := s.settingUp[setupKey(session.ID, strings.ToLower(provider))]
	s.setupMu.Unlock()
	if stop == nil {
		return fmt.Errorf("%w: no setup turn is running for %s on %s", apperrs.ErrInvalid, provider, session.Name)
	}
	stop(errSetupStopped)
	return nil
}

func (s *Service) releaseSetup(computerID, driver string) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	delete(s.settingUp, setupKey(computerID, driver))
}

// runSetup runs every provider's turn at once, each freeing its driver as it ends; the last to end publishes the run's outcome.
func (s *Service) runSetup(ctx context.Context, userID string, run SetupRun, providers []harness.Provider, prompt setupPrompt) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		outcomes = make([]SetupTurnOutcome, len(providers))
		left     = len(providers)
	)
	for i, p := range providers {
		turnPrompt := prompt
		turnPrompt.Driver, turnPrompt.ProviderName = p.Driver, p.Name
		wg.Go(func() {
			defer logging.Recover(logging.FromCtx(ctx), "setup turn")
			defer s.releaseSetup(run.ComputerID, strings.ToLower(p.Driver))
			turn := s.endedByPanic(ctx, userID, run, p, SetupTurnSetup, func() SetupTurn {
				return s.runSetupTurn(ctx, userID, run, p, run.Providers[i], turnPrompt)
			})
			if s.cutByShutdown(turn) {
				return
			}
			mu.Lock()
			outcomes[i] = SetupTurnOutcome{Provider: turn.Provider, State: turn.State, Status: turn.Status}
			left--
			last := left == 0
			mu.Unlock()
			if !last {
				s.saveSetupTurn(ctx, turn)
				return
			}
			s.saveSetupTurn(ctx, turn, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSetupFinished, Payload: SetupFinishedEvent{
				ComputerID: run.ComputerID, UserID: userID, RunID: run.RunID, Confirmed: s.computerConfirmed(ctx, userID, run.ComputerID),
				Providers: outcomes, MembersOnly: true,
			}})
		})
	}
	wg.Wait()
}

// endedByPanic runs a provider's turn; a panic in it is logged and ends the turn as failed, so the run still ends and says so.
func (s *Service) endedByPanic(ctx context.Context, userID string, run SetupRun, p harness.Provider, kind SetupTurnKind, runTurn func() SetupTurn) SetupTurn {
	var turn SetupTurn
	returned := false
	func() {
		defer logging.Recover(logging.FromCtx(ctx), "setup turn")
		turn = runTurn()
		returned = true
	}()
	if returned {
		return turn
	}
	driver := strings.ToLower(p.Driver)
	turn = SetupTurn{
		ID: ids.New(), RunID: run.RunID, ComputerID: run.ComputerID, UserID: userID, Provider: driver, ProviderName: p.Name,
		Kind: kind, Transcript: []harness.Activity{}, StartedAt: s.now().UTC(),
	}
	running, err := s.repo.ListRunningSetupTurns(ctx)
	if err != nil {
		logging.FromCtx(ctx).Error("read the setup turn a panic ended", "computer_id", run.ComputerID, "provider", driver, "error", err)
	}
	if i := slices.IndexFunc(running, func(t SetupTurn) bool { return t.RunID == run.RunID && t.Provider == driver }); i >= 0 {
		turn = running[i]
	}
	return s.endSetupTurn(turn, SetupTurnFailed, "Nexul stopped this on an error of its own; try again")
}

// beginSetupTurn saves the provider's turn as running, then resolves where its sessions run.
func (s *Service) beginSetupTurn(ctx context.Context, userID string, run SetupRun, p harness.Provider, pick SetupProvider, kind SetupTurnKind, status string) (SetupTurn, harness.Client, harness.Target, error) {
	turn := SetupTurn{
		ID: ids.New(), RunID: run.RunID, ComputerID: run.ComputerID, UserID: userID, Provider: strings.ToLower(p.Driver), ProviderName: p.Name, Model: pick.Model,
		Kind: kind, State: SetupTurnRunning, Status: status, Transcript: []harness.Activity{}, StartedAt: s.now().UTC(),
	}
	s.saveSetupTurn(ctx, turn)
	target, err := s.ResolveSetupTurnTarget(ctx, userID, run.ComputerID, p.ID, run.projectID)
	if err != nil {
		return turn, nil, harness.Target{}, err
	}
	client, err := s.client(target.Computer.Kind)
	if err != nil {
		return turn, nil, harness.Target{}, err
	}
	// Sessions run on the picked model only: the pairing defaults' model belongs to one provider, not every provider.
	ht := harness.Target{Session: target.Computer.Session(), ProjectID: target.HarnessProjectID, Provider: target.Provider, Model: pick.Model, ModelOptions: pick.ModelOptions}
	return turn, client, ht, nil
}

// runSetupTurn is a prepare session that connects MCP and installs skills, then a fresh session that loads them and confirms.
func (s *Service) runSetupTurn(ctx context.Context, userID string, run SetupRun, p harness.Provider, pick SetupProvider, prompt setupPrompt) SetupTurn {
	computerID := run.ComputerID
	ctx, stop := s.stoppable(ctx, computerID, strings.ToLower(p.Driver))
	defer stop(nil)
	turn, client, ht, err := s.beginSetupTurn(ctx, userID, run, p, pick, SetupTurnSetup, "Connecting Nexul and installing skills")
	if err != nil {
		return s.endSetupTurn(turn, SetupTurnFailed, err.Error())
	}
	if reason := setupBlocker(p); reason != "" {
		return s.endSetupTurn(turn, SetupTurnFailed, reason)
	}
	if reason := s.runSetupSession(ctx, client, ht, &turn, "Nexul setup: "+p.Name, prepareInstructions(prompt)); reason != "" {
		return s.endSetupTurn(turn, SetupTurnFailed, reason)
	}
	turn.Status = "Checking the skills " + p.Name + " discovered"
	s.saveSetupTurn(ctx, turn)
	if reason := s.runSetupSession(ctx, client, ht, &turn, "Nexul setup check: "+p.Name, confirmInstructions(prompt)); reason != "" {
		return s.endSetupTurn(turn, SetupTurnFailed, reason)
	}
	skills, err := s.confirmedSkillsSince(ctx, computerID, turn.Provider, turn.StartedAt)
	if err != nil {
		return s.endSetupTurn(turn, SetupTurnFailed, err.Error())
	}
	if skills == nil {
		return s.endSetupTurn(turn, SetupTurnFailed, "The turn ended without confirming "+p.Name)
	}
	return s.endSetupTurn(turn, SetupTurnConfirmed, fmt.Sprintf("Confirmed with %d skills", len(skills)))
}

// runSetupSession runs one fresh harness session to its end; the returned reason is empty only when it finished.
func (s *Service) runSetupSession(ctx context.Context, client harness.Client, target harness.Target, turn *SetupTurn, title, prompt string) string {
	ctx, cancel := context.WithTimeout(ctx, setupSessionTimeout)
	defer cancel()
	target.TurnID, target.Opening = ids.New(), func(sessionID string) { target.SessionID = sessionID }
	started, err := client.StartTurn(ctx, target, title, harness.TurnPrompts{Full: prompt, Incremental: prompt})
	if err != nil {
		s.takeBackSetup(ctx, client, target, err)
		if errors.Is(context.Cause(ctx), errSetupStopped) {
			return "Stopped"
		}
		return "Could not start the setup turn: " + err.Error()
	}
	target.SessionID, target.TurnID = started.SessionID, started.TurnID
	reply := ""
	for {
		select {
		case u, ok := <-started.Updates:
			if !ok {
				return "The harness closed the setup turn without a result"
			}
			reason, done := s.setupUpdate(ctx, turn, u, &reply)
			if !done {
				continue
			}
			if u.Question != nil {
				s.interruptSetup(ctx, client, target)
			}
			return reason
		case <-ctx.Done():
			s.interruptSetup(ctx, client, target)
			if errors.Is(context.Cause(ctx), errSetupStopped) {
				return "Stopped"
			}
			return fmt.Sprintf("No result within %s", setupSessionTimeout)
		}
	}
}

// setupUpdate records one update; done means the session is over, with an empty reason only when it finished.
func (s *Service) setupUpdate(ctx context.Context, turn *SetupTurn, u harness.Update, reply *string) (string, bool) {
	if u.Activity != nil {
		s.recordSetupActivity(ctx, turn, *u.Activity)
		return "", false
	}
	if u.Snapshot != nil && u.Snapshot.Text != "" {
		*reply = u.Snapshot.Text
		if !u.Snapshot.Streaming {
			s.recordSetupText(ctx, turn, reply)
		}
		return "", false
	}
	if u.Question != nil {
		return "The agent stopped to ask a question; setup runs unattended", true
	}
	if u.Terminal == nil {
		return "", false
	}
	s.recordSetupText(ctx, turn, reply)
	if u.Terminal.State == harness.TurnDone {
		return "", true
	}
	if u.Terminal.LastError != "" {
		return u.Terminal.LastError, true
	}
	return "The setup turn ended " + string(u.Terminal.State), true
}

// recordSetupText records a closed message as a text step where it was said, then clears it so it is never recorded twice.
func (s *Service) recordSetupText(ctx context.Context, turn *SetupTurn, reply *string) {
	if *reply == "" {
		return
	}
	s.recordSetupActivity(ctx, turn, harness.Activity{Kind: harness.ActivityText, Summary: harness.Preview(*reply, 160), Detail: harness.CapDetail(*reply), At: s.now().UTC()})
	*reply = ""
}

// recordSetupActivity hides tokens as the step enters the transcript, so neither the saved turn nor the live line carries one.
func (s *Service) recordSetupActivity(ctx context.Context, turn *SetupTurn, a harness.Activity) {
	a.Summary, a.Detail = redact.Tokens(a.Summary), redact.Tokens(a.Detail)
	turn.appendStep(a)
	if s.bus == nil || a.Summary == "" {
		return
	}
	frame := SetupTurnActivityEvent{
		ComputerID: turn.ComputerID, UserID: turn.UserID, RunID: turn.RunID, TurnID: turn.ID, Provider: turn.Provider,
		Status: harness.Preview(a.Summary, 120), CallID: a.CallID, Kind: string(a.Kind), Tool: a.Tool, At: a.At, MembersOnly: true,
	}
	if a.Kind == harness.ActivityText || a.Kind == harness.ActivityReasoning {
		frame.Text = a.Detail
	}
	err := s.bus.Publish(ctx, TopicSetupTurnActivity, frame)
	if err != nil {
		logging.FromCtx(ctx).Warn("publish setup turn activity", "computer_id", turn.ComputerID, "error", err)
	}
}

func (s *Service) interruptSetup(ctx context.Context, client harness.Client, target harness.Target) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := client.Interrupt(ctx, target); err != nil {
		logging.FromCtx(ctx).Warn("interrupt setup turn", "session", target.SessionID, "error", err)
	}
}

// takeBackSetup stops the agent of a session given up on with its prompt out, after the turn ended, since T3 may take a
// while to start it. A stopping server cannot reach it.
func (s *Service) takeBackSetup(ctx context.Context, client harness.Client, target harness.Target, err error) {
	var unanswered *harness.UnansweredError
	if !errors.As(err, &unanswered) || s.shuttingDown() {
		return
	}
	s.setupRuns.Go(func() {
		defer logging.Recover(logging.FromCtx(ctx), "setup take back")
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), harness.TakeBackWithin(target))
		defer cancel()
		if _, err := client.TakeBack(ctx, target); err != nil {
			logging.FromCtx(ctx).Warn("take back setup turn", "session", target.SessionID, "error", err)
		}
	})
}

// confirmedSkillsSince returns the skills a confirmation made during this turn recorded, nil when none was made.
func (s *Service) confirmedSkillsSince(ctx context.Context, computerID, driver string, since time.Time) ([]string, error) {
	setups, err := s.repo.ListProviderSetups(ctx, computerID)
	if err != nil {
		return nil, fmt.Errorf("list provider setups for %s: %w", computerID, err)
	}
	for _, p := range setups {
		if p.Provider == driver && p.ConfirmedAt != nil && !p.ConfirmedAt.Before(since.Truncate(time.Second)) {
			return p.Skills, nil
		}
	}
	return nil, nil
}

func (s *Service) computerConfirmed(ctx context.Context, userID, computerID string) bool {
	computer, err := s.repo.GetComputer(ctx, userID, computerID)
	if err != nil {
		logging.FromCtx(ctx).Error("read computer after setup", "computer_id", computerID, "error", err)
		return false
	}
	return computer.SetupConfirmedAt != nil
}

func (s *Service) endSetupTurn(turn SetupTurn, state SetupTurnState, status string) SetupTurn {
	now := s.now().UTC()
	turn.State, turn.Status, turn.EndedAt = state, redact.Tokens(status), &now
	return turn
}

// SetShutdown gives the channel that closes as the server begins to stop, before it closes the way to any computer.
func (s *Service) SetShutdown(shutdown <-chan struct{}) { s.shutdown = shutdown }

// cutByShutdown is a turn that failed because the server is stopping. Its row stays running, for the next boot to end with
// the true reason.
func (s *Service) cutByShutdown(turn SetupTurn) bool {
	return s.shuttingDown() && turn.State == SetupTurnFailed
}

func (s *Service) shuttingDown() bool {
	select {
	case <-s.shutdown:
		return true
	default:
		return false
	}
}

// EndSetupTurnsAfterRestart ends the setup and skills turns only the previous process watched, so their providers can run
// again; call it at boot, before any setup starts.
func (s *Service) EndSetupTurnsAfterRestart(ctx context.Context) error {
	turns, err := s.repo.ListRunningSetupTurns(ctx)
	if err != nil {
		return fmt.Errorf("list running setup turns: %w", err)
	}
	for i, turn := range turns {
		turn = s.endSetupTurn(turn, SetupTurnFailed, "Nexul restarted before this finished")
		if slices.ContainsFunc(turns[i+1:], func(t SetupTurn) bool { return t.RunID == turn.RunID }) {
			s.saveSetupTurn(ctx, turn)
			continue
		}
		outcomes, err := s.runOutcomes(ctx, turn)
		if err != nil {
			return err
		}
		s.saveSetupTurn(ctx, turn, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSetupFinished, Payload: SetupFinishedEvent{
			ComputerID: turn.ComputerID, UserID: turn.UserID, RunID: turn.RunID, Confirmed: s.computerConfirmed(ctx, turn.UserID, turn.ComputerID),
			Providers: outcomes, MembersOnly: true,
		}})
	}
	return nil
}

// runOutcomes is how each provider of last's run ended, last being the one not saved yet.
func (s *Service) runOutcomes(ctx context.Context, last SetupTurn) ([]SetupTurnOutcome, error) {
	saved, err := s.repo.ListLatestSetupTurns(ctx, last.ComputerID)
	if err != nil {
		return nil, fmt.Errorf("list setup turns for %s: %w", last.ComputerID, err)
	}
	var out []SetupTurnOutcome
	for _, t := range saved {
		if t.RunID == last.RunID && t.TurnID != last.ID {
			out = append(out, SetupTurnOutcome{Provider: t.Provider, State: t.State, Status: t.Status})
		}
	}
	return append(out, SetupTurnOutcome{Provider: last.Provider, State: last.State, Status: last.Status}), nil
}

// saveSetupTurn writes the turn with its changed event; a failed write is logged, the run carries on.
func (s *Service) saveSetupTurn(ctx context.Context, turn SetupTurn, evts ...eventbus.OutboxEvent) {
	turn.Status, turn.UpdatedAt = redact.Tokens(turn.Status), s.now().UTC()
	changed := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicSetupTurnChanged, Payload: SetupTurnChangedEvent{
		ComputerID: turn.ComputerID, UserID: turn.UserID, RunID: turn.RunID, TurnID: turn.ID, Provider: turn.Provider,
		ProviderName: turn.ProviderName, Model: turn.Model, State: turn.State, Status: turn.Status, StartedAt: turn.StartedAt, EndedAt: turn.EndedAt,
		MembersOnly: true,
	}}
	if err := s.repo.SaveSetupTurn(ctx, turn, append([]eventbus.OutboxEvent{changed}, evts...)...); err != nil {
		logging.FromCtx(ctx).Error("save setup turn", "computer_id", turn.ComputerID, "provider", turn.Provider, "error", err)
	}
}
