package dns

import (
	"context"
	"errors"
)

// ErrCloudflareNotConnected marks an instance with no Cloudflare connection, so no DNS, tunnel, or Access call can work.
var ErrCloudflareNotConnected = errors.New("cloudflare is not connected")

// ErrZeroTrustDisabled marks a Cloudflare account that has no Zero Trust organization yet, so no Access call can work.
var ErrZeroTrustDisabled = errors.New("zero trust is not enabled on the cloudflare account")

// ServiceToken is the Cloudflare Access service token a release that tunnelled computers left, kept until it is deleted.
type ServiceToken struct{ ID string }

// AccessProvider removes what computer tunnels left at Cloudflare Access (ADR 0062, retired by ADR 0146); errors map to the
// platform sentinels plus ErrZeroTrustDisabled.
type AccessProvider interface {
	// DeleteAccessApp removes the app and its inline policy; deleting an already-absent one is a no-op success.
	DeleteAccessApp(ctx context.Context, appID string) error
	// DeleteServiceToken removes a token; deleting an already-absent one is a no-op success.
	DeleteServiceToken(ctx context.Context, tokenID string) error
}
