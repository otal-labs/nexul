package deploy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// CredentialVariable is the variable a stack's containers read its Nexul token from (ADR 0520).
	CredentialVariable = "NEXUL_STACK_TOKEN"
	credentialPrefix   = "nxst_"
	// credentialTouchInterval bounds the last-used writes, as a personal token's are.
	credentialTouchInterval = 5 * time.Minute
)

// credentialValue finds a token in what a container printed: the server keeps only its hash, so no value to look for.
var credentialValue = regexp.MustCompile(credentialPrefix + `[A-Za-z0-9_-]{43}`)

// hideCredential takes a stack's token out of its container's output, as the stack's env values are.
func hideCredential(text string) string { return credentialValue.ReplaceAllString(text, "***") }

// credentialRights is all a stack's token can ever be given: its routes are in credentialRoutes.
var credentialRights = []permissions.Action{
	permissions.TicketsRead, permissions.TicketsWrite, permissions.DocsRead, permissions.DocsThread, permissions.ChannelsPost,
}

// Credential is a stack's own access to Nexul: what the token of each deploy may do in the stack's project, never more
// than GrantedBy may.
type Credential struct {
	StackID   string
	ProjectID string
	GrantedBy string
	// GrantedByLogin is GrantedBy's login, filled by a read.
	GrantedByLogin string
	// GiverClosed is GrantedBy's account not being active, while which every token is refused; filled by a read.
	GiverClosed bool
	Rights      []permissions.Action
	// ConversationID is the one channel channels:post reaches.
	ConversationID string
	UpdatedAt      time.Time
}

// CredentialToken is one live token of a stack, never its value.
type CredentialToken struct {
	ID         string     `json:"id"`
	DeployID   string     `json:"deploy_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// CredentialUse is a live token as a request presents it.
type CredentialUse struct {
	Credential
	TokenID     string
	StackName   string
	WorkspaceID string
	LastUsedAt  *time.Time
}

// CredentialView is what a stack's page and stack_get show of its Nexul access.
type CredentialView struct {
	Enabled bool `json:"enabled"`
	// Variable is the environment variable its containers read the token from.
	Variable       string               `json:"variable"`
	Rights         []permissions.Action `json:"rights"`
	ConversationID string               `json:"conversation_id,omitempty"`
	GrantedBy      string               `json:"granted_by,omitempty"`
	// GiverClosed is that GrantedBy's account is disabled or removed, so the tokens are refused until someone else gives the access.
	GiverClosed bool       `json:"giver_closed,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	// Tokens are the live ones, newest first: none before the next deploy, two while one swaps containers.
	Tokens []CredentialToken `json:"tokens"`
	// DeploysHidden is that the reader may not read the stack's deploys, so no token names its own.
	DeploysHidden bool `json:"deploys_hidden,omitempty"`
}

// CredentialInput is what a person gives a stack.
type CredentialInput struct {
	Rights         []permissions.Action `json:"rights"`
	ConversationID string               `json:"conversation_id"`
}

// CredentialRepo stores stacks' credentials and their tokens' hashes. A deploy's end settles its stack's tokens in
// Repo.UpdateStatus, and a move to another project drops the credential in StackRepo.Update.
type CredentialRepo interface {
	Get(ctx context.Context, stackID string) (*Credential, error)
	Tokens(ctx context.Context, stackID string) ([]CredentialToken, error)
	// Save is ErrConflict when the stack is not, or no longer, a base stack of the credential's project.
	Save(ctx context.Context, c *Credential, evts ...eventbus.OutboxEvent) error
	// Delete ends every token of the stack with its credential.
	Delete(ctx context.Context, stackID string, evts ...eventbus.OutboxEvent) error
	// Mint stores a deploy's token in place of an earlier one of the same deploy; false when the deploy gets none.
	Mint(ctx context.Context, deployID, tokenID, hash string, at time.Time) (bool, error)
	ByHash(ctx context.Context, hash string) (*CredentialUse, error)
	Touch(ctx context.Context, tokenID string, at time.Time) error
	// CountWrite counts one write of the stack on at's day in UTC; false, counting nothing, when it has had most already.
	CountWrite(ctx context.Context, stackID string, at time.Time, most int) (bool, error)
}

