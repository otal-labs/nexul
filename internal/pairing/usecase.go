package pairing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/auditnote"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	shipped "github.com/otal-labs/nexul/internal/platform/skills"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// ProjectGate answers whether the caller may open a project; an unknown or hidden one is ErrNotFound (ADR 0097).
type ProjectGate interface {
	RequireProject(ctx context.Context, projectID string, action permissions.Action) error
}

// ComputerGate reads what a person holds on a computer through its owner's rules (ADR 0148).
type ComputerGate interface {
	ComputerPermissions(ctx context.Context, userID, computerID string) (ownerID string, held permissions.Set, err error)
}

// Config wires the pairing use-cases.
type Config struct {
	// Repo persists computers and defaults.
	Repo Repo
	// Harnesses holds one client per supported harness kind; pairing, listing and presence all route through it.
	Harnesses harness.Registry
	// EncryptionKey seals stored bearer tokens at rest.
	EncryptionKey []byte
	// Now is overridable for tests.
	Now func() time.Time
	// OnComputersChanged lets the presence keeper reconcile without waiting for a browser reconnect. Optional.
	OnComputersChanged func(userID string)
	// Tunnels tears down what pairing through a tunnel left at Cloudflare.
	Tunnels Tunnels
	// Bus carries ephemeral pairing events; nil keeps them silent.
	Bus Publisher
	// Tokens mints and revokes each computer's MCP token.
	Tokens MCPTokens
	// Instance reads the instance URL the setup turns point each provider's MCP entry at.
	Instance InstanceSettings
	// Projects keeps a person's project links to the projects they can open.
	Projects ProjectGate
	// Runners mints a computer's personal runner code and reads its runner; nil pairs nothing.
	Runners Runners
	// Containers reads a computer's Docker containers and their logs through its runner; nil serves none.
	Containers Containers
	// ComputerAccess lets a person a computer is shared with read its logs; nil leaves them to the owner.
	ComputerAccess ComputerGate
	// Repositories finds a project's checkout on a computer by its git remote; nil finds only picked ones.
	Repositories ProjectRemotes
	// Cloner clones through a computer's runner with a token for the repository; nil leaves every clone to T3 Code.
	Cloner RepositoryCloner
	// Restarter restarts the Nexul app on a computer through its runner; nil restarts none.
	Restarter AppRestarter
	// Tools installs a tool on a computer and sets its git identity through its runner; nil does neither.
	Tools ComputerTools
	// Identities reads the git identity a person's GitHub sign-in gives them; nil offers none.
	Identities GitIdentities
	// Shells runs commands on a computer through its runner; nil runs none.
	Shells Shells
	// RunTokens mints the token a run on someone else's computer reaches Nexul with; nil runs none there.
	RunTokens RunTokens
	// Rules reads the rules a run is held to and RuleKeeper puts them on its computer; nil holds no run to any.
	Rules      RuleReader
	RuleKeeper RuleKeeper
	// TokenKeeper puts a run's own token on its computer; nil runs no play with every tool there (ADR 0606).
	TokenKeeper RunTokenKeeper
	// Active says whether a person's account may still act; nil takes every account as active.
	Active func(ctx context.Context, userID string) (bool, error)
}

// Service is the pairing use-case layer (ADR 0019); bearer tokens never leave it except encrypted at rest.
type Service struct {
	repo           Repo
	harnesses      harness.Registry
	key            []byte
	now            func() time.Time
	changed        func(userID string)
	tunnels        Tunnels
	bus            Publisher
	tokens         MCPTokens
	instance       InstanceSettings
	projects       ProjectGate
	runners        Runners
	containers     Containers
	computerAccess ComputerGate
	repositories   ProjectRemotes
	cloner         RepositoryCloner
	restarter      AppRestarter
	tools          ComputerTools
	identities     GitIdentities
	shells         Shells
	runTokens      RunTokens
	rules          RuleReader
	ruleKeeper     RuleKeeper
	tokenKeeper    RunTokenKeeper
	holds          runHolds
	active         func(ctx context.Context, userID string) (bool, error)
	shellQueue     *shelljob.Queue
	terminals      *shelljob.Terminals
	setupMu        sync.Mutex
	// changingComputers has a computer's placement, and its providers' setups, changed one after the other.
	changingComputers turns.Turns
	// settingUp holds a computer's drivers with a setup turn claimed, keyed by setupKey, each with the stop for its running
	// turn, nil until that turn starts.
	settingUp map[string]context.CancelCauseFunc
	setupRuns sync.WaitGroup
	// tokenMu keeps two setup runs starting at once from each minting the computer's token, which would revoke the other's.
	tokenMu sync.Mutex
	// setupFolderMu keeps two providers' setup turns on a computer with no T3 project from each making its setup folder.
	setupFolderMu sync.Mutex
	// pairMu guards pairFailures: why each computer's last pairing through its runner failed, and folderScope.
	pairMu       sync.Mutex
	pairFailures map[string]string
	// shutdown closes as the server begins to stop; nil never does.
	shutdown <-chan struct{}
	// usageAsked is when each computer last said what its accounts have used, guarded by pairMu.
	usageAsked map[string]time.Time
	// folderScope is each computer's session end known to hold filesystem:read or all its T3 grants; ponytail: in memory, so a T3 too old for it re-pairs once per start.
	folderScope map[string]time.Time
	// liveMu guards live: the sessions going on now on each computer Nexul holds a connection to.
	liveMu sync.Mutex
	live   map[string]*heldSessions
	// shownMu guards shown: the sessions last announced to teammates on each computer whose owner shows them (ADR 0485).
	shownMu sync.Mutex
	shown   map[string][]shownSession
}

// NewService wires the pairing use-cases.
func NewService(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Service{
		repo: cfg.Repo, harnesses: cfg.Harnesses, key: cfg.EncryptionKey, now: cfg.Now, changed: cfg.OnComputersChanged,
		tunnels: cfg.Tunnels, bus: cfg.Bus, tokens: cfg.Tokens, instance: cfg.Instance, projects: cfg.Projects, runners: cfg.Runners, containers: cfg.Containers, computerAccess: cfg.ComputerAccess, repositories: cfg.Repositories, cloner: cfg.Cloner, restarter: cfg.Restarter, tools: cfg.Tools, identities: cfg.Identities, shells: cfg.Shells, runTokens: cfg.RunTokens, rules: cfg.Rules, ruleKeeper: cfg.RuleKeeper, tokenKeeper: cfg.TokenKeeper, active: cfg.Active, settingUp: map[string]context.CancelCauseFunc{},
		pairFailures: map[string]string{}, folderScope: map[string]time.Time{}, usageAsked: map[string]time.Time{}, live: map[string]*heldSessions{}, shown: map[string][]shownSession{},
	}
	s.shellQueue = newShellQueue(s)
	s.terminals = shelljob.NewTerminals(shelljob.Config{Store: s.repo, Event: shellJobEvent, Now: s.now, StartError: shellStartError})
	return s
}

