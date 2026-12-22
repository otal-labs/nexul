package email

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	netmail "net/mail"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Bounds on inbound mail (ADR 0243).
const (
	// MaxSkew is how far a relay's signed timestamp may be from the server's clock, so a captured post goes stale.
	MaxSkew = 5 * time.Minute
	// PerSenderHour, PerProjectHour and PerInstanceHour cap the tickets mail files in an hour.
	PerSenderHour   = 10
	PerProjectHour  = 60
	PerInstanceHour = 200
	// StaleClaim is how long a claimed mail may wait for its ticket before a crash is assumed and the mail is taken again.
	StaleClaim = 5 * time.Minute
	// TryWindow is how long a try that filed nothing counts towards the caps: long enough to hold a sender to them while
	// filing fails, short enough that mail is let in again soon after it works.
	TryWindow = 5 * time.Minute
	minSecret = 32
)

// SetDesk wires where received mail files tickets; unset, nothing is received.
func (s *Service) SetDesk(d Desk) { s.desk = d }

// updateInbound applies the inbound fields of p; turning it on needs both an address and a secret.
func (s *Service) updateInbound(ctx context.Context, p Patch, actor string) error {
	if p.InboundEnabled == nil && p.InboundAddress == nil && p.InboundSecret == nil && p.RepliesEnabled == nil {
		return nil
	}
	next, err := s.cfg.Repo.Inbound(ctx)
	if err != nil {
		return err
	}
	if p.InboundAddress != nil {
		if next.Address, err = inboundAddress(*p.InboundAddress); err != nil {
			return err
		}
	}
	if p.InboundSecret != nil {
		next.Secret = strings.TrimSpace(*p.InboundSecret)
		if next.Secret != "" && len(next.Secret) < minSecret {
			return fmt.Errorf("%w: the signing secret is at least %d characters, such as the output of openssl rand -hex 32", apperrs.ErrInvalid, minSecret)
		}
	}
	if err := switches(&next, p); err != nil {
		return err
	}
	return s.cfg.Repo.SetInbound(ctx, next, actor, s.cfg.Now().UTC())
}

// switches applies p's inbound and replies switches: inbound needs an address and a secret, and replies need inbound.
func switches(next *Inbound, p Patch) error {
	if p.InboundEnabled != nil {
		next.Enabled = *p.InboundEnabled
	}
	if p.RepliesEnabled != nil {
		next.Replies = *p.RepliesEnabled
	}
	if next.Address == "" || next.Secret == "" {
		if p.InboundEnabled != nil && *p.InboundEnabled {
			return fmt.Errorf("%w: set the inbound address and signing secret before turning inbound mail on", apperrs.ErrInvalid)
		}
		next.Enabled = false
	}
	if next.Enabled {
		return nil
	}
	if p.RepliesEnabled != nil && *p.RepliesEnabled {
		return fmt.Errorf("%w: turn inbound mail on before replies by email", apperrs.ErrInvalid)
	}
	// Replies come in through inbound mail, so turning it off stops every reply address too.
	next.Replies = false
	return nil
}

// inboundAddress takes the relay's address, such as tickets@example.com; a project's address adds +token to it.
func inboundAddress(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	addr, err := parseAddress(raw)
	if err != nil {
		return "", err
	}
	if strings.Contains(addr[:strings.LastIndex(addr, "@")], "+") {
		return "", fmt.Errorf("%w: the inbound address takes no +, since each project's address adds its own", apperrs.ErrInvalid)
	}
	return strings.ToLower(addr), nil
}

// ProjectAddress is the project's mail address, for those who may change the project.
func (s *Service) ProjectAddress(ctx context.Context, projectID string) (ProjectAddress, error) {
	if err := s.requireProject(ctx, projectID); err != nil {
		return ProjectAddress{}, err
	}
	return s.projectAddress(ctx, projectID)
}

func (s *Service) projectAddress(ctx context.Context, projectID string) (ProjectAddress, error) {
	in, err := s.cfg.Repo.Inbound(ctx)
	if err != nil {
		return ProjectAddress{}, err
	}
	out := ProjectAddress{InboundOn: in.Enabled}
	token, err := s.cfg.Repo.ProjectToken(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return ProjectAddress{}, err
	}
	out.Enabled = true
	if out.DroppedLastHour, err = s.cfg.Repo.DroppedSince(ctx, projectID, s.cfg.Now().Add(-time.Hour)); err != nil {
		return ProjectAddress{}, err
	}
	if in.Address != "" {
		out.Address = plusAddress(in.Address, token)
	}
	return out, nil
}

