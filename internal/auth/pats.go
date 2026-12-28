package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// patPrefix marks a personal access token so the gateway can tell it from a session token without verifying both.
const patPrefix = "dep_"

// patTouchInterval bounds the last-used writes so an agent's burst of calls does not queue in the single write path.
const patTouchInterval = 5 * time.Minute

// MintPAT creates a PAT for the calling user, held to projectIDs when any are named (ADR 0249); the raw token is
// returned once and never persisted, only its hash.
func (s *Service) MintPAT(ctx context.Context, userID, name string, projectIDs ...string) (string, *PersonalAccessToken, error) {
	projects, err := s.openedProjects(ctx, projectIDs)
	if err != nil {
		return "", nil, err
	}
	return s.mintPAT(ctx, PersonalAccessToken{UserID: userID, Name: name, ProjectIDs: projects})
}

var errTokenProjectsOnOwnDevice = fmt.Errorf("%w: change a token's projects in Nexul's web app, signed in as yourself", apperrs.ErrForbidden)

// SetProjects replaces the projects one of userID's tokens is held to; an empty list lifts its scope. Only a person
// signed in to a device as themselves changes it, never a token, which could widen itself or another (ADR 0249).
func (s *Service) SetProjects(own identity.OwnDevice, userID, tokenID string, projectIDs []string) error {
	ctx := own.Context()
	projects, err := s.openedProjects(ctx, projectIDs)
	if err != nil {
		return err
	}
	pat, err := s.ownPAT(ctx, userID, tokenID)
	if err != nil {
		return err
	}
	if err := s.cfg.PATs.SetProjects(ctx, tokenID, userID, projects, tokenEvent(TopicTokenUpdated, *pat)); err != nil || len(projects) == 0 {
		return err
	}
	return s.tightenRuns(ctx, *pat, func(run PersonalAccessToken) error { return s.holdRun(ctx, run, nil, projects) })
}

