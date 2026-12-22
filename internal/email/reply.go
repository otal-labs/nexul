package email

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// ReplyTTL is how long a reply address takes replies after its mail went.
	ReplyTTL = 14 * 24 * time.Hour
	// replyPrefix starts a reply address's tag; a project's tag is base32, which has no hyphen, so the two never meet.
	replyPrefix = "r-"
	// replySender keys a reply's claim to its person, a sender no mailed address can be.
	replySender = "reply:"
)

// replyAddress mints the address a reply to p's mail about it posts through, or "" while replies are off or it is not a
// ticket. The address names nothing: its token is 128 random bits, stored only as a hash, for p and that ticket.
func (s *Service) replyAddress(ctx context.Context, p StoredPreference, it Item) (string, error) {
	if it.SubjectType != "ticket" || it.SubjectID == "" {
		return "", nil
	}
	in, err := s.cfg.Repo.Inbound(ctx)
	if err != nil || !in.Enabled || !in.Replies || in.Address == "" {
		return "", err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make reply address: %w", err)
	}
	token := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	redact.Learn(token)
	now := s.cfg.Now().UTC()
	t := ReplyToken{Hash: tokenHash(token), UserID: p.UserID, TicketID: it.SubjectID, Address: p.Address, ExpiresAt: now.Add(ReplyTTL)}
	if err := s.cfg.Repo.MintReplyToken(ctx, t, now); err != nil {
		return "", err
	}
	return plusAddress(in.Address, replyPrefix+token), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// reply posts a mail sent to a reply address as one comment on its ticket, as the person the address was mailed to.
// Anything that does not hold is dropped without a word back, like a machine's mail: a token that is unknown, expired or
// revoked names no project and is only logged; once a token holds, a drop counts for its ticket's project, whose managers
// hear of the first in an hour, so a forged sender on a live address is seen. The relay passes no SPF or DKIM result, so someone holding that mail who forges its From can still post: what bounds
// them is one ticket, 14 days, the caps, and a comment that is only text, fenced, and starts nothing.
func (s *Service) reply(ctx context.Context, in Inbound, token string, raw []byte) (Receipt, error) {
	if !in.Replies {
		return s.dropped(ctx, "", "replies by email are off")
	}
	now := s.cfg.Now().UTC()
	target, err := s.cfg.Repo.ReplyTarget(ctx, tokenHash(token), now)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.dropped(ctx, "", "the reply address is unknown, expired or revoked")
	}
	if err != nil {
		return Receipt{}, err
	}
	m, err := mail.ParseInbound(raw)
	if err != nil {
		return Receipt{}, err
	}
	text, reason := replyText(m, target)
	if reason != "" {
		return s.dropped(ctx, target.ProjectID, reason)
	}
	// Counted per person, apart from filing: mail forged as them to the project's public address never uses up their
	// replies, nor does a flood to that address reach the project's cap for them; the instance cap is still shared.
	caps := hourCaps(now)
	caps.PerProject = PerInstanceHour
	claim := Claim{MessageID: m.MessageID, ProjectID: target.ProjectID, Sender: replySender + target.UserID, At: now}
	filed, err := s.cfg.Repo.Claim(ctx, claim, caps)
	var capped CapError
	if errors.As(err, &capped) {
		return s.dropped(ctx, target.ProjectID, replyCapReason(capped))
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return s.receivedBefore(ctx, Receipt{Outcome: OutcomeDuplicate, TicketID: filed})
	}
	if errors.Is(err, ErrTriesSpent) {
		return Receipt{}, s.sendAgain(ctx, err)
	}
	if err != nil {
		return Receipt{}, err
	}
	err = s.desk.PostReply(ctx, Reply{UserID: target.UserID, TicketID: target.TicketID, Body: replyBody(text, m), Key: m.MessageID})
	if permissions.Refused(err) {
		if err := s.cfg.Repo.Release(ctx, m.MessageID); err != nil {
			return Receipt{}, err
		}
		return s.dropped(ctx, target.ProjectID, "the person this reply address was mailed to can no longer open the ticket")
	}
	if err != nil {
		_, lost := s.cfg.Repo.Failed(ctx, claim)
		return Receipt{}, s.sendAgain(ctx, errors.Join(err, lost))
	}
	if err := s.cfg.Repo.Filed(ctx, m.MessageID, target.TicketID); err != nil {
		return Receipt{}, err
	}
	return Receipt{Outcome: OutcomeReplied, TicketID: target.TicketID}, nil
}

// replyText is what the person wrote, or the fixed reason a reply that holds is dropped, which names nothing in the mail.
func replyText(m mail.Inbound, target ReplyTarget) (text, reason string) {
	if m.Automatic != "" {
		return "", m.Automatic
	}
	if m.UnknownCharset != "" {
		return "", "its text is in a charset Nexul cannot read"
	}
	if !strings.EqualFold(m.From, target.Address) && !strings.EqualFold(mail.QuoteAddress(m.From), target.Address) {
		return "", "the sender is not the address this reply address was mailed to"
	}
	if text = mail.ReplyText(m.Text); text == "" {
		return "", "the reply has no text of its own beside the quoted mail"
	}
	return text, ""
}

// replyCapReason words a cap a reply reached; the sender cap counts the person's replies.
func replyCapReason(c CapError) string {
	if c.Cap == CapSender {
		return fmt.Sprintf("its person already replied %d times by email in the last hour", c.Limit)
	}
	return c.Error()
}

// replyBody keeps the reply's text inside a code block, so nothing in it renders as markdown, a link, an image or a
// mention, under a line saying nothing checked who wrote it.
func replyBody(text string, m mail.Inbound) string {
	var b strings.Builder
	b.WriteString("Replied by email from the address its notification went to; nothing checked who wrote it.\n\n")
	b.WriteString(fence.Block("text", text) + "\n")
	if left := len(m.Attachments) + m.Dropped; left > 0 {
		fmt.Fprintf(&b, "\n%d attachments were left out; a reply by email posts its text only.\n", left)
	}
	if m.TextCut {
		fmt.Fprintf(&b, "\nThe text was cut at %d KB.\n", mail.MaxText>>10)
	}
	return b.String()
}