// plusAddress is base@domain with +tag added to its local part.
func plusAddress(base, tag string) string {
	at := strings.LastIndex(base, "@")
	return base[:at] + "+" + tag + base[at:]
}

// SetProjectAddress turns the project's address on or off; turning it on again makes a new address, so an address
// that leaked stops working.
func (s *Service) SetProjectAddress(ctx context.Context, projectID string, on bool) (ProjectAddress, error) {
	if err := s.requireProject(ctx, projectID); err != nil {
		return ProjectAddress{}, err
	}
	token := ""
	if on {
		b := make([]byte, 10)
		if _, err := rand.Read(b); err != nil {
			return ProjectAddress{}, fmt.Errorf("make mail address: %w", err)
		}
		token = strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
		redact.Learn(token)
	}
	by := identity.UserID(ctx)
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicProjectAddressChanged, Payload: ProjectAddressChangedEvent{ProjectID: projectID, On: on, ActorID: by}}
	if err := s.cfg.Repo.SetProjectToken(ctx, projectID, token, by, s.cfg.Now().UTC(), ev); err != nil {
		return ProjectAddress{}, err
	}
	return s.projectAddress(ctx, projectID)
}

func (s *Service) requireProject(ctx context.Context, projectID string) error {
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: project id is required", apperrs.ErrInvalid)
	}
	if s.cfg.Gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.cfg.Gate.RequireProject(ctx, projectID, permissions.ProjectsWrite)
}

// Receive files one mail a relay posted as a ticket in the project its address names. It answers
// apperrs.ErrNotFound while inbound mail is off and apperrs.ErrUnauthorized for a stale timestamp or a malformed signature,
// before reading the mail, and for a signature that does not match it. Nothing a forger can send spends what signed mail
// needs: signed mail is bounded by the hourly caps in SQL, and a forged post by the bounded read alone. A mail it will not
// file is a Receipt with the reason, so the relay never bounces it to a sender who may be forged.
func (s *Service) Receive(ctx context.Context, d Delivery) (Receipt, error) {
	in, err := s.cfg.Repo.Inbound(ctx)
	if err != nil {
		return Receipt{}, err
	}
	if !in.Enabled || s.desk == nil {
		return Receipt{}, fmt.Errorf("%w: inbound mail is off", apperrs.ErrNotFound)
	}
	sig, err := signedHeaders(d, s.cfg.Now())
	if err != nil {
		return Receipt{}, err
	}
	raw, err := io.ReadAll(io.LimitReader(d.Body, mail.MaxInbound+1))
	if err != nil {
		return Receipt{}, fmt.Errorf("%w: read the mail: %w", apperrs.ErrInvalid, err)
	}
	if len(raw) > mail.MaxInbound {
		return Receipt{}, mail.ErrTooLarge
	}
	if !hmac.Equal(sig, mac(in.Secret, d, raw)) {
		return Receipt{}, fmt.Errorf("%w: the signature does not match", apperrs.ErrUnauthorized)
	}
	done, err := s.takeTurn(ctx, sha256.Sum256(raw))
	if err != nil {
		return Receipt{}, err
	}
	defer done()
	// The mail is all here, so a relay that hangs up does not stop it half filed.
	ctx = context.WithoutCancel(ctx)
	token, _ := addressToken(in.Address, d.Recipient)
	if rest, ok := strings.CutPrefix(token, replyPrefix); ok {
		return s.reply(ctx, in, rest, raw)
	}
	if rest, ok := strings.CutPrefix(token, channelPrefix); ok {
		return s.post(ctx, in, rest, raw)
	}
	return s.file(ctx, in, d.Recipient, raw)
}

// ErrTriesSpent is a mail over an hourly cap only because mail was taken and could not be filed: it may come again later.
var ErrTriesSpent = errors.New("the tries at filing mail are spent for a few minutes")

// errSendAgain asks the relay to post the mail again, answered 503.
var errSendAgain = apperrs.Retryable(errors.New("the mail was not filed; send it again"))

// sendAgain logs why a mail was not filed and is errSendAgain: what failed is this server's to know.
func (s *Service) sendAgain(ctx context.Context, cause error) error {
	s.cfg.Logger.ErrorContext(ctx, "inbound mail not filed", "error", cause)
	return errSendAgain
}

