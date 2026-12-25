package attachments

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var fixedNow = time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)

// pngBytes is the PNG magic header, enough for http.DetectContentType to say image/png.
var pngBytes = []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 16))

type fakeRepo struct {
	items     map[string]*Attachment
	order     []string
	events    []eventbus.OutboxEvent
	createErr error
	getErr    error
	listErr   error
	deleteErr error
	// gets and lists count reads, for the tests that guard how many one check makes.
	gets, lists int
}

func newFakeRepo() *fakeRepo { return &fakeRepo{items: map[string]*Attachment{}} }

func (f *fakeRepo) Create(_ context.Context, a *Attachment, evts ...eventbus.OutboxEvent) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.items[a.ID] = a
	f.events = append(f.events, evts...)
	f.order = append(f.order, a.ID)
	return nil
}

func (f *fakeRepo) GetByID(_ context.Context, id string) (*Attachment, error) {
	f.gets++
	if f.getErr != nil {
		return nil, f.getErr
	}
	a, ok := f.items[id]
	if !ok {
		return nil, apperrs.ErrNotFound
	}
	return a, nil
}

func (f *fakeRepo) ListByOwner(_ context.Context, owner Owner) ([]*Attachment, error) {
	f.lists++
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []*Attachment
	for _, id := range f.order {
		if a := f.items[id]; a.Owner() == owner {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeRepo) ServerFilesSince(_ context.Context, conversationID string, since time.Time) (int64, error) {
	var n int64
	for _, a := range f.items {
		if a.ConversationID == conversationID && a.UploadedBy == "" && !a.CreatedAt.Before(since) {
			n += a.Size
		}
	}
	return n, nil
}

func (f *fakeRepo) Delete(_ context.Context, id string, evts ...eventbus.OutboxEvent) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if _, ok := f.items[id]; !ok {
		return apperrs.ErrNotFound
	}
	delete(f.items, id)
	f.events = append(f.events, evts...)
	return nil
}

type fakeAccess struct {
	can bool
	// reads answers docs:read alone, for someone who reads the doc and holds nothing else on it.
	reads  bool
	canErr error
	calls  []permissions.Action
}

func (f *fakeAccess) Can(_ context.Context, _, _ string, action permissions.Action) (bool, error) {
	f.calls = append(f.calls, action)
	return f.can || (f.reads && action == permissions.DocsRead), f.canErr
}

type fakeMemoryAccess struct {
	can    bool
	canErr error
	calls  []permissions.Action
}

func (f *fakeMemoryAccess) Can(_ context.Context, _, _ string, action permissions.Action) (bool, error) {
	f.calls = append(f.calls, action)
	return f.can, f.canErr
}

// fakeTickets answers a ticket check: a hidden ticket is not found, a read-only one refuses writes.
type fakeTickets struct {
	hidden   map[string]bool
	readOnly map[string]bool
}

func (f *fakeTickets) RequireTicket(_ context.Context, ticketID string, action permissions.Action) error {
	if f.hidden[ticketID] {
		return apperrs.ErrNotFound
	}
	if f.readOnly[ticketID] && action != permissions.TicketsRead {
		return apperrs.ErrForbidden
	}
	return nil
}

func newTestService(repo *fakeRepo, access AccessChecker) *Service {
	return newTestServiceWithMemoryAccess(repo, access, &fakeMemoryAccess{can: true})
}

func newTestServiceWithMemoryAccess(repo *fakeRepo, access AccessChecker, memoryAccess MemoryAccessChecker) *Service {
	s := NewService(repo, access, memoryAccess)
	s.SetConversations(fakeConversations{"conv-1": nil})
	s.SetTicketAccess(&fakeTickets{})
	s.now = func() time.Time { return fixedNow }
	return s
}

// fakeConversations answers a conversation read from its map; an id it does not hold reads as not found, and a
// "note:<attachment id>" key marks that file as a note's.
type fakeConversations map[string]error

func (f fakeConversations) RequireRead(_ context.Context, conversationID string) error {
	err, ok := f[conversationID]
	if !ok {
		return apperrs.ErrNotFound
	}
	return err
}

// RequireFileManager answers a "manage:<conversation id>" key, so a test names who manages a conversation's bots.
func (f fakeConversations) RequireFileManager(_ context.Context, conversationID string) error {
	err, ok := f["manage:"+conversationID]
	if !ok {
		return apperrs.ErrForbidden
	}
	return err
}

func (f fakeConversations) IsNoteFile(_ context.Context, _, attachmentID string) (bool, error) {
	_, ok := f["note:"+attachmentID]
	return ok, nil
}

func testCtx() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "user-1"})
}

