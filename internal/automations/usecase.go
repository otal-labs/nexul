package automations

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

// tokenPrefix marks a scoped automation token so the gateway can tell token kinds apart.
const tokenPrefix = "dat_"

// Service is the automations use-case layer: identity, the token lifecycle, and the owner-edited fields.
type Service struct {
	repo  Repo
	perm  PermissionGate
	now   func() time.Time
	conns DeliveryRegistry
	// lacks is the scope that is missing to hear an event; unset, no automation is said to miss one.
	lacks EventScopes
	// requireScope backs the HTTP gateway; nil until SetGateway wires it.
	requireScope  ScopeGate
	resolveScopes ScopeResolver
	// hosts checks host-scoped tokens and backs placement; nil until SetHosts wires it.
	hosts *HostsService
	// pool is the workspace's secrets, read only to say whether it holds references; nil until SetSecrets wires it.
	pool SecretPool
	// dryRuns holds the tokens of the dry runs going on; nil until NewDryRunService wires it.
	dryRuns *dryRunJobs
	// changing has changes to one automation made one after the other: each saves it whole, its token included.
	changing turns.Turns
}

// NewService wires the automations use-cases over the given repo and permission gate.
func NewService(repo Repo, perm PermissionGate) *Service {
	return &Service{repo: repo, perm: perm, now: time.Now}
}

// SetConnectionRegistry wires the dial-in registry after construction, closing a cycle the constructor can't.
func (s *Service) SetConnectionRegistry(r DeliveryRegistry) {
	s.conns = r
}

// SetHosts wires the automations hosts, whose workers authenticate with host-scoped tokens.
func (s *Service) SetHosts(h *HostsService) {
	s.hosts = h
}

// EventScopes is the scope missing from scopes to be sent topic, "" when none is.
type EventScopes func(topic string, scopes []string) permissions.Action

// SetEventScopes wires which scopes an automation must hold to be sent each event.
func (s *Service) SetEventScopes(lacks EventScopes) { s.lacks = lacks }

// unheard is what a subscribes to that its scopes don't cover: nothing for a shipped default, which hears its workspace, or
// one from before ADR 0599, which hears what its creator may read.
func (s *Service) unheard(a *Automation) []UnheardEvent {
	if s.lacks == nil || a.CreatedBy == "" || slices.Contains(a.Scopes, identity.ScopesAsBefore) {
		return nil
	}
	var out []UnheardEvent
	for _, topic := range a.Subscriptions {
		if needs := s.lacks(topic, a.Scopes); needs != "" {
			out = append(out, UnheardEvent{Topic: topic, Needs: string(needs)})
		}
	}
	return out
}

// SetSecrets wires the workspace secrets pool, so a read can say whether it holds references.
func (s *Service) SetSecrets(p SecretPool) {
	s.pool = p
}

// errSwitchedOff refuses a switched-off automation's token the way a revoked one is refused, saying why.
var errSwitchedOff = apperrs.WithCode("automation_switched_off", fmt.Errorf("%w: automation is switched off", apperrs.ErrUnauthorized))

// errWorkspaceArchived refuses the token of an automation in an archived workspace, which runs nothing until a restore.
var errWorkspaceArchived = apperrs.WithCode("automation_workspace_archived", fmt.Errorf("%w: the automation's workspace is archived", apperrs.ErrUnauthorized))

// errCreatorInactive refuses the token of an automation whose creator's account is disabled or removed, until it is active again.
var errCreatorInactive = apperrs.WithCode("automation_creator_inactive", fmt.Errorf("%w: the account that made the automation is not active", apperrs.ErrUnauthorized))

// refusalWhyNotRunning is why an automation that does not run is refused: its creator's account is closed, it is
// switched off, or its workspace is archived.
func refusalWhyNotRunning(a *Automation) error {
	if a.CreatorInactive {
		return errCreatorInactive
	}
	if !a.Enabled {
		return errSwitchedOff
	}
	return errWorkspaceArchived
}

// AuthenticateToken resolves the automation a token acts for; revocation, switching off and archiving its workspace all refuse it at once.
func (s *Service) AuthenticateToken(ctx context.Context, raw string) (*Automation, error) {
	a, err := s.AuthenticateDialin(ctx, raw)
	if err != nil {
		return nil, err
	}
	if !a.Runs() {
		return nil, refusalWhyNotRunning(a)
	}
	return a, nil
}

