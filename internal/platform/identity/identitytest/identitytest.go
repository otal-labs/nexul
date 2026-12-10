// Package identitytest makes the proofs a test hands a use-case, from the same contexts its requests would carry.
package identitytest

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

// OwnDevice is ctx's person on their own device; it panics for any other caller, whose refusal is the adapter's to test.
func OwnDevice(ctx context.Context) identity.OwnDevice {
	own, ok := identity.OwnDeviceFrom(ctx)
	if !ok {
		panic("identitytest: ctx is not a person on their own device")
	}
	return own
}
