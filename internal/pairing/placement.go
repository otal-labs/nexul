package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// ProjectRemotes reads the git remotes a project's checkout is found by on a computer (ADR 0165).
type ProjectRemotes interface {
	// ProjectRemotes returns each repository of projectID, with its role.
	ProjectRemotes(ctx context.Context, projectID string) ([]ProjectRemote, error)
}

// ProjectRemote is one repository of a project as T3 normalizes a remote: github.com/owner/name, lowercase and without a port.
type ProjectRemote struct {
	Remote string
	// Repository is the same repository as owner/name, lowercase, which a checkout is kept under.
	Repository string
	// App is the repository the project deploys; a run that names no repository works on it (ADR 0204).
	App bool
}

// Room is how a computer's runs at once bears on where a run lands (ADR 0166).
type Room int

const (
	// RoomIgnored is a chat's: runs at once counts play runs only.
	RoomIgnored Room = iota
	// RoomPreferred is a pressed run's: room picks the computer, but a run with every computer full still starts.
	RoomPreferred
	// RoomRequired is a queued run's: it waits while no ready computer has room.
	RoomRequired
)

// RunRequest is what a run asks of the person's computers.
type RunRequest struct {
	UserID    string
	ProjectID string
	// ComputerIDs is the run's own list; empty takes the project link's, else the person's order.
	ComputerIDs []string
	// HarnessProjectID is the checkout picked on ComputerIDs' only computer.
	HarnessProjectID string
	// Repository is the project repository the run works on, as owner/name; empty, or not one of the project's, takes
	// the tests repository for Tests, else the app's (ADR 0204).
	Repository string
	// Tests is a run of a play that works on the project's tests repository.
	Tests bool
	// Needs are labels the computer must have, its own or from its facts; a computer missing one is passed over (ADR 0197).
	Needs []string
	// ComputerRule is the auto play's narrowing of the person's computers; a computer it leaves out is passed over (ADR 0214).
	ComputerRule labels.ComputerRule
	Provider     string
	Model        string
	ModelOptions []harness.OptionSetting
	Room         Room
	// Person is a run someone pressed: with no computer holding the project it asks where instead of failing.
	Person bool
	// Auto is a run an auto play started; a computer switched off for auto plays is passed over.
	Auto bool
	// Assigned is a run its person queued ahead of time: their own computers take it, but one shared with them whose
	// owner switched off auto plays is passed over, since nobody there chose it (ADR 0281).
	Assigned bool
	// OwnOnly passes over every computer someone else shared with the person: a run they agreed to pay for (ADR 0344).
	OwnOnly bool
	// OwnToken is a play's run with every tool, which on the person's own computer needs a token of its own (ADR 0606).
	OwnToken bool
	// Chat runs in the computer's chat folder when no computer has a checkout of the project.
	Chat bool
}

// ResolveRun lands a run on the first ready computer, behind the setup gate; a pick on a pressed run is remembered.
func (s *Service) ResolveRun(ctx context.Context, req RunRequest) (*ResolvedTarget, error) {
	return s.place(ctx, req, true)
}

// PreviewRun is where ResolveRun would land now, from what Nexul last heard, without asking any computer.
func (s *Service) PreviewRun(ctx context.Context, req RunRequest) (*ResolvedTarget, error) {
	target, err := s.place(ctx, req, false)
	if err != nil {
		return nil, err
	}
	target.Computer.BearerToken = ""
	return target, nil
}

// plan is what a run carries to every computer it tries: its model, where its threads start, and how it picks.
type plan struct {
	req       RunRequest
	link      ProjectLink
	pick      modelPick
	worktree  bool
	placement Placement
	clone     bool
	remotes   []ProjectRemote
	readRepos bool
}

// mayRun refuses a run for nobody, for a closed account, or on a server that cannot read its computers' sessions.
func (s *Service) mayRun(ctx context.Context, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	if len(s.key) == 0 {
		return apperrs.Fatal(fmt.Errorf("%w: pairing encryption key is not configured", apperrs.ErrFatal))
	}
	return s.requireActive(ctx, userID)
}