func TestUpload_Validation(t *testing.T) {
	tests := []struct {
		name    string
		ctx     context.Context
		owner   Owner
		data    []byte
		wantErr error
	}{
		{"no actor", context.Background(), Owner{TicketID: "t-1"}, pngBytes, apperrs.ErrUnauthorized},
		{"no owner", testCtx(), Owner{}, pngBytes, apperrs.ErrInvalid},
		{"both owners", testCtx(), Owner{DocID: "d-1", TicketID: "t-1"}, pngBytes, apperrs.ErrInvalid},
		{"doc and conversation", testCtx(), Owner{DocID: "d-1", ConversationID: "c-1"}, pngBytes, apperrs.ErrInvalid},
		{"memory and doc", testCtx(), Owner{MemoryID: "m-1", DocID: "d-1"}, pngBytes, apperrs.ErrInvalid},
		{"empty file", testCtx(), Owner{TicketID: "t-1"}, nil, apperrs.ErrInvalid},
		{"oversized file", testCtx(), Owner{TicketID: "t-1"}, make([]byte, MaxSize+1), apperrs.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestService(newFakeRepo(), &fakeAccess{can: true})
			_, err := s.Upload(tt.ctx, tt.owner, "shot.png", tt.data)
			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUpload_TicketAttachment_SniffsTypeAndCleansName(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: false})

	a, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, `C:\Users\oscar\..\shot.png`, pngBytes)
	require.NoError(t, err)
	assert.Equal(t, "image/png", a.ContentType)
	assert.Equal(t, "shot.png", a.Name)
	assert.Equal(t, int64(len(pngBytes)), a.Size)
	assert.Equal(t, "user-1", a.UploadedBy)
	assert.Equal(t, fixedNow, a.CreatedAt)
	assert.Equal(t, "t-1", a.TicketID)
	assert.True(t, a.Inline())
	assert.Len(t, repo.items, 1)
}

func TestUpload_DocAttachment_RequiresEditBit(t *testing.T) {
	t.Run("denied", func(t *testing.T) {
		access := &fakeAccess{reads: true}
		s := newTestService(newFakeRepo(), access)
		_, err := s.Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Equal(t, []permissions.Action{permissions.DocsWrite, permissions.DocsRead}, access.calls)
	})
	t.Run("a doc they cannot read is not found", func(t *testing.T) {
		_, err := newTestService(newFakeRepo(), &fakeAccess{}).Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("a check that failed stores nothing and is a fault", func(t *testing.T) {
		repo := newFakeRepo()
		_, err := newTestService(repo, &fakeAccess{can: true, canErr: errors.New("boom")}).Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
		require.ErrorContains(t, err, "boom")
		assert.False(t, permissions.Refused(err))
		assert.Empty(t, repo.items)
	})
	t.Run("nil checker fails closed", func(t *testing.T) {
		s := newTestService(newFakeRepo(), nil)
		_, err := s.Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	})
	t.Run("allowed", func(t *testing.T) {
		s := newTestService(newFakeRepo(), &fakeAccess{can: true})
		a, err := s.Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
		require.NoError(t, err)
		assert.Equal(t, "d-1", a.DocID)
	})
}

func TestUpload_MemoryAttachment_RequiresWriteBit(t *testing.T) {
	t.Run("denied", func(t *testing.T) {
		memoryAccess := &fakeMemoryAccess{can: false}
		s := newTestServiceWithMemoryAccess(newFakeRepo(), &fakeAccess{can: true}, memoryAccess)
		_, err := s.Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Equal(t, []permissions.Action{permissions.MemoriesWrite}, memoryAccess.calls)
	})
	t.Run("a check that failed stores nothing and is a fault", func(t *testing.T) {
		repo := newFakeRepo()
		s := newTestServiceWithMemoryAccess(repo, &fakeAccess{can: true}, &fakeMemoryAccess{can: true, canErr: errors.New("boom")})
		_, err := s.Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
		require.ErrorContains(t, err, "boom")
		assert.False(t, permissions.Refused(err))
		assert.Empty(t, repo.items)
	})
	t.Run("nil checker fails closed", func(t *testing.T) {
		s := newTestServiceWithMemoryAccess(newFakeRepo(), &fakeAccess{can: true}, nil)
		_, err := s.Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	})
	t.Run("allowed", func(t *testing.T) {
		s := newTestServiceWithMemoryAccess(newFakeRepo(), &fakeAccess{can: true}, &fakeMemoryAccess{can: true})
		a, err := s.Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
		require.NoError(t, err)
		assert.Equal(t, "m-1", a.MemoryID)
	})
}

func TestCopyAttachmentsWithIDs_CopiesUnderNewIDsAndOwner(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: true})
	a, err := s.Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
	require.NoError(t, err)

	err = s.CopyAttachmentsWithIDs(testCtx(), Owner{MemoryID: "m-1"}, Owner{MemoryID: "m-2"}, map[string]string{a.ID: "a-new"})
	require.NoError(t, err)

	copied, err := repo.GetByID(testCtx(), "a-new")
	require.NoError(t, err)
	assert.Equal(t, "m-2", copied.MemoryID)
	assert.Equal(t, a.Name, copied.Name)
	assert.Equal(t, pngBytes, copied.Data)

	// The source is untouched.
	_, err = repo.GetByID(testCtx(), a.ID)
	require.NoError(t, err)
}