// authenticateGateway is AuthenticateToken for the API, which also takes a running dry run's token: dry is then true, and the
// automation may be switched off (ADR 0500).
func (s *Service) authenticateGateway(ctx context.Context, raw string) (a *Automation, dry bool, err error) {
	id := s.dryRuns.automationOf(crypto.Digest(raw))
	if id == "" {
		a, err = s.AuthenticateToken(ctx, raw)
		return a, false, err
	}
	if a, err = s.repo.Get(ctx, id); err != nil {
		return nil, true, fmt.Errorf("authenticate dry run token: %w", err)
	}
	if a.WorkspaceArchived || a.CreatorInactive || a.TokenRevokedAt != nil {
		return nil, true, errInvalidToken
	}
	return a, true, nil
}

// AuthenticateDialin is AuthenticateToken for the dial-in (ADR 0046): a switched-off automation's own token
// may still announce its code, but none does while its creator's account is closed.
func (s *Service) AuthenticateDialin(ctx context.Context, raw string) (*Automation, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("%w: token is required", apperrs.ErrUnauthorized)
	}
	if strings.HasPrefix(raw, hostTokenPrefix) {
		if s.hosts == nil {
			return nil, errInvalidToken
		}
		return s.hosts.authenticateToken(ctx, raw)
	}
	a, err := s.repo.GetByTokenHash(ctx, crypto.Digest(raw))
	if err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, fmt.Errorf("%w: invalid automation token", apperrs.ErrUnauthorized)
		}
		return nil, fmt.Errorf("authenticate automation token: %w", err)
	}
	if a.TokenRevokedAt != nil {
		return nil, fmt.Errorf("%w: automation token revoked", apperrs.ErrUnauthorized)
	}
	if a.CreatorInactive {
		return nil, errCreatorInactive
	}
	return a, nil
}

// Create mints a new Custom automation shell and token in workspaceID; the raw token is returned once, only its hash is stored.
func (s *Service) Create(ctx context.Context, actorID, workspaceID, name string, scopes []string) (*Automation, string, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID == "" {
		return nil, "", fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, actorID, workspaceID, permissions.AutomationsWrite); err != nil {
		return nil, "", err
	}
	normalized, err := normalizeScopes(scopes)
	if err != nil {
		return nil, "", err
	}
	if s.resolveScopes != nil {
		if normalized, err = s.resolveScopes(normalized); err != nil {
			return nil, "", err
		}
	}
	if actor, _ := identity.ActorFromCtx(ctx); slices.Contains(actor.Scopes, identity.ScopesAsBefore) {
		normalized = append(normalized, identity.ScopesAsBefore)
	}
	if err := refuseWider(ctx, normalized); err != nil {
		return nil, "", err
	}
	raw, hash, prefix := mintToken()
	now := s.now().UTC()
	a := &Automation{
		ID:           ids.New(),
		WorkspaceID:  workspaceID,
		Name:         strings.TrimSpace(name),
		Kind:         KindCustom,
		Enabled:      false,
		ConfigSchema: json.RawMessage(`{}`),
		ConfigValues: json.RawMessage(`{}`),
		Scopes:       normalized,
		CreatedBy:    actorID,
		TokenHash:    hash,
		TokenPrefix:  prefix,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := cmp.Or(a.Validate(), limits.Name("an automation's name", a.Name, "")); err != nil {
		return nil, "", err
	}
	if err := s.requirePlaceable(ctx, nil, workspaceID); err != nil {
		return nil, "", err
	}
	if err := s.repo.Create(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, "", fmt.Errorf("create automation: %w", err)
	}
	return a, raw, nil
}

// List returns workspaceID's automations, defaults included; an empty workspaceID lists every workspace the caller reads.
func (s *Service) List(ctx context.Context, actorID, workspaceID string) ([]Automation, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	// Across workspaces, only a missing caller fails the whole list; a workspace the caller cannot read is left out.
	if err := s.require(ctx, actorID, workspaceID, permissions.AutomationsRead); err != nil && (workspaceID != "" || errors.Is(err, apperrs.ErrUnauthorized)) {
		return nil, err
	}
	all, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automations: %w", err)
	}
	list := []Automation{}
	for _, a := range all {
		if workspaceID != "" && a.WorkspaceID != workspaceID {
			continue
		}
		if workspaceID == "" && s.require(ctx, actorID, a.WorkspaceID, permissions.AutomationsRead) != nil {
			continue
		}
		list = append(list, a)
	}
	return list, s.withHealth(ctx, list)
}