func (s *Service) place(ctx context.Context, req RunRequest, live bool) (*ResolvedTarget, error) {
	if err := s.mayRun(ctx, req.UserID); err != nil {
		return nil, err
	}
	req.ProjectID, req.HarnessProjectID = strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.HarnessProjectID)
	if req.HarnessProjectID != "" && len(req.ComputerIDs) != 1 {
		return nil, fmt.Errorf("%w: a T3 project needs the one computer it is on", apperrs.ErrInvalid)
	}
	ruleIDs, err := s.liveRuleIDs(ctx, req.UserID, req.ComputerRule.IDs)
	if err != nil {
		return nil, err
	}
	req.ComputerRule.IDs = ruleIDs
	p, err := s.planRun(ctx, req)
	if err != nil {
		return nil, err
	}
	computers, err := s.candidates(ctx, p)
	if err != nil {
		return nil, err
	}
	computers = slices.DeleteFunc(computers, Computer.IsUnfinishedSetup)
	target, misses, err := s.land(ctx, p, computers, live)
	if err != nil || target != nil {
		return target, err
	}
	if p.req.Chat && p.req.ProjectID != "" && allMissingProject(misses) {
		p.req.ProjectID = ""
		if target, misses, err = s.land(ctx, p, computers, live); err != nil || target != nil {
			return target, err
		}
	}
	return nil, refusal(req, computers, misses)
}

func (s *Service) planRun(ctx context.Context, req RunRequest) (*plan, error) {
	defaults, err := s.repo.GetDefaults(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("get defaults: %w", err)
	}
	var link ProjectLink
	if req.ProjectID != "" {
		if link, err = s.repo.GetProjectLink(ctx, req.UserID, req.ProjectID); err != nil {
			return nil, fmt.Errorf("get project link %s: %w", req.ProjectID, err)
		}
	}
	pick := modelPick{provider: strings.TrimSpace(req.Provider), model: strings.TrimSpace(req.Model), options: req.ModelOptions}
	pick = fillPick(fillPick(pick, modelPick{link.Provider, link.Model, link.ModelOptions}), modelPick{defaults.Provider, defaults.Model, defaults.ModelOptions})
	startIn := cmp.Or(link.StartIn, defaults.StartIn)
	placement := defaults.Placement
	if len(link.Computers) > 0 && link.Placement != "" {
		placement = link.Placement
	}
	return &plan{
		req: req, link: link, pick: pick, worktree: startIn == StartInWorktree, placement: placement, clone: defaults.CloneAutomatically,
	}, nil
}

// candidates are the computers a run may land on, in order: its own list, else the project's, else the person's.
func (s *Service) candidates(ctx context.Context, p *plan) ([]Computer, error) {
	ids := p.req.ComputerIDs
	if len(ids) == 0 {
		ids = p.link.Computers
	}
	if len(ids) == 0 {
		return s.orderedComputers(ctx, p.req.UserID)
	}
	own, err := s.repo.ListComputers(ctx, p.req.UserID)
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	out := make([]Computer, 0, len(ids))
	for _, id := range ids {
		i := slices.IndexFunc(own, func(c Computer) bool { return c.ID == strings.TrimSpace(id) })
		if i >= 0 {
			out = append(out, own[i])
			continue
		}
		shared, err := s.runComputer(ctx, p.req.UserID, strings.TrimSpace(id))
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return nil, err
		}
		if err != nil && len(p.req.ComputerIDs) > 0 {
			return nil, &NotConfiguredError{Reason: ReasonUnpaired}
		}
		if err == nil {
			out = append(out, *shared)
		}
	}
	return out, nil
}

// ErrRuleComputersGone ends a run at once rather than waiting or widening an "only these" rule to the person's other computers.
var ErrRuleComputersGone = fmt.Errorf("%w: every computer the auto play's computer rule names was removed or is no longer shared", apperrs.ErrInvalid)

// liveRuleIDs drops the rule's ids userID may no longer run on, so a removed or unshared computer never holds a run forever.
func (s *Service) liveRuleIDs(ctx context.Context, userID string, ids []string) ([]string, error) {
	live := make([]string, 0, len(ids))
	for _, id := range ids {
		_, err := s.runComputer(ctx, userID, id)
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			live = append(live, id)
		}
	}
	if len(ids) > 0 && len(live) == 0 {
		return nil, ErrRuleComputersGone
	}
	return live, nil
}

// miss is one computer a run passed over: the line every client shows, and the refusal it would be on its own.
type miss struct {
	pass PassOver
	nc   *NotConfiguredError
}

// option is a computer that can take the run, with the checkout it runs in and how busy it is.
type option struct {
	computer Computer
	checkout string
	running  int
	full     bool
	provider ProviderFacts
	// anyway takes a computer with no usage left, once nothing else took a run that does not wait.
	anyway bool
}

// land tries each ready computer in placement order; with none taking the run it returns no target and every miss.
func (s *Service) land(ctx context.Context, p *plan, computers []Computer, live bool) (*ResolvedTarget, []miss, error) {
	if len(computers) == 0 {
		return nil, nil, nil
	}
	tries, misses, err := s.sortOut(ctx, p, computers)
	if err != nil {
		return nil, nil, err
	}
	for i := 0; i < len(tries); i++ {
		o := tries[i]
		target, m, err := s.tryOption(ctx, p, o, live)
		if err != nil {
			return nil, nil, err
		}
		if m == nil {
			target.PassedOver = passesBut(misses, o.computer.ID)
			return target, nil, nil
		}
		misses = append(slices.DeleteFunc(misses, func(was miss) bool { return was.pass.ComputerID == o.computer.ID }), *m)
		if m.pass.Why == PassOverSpent && p.req.Room != RoomRequired {
			o.anyway = true
			tries = append(tries, o)
		}
	}
	return nil, misses, nil
}

