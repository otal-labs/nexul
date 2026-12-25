package automations

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// secretNamePattern mirrors GitHub Actions' secret naming: an
// identifier every automation can reach as ctx.secrets.NAME.
var secretNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SecretMeta is the safe, value-free view of a workspace secret — the only
// shape any API response ever returns ("write-only after save").
type SecretMeta struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Lost is one sealed under another auth secret, as after a restore without the old one: until it is set again or
	// deleted, no automation of its workspace is handed any.
	Lost bool `json:"lost,omitempty"`
	// Reference is a value that names a secret in a secrets manager; one that is lost is none, as far as anyone can tell.
	Reference bool `json:"-"`
}

// SecretsRepo is the consumer-side persistence contract for the secrets pool, encrypted at rest (platform/crypto).
type SecretsRepo interface {
	Set(ctx context.Context, workspaceID, name, value string, now time.Time, events ...eventbus.OutboxEvent) error
	Delete(ctx context.Context, workspaceID, name string, events ...eventbus.OutboxEvent) error
	List(ctx context.Context, workspaceID string) ([]SecretMeta, error)
	// All returns workspaceID's secrets decrypted as name->value, for the delivery layer only, never an HTTP response.
	All(ctx context.Context, workspaceID string) (map[string]string, error)
}

// SecretsService is the secrets use-case layer (ADR 0047): a shared, GitHub-Actions-style pool, values never read back.
type SecretsService struct {
	repo SecretsRepo
	perm PermissionGate
	now  func() time.Time
}

// NewSecretsService wires the secrets use-cases over the given repo and the
// shared permission gate.
func NewSecretsService(repo SecretsRepo, perm PermissionGate) *SecretsService {
	return &SecretsService{repo: repo, perm: perm, now: time.Now}
}

// Set creates or replaces name's value. There is no partial update — saving
// always overwrites the whole value, matching GitHub Actions secrets.
func (s *SecretsService) Set(ctx context.Context, actorID, workspaceID, name, value string) error {
	if err := s.require(ctx, actorID, workspaceID, permissions.AutomationsWrite); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if !secretNamePattern.MatchString(name) {
		return fmt.Errorf("%w: secret name must match %s", apperrs.ErrInvalid, secretNamePattern.String())
	}
	if value == "" {
		return fmt.Errorf("%w: secret value is required", apperrs.ErrInvalid)
	}
	if err := secretref.Check(name, value); err != nil {
		return err
	}
	if err := s.repo.Set(ctx, workspaceID, name, value, s.now().UTC(), changed(workspaceID, "", actorID)); err != nil {
		return fmt.Errorf("set secret %s: %w", name, err)
	}
	return nil
}

// Delete removes name from the pool. Deleting a name that was never set is
// a no-op rather than an error, matching Automation deletion's shape.
func (s *SecretsService) Delete(ctx context.Context, actorID, workspaceID, name string) error {
	if err := s.require(ctx, actorID, workspaceID, permissions.AutomationsWrite); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w: secret name is required", apperrs.ErrInvalid)
	}
	if err := s.repo.Delete(ctx, workspaceID, name, changed(workspaceID, "", actorID)); err != nil {
		return fmt.Errorf("delete secret %s: %w", name, err)
	}
	return nil
}

// List returns workspaceID's secret names and timestamps — never a value.
func (s *SecretsService) List(ctx context.Context, actorID, workspaceID string) ([]SecretMeta, error) {
	if err := s.require(ctx, actorID, workspaceID, permissions.AutomationsRead); err != nil {
		return nil, err
	}
	return s.Pool(ctx, workspaceID)
}

// AllSecrets returns workspaceID's secrets decrypted as name->value; ungated, an internal call the dial-in host makes.
func (s *SecretsService) AllSecrets(ctx context.Context, workspaceID string) (map[string]string, error) {
	all, err := s.repo.All(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("load secrets: %w", err)
	}
	return all, nil
}

// Pool is List for the server's own reads of an automation, whose callers are checked there.
func (s *SecretsService) Pool(ctx context.Context, workspaceID string) ([]SecretMeta, error) {
	list, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}
	return list, nil
}

// SecretPool says what secrets a workspace has without their values, lost ones too.
type SecretPool interface {
	Pool(ctx context.Context, workspaceID string) ([]SecretMeta, error)
}

// SecretsProvider is the narrow consumer seam the dial-in layer uses to
// build ctx.secrets for a connected automation (ADR 0046).
type SecretsProvider interface {
	// AllSecrets returns workspaceID's plaintext secret name/value pairs.
	AllSecrets(ctx context.Context, workspaceID string) (map[string]string, error)
}

// require refuses an empty workspace, then checks action in it.
func (s *SecretsService) require(ctx context.Context, actorID, workspaceID string, action permissions.Action) error {
	if strings.TrimSpace(workspaceID) == "" {
		return fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	return requirePermission(ctx, s.perm, actorID, workspaceID, action)
}

// NoopSecretsProvider keeps dial-in usable with no secrets pool wired
// (tests, stripped-down composition roots).
type NoopSecretsProvider struct{}

// AllSecrets always returns an empty pool.
func (NoopSecretsProvider) AllSecrets(context.Context, string) (map[string]string, error) {
	return map[string]string{}, nil
}
