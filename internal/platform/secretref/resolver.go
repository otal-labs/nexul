package secretref

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The typed failures a resolver reports for one reference; a vault the token cannot reach is ErrNoAccess.
var (
	ErrNotFound     = errors.New("secret not found")
	ErrFieldMissing = errors.New("field missing")
	ErrNoAccess     = errors.New("no access")
	ErrUnreachable  = errors.New("secrets manager unreachable")
	// ErrTokenRejected means the process's token for the manager was refused, so nothing it holds resolves.
	ErrTokenRejected = errors.New("secrets manager token rejected")
	// ErrFailed is any other failure for one reference.
	ErrFailed = errors.New("secret could not be resolved")
	// ErrNoResolver means no manager is configured for a reference's scheme.
	ErrNoResolver = errors.New("no resolver for scheme")
)

// Result is one reference's outcome: a value or an error, never both. Its Err never carries the value.
type Result struct {
	Value string
	Err   error
}

// Resolver resolves references of one manager's scheme in a single batch.
type Resolver interface {
	// Scheme is the Ref.Scheme it serves, without "://".
	Scheme() string
	// ResolveAll returns one Result per ref, in order. The error is for the call as a whole.
	ResolveAll(ctx context.Context, refs []string) ([]Result, error)
}

// Reason is the plain words for one failure of a manager's reference; it never carries the error's own text, which
// could name a reference.
func Reason(manager string, err error) string {
	switch {
	case errors.Is(err, ErrFieldMissing):
		return "field not found"
	case errors.Is(err, ErrNotFound):
		return "not found"
	case errors.Is(err, ErrNoAccess):
		return "no access"
	case errors.Is(err, ErrUnreachable):
		return manager + " unreachable"
	case errors.Is(err, ErrTokenRejected):
		return manager + " token rejected"
	}
	return "could not be resolved"
}

// Registry picks a resolver by a reference's scheme.
type Registry map[string]Resolver

// NewRegistry indexes resolvers by their scheme.
func NewRegistry(resolvers ...Resolver) Registry {
	r := make(Registry, len(resolvers))
	for _, res := range resolvers {
		r[res.Scheme()] = res
	}
	return r
}

// For returns the resolver for a well-formed reference, or ErrNoResolver. The value never appears in the error.
func (r Registry) For(value string) (Resolver, error) {
	kind, ref := Parse(value)
	if kind != Reference {
		return nil, fmt.Errorf("%w: not a secret reference", ErrNoResolver)
	}
	res, ok := r[ref.Scheme]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrNoResolver, ref.Scheme)
	}
	return res, nil
}

// ReadForSave is the secret a stored value stands for as it is being saved: a reference is read from its manager now, and
// one that does not resolve is refused, naming only why. what names the setting; a nil manager takes the value as it is.
func ReadForSave(ctx context.Context, manager interface {
	Read(ctx context.Context, stored string) (string, error)
}, what, stored string) (string, error) {
	kind, ref := Parse(stored)
	if manager == nil || kind != Reference {
		return stored, nil
	}
	v, err := manager.Read(ctx, stored)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %s", apperrs.ErrInvalid, what, Reason(ManagerName(ref.Scheme), err))
	}
	return v, nil
}
