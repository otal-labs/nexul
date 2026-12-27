package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// ApprovalStatus is where an approval stands; a pending or approved one past its expiry reads as expired.
type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "pending"
	ApprovalApproved ApprovalStatus = "approved"
	ApprovalDenied   ApprovalStatus = "denied"
	ApprovalUsed     ApprovalStatus = "used"
	ApprovalExpired  ApprovalStatus = "expired"
)

const (
	// approvalWait is how long a call waits for its owner's answer before it fails as expired.
	approvalWait = 30 * time.Minute
	// approvalUseWindow is how long an approved call has to be made again before its approval lapses.
	approvalUseWindow = 10 * time.Minute
	// approvalHold is how long one call is held open waiting, under the shortest tool-call timeout harnesses use.
	approvalHold = 45 * time.Second
	// maxWaitingApprovals caps the calls one token has waiting, so a flood of asks cannot bury a bad one.
	maxWaitingApprovals = 5
	maxDenyReason       = 500
)

// Approval is one gated call waiting on, or answered by, its token's owner (ADR 0236).
type Approval struct {
	ID            string          `json:"id"`
	TokenID       string          `json:"token_id"`
	TokenName     string          `json:"token_name"`
	UserID        string          `json:"user_id"`
	Tool          string          `json:"tool"`
	Arguments     json.RawMessage `json:"arguments"`
	ArgumentsHash string          `json:"-"`
	Status        ApprovalStatus  `json:"status"`
	Reason        string          `json:"reason,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
	DecidedAt     *time.Time      `json:"decided_at,omitempty"`
	UsedAt        *time.Time      `json:"used_at,omitempty"`
}

// at is the approval as it stands at now: a pending or approved one past its expiry has expired.
func (a Approval) at(now time.Time) Approval {
	if (a.Status == ApprovalPending || a.Status == ApprovalApproved) && !now.Before(a.ExpiresAt) {
		a.Status = ApprovalExpired
	}
	return a
}

// SetApprovalHold changes how long a gated call is held open waiting for its answer before it returns as pending.
func (s *Service) SetApprovalHold(d time.Duration) {
	s.hold = d
}

// SetAskableTools names the tools a token may ask before: the MCP tools that change something.
func (s *Service) SetAskableTools(tools []string) {
	s.askable = slices.Sorted(slices.Values(tools))
}

// AskableTools lists the tools a token may ask before, sorted.
func (s *Service) AskableTools() []string {
	return s.askable
}

var errAskToolsOnOwnDevice = fmt.Errorf("%w: change a token's ask-first tools in Nexul's web app, signed in as yourself", apperrs.ErrForbidden)

// SetAskTools replaces the ask-first tools of one of userID's tokens; an empty list lifts the gate. Only a person
// signed in to a device changes it, never a token, which could lift another token's gate.
func (s *Service) SetAskTools(own identity.OwnDevice, userID, tokenID string, tools []string) error {
	ctx := own.Context()
	clean := make([]string, 0, len(tools))
	for _, t := range tools {
		t = strings.TrimSpace(t)
		if !slices.Contains(s.askable, t) {
			return fmt.Errorf("%w: %q is not a tool a token can ask before; the token list names them in askable_tools", apperrs.ErrInvalid, t)
		}
		clean = append(clean, t)
	}
	slices.Sort(clean)
	pat, err := s.ownPAT(ctx, userID, tokenID)
	if err != nil {
		return err
	}
	clean = slices.Compact(clean)
	if err := s.cfg.PATs.SetAskTools(ctx, tokenID, userID, clean, tokenEvent(TopicTokenUpdated, *pat)); err != nil {
		return err
	}
	return s.tightenRuns(ctx, *pat, func(run PersonalAccessToken) error { return s.holdRun(ctx, run, clean, nil) })
}

// Gate lets a call on the request's token through, or holds it on an approval when the token asks before tool: an
// approved, unused approval of exactly this call lets it run once; anything else returns an error and it does not run.
func (s *Service) Gate(ctx context.Context, tool string, mintsCredential bool, args json.RawMessage) error {
	pat := tokenFromCtx(ctx)
	if pat == nil || len(pat.AskTools) == 0 {
		return nil
	}
	if mintsCredential || refusedFor(tool, args) {
		return fmt.Errorf("%w: a token that asks before some calls cannot create credentials, hand out a sign-in, or send the instance's mail or audit log elsewhere; do this in Nexul's web app", apperrs.ErrForbidden)
	}
	if !asksBefore(pat.AskTools, tool, args) {
		return nil
	}
	if s.cfg.Approvals == nil {
		return errors.New("approvals are not wired")
	}
	canonical, hash, err := canonicalArguments(args)
	if err != nil {
		return err
	}
	now := s.cfg.Now()
	used, err := s.cfg.Approvals.Use(ctx, pat.ID, tool, hash, now)
	if err != nil || used {
		return err
	}
	reason, denied, err := s.cfg.Approvals.TakeDenied(ctx, pat.ID, tool, hash, now)
	if err != nil {
		return err
	}
	if denied {
		return deniedError(tool, reason)
	}
	asked := Approval{
		ID: ids.New(), TokenID: pat.ID, TokenName: pat.Name, UserID: pat.UserID, Tool: tool, Arguments: shownArguments(canonical),
		ArgumentsHash: hash, Status: ApprovalPending, CreatedAt: now, ExpiresAt: now.Add(approvalWait),
	}
	open, result, err := s.cfg.Approvals.Ask(ctx, asked, now, maxWaitingApprovals, func(first bool) eventbus.OutboxEvent {
		return approvalRequested(asked, first)
	})
	if err != nil {
		return err
	}
	switch result {
	case AskExpired:
		return fmt.Errorf("%w: %s was not approved within %s, so it did not run; call it again to ask anew", apperrs.ErrConflict, tool, approvalWait)
	case AskFull:
		return fmt.Errorf("%w: %s did not run; this token already has %d calls waiting for approval, so it asks for no more until one is answered or expires",
			apperrs.ErrConflict, tool, maxWaitingApprovals)
	}
	return s.await(ctx, open)
}

// await holds the call until its approval is answered, the hold runs out, or the caller goes away; only an approval
// this call itself marks used lets it run.
func (s *Service) await(ctx context.Context, a *Approval) error {
	hold := time.NewTimer(s.hold)
	defer hold.Stop()
	for {
		woken := s.decided.Next()
		cur, err := s.cfg.Approvals.Get(ctx, a.ID)
		if err != nil {
			return err
		}
		now := s.cfg.Now()
		switch cur.at(now).Status {
		case ApprovalApproved:
			used, err := s.cfg.Approvals.Use(ctx, cur.TokenID, cur.Tool, cur.ArgumentsHash, now)
			if err != nil || used {
				return err
			}
			return fmt.Errorf("%w: another identical call used approval %s first, so this one did not run; call it again to ask anew", apperrs.ErrConflict, cur.ID)
		case ApprovalUsed:
			return fmt.Errorf("%w: another identical call used approval %s first, so this one did not run; call it again to ask anew", apperrs.ErrConflict, cur.ID)
		case ApprovalDenied:
			// Told here, so the next identical call asks anew instead of hearing the same denial.
			if _, _, err := s.cfg.Approvals.TakeDenied(ctx, cur.TokenID, cur.Tool, cur.ArgumentsHash, now); err != nil {
				return err
			}
			return deniedError(cur.Tool, cur.Reason)
		case ApprovalExpired:
			return fmt.Errorf("%w: %s was not approved within %s, so it did not run; call it again to ask anew", apperrs.ErrConflict, cur.Tool, approvalWait)
		}
		select {
		case <-woken:
		case <-hold.C:
			return waiting(cur)
		case <-ctx.Done():
			return waiting(cur)
		}
	}
}

func deniedError(tool, reason string) error {
	if reason != "" {
		reason = ": " + reason
	}
	return fmt.Errorf("%w: the token's owner denied %s%s, so it did not run; calling it again asks anew", apperrs.ErrForbidden, tool, reason)
}

// waiting is the answer to a call whose hold ran out: it did not run, and calling again waits on the same approval.
func waiting(a *Approval) error {
	return fmt.Errorf("%w: %s did not run; it waits for approval %s from the token's owner in Nexul until %s. Call it again with the same arguments to keep waiting",
		apperrs.ErrConflict, a.Tool, a.ID, a.ExpiresAt.UTC().Format(time.RFC3339))
}

// shownArguments is what an approval keeps and its card shows: the arguments as sent, but the values under set_secrets
// and an import's credential masked, since those are written once and never read back. The hash still covers them.
func shownArguments(canonical json.RawMessage) json.RawMessage {
	var args map[string]json.RawMessage
	if json.Unmarshal(canonical, &args) != nil || args[redact.SetSecretsField] == nil && args[credentialField] == nil {
		return canonical
	}
	hidden, _ := json.Marshal(redact.Masked) //nolint:errcheck // marshalling a string cannot fail
	var values map[string]json.RawMessage
	if json.Unmarshal(args[redact.SetSecretsField], &values) == nil {
		for name := range values {
			values[name] = hidden
		}
		args[redact.SetSecretsField], _ = json.Marshal(values) //nolint:errcheck // marshalling strings cannot fail
	}
	if args[credentialField] != nil {
		args[credentialField] = hidden
	}
	out, err := json.Marshal(args)
	if err != nil {
		return canonical
	}
	return out
}

// credentialField is import_run's argument that holds another tool's key.
const credentialField = "credential"

// canonicalArguments is the call's arguments with keys sorted and whitespace dropped, and their hash, so the same call
// matches its approval however a client spells it.
func canonicalArguments(args json.RawMessage) (json.RawMessage, string, error) {
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, "", fmt.Errorf("%w: the arguments are not JSON", apperrs.ErrInvalid)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, "", fmt.Errorf("encode arguments: %w", err)
	}
	sum := sha256.Sum256(out)
	return out, hex.EncodeToString(sum[:]), nil
}

// DenyWaitingApprovals denies every call of one of the caller's tokens still waiting, for an owner whose real asks a
// flood keeps out; revoking the token stops the flood itself.
func (s *Service) DenyWaitingApprovals(own identity.OwnDevice, tokenID, reason string) (int, error) {
	ctx := own.Context()
	user, err := s.decider(ctx)
	if err != nil {
		return 0, err
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxDenyReason {
		return 0, fmt.Errorf("%w: a reason is at most %d characters", apperrs.ErrInvalid, maxDenyReason)
	}
	if s.cfg.Approvals == nil {
		return 0, nil
	}
	return s.denyWaiting(ctx, tokenID, user.ID, reason)
}

// denyWaiting denies tokenID's calls still waiting and wakes the ones held, so each answers its caller now.
func (s *Service) denyWaiting(ctx context.Context, tokenID, userID, reason string) (int, error) {
	n, err := s.cfg.Approvals.DenyWaiting(ctx, tokenID, userID, reason, s.cfg.Now(), func(a Approval) eventbus.OutboxEvent {
		return approvalEvent(TopicApprovalDecided, a)
	})
	if err != nil {
		return 0, err
	}
	s.decided.Notify()
	return n, nil
}

var errDecideOnOwnDevice = fmt.Errorf("%w: approve or deny in Nexul's web or phone app, signed in as yourself", apperrs.ErrForbidden)

// decider is the person deciding, whom the proof their use-case took says is signed in to a device as themselves.
func (s *Service) decider(ctx context.Context) (*User, error) {
	user := UserFromCtx(ctx)
	if user == nil {
		return nil, errDecideOnOwnDevice
	}
	return user, nil
}

// DecideApproval approves or denies one of the caller's waiting approvals. Only a person signed in to a device as
// themselves decides: never a token, which is what a gated run holds, nor someone viewing Nexul as them.
func (s *Service) DecideApproval(own identity.OwnDevice, id string, approve bool, reason string) (*Approval, error) {
	ctx := own.Context()
	user, err := s.decider(ctx)
	if err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxDenyReason {
		return nil, fmt.Errorf("%w: a reason is at most %d characters", apperrs.ErrInvalid, maxDenyReason)
	}
	a, err := s.GetApproval(ctx, user.ID, id)
	if err != nil {
		return nil, err
	}
	now := s.cfg.Now()
	decided := *a
	decided.Status, decided.Reason = ApprovalDenied, reason
	useBy := now
	if approve {
		decided.Status, useBy = ApprovalApproved, now.Add(approvalUseWindow)
	}
	ok, err := s.cfg.Approvals.Decide(ctx, id, user.ID, decided.Status, reason, now, useBy, approvalEvent(TopicApprovalDecided, decided))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: approval %s is already %s", apperrs.ErrConflict, id, a.at(now).Status)
	}
	s.decided.Notify()
	return s.GetApproval(ctx, user.ID, id)
}

// GetApproval returns one of userID's approvals as it stands now; anyone else's is not found.
func (s *Service) GetApproval(ctx context.Context, userID, id string) (*Approval, error) {
	if s.cfg.Approvals == nil {
		return nil, fmt.Errorf("approval %s: %w", id, apperrs.ErrNotFound)
	}
	a, err := s.cfg.Approvals.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if a.UserID != userID {
		return nil, fmt.Errorf("approval %s: %w", id, apperrs.ErrNotFound)
	}
	cur := a.at(s.cfg.Now())
	return &cur, nil
}

// ListApprovals pages userID's approvals newest first, of one token when tokenID is set; waitingOnly keeps the ones still
// waiting for an answer.
func (s *Service) ListApprovals(ctx context.Context, userID, tokenID string, waitingOnly bool, w paging.Window) ([]Approval, int, error) {
	if s.cfg.Approvals == nil {
		return []Approval{}, 0, nil
	}
	now := s.cfg.Now()
	items, total, err := s.cfg.Approvals.List(ctx, userID, tokenID, waitingOnly, now, w.Clamped())
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i] = items[i].at(now)
	}
	return items, total, nil
}
