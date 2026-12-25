package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/runner"
)

const (
	maskRuns    = "runs"
	maskReplies = "replies"
	maskLines   = "lines"
	maskDone    = "done"
)

// maskPage is how many rows of each stage are read at once; a run's steps can take megabytes, a message rarely does.
var maskPage = map[string]int64{maskRuns: 10, maskReplies: 50, maskLines: 50}

// maskNext is the stage after each.
var maskNext = map[string]string{maskRuns: maskReplies, maskReplies: maskLines, maskLines: maskDone}

// OldRunMaskingRepo hides, once, the secrets in runs, agent replies and Nexul's own lines about a failed run, saved before
// Nexul masked them (ADR 0573). It keeps where it is in the database, so a restart goes on from there and a finished instance never starts again.
type OldRunMaskingRepo struct {
	db         *sql.DB
	w          *Serializer
	q          *sqlcgen.Queries
	encKey     []byte
	connectors *ConnectorsRepo
}

// maskTries is how often one row is tried before the pass leaves it and goes on.
const maskTries = 3

// oldRunPass is one start's walk: the secrets it knows, and the row it is held up at.
type oldRunPass struct {
	*OldRunMaskingRepo
	held  *redact.Held
	log   *slog.Logger
	stuck string
	tries int
}

// Status is how far it is, nil on an instance that had nothing to mask.
func (r *OldRunMaskingRepo) Status(ctx context.Context) (*runner.OldRunMasking, error) {
	row, err := r.q.GetOldRunMasking(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read old run masking: %w", err)
	}
	return &runner.OldRunMasking{
		Done: row.Stage == maskDone, RowsChecked: int(row.RowsChecked), RowsChanged: int(row.RowsChanged), SecretsMasked: int(row.SecretsMasked), RowsSkipped: int(row.RowsSkipped),
		StartedAt: time.Unix(row.StartedAt, 0).UTC(), FinishedAt: unixPtrFromNull(row.FinishedAt),
	}, nil
}

// Run masks batch after batch until none is left, resting four times as long as each took, so the server keeps its
// processor and its one writer. It starts after wait, once a booting server has opened what it needs.
func (r *OldRunMaskingRepo) Run(ctx context.Context, wait time.Duration, logger *slog.Logger) {
	st, err := r.Status(ctx)
	if err == nil && (st == nil || st.Done) {
		return
	}
	if !wake.Sleep(ctx, wait, nil) {
		return
	}
	held, unopened := r.secrets(ctx)
	if unopened > 0 {
		logger.Warn("old runs: some stored secrets could not be opened, so only their well-known shapes are masked", "count", unopened)
	}
	pass := &oldRunPass{OldRunMaskingRepo: r, held: held, log: logger}
	logger.Info("old runs: masking the secrets in runs saved before Nexul masked them")
	for {
		began := time.Now()
		done, err := pass.batch(ctx)
		if done {
			break
		}
		rest := max(4*time.Since(began), 50*time.Millisecond)
		if err != nil && ctx.Err() == nil {
			logger.Error("old runs: a batch failed and is tried again in a minute", "error", err)
			rest = time.Minute
		}
		if !wake.Sleep(ctx, rest, nil) {
			return
		}
	}
	if st, err = r.Status(ctx); err == nil && st != nil {
		logger.Info("old runs: masking finished", "rows_checked", st.RowsChecked, "rows_changed", st.RowsChanged, "secrets_masked", st.SecretsMasked, "rows_skipped", st.RowsSkipped)
	}
}

// oldRow is one stored row's texts, in the order its stage reads them.
type oldRow struct {
	id   string
	text []string
}

// batch masks the next rows, each in a transaction of its own, then moves the place on. A row that wasn't written, as
// somebody saved it since it was read or the write failed, is read again by the next batch, and passed by after maskTries.
// Passing by is a write too, so on a full disk the pass waits instead of leaving row after row.
func (r *oldRunPass) batch(ctx context.Context) (done bool, err error) {
	at, err := r.q.GetOldRunMasking(ctx)
	if errors.Is(err, sql.ErrNoRows) || err == nil && at.Stage == maskDone {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read old run masking: %w", err)
	}
	rows, err := r.page(ctx, at.Stage, at.AfterID)
	if err != nil {
		return false, err
	}
	next := sqlcgen.AdvanceOldRunMaskingParams{Stage: at.Stage, AfterID: at.AfterID}
	last := int64(len(rows)) < maskPage[at.Stage]
	var failed error
	for _, row := range rows {
		saved, err := r.mask(ctx, at.Stage, row)
		if !saved && !r.giveUp(at.Stage, row.id, err) {
			last, failed = false, err
			break
		}
		if !saved {
			next.Skipped++
		}
		next.AfterID = row.id
		next.Checked++
	}
	if last {
		next.AfterID, next.Stage = "", maskNext[at.Stage]
	}
	if next.Stage == maskDone {
		next.FinishedAt = sql.NullInt64{Int64: time.Now().Unix(), Valid: true}
	}
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error { return r.q.WithTx(tx).AdvanceOldRunMasking(ctx, next) })
	if err != nil {
		return false, fmt.Errorf("save the place of old run masking: %w", err)
	}
	return next.Stage == maskDone, failed
}