// Get returns a single automation by id.
func (s *Service) Get(ctx context.Context, actorID, id string) (*Automation, error) {
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsRead)
	if err != nil {
		return nil, err
	}
	one := []Automation{*a}
	if err := s.withHealth(ctx, one); err != nil {
		return nil, err
	}
	if err := s.withPoolReferences(ctx, &one[0]); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// withPoolReferences sets whether the automation's workspace pool holds a secret reference.
func (s *Service) withPoolReferences(ctx context.Context, a *Automation) error {
	if s.pool == nil {
		return nil
	}
	pool, err := s.pool.Pool(ctx, a.WorkspaceID)
	if err != nil {
		return fmt.Errorf("read workspace secrets: %w", err)
	}
	a.PoolHasReferences = slices.ContainsFunc(pool, func(m SecretMeta) bool { return m.Reference })
	return nil
}

// withHealth fills each automation's Health in one read for the whole list.
func (s *Service) withHealth(ctx context.Context, list []Automation) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	health, err := s.repo.ListHealth(ctx, ids, s.now().Add(-healthWindow))
	if err != nil {
		return fmt.Errorf("read automation health: %w", err)
	}
	for i := range list {
		list[i].Health = health[list[i].ID]
		if list[i].LastRun != nil {
			last := *list[i].LastRun
			last.Error = redact.Tokens(last.Error)
			list[i].LastRun = &last
		}
		list[i].Unheard = s.unheard(&list[i])
	}
	return nil
}

// SetEnabled toggles an automation; disabled means no event delivery, no worker, and a refused token.
func (s *Service) SetEnabled(ctx context.Context, actorID, id string, enabled bool) (*Automation, error) {
	defer s.changing.Take(id)()
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if a.Enabled == enabled {
		return a, nil
	}
	if enabled {
		if err := s.requirePlaceable(ctx, a.HostID, a.WorkspaceID); err != nil {
			return nil, err
		}
	}
	// Events published while it was off are skipped, not replayed on enable; the cursor otherwise resumes downtime.
	if enabled && s.conns != nil {
		if err := s.conns.SkipBacklog(ctx, id); err != nil {
			return nil, fmt.Errorf("skip automation %s backlog: %w", id, err)
		}
	}
	a.Enabled = enabled
	a.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, fmt.Errorf("set automation %s enabled: %w", id, err)
	}
	// A live connection was handed what the old switch allowed (secrets, events); it reconnects under the new one.
	s.disconnect(id, "switched on or off")
	return a, nil
}

// SetHost places an automation on the automations host hostID; empty places it on the bundled instance host. Its
// live connection drops, so the new host's worker takes over. A host takes Deploy to on its machine beside
// automations:write here, and one on a machine the actor can't see is not found.
func (s *Service) SetHost(ctx context.Context, actorID, id, hostID string) (*Automation, error) {
	defer s.changing.Take(id)()
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	next, err := s.resolveHost(actorCtx(ctx, actorID), strings.TrimSpace(hostID))
	if err != nil {
		return nil, err
	}
	if deref(a.HostID) == deref(next) {
		return a, nil
	}
	if err := s.requirePlaceable(ctx, next, a.WorkspaceID); err != nil {
		return nil, err
	}
	a.HostID = next
	a.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, fmt.Errorf("set automation %s host: %w", id, err)
	}
	s.disconnect(id, "moved to another automations host")
	return a, nil
}

// resolveHost checks hostID names an enrolled host; the instance host is stored as nil, the same as no host.
func (s *Service) resolveHost(ctx context.Context, hostID string) (*string, error) {
	if hostID == "" {
		return nil, nil
	}
	if s.hosts == nil {
		return nil, fmt.Errorf("%w: automations hosts are not available", apperrs.ErrInvalid)
	}
	host, err := s.hosts.repo.GetHost(ctx, hostID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: no automations host has id %s", apperrs.ErrNotFound, hostID)
	}
	if err != nil {
		return nil, fmt.Errorf("get automations host %s: %w", hostID, err)
	}
	if host.Name == InstanceHostName {
		return nil, nil
	}
	if err := s.hosts.requireOnHost(ctx, host, permissions.MachinesDeploy); err != nil {
		return nil, err
	}
	return &host.ID, nil
}