// client returns the registered client for kind; an unregistered kind on a stored computer is a wiring bug.
func (s *Service) client(kind harness.Kind) (harness.Client, error) {
	c, ok := s.harnesses[kind]
	if !ok {
		return nil, apperrs.Fatal(fmt.Errorf("%w: no harness client registered for kind %q", apperrs.ErrFatal, kind))
	}
	return c, nil
}

func (s *Service) notifyComputersChanged(userID string) {
	if s.changed != nil {
		s.changed(userID)
	}
}

// ListComputers returns the caller's computers, then those shared with them by name, by name and runner connection only.
func (s *Service) ListComputers(ctx context.Context, userID string) ([]Computer, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	cs, err := s.repo.ListComputersFor(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	for i := range cs {
		cs[i].BearerToken = ""
	}
	cs, err = s.withRunners(ctx, cs)
	if err != nil {
		return nil, err
	}
	if cs, err = s.withRunning(ctx, cs); err != nil {
		return nil, err
	}
	outdated, err := s.repo.ListOutdatedSkillsComputers(ctx, userID, shipped.SetVersion)
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	for i := range cs {
		cs[i].SkillsOutdated = slices.Contains(outdated, cs[i].ID)
		if cs[i].Shared != nil {
			cs[i] = sharedView(cs[i])
		}
	}
	return cs, nil
}

// sessionComputer decrypts a bearer token for a listing call only; it must never reach a response.
func (s *Service) sessionComputer(ctx context.Context, userID, computerID string) (Computer, error) {
	if strings.TrimSpace(userID) == "" {
		return Computer{}, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	if strings.TrimSpace(computerID) == "" {
		return Computer{}, fmt.Errorf("%w: computer id is required", apperrs.ErrInvalid)
	}
	computer, err := s.repo.GetComputer(ctx, userID, computerID)
	if err != nil {
		return Computer{}, fmt.Errorf("get computer %s: %w", computerID, err)
	}
	if !computer.Paired() {
		return Computer{}, fmt.Errorf("%w: this computer is still pairing — pair T3 Code on it first", apperrs.ErrInvalid)
	}
	if s.expired(*computer) {
		return Computer{}, fmt.Errorf("%w: this computer's session has expired — re-pair it first", apperrs.ErrInvalid)
	}
	decrypted, err := crypto.Decrypt(s.key, computer.BearerToken)
	if err != nil {
		return Computer{}, fmt.Errorf("decrypt bearer token for computer %s: %w", computer.ID, err)
	}
	session := *computer
	session.BearerToken = string(decrypted)
	return session, nil
}

// ListProjects fetches a paired computer's project registry for the settings UI's picker.
func (s *Service) ListProjects(ctx context.Context, userID, computerID string) ([]harness.Project, error) {
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	client, err := s.client(session.Kind)
	if err != nil {
		return nil, err
	}
	projects, err := client.ListProjects(ctx, session.Session())
	if err != nil {
		return nil, fmt.Errorf("list projects on %s: %w", session.Name, err)
	}
	return projects, nil
}

// ListProviders fetches a paired computer's usable provider instances and models, each tagged with whether it needs setup.
func (s *Service) ListProviders(ctx context.Context, userID, computerID string) ([]ProviderOption, error) {
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	providers, err := s.harnessProviders(ctx, session)
	if err != nil {
		return nil, err
	}
	s.noteUsage(ctx, session, providers)
	setups, err := s.repo.ListProviderSetups(ctx, session.ID)
	if err != nil {
		return nil, fmt.Errorf("list provider setups for %s: %w", session.ID, err)
	}
	out := make([]ProviderOption, 0, len(providers))
	for _, p := range providers {
		out = append(out, ProviderOption{Provider: p, NeedsSetup: !setupConfirmed(session, setups, p.Driver), Skipped: switchedOff(session, p.Driver)})
	}
	return out, nil
}

// harnessProviders asks a decrypted computer's harness for its provider instances.
func (s *Service) harnessProviders(ctx context.Context, session Computer) ([]harness.Provider, error) {
	client, err := s.client(session.Kind)
	if err != nil {
		return nil, err
	}
	providers, err := client.ListProviders(ctx, session.Session())
	if err != nil {
		return nil, fmt.Errorf("list providers on %s: %w", session.Name, err)
	}
	return providers, nil
}

// PairComputer pairs one of the caller's computers now, through its runner (ADR 0146).
func (s *Service) PairComputer(ctx context.Context, userID, computerID string) (*Computer, error) {
	existing, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	paired, err := s.pairThroughRunner(ctx, *existing)
	if err != nil {
		return nil, err
	}
	if err := s.recordFacts(ctx, userID, paired.ID, nil); err != nil {
		logging.FromCtx(ctx).Warn("computer facts not read after pairing", "computer_id", paired.ID, "error", err)
	}
	return paired, nil
}

// pair exchanges the secret at serverURL and saves the new session on base's row, which may be renamed or removed meanwhile.
func (s *Service) pair(ctx context.Context, base Computer, serverURL, secret string) (*Computer, error) {
	client, ok := s.harnesses[base.Kind]
	if !ok {
		return nil, fmt.Errorf("%w: unsupported harness kind %q", apperrs.ErrInvalid, base.Kind)
	}
	name, err := validateName(base.Name, base.Name)
	if err != nil {
		return nil, &FieldError{Field: "name", Err: err}
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, fmt.Errorf("%w: pairing token is required", apperrs.ErrInvalid)
	}
	if len(s.key) == 0 {
		return nil, apperrs.Fatal(fmt.Errorf("%w: pairing encryption key is not configured", apperrs.ErrFatal))
	}
	result, err := client.Pair(ctx, serverURL, secret)
	if err != nil {
		return nil, pairFailure(err)
	}
	kind := base.Kind
	if result.Kind != "" {
		kind = result.Kind
	}
	if kindStep(kind) < kindStep(base.Kind) {
		return nil, fmt.Errorf("%w: %s already moved forward to a newer harness protocol, and Nexul never moves a computer back", apperrs.ErrConflict, name)
	}
	encrypted, err := crypto.Encrypt(s.key, []byte(result.BearerToken))
	if err != nil {
		return nil, fmt.Errorf("encrypt bearer token: %w", err)
	}
	now := s.now().UTC()
	computer := base
	computer.Kind = kind
	computer.ServerURL = serverURL
	computer.BearerToken = encrypted
	computer.TokenExpiresAt = now.Add(result.ExpiresIn)
	computer.HarnessVersion = result.Version
	computer.UpdatedAt = now
	evts := []eventbus.OutboxEvent{{ID: ids.New(), Topic: TopicComputerPaired, Payload: ComputerPairedEvent{
		ComputerID: computer.ID, UserID: computer.UserID, ServerURL: serverURL, HarnessVersion: result.Version, TokenExpiresAt: computer.TokenExpiresAt, MembersOnly: true,
	}}}
	// A computer's first pairing lands on whatever kind answers; only a paired one switches.
	if base.Paired() && kindStep(kind) > kindStep(base.Kind) {
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicHarnessSwitched, Payload: HarnessSwitchedEvent{
			ComputerID: computer.ID, UserID: computer.UserID, FromKind: base.Kind, ToKind: kind, HarnessVersion: result.Version, MembersOnly: true,
		}})
	}
	if err := s.repo.SaveSession(ctx, computer, evts...); err != nil {
		return nil, fmt.Errorf("save the session of computer %s: %w", computer.ID, err)
	}
	s.notifyComputersChanged(computer.UserID)
	paired, err := s.ownComputer(ctx, computer.UserID, computer.ID)
	if err != nil {
		return nil, err
	}
	paired.BearerToken = ""
	return paired, nil
}

