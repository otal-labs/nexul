package backups

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// The bubble's clock moves only while a call sleeps between tries, so an unmoved clock is a call that never retried.
func TestDialS3_ARefusedAddress_IsTriedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, err := dialS3(Settings{Endpoint: "https://169.254.0.1", Region: "x", Bucket: "acme-backups", AccessKeyID: "a", SecretAccessKey: "b"})
		require.NoError(t, err)
		start := time.Now()

		_, err = b.List(t.Context())

		require.ErrorIs(t, err, netguard.ErrRefused)
		assert.Zero(t, time.Since(start))
	})
}