// requirePlaceable is HostsService.requirePlaceable, passing everything while no hosts are wired.
func (s *Service) requirePlaceable(ctx context.Context, hostID *string, workspaceID string) error {
	if s.hosts == nil {
		return nil
	}
	return s.hosts.requirePlaceable(ctx, hostID, workspaceID)
}

// UpdateConfigValues' schema validation is the SDK's job, not this one's.
func (s *Service) UpdateConfigValues(ctx context.Context, actorID, id string, values json.RawMessage) (*Automation, error) {
	if !json.Valid(values) {
		return nil, fmt.Errorf("%w: config values must be valid JSON", apperrs.ErrInvalid)
	}
	defer s.changing.Take(id)()
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if err := refuseRunAs(ctx, a); err != nil {
		return nil, err
	}
	a.ConfigValues = values
	a.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, fmt.Errorf("update automation %s config: %w", id, err)
	}
	return a, nil
}

// Delete removes an automation permanently, revoking its token so it can never authenticate again.
func (s *Service) Delete(ctx context.Context, actorID, id string) error {
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsDelete)
	if err != nil {
		return err
	}
	// The seeder recreates a missing default at the next start, with its settings, runs and versions gone.
	if a.Kind == KindDefault {
		return fmt.Errorf("%w: a shipped default comes back at the next start; switch it off instead", apperrs.ErrConflict)
	}
	if err := s.repo.Delete(ctx, id, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return fmt.Errorf("delete automation %s: %w", id, err)
	}
	s.disconnect(id, "automation deleted")
	return nil
}

// MintToken rotates a token; the previous hash is overwritten, not kept, so it stops authenticating immediately.
func (s *Service) MintToken(ctx context.Context, actorID, id string) (*Automation, string, error) {
	defer s.changing.Take(id)()
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsWrite)
	if err != nil {
		return nil, "", err
	}
	if err := refuseWider(ctx, a.Scopes); err != nil {
		return nil, "", err
	}
	if err := refuseNewer(ctx, a); err != nil {
		return nil, "", err
	}
	raw, hash, prefix := mintToken()
	a.TokenHash = hash
	a.TokenPrefix = prefix
	a.TokenRevokedAt = nil
	a.UpdatedAt = s.now().UTC()
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, "", fmt.Errorf("mint token for automation %s: %w", id, err)
	}
	// A rotation is usually a response to a leaked credential — a live dial-in on the old token must not outlive it.
	s.disconnect(id, "token rotated")
	return a, raw, nil
}

// RevokeToken invalidates an automation's current token immediately; minting a new one restores it.
func (s *Service) RevokeToken(ctx context.Context, actorID, id string) (*Automation, error) {
	defer s.changing.Take(id)()
	a, err := s.getChecked(ctx, actorID, id, permissions.AutomationsWrite)
	if err != nil {
		return nil, err
	}
	if a.TokenRevokedAt != nil {
		return a, nil
	}
	now := s.now().UTC()
	a.TokenRevokedAt = &now
	a.UpdatedAt = now
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, actorID)); err != nil {
		return nil, fmt.Errorf("revoke token for automation %s: %w", id, err)
	}
	s.disconnect(id, "token revoked")
	return a, nil
}

// SyncFromCode overwrites the code-declared surface at dial-in; ungated since the caller already is the automation.
func (s *Service) SyncFromCode(ctx context.Context, id, name, description string, subscriptions []string, configSchema, runInputs json.RawMessage) (*Automation, error) {
	defer s.changing.Take(id)()
	a, err := getByID(ctx, s.repo, id)
	if err != nil {
		return nil, err
	}
	// Its code runs on a host, with nobody there to read a refusal.
	name = limits.CutName(strings.TrimSpace(name))
	description = limits.CutText(strings.TrimSpace(description))
	if len(configSchema) == 0 {
		configSchema = a.ConfigSchema
	}
	if len(runInputs) > maxRunInputs {
		runInputs = nil
	}
	// An unchanged announce writes nothing, so a reconnect leaves updated_at alone.
	if a.Name == name && a.Description == description && slices.Equal(a.Subscriptions, subscriptions) && bytes.Equal(a.ConfigSchema, configSchema) && bytes.Equal(a.RunInputs, runInputs) {
		return a, nil
	}
	a.Name = name
	a.Description = description
	a.Subscriptions = subscriptions
	a.ConfigSchema = configSchema
	a.RunInputs = runInputs
	a.UpdatedAt = s.now().UTC()
	if err := a.Validate(); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, a, changed(a.WorkspaceID, a.ID, "")); err != nil {
		return nil, fmt.Errorf("sync automation %s from code: %w", id, err)
	}
	return a, nil
}