// openedProjects is projectIDs sorted without repeats, each one a project the caller on ctx may open.
func (s *Service) openedProjects(ctx context.Context, projectIDs []string) ([]string, error) {
	out := make([]string, 0, len(projectIDs))
	for _, id := range projectIDs {
		out = append(out, strings.TrimSpace(id))
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > 0 && s.cfg.Projects == nil {
		return nil, fmt.Errorf("%w: no project check wired", apperrs.ErrForbidden)
	}
	for _, id := range out {
		err := s.cfg.Projects.RequireProject(ctx, id, permissions.Member)
		if err != nil && !permissions.Refused(err) {
			return nil, fmt.Errorf("check project %s: %w", id, err)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: a token can be held only to projects you are in; %q is not one", apperrs.ErrInvalid, id)
		}
	}
	return out, nil
}

// held is the held_to list a token's request writes under: its ask-first tools, then its projects (ADR 0236, ADR 0249).
func held(pat *PersonalAccessToken) []string {
	out := slices.Clone(pat.AskTools)
	for _, id := range pat.ProjectIDs {
		out = append(out, eventbus.HeldProject+id)
	}
	return out
}

// splitHeld parts a held_to list into its ask-first tools and its projects.
func splitHeld(list []string) (tools, projects []string) {
	for _, e := range list {
		if id, ok := strings.CutPrefix(e, eventbus.HeldProject); ok {
			projects = append(projects, id)
			continue
		}
		tools = append(tools, e)
	}
	return tools, projects
}

// MintRunPAT mints the token one run reaches Nexul with as userID, served only toolset's MCP tools (ADR 0210, ADR
// 0228); it expires at expires, and the run revokes it sooner when it ends. It asks before every tool any of userID's
// tokens asks before, and before every tool the call that set the run off was held to, which ctx carries (ADR 0236); it
// is held to the projects that call's token was held to too (ADR 0249). It records computerID and the play run ctx
// names, so the run's calls are audited as its own (ADR 0257), and whether that run may write memories (ADR 0340).
func (s *Service) MintRunPAT(ctx context.Context, userID, name, computerID string, expires time.Time, toolset mcptool.Toolset) (string, *PersonalAccessToken, error) {
	if toolset != "" && !toolset.Valid() {
		return "", nil, fmt.Errorf("%w: unknown toolset %q", apperrs.ErrInvalid, toolset)
	}
	ask, err := s.RunAskTools(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	_, projects := splitHeld(eventbus.HeldTo(ctx))
	slices.Sort(projects)
	return s.mintPAT(ctx, PersonalAccessToken{UserID: userID, Name: name, ExpiresAt: &expires, AskTools: ask, Toolset: toolset,
		ProjectIDs: slices.Compact(projects), RunComputerID: computerID, RunTrailID: identity.Trail(ctx), WritesMemories: identity.MemoryWrites(ctx)})
}

// MintOwnRunPAT mints the token one play run with every tool reaches Nexul with from userID's own computerID, in place of the
// computer's: it asks before the same tools and is held to the same projects, so a run gains and loses nothing but its name
// in the audit log (ADR 0606). A computer without a token, one its person cut off, gives its runs none.
func (s *Service) MintOwnRunPAT(ctx context.Context, userID, name, computerID string, expires time.Time) (string, *PersonalAccessToken, error) {
	own, err := s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, fmt.Errorf("%w: this computer has no Nexul token; set the computer up again", apperrs.ErrConflict)
	}
	if err != nil {
		return "", nil, fmt.Errorf("get token for computer %s: %w", computerID, err)
	}
	raw, run, err := s.mintPAT(ctx, PersonalAccessToken{UserID: userID, Name: name, ExpiresAt: &expires, AskTools: own.AskTools, Toolset: mcptool.ToolsetFull,
		ProjectIDs: own.ProjectIDs, RunComputerID: computerID, RunTrailID: identity.Trail(ctx), WritesMemories: identity.MemoryWrites(ctx)})
	if err != nil {
		return "", nil, err
	}
	// A change to the computer's token reaches the runs it finds, which this one was not among while it was being minted.
	now, err := s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
	if err == nil && now.ID == own.ID && slices.Equal(now.AskTools, own.AskTools) && slices.Equal(now.ProjectIDs, own.ProjectIDs) {
		return raw, run, nil
	}
	if err == nil || errors.Is(err, apperrs.ErrNotFound) {
		err = fmt.Errorf("%w: this computer's Nexul token was just changed; start the run again", apperrs.ErrConflict)
	}
	return "", nil, errors.Join(err, s.revoke(ctx, *run))
}

// LiveRunPATs returns every run's own token still active, whoever's it is.
func (s *Service) LiveRunPATs(ctx context.Context) ([]PersonalAccessToken, error) {
	return s.cfg.PATs.ListActiveRun(ctx)
}

// RunAskTools is the ask-first list a run token of userID is minted with: every list of theirs but a run token's own,
// which came from the work that set that run off and which ctx carries on, plus the tools ctx holds.
func (s *Service) RunAskTools(ctx context.Context, userID string) ([]string, error) {
	ask, err := s.cfg.PATs.RunAskTools(ctx, userID)
	if err != nil {
		return nil, err
	}
	chain, _ := splitHeld(eventbus.HeldTo(ctx))
	ask = append(ask, chain...)
	slices.Sort(ask)
	return slices.Compact(ask), nil
}

// MintComputerPAT mints the token a paired computer's providers connect to MCP with, replacing its active one.
func (s *Service) MintComputerPAT(ctx context.Context, userID, computerID, computerName string) (string, *PersonalAccessToken, error) {
	computerID = strings.TrimSpace(computerID)
	if computerID == "" {
		return "", nil, fmt.Errorf("%w: computer id is required", apperrs.ErrInvalid)
	}
	// The replacement keeps the newest token's ask-first tools and projects, a revoked one's too, so neither setting the
	// computer up again nor revoking its token first lifts its gate or its scope.
	var ask, projects []string
	old, err := s.cfg.PATs.GetNewestForComputer(ctx, userID, computerID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, fmt.Errorf("get token for computer %s: %w", computerID, err)
	}
	if old != nil {
		ask, projects = old.AskTools, old.ProjectIDs
	}
	// Its runs go on: each has a token of its own, minted from one that did no more than this one will.
	if err := s.revokeComputersOwn(ctx, userID, computerID); err != nil {
		return "", nil, err
	}
	return s.mintPAT(ctx, PersonalAccessToken{UserID: userID, Name: limits.CutName("Nexul MCP on " + strings.TrimSpace(computerName)), ComputerID: computerID, AskTools: ask,
		ProjectIDs: projects})
}

func (s *Service) mintPAT(ctx context.Context, seed PersonalAccessToken) (string, *PersonalAccessToken, error) {
	seed.Name = strings.TrimSpace(seed.Name)
	if seed.Name == "" {
		return "", nil, fmt.Errorf("%w: token name is required", apperrs.ErrInvalid)
	}
	if err := limits.Name("a token's name", seed.Name, ""); err != nil {
		return "", nil, err
	}
	if _, err := s.cfg.Users.GetUserByID(ctx, seed.UserID); err != nil {
		return "", nil, fmt.Errorf("get user %s: %w", seed.UserID, err)
	}
	raw := newToken(patPrefix)
	pat := &seed
	pat.ID, pat.Prefix, pat.CreatedAt, pat.TokenHash = ids.New(), raw[len(raw)-6:], s.cfg.Now(), crypto.Digest(raw)
	if err := s.cfg.PATs.Create(ctx, pat, tokenEvent(TopicTokenMinted, *pat)); err != nil {
		return "", nil, fmt.Errorf("create pat: %w", err)
	}
	return raw, pat, nil
}

// ListPATs returns the user's tokens, revoked included so the UI can show state; only metadata, never a credential.
func (s *Service) ListPATs(ctx context.Context, userID string) ([]PersonalAccessToken, error) {
	return s.cfg.PATs.ListByUser(ctx, userID)
}

// RevokePAT invalidates a token immediately; later requests fail, since AuthenticatePAT re-reads the store each time.
func (s *Service) RevokePAT(ctx context.Context, userID, id string) error {
	pat, err := s.ownPAT(ctx, userID, id)
	if err != nil {
		return err
	}
	if pat.ComputerID != "" && pat.RevokedAt == nil {
		return s.RevokeComputerPAT(ctx, userID, pat.ComputerID)
	}
	return s.revoke(ctx, *pat)
}

// revoke ends a token and the calls it has waiting on an approval, which would otherwise still run once approved. They
// are denied first, so a revoke that fails half way can be tried again.
func (s *Service) revoke(ctx context.Context, pat PersonalAccessToken) error {
	if s.cfg.Approvals != nil {
		if _, err := s.denyWaiting(ctx, pat.ID, pat.UserID, "its token was revoked"); err != nil {
			return err
		}
	}
	return s.cfg.PATs.Revoke(ctx, pat.ID, pat.UserID, tokenEvent(TopicTokenRevoked, pat))
}

// ownPAT is one of userID's own tokens, for the event that names it.
func (s *Service) ownPAT(ctx context.Context, userID, id string) (*PersonalAccessToken, error) {
	tokens, err := s.cfg.PATs.ListByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list pats: %w", err)
	}
	i := slices.IndexFunc(tokens, func(p PersonalAccessToken) bool { return p.ID == id })
	if i < 0 {
		return nil, fmt.Errorf("get pat %s: %w", id, apperrs.ErrNotFound)
	}
	return &tokens[i], nil
}