// sortOut is the computers a run may try, in the order to try them, and why each of the others can't take it.
func (s *Service) sortOut(ctx context.Context, p *plan, computers []Computer) ([]option, []miss, error) {
	ids := make([]string, 0, len(computers))
	for _, c := range computers {
		ids = append(ids, c.ID)
	}
	running, err := s.repo.CountRunning(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	var misses []miss
	var ready, spent, full []option
	for _, c := range computers {
		o, m, err := s.check(ctx, p, c, running[c.ID])
		if err != nil {
			return nil, nil, err
		}
		if m != nil {
			misses = append(misses, *m)
		}
		if o != nil && o.full {
			full = append(full, *o)
		}
		if o == nil || o.full {
			continue
		}
		if m := s.spent(p, c, o.provider); m != nil {
			misses = append(misses, *m)
			spent = append(spent, *o)
			continue
		}
		ready = append(ready, *o)
	}
	tries := byPlacement(ready, p.placement)
	// Any run asks a spent computer before giving up on it; a queued one, tried every minute, only now and then.
	for _, o := range spent {
		if p.req.Room != RoomRequired || s.usageStale(o.computer.ID) {
			tries = append(tries, o)
		}
	}
	if p.req.Room == RoomPreferred {
		tries = append(tries, full...)
	}
	return tries, misses, nil
}

// byPlacement orders ready computers: as they are for in order, least busy for their size first for spread.
func byPlacement(ready []option, placement Placement) []option {
	if placement != PlacementSpread {
		return ready
	}
	out := slices.Clone(ready)
	slices.SortStableFunc(out, func(a, b option) int {
		return cmp.Compare(a.running*runsAtOnce(b.computer), b.running*runsAtOnce(a.computer))
	})
	return out
}

func runsAtOnce(c Computer) int {
	return max(c.RunsAtOnce, MinRunsAtOnce)
}

// tryOption makes the target on o's computer; live, it asks the computer through the setup gate, and a computer that
// does not answer or is not set up becomes a miss so the run moves on.
func (s *Service) tryOption(ctx context.Context, p *plan, o option, live bool) (*ResolvedTarget, *miss, error) {
	c := o.computer
	if live && p.req.Person && p.req.HarnessProjectID != "" {
		if err := s.requireListedProject(ctx, p.req.UserID, c.ID, p.req.HarnessProjectID); err != nil {
			return nil, nil, err
		}
		remotes, err := s.remotes(ctx, p)
		if err != nil {
			return nil, nil, err
		}
		pick := Checkout{ComputerID: c.ID, Repository: repositoryOf(p.req.repository(remotes)), HarnessProjectID: p.req.HarnessProjectID}
		if err := s.repo.SaveCheckout(ctx, p.req.UserID, p.req.ProjectID, pick); err != nil {
			return nil, nil, err
		}
		s.announceShown(ctx, c.ID)
	}
	decrypted, err := crypto.Decrypt(s.key, c.BearerToken)
	if err != nil {
		return nil, nil, fmt.Errorf("decrypt bearer token for computer %s: %w", c.ID, err)
	}
	c.BearerToken = string(decrypted)
	target := &ResolvedTarget{
		Computer: c, HarnessProjectID: o.checkout, Provider: p.pick.provider, Model: p.pick.model, ModelOptions: p.pick.options, Worktree: p.worktree,
	}
	target.provider = o.provider
	if live {
		gated, err := s.requireSetup(ctx, target)
		var nc *NotConfiguredError
		if errors.As(err, &nc) && (nc.Reason == ReasonOffline || nc.Reason == ReasonSetupRequired) {
			return nil, &miss{pass: passOf(c, nc), nc: nc}, nil
		}
		if err != nil {
			return nil, nil, err
		}
		target = gated
	}
	if m := s.spent(p, c, target.provider); m != nil && !o.anyway {
		return nil, m, nil
	}
	return target, nil, nil
}

// spent passes c over while its owner has it do so and provider has nothing left for the run's model; on a computer
// shared with the person it says no more than that.
func (s *Service) spent(p *plan, c Computer, provider ProviderFacts) *miss {
	if !c.SkipWhenSpent {
		return nil
	}
	now := s.now()
	i := slices.IndexFunc(provider.Usage, func(w harness.UsageWindow) bool { return w.SpentFor(p.pick.model, now) })
	if i < 0 {
		return nil
	}
	text := fmt.Sprintf("%s has no %s usage left", c.Name, provider.Name)
	if w := provider.Usage[i]; c.UserID == p.req.UserID {
		text = fmt.Sprintf("%s (%s) until %s", text, w.Label, w.ResetsAt.UTC().Format("2006-01-02 15:04 UTC"))
	}
	return &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverSpent, Text: text}}
}