// giveUp counts a try at the row the pass is held up at, and reports whether it was the last.
func (r *oldRunPass) giveUp(stage, id string, err error) bool {
	if at := stage + id; r.stuck != at {
		r.stuck, r.tries = at, 0
	}
	if r.tries++; r.tries < maskTries {
		return false
	}
	r.log.Warn("old runs: a row could not be written and is left as it was", "kind", stage, "id", id, "error", err)
	return true
}

func (r *OldRunMaskingRepo) page(ctx context.Context, stage, after string) ([]oldRow, error) {
	var out []oldRow
	if stage == maskRuns {
		rows, err := r.q.ListOldRunsToMask(ctx, sqlcgen.ListOldRunsToMaskParams{AfterID: after, Most: maskPage[stage]})
		if err != nil {
			return nil, fmt.Errorf("list old runs: %w", err)
		}
		for _, x := range rows {
			out = append(out, oldRow{x.ID, []string{x.Activity, x.LastError, x.CustomInstructions, x.Question}})
		}
		return out, nil
	}
	if stage == maskLines {
		rows, err := r.q.ListOldLinesToMask(ctx, sqlcgen.ListOldLinesToMaskParams{AfterID: after, Most: maskPage[stage]})
		if err != nil {
			return nil, fmt.Errorf("list old lines: %w", err)
		}
		for _, x := range rows {
			out = append(out, oldRow{x.ID, []string{x.Body, x.Handoffs}})
		}
		return out, nil
	}
	rows, err := r.q.ListOldRepliesToMask(ctx, sqlcgen.ListOldRepliesToMaskParams{AfterID: after, Most: maskPage[stage]})
	if err != nil {
		return nil, fmt.Errorf("list old replies: %w", err)
	}
	for _, x := range rows {
		out = append(out, oldRow{x.ID, []string{x.Body, x.Handoffs}})
	}
	return out, nil
}

// mask saves row with its secrets hidden, writing nothing when it has none; false means the row changed since it was read.
func (r *oldRunPass) mask(ctx context.Context, stage string, row oldRow) (bool, error) {
	now, secrets := make([]string, len(row.text)), 0
	for i, was := range row.text {
		masked, n := r.held.InPlace(was)
		// What was JSON must still read as JSON: this can't be undone, so a doubt leaves the text alone.
		if n > 0 && json.Valid([]byte(was)) && !json.Valid([]byte(masked)) {
			masked, n = was, 0
		}
		now[i] = masked
		secrets += n
	}
	if secrets == 0 {
		return true, nil
	}
	saved := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := saveMasked(ctx, q, stage, row, now)
		if err != nil || n == 0 {
			return err
		}
		saved = true
		return q.CountMaskedOldRow(ctx, int64(secrets))
	})
	if err != nil {
		return false, fmt.Errorf("mask old %s row %s: %w", stage, row.id, err)
	}
	return saved, nil
}

func saveMasked(ctx context.Context, q *sqlcgen.Queries, stage string, row oldRow, now []string) (int64, error) {
	was := row.text
	if stage == maskRuns {
		return q.MaskOldRun(ctx, sqlcgen.MaskOldRunParams{
			ID: row.id, Activity: now[0], LastError: now[1], CustomInstructions: now[2], Question: nullString(now[3]),
			WasActivity: was[0], WasLastError: was[1], WasCustomInstructions: was[2], WasQuestion: nullString(was[3]),
		})
	}
	return q.MaskOldReply(ctx, sqlcgen.MaskOldReplyParams{
		ID: row.id, Body: now[0], Handoffs: nullString(now[1]), WasBody: was[0], WasHandoffs: nullString(was[1]),
	})
}

