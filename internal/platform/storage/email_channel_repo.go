package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// ClaimChannel records a mail for a channel's email bot in one transaction, as Claim does for a project, counted apart
// from ticket mail: ErrConflict with the message it posted when its Message-ID came before, ErrRateLimited at a cap.
func (r *EmailRepo) ClaimChannel(ctx context.Context, c email.ChannelClaim, caps email.Caps) (string, error) {
	var posted string
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		prior, err := q.GetEmailChannelClaim(ctx, sqlcgen.GetEmailChannelClaimParams{MessageID: c.MessageID, BotID: c.BotID})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read received mail: %w", err)
		}
		if err == nil && (prior.PostedID != "" || prior.ReceivedAt >= caps.StaleBefore.Unix()) {
			posted = prior.PostedID
			return fmt.Errorf("%w: this mail was received before", apperrs.ErrConflict)
		}
		if err == nil {
			if err := keepChannelTry(ctx, q, c); err != nil {
				return err
			}
		}
		err = underCaps(caps, email.CapChannel, func(triesSince int64) (int64, int64, int64, error) {
			n, err := q.CountEmailChannelRecent(ctx, sqlcgen.CountEmailChannelRecentParams{Sender: c.Sender, BotID: c.BotID, Since: caps.Since.Unix(), TriesSince: triesSince})
			return n.FromSender, n.ToChannel, n.Total, err
		})
		if err != nil {
			return err
		}
		err = q.InsertEmailChannelInbound(ctx, sqlcgen.InsertEmailChannelInboundParams{MessageID: c.MessageID, BotID: c.BotID, Sender: c.Sender, ReceivedAt: c.At.Unix()})
		if err != nil {
			return fmt.Errorf("claim received mail: %w", classifyWriteErr(err))
		}
		return nil
	})
	return posted, err
}

// PostedChannel names the message a claimed mail posted.
func (r *EmailRepo) PostedChannel(ctx context.Context, messageID, botID, postedID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetEmailChannelPosted(ctx, sqlcgen.SetEmailChannelPostedParams{PostedID: postedID, MessageID: messageID, BotID: botID}); err != nil {
			return fmt.Errorf("record posted mail: %w", err)
		}
		return nil
	})
}

// keepChannelTry frees the mail of a claim that posted nothing and keeps the claim as one try, which the caps count.
func keepChannelTry(ctx context.Context, q *sqlcgen.Queries, c email.ChannelClaim) error {
	if err := q.KeepEmailChannelTry(ctx, sqlcgen.KeepEmailChannelTryParams{TryID: ids.New(), MessageID: c.MessageID, BotID: c.BotID}); err != nil {
		return fmt.Errorf("release received mail: %w", err)
	}
	if err := q.DeleteEmailChannelTries(ctx, c.At.Add(-email.TryWindow).Unix()); err != nil {
		return fmt.Errorf("clear old tries: %w", err)
	}
	return nil
}

// FailedChannel lets the relay's retry post a mail whose post failed, counted as one try.
func (r *EmailRepo) FailedChannel(ctx context.Context, c email.ChannelClaim) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error { return keepChannelTry(ctx, r.q.WithTx(tx), c) })
}

// ReleaseChannel drops the claim of a mail that was refused, which posts nothing and is no try.
func (r *EmailRepo) ReleaseChannel(ctx context.Context, messageID, botID string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteEmailChannelClaim(ctx, sqlcgen.DeleteEmailChannelClaimParams{MessageID: messageID, BotID: botID}); err != nil {
			return fmt.Errorf("release received mail: %w", err)
		}
		return nil
	})
}

// ChannelDropped counts one dropped mail on the bot's address; a drop an hour after the count began starts it again.
func (r *EmailRepo) ChannelDropped(ctx context.Context, botID string, at time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetEmailChannelDrops(ctx, botID)
		if err != nil {
			return fmt.Errorf("read dropped mail: %w", notFoundIfNoRows(err))
		}
		next := sqlcgen.SetEmailChannelDropsParams{ID: botID, MailDropWindow: row.MailDropWindow, MailDropped: row.MailDropped + 1}
		if at.Sub(time.Unix(row.MailDropWindow, 0)) >= time.Hour {
			next.MailDropWindow, next.MailDropped = at.Unix(), 1
		}
		if err := q.SetEmailChannelDrops(ctx, next); err != nil {
			return fmt.Errorf("count dropped mail: %w", err)
		}
		return nil
	})
}