// takesNo is why c takes no run of this kind whatever its state, "" when it may.
func takesNo(c Computer, req RunRequest) (string, PassOverReason) {
	if c.PlaysOff {
		return " is switched off for plays", PassOverNoPlays
	}
	shared := c.UserID != req.UserID
	if req.OwnOnly && shared {
		return " is shared with you, and a goal's pieces and a pipeline's steps run only on your own computers", PassOverNoAutoPlays
	}
	if c.AutoPlaysOff && (req.Auto || req.Assigned && shared) {
		return " takes no auto plays", PassOverNoAutoPlays
	}
	return "", ""
}

// check is what Nexul last heard about c, in the order a gap is named: taking plays at all, reachable, set up for the run's provider,
// offering its model, having the play's needs, holding the project's checkout, and with room.
func (s *Service) check(ctx context.Context, p *plan, c Computer, running int) (*option, *miss, error) {
	if text, why := takesNo(c, p.req); text != "" {
		return nil, &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: why, Text: c.Name + text}}, nil
	}
	if p.req.ComputerRule.LeftOut(c.ID, func(l string) bool { return hasLabel(c, l) }) {
		return nil, &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverRuleOut, Text: c.Name + " is left out by the auto play's computer rule"}}, nil
	}
	if m := s.reachable(ctx, c); m != nil {
		return nil, m, nil
	}
	provider, m, err := s.providerReady(ctx, p, c)
	if m != nil || err != nil {
		return nil, m, err
	}
	if text := s.noRunToken(p, c, provider); text != "" {
		return nil, &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverNoRunToken, Text: c.Name + text}}, nil
	}
	if need := missingNeed(c, p.req.Needs); need != "" {
		return nil, &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverMissingNeed, Text: c.Name + " doesn't have " + need}}, nil
	}
	checkout, m, err := s.checkout(ctx, p, c)
	if m != nil || err != nil {
		return nil, m, err
	}
	o := &option{computer: c, checkout: checkout, running: running, provider: provider}
	if p.req.Room == RoomIgnored || running < runsAtOnce(c) {
		return o, nil, nil
	}
	o.full = true
	text := fmt.Sprintf("%s is full (%d of %d running)", c.Name, running, runsAtOnce(c))
	return o, &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverFull, Text: text}}, nil
}

// noRunToken is why c can't give a run the token of its own it needs there, as last heard, "" when it can or needs none.
func (s *Service) noRunToken(p *plan, c Computer, provider ProviderFacts) string {
	if !p.req.OwnToken || c.UserID != p.req.UserID || provider.Driver != harness.DriverClaude {
		return ""
	}
	if c.Kind == harness.KindT3Code {
		return " has a T3 Code too old to give a run a token of its own; update T3 Code there"
	}
	if s.tokenKeeper != nil && c.Facts != nil && c.Facts.RunnerVersion != "" && !s.tokenKeeper.KeepsRunTokens(c.Facts.RunnerVersion) {
		return " has a Nexul app too old to give a run a token of its own; it updates itself"
	}
	return ""
}

// noTokenThere refuses a confirmed target whose run needs a token its computer can't give yet, as placing a new run does.
func (s *Service) noTokenThere(userID string, t *ResolvedTarget) error {
	if !t.OwnToken || t.Computer.Facts == nil {
		return nil
	}
	i := slices.IndexFunc(t.Computer.Facts.Providers, func(f ProviderFacts) bool { return f.ID == t.Provider })
	if i < 0 {
		return nil
	}
	c := t.Computer
	text := s.noRunToken(&plan{req: RunRequest{UserID: userID, OwnToken: true}}, c, t.Computer.Facts.Providers[i])
	if text == "" {
		return nil
	}
	return &NotConfiguredError{Reason: ReasonNoComputerReady, Computer: c.Name, ComputerID: c.ID,
		PassedOver: []PassOver{{ComputerID: c.ID, Name: c.Name, Why: PassOverNoRunToken, Text: c.Name + text}}}
}