// storedSecrets reads the columns that hold a secret, with what each is: "sealed", "plain", "address" (sealed, and only
// its parts that are a key count) or "hook", a Slack or Discord address, whose last part is its key. An automation's
// secret comes with its name, as people keep ids and addresses there too.
const storedSecrets = `
SELECT client_secret, 'sealed', '' FROM connector_app_config
UNION ALL SELECT token, 'sealed', '' FROM botwebhooks UNION ALL SELECT value, 'sealed', name FROM automation_secrets
UNION ALL SELECT url, CASE WHEN kind IN ('slack', 'discord') THEN 'hook' ELSE 'address' END, '' FROM notification_destinations
UNION ALL SELECT secret, 'sealed', '' FROM notification_destinations
UNION ALL SELECT url, 'address', '' FROM mcp_servers UNION ALL SELECT secret, 'sealed', '' FROM mcp_servers
UNION ALL SELECT bearer_token, 'sealed', '' FROM pairing_computers UNION ALL SELECT setup_mcp_token, 'sealed', '' FROM pairing_computers
UNION ALL SELECT secret_access_key, 'sealed', '' FROM backup_settings UNION ALL SELECT inbound_secret, 'sealed', '' FROM email_settings
UNION ALL SELECT client_secret, 'sealed', '' FROM sso_settings UNION ALL SELECT refresh_token, 'sealed', '' FROM sso_grants
UNION ALL SELECT stream_secret, 'sealed', '' FROM audit_settings
UNION ALL SELECT github_oauth_client_secret, 'sealed', '' FROM instance_settings UNION ALL SELECT google_oauth_client_secret, 'sealed', '' FROM instance_settings
UNION ALL SELECT discord_oauth_client_secret, 'sealed', '' FROM instance_settings
UNION ALL SELECT access_token, 'sealed', '' FROM github_user_links UNION ALL SELECT refresh_token, 'sealed', '' FROM github_user_links
UNION ALL SELECT token, 'sealed', '' FROM dns_tunnels UNION ALL SELECT credential_encrypted, 'sealed', '' FROM imports
UNION ALL SELECT mail_token, 'plain', '' FROM botwebhooks UNION ALL SELECT token, 'plain', '' FROM email_project_addresses
UNION ALL SELECT webhook_secret, 'plain', '' FROM integration_installs`

// secrets is what the pass masks by value: every secret the instance stores that no ordinary text can hold, and not
// what the running server learned, which this could never take back. It also counts the ones that would not open.
func (r *OldRunMaskingRepo) secrets(ctx context.Context) (held *redact.Held, unopened int) {
	held = redact.NewHeld()
	if err := r.addStored(ctx, held, &unopened); err != nil {
		unopened++
	}
	for _, c := range connectors.Registry() {
		creds, err := r.connectors.GetCredentials(ctx, c.ID)
		if err != nil && (!errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, crypto.ErrDecrypt)) {
			unopened++
		}
		held.Add(creds.AccessToken, creds.RefreshToken)
		for _, f := range c.Manual {
			if f.Secret {
				held.Add(creds.ManualFields[f.Key])
			}
		}
	}
	rows, err := r.q.ListStacksToLearn(ctx)
	if err != nil {
		unopened++
	}
	for _, row := range rows {
		stack, err := toStack(r.encKey, row)
		if err != nil {
			unopened++
			continue
		}
		if stack.EnvLost || stack.RulesLost {
			unopened++
		}
		addNamed(held, stack.Env)
		for _, rule := range stack.BranchDeployRules {
			addNamed(held, rule.Overrides)
		}
	}
	return held, unopened
}

// addNamed adds the values whose name says they are a secret.
func addNamed(held *redact.Held, values map[string]string) {
	for name, v := range values {
		if redact.SecretName(name) {
			held.Add(v)
		}
	}
}

func (r *OldRunMaskingRepo) addStored(ctx context.Context, held *redact.Held, unopened *int) (err error) {
	// hand-written: one read over every table that holds a secret, which sqlc cannot type
	rows, err := r.db.QueryContext(ctx, storedSecrets)
	if err != nil {
		return fmt.Errorf("read stored secrets: %w", err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var stored sql.NullString
		var kind, name string
		if err := rows.Scan(&stored, &kind, &name); err != nil {
			return fmt.Errorf("scan a stored secret: %w", err)
		}
		if stored.String == "" || name != "" && !redact.SecretName(name) {
			continue
		}
		value := stored.String
		if kind != "plain" {
			opened, err := crypto.Open(r.encKey, value)
			if err != nil {
				*unopened++
				continue
			}
			value = string(opened)
		}
		held.Add(value)
		// A key can follow its scheme, as in "Bearer <key>"; the last part of a hook's address is its key.
		if kind == "hook" {
			held.Add(value[strings.LastIndexByte(value, '/')+1:])
		}
		if _, key, typed := strings.Cut(value, " "); typed {
			held.Add(key)
		}
	}
	return rows.Err()
}