// disconnect drops an automation's live connection, if it has one.
func (s *Service) disconnect(id, reason string) {
	if s.conns != nil {
		s.conns.Disconnect(id, reason)
	}
}

func getByID(ctx context.Context, repo Repo, id string) (*Automation, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: automation id is required", apperrs.ErrInvalid)
	}
	a, err := repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get automation %s: %w", id, err)
	}
	return a, nil
}

// getChecked reads an automation and checks action in its own workspace (ADR 0087).
func (s *Service) getChecked(ctx context.Context, actorID, id string, action permissions.Action) (*Automation, error) {
	return requireOn(ctx, s.perm, s.repo, actorID, id, action)
}

func (s *Service) require(ctx context.Context, actorID, workspaceID string, action permissions.Action) error {
	return requirePermission(ctx, s.perm, actorID, workspaceID, action)
}

// requireOn reads automationID and checks action in the workspace it belongs to.
func requireOn(ctx context.Context, perm PermissionGate, repo Repo, actorID, automationID string, action permissions.Action) (*Automation, error) {
	a, err := getByID(ctx, repo, automationID)
	if err != nil {
		return nil, err
	}
	if err := requirePermission(ctx, perm, actorID, a.WorkspaceID, action); err != nil {
		return nil, err
	}
	return a, nil
}

// requirePermission is the shared check every automations use-case enforces automation.* actions through.
func requirePermission(ctx context.Context, perm PermissionGate, actorID, workspaceID string, action permissions.Action) error {
	// RequireAutomation only reaches an automation's own subtree, so this read is a self-read needing no permission.
	if actor, ok := identity.ActorFromCtx(ctx); ok && actor.Automation != nil && action == permissions.AutomationsRead {
		return nil
	}
	if strings.TrimSpace(actorID) == "" {
		return fmt.Errorf("%w: actor is required", apperrs.ErrUnauthorized)
	}
	if perm == nil {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return perm.Require(actorCtx(ctx, actorID), workspaceID, action)
}

// actorCtx puts actorID on ctx unless an adapter already did: the use-cases name their actor, and the adapter has put
// the same one there.
func actorCtx(ctx context.Context, actorID string) context.Context {
	if _, ok := identity.ActorFromCtx(ctx); ok {
		return ctx
	}
	return identity.WithActor(ctx, identity.Actor{ID: actorID})
}

// mintToken generates a raw token, its hash, and a display prefix to recognize it without seeing it again.
func mintToken() (raw, hash, prefix string) {
	raw = tokenPrefix + crypto.RandomToken(32)
	return raw, crypto.Digest(raw), raw[len(raw)-6:]
}

// refuseWider keeps a scoped token from handing out a token with a scope it does not hold itself.
func refuseWider(ctx context.Context, scopes []string) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if lacked := actor.Lacks(scopes); lacked != "" {
		return fmt.Errorf("%w: this token does not hold %s, so it cannot hand out a token that does", apperrs.ErrForbidden, lacked)
	}
	return nil
}

// refuseNewer keeps a token from before ADR 0599 from an automation made since, whose scopes open what its own do not. A
// shipped default is of every time: it carries no mark, and an older token reaches it as it did.
func refuseNewer(ctx context.Context, a *Automation) error {
	actor, _ := identity.ActorFromCtx(ctx)
	if !slices.Contains(actor.Scopes, identity.ScopesAsBefore) || slices.Contains(a.Scopes, identity.ScopesAsBefore) || a.Kind == KindDefault {
		return nil
	}
	return fmt.Errorf("%w: this token is older than what permissions open now, so it cannot act for %s, which is newer; do it in the web app", apperrs.ErrForbidden, a.Name)
}

// refuseRunAs keeps a scoped token from having code run, an automation's code or settings changed or its code run elsewhere,
// on a token that opens more than its own. One from before ADR 0599 does so as it did, for what is no newer than it.
func refuseRunAs(ctx context.Context, a *Automation) error {
	if actor, _ := identity.ActorFromCtx(ctx); !actor.Narrowed() {
		return refuseNewer(ctx, a)
	}
	if err := refuseWider(ctx, a.Scopes); err != nil {
		return fmt.Errorf("change what %s does: %w", a.Name, err)
	}
	return nil
}