func TestListOwnerAttachmentIDs_NoPermissionCheck(t *testing.T) {
	repo := newFakeRepo()
	memoryAccess := &fakeMemoryAccess{can: false}
	s := newTestServiceWithMemoryAccess(repo, &fakeAccess{can: false}, memoryAccess)
	_, err := newTestService(repo, &fakeAccess{can: true}).Upload(testCtx(), Owner{MemoryID: "m-1"}, "a.png", pngBytes)
	require.NoError(t, err)

	ids, err := s.ListOwnerAttachmentIDs(testCtx(), Owner{MemoryID: "m-1"})
	require.NoError(t, err)
	require.Len(t, ids, 1)
	assert.Empty(t, memoryAccess.calls)
}

// A ticket's files follow the ticket (ADR 0097): a ticket in a project hidden from the caller keeps its files hidden.
func TestTicketAttachment_FollowsTheTicket(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: true})
	hiddenFile, err := s.Upload(testCtx(), Owner{TicketID: "t-hidden"}, "a.png", pngBytes)
	require.NoError(t, err)
	readOnlyFile, err := s.Upload(testCtx(), Owner{TicketID: "t-read"}, "b.png", pngBytes)
	require.NoError(t, err)
	s.SetTicketAccess(&fakeTickets{hidden: map[string]bool{"t-hidden": true}, readOnly: map[string]bool{"t-read": true}})

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"upload to a hidden ticket", func() error {
			_, err := s.Upload(testCtx(), Owner{TicketID: "t-hidden"}, "c.png", pngBytes)
			return err
		}, apperrs.ErrNotFound},
		{"read a hidden ticket's file", func() error { _, err := s.Get(testCtx(), hiddenFile.ID); return err }, apperrs.ErrNotFound},
		{"list a hidden ticket's files", func() error { _, err := s.List(testCtx(), Owner{TicketID: "t-hidden"}); return err }, apperrs.ErrNotFound},
		{"delete a hidden ticket's file", func() error { return s.Delete(testCtx(), hiddenFile.ID) }, apperrs.ErrNotFound},
		{"upload without tickets:write", func() error {
			_, err := s.Upload(testCtx(), Owner{TicketID: "t-read"}, "c.png", pngBytes)
			return err
		}, apperrs.ErrForbidden},
		{"delete without tickets:write", func() error { return s.Delete(testCtx(), readOnlyFile.ID) }, apperrs.ErrForbidden},
		{"read with tickets:read", func() error { _, err := s.Get(testCtx(), readOnlyFile.ID); return err }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.want)
		})
	}
	t.Run("an unwired ticket check refuses", func(t *testing.T) {
		unwired := NewService(repo, &fakeAccess{can: true}, &fakeMemoryAccess{can: true})
		_, err := unwired.Get(testCtx(), readOnlyFile.ID)
		require.ErrorIs(t, err, apperrs.ErrForbidden)
	})
}

