package botwebhook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// MailPost is one mail an email bot posts: who it claims to be from, its fenced body, its Message-ID and its files.
type MailPost struct {
	Sender string
	Body   string
	Key    string
	Files  []mail.Attachment
}

// MailTarget is the live email bot whose address carries token, for the server's own inbound mail; a person's call is
// refused.
func (s *Service) MailTarget(ctx context.Context, token string) (*Bot, error) {
	if err := permissions.Ungated(ctx); err != nil {
		return nil, err
	}
	b, err := s.repo.GetByMailToken(ctx, strings.ToLower(strings.TrimSpace(token)))
	if err != nil {
		return nil, fmt.Errorf("get bot by mail address: %w", err)
	}
	return b, nil
}

// PostMail posts a mail into an email bot's conversation as the bot, showing the sender's address and via email, its
// files stored there first and listed by escaped name. No mention is parsed, so it pages nobody and starts no @Agent
// turn. The same Key posts once: posting it again answers the same message id. It answers the id also when a file
// failed, with that error.
func (s *Service) PostMail(ctx context.Context, botID string, p MailPost) (string, error) {
	if err := permissions.Ungated(ctx); err != nil {
		return "", err
	}
	b, err := s.repo.Get(ctx, botID)
	if err != nil {
		return "", fmt.Errorf("get bot %s: %w", botID, err)
	}
	if b.DeletedAt != nil || b.Kind != KindEmail {
		return "", ErrUnknownWebhook
	}
	// Every refusal comes before a file is stored, so a stopped bot's address never fills the disk.
	stopped, err := s.poster.Stopped(ctx, b.ConversationID, b.CreatedBy)
	if err != nil {
		return "", fmt.Errorf("can bot %s post: %w", b.ID, err)
	}
	if stopped != "" {
		return "", fmt.Errorf("%w: %s", apperrs.ErrForbidden, stopped)
	}
	id := ids.From("mailed-post\x00" + b.ID + "\x00" + p.Key)
	// shortcut: a relay retry after a crash between the claim and the post stores the files again; fine until that is seen.
	body, left, filesErr := s.withFiles(ctx, b.ConversationID, p)
	_, _, err = s.poster.PostBotMessage(ctx, Post{
		ID: id, ConversationID: b.ConversationID, BotID: b.ID, CreatorID: b.CreatedBy, Name: p.Sender, AvatarURL: avatarPath(b),
		Body: body, Mailed: true, Audit: "mail to the bot's address",
	})
	if errors.Is(err, apperrs.ErrConflict) {
		return id, nil
	}
	if err != nil {
		return "", fmt.Errorf("post mail as bot %s: %w", b.ID, err)
	}
	if left == 0 {
		return id, filesErr
	}
	return id, errors.Join(filesErr, s.repo.FilesLeftOut(ctx, b.ID, left, s.now().UTC()))
}

// markdownText escapes a name a stranger chose, so it reads as text inside a link and never forms one of its own.
var markdownText = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "(", `\(`, ")", `\)`, "*", `\*`, "_", `\_`, "`", "\\`",
	"<", `\<`, "!", `\!`, "\n", " ", "\r", " ").Replace

// withFiles stores the mail's files in the conversation and lists them under the body, a whole line each, which readers
// show as a file to download. A mail keeps MaxMailedFiles of files and a conversation MaxMailedFilesDay a day; past
// either, or when storing fails, a file is left out and the body says how many were.
func (s *Service) withFiles(ctx context.Context, conversationID string, p MailPost) (body string, left int, err error) {
	if len(p.Files) == 0 || s.files == nil {
		return p.Body, 0, nil
	}
	today, err := s.files.StoredSince(ctx, conversationID, s.now().Add(-24*time.Hour))
	if err != nil {
		return p.Body + leftOut(len(p.Files)), len(p.Files), err
	}
	var links []string
	var errs []error
	var kept int64
	for _, f := range p.Files {
		size := int64(len(f.Data))
		if kept+size > MaxMailedFiles || today+size > MaxMailedFilesDay {
			left++
			continue
		}
		id, err := s.files.AttachToConversation(ctx, conversationID, f.Name, f.Data)
		if err != nil {
			errs, left = append(errs, fmt.Errorf("attach %s: %w", f.Name, err)), left+1
			continue
		}
		kept, today = kept+size, today+size
		links = append(links, "["+markdownText(cmp.Or(f.Name, "file"))+"](/api/attachments/"+id+")")
	}
	body = p.Body
	if len(links) > 0 {
		body += "\nFiles:\n" + strings.Join(links, "\n") + "\n"
	}
	return body + leftOut(left), left, errors.Join(errs...)
}

// leftOut is the line saying how many files a mailed post left out, or nothing.
func leftOut(n int) string {
	if n == 0 {
		return ""
	}
	count := fmt.Sprintf("%d files were", n)
	if n == 1 {
		count = "1 file was"
	}
	return fmt.Sprintf("\n%s left out: a mail keeps %d MB of files, and a conversation %d MB of mailed files a day.\n", count, MaxMailedFiles>>20, MaxMailedFilesDay>>20)
}
