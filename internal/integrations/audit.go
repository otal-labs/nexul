package integrations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/auditnote"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// AuditRetention is how long a dedupe record, a published outbox row and a deploy log line are kept, and an audit row
// unless the enterprise setting keeps it longer (ADR 0138, ADR 0190).
const AuditRetention = eventbus.LogRetention

// auditPurgeBatch bounds one retention delete, so the purge never holds the single writer for long.
const auditPurgeBatch = 500

const auditRetentionInterval = 24 * time.Hour

// AuditActor is who a change is recorded under (ADR 0017) and how it came in (ADR 0257).
type AuditActor struct {
	Type, ID, TokenID string
	// Via is session, token, computer, run, grant, setup, automation, integration or webhook.
	Via, ViaComputerID, ViaTrailID string
}

// ActorResolver returns the audit identity of the request ctx carries; an empty ID records nothing.
type ActorResolver func(ctx context.Context) AuditActor

// readOnlyRoutes are the non-GET routes that only read; every other non-GET route changes state (ADR 0138).
var readOnlyRoutes = []string{
	"POST /api/auth/bootstrap/verify",
	"POST /api/auth/passkeys/login/start",
	"POST /api/auth/passkeys/start",
	"POST /api/automation-hosts/self/logs",
	"POST /api/browser-reports",
	"POST /api/connectors/{id}/manual/verify",
	"POST /api/connectors/{id}/private-key/verify",
	"POST /api/dns/tunnels/{tunnelID}/verify",
	"POST /api/dns/verify",
	"POST /api/instance/audit/stream/test",
	"POST /api/instance/backups/settings/verify",
	"POST /api/instance/speech-service/test",
	"POST /api/instance/sso/verify",
	"POST /api/instance/saml/verify",
	"POST /api/invitations/preview",
	"POST /api/logs",
	"POST /api/machines/{id}/discover",
	"POST /api/mentions/resolve",
	"POST /api/repositories/scan",
	"POST /api/tickets/dev-status",
	"POST /api/tickets/labels/colors",
	"POST /api/voice/{conversationID}/listen",
}

// readOnlyMux matches readOnlyRoutes with the router's own pattern rules.
var readOnlyMux = func() *http.ServeMux {
	mux := http.NewServeMux()
	for _, route := range readOnlyRoutes {
		mux.Handle(route, http.NotFoundHandler())
	}
	return mux
}()

// Audited reports whether a request changes state and so is recorded: GET, HEAD, OPTIONS and readOnlyRoutes are not.
func Audited(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	_, pattern := readOnlyMux.Handler(r)
	return pattern == ""
}

// AuditLog wraps /api, recording one row per request that changes state, attributed to the user, automation, or
// integration that made it (best-effort).
func (s *Service) AuditLog(resolve ActorResolver, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(auditnote.With(r.Context()))
		if Audited(r) {
			// Deferred, because a handler that panics may already have made its change.
			defer s.record(r.Context(), resolve, r.Method+" "+r.URL.Path)
		}
		next.ServeHTTP(w, r)
	})
}

// AuditTool is the MCP adapter's hook: one row per call to a tool that changes state, attributed as AuditLog does.
func (s *Service) AuditTool(resolve ActorResolver) func(ctx context.Context, tool string) {
	return func(ctx context.Context, tool string) {
		s.record(ctx, resolve, "mcp "+tool)
	}
}

func (s *Service) record(ctx context.Context, resolve ActorResolver, action string) {
	actor := resolve(ctx)
	if actor.ID == "" {
		return
	}
	note := auditnote.Read(ctx)
	if note.Ran != "" {
		action += " ran " + note.Ran
	}
	if note.Did != "" {
		action += " " + note.Did
	}
	entry := AuditEntry{
		ID:        ids.New(),
		ActorType: actor.Type,
		ActorID:   actor.ID,
		TokenID:   actor.TokenID,
		// A request path can carry bytes that are not UTF-8, which the proof export's JSON could not carry unchanged.
		Action:     strings.ToValidUTF8(action, "\uFFFD"),
		CreatedAt:  s.cfg.Now().UTC(),
		ComputerID: note.ComputerID, ComputerOwnerID: note.OwnerID, JobID: note.JobID,
		Via: actor.Via, ViaComputerID: actor.ViaComputerID, ViaTrailID: actor.ViaTrailID,
	}
	// The change is already made, so a caller that hung up does not stop its row.
	if err := s.cfg.Audit.Append(context.WithoutCancel(ctx), entry); err != nil {
		logging.FromCtx(ctx).Error("audit append failed", "action", entry.Action, "err", err)
	}
}

