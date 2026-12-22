package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// A project's address turned on before a restart was never minted in this process, so reading it is what teaches the masker.
func TestEmailRepo_AProjectsAddressReadBackIsMaskedInTrails(t *testing.T) {
	t.Parallel()
	repo, token := newTestStore(t).Email, "h5wd3n8rtq2yv6ka"
	require.NoError(t, repo.SetProjectToken(t.Context(), "project-general", token, "u-alice", time.Unix(1, 0), eventbus.OutboxEvent{ID: "e-1", Topic: "project.mail_address_changed"}))
	read, err := repo.ProjectToken(t.Context(), "project-general")
	require.NoError(t, err)
	require.Equal(t, token, read)
	out, _ := redact.Secrets(`{"mail_address":"tickets+` + token + `@example.com"}`)
	assert.NotContains(t, out, token)
}
