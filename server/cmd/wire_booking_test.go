package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// After a restore without the old auth-secret file the check reads as not connected, which must not open the page to bots.
func TestBookingBotCheck_ALostCredentialRefuses_AndOneNeverSetAsksNothing(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	check := func(key string) bookingBotCheck {
		return bookingBotCheck{svc: connectors.NewService(connectors.Config{Registry: connectors.Registry(), Store: storage.New(db, []byte(key)).Connectors})}
	}
	const before, after = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
	require.NoError(t, check(after).Verify(t.Context(), ""))

	require.NoError(t, storage.New(db, []byte(before)).Connectors.SaveCredentials(t.Context(),
		connectors.Credentials{ConnectorID: turnstileConnector, ManualFields: map[string]string{"site_key": "acme-site", "secret_key": "acme-secret"}}))
	err := check(after).Verify(t.Context(), "")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "takes no bookings")
}
