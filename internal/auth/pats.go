package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// patPrefix marks a personal access token so the gateway can tell it from a session token without verifying both.
const patPrefix = "dep_"

// patTouchInterval bounds the last-used writes so an agent's burst of calls does not queue in the single write path.
const patTouchInterval = 5 * time.Minute

// MintPAT creates a PAT for the calling user; the raw token is returned once and never persisted, only its hash.
func (s *Service) MintPAT(ctx context.Context, userID, name string) (string, *PersonalAccessToken, error) {
	return s.mintPAT(ctx, userID, name, "", nil, nil, "")
}

// MintRunPAT mints the token one run reaches Nexul with as userID, served only toolset's MCP tools (ADR 0210, ADR
// 0228); it expires at expires, and the run revokes it sooner when it ends. It asks before every tool any of userID's
// tokens asks before, and before every tool the call that set the run off was held to, which ctx carries (ADR 0236).
func (s *Service) MintRunPAT(ctx context.Context, userID, name string, expires time.Time, toolset mcptool.Toolset) (string, *PersonalAccessToken, error) {
	if toolset != "" && !toolset.Valid() {
		return "", nil, fmt.Errorf("%w: unknown toolset %q", apperrs.ErrInvalid, toolset)
	}
	// A run token's own list is left out: it came from the work that set that run off, which its context carries on.
	ask, err := s.cfg.PATs.RunAskTools(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	ask = append(ask, eventbus.HeldTo(ctx)...)
	slices.Sort(ask)
	return s.mintPAT(ctx, userID, name, "", &expires, slices.Compact(ask), toolset)
}

// MintComputerPAT mints the token a paired computer's providers connect to MCP with, replacing its active one.
func (s *Service) MintComputerPAT(ctx context.Context, userID, computerID, computerName string) (string, *PersonalAccessToken, error) {
	computerID = strings.TrimSpace(computerID)
	if computerID == "" {
		return "", nil, fmt.Errorf("%w: computer id is required", apperrs.ErrInvalid)
	}
	// The replacement keeps the newest token's ask-first tools, a revoked one's too, so neither setting the computer up
	// again nor revoking its token first lifts its gate.
	var ask []string
	old, err := s.cfg.PATs.GetNewestForComputer(ctx, userID, computerID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", nil, fmt.Errorf("get token for computer %s: %w", computerID, err)
	}
	if old != nil {
		ask = old.AskTools
	}
	if err := s.RevokeComputerPAT(ctx, userID, computerID); err != nil {
		return "", nil, err
	}
	return s.mintPAT(ctx, userID, "Nexul MCP on "+strings.TrimSpace(computerName), computerID, nil, ask, "")
}

func (s *Service) mintPAT(ctx context.Context, userID, name, computerID string, expires *time.Time, ask []string, toolset mcptool.Toolset) (string, *PersonalAccessToken, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil, fmt.Errorf("%w: token name is required", apperrs.ErrInvalid)
	}
	if _, err := s.cfg.Users.GetUserByID(ctx, userID); err != nil {
		return "", nil, fmt.Errorf("get user %s: %w", userID, err)
	}
	raw, err := newToken(patPrefix)
	if err != nil {
		return "", nil, err
	}
	pat := &PersonalAccessToken{
		ID:         newUserID(),
		UserID:     userID,
		Name:       name,
		Prefix:     raw[len(raw)-6:],
		CreatedAt:  s.cfg.Now(),
		ComputerID: computerID,
		TokenHash:  hashToken(raw),
		ExpiresAt:  expires,
		AskTools:   ask,
		Toolset:    toolset,
	}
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
	tokens, err := s.cfg.PATs.ListByUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("list pats: %w", err)
	}
	i := slices.IndexFunc(tokens, func(p PersonalAccessToken) bool { return p.ID == id })
	if i < 0 {
		return fmt.Errorf("revoke pat %s: %w", id, apperrs.ErrNotFound)
	}
	return s.cfg.PATs.Revoke(ctx, id, userID, tokenEvent(TopicTokenRevoked, tokens[i]))
}

// RevokeRunPATs revokes every run's own token still active; called at startup, when no run is live, so each one
// outlived the process that would have revoked it at its run's end (ADR 0228).
func (s *Service) RevokeRunPATs(ctx context.Context) (int, error) {
	tokens, err := s.cfg.PATs.ListActiveRun(ctx)
	if err != nil {
		return 0, err
	}
	for i, p := range tokens {
		if err := s.cfg.PATs.Revoke(ctx, p.ID, p.UserID, tokenEvent(TopicTokenRevoked, p)); err != nil {
			return i, fmt.Errorf("revoke run token %s: %w", p.ID, err)
		}
	}
	return len(tokens), nil
}

// ComputerPAT returns the computer's active token, or ErrNotFound when it has none.
func (s *Service) ComputerPAT(ctx context.Context, userID, computerID string) (*PersonalAccessToken, error) {
	return s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
}

// RevokeComputerPAT revokes the computer's active token; a computer without one is already in the wanted state.
func (s *Service) RevokeComputerPAT(ctx context.Context, userID, computerID string) error {
	pat, err := s.cfg.PATs.GetActiveForComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get token for computer %s: %w", computerID, err)
	}
	if err := s.cfg.PATs.Revoke(ctx, pat.ID, userID, tokenEvent(TopicTokenRevoked, *pat)); err != nil {
		return fmt.Errorf("revoke token for computer %s: %w", computerID, err)
	}
	return nil
}

func tokenEvent(topic string, p PersonalAccessToken) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: TokenChangedEvent{
		TokenID: p.ID, UserID: p.UserID, Name: p.Name, ComputerID: p.ComputerID, Toolset: p.Toolset,
	}}
}

// AuthenticatePAT is used instead of Verify when the token carries the dep_ prefix.
func (s *Service) AuthenticatePAT(ctx context.Context, raw string) (*User, error) {
	user, _, _, err := s.authenticatePAT(ctx, raw)
	return user, err
}

func (s *Service) authenticatePAT(ctx context.Context, raw string) (*User, *Session, *PersonalAccessToken, error) {
	pat, err := s.cfg.PATs.GetByHash(ctx, hashToken(raw))
	if err != nil {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if pat.RevokedAt != nil {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if pat.ExpiresAt != nil && !s.cfg.Now().Before(*pat.ExpiresAt) {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	user, err := s.cfg.Users.GetUserByID(ctx, pat.UserID)
	if err != nil {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if !accountIsActive(user.AccountStatus) {
		return nil, nil, nil, apperrs.ErrUnauthorized
	}
	if pat.LastUsedAt == nil || s.cfg.Now().Sub(*pat.LastUsedAt) >= patTouchInterval {
		// Best-effort last-used stamp; a write failure must not reject an otherwise valid request.
		_ = s.cfg.PATs.TouchLastUsed(ctx, pat.ID)
	}
	return user, nil, pat, nil
}

// newToken mints a raw bearer: prefix + 32 bytes of randomness, base64url; sessions and PATs share it.
func newToken(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken derives the stored hash of a raw token; tokens are high-entropy, so a non-keyed hash is safe.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// isPAT reports whether a Bearer token is a PAT rather than a session token; each kind carries its own prefix.
func isPAT(token string) bool {
	return strings.HasPrefix(token, patPrefix)
}