// TestConversationAttachment_GoesThroughReadingTheConversation: a conversation's file is read, uploaded, and deleted
// through reading the conversation, so a private channel's file cannot be fetched by id (ADR 0098).
func TestConversationAttachment_GoesThroughReadingTheConversation(t *testing.T) {
	repo := newFakeRepo()
	access := &fakeAccess{can: false}
	s := newTestService(repo, access)
	a, err := s.Upload(testCtx(), Owner{ConversationID: "conv-1"}, "shot.png", pngBytes)
	require.NoError(t, err)
	assert.Equal(t, "conv-1", a.ConversationID)

	for name, readers := range map[string]ConversationReader{
		"a conversation the caller cannot read": fakeConversations{},
		"no read check wired":                   nil,
	} {
		t.Run(name, func(t *testing.T) {
			hidden := newTestService(repo, access)
			hidden.SetConversations(readers)
			_, err := hidden.Upload(testCtx(), Owner{ConversationID: "conv-1"}, "more.png", pngBytes)
			assert.True(t, permissions.Refused(err), "upload: %v", err)
			_, err = hidden.List(testCtx(), Owner{ConversationID: "conv-1"})
			assert.True(t, permissions.Refused(err), "list: %v", err)
			_, err = hidden.Get(testCtx(), a.ID)
			assert.True(t, permissions.Refused(err), "get: %v", err)
			assert.True(t, permissions.Refused(hidden.Delete(testCtx(), a.ID)), "delete")
		})
	}

	as, err := s.List(testCtx(), Owner{ConversationID: "conv-1"})
	require.NoError(t, err)
	require.Len(t, as, 1)
	got, err := s.Get(testCtx(), a.ID)
	require.NoError(t, err)
	assert.Equal(t, pngBytes, got.Data)
	require.NoError(t, s.Delete(testCtx(), a.ID))
	assert.Empty(t, access.calls, "a conversation's file never asks the doc check")
}

func TestConversationAttachment_OnlyTheUploaderDeletes(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: false})
	file, err := s.Upload(testCtx(), Owner{ConversationID: "conv-1"}, "shot.png", pngBytes)
	require.NoError(t, err)

	reader := identity.WithActor(context.Background(), identity.Actor{ID: "user-2"})
	_, err = s.Get(reader, file.ID)
	require.NoError(t, err)
	require.ErrorIs(t, s.Delete(reader, file.ID), apperrs.ErrForbidden)
	assert.Contains(t, repo.items, file.ID, "a refused delete leaves the file")

	require.NoError(t, s.Delete(testCtx(), file.ID))
	assert.NotContains(t, repo.items, file.ID)
}