// reachable is whether c is paired, its session current, and its runner and T3 Code answering, as last heard.
func (s *Service) reachable(ctx context.Context, c Computer) *miss {
	if !c.Paired() {
		nc := &NotConfiguredError{Reason: ReasonUnpaired, Computer: c.Name, ComputerID: c.ID}
		return &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverOffline, Text: c.Name + " isn't paired yet"}, nc: nc}
	}
	if s.expired(c) {
		nc := &NotConfiguredError{Reason: ReasonExpiredToken, Computer: c.Name, ComputerID: c.ID}
		return &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverExpiredToken, Text: c.Name + " needs pairing again"}, nc: nc}
	}
	offline := func(why string) *miss {
		nc := &NotConfiguredError{Reason: ReasonOffline, Computer: c.Name, ComputerID: c.ID, Why: why}
		return &miss{pass: passOf(c, nc), nc: nc}
	}
	if onRunner(c) && s.runners != nil {
		r, err := s.runners.ComputerRunner(ctx, c.ID)
		if err != nil || !r.Connected {
			return offline(notConnected)
		}
	}
	if c.Facts != nil && c.Facts.T3.State != "" && c.Facts.T3.State != t3Answering {
		return offline("T3 Code isn't answering there")
	}
	return nil
}

// providerReady checks the run's provider and model against c's facts, and returns that provider; a computer that never
// reported is left to the live gate.
func (s *Service) providerReady(ctx context.Context, p *plan, c Computer) (ProviderFacts, *miss, error) {
	setupMiss := func(name, id, why string) *miss {
		nc := &NotConfiguredError{Reason: ReasonSetupRequired, Computer: c.Name, ComputerID: c.ID, Provider: name, ProviderID: id, Why: why}
		return &miss{pass: passOf(c, nc), nc: nc}
	}
	if c.Facts == nil || len(c.Facts.Providers) == 0 {
		return ProviderFacts{}, nil, nil
	}
	setups, err := s.repo.ListProviderSetups(ctx, c.ID)
	if err != nil {
		return ProviderFacts{}, nil, fmt.Errorf("list provider setups for %s: %w", c.ID, err)
	}
	usable := func(f ProviderFacts) bool { return setupConfirmed(c, setups, f.Driver) }
	i := max(slices.IndexFunc(c.Facts.Providers, usable), 0)
	if p.pick.provider != "" {
		i = slices.IndexFunc(c.Facts.Providers, func(f ProviderFacts) bool { return f.ID == p.pick.provider })
	}
	// T3 Code lists a provider it has not checked yet as not installed, so facts read as it starts can lack a set-up one.
	if i < 0 && setupConfirmed(c, setups, p.pick.provider) {
		return ProviderFacts{}, nil, nil
	}
	noModel := &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: PassOverNoModel, Text: fmt.Sprintf("%s doesn't offer %s", c.Name, p.pick.model)}}
	if i < 0 && p.pick.model != "" {
		return ProviderFacts{}, noModel, nil
	}
	if i < 0 {
		return ProviderFacts{}, setupMiss(p.pick.provider, p.pick.provider, ""), nil
	}
	f := c.Facts.Providers[i]
	if !usable(f) {
		why := ""
		if switchedOff(c, f.Driver) {
			why = "it's switched off"
		}
		return f, setupMiss(f.Name, f.ID, why), nil
	}
	if p.pick.model == "" || len(f.Models) == 0 || slices.ContainsFunc(f.Models, func(m ModelFacts) bool { return m.Slug == p.pick.model }) {
		return f, nil, nil
	}
	return f, noModel, nil
}

// checkout is the T3 project the run uses on c: the one picked for the run, the chat folder outside a project, else
// the one picked there for the repository the run works on, else the one checkout whose remote is that repository.
func (s *Service) checkout(ctx context.Context, p *plan, c Computer) (string, *miss, error) {
	if p.req.HarnessProjectID != "" {
		return p.req.HarnessProjectID, nil, nil
	}
	if p.req.ProjectID == "" {
		folder, why := chatFolder(c, func(id string) bool { return listedOn(c, id) })
		if folder == "" {
			return "", missing(c, PassOverNoChatFolder, why), nil
		}
		return folder, nil, nil
	}
	remotes, err := s.remotes(ctx, p)
	if err != nil {
		return "", nil, err
	}
	repo := p.req.repository(remotes)
	if picked := p.link.checkoutOn(c, repo, remotes); picked != "" {
		return picked, nil, nil
	}
	var projects []harness.Project
	if c.Facts != nil {
		projects = c.Facts.Projects
	}
	matched, several := matchCheckout(projects, repo)
	if matched != "" {
		return matched, nil, nil
	}
	what := "this project"
	if len(remotes) > 1 {
		what = repo.Repository
	}
	if several {
		return "", missing(c, PassOverAmbiguousCheckout, c.Name+" has several checkouts of "+what+"; pick one"), nil
	}
	return "", missing(c, PassOverNoCheckout, c.Name+" doesn't have "+what), nil
}