// ProposerGone reports that userID's account is closed, or that their token was revoked by a person. A run's own token is
// revoked whenever its run ends, so its end says nothing; an empty tokenID was a session.
func (s *Service) ProposerGone(ctx context.Context, userID, tokenID string) (bool, error) {
	user, err := s.cfg.Users.GetUserByID(ctx, userID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !accountIsActive(user.AccountStatus) || tokenID == "" {
		return !accountIsActive(user.AccountStatus), nil
	}
	pat, err := s.ownPAT(ctx, userID, tokenID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	ofRun := pat.ExpiresAt != nil && pat.OAuthClientID == ""
	return pat.RevokedAt != nil && !ofRun, nil
}

// RevokeRunPATs revokes every run's own token still active but those of a play run that goes on, by its trail id; called at
// startup, so each other one outlived the process that would have revoked it at its run's end (ADR 0228, ADR 0606).
func (s *Service) RevokeRunPATs(ctx context.Context, goesOn func(ctx context.Context, trailID string) (bool, error)) (int, error) {
	tokens, err := s.cfg.PATs.ListActiveRun(ctx)
	if err != nil {
		return 0, err
	}
	revoked := 0
	for _, p := range tokens {
		if p.RunTrailID != "" {
			still, err := goesOn(ctx, p.RunTrailID)
			if err != nil {
				return revoked, fmt.Errorf("read the run of token %s: %w", p.ID, err)
			}
			if still {
				continue
			}
		}
		if err := s.revoke(ctx, p); err != nil {
			return revoked, fmt.Errorf("revoke run token %s: %w", p.ID, err)
		}
		revoked++
	}
	return revoked, nil
}

// ComputerPAT returns the computer's active token, or ErrNotFound when it has none.
func (s *Service) ComputerPAT(ctx context.Context, userID, computerID string) (*PersonalAccessToken, error) {
	return s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
}

// runPATsOn is userID's runs' own tokens still active on computerID.
func (s *Service) runPATsOn(ctx context.Context, userID, computerID string) ([]PersonalAccessToken, error) {
	tokens, err := s.cfg.PATs.ListActiveRun(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(tokens, func(p PersonalAccessToken) bool { return p.UserID != userID || p.RunComputerID != computerID }), nil
}

// tightenRuns carries a change that makes pat, a computer's token, do less on to the runs going there, minted from it; one
// that lets it do more reaches the next run.
func (s *Service) tightenRuns(ctx context.Context, pat PersonalAccessToken, tighten func(run PersonalAccessToken) error) error {
	if pat.ComputerID == "" || pat.RevokedAt != nil {
		return nil
	}
	runs, err := s.runPATsOn(ctx, pat.UserID, pat.ComputerID)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if err := tighten(run); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			return fmt.Errorf("carry the change on to run token %s: %w", run.ID, err)
		}
	}
	return nil
}

// holdRun holds run to these ask-first tools and projects on top of its own; nil of either changes nothing. One no project is
// left to is revoked, since a token with none reaches them all.
func (s *Service) holdRun(ctx context.Context, run PersonalAccessToken, askTools, projects []string) error {
	if len(askTools) > 0 {
		ask := append(slices.Clone(run.AskTools), askTools...)
		slices.Sort(ask)
		if err := s.cfg.PATs.SetAskTools(ctx, run.ID, run.UserID, slices.Compact(ask), tokenEvent(TopicTokenUpdated, run)); err != nil {
			return err
		}
	}
	if len(projects) == 0 {
		return nil
	}
	held := projects
	if len(run.ProjectIDs) > 0 {
		held = slices.DeleteFunc(slices.Clone(projects), func(id string) bool { return !slices.Contains(run.ProjectIDs, id) })
	}
	if len(held) == 0 {
		return s.revoke(ctx, run)
	}
	return s.cfg.PATs.SetProjects(ctx, run.ID, run.UserID, held, tokenEvent(TopicTokenUpdated, run))
}

// RevokeComputerPAT revokes the computer's active token and those of its person's runs there, which were minted like it; a
// computer without one is already in the wanted state.
func (s *Service) RevokeComputerPAT(ctx context.Context, userID, computerID string) error {
	// The computer's first, so a run that starts meanwhile finds none to be minted like.
	if err := s.revokeComputersOwn(ctx, userID, computerID); err != nil {
		return err
	}
	runsOn := PersonalAccessToken{UserID: userID, ComputerID: computerID}
	return s.tightenRuns(ctx, runsOn, func(run PersonalAccessToken) error { return s.revoke(ctx, run) })
}

func tokenEvent(topic string, p PersonalAccessToken) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: TokenChangedEvent{
		TokenID: p.ID, UserID: p.UserID, Name: p.Name, ComputerID: p.ComputerID, Toolset: p.Toolset, WritesMemories: p.WritesMemories,
	}}
}

