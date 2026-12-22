package email

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// channelPrefix starts a channel address's tag, beside a project's base32 tag and a reply's r-.
	channelPrefix = "c-"
	// PerChannelHour and ChannelsHour cap the mail posted into one channel and into all of them in an hour. Channel mail
	// counts apart from ticket mail, so a flood to a channel's address never holds a project's mail back (ADR 0278).
	PerChannelHour = 60
	ChannelsHour   = 200
)

// SetChannels wires where mail to a channel's address posts; unset, no channel address takes mail.
func (s *Service) SetChannels(c Channels) { s.channels = c }

// ChannelAddress is the address the channel bot holding token receives at, or "" while inbound mail is off.
func (s *Service) ChannelAddress(ctx context.Context, token string) (string, error) {
	in, err := s.cfg.Repo.Inbound(ctx)
	if err != nil || !in.Enabled || in.Address == "" {
		return "", err
	}
	return plusAddress(in.Address, channelPrefix+token), nil
}

// post posts a mail whose signature held into the channel its address belongs to, as that channel's email bot. Like
// ticket mail, what it will not post is dropped without a word back, since the sender may be forged, and nothing in the
// answer names the channel.
func (s *Service) post(ctx context.Context, in Inbound, token string, raw []byte) (Receipt, error) {
	if s.channels == nil {
		return s.dropped(ctx, "", "no channel has this address, or it was turned off")
	}
	ch, err := s.channels.ChannelByToken(ctx, token)
	if errors.Is(err, apperrs.ErrNotFound) {
		return s.dropped(ctx, "", "no channel has this address, or it was turned off")
	}
	if err != nil {
		return Receipt{}, err
	}
	m, err := mail.ParseInbound(raw)
	if err != nil {
		return Receipt{}, err
	}
	reason, err := s.refusal(ctx, in, m, ch)
	if err != nil {
		return Receipt{}, err
	}
	if reason != "" {
		return s.channelDropped(ctx, ch.BotID, reason)
	}
	return s.postClaimed(ctx, ch, m)
}

// postClaimed claims a mail the channel takes, within its caps and once per Message-ID, and posts it as the channel's bot.
func (s *Service) postClaimed(ctx context.Context, ch Channel, m mail.Inbound) (Receipt, error) {
	now := s.cfg.Now().UTC()
	claim := ChannelClaim{MessageID: m.MessageID, BotID: ch.BotID, Sender: m.From, At: now}
	posted, err := s.cfg.Repo.ClaimChannel(ctx, claim, channelCaps(now))
	var capped CapError
	if errors.As(err, &capped) {
		return s.channelDropped(ctx, ch.BotID, capped.Error())
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return s.receivedBefore(ctx, Receipt{Outcome: OutcomeDuplicate, MessageID: posted})
	}
	if errors.Is(err, ErrTriesSpent) {
		return Receipt{}, s.sendAgain(ctx, err)
	}
	if err != nil {
		return Receipt{}, err
	}
	id, err := s.channels.PostMail(ctx, ChannelPost{BotID: ch.BotID, Sender: m.From, Body: postBody(m), Key: m.MessageID, Attachments: m.Attachments})
	if id == "" && permissions.Refused(err) {
		if err := s.cfg.Repo.ReleaseChannel(ctx, m.MessageID, ch.BotID); err != nil {
			return Receipt{}, err
		}
		return s.channelDropped(ctx, ch.BotID, "the person who made the address may no longer post in its channel")
	}
	if id == "" {
		return Receipt{}, s.sendAgain(ctx, errors.Join(err, s.cfg.Repo.FailedChannel(ctx, claim)))
	}
	if err != nil {
		s.cfg.Logger.WarnContext(ctx, "mail posted without all its files", "bot_id", ch.BotID, "message_id", id, "error", err)
	}
	if err := s.cfg.Repo.PostedChannel(ctx, m.MessageID, ch.BotID, id); err != nil {
		return Receipt{}, err
	}
	return Receipt{Outcome: OutcomePosted, MessageID: id}, nil
}

// refusal is why the channel takes no mail m, in words naming nothing from the mail, or "" when it takes it.
func (s *Service) refusal(ctx context.Context, in Inbound, m mail.Inbound, ch Channel) (string, error) {
	if m.From == "" {
		return "the mail names no sender", nil
	}
	// A channel is a feed and nothing answers its mail, so a newsletter or an alert posts; a reply or a bounce never does.
	if m.Automatic != "" && !m.Feed {
		return m.Automatic, nil
	}
	if !allowed(ch.Senders, m.From) {
		return "its sender is not on the address's allow-list", nil
	}
	own, err := s.fromItself(ctx, in.Address, m.From)
	if err != nil || !own {
		return "", err
	}
	return "it came from this instance's own address", nil
}

// allowed says from may post: any sender while senders is empty, else one named whole or by its @domain.
func allowed(senders []string, from string) bool {
	if len(senders) == 0 {
		return true
	}
	for _, s := range senders {
		if strings.EqualFold(s, from) || (strings.HasPrefix(s, "@") && strings.HasSuffix(strings.ToLower(from), strings.ToLower(s))) {
			return true
		}
	}
	return false
}

func channelCaps(now time.Time) Caps {
	return Caps{Since: now.Add(-time.Hour), TriesSince: now.Add(-TryWindow), StaleBefore: now.Add(-StaleClaim), PerSender: PerSenderHour, PerProject: PerChannelHour, PerInstance: ChannelsHour}
}

// channelDropped logs why a mail posted nothing, without its sender or text, and counts it on the bot's address, where
// the channel's bot managers see it; unlike a project's drops it tells nobody, as a mailed post pages nobody.
func (s *Service) channelDropped(ctx context.Context, botID, reason string) (Receipt, error) {
	s.cfg.Logger.InfoContext(ctx, "inbound mail dropped", "bot_id", botID, "reason", reason)
	if err := s.cfg.Repo.ChannelDropped(ctx, botID, s.cfg.Now().UTC()); err != nil {
		return Receipt{}, err
	}
	return Receipt{Outcome: OutcomeDropped, Reason: reason}, nil
}

// linkless puts a zero-width space inside every "](" and "://", so no reader forms the sender's link or address, not
// even an installed phone's, which reads a bot's post as Discord markdown without fences.
var linkless = strings.NewReplacer("](", "]\u200b(", "://", ":\u200b//").Replace

// postBody is the subject over the text inside a code block, so nothing in the mail renders as markdown, a link or a
// mention, under a line saying nothing checked the sender.
func postBody(m mail.Inbound) string {
	var b strings.Builder
	b.WriteString("Mailed to this channel's address; nothing checked the sender.\n\n")
	b.WriteString(fence.Block("text", linkless(cmp.Or(m.Subject, "(no subject)")+"\n\n"+m.Text)) + "\n")
	if m.TextCut {
		fmt.Fprintf(&b, "\nThe text was cut at %d KB.\n", mail.MaxText>>10)
	}
	if m.Dropped > 0 {
		fmt.Fprintf(&b, "\n%d more attachments were left out; a mail keeps at most %d.\n", m.Dropped, mail.MaxAttachments)
	}
	return b.String()
}
