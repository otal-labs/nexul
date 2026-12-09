package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil"
)

// settingsReads counts the statements that read the audit stream's setting.
func settingsReads(st *testutil.Statements) int {
	n := 0
	for _, q := range st.Texts() {
		if strings.Contains(q, "FROM audit_settings") {
			n++
		}
	}
	return n
}

func TestStatements_AuditedWritesReadTheStreamSettingOnceUntilItChanges(t *testing.T) {
	t.Parallel()
	db, st := countedDB(t)
	_, store := wiredOver(t, db)
	ctx := context.Background()
	write := func(i int) {
		require.NoError(t, store.Audit.Append(ctx, integrations.AuditEntry{ID: "audit-" + string(rune('a'+i)), ActorType: "user", ActorID: "u-alice",
			Action: "PATCH /api/tickets/t1", CreatedAt: time.Now()}))
	}

	st.Reset()
	for i := range 10 {
		write(i)
	}
	assert.Equal(t, 1, settingsReads(st), "ten audited writes read the setting once")

	require.NoError(t, store.AuditSettings.Set(ctx, auditlog.Settings{RetentionDays: 90, UpdatedAt: time.Now()}))
	st.Reset()
	write(10)
	write(11)
	assert.Equal(t, 1, settingsReads(st), "a saved setting is read again by the next write only")
}