// listedIn is whether T3 Code lists id among projects, which leave out a deleted folder: a stored T3 project (a chat
// folder, a picked checkout, a recorded run's) is used only while it is; TestStoredT3Projects_AreReadOnlyWhereChecked guards it.
func listedIn(projects []harness.Project, id string) bool {
	return slices.ContainsFunc(projects, func(p harness.Project) bool { return p.ID == id })
}

// chatFolder is c's chat folder while listed says T3 Code lists it, else "" and why: the one read placement makes of it.
func chatFolder(c Computer, listed func(id string) bool) (string, string) {
	if c.ChatProjectID == "" {
		return "", c.Name + " has no chat folder"
	}
	if !listed(c.ChatProjectID) {
		return "", c.Name + "'s chat folder is gone"
	}
	return c.ChatProjectID, ""
}

// listedOn is listedIn on what c last reported; a computer that never reported is left to the live gate.
func listedOn(c Computer, id string) bool {
	return c.Facts == nil || listedIn(c.Facts.Projects, id)
}

// repository is the project repository the run works on: the one it names, else the tests repository for a tests
// run, else the app's, else the first; nil when the project has none.
func (r RunRequest) repository(remotes []ProjectRemote) *ProjectRemote {
	named := strings.ToLower(strings.TrimSpace(r.Repository))
	for _, want := range []func(ProjectRemote) bool{
		func(pr ProjectRemote) bool { return named != "" && pr.Repository == named },
		func(pr ProjectRemote) bool { return r.Tests && !pr.App },
		func(pr ProjectRemote) bool { return pr.App },
	} {
		if i := slices.IndexFunc(remotes, want); i >= 0 {
			return &remotes[i]
		}
	}
	if len(remotes) == 0 {
		return nil
	}
	return &remotes[0]
}

// repositoryOf is the key a checkout of repo is kept under; a project with no repository keeps its one under "".
func repositoryOf(repo *ProjectRemote) string {
	if repo == nil {
		return ""
	}
	return repo.Repository
}

// matchCheckout is the one T3 project whose remote is repo; with several it is "" and several.
func matchCheckout(projects []harness.Project, repo *ProjectRemote) (string, bool) {
	if repo == nil {
		return "", false
	}
	var matches []string
	for _, hp := range projects {
		if hp.Repository != "" && strings.ToLower(hp.Repository) == repo.Remote {
			matches = append(matches, hp.ID)
		}
	}
	if len(matches) == 1 {
		return matches[0], false
	}
	return "", len(matches) > 1
}

func missing(c Computer, why PassOverReason, text string) *miss {
	return &miss{pass: PassOver{ComputerID: c.ID, Name: c.Name, Why: why, Text: text}}
}

// remotes reads the project's repositories once per run, on the first computer that needs them.
func (s *Service) remotes(ctx context.Context, p *plan) ([]ProjectRemote, error) {
	if p.readRepos || s.repositories == nil {
		return p.remotes, nil
	}
	remotes, err := s.repositories.ProjectRemotes(ctx, p.req.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("read the repositories of project %s: %w", p.req.ProjectID, err)
	}
	p.remotes, p.readRepos = remotes, true
	return remotes, nil
}

// CheckoutOn is the checkout of projectID that userID's runs use on computerID, "" when it has none; it asks no computer.
func (s *Service) CheckoutOn(ctx context.Context, userID, projectID, computerID string) (string, error) {
	c, err := s.repo.GetComputer(ctx, userID, computerID)
	if err != nil {
		return "", err
	}
	link, err := s.repo.GetProjectLink(ctx, userID, projectID)
	if err != nil {
		return "", fmt.Errorf("get project link %s: %w", projectID, err)
	}
	checkout, _, err := s.checkout(ctx, &plan{req: RunRequest{UserID: userID, ProjectID: projectID}, link: link}, *c)
	return checkout, err
}

// passOf turns a refusal for one computer into its line.
func passOf(c Computer, nc *NotConfiguredError) PassOver {
	pass := PassOver{ComputerID: c.ID, Name: c.Name}
	if nc.Reason == ReasonSetupRequired {
		pass.Why, pass.Text = PassOverSetupRequired, fmt.Sprintf("%s isn't set up for %s", c.Name, nc.Provider)
		if nc.Why != "" {
			pass.Text = fmt.Sprintf("%s can't use %s: %s", c.Name, nc.Provider, nc.Why)
		}
		return pass
	}
	pass.Why, pass.Text = PassOverOffline, c.Name+" is offline"
	if nc.Why != notConnected {
		pass.Text = "T3 Code isn't answering on " + c.Name
	}
	return pass
}

func passesBut(misses []miss, computerID string) []PassOver {
	out := make([]PassOver, 0, len(misses))
	for _, m := range misses {
		if m.pass.ComputerID != computerID {
			out = append(out, m.pass)
		}
	}
	return out
}

