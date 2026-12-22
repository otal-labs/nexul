package integrations_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// A change is made by the time its caller hangs up or its handler breaks, so the row is written either way (ADR 0138).
func TestAudit_ACallThatEndsBadlyAfterItsChange_StillHasItsRow(t *testing.T) {
	alice := func(context.Context) integrations.AuditActor {
		return integrations.AuditActor{Type: "user", ID: "u-alice"}
	}
	patch := func(ctx context.Context, svc *integrations.Service, handler http.HandlerFunc) {
		req := httptest.NewRequestWithContext(ctx, http.MethodPatch, "/api/tickets/t1", nil)
		svc.AuditLog(alice, handler).ServeHTTP(httptest.NewRecorder(), req)
	}
	tests := []struct {
		name, action string
		call         func(ctx context.Context, svc *integrations.Service, hangUp context.CancelFunc)
	}{
		{"the client of a request hangs up", "PATCH /api/tickets/t1", func(ctx context.Context, svc *integrations.Service, hangUp context.CancelFunc) {
			patch(ctx, svc, func(http.ResponseWriter, *http.Request) { hangUp() })
		}},
		{"a request's handler panics", "PATCH /api/tickets/t1", func(ctx context.Context, svc *integrations.Service, _ context.CancelFunc) {
			assert.Panics(t, func() { patch(ctx, svc, func(http.ResponseWriter, *http.Request) { panic("bug") }) })
		}},
		{"the client of a tool call hangs up", "mcp ticket_update", func(ctx context.Context, svc *integrations.Service, hangUp context.CancelFunc) {
			hangUp()
			svc.AuditTool(alice)(ctx, "ticket_update")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
			svc := integrations.NewService(integrations.Config{Audit: store.Audit, Now: time.Now})
			ctx, hangUp := context.WithCancel(t.Context())
			defer hangUp()

			tt.call(ctx, svc, hangUp)

			rows, err := store.Audit.List(t.Context(), 10)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, tt.action, rows[0].Action)
		})
	}
}
