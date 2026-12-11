package botwebhook

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// fakeMailbox is inbound mail turned on at tickets@example.com, or off.
type fakeMailbox struct{ off bool }

func (f fakeMailbox) ChannelAddress(_ context.Context, token string) (string, error) {
	if f.off {
		return "", nil
	}
	return "tickets+c-" + token + "@example.com", nil
}

// fakeFiles stores every file but one named "broken.bin"; day is what the conversation's mailed files stored at dayAt
// hold, counted from since as the store counts them (a zero dayAt is always inside the window).
type fakeFiles struct {
	stored []string
	day    int64
	dayAt  time.Time
}

func (f *fakeFiles) StoredSince(_ context.Context, _ string, since time.Time) (int64, error) {
	if !f.dayAt.IsZero() && f.dayAt.Before(since) {
		return 0, nil
	}
	return f.day, nil
}

func (f *fakeFiles) AttachToConversation(_ context.Context, _, name string, _ []byte) (string, error) {
	if name == "broken.bin" {
		return "", errors.New("disk full")
	}
	f.stored = append(f.stored, name)
	return fmt.Sprintf("att-%d", len(f.stored)), nil
}

func TestCreateEmail_HasAnAddressOnlyWhileInboundMailIsOn_AndRegenerateAndDeleteEndIt(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	_, err := s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "no address while inbound mail is not wired")
	s.mailbox = fakeMailbox{off: true}
	_, err = s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "no address while inbound mail is off")
	s.mailbox = fakeMailbox{}
	_, err = s.CreateEmail(as(reader), "c-eng", "Vendor mail", "", nil)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "only a bot manager makes an address")
	_, err = s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", []string{"not an address"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	b, err := s.CreateEmail(as(editor), "c-dm", "Vendor mail", "", []string{" Alice@Example.com", "@example.org", "alice@example.com"})
	require.NoError(t, err)
	assert.Equal(t, KindEmail, b.Kind)
	assert.Empty(t, b.URL, "an email bot's URL takes no posts, so none is shown")
	assert.Equal(t, "tickets+c-"+b.MailToken+"@example.com", b.Address)
	assert.Equal(t, []string{"alice@example.com", "@example.org"}, b.Senders)
	target, err := s.MailTarget(context.Background(), b.MailToken)
	require.NoError(t, err)
	assert.Equal(t, b.ID, target.ID)
	_, err = s.MailTarget(as(editor), b.MailToken)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a person never looks a bot up by its address")
	_, err = s.Authenticate(context.Background(), b.ID, tokenOf(t, repo, b.ID))
	require.ErrorIs(t, err, ErrUnknownWebhook, "an email bot's webhook URL takes no posts")

	webhook := mustCreate(t, s, "CI")
	_, err = s.Update(as(editor), webhook.ID, Changes{Senders: &[]string{"alice@example.com"}})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	next, err := s.Update(as(editor), b.ID, Changes{Regenerate: true})
	require.NoError(t, err)
	assert.NotEqual(t, b.Address, next.Address)
	_, err = s.MailTarget(context.Background(), b.MailToken)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a regenerated address ends the old one at once")

	_, err = s.Delete(as(everyone), b.ID)
	require.NoError(t, err)
	_, err = s.MailTarget(context.Background(), next.MailToken)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a deleted bot's address takes no mail")
	restored, err := s.Update(as(editor), b.ID, Changes{Deleted: new(false)})
	require.NoError(t, err)
	assert.NotEmpty(t, restored.Address)
	assert.NotEqual(t, next.Address, restored.Address, "a restore makes a new address")
}

func TestPostMail_PostsAsTheSenderViaEmailOnce_WithItsFilesLinkedByEscapedName(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	s.mailbox = fakeMailbox{}
	files := &fakeFiles{}
	s.files = files
	poster := s.poster.(*fakePoster)
	b, err := s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.NoError(t, err)
	webhook := mustCreate(t, s, "CI")

	_, err = s.PostMail(as(editor), b.ID, MailPost{Sender: "alice@example.com", Body: "x", Key: "m1"})
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a person never posts as an email bot")
	_, err = s.PostMail(context.Background(), webhook.ID, MailPost{Sender: "alice@example.com", Body: "x", Key: "m1"})
	require.ErrorIs(t, err, ErrUnknownWebhook)

	p := MailPost{Sender: "alice@example.com", Body: "fenced\n", Key: "m1@example.com", Files: []mail.Attachment{
		{Name: "a](https://example.com) @bob.pdf", Data: []byte("pdf")}, {Name: "broken.bin", Data: []byte("x")},
	}}
	id, err := s.PostMail(context.Background(), b.ID, p)
	require.Error(t, err, "a file that failed is said")
	require.NotEmpty(t, id, "the mail posted without it")
	require.Len(t, poster.posts, 1)
	got := poster.posts[0]
	assert.Equal(t, id, got.ID)
	assert.Equal(t, "alice@example.com", got.Name)
	assert.True(t, got.Mailed, "it reads as mail by its kind")
	assert.Empty(t, got.Mentionable, "no handle in mail mentions anyone")
	assert.Equal(t, "fenced\n\nFiles:\n[a\\]\\(https://example.com\\) @bob.pdf](/api/attachments/att-1)\n"+
		"\n1 file was left out: a mail keeps 10 MB of files, and a conversation 200 MB of mailed files a day.\n", got.Body, "the file that failed is said")

	poster.err = apperrs.ErrConflict
	again, err := s.PostMail(context.Background(), b.ID, MailPost{Sender: "alice@example.com", Body: "fenced\n", Key: "m1@example.com"})
	require.NoError(t, err)
	assert.Equal(t, id, again, "the same mail posts once")
}

