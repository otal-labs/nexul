package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// pairingMCPTokens adapts auth's per-computer personal access tokens to pairing's MCPTokens seam (ADR 0017).
type pairingMCPTokens struct {
	auth *auth.Service
}

func (a pairingMCPTokens) MintComputerToken(ctx context.Context, userID, computerID, computerName string) (string, *pairing.MCPToken, error) {
	raw, pat, err := a.auth.MintComputerPAT(ctx, userID, computerID, computerName)
	if err != nil {
		return "", nil, err
	}
	return raw, toMCPToken(pat), nil
}

func (a pairingMCPTokens) ComputerToken(ctx context.Context, userID, computerID string) (*pairing.MCPToken, error) {
	pat, err := a.auth.ComputerPAT(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return toMCPToken(pat), nil
}

func (a pairingMCPTokens) RevokeComputerToken(ctx context.Context, userID, computerID string) error {
	return a.auth.RevokeComputerPAT(ctx, userID, computerID)
}

func toMCPToken(p *auth.PersonalAccessToken) *pairing.MCPToken {
	return &pairing.MCPToken{ID: p.ID, Name: p.Name, Prefix: p.Prefix, CreatedAt: p.CreatedAt, LastUsedAt: p.LastUsedAt}
}

// MintRunToken is pairing's seam for the token a run reaches Nexul with (ADR 0210, ADR 0228).
func (a pairingMCPTokens) MintRunToken(ctx context.Context, userID, name, computerID string, expires time.Time, toolset mcptool.Toolset) (string, string, error) {
	raw, pat, err := a.auth.MintRunPAT(ctx, userID, name, computerID, expires, toolset)
	if err != nil {
		return "", "", err
	}
	return raw, pat.ID, nil
}

// MintOwnRunToken is pairing's seam for the token of a play run on its starter's own computer (ADR 0606).
func (a pairingMCPTokens) MintOwnRunToken(ctx context.Context, userID, name, computerID string, expires time.Time) (string, string, error) {
	raw, pat, err := a.auth.MintOwnRunPAT(ctx, userID, name, computerID, expires)
	if err != nil {
		return "", "", err
	}
	return raw, pat.ID, nil
}

func (a pairingMCPTokens) LiveRunTokens(ctx context.Context) ([]pairing.LiveRunToken, error) {
	pats, err := a.auth.LiveRunPATs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]pairing.LiveRunToken, 0, len(pats))
	for _, p := range pats {
		out = append(out, pairing.LiveRunToken{ID: p.ID, UserID: p.UserID, ComputerID: p.RunComputerID, TrailID: p.RunTrailID})
	}
	return out, nil
}

// RevokeRunToken is pairing's seam for ending that token.
func (a pairingMCPTokens) RevokeRunToken(ctx context.Context, userID, id string) error {
	return a.auth.RevokePAT(ctx, userID, id)
}

// trailReader reads one play run.
type trailReader interface {
	GetTrail(ctx context.Context, id string) (*plays.Trail, error)
}

// endRunTokens ends an ended run's own tokens; one going again by the time its end is heard keeps them (ADR 0606).
func endRunTokens(p *pairing.Service, trails trailReader) func(ctx context.Context, evt eventbus.Event) error {
	return func(ctx context.Context, evt eventbus.Event) error {
		var ended plays.RunFinishedEvent
		if err := json.Unmarshal(evt.Payload, &ended); err != nil {
			return fmt.Errorf("decode %s: %w", evt.Topic, err)
		}
		t, err := trails.GetTrail(ctx, ended.TrailID)
		if errors.Is(err, apperrs.ErrNotFound) {
			return p.EndRunTokens(ctx, ended.TrailID, "")
		}
		if err != nil || t.State.Active() {
			return err
		}
		return p.EndRunTokens(ctx, ended.TrailID, t.ComputerID)
	}
}