// pairFailure keeps a harness's own protocol message, else says whether T3 Code was unreachable or refused the token.
func pairFailure(err error) error {
	if errors.Is(err, harness.ErrProtocol) {
		return err
	}
	if errors.Is(err, apperrs.ErrRetryable) {
		return fmt.Errorf("couldn't reach T3 Code through the Nexul app: %w", err)
	}
	return fmt.Errorf("T3 Code refused the pairing token the Nexul app made: %w", err)
}

// kindOrder is the order a computer's kind moves in, one step at a time and never back (ADR 0113).
var kindOrder = []harness.Kind{harness.KindT3Code, harness.KindT3CodeV2}

func kindStep(kind harness.Kind) int {
	return slices.Index(kindOrder, kind)
}

// SwitchHarness is harness.Forward's moved callback: sess's computer moves up to kind to, once (ADR 0113).
func (s *Service) SwitchHarness(ctx context.Context, sess harness.Session, to harness.Kind) error {
	step := kindStep(to)
	if step < 1 {
		return fmt.Errorf("%w: no computer moves forward to harness kind %q", apperrs.ErrInvalid, to)
	}
	client, err := s.client(to)
	if err != nil {
		return err
	}
	version, err := client.Version(ctx, sess.ServerURL)
	if err != nil {
		return err
	}
	from := kindOrder[step-1]
	// The repo asks for the event only when the row changed, so a computer already moved notifies nobody.
	owner := ""
	evt := func(userID string) eventbus.OutboxEvent {
		owner = userID
		return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicHarnessSwitched, Payload: HarnessSwitchedEvent{
			ComputerID: sess.ComputerID, UserID: userID, FromKind: from, ToKind: to, HarnessVersion: version, MembersOnly: true,
		}}
	}
	if err := s.repo.SwitchComputerKind(ctx, sess.ComputerID, from, to, version, s.now().UTC(), evt); err != nil {
		return fmt.Errorf("switch computer %s to %s: %w", sess.ComputerID, to, err)
	}
	if owner != "" {
		s.notifyComputersChanged(owner)
	}
	return nil
}

// ActiveSessions hands out plaintext bearer tokens for the presence keeper; never expose on a response.
func (s *Service) ActiveSessions(ctx context.Context, userID string) ([]Computer, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	if len(s.key) == 0 {
		return nil, apperrs.Fatal(fmt.Errorf("%w: pairing encryption key is not configured", apperrs.ErrFatal))
	}
	cs, err := s.repo.ListComputers(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list computers: %w", err)
	}
	out := make([]Computer, 0, len(cs))
	for _, c := range cs {
		// A computer paired the old way is reached only once it moves to its runner, so nothing holds it open.
		if s.expired(c) || !onRunner(c) {
			continue
		}
		decrypted, err := crypto.Decrypt(s.key, c.BearerToken)
		if err != nil {
			return nil, fmt.Errorf("decrypt bearer token for computer %s: %w", c.ID, err)
		}
		c.BearerToken = string(decrypted)
		out = append(out, c)
	}
	return out, nil
}