// receivedBefore answers a mail that came before: with what it filed or posted, or by asking for it again while a crash
// may have left it with neither.
func (s *Service) receivedBefore(ctx context.Context, r Receipt) (Receipt, error) {
	if r.TicketID == "" && r.MessageID == "" {
		return Receipt{}, s.sendAgain(ctx, errors.New("an earlier post of it was cut off"))
	}
	return r, nil
}

// turnWait is how long a mail posted again waits for its first post to finish.
const turnWait = 20 * time.Second

// takeTurn lets one post of a mail through at a time: a relay whose connection dropped posts again while the first post
// is still being filed, and must hear how that ended. done ends the turn.
func (s *Service) takeTurn(ctx context.Context, sum [sha256.Size]byte) (done func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, turnWait)
	defer cancel()
	for {
		mine := make(chan struct{})
		other, busy := s.receiving.LoadOrStore(sum, mine)
		if !busy {
			return func() { s.receiving.Delete(sum); close(mine) }, nil
		}
		select {
		case <-other.(chan struct{}): //nolint:forcetypeassert // only this function stores here
		case <-ctx.Done():
			return nil, errSendAgain
		}
	}
}

// file files a mail whose signature held.
func (s *Service) file(ctx context.Context, in Inbound, recipient string, raw []byte) (Receipt, error) {
	projectID, reason, err := s.addressee(ctx, in.Address, recipient)
	if err != nil {
		return Receipt{}, err
	}
	if reason != "" {
		return s.dropped(ctx, "", reason)
	}
	m, err := mail.ParseInbound(raw)
	if err != nil {
		return Receipt{}, err
	}
	if m.From == "" {
		return s.dropped(ctx, projectID, "the mail names no sender")
	}
	if m.Automatic != "" {
		return s.dropped(ctx, projectID, m.Automatic)
	}
	own, err := s.fromItself(ctx, in.Address, m.From)
	if err != nil {
		return Receipt{}, err
	}
	if own {
		return s.dropped(ctx, projectID, "it came from this instance's own address")
	}
	now := s.cfg.Now().UTC()
	claim := Claim{MessageID: m.MessageID, ProjectID: projectID, Sender: m.From, TicketID: ids.From("mailed-ticket\x00" + m.MessageID), At: now}
	filed, err := s.cfg.Repo.Claim(ctx, claim, hourCaps(now))
	var capped CapError
	if errors.As(err, &capped) {
		return s.dropped(ctx, projectID, capped.Error())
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
	return s.fileClaimed(ctx, claim, m)
}

func (s *Service) fileClaimed(ctx context.Context, claim Claim, m mail.Inbound) (Receipt, error) {
	projectID := claim.ProjectID
	ticketID, err := s.desk.FileMail(ctx, Filing{TicketID: claim.TicketID, ProjectID: projectID, Title: title(m), Body: body(m), Sender: m.From, Attachments: m.Attachments})
	if ticketID == "" {
		var lost error
		if ticketID, lost = s.cfg.Repo.Failed(ctx, claim); ticketID == "" {
			return Receipt{}, s.sendAgain(ctx, errors.Join(err, lost))
		}
	}
	if err != nil {
		s.cfg.Logger.WarnContext(ctx, "mail filed without all its files", "project_id", projectID, "ticket_id", ticketID, "error", err)
	}
	// The ticket is there, so the relay hears so; a later post of the mail finds it by its id.
	if err := s.cfg.Repo.Filed(ctx, m.MessageID, ticketID); err != nil {
		s.cfg.Logger.ErrorContext(ctx, "filed mail not recorded", "ticket_id", ticketID, "error", err)
	}
	return Receipt{Outcome: OutcomeFiled, TicketID: ticketID}, nil
}

// hourCaps are the hourly caps counted back from now, which filed tickets and posted replies share.
func hourCaps(now time.Time) Caps {
	return Caps{Since: now.Add(-time.Hour), TriesSince: now.Add(-TryWindow), StaleBefore: now.Add(-StaleClaim), PerSender: PerSenderHour, PerProject: PerProjectHour, PerInstance: PerInstanceHour}
}

// addressee is the project whose address the mail was sent to, or the reason no project takes it.
func (s *Service) addressee(ctx context.Context, inbound, recipient string) (projectID, reason string, err error) {
	token, ok := addressToken(inbound, recipient)
	if !ok {
		return "", "the recipient is not a project's address", nil
	}
	projectID, err = s.cfg.Repo.ProjectByToken(ctx, token)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", "no project has this address, or it was turned off", nil
	}
	return projectID, "", err
}

