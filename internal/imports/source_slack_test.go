package imports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// slackZip builds an export as Slack lays it out: channels.json, users.json and a folder of day files per channel.
func slackZip(t *testing.T, files map[string]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, v := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		require.NoError(t, json.NewEncoder(w).Encode(v))
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// acmeExport is two public channels and an archived one; general holds a join notice, a mention, a link, a file and
// a thread reply over two days.
func acmeExport(t *testing.T) []byte {
	return slackZip(t, map[string]any{
		"channels.json": []map[string]any{
			{"id": "C1", "name": "general"}, {"id": "C2", "name": "design"}, {"id": "C3", "name": "old", "is_archived": true},
		},
		"users.json": []map[string]any{
			{"id": "U1", "name": "alice", "profile": map[string]string{"real_name": "Alice Doe"}},
			{"id": "U2", "name": "bob", "real_name": "Bob Lee"},
		},
		"general/2024-03-01.json": []map[string]any{
			{"type": "message", "subtype": "channel_join", "user": "U2", "text": "<@U2> has joined the channel", "ts": "1709280000.000100"},
			{"type": "message", "user": "U1", "text": "Hi <@U2>, plan is <https://example.com/plan|here> &amp; <!here>", "ts": "1709280060.000200"},
		},
		"general/2024-03-02.json": []map[string]any{
			{"type": "message", "user": "U2", "text": "Agreed", "ts": "1709366400.000300", "thread_ts": "1709280060.000200", "parent_user_id": "U1"},
			{"type": "message", "user": "U1", "text": "", "ts": "1709366460.000400",
				"files": []map[string]string{{"name": "spec.pdf", "title": "Spec", "permalink": "https://acme.slack.example.com/files/spec"}}},
		},
		"design/2024-03-01.json": []map[string]any{{"type": "message", "user": "U2", "text": "Mockups soon", "ts": "1709280100.000500"}},
		"old/2024-01-01.json":    []map[string]any{{"type": "message", "user": "U1", "text": "Archived talk", "ts": "1704067200.000600"}},
	})
}

// fakeChat keeps channels by name, refusing one taken ignoring case, and the messages posted, refusing an id twice.
type fakeChat struct {
	mu       sync.Mutex
	channels map[string]string
	posts    []NewMessage
}

func (c *fakeChat) CreateChannel(_ context.Context, _, name string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, taken := c.channels[strings.ToLower(name)]; taken {
		return "", apperrs.ErrConflict
	}
	id := "conv-" + name
	c.channels[strings.ToLower(name)] = id
	return id, nil
}

func (c *fakeChat) Post(_ context.Context, m NewMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range c.posts {
		if p.ID == m.ID {
			return apperrs.ErrConflict
		}
	}
	c.posts = append(c.posts, m)
	return nil
}

func newSlackService(t *testing.T) (*Service, *fakeRepo, *fakeChat, string) {
	t.Helper()
	repo, chat, dir := newFakeRepo(), &fakeChat{channels: map[string]string{"general": "conv-general"}}, t.TempDir()
	svc := NewService(Deps{
		Repo: repo, Owners: fakeOwners{owner: testOwner}, Projects: fakeProjects{testProject: testWorkspace},
		Board: &fakeBoard{}, People: fakePeople{}, Desk: newFakeDesk(), Chat: chat, Uploads: dir, Files: fakeFiles{},
		Sources: map[string]Source{SourceSlack: NewSlackSource()},
	})
	return svc, repo, chat, dir
}

// runSlack uploads export, scans it, confirms it and writes it, returning the import as it ended.
func runSlack(t *testing.T, svc *Service, repo *fakeRepo, export []byte) Import {
	t.Helper()
	from, err := svc.Upload(as(testOwner), testProject, bytes.NewReader(export))
	require.NoError(t, err)
	imp, err := svc.Start(as(testOwner), Start{Source: SourceSlack, ProjectID: testProject, From: from})
	require.NoError(t, err)
	svc.Pass(t.Context())
	require.Equal(t, StateReady, repo.stored(imp.ID).State, repo.stored(imp.ID).Report.Error)
	_, err = svc.Confirm(as(testOwner), imp.ID)
	require.NoError(t, err)
	svc.Pass(t.Context())
	return repo.stored(imp.ID)
}

func TestUpload_RefusesWhatItCannotKeep(t *testing.T) {
	svc, _, _, dir := newSlackService(t)
	_, err := svc.Upload(as("u-writer"), testProject, bytes.NewReader(acmeExport(t)))
	assert.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = svc.Upload(as(testOwner), testProject, strings.NewReader("name,text\nalice,hi\n"))
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a file that is not a zip")
	_, err = svc.Upload(as(testOwner), "", bytes.NewReader(acmeExport(t)))
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
	left, err := os.ReadDir(filepath.Join(dir, testWorkspace))
	require.NoError(t, err)
	assert.Empty(t, left, "a refused upload leaves no file behind")

	noUploads, _ := newTestService(fakeSource{})
	_, err = noUploads.Upload(as(testOwner), testProject, bytes.NewReader(acmeExport(t)))
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestSlackImport_FailsOnAFromThatIsNoUpload(t *testing.T) {
	svc, repo, _, _ := newSlackService(t)
	for _, from := range []string{"../../etc/passwd", "01a25229-ae34-7e77-9f0c-23fd6fb99a90"} {
		imp, err := svc.Start(as(testOwner), Start{Source: SourceSlack, ProjectID: testProject, From: from})
		require.NoError(t, err)
		svc.Pass(t.Context())
		got := repo.stored(imp.ID)
		assert.Equal(t, StateFailed, got.State, from)
		assert.Contains(t, got.Report.Error, "upload", from)
	}
}

func TestSlackSource_ScanCountsPublicChannelsMessagesAndAuthors(t *testing.T) {
	svc, repo, chat, _ := newSlackService(t)
	from, err := svc.Upload(as(testOwner), testProject, bytes.NewReader(acmeExport(t)))
	require.NoError(t, err)
	imp, err := svc.Start(as(testOwner), Start{Source: SourceSlack, ProjectID: testProject, From: from})
	require.NoError(t, err)
	svc.Pass(t.Context())

	got := repo.stored(imp.ID)
	require.Equal(t, StateReady, got.State, got.Report.Error)
	assert.Equal(t, 2, got.Report.Channels)
	assert.Equal(t, 1, got.Report.Archived, "the archived channel is counted, not imported")
	assert.Equal(t, 4, got.Report.Messages, "the join notice is left out")
	assert.Equal(t, 2, got.Report.Authors)
	assert.Equal(t, 4, got.Total)
	assert.Empty(t, chat.posts, "a scan writes nothing")
}

func TestSlackImport_PostsIntoNewChannelsAsStrangersAndSkipsOnARerun(t *testing.T) {
	svc, repo, chat, dir := newSlackService(t)
	done := runSlack(t, svc, repo, acmeExport(t))

	require.Equal(t, StateCompleted, done.State, done.Report.Error)
	assert.Equal(t, 4, done.Done)
	assert.Equal(t, map[string]string{"general": "conv-general", "general-slack": "conv-general-slack", "design": "conv-design"}, chat.channels,
		"an import never writes into a channel people already use")
	require.Len(t, chat.posts, 4)
	byBody := map[string]NewMessage{}
	for _, p := range chat.posts {
		byBody[p.Body] = p
		assert.Equal(t, SourceSlack, p.Via)
	}
	first := byBody["Hi @Bob Lee, plan is [here](https://example.com/plan) & here"]
	assert.Equal(t, "conv-general-slack", first.ChannelID)
	assert.Equal(t, "Alice Doe", first.Name)
	assert.Equal(t, time.Date(2024, 3, 1, 8, 1, 0, 200_000, time.UTC), first.At, "a message keeps when it was written")
	assert.Contains(t, byBody, "> Reply in a thread started by Alice Doe\n\nAgreed")
	assert.Contains(t, byBody, "File: [Spec](https://acme.slack.example.com/files/spec)")
	assert.Equal(t, "conv-design", byBody["Mockups soon"].ChannelID)
	left, err := os.ReadDir(filepath.Join(dir, testWorkspace))
	require.NoError(t, err)
	assert.Empty(t, left, "the export is deleted once its import ends")

	again := runSlack(t, svc, repo, acmeExport(t))
	require.Equal(t, StateCompleted, again.State, again.Report.Error)
	assert.Equal(t, 4, again.Report.Skipped)
	assert.Len(t, chat.posts, 4, "a re-run posts nothing twice")
	assert.Len(t, chat.channels, 3, "a re-run reuses the channels the first one made")
}

// countingReaderAt counts the bytes an export hands out.
type countingReaderAt struct {
	r    io.ReaderAt
	read atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.r.ReadAt(p, off)
	c.read.Add(int64(n))
	return n, err
}

// stopSink stops the import at the first message, noting how much of the export had been read by then.
type stopSink struct {
	recordingSink
	src     *countingReaderAt
	readAt  int64
	stopped error
}

func (s *stopSink) Message(context.Context, Message) error {
	s.readAt = s.src.read.Load()
	return s.stopped
}

func TestSlackSource_HandsOverTheFirstMessageBeforeReadingTheRestOfALargeDay(t *testing.T) {
	day := make([]map[string]any, 20_000)
	for i := range day {
		day[i] = map[string]any{"type": "message", "user": "U1", "text": fmt.Sprintf("message %d of a busy day", i), "ts": fmt.Sprintf("1709280000.%06d", i)}
	}
	export := slackZip(t, map[string]any{"channels.json": []map[string]any{{"id": "C1", "name": "general"}}, "general/2024-03-01.json": day})
	counter := &countingReaderAt{r: bytes.NewReader(export)}
	src := &SlackSource{open: func(string) (io.ReaderAt, int64, io.Closer, error) {
		return counter, int64(len(export)), io.NopCloser(nil), nil
	}}
	sink := &stopSink{src: counter, stopped: errStopped}

	err := src.Import(t.Context(), Job{File: "export.zip"}, sink)

	require.ErrorIs(t, err, errStopped)
	require.Greater(t, len(export), 1<<20)
	assert.Less(t, sink.readAt, int64(128<<10), "the first message arrives after reading a sliver of a %d-byte export", len(export))
}