// KeepDays returns how many days of audit rows to keep, read on every purge; the composition root passes the
// enterprise setting's (ADR 0190), so this package never imports ee.
type KeepDays func(ctx context.Context) (int, error)

// PurgeAudit deletes the rows older than the days keep returns, never fewer than AuditRetention, one bounded batch per
// write; a failed read of the days deletes nothing. Unchecked, since it runs from a background loop, not a request.
func (s *Service) PurgeAudit(ctx context.Context, keep KeepDays) (int64, error) {
	retention := AuditRetention
	if keep != nil {
		days, err := keep(ctx)
		if err != nil {
			return 0, fmt.Errorf("read audit retention: %w", err)
		}
		retention = max(retention, time.Duration(days)*24*time.Hour)
	}
	return purgeInBatches(ctx, "audit rows", s.cfg.Now().Add(-retention), s.cfg.Audit.DeleteBefore)
}

// PurgeEvents deletes the dedupe records, published outbox rows, finished integration deliveries and deploy log lines older than AuditRetention, error
// groups unseen for ErrorRetention, and docs in the trash past DocTrashRetention, in the same bounded batches; the
// outbox keeps what an enabled automation has not read.
func (s *Service) PurgeEvents(ctx context.Context) (int64, error) {
	if s.cfg.Retention == nil {
		return 0, nil
	}
	now := s.cfg.Now()
	before := now.Add(-AuditRetention)
	type step struct {
		what   string
		before time.Time
		del    func(context.Context, time.Time, int) (int64, error)
	}
	steps := []step{
		{"outbox rows", before, func(ctx context.Context, before time.Time, limit int) (int64, error) {
			return s.cfg.Retention.DeleteOutboxBefore(ctx, before, now.Add(-eventbus.ReplayRetention), limit)
		}},
		// After the rows: a receipt goes with the row it belongs to.
		{"processed events", before, s.cfg.Retention.DeleteProcessedBefore},
		{"integration deliveries", before, s.cfg.Retention.DeleteDeliveriesBefore},
		{"deploy log lines", before, s.cfg.Retention.DeleteDeployLogBefore},
	}
	if s.cfg.ErrorRetention > 0 {
		steps = append(steps, step{"error groups", now.Add(-s.cfg.ErrorRetention), s.cfg.Retention.DeleteErrorGroupsBefore})
	}
	if s.cfg.DocTrashRetention > 0 {
		steps = append(steps, step{"trashed docs", now.Add(-s.cfg.DocTrashRetention), s.cfg.Retention.DeleteTrashedDocsBefore})
	}
	var total int64
	var errs []error
	for _, st := range steps {
		n, err := purgeInBatches(ctx, st.what, st.before, st.del)
		total, errs = total+n, append(errs, err)
	}
	return total, errors.Join(errs...)
}

func purgeInBatches(ctx context.Context, what string, before time.Time, del func(context.Context, time.Time, int) (int64, error)) (int64, error) {
	var total int64
	for {
		n, err := del(ctx, before, auditPurgeBatch)
		total += n
		if err != nil {
			return total, fmt.Errorf("purge %s before %s: %w", what, before, err)
		}
		if n < auditPurgeBatch {
			return total, nil
		}
	}
}

// RunAuditRetention purges at start and daily after that, keeping the audit rows keep says, until ctx is cancelled.
func (s *Service) RunAuditRetention(ctx context.Context, keep KeepDays, log *slog.Logger) {
	for {
		n, err := s.PurgeAudit(ctx, keep)
		events, eventsErr := s.PurgeEvents(ctx)
		n, err = n+events, errors.Join(err, eventsErr)
		if err != nil {
			log.Warn("audit retention purge failed", "deleted", n, "error", err)
		}
		if err == nil && n > 0 {
			log.Info("audit retention purge", "deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(auditRetentionInterval):
		}
	}
}