// AuthenticatePAT signs in a token that carries the dep_ prefix, in place of a session.
func (s *Service) AuthenticatePAT(ctx context.Context, raw string) (*User, error) {
	user, _, _, err := s.authenticatePAT(ctx, raw)
	return user, err
}

func (s *Service) authenticatePAT(ctx context.Context, raw string) (*User, *Session, *PersonalAccessToken, error) {
	pat, err := s.cfg.PATs.GetByHash(ctx, crypto.Digest(raw))
	if err != nil {
		return nil, nil, nil, unknownOr(err)
	}
	if pat.RevokedAt != nil {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if pat.ExpiresAt != nil && !s.cfg.Now().Before(*pat.ExpiresAt) {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	user, err := s.cfg.Users.GetUserByID(ctx, pat.UserID)
	if err != nil {
		return nil, nil, nil, unknownOr(err)
	}
	if !accountIsActive(user.AccountStatus) {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if pat.LastUsedAt == nil || s.cfg.Now().Sub(*pat.LastUsedAt) >= patTouchInterval {
		//nolint:errcheck // Best-effort last-used stamp; a write failure must not reject an otherwise valid request.
		_ = s.cfg.PATs.TouchLastUsed(ctx, pat.ID)
	}
	return user, nil, pat, nil
}

// newToken mints a raw bearer: prefix + 32 bytes of randomness, base64url; sessions and PATs share it.
func newToken(prefix string) string {
	raw := prefix + crypto.RandomToken(32)
	redact.Learn(raw)
	return raw
}

// isPAT reports whether a Bearer token is a PAT rather than a session token; each kind carries its own prefix.
func isPAT(token string) bool {
	return strings.HasPrefix(token, patPrefix)
}

func (s *Service) revokeComputersOwn(ctx context.Context, userID, computerID string) error {
	pat, err := s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get token for computer %s: %w", computerID, err)
	}
	if err := s.revoke(ctx, *pat); err != nil {
		return fmt.Errorf("revoke token for computer %s: %w", computerID, err)
	}
	return nil
}