// TestCreate_TakesAKnownKindAndSendersOnlyForEmail: what the HTTP and MCP adapters pass reaches the right create, or
// is refused before anything is made.
func TestCreate_TakesAKnownKindAndSendersOnlyForEmail(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	s.mailbox = fakeMailbox{}
	_, err := s.create(as(editor), "c-eng", "Fax", "", "fax", nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = s.create(as(editor), "c-eng", "CI", "", "", []string{"alice@example.com"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a webhook bot takes no senders")
	assert.Empty(t, repo.bots)

	b, err := s.create(as(editor), "c-eng", "CI", "", "", nil)
	require.NoError(t, err)
	assert.Equal(t, KindWebhook, b.Kind)
	assert.NotEmpty(t, b.URL)
	e, err := s.create(as(editor), "c-eng", "Vendor mail", "", KindEmail, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, e.Address)
}

// TestPostMail_ABotWhoseMakerMayNotPostStoresNothing: the posting check comes before any file is stored, so a stopped
// bot's address can't fill the disk however often a mail is delivered.
func TestPostMail_ABotWhoseMakerMayNotPostStoresNothing(t *testing.T) {
	s := newTestService(newFakeRepo())
	s.mailbox = fakeMailbox{}
	files := &fakeFiles{}
	s.files = files
	poster := s.poster.(*fakePoster)
	b, err := s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.NoError(t, err)
	poster.stopped = map[string]string{editor: "Stopped: alice can't post in #eng"}

	for range 3 {
		_, err = s.PostMail(context.Background(), b.ID, MailPost{Sender: "x@example.com", Body: "b\n", Key: "m1", Files: []mail.Attachment{{Name: "a.bin", Data: []byte("x")}}})
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	}
	assert.Empty(t, files.stored)
	assert.Empty(t, poster.posts)
}

// TestPostMail_LeavesFilesOutPastTheirCaps_AndCountsThem: a mail keeps 10 MB of files and a channel 200 MB a day; past
// either the mail still posts, says how many files it left out, and the bot counts them.
func TestPostMail_LeavesFilesOutPastTheirCaps_AndCountsThem(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo)
	s.mailbox = fakeMailbox{}
	files := &fakeFiles{}
	s.files = files
	b, err := s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.NoError(t, err)
	big := make([]byte, 6<<20)
	p := MailPost{Sender: "x@example.com", Body: "b\n", Key: "m1", Files: []mail.Attachment{{Name: "a.bin", Data: big}, {Name: "b.bin", Data: big}, {Name: "c.txt", Data: []byte("x")}}}

	_, err = s.PostMail(context.Background(), b.ID, p)
	require.NoError(t, err)
	assert.Equal(t, []string{"a.bin", "c.txt"}, files.stored, "a mail's files stop at 10 MB in all")
	poster := s.poster.(*fakePoster)
	assert.Contains(t, poster.posts[0].Body, "1 file was left out")

	files.day = MaxMailedFilesDay
	p.Key = "m2"
	_, err = s.PostMail(context.Background(), b.ID, p)
	require.NoError(t, err)
	assert.Len(t, files.stored, 2, "a channel's day of mailed files is full")
	assert.Contains(t, poster.posts[1].Body, "3 files were left out")
	got, err := s.List(as(editor), "c-eng", false)
	require.NoError(t, err)
	assert.Equal(t, 4, got[0].FilesLeftOutLastHour)

	for age, kept := range map[time.Duration]int{23 * time.Hour: 0, 25 * time.Hour: 2} {
		files.stored, files.dayAt = nil, s.now().Add(-age)
		p.Key = "m-" + age.String()
		_, err = s.PostMail(context.Background(), b.ID, p)
		require.NoError(t, err)
		assert.Len(t, files.stored, kept, "a day full of files stored %s ago", age)
	}
}

// TestCreateEmail_TheAddressIsMaskedInTrails: an agent's result naming the address keeps its token out of the trail.
func TestCreateEmail_TheAddressIsMaskedInTrails(t *testing.T) {
	s := newTestService(newFakeRepo())
	s.mailbox = fakeMailbox{}
	b, err := s.CreateEmail(as(editor), "c-eng", "Vendor mail", "", nil)
	require.NoError(t, err)
	out, n := redact.Secrets(`{"address":"` + b.Address + `"}`)
	assert.Positive(t, n)
	assert.False(t, strings.Contains(out, b.MailToken), out)
}