// fromItself is mail sent from the instance's sending address or a project's own address, which a forward rule returned.
func (s *Service) fromItself(ctx context.Context, inbound, from string) (bool, error) {
	if _, project := addressToken(inbound, from); project || strings.EqualFold(inbound, from) {
		return true, nil
	}
	fields, err := s.cfg.Connector.Fields(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sender, err := netmail.ParseAddress(fields["from"])
	return err == nil && strings.EqualFold(sender.Address, from), nil
}

// dropped logs why a mail filed nothing, without its sender or text, and counts it against its project, whose managers
// the first drop in an hour tells.
func (s *Service) dropped(ctx context.Context, projectID, reason string) (Receipt, error) {
	s.cfg.Logger.InfoContext(ctx, "inbound mail dropped", "project_id", projectID, "reason", reason)
	if projectID == "" {
		return Receipt{Outcome: OutcomeDropped, Reason: reason}, nil
	}
	ev := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMailDropped, Payload: MailDroppedEvent{ProjectID: projectID, Reason: reason}}
	if err := s.cfg.Repo.Dropped(ctx, projectID, s.cfg.Now().UTC(), ev); err != nil {
		return Receipt{}, err
	}
	return Receipt{Outcome: OutcomeDropped, Reason: reason}, nil
}

// signedHeaders checks the timestamp is fresh and the signature is a sha256 hex digest, from the headers alone.
func signedHeaders(d Delivery, now time.Time) ([]byte, error) {
	unix, err := strconv.ParseInt(strings.TrimSpace(d.Timestamp), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: the timestamp is missing", apperrs.ErrUnauthorized)
	}
	if skew := now.Sub(time.Unix(unix, 0)); skew > MaxSkew || skew < -MaxSkew {
		return nil, fmt.Errorf("%w: the timestamp is more than 5 minutes off", apperrs.ErrUnauthorized)
	}
	sig, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(d.Signature), "sha256="))
	if err != nil || len(sig) != sha256.Size {
		return nil, fmt.Errorf("%w: the signature is not sha256= and 64 hex digits", apperrs.ErrUnauthorized)
	}
	return sig, nil
}

// mac is the relay's HMAC-SHA256 over "timestamp\nrecipient\nraw mail".
func mac(secret string, d Delivery, raw []byte) []byte {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(d.Timestamp + "\n" + d.Recipient + "\n"))
	h.Write(raw)
	return h.Sum(nil)
}

// addressToken reads the token from base+token@domain, given base@domain.
func addressToken(inbound, recipient string) (string, bool) {
	a, err := netmail.ParseAddress(strings.TrimSpace(recipient))
	if err != nil {
		return "", false
	}
	at, wantAt := strings.LastIndex(a.Address, "@"), strings.LastIndex(inbound, "@")
	if at < 0 || wantAt < 0 || !strings.EqualFold(a.Address[at:], inbound[wantAt:]) {
		return "", false
	}
	base, token, ok := strings.Cut(a.Address[:at], "+")
	if !ok || token == "" || !strings.EqualFold(base, inbound[:wantAt]) {
		return "", false
	}
	return strings.ToLower(token), true
}

// title is the mail's subject, or who sent it when it has none.
func title(m mail.Inbound) string {
	if m.Subject != "" {
		return m.Subject
	}
	return "Mail from " + m.From
}

// body shows the mail as it arrived inside a code block, so nothing in it renders as markdown, a link or a mention.
func body(m mail.Inbound) string {
	var text strings.Builder
	fmt.Fprintf(&text, "From: %s\n", m.FromHeader)
	if !m.Date.IsZero() {
		fmt.Fprintf(&text, "Date: %s\n", m.Date.Format(time.RFC1123Z))
	}
	fmt.Fprintf(&text, "Subject: %s\n\n%s", m.Subject, m.Text)
	var b strings.Builder
	b.WriteString("Filed from an email. The sender is what the mail says; nothing checked it.\n\n")
	b.WriteString(fence.Block("text", text.String()) + "\n")
	if m.TextCut {
		fmt.Fprintf(&b, "\nThe text was cut at %d KB.\n", mail.MaxText>>10)
	}
	if m.Dropped > 0 {
		fmt.Fprintf(&b, "\n%d more attachments were left out; a mail files at most %d.\n", m.Dropped, mail.MaxAttachments)
	}
	return b.String()
}