func TestUpload_RepoErrors(t *testing.T) {
	t.Run("unknown owner maps FK conflict to not found", func(t *testing.T) {
		repo := newFakeRepo()
		repo.createErr = apperrs.ErrConflict
		s := newTestService(repo, &fakeAccess{can: true})
		_, err := s.Upload(testCtx(), Owner{TicketID: "missing"}, "a.png", pngBytes)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("other repo error passes through", func(t *testing.T) {
		repo := newFakeRepo()
		repo.createErr = errors.New("disk full")
		s := newTestService(repo, &fakeAccess{can: true})
		_, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "a.png", pngBytes)
		require.Error(t, err)
		assert.NotErrorIs(t, err, apperrs.ErrNotFound)
	})
}

func TestGet(t *testing.T) {
	repo := newFakeRepo()
	access := &fakeAccess{can: true}
	s := newTestService(repo, access)
	docAtt, err := s.Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
	require.NoError(t, err)

	t.Run("empty id", func(t *testing.T) {
		_, err := s.Get(testCtx(), " ")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("missing", func(t *testing.T) {
		_, err := s.Get(testCtx(), "nope")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("returns bytes with read check", func(t *testing.T) {
		access.calls = nil
		got, err := s.Get(testCtx(), docAtt.ID)
		require.NoError(t, err)
		assert.Equal(t, pngBytes, got.Data)
		assert.Equal(t, []permissions.Action{permissions.DocsRead}, access.calls)
	})
	t.Run("denied doc read", func(t *testing.T) {
		denied := newTestService(repo, &fakeAccess{can: false})
		_, err := denied.Get(testCtx(), docAtt.ID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("repo error", func(t *testing.T) {
		broken := newFakeRepo()
		broken.getErr = errors.New("boom")
		_, err := newTestService(broken, access).Get(testCtx(), "x")
		require.Error(t, err)
	})
}

func TestList(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{can: true})
	_, err := s.Upload(testCtx(), Owner{TicketID: "t-1"}, "a.png", pngBytes)
	require.NoError(t, err)
	_, err = s.Upload(testCtx(), Owner{TicketID: "t-2"}, "b.png", pngBytes)
	require.NoError(t, err)

	t.Run("scoped to owner", func(t *testing.T) {
		as, err := s.List(testCtx(), Owner{TicketID: "t-1"})
		require.NoError(t, err)
		require.Len(t, as, 1)
		assert.Equal(t, "a.png", as[0].Name)
	})
	t.Run("invalid owner", func(t *testing.T) {
		_, err := s.List(testCtx(), Owner{})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
	t.Run("denied doc", func(t *testing.T) {
		_, err := newTestService(repo, &fakeAccess{can: false}).List(testCtx(), Owner{DocID: "d-1"})
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
	t.Run("repo error", func(t *testing.T) {
		broken := newFakeRepo()
		broken.listErr = errors.New("boom")
		_, err := newTestService(broken, &fakeAccess{can: true}).List(testCtx(), Owner{TicketID: "t-1"})
		require.Error(t, err)
	})
}

func TestDelete(t *testing.T) {
	repo := newFakeRepo()
	access := &fakeAccess{can: true}
	s := newTestService(repo, access)
	a, err := s.Upload(testCtx(), Owner{DocID: "d-1"}, "a.png", pngBytes)
	require.NoError(t, err)

	t.Run("empty id", func(t *testing.T) {
		require.ErrorIs(t, s.Delete(testCtx(), ""), apperrs.ErrInvalid)
	})
	t.Run("missing", func(t *testing.T) {
		require.ErrorIs(t, s.Delete(testCtx(), "nope"), apperrs.ErrNotFound)
	})
	t.Run("denied doc edit", func(t *testing.T) {
		require.ErrorIs(t, newTestService(repo, &fakeAccess{reads: true}).Delete(testCtx(), a.ID), apperrs.ErrForbidden)
		require.ErrorIs(t, newTestService(repo, &fakeAccess{}).Delete(testCtx(), a.ID), apperrs.ErrNotFound, "a doc they cannot read")
	})
	t.Run("repo delete error", func(t *testing.T) {
		repo.deleteErr = errors.New("boom")
		require.Error(t, s.Delete(testCtx(), a.ID))
		repo.deleteErr = nil
	})
	t.Run("deletes", func(t *testing.T) {
		access.calls = nil
		require.NoError(t, s.Delete(testCtx(), a.ID))
		assert.Equal(t, []permissions.Action{permissions.DocsWrite}, access.calls)
		_, err := s.Get(testCtx(), a.ID)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
	})
}

// TestUploadAndDelete_TellOnlyOfATicketsOrADocsFile: the event names the file and who acted, and a conversation's or a
// memory's file publishes nothing, since who reads those differs.
func TestUploadAndDelete_TellOnlyOfATicketsOrADocsFile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner Owner
		told  bool
	}{
		{"ticket", Owner{TicketID: "t-1"}, true}, {"doc", Owner{DocID: "doc-1"}, true},
		{"conversation", Owner{ConversationID: "conv-1"}, false}, {"memory", Owner{MemoryID: "mem-1"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepo()
			s := newTestService(repo, &fakeAccess{can: true})
			a, err := s.Upload(testCtx(), tc.owner, "plan.png", pngBytes)
			require.NoError(t, err)
			require.NoError(t, s.Delete(testCtx(), a.ID))
			if !tc.told {
				assert.Empty(t, repo.events)
				return
			}
			want := Event{AttachmentID: a.ID, Name: "plan.png", TicketID: tc.owner.TicketID, DocID: tc.owner.DocID, UploadedBy: a.UploadedBy, ActorID: a.UploadedBy}
			require.Len(t, repo.events, 2)
			assert.Equal(t, []any{TopicAdded, want, TopicDeleted, want}, []any{repo.events[0].Topic, repo.events[0].Payload, repo.events[1].Topic, repo.events[1].Payload})
		})
	}
}

func TestInline(t *testing.T) {
	tests := []struct {
		ct   string
		want bool
	}{
		{"image/png", true},
		{"image/jpeg", true},
		{"image/svg+xml", false},
		{"text/html; charset=utf-8", false},
		{"application/pdf", false},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, (&Attachment{ContentType: tt.ct}).Inline(), tt.ct)
	}
}

func TestCleanName(t *testing.T) {
	assert.Equal(t, "file", cleanName(""))
	assert.Equal(t, "file", cleanName("/"))
	assert.Equal(t, "x.png", cleanName("a/b/x.png"))
	long := strings.Repeat("a", 300) + ".png"
	assert.Len(t, cleanName(long), maxNameLen)
	assert.True(t, strings.HasSuffix(cleanName(long), ".png"))
	assert.Equal(t, strings.Repeat("é", 125)+".png", cleanName(strings.Repeat("é", 200)+".png"), "cut between letters, never inside one")
}

// TestAttachToConversation_IsTheServersAlone: a mailed file lands in its conversation with no uploader, and a person
// can never reach the path, which skips the read check.
func TestAttachToConversation_IsTheServersAlone(t *testing.T) {
	s := newTestService(newFakeRepo(), &fakeAccess{})
	_, err := s.AttachToConversation(testCtx(), "conv-1", "df.txt", []byte("91%"))
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.AttachToConversation(context.Background(), "conv-1", "df.txt", nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	a, err := s.AttachToConversation(context.Background(), "conv-1", "df.txt", []byte("91%"))
	require.NoError(t, err)
	assert.Equal(t, "conv-1", a.ConversationID)
	assert.Empty(t, a.UploadedBy, "no person uploaded it")
}

// TestDelete_AMailedFileGoesByTheConversationsBotManagers: a file no person uploaded can still be removed, by whoever
// manages the conversation's bots, and by nobody else; a member's upload stays its uploader's alone.
func TestDelete_AMailedFileGoesByTheConversationsBotManagers(t *testing.T) {
	repo := newFakeRepo()
	s := newTestService(repo, &fakeAccess{})
	a, err := s.AttachToConversation(context.Background(), "conv-1", "df.txt", []byte("91%"))
	require.NoError(t, err)
	require.ErrorIs(t, s.Delete(testCtx(), a.ID), apperrs.ErrForbidden)

	s.SetConversations(fakeConversations{"conv-1": nil, "manage:conv-1": nil})
	require.NoError(t, s.Delete(testCtx(), a.ID))
	_, err = s.Get(testCtx(), a.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	theirs, err := s.Upload(identity.WithActor(context.Background(), identity.Actor{ID: "user-2"}), Owner{ConversationID: "conv-1"}, "shot.png", pngBytes)
	require.NoError(t, err)
	require.ErrorIs(t, s.Delete(testCtx(), theirs.ID), apperrs.ErrForbidden, "a member's own upload stays theirs to remove")
}

// TestMailedFilesSince_IsTheServersAlone: a person never reads how much mail stored in a conversation.
func TestMailedFilesSince_IsTheServersAlone(t *testing.T) {
	s := newTestService(newFakeRepo(), &fakeAccess{})
	_, err := s.AttachToConversation(context.Background(), "conv-1", "df.txt", []byte("91%"))
	require.NoError(t, err)
	_, err = s.MailedFilesSince(testCtx(), "conv-1", fixedNow.Add(-time.Hour))
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	n, err := s.MailedFilesSince(context.Background(), "conv-1", fixedNow.Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
}