func allMissingProject(misses []miss) bool {
	return len(misses) > 0 && !slices.ContainsFunc(misses, func(m miss) bool { return !m.pass.missingProject() })
}

// refusal is why no computer took the run: the question on a pressed run no computer has the project for, the one
// computer's own refusal when there is one, else every computer's line.
func refusal(req RunRequest, computers []Computer, misses []miss) error {
	if len(computers) == 0 {
		return &NotConfiguredError{Reason: ReasonUnpaired}
	}
	passes := passesBut(misses, "")
	shared := slices.ContainsFunc(computers, func(c Computer) bool { return c.UserID != req.UserID })
	if req.Person && allMissingProject(misses) {
		return &NotConfiguredError{Reason: ReasonNeedsLocation, PassedOver: passes, Shared: shared}
	}
	if len(misses) == 1 && misses[0].nc != nil {
		nc := *misses[0].nc
		nc.PassedOver, nc.Shared = passes, shared
		return &nc
	}
	return &NotConfiguredError{Reason: ReasonNoComputerReady, PassedOver: passes, Shared: shared}
}

// ReorderComputers puts the caller's own computers in ids' order, which must name each of them once.
func (s *Service) ReorderComputers(ctx context.Context, userID string, ids []string) error {
	if strings.TrimSpace(userID) == "" {
		return fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	slots, err := s.order(ctx, userID)
	if err != nil {
		return err
	}
	trimmed := make([]string, 0, len(ids))
	for _, id := range ids {
		trimmed = append(trimmed, strings.TrimSpace(id))
	}
	sorted := slices.Sorted(slices.Values(trimmed))
	mine := make([]string, 0, len(slots))
	for _, slot := range slots {
		mine = append(mine, slot.id)
	}
	slices.Sort(mine)
	if !slices.Equal(sorted, mine) {
		return fmt.Errorf("%w: the order must name each computer in it once", apperrs.ErrInvalid)
	}
	if err := s.repo.ReorderComputers(ctx, userID, trimmed, s.now().UTC()); err != nil {
		return err
	}
	s.placementChanged(ctx, userID)
	return nil
}

// SetComputerPlacement sets one of the caller's own computers' runs at once (1 to 5) and chat folder, which must be
// one of the T3 projects it lists now; an unchanged one is kept as is, so a gone folder never blocks the runs at once.
func (s *Service) SetComputerPlacement(ctx context.Context, userID, computerID string, runsAtOnce int, chatProjectID string) (*Computer, error) {
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if runsAtOnce < MinRunsAtOnce || runsAtOnce > MaxRunsAtOnce {
		return nil, fmt.Errorf("%w: runs at once must be %d to %d", apperrs.ErrInvalid, MinRunsAtOnce, MaxRunsAtOnce)
	}
	chatProjectID = strings.TrimSpace(chatProjectID)
	if chatProjectID != "" && chatProjectID != c.ChatProjectID {
		if err := s.requireListedProject(ctx, userID, c.ID, chatProjectID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SetComputerPlacement(ctx, userID, c.ID, runsAtOnce, chatProjectID, s.now().UTC()); err != nil {
		return nil, err
	}
	s.sharedPlacementChanged(ctx, userID, c.ID)
	c.RunsAtOnce, c.ChatProjectID = runsAtOnce, chatProjectID
	c.BearerToken = ""
	return c, nil
}

// SetPlaysOff switches one of the caller's own computers off or back on for runs; either way its waiting runs look again.
func (s *Service) SetPlaysOff(ctx context.Context, userID, computerID string, off bool) (*Computer, error) {
	return s.setSwitch(ctx, userID, computerID, s.repo.SetComputerPlaysOff, off, func(c *Computer) { c.PlaysOff = off })
}

// SetAutoPlaysOff switches one of the caller's own computers off or back on for the runs auto plays start; its waiting runs look again.
func (s *Service) SetAutoPlaysOff(ctx context.Context, userID, computerID string, off bool) (*Computer, error) {
	return s.setSwitch(ctx, userID, computerID, s.repo.SetComputerAutoPlaysOff, off, func(c *Computer) { c.AutoPlaysOff = off })
}

// SetSkipWhenSpent has runs pass one of the caller's own computers over while its provider has no usage left, or not; its
// waiting runs look again.
func (s *Service) SetSkipWhenSpent(ctx context.Context, userID, computerID string, on bool) (*Computer, error) {
	return s.setSwitch(ctx, userID, computerID, s.repo.SetComputerSkipWhenSpent, on, func(c *Computer) { c.SkipWhenSpent = on })
}

func (s *Service) setSwitch(
	ctx context.Context, userID, computerID string, save func(context.Context, string, string, bool, time.Time) error, off bool, apply func(*Computer),
) (*Computer, error) {
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if err := save(ctx, userID, c.ID, off, s.now().UTC()); err != nil {
		return nil, err
	}
	s.placementChanged(ctx, userID)
	apply(c)
	c.BearerToken = ""
	return c, nil
}

// sharedPlacementChanged is placementChanged for a change to what those a computer is shared with read of it too (sharedView).
func (s *Service) sharedPlacementChanged(ctx context.Context, ownerID, computerID string) {
	s.placementChanged(ctx, ownerID)
	s.tellSharedWith(ctx, computerID)
}

// tellSharedWith is placementChanged for the people a computer is shared with, who never hear its own frames.
func (s *Service) tellSharedWith(ctx context.Context, computerID string) {
	people, err := s.repo.SharedWith(ctx, computerID)
	if err != nil {
		logging.FromCtx(ctx).Warn("tell the people a computer is shared with", "computer_id", computerID, "error", err)
	}
	for _, userID := range people {
		s.placementChanged(ctx, userID)
	}
}

// placementChanged tells a person's other tabs, and the queue that their runs may land somewhere new; a failed publish waits out
// the queue's retry.
func (s *Service) placementChanged(ctx context.Context, userID string) {
	if s.bus == nil {
		return
	}
	if err := s.bus.Publish(ctx, TopicPlacementChanged, PlacementChangedEvent{UserID: userID, MembersOnly: true}); err != nil {
		logging.FromCtx(ctx).Warn("publish computer placement change", "user_id", userID, "error", err)
	}
}

// withRunning sets how many play runs are going on each of the caller's own computers.
func (s *Service) withRunning(ctx context.Context, cs []Computer) ([]Computer, error) {
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Shared == nil {
			ids = append(ids, c.ID)
		}
	}
	running, err := s.repo.CountRunning(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range cs {
		cs[i].Running = running[cs[i].ID]
	}
	return cs, nil
}

// ComputerPatch is a change to one of the caller's own computers; a nil field keeps its value.
type ComputerPatch struct {
	Name          *string
	RunsAtOnce    *int
	ChatProjectID *string
	ShellEnabled  *bool
	PlaysOff      *bool
	AutoPlaysOff  *bool
	SkipWhenSpent *bool
	Labels        *[]string
}

// UpdateComputer renames the caller's own computer and sets its runs at once and chat folder, each only when given.
func (s *Service) UpdateComputer(ctx context.Context, userID, computerID string, patch ComputerPatch) (*Computer, error) {
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if patch.Name != nil {
		if c, err = s.RenameComputer(ctx, userID, computerID, *patch.Name); err != nil {
			return nil, err
		}
	}
	for _, sw := range []struct {
		on  *bool
		set func(ctx context.Context, userID, computerID string, on bool) (*Computer, error)
	}{{patch.ShellEnabled, s.SetShellEnabled}, {patch.PlaysOff, s.SetPlaysOff}, {patch.AutoPlaysOff, s.SetAutoPlaysOff}, {patch.SkipWhenSpent, s.SetSkipWhenSpent}} {
		if sw.on == nil {
			continue
		}
		if c, err = sw.set(ctx, userID, computerID, *sw.on); err != nil {
			return nil, err
		}
	}
	if patch.Labels != nil {
		if c, err = s.SetLabels(ctx, userID, computerID, *patch.Labels); err != nil {
			return nil, err
		}
	}
	if patch.RunsAtOnce == nil && patch.ChatProjectID == nil {
		c.BearerToken = ""
		return c, nil
	}
	defer s.changingComputers.Take(c.ID)()
	if c, err = s.ownComputer(ctx, userID, computerID); err != nil {
		return nil, err
	}
	return s.SetComputerPlacement(ctx, userID, computerID, deref(patch.RunsAtOnce, runsAtOnce(*c)), deref(patch.ChatProjectID, c.ChatProjectID))
}

func deref[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// MoveComputer puts a computer in the caller's order at position, 0 first, clamped to the order's ends.
func (s *Service) MoveComputer(ctx context.Context, userID, computerID string, position int) error {
	slots, err := s.order(ctx, userID)
	if err != nil {
		return err
	}
	computerID = strings.TrimSpace(computerID)
	if !slices.ContainsFunc(slots, func(slot orderSlot) bool { return slot.id == computerID }) {
		return fmt.Errorf("%w: computer %s is not in your order", apperrs.ErrNotFound, computerID)
	}
	ids := make([]string, 0, len(slots))
	for _, slot := range slots {
		if slot.id != computerID {
			ids = append(ids, slot.id)
		}
	}
	at := min(max(position, 0), len(ids))
	return s.ReorderComputers(ctx, userID, slices.Insert(ids, at, computerID))
}
