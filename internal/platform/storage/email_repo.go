package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ email.Repo = (*EmailRepo)(nil)

// EmailRepo stores the mail switch and each person's missed-item mail.
type EmailRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

// Enabled is false until someone turns mail on.
func (r *EmailRepo) Enabled(ctx context.Context) (bool, error) {
	on, err := r.q.GetEmailEnabled(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get email switch: %w", err)
	}
	return on != 0, nil
}

func (r *EmailRepo) SetEnabled(ctx context.Context, on bool, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetEmailEnabled(ctx, sqlcgen.SetEmailEnabledParams{Enabled: boolToInt(on), UpdatedBy: by, UpdatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("set email switch: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *EmailRepo) Preference(ctx context.Context, userID string) (email.StoredPreference, error) {
	row, err := r.q.GetEmailPreference(ctx, userID)
	if err != nil {
		return email.StoredPreference{}, fmt.Errorf("get email preference: %w", notFoundIfNoRows(err))
	}
	return toStoredPreference(row), nil
}

func (r *EmailRepo) PreferenceByToken(ctx context.Context, token string) (email.StoredPreference, error) {
	row, err := r.q.GetEmailPreferenceByToken(ctx, token)
	if err != nil {
		return email.StoredPreference{}, fmt.Errorf("get email preference by token: %w", notFoundIfNoRows(err))
	}
	return toStoredPreference(row), nil
}

func (r *EmailRepo) SavePreference(ctx context.Context, p email.StoredPreference, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertEmailPreference(ctx, sqlcgen.UpsertEmailPreferenceParams{
			UserID: p.UserID, Address: p.Address, Level: string(p.Level), MailedThrough: p.MailedThrough.Unix(),
			UnsubscribeToken: p.UnsubscribeToken, UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save email preference: %w", classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *EmailRepo) MissedOptedIn(ctx context.Context) ([]email.StoredPreference, error) {
	rows, err := r.q.ListMissedMailOptedIn(ctx)
	if err != nil {
		return nil, fmt.Errorf("list missed mail opted in: %w", err)
	}
	out := make([]email.StoredPreference, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStoredPreference(row))
	}
	return out, nil
}

// MissedItems are p's unread notices newer than what was last mailed, oldest first, without what their inbox hides now.
func (r *EmailRepo) MissedItems(ctx context.Context, p email.StoredPreference, reach permissions.InboxReach, limit int) ([]email.Item, error) {
	q := pageQuery{from: "notifications n", id: "n.id", order: "n.created_at, n.id", uncounted: true}
	q.where("n.user_id = ? AND n.created_at > ? AND n.read = 0", p.UserID, p.MailedThrough.Unix())
	if p.Level != email.LevelAll {
		q.where("n.kind IN ('ticket.mentioned', 'doc.mentioned')")
	}
	// A secret finding's notice stays in the inbox: mail leaves the instance (ADR 0283). An agent's ask expires in the 15 minutes a notice waits before it is mailed (ADR 0302).
	q.where("n.kind NOT IN ('secret_scan.found', 'chat.agent_asked')")
	q.aboutReadable(reach)
	ids, _, err := q.page(ctx, r.db, paging.Window{Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("pick missed mail items: %w", err)
	}
	rows, err := r.q.ListMissedMailItems(ctx, idsJSON(ids))
	if err != nil {
		return nil, fmt.Errorf("list missed mail items: %w", err)
	}
	out := make([]email.Item, 0, len(rows))
	for _, row := range rows {
		out = append(out, email.Item{
			ID: row.ID, Kind: row.Kind, SubjectType: row.SubjectType, SubjectID: row.SubjectID, Title: row.SubjectTitle,
			CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), WorkspaceSlug: row.WorkspaceSlug, WorkspaceName: row.WorkspaceName,
			HeldUntil: heldUntil(row.AcknowledgedAt),
		})
	}
	return out, nil
}

// heldUntil is when an episode's acknowledgement at ackAt stops holding its notice back, zero for none.
func heldUntil(ackAt int64) time.Time {
	if ackAt == 0 {
		return time.Time{}
	}
	return time.Unix(ackAt, 0).UTC().Add(deploy.AckSilence)
}

func (r *EmailRepo) Unsubscribe(ctx context.Context, p email.StoredPreference, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.UpsertEmailPreference(ctx, sqlcgen.UpsertEmailPreferenceParams{
			UserID: p.UserID, Address: p.Address, Level: string(p.Level), MailedThrough: p.MailedThrough.Unix(),
			UnsubscribeToken: p.UnsubscribeToken, UpdatedAt: at.Unix(),
		})
		if err != nil {
			return fmt.Errorf("turn missed mail off: %w", err)
		}
		if err := q.AddEmailUnsubscribed(ctx, sqlcgen.AddEmailUnsubscribedParams{Address: p.Address, At: at.Unix()}); err != nil {
			return fmt.Errorf("keep unsubscribed address: %w", err)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

func (r *EmailRepo) Unsubscribed(ctx context.Context, address string) (bool, error) {
	n, err := r.q.IsEmailUnsubscribed(ctx, address)
	if err != nil {
		return false, fmt.Errorf("read unsubscribed address: %w", err)
	}
	return n > 0, nil
}

func (r *EmailRepo) MarkMailed(ctx context.Context, userID string, through time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailMailedThrough(ctx, sqlcgen.SetEmailMailedThroughParams{Through: through.Unix(), UserID: userID}); err != nil {
			return fmt.Errorf("mark missed mail sent: %w", err)
		}
		return nil
	})
}

// Delivered writes one mail event to the outbox and keeps or clears the last failure, in one transaction.
func (r *EmailRepo) Delivered(ctx context.Context, ev eventbus.OutboxEvent, failure string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailFailure(ctx, sqlcgen.SetEmailFailureParams{At: at.Unix(), LastError: failure}); err != nil {
			return fmt.Errorf("keep mail failure: %w", err)
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

// Failure is the last send's error and when, empty once a send went.
func (r *EmailRepo) Failure(ctx context.Context) (string, time.Time, error) {
	row, err := r.q.GetEmailFailure(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("get mail failure: %w", err)
	}
	return row.LastError, time.Unix(row.LastErrorAt, 0).UTC(), nil
}

func toStoredPreference(row sqlcgen.EmailPreference) email.StoredPreference {
	return email.StoredPreference{
		UserID: row.UserID, Address: row.Address, Level: email.Level(row.Level), MailedThrough: time.Unix(row.MailedThrough, 0).UTC(),
		UnsubscribeToken: row.UnsubscribeToken,
	}
}

// Inbound is the inbound switch, address and signing secret, the secret unsealed; all empty until someone sets them, and off while the secret
// is lost.
func (r *EmailRepo) Inbound(ctx context.Context) (email.Inbound, error) {
	row, err := r.q.GetEmailInbound(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return email.Inbound{}, nil
	}
	if err != nil {
		return email.Inbound{}, fmt.Errorf("get inbound mail: %w", err)
	}
	in := email.Inbound{Enabled: row.InboundEnabled != 0, Address: row.InboundAddress, Replies: row.RepliesEnabled != 0}
	secret, lost, err := openOrLost(ctx, r.encKey, row.InboundSecret, "the inbound mail signing secret")
	if err != nil {
		return email.Inbound{}, err
	}
	if lost { // on without a secret, it would take mail anyone signs with an empty one
		in.Enabled, in.Replies = false, false
	}
	in.Secret, in.SecretLost = secret, lost
	return in, nil
}

// SetInbound stores the inbound settings with the secret sealed.
func (r *EmailRepo) SetInbound(ctx context.Context, in email.Inbound, by string, at time.Time, evts ...eventbus.OutboxEvent) error {
	sealed := ""
	if in.Secret != "" {
		var err error
		if sealed, err = crypto.Encrypt(r.encKey, []byte(in.Secret)); err != nil {
			return fmt.Errorf("seal inbound mail secret: %w", err)
		}
	}
	next := sqlcgen.SetEmailInboundParams{
		InboundEnabled: boolToInt(in.Enabled), InboundAddress: in.Address, InboundSecret: sealed, RepliesEnabled: boolToInt(in.Replies),
		UpdatedBy: by, UpdatedAt: at.Unix(),
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if in.SecretLost { // it stays as it is stored, with the switches it holds off
			row, err := q.GetEmailInbound(ctx)
			if err != nil {
				return fmt.Errorf("get inbound mail: %w", err)
			}
			next.InboundSecret, next.InboundEnabled, next.RepliesEnabled = row.InboundSecret, row.InboundEnabled, row.RepliesEnabled
		}
		if err := q.SetEmailInbound(ctx, next); err != nil {
			return fmt.Errorf("set inbound mail: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *EmailRepo) ProjectToken(ctx context.Context, projectID string) (string, error) {
	token, err := r.q.GetEmailProjectAddress(ctx, projectID)
	if err != nil {
		return "", fmt.Errorf("get project mail address: %w", notFoundIfNoRows(err))
	}
	// Learned on every read, so an address an agent reads after a restart is masked in its trail as it was when minted.
	redact.Learn(token)
	return token, nil
}

func (r *EmailRepo) ProjectByToken(ctx context.Context, token string) (string, error) {
	projectID, err := r.q.GetEmailProjectByToken(ctx, token)
	if err != nil {
		return "", fmt.Errorf("get project by mail address: %w", notFoundIfNoRows(err))
	}
	return projectID, nil
}

// SetProjectToken gives the project a new address, or none for an empty token.
func (r *EmailRepo) SetProjectToken(ctx context.Context, projectID, token, by string, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if token == "" {
			if err := q.DeleteEmailProjectAddress(ctx, projectID); err != nil {
				return fmt.Errorf("turn project mail address off: %w", err)
			}
			return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
		}
		err := q.SetEmailProjectAddress(ctx, sqlcgen.SetEmailProjectAddressParams{ProjectID: projectID, Token: token, CreatedBy: by, CreatedAt: at.Unix()})
		if err != nil {
			return fmt.Errorf("set project mail address: %w", classifyWriteErr(err))
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

// settleClaim ends a claim whose filing did not say how it went: it names the ticket the mail would have made when that was
// written after all, and otherwise keeps the claim as one try, so the mail is filed anew and the caps still count it.
func settleClaim(ctx context.Context, q *sqlcgen.Queries, c email.Claim) (string, error) {
	written, err := q.MailedTicketExists(ctx, c.TicketID)
	if err != nil {
		return "", fmt.Errorf("find the ticket of a cut off mail: %w", err)
	}
	if written {
		if err := q.SetEmailInboundTicket(ctx, sqlcgen.SetEmailInboundTicketParams{TicketID: c.TicketID, MessageID: c.MessageID}); err != nil {
			return "", fmt.Errorf("record filed mail: %w", err)
		}
		return c.TicketID, nil
	}
	if err := q.KeepEmailInboundTry(ctx, sqlcgen.KeepEmailInboundTryParams{TryID: ids.New(), MessageID: c.MessageID}); err != nil {
		return "", fmt.Errorf("release received mail: %w", err)
	}
	if err := q.DeleteEmailInboundTries(ctx, c.At.Add(-email.TryWindow).Unix()); err != nil {
		return "", fmt.Errorf("clear old tries: %w", err)
	}
	return "", nil
}

// Claim records a mail for its project in one transaction: ErrConflict with the ticket it filed when its Message-ID
// came before, ErrRateLimited when its sender, project or the instance is at the hourly cap. A claim that filed nothing
// before caps.StaleBefore is a crash between the two writes, and is taken again.
func (r *EmailRepo) Claim(ctx context.Context, c email.Claim, caps email.Caps) (string, error) {
	var filed string
	adopted := false
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		prior, err := q.GetEmailInboundClaim(ctx, c.MessageID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read received mail: %w", err)
		}
		if err == nil && (prior.TicketID != "" || prior.ReceivedAt >= caps.StaleBefore.Unix()) {
			filed = prior.TicketID
			return fmt.Errorf("%w: this mail was received before", apperrs.ErrConflict)
		}
		if err == nil {
			filed, err = settleClaim(ctx, q, c)
			if adopted = filed != ""; err != nil || adopted {
				return err
			}
		}
		err = underCaps(caps, email.CapProject, func(triesSince int64) (int64, int64, int64, error) {
			n, err := q.CountEmailInboundRecent(ctx, sqlcgen.CountEmailInboundRecentParams{Sender: c.Sender, ProjectID: c.ProjectID, Since: caps.Since.Unix(), TriesSince: triesSince})
			return n.FromSender, n.ToProject, n.Total, err
		})
		if err != nil {
			return err
		}
		err = q.InsertEmailInbound(ctx, sqlcgen.InsertEmailInboundParams{MessageID: c.MessageID, ProjectID: c.ProjectID, Sender: c.Sender, ReceivedAt: c.At.Unix()})
		if err != nil {
			return fmt.Errorf("claim received mail: %w", classifyWriteErr(err))
		}
		return nil
	})
	if err == nil && adopted {
		return filed, fmt.Errorf("%w: this mail was filed before a crash", apperrs.ErrConflict)
	}
	return filed, err
}

// underCaps holds a mail to the caps: by what was filed it is a CapError, and by the last minutes' tries that filed nothing
// too it is ErrTriesSpent, since that mail was not refused and is wanted later.
func underCaps(caps email.Caps, target email.Cap, count func(triesSince int64) (fromSender, toTarget, total int64, err error)) error {
	for _, triesSince := range []int64{math.MaxInt64, caps.TriesSince.Unix()} {
		fromSender, toTarget, total, err := count(triesSince)
		if err != nil {
			return fmt.Errorf("count recent mail: %w", err)
		}
		err = overCap(fromSender, toTarget, total, caps, target)
		if err != nil && triesSince != math.MaxInt64 {
			return email.ErrTriesSpent
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// overCap names the first cap the last hour's mail reached; target is the project's or the channel's cap.
func overCap(fromSender, toTarget, total int64, caps email.Caps, target email.Cap) error {
	if fromSender >= int64(caps.PerSender) {
		return fmt.Errorf("%w: %w", apperrs.ErrRateLimited, email.CapError{Cap: email.CapSender, Limit: caps.PerSender})
	}
	if toTarget >= int64(caps.PerProject) {
		return fmt.Errorf("%w: %w", apperrs.ErrRateLimited, email.CapError{Cap: target, Limit: caps.PerProject})
	}
	if total >= int64(caps.PerInstance) {
		return fmt.Errorf("%w: %w", apperrs.ErrRateLimited, email.CapError{Cap: email.CapInstance, Limit: caps.PerInstance})
	}
	return nil
}

// Dropped counts one dropped mail for the project; the first in an hour starts the count and writes ev, which tells the
// project's managers.
func (r *EmailRepo) Dropped(ctx context.Context, projectID string, at time.Time, ev eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetEmailInboundDrops(ctx, projectID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read dropped mail: %w", err)
		}
		next := sqlcgen.SetEmailInboundDropsParams{ProjectID: projectID, WindowStart: row.WindowStart, Dropped: row.Dropped + 1}
		first := err != nil || at.Sub(time.Unix(row.WindowStart, 0)) >= time.Hour
		if first {
			next.WindowStart, next.Dropped = at.Unix(), 1
		}
		if err := q.SetEmailInboundDrops(ctx, next); err != nil {
			return fmt.Errorf("count dropped mail: %w", err)
		}
		if !first {
			return nil
		}
		return insertOutboxRow(ctx, tx, ev.ID, ev.Topic, ev.Payload)
	})
}

// DroppedSince is how many mails the project dropped in the hour that started after since, zero for none.
func (r *EmailRepo) DroppedSince(ctx context.Context, projectID string, since time.Time) (int, error) {
	row, err := r.q.GetEmailInboundDrops(ctx, projectID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && row.WindowStart < since.Unix()) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read dropped mail: %w", err)
	}
	return int(row.Dropped), nil
}

// Filed names the ticket a claimed mail made.
func (r *EmailRepo) Filed(ctx context.Context, messageID, ticketID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailInboundTicket(ctx, sqlcgen.SetEmailInboundTicketParams{TicketID: ticketID, MessageID: messageID}); err != nil {
			return fmt.Errorf("record filed mail: %w", err)
		}
		return nil
	})
}

// Failed ends the claim of a mail whose filing failed: it returns the ticket when that was written after all, and
// otherwise lets the relay's retry file it, counted as one try.
func (r *EmailRepo) Failed(ctx context.Context, c email.Claim) (ticketID string, err error) {
	err = r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		ticketID, err = settleClaim(ctx, r.q.WithTx(tx), c)
		return err
	})
	return ticketID, err
}

// Release drops the claim of a mail that was refused, which files nothing and is no try.
func (r *EmailRepo) Release(ctx context.Context, messageID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteEmailInboundClaim(ctx, messageID); err != nil {
			return fmt.Errorf("release received mail: %w", err)
		}
		return nil
	})
}

// MintReplyToken stores one reply address's token hash and clears the expired ones, in one transaction.
func (r *EmailRepo) MintReplyToken(ctx context.Context, t email.ReplyToken, now time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteExpiredEmailReplyTokens(ctx, now.Unix()); err != nil {
			return fmt.Errorf("clear expired reply addresses: %w", err)
		}
		err := q.InsertEmailReplyToken(ctx, sqlcgen.InsertEmailReplyTokenParams{
			TokenHash: t.Hash, UserID: t.UserID, TicketID: t.TicketID, Address: t.Address, ExpiresAt: t.ExpiresAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("store reply address: %w", classifyWriteErr(err))
		}
		return nil
	})
}

// ReplyTarget is the ticket and person a reply address holds for at now.
func (r *EmailRepo) ReplyTarget(ctx context.Context, hash string, now time.Time) (email.ReplyTarget, error) {
	row, err := r.q.GetEmailReplyToken(ctx, sqlcgen.GetEmailReplyTokenParams{TokenHash: hash, Now: now.Unix()})
	if err != nil {
		return email.ReplyTarget{}, fmt.Errorf("get reply address: %w", notFoundIfNoRows(err))
	}
	return email.ReplyTarget{UserID: row.UserID, TicketID: row.TicketID, ProjectID: row.ProjectID.String, Address: row.Address}, nil
}