// GetDefaults returns the caller's pairing defaults, zero-valued when unset.
func (s *Service) GetDefaults(ctx context.Context, userID string) (Defaults, error) {
	if strings.TrimSpace(userID) == "" {
		return Defaults{}, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	d, err := s.repo.GetDefaults(ctx, userID)
	if err != nil {
		return Defaults{}, fmt.Errorf("get defaults: %w", err)
	}
	d.UserID = userID
	d.Placement = cmp.Or(d.Placement, PlacementInOrder)
	return d, nil
}

// SetDefaults stores the caller's pairing defaults and wakes their waiting runs, which may now land somewhere.
func (s *Service) SetDefaults(ctx context.Context, userID string, d Defaults) (Defaults, error) {
	if strings.TrimSpace(userID) == "" {
		return Defaults{}, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	d.UserID = userID
	d.Provider = strings.TrimSpace(d.Provider)
	d.Model = strings.TrimSpace(d.Model)
	options, err := harness.CleanOptions(d.ModelOptions)
	if err != nil {
		return Defaults{}, err
	}
	d.ModelOptions = options
	if d.StartIn, err = validateStartIn(d.StartIn); err != nil {
		return Defaults{}, err
	}
	if d.Placement, err = validatePlacement(d.Placement); err != nil {
		return Defaults{}, err
	}
	d.Placement = cmp.Or(d.Placement, PlacementInOrder)
	if err := s.repo.SaveDefaults(ctx, d); err != nil {
		return Defaults{}, fmt.Errorf("save defaults: %w", err)
	}
	s.placementChanged(ctx, userID)
	return d, nil
}

// GetProjectLink returns the caller's own link for a project they can open, zero-valued when they never set one.
func (s *Service) GetProjectLink(ctx context.Context, userID, projectID string) (ProjectLink, error) {
	projectID, err := s.openProject(ctx, userID, projectID)
	if err != nil {
		return ProjectLink{}, err
	}
	link, err := s.repo.GetProjectLink(ctx, userID, projectID)
	if err != nil {
		return ProjectLink{}, fmt.Errorf("get project link %s: %w", projectID, err)
	}
	link.UserID, link.ProjectID = userID, projectID
	return link, nil
}

// ListProjectLinks returns the caller's own links for every project they can still open.
func (s *Service) ListProjectLinks(ctx context.Context, userID string) ([]ProjectLink, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	links, err := s.repo.ListProjectLinks(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list project links: %w", err)
	}
	out := make([]ProjectLink, 0, len(links))
	for _, link := range links {
		_, err := s.openProject(ctx, userID, link.ProjectID)
		if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, nil
}

// SetProjectLink sets the caller's own link for a project they can open; its computers and checkouts must be theirs.
func (s *Service) SetProjectLink(ctx context.Context, userID, projectID string, link ProjectLink) (ProjectLink, error) {
	projectID, err := s.openProject(ctx, userID, projectID)
	if err != nil {
		return ProjectLink{}, err
	}
	link.UserID, link.ProjectID = userID, projectID
	if link.Checkouts, err = s.currentPicks(ctx, projectID, link.Checkouts); err != nil {
		return ProjectLink{}, err
	}
	if link.Computers, link.Checkouts, err = s.ownLinkComputers(ctx, userID, projectID, link.Computers, link.Checkouts); err != nil {
		return ProjectLink{}, err
	}
	link.Provider = strings.TrimSpace(link.Provider)
	link.Model = strings.TrimSpace(link.Model)
	if link.ModelOptions, err = harness.CleanOptions(link.ModelOptions); err != nil {
		return ProjectLink{}, err
	}
	if link.StartIn, err = validateStartIn(link.StartIn); err != nil {
		return ProjectLink{}, err
	}
	if link.Placement, err = validatePlacement(link.Placement); err != nil {
		return ProjectLink{}, err
	}
	link.UpdatedAt = s.now().UTC()
	if err := s.repo.SaveProjectLink(ctx, link); err != nil {
		return ProjectLink{}, fmt.Errorf("save project link %s: %w", projectID, err)
	}
	s.placementChanged(ctx, userID)
	s.announceShownBy(ctx, userID)
	return link, nil
}

// ownLinkComputers trims a link's computers and checkouts, refusing a computer that is not the caller's or named twice.
func (s *Service) ownLinkComputers(ctx context.Context, userID, projectID string, ids []string, checkouts []Checkout) ([]string, []Checkout, error) {
	own := func(id string) error {
		_, err := s.repo.GetComputer(ctx, userID, id)
		if err != nil {
			return fmt.Errorf("link computer %s: %w", id, err)
		}
		return nil
	}
	outIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if slices.Contains(outIDs, id) {
			return nil, nil, fmt.Errorf("%w: computer %s is listed twice", apperrs.ErrInvalid, id)
		}
		if err := own(id); err != nil {
			return nil, nil, err
		}
		outIDs = append(outIDs, id)
	}
	outCheckouts := make([]Checkout, 0, len(checkouts))
	for _, c := range checkouts {
		c.ComputerID = strings.TrimSpace(c.ComputerID)
		harnessProjectID, err := validateHarnessProjectID(c.HarnessProjectID)
		if err != nil {
			return nil, nil, err
		}
		if err := own(c.ComputerID); err != nil {
			return nil, nil, err
		}
		repository, err := s.checkoutRepository(ctx, projectID, c.Repository)
		if err != nil {
			return nil, nil, err
		}
		outCheckouts = append(outCheckouts, Checkout{ComputerID: c.ComputerID, Repository: repository, HarnessProjectID: harnessProjectID})
	}
	return outIDs, outCheckouts, nil
}

// checkoutRepository is repository as a checkout keeps it, lowercase, refusing one that is not a repository of the
// project; empty stays empty, for a pick made before checkouts were per repository.
func (s *Service) checkoutRepository(ctx context.Context, projectID, repository string) (string, error) {
	repository = strings.ToLower(strings.TrimSpace(repository))
	if repository == "" {
		return "", nil
	}
	if !isRepository(repository) {
		return "", fmt.Errorf("%w: a checkout's repository must be an owner/name, such as acme/api", apperrs.ErrInvalid)
	}
	if s.repositories == nil {
		return repository, nil
	}
	remotes, err := s.repositories.ProjectRemotes(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("read the repositories of project %s: %w", projectID, err)
	}
	if !slices.ContainsFunc(remotes, func(r ProjectRemote) bool { return r.Repository == repository }) {
		return "", fmt.Errorf("%w: %s is not a repository of this project; project_get lists them", apperrs.ErrInvalid, repository)
	}
	return repository, nil
}

// currentPicks drops the picks for a repository the project no longer has, which a client sends back as it read them.
func (s *Service) currentPicks(ctx context.Context, projectID string, checkouts []Checkout) ([]Checkout, error) {
	if s.repositories == nil {
		return checkouts, nil
	}
	remotes, err := s.repositories.ProjectRemotes(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("read the repositories of project %s: %w", projectID, err)
	}
	return slices.DeleteFunc(slices.Clone(checkouts), func(c Checkout) bool {
		repository := strings.ToLower(strings.TrimSpace(c.Repository))
		return repository != "" && isRepository(repository) &&
			!slices.ContainsFunc(remotes, func(r ProjectRemote) bool { return r.Repository == repository })
	}), nil
}

// PickCheckout remembers the T3 project the caller's runs in one repository of a project they can open use on one of
// their computers, beside the picks for the project's other repositories.
func (s *Service) PickCheckout(ctx context.Context, userID, projectID string, pick Checkout) error {
	projectID, err := s.openProject(ctx, userID, projectID)
	if err != nil {
		return err
	}
	_, checkouts, err := s.ownLinkComputers(ctx, userID, projectID, nil, []Checkout{pick})
	if err != nil {
		return err
	}
	if err := s.repo.SaveCheckout(ctx, userID, projectID, checkouts[0]); err != nil {
		return fmt.Errorf("save the checkout for project %s: %w", projectID, err)
	}
	s.placementChanged(ctx, userID)
	s.announceShown(ctx, checkouts[0].ComputerID)
	return nil
}

// ClearProjectLink removes the caller's own link and project order; the checkouts they picked stay where the code is.
func (s *Service) ClearProjectLink(ctx context.Context, userID, projectID string) error {
	projectID, err := s.openProject(ctx, userID, projectID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteProjectLink(ctx, userID, projectID); err != nil {
		return fmt.Errorf("clear project link %s: %w", projectID, err)
	}
	s.placementChanged(ctx, userID)
	return nil
}

// openProject checks the caller and that they may open projectID, returning it trimmed.
func (s *Service) openProject(ctx context.Context, userID, projectID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if s.projects == nil {
		return "", apperrs.Fatal(fmt.Errorf("%w: project access is not wired into pairing", apperrs.ErrFatal))
	}
	if err := s.projects.RequireProject(ctx, projectID, permissions.Member); err != nil {
		return "", fmt.Errorf("project %s: %w", projectID, err)
	}
	return projectID, nil
}

// ResolvedTarget is what a chat mention needs to run a turn; BearerToken is plaintext here.
type ResolvedTarget struct {
	Computer         Computer
	HarnessProjectID string
	Provider         string
	Model            string
	ModelOptions     []harness.OptionSetting
	// Worktree starts a new harness thread in a fresh git worktree instead of the T3 project's folder.
	Worktree bool
	// OwnToken, on a target to confirm, is a run that needs a token of its own there (ADR 0606).
	OwnToken bool
	// PassedOver are the computers before this one that could not take the turn, and why.
	PassedOver []PassOver
	// provider is the run's provider as T3 Code just listed it, or as the facts last had it.
	provider ProviderFacts
}

// modelPick keeps a model's options beside it: they only mean something for the model they were picked with.
type modelPick struct {
	provider string
	model    string
	options  []harness.OptionSetting
}

// ResolveTarget lands a chat turn on the caller's first ready computer, behind the setup gate.
func (s *Service) ResolveTarget(ctx context.Context, userID, projectID string) (*ResolvedTarget, error) {
	return s.ResolveRun(ctx, RunRequest{UserID: userID, ProjectID: projectID, Chat: true})
}

// ResolveTargetOverride lands a chat turn on one computer, with a provider, model and options, behind the same gate.
func (s *Service) ResolveTargetOverride(ctx context.Context, userID, projectID, computerID, provider, model string, options []harness.OptionSetting) (*ResolvedTarget, error) {
	req := RunRequest{UserID: userID, ProjectID: projectID, Provider: provider, Model: model, ModelOptions: options, Chat: true}
	if computerID = strings.TrimSpace(computerID); computerID != "" {
		req.ComputerIDs = []string{computerID}
	}
	return s.ResolveRun(ctx, req)
}

// ResolveConfirmedTarget rechecks the same computer and setup without reading mutable location or model settings.
func (s *Service) ResolveConfirmedTarget(ctx context.Context, userID string, target ResolvedTarget) (*ResolvedTarget, error) {
	resolved, err := s.resolveConfirmedTarget(ctx, userID, target)
	if err != nil {
		return nil, err
	}
	if resolved, err = s.requireSetup(ctx, resolved); err != nil {
		return nil, err
	}
	return resolved, s.noTokenThere(userID, resolved)
}

func (s *Service) resolveConfirmedTarget(ctx context.Context, userID string, target ResolvedTarget) (*ResolvedTarget, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	if len(s.key) == 0 {
		return nil, apperrs.Fatal(fmt.Errorf("%w: pairing encryption key is not configured", apperrs.ErrFatal))
	}
	computer, err := s.fetchTargetComputer(ctx, userID, target.Computer.ID)
	if err != nil {
		return nil, err
	}
	decrypted, err := crypto.Decrypt(s.key, computer.BearerToken)
	if err != nil {
		return nil, fmt.Errorf("decrypt bearer token for computer %s: %w", computer.ID, err)
	}
	target.Computer = *computer
	target.Computer.BearerToken = string(decrypted)
	return &target, nil
}

func (s *Service) requireListedProject(ctx context.Context, userID, computerID, harnessProjectID string) error {
	target, err := s.resolveConfirmedTarget(ctx, userID, ResolvedTarget{Computer: Computer{ID: computerID}})
	if err != nil {
		return err
	}
	client, err := s.client(target.Computer.Kind)
	if err != nil {
		return err
	}
	projects, err := client.ListProjects(ctx, target.Computer.Session())
	if errors.Is(err, harness.ErrProtocol) {
		return err
	}
	if err != nil {
		return s.offline(ctx, target.Computer, err)
	}
	if !listedIn(projects, harnessProjectID) {
		return fmt.Errorf("%w: %s %w on %s", apperrs.ErrInvalid, harnessProjectID, errNotListed, target.Computer.Name)
	}
	return nil
}

var errNotListed = errors.New("is not one of the T3 projects")

// ListsProject is whether computerID, the caller's own or one shared with them for runs, lists harnessProjectID now;
// an error means it could not tell, such as the computer being offline.
func (s *Service) ListsProject(ctx context.Context, userID, computerID, harnessProjectID string) (bool, error) {
	err := s.requireListedProject(ctx, userID, computerID, harnessProjectID)
	if errors.Is(err, errNotListed) {
		return false, nil
	}
	return err == nil, err
}

// PreviewTarget is where a play pressed in projectID would land now, without the gate or bearer token, so readiness
// never greys a play that would start on press; tests is a play that works on the project's tests repository, provider
// and model the play's own, empty for none.
func (s *Service) PreviewTarget(ctx context.Context, userID, projectID string, tests bool, provider, model string) (*ResolvedTarget, error) {
	return s.PreviewRun(ctx, RunRequest{UserID: userID, ProjectID: projectID, Room: RoomPreferred, Person: true, Tests: tests, Provider: provider, Model: model})
}

// ResolveSetupTurnTarget skips the setup gate for the wizard's setup turn only; TestResolveSetupTurnTarget_OnlyTheWizardCallsIt guards it.
// A picked projectID, which setupProject found in T3's list, wins over the computer's chat folder while T3 still lists
// it, which wins over its first T3 project, made when it has none.
func (s *Service) ResolveSetupTurnTarget(ctx context.Context, userID, computerID, provider, projectID string) (*ResolvedTarget, error) {
	if strings.TrimSpace(computerID) == "" {
		return nil, fmt.Errorf("%w: a setup turn needs its computer", apperrs.ErrInvalid)
	}
	if _, err := s.fetchTargetComputer(ctx, userID, computerID); err != nil {
		return nil, err
	}
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if projectID != "" {
		return &ResolvedTarget{Computer: session, HarnessProjectID: projectID, Provider: strings.TrimSpace(provider)}, nil
	}
	return s.setupTurnInChatFolder(ctx, userID, computerID, provider)
}

func (s *Service) setupTurnInChatFolder(ctx context.Context, userID, computerID, provider string) (*ResolvedTarget, error) {
	session, err := s.sessionComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	client, err := s.client(session.Kind)
	if err != nil {
		return nil, err
	}
	projects, err := client.ListProjects(ctx, session.Session())
	if err != nil {
		return nil, fmt.Errorf("list projects on %s: %w", session.Name, err)
	}
	if folder, _ := chatFolder(session, func(id string) bool { return listedIn(projects, id) }); folder != "" {
		return &ResolvedTarget{Computer: session, HarnessProjectID: folder, Provider: strings.TrimSpace(provider)}, nil
	}
	if len(projects) == 0 {
		project, err := s.makeSetupFolder(ctx, userID, session)
		if err != nil {
			return nil, err
		}
		projects = []harness.Project{project}
	}
	return &ResolvedTarget{Computer: session, HarnessProjectID: projects[0].ID, Provider: strings.TrimSpace(provider)}, nil
}

// setupFolderName is the empty T3 project setup makes on a computer that has none, kept as the computer's chat folder.
const setupFolderName = "nexul-chat"

// makeSetupFolder gives a freshly installed T3 Code the project setup runs in, and makes it the computer's chat folder.
func (s *Service) makeSetupFolder(ctx context.Context, userID string, session Computer) (harness.Project, error) {
	s.setupFolderMu.Lock()
	defer s.setupFolderMu.Unlock()
	project, err := s.AddProject(ctx, userID, session.ID, "", setupFolderName)
	if err != nil {
		return harness.Project{}, fmt.Errorf("make a folder for setup on %s: %w", session.Name, err)
	}
	if _, err := s.UpdateComputer(ctx, userID, session.ID, ComputerPatch{ChatProjectID: &project.ID}); err != nil {
		logging.FromCtx(ctx).Warn("setup folder not kept as the chat folder", "computer_id", session.ID, "error", err)
	}
	return project, nil
}

// requireSetup is the setup gate (ADR 0063); an empty provider is pinned to the harness's first so the checked one runs.
func (s *Service) requireSetup(ctx context.Context, target *ResolvedTarget) (*ResolvedTarget, error) {
	client, err := s.client(target.Computer.Kind)
	if err != nil {
		return nil, err
	}
	providers, err := client.ListProviders(ctx, target.Computer.Session())
	if errors.Is(err, harness.ErrProtocol) {
		return nil, err
	}
	if err != nil {
		return nil, s.offline(ctx, target.Computer, err)
	}
	if starting(target.Computer.Facts, providers, target.Provider) {
		nc := s.offline(ctx, target.Computer, fmt.Errorf("%w: T3 Code lists %d providers", apperrs.ErrRetryable, len(providers)))
		nc.Why = stillStarting
		return nil, nc
	}
	s.noteUsage(ctx, target.Computer, providers)
	if listsMore(target.Computer.Facts, providers) {
		if err := s.recordFacts(ctx, target.Computer.UserID, target.Computer.ID, nil); err != nil {
			logging.FromCtx(ctx).Warn("computer facts not read again after T3 Code listed more providers", "computer_id", target.Computer.ID, "error", err)
		}
	}
	// The call may have moved the computer to a newer kind; the turn and its version-drift check read what it holds now.
	stored, err := s.repo.GetComputer(ctx, target.Computer.UserID, target.Computer.ID)
	if err != nil {
		return nil, fmt.Errorf("get computer %s: %w", target.Computer.ID, err)
	}
	target.Computer.Kind, target.Computer.HarnessVersion = stored.Kind, stored.HarnessVersion
	setups, err := s.repo.ListProviderSetups(ctx, target.Computer.ID)
	if err != nil {
		return nil, fmt.Errorf("list provider setups for %s: %w", target.Computer.ID, err)
	}
	provider, err := pickProvider(providers, target.Provider, func(p harness.Provider) bool { return setupConfirmed(target.Computer, setups, p.Driver) })
	if err != nil {
		return nil, err
	}
	if !setupConfirmed(target.Computer, setups, provider.Driver) {
		nc := &NotConfiguredError{
			Reason: ReasonSetupRequired, Provider: provider.Name, Computer: target.Computer.Name, ProviderID: provider.ID, ComputerID: target.Computer.ID,
		}
		if switchedOff(target.Computer, provider.Driver) {
			nc.Why = "it's switched off"
		}
		return nil, nc
	}
	target.Provider, target.provider = provider.ID, providerFacts([]harness.Provider{provider})[0]
	return target, nil
}

// notConnected is why a computer whose Nexul app has no live connection is offline.
const notConnected = "it isn't connected to Nexul"

// offline is the refusal for a computer whose harness did not answer; a run aimed at it never moves to another computer.
func (s *Service) offline(ctx context.Context, c Computer, err error) *NotConfiguredError {
	nc := &NotConfiguredError{Reason: ReasonOffline, Computer: c.Name, ComputerID: c.ID, Err: err}
	if s.runners == nil {
		return nc
	}
	if r, rerr := s.runners.ComputerRunner(ctx, c.ID); rerr == nil && !r.Connected {
		nc.Why = notConnected
	}
	return nc
}

// stillStarting is why a computer is offline while its T3 Code, just started, has yet to list the providers it listed before.
const stillStarting = "T3 Code is still starting there"

// starting is whether T3 Code lists none of the providers its facts hold, or not yet the pinned one they hold.
func starting(facts *Facts, providers []harness.Provider, pinned string) bool {
	if facts == nil {
		return false
	}
	if pinned == "" {
		return len(providers) == 0 && len(facts.Providers) > 0
	}
	listed := slices.ContainsFunc(providers, func(p harness.Provider) bool { return p.ID == pinned })
	return !listed && slices.ContainsFunc(facts.Providers, func(f ProviderFacts) bool { return f.ID == pinned })
}

// usageAskAgain is how often a queued run asks a computer that had no usage left again, whose limit may lift early.
const usageAskAgain = 15 * time.Minute

// noteUsage keeps what a computer just said of its accounts' usage: when, and in its facts once a limit ran out or has
// room again, which wakes the runs waiting on it.
func (s *Service) noteUsage(ctx context.Context, c Computer, providers []harness.Provider) {
	s.pairMu.Lock()
	s.usageAsked[c.ID] = s.now()
	s.pairMu.Unlock()
	if !spentChanged(c.Facts, providers, s.now()) {
		return
	}
	if err := s.recordFacts(ctx, c.UserID, c.ID, nil); err != nil {
		logging.FromCtx(ctx).Warn("computer facts not read again after its usage changed", "computer_id", c.ID, "error", err)
	}
}

// usageStale is whether computerID has not said for a while what its accounts have used.
func (s *Service) usageStale(computerID string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return s.now().Sub(s.usageAsked[computerID]) >= usageAskAgain
}

// spentChanged is whether a limit ran out, or has room again, since facts were read; queued runs go by the facts.
func spentChanged(facts *Facts, providers []harness.Provider, now time.Time) bool {
	return facts != nil && slices.ContainsFunc(providers, func(p harness.Provider) bool {
		i := slices.IndexFunc(facts.Providers, func(f ProviderFacts) bool { return f.ID == p.ID })
		return i >= 0 && !slices.Equal(spentIDs(facts.Providers[i].Usage, now), spentIDs(p.Usage, now))
	})
}

func spentIDs(windows []harness.UsageWindow, now time.Time) []string {
	var ids []string
	for _, w := range windows {
		if w.SpentFor(w.Model, now) {
			ids = append(ids, w.ID)
		}
	}
	return ids
}

// pickProvider finds the stored instance id among the harness's providers; an empty one takes the first usable, else the harness default.
// listsMore is whether T3 Code lists a provider facts lack, as it does once it checks a provider it listed unchecked.
func listsMore(facts *Facts, providers []harness.Provider) bool {
	return facts != nil && slices.ContainsFunc(providers, func(p harness.Provider) bool {
		return !slices.ContainsFunc(facts.Providers, func(f ProviderFacts) bool { return f.ID == p.ID })
	})
}

func pickProvider(providers []harness.Provider, id string, usable func(harness.Provider) bool) (harness.Provider, error) {
	if i := slices.IndexFunc(providers, usable); id == "" && i >= 0 {
		return providers[i], nil
	}
	for _, p := range providers {
		if id == "" || p.ID == id {
			return p, nil
		}
	}
	if id == "" {
		return harness.Provider{}, fmt.Errorf("%w: the harness lists no usable provider", apperrs.ErrInvalid)
	}
	return harness.Provider{}, fmt.Errorf("%w: provider %s is not available on this computer", apperrs.ErrInvalid, id)
}

// resolveTarget is the resolution order with no setup gate; only the gated and preview entry points call it.
func fillPick(pick, fallback modelPick) modelPick {
	if pick.provider == "" {
		pick.provider = fallback.provider
	}
	if pick.model == "" {
		pick.model, pick.options = fallback.model, fallback.options
	}
	return pick
}

// ErrAccountClosed refuses a run for someone whose account is closed; it ends the run rather than letting it wait.
var ErrAccountClosed = fmt.Errorf("%w: the account it would run for is disabled or removed", apperrs.ErrForbidden)

// requireActive is asked wherever a run picks its computer: a closed account may keep its roles, plays and computers.
func (s *Service) requireActive(ctx context.Context, userID string) error {
	if s.active == nil {
		return nil
	}
	active, err := s.active(ctx, userID)
	if err != nil {
		return fmt.Errorf("read the account of %s: %w", userID, err)
	}
	if !active {
		return ErrAccountClosed
	}
	return nil
}

// expired is whether c has to be paired again. One whose session was sealed under another auth secret, as after a restore
// without the old one, is as good as expired: it takes no run, and stands in the way of none on another computer.
func (s *Service) expired(c Computer) bool {
	if c.TokenExpiresAt.Before(s.now()) {
		return true
	}
	_, err := crypto.Decrypt(s.key, c.BearerToken)
	return errors.Is(err, crypto.ErrDecrypt)
}

func (s *Service) fetchTargetComputer(ctx context.Context, userID, computerID string) (*Computer, error) {
	if err := s.requireActive(ctx, userID); err != nil {
		return nil, err
	}
	computer, err := s.runComputer(ctx, userID, computerID)
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, &NotConfiguredError{Reason: ReasonUnpaired}
		}
		return nil, fmt.Errorf("get computer %s: %w", computerID, err)
	}
	if !computer.Paired() {
		return nil, &NotConfiguredError{Reason: ReasonUnpaired, Computer: computer.Name}
	}
	if s.expired(*computer) {
		return nil, &NotConfiguredError{Reason: ReasonExpiredToken}
	}
	return computer, nil
}

// runComputer is a computer userID's runs may land on: their own, or one its owner shares with them by Run agents,
// read again on every call so a revoked share stops the next run (ADR 0210).
func (s *Service) runComputer(ctx context.Context, userID, computerID string) (*Computer, error) {
	c, err := s.repo.GetComputer(ctx, userID, computerID)
	if err == nil || !errors.Is(err, apperrs.ErrNotFound) {
		return c, err
	}
	return s.computerWith(ctx, userID, computerID, permissions.ComputersAgents)
}

// ownComputer returns one of userID's own computers; another user's id is ErrNotFound, never a permission leak.
func (s *Service) ownComputer(ctx context.Context, userID, computerID string) (*Computer, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	computerID = strings.TrimSpace(computerID)
	if computerID == "" {
		return nil, fmt.Errorf("%w: computer id is required", apperrs.ErrInvalid)
	}
	computer, err := s.repo.GetComputer(ctx, userID, computerID)
	if err != nil {
		return nil, fmt.Errorf("get computer %s: %w", computerID, err)
	}
	auditnote.Computer(ctx, computer.ID, computer.UserID)
	return computer, nil
}

// GetSetup returns the caller's own computer's overall and per-provider setup confirmation.
func (s *Service) GetSetup(ctx context.Context, userID, computerID string) (Setup, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	providers, err := s.repo.ListProviderSetups(ctx, computer.ID)
	if err != nil {
		return Setup{}, fmt.Errorf("list provider setups for %s: %w", computer.ID, err)
	}
	turns, err := s.repo.ListLatestSetupTurns(ctx, computer.ID)
	if err != nil {
		return Setup{}, fmt.Errorf("list setup turns for %s: %w", computer.ID, err)
	}
	for i, p := range providers {
		providers[i].SkillsOutdated = p.outdated()
	}
	return Setup{ComputerID: computer.ID, ConfirmedAt: computer.SetupConfirmedAt, Providers: providers, SetupChoices: computer.SetupChoices.withEmpty(), Turns: turns}, nil
}

// SaveSetupChoices keeps the Set up step's choices on the caller's own computer without running setup, and returns its setup.
func (s *Service) SaveSetupChoices(ctx context.Context, userID, computerID string, choices SetupChoices) (Setup, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	choices, err = choices.clean()
	if err != nil {
		return Setup{}, err
	}
	if err := s.repo.SaveSetupChoices(ctx, userID, computer.ID, choices); err != nil {
		return Setup{}, fmt.Errorf("save setup choices for %s: %w", computer.ID, err)
	}
	s.placementChanged(ctx, userID)
	return s.GetSetup(ctx, userID, computer.ID)
}

// ConfirmSetup records the caller's computer as set up overall; independent of any provider's confirmation.
func (s *Service) ConfirmSetup(ctx context.Context, userID, computerID string) (Setup, error) {
	now := s.now().UTC()
	return s.setOverallSetup(ctx, userID, computerID, &now)
}

// UnconfirmSetup withdraws the caller's computer's overall confirmation and revokes its MCP token first.
func (s *Service) UnconfirmSetup(ctx context.Context, userID, computerID string) (Setup, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	if err := s.revokeMCPToken(ctx, *computer); err != nil {
		return Setup{}, err
	}
	return s.setOverallSetup(ctx, userID, computer.ID, nil)
}

func (s *Service) setOverallSetup(ctx context.Context, userID, computerID string, at *time.Time) (Setup, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	evt := setupEvent(SetupChangedEvent{ComputerID: computer.ID, UserID: userID, ConfirmedAt: at})
	if err := s.repo.SetSetupConfirmedAt(ctx, userID, computer.ID, at, evt); err != nil {
		return Setup{}, fmt.Errorf("set setup confirmation for %s: %w", computer.ID, err)
	}
	return s.GetSetup(ctx, userID, computer.ID)
}

// ConfirmProviderSetup records a provider as set up on the caller's computer, with the skills its harness reported.
func (s *Service) ConfirmProviderSetup(ctx context.Context, userID, computerID, provider string, skills []string) (Setup, error) {
	provider, err := validateProvider(provider)
	if err != nil {
		return Setup{}, err
	}
	skills, err = validateSkills(skills)
	if err != nil {
		return Setup{}, err
	}
	now := s.now().UTC()
	// The setup that confirms has just written the current skill, so that is the version this provider now holds.
	return s.saveProviderSetup(ctx, userID, computerID, ProviderSetup{Provider: provider, ConfirmedAt: &now, Skills: skills, SkillsVersion: shipped.SetVersion})
}

// RecordSkillsVersion records that the skill folders on the caller's computer hold version, for every confirmed provider since
// they all read the same folders; it changes no confirmation. Only the version skill_get returns is accepted.
func (s *Service) RecordSkillsVersion(ctx context.Context, userID, computerID, version string) (Setup, error) {
	if version != shipped.SetVersion {
		return Setup{}, fmt.Errorf("%w: skills_version %q is not the current skills version; the skills update instructions name it", apperrs.ErrInvalid, version)
	}
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	defer s.changingComputers.Take(computer.ID)()
	setups, err := s.repo.ListProviderSetups(ctx, computer.ID)
	if err != nil {
		return Setup{}, fmt.Errorf("list provider setups for %s: %w", computer.ID, err)
	}
	if !slices.ContainsFunc(setups, func(p ProviderSetup) bool { return p.ConfirmedAt != nil }) {
		return Setup{}, fmt.Errorf("%w: no provider on %s is confirmed; run setup to confirm one first", apperrs.ErrInvalid, computer.Name)
	}
	for _, p := range setups {
		if !p.outdated() {
			continue
		}
		p.SkillsVersion = version
		evt := setupEvent(SetupChangedEvent{ComputerID: computer.ID, UserID: userID, Provider: p.Provider, ConfirmedAt: p.ConfirmedAt, Skills: p.Skills})
		if err := s.repo.SaveProviderSetup(ctx, computer.ID, p, s.now().UTC(), evt); err != nil {
			return Setup{}, fmt.Errorf("save %s skills version for %s: %w", p.Provider, computer.ID, err)
		}
	}
	return s.GetSetup(ctx, userID, computer.ID)
}

// UnconfirmProviderSetup withdraws a provider's confirmation on the caller's computer and clears its skills list.
func (s *Service) UnconfirmProviderSetup(ctx context.Context, userID, computerID, provider string) (Setup, error) {
	provider, err := validateProvider(provider)
	if err != nil {
		return Setup{}, err
	}
	return s.saveProviderSetup(ctx, userID, computerID, ProviderSetup{Provider: provider, Skills: []string{}})
}

func (s *Service) saveProviderSetup(ctx context.Context, userID, computerID string, p ProviderSetup) (Setup, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return Setup{}, err
	}
	defer s.changingComputers.Take(computer.ID)()
	evt := setupEvent(SetupChangedEvent{ComputerID: computer.ID, UserID: userID, Provider: p.Provider, ConfirmedAt: p.ConfirmedAt, Skills: p.Skills})
	if err := s.repo.SaveProviderSetup(ctx, computer.ID, p, s.now().UTC(), evt); err != nil {
		return Setup{}, fmt.Errorf("save %s setup for %s: %w", p.Provider, computer.ID, err)
	}
	return s.GetSetup(ctx, userID, computer.ID)
}

func setupEvent(e SetupChangedEvent) eventbus.OutboxEvent {
	topic := TopicSetupConfirmed
	if e.ConfirmedAt == nil {
		topic = TopicSetupUnconfirmed
	}
	e.MembersOnly = true
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: e}
}

// MayRunOn is whether userID's runs may land on the computer: their own, or one shared with them by Run agents.
func (s *Service) MayRunOn(ctx context.Context, userID, computerID string) bool {
	_, err := s.runComputer(ctx, userID, strings.TrimSpace(computerID))
	return err == nil
}