// SetCredentials wires the credential store; unset, no stack has access to Nexul.
func (s *Service) SetCredentials(r CredentialRepo) { s.credentials = r }

var errCredentialOnOwnDevice = fmt.Errorf("%w: give a stack access to Nexul in the web app, signed in as yourself", apperrs.ErrForbidden)

// CredentialOf is a stack's access to Nexul for someone who reads the stack.
func (s *Service) CredentialOf(ctx context.Context, stackID string) (*CredentialView, error) {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("nexul access of stack %s: %w", stackID, err)
	}
	return s.credentialView(ctx, stack)
}

func (s *Service) credentialView(ctx context.Context, stack *Stack) (*CredentialView, error) {
	off := &CredentialView{Variable: CredentialVariable, Rights: []permissions.Action{}, Tokens: []CredentialToken{}}
	if s.credentials == nil {
		return off, nil
	}
	c, err := s.credentials.Get(ctx, stack.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return off, nil
	}
	if err != nil {
		return nil, err
	}
	tokens, err := s.credentials.Tokens(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	reads, err := s.readsDeploys(ctx, stack)
	if err != nil {
		return nil, err
	}
	for i := range tokens {
		if !reads {
			tokens[i].DeployID = ""
		}
	}
	return &CredentialView{Enabled: true, Variable: CredentialVariable, Rights: c.Rights, ConversationID: c.ConversationID,
		GrantedBy: c.GrantedByLogin, GiverClosed: c.GiverClosed, UpdatedAt: &c.UpdatedAt, Tokens: tokens, DeploysHidden: !reads}, nil
}

// SaveCredential gives a stack rights in its own project, or changes them, for the person on own: they need stacks:write
// on it and every right they give, and a token already out follows the change at once.
func (s *Service) SaveCredential(own identity.OwnDevice, stackID string, in CredentialInput) (*CredentialView, error) {
	ctx := own.Context()
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("nexul access of stack %s: %w", stackID, err)
	}
	if s.credentials == nil {
		return nil, fmt.Errorf("%w: stack access to Nexul is not available on this server", apperrs.ErrInvalid)
	}
	if err := credentialRefusal(stack); err != nil {
		return nil, err
	}
	rights, err := s.givenRights(ctx, stack, &in)
	if err != nil {
		return nil, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	c := &Credential{StackID: stack.ID, ProjectID: stack.ProjectID, GrantedBy: actor.ID, Rights: rights,
		ConversationID: in.ConversationID, UpdatedAt: s.now().UTC()}
	if err := s.credentials.Save(ctx, c, credentialChanged(stack)); err != nil {
		return nil, fmt.Errorf("give stack %s access to Nexul: %w", stack.Name, err)
	}
	return s.credentialView(ctx, stack)
}

// credentialRefusal is why stack can't have a token of its own, whoever asks.
func credentialRefusal(stack *Stack) error {
	if stack.ProjectID == "" {
		return fmt.Errorf("%w: only a stack in a project can have access to Nexul, since its token reaches that project alone", apperrs.ErrInvalid)
	}
	if stack.DerivedFrom != "" {
		return fmt.Errorf("%w: a branch copy never gets a Nexul token, since it runs code nobody has merged", apperrs.ErrInvalid)
	}
	if stack.ComposeFile != "" {
		return fmt.Errorf("%w: a stack made from a template runs an image that reads no Nexul token", apperrs.ErrInvalid)
	}
	if _, taken := stack.Env[CredentialVariable]; taken {
		return fmt.Errorf("%w: the stack already sets %s itself; remove that variable first", apperrs.ErrConflict, CredentialVariable)
	}
	return nil
}

// givenRights is in's rights in credentialRights' order, each one the caller holds in the stack's project themselves.
func (s *Service) givenRights(ctx context.Context, stack *Stack, in *CredentialInput) ([]permissions.Action, error) {
	in.ConversationID = strings.TrimSpace(in.ConversationID)
	if len(in.Rights) == 0 {
		return nil, fmt.Errorf("%w: choose at least one thing the stack may do", apperrs.ErrInvalid)
	}
	for _, r := range in.Rights {
		if !slices.Contains(credentialRights, r) {
			return nil, fmt.Errorf("%w: a stack can't be given %q", apperrs.ErrInvalid, r)
		}
		if r == permissions.ChannelsPost {
			continue
		}
		if err := s.requireIn(ctx, stack.ProjectID, r); err != nil {
			if permissions.Refused(err) {
				return nil, fmt.Errorf("%w: you can't give a stack %s, which you don't have in its project yourself", apperrs.ErrForbidden, r)
			}
			return nil, err
		}
	}
	if err := s.checkCredentialChannel(ctx, stack, in); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(credentialRights), func(r permissions.Action) bool { return !slices.Contains(in.Rights, r) }), nil
}

// checkCredentialChannel holds channels:post to one channel of the stack's workspace the caller may post in, as a crash
// notice's is held.
func (s *Service) checkCredentialChannel(ctx context.Context, stack *Stack, in *CredentialInput) error {
	if !slices.Contains(in.Rights, permissions.ChannelsPost) {
		in.ConversationID = ""
		return nil
	}
	if in.ConversationID == "" {
		return fmt.Errorf("%w: choose the channel the stack posts in", apperrs.ErrInvalid)
	}
	if s.notices == nil || s.projects == nil {
		return fmt.Errorf("%w: posting in a channel is not available on this server", apperrs.ErrInvalid)
	}
	workspaceID, err := s.projects.WorkspaceOf(ctx, stack.ProjectID)
	if err != nil {
		return fmt.Errorf("find workspace of project %s: %w", stack.ProjectID, err)
	}
	return s.notices.Check(ctx, workspaceID, in.ConversationID, "")
}

// DropCredential switches a stack's access off and ends its tokens at once. Taking a right away is no person's decision
// to keep, so anyone who may change the stack does it, an agent included.
func (s *Service) DropCredential(ctx context.Context, stackID string) error {
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return fmt.Errorf("nexul access of stack %s: %w", stackID, err)
	}
	if s.credentials == nil {
		return nil
	}
	if err := s.credentials.Delete(ctx, stack.ID, credentialChanged(stack)); err != nil {
		return fmt.Errorf("end nexul access of stack %s: %w", stack.Name, err)
	}
	return nil
}

func credentialChanged(stack *Stack) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStackUpdated, Payload: newStackEvent(*stack, nil)}
}

// checkCredentialVariable refuses a variable that would take the name of the token the stack is handed.
func (s *Service) checkCredentialVariable(ctx context.Context, stack *Stack) error {
	if _, taken := stack.Env[CredentialVariable]; !taken || s.credentials == nil {
		return nil
	}
	_, err := s.credentials.Get(ctx, stack.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %s holds the token Nexul gives this stack; switch its Nexul access off first or use another name", apperrs.ErrConflict, CredentialVariable)
}

// MintCredential makes a deploy's token as it goes to the runner, by the variable its containers read it from; none for
// a stack without access. It is stored as a hash alone and works from now on, beside the serving deploy's, until one of
// the two deploys ends it.
func (s *Service) MintCredential(ctx context.Context, deployID string) (map[string]string, error) {
	if s.credentials == nil {
		return nil, nil
	}
	env, err := s.EnvOf(ctx, deployID)
	if err != nil {
		return nil, err
	}
	if _, taken := env[CredentialVariable]; taken {
		return nil, nil
	}
	raw := credentialPrefix + crypto.RandomToken(32)
	redact.Learn(raw)
	minted, err := s.credentials.Mint(ctx, deployID, ids.New(), crypto.Digest(raw), s.now().UTC())
	if err != nil {
		return nil, fmt.Errorf("mint the nexul token of deploy %s: %w", deployID, err)
	}
	if !minted {
		return nil, nil
	}
	return map[string]string{CredentialVariable: raw}, nil
}

// useCredential resolves a presented token, stamping its use at most once in credentialTouchInterval.
func (s *Service) useCredential(ctx context.Context, raw string) (*CredentialUse, error) {
	if s.credentials == nil {
		return nil, apperrs.ErrUnauthorized
	}
	use, err := s.credentials.ByHash(ctx, crypto.Digest(raw))
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, apperrs.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	if use.LastUsedAt == nil || now.Sub(*use.LastUsedAt) >= credentialTouchInterval {
		//nolint:errcheck // a last-used stamp that is lost must not refuse a good token
		_ = s.credentials.Touch(ctx, use.TokenID, now)
	}
	return use, nil
}
