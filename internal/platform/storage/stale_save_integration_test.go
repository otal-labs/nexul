package storage_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/tickets"
)

const sameReadSaves = 32

// saveAtOnce starts n saves together and counts the ones that landed; every other one must be a conflict.
func saveAtOnce(t *testing.T, n int, save func(i int) error) int {
	t.Helper()
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, n)
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = save(i)
		})
	}
	close(start)
	wg.Wait()
	landed := 0
	for _, err := range errs {
		if err == nil {
			landed++
			continue
		}
		require.True(t, errors.Is(err, apperrs.ErrConflict), "want a conflict, got %v", err)
	}
	return landed
}

// oneWorkspace places every project in the default workspace, as a single-workspace instance does.
type oneWorkspace struct{}

func (oneWorkspace) WorkspaceForProject(context.Context, string) (string, error) {
	return "workspace-default", nil
}

func (oneWorkspace) ProjectName(context.Context, string) (string, error) { return "General", nil }

func TestMemorySave_ManyAtOnceFromOneRead_OnlyOneLands(t *testing.T) {
	s := storage.New(newDB(t), []byte("0123456789abcdef0123456789abcdef"))
	svc := memories.NewService(s.Memories, allowAll{}, oneWorkspace{}, nil)
	m, err := svc.Create(actor("alice"), "project-general", "Deploy quirks", "", "first", false, "")
	require.NoError(t, err)

	landed := saveAtOnce(t, sameReadSaves, func(i int) error {
		_, err := svc.UpdateWithFooter(actor("alice"), m.ID, m.Title, "", fmt.Sprintf("save %d", i), false, nil, "", m.Version)
		return err
	})

	assert.Equal(t, 1, landed)
	got, err := svc.Get(actor("alice"), m.ID)
	require.NoError(t, err)
	assert.Equal(t, m.Version+1, got.Version)
}

func TestTicketSave_ManyAtOnceFromOneRead_OnlyOneLands(t *testing.T) {
	db := newDB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := tickets.NewService(s.Tickets, s.Statuses, nil)
	svc.SetGate(allowAll{})
	tk, err := svc.Create(actor("alice"), "project-general", "Login times out", "first", "", "")
	require.NoError(t, err)
	// Read an hour back, so the first save lands in a later second than the read and the rest must see it.
	readAt := tk.UpdatedAt.Add(-time.Hour)
	_, err = db.Exec(`UPDATE tickets SET updated_at = ? WHERE id = ?`, readAt.Unix(), tk.ID)
	require.NoError(t, err)

	landed := saveAtOnce(t, sameReadSaves, func(i int) error {
		title := tk.Title
		body := fmt.Sprintf("save %d", i)
		// Half rename only, which skips the live room's fence and so has only the write itself to order it.
		if i%2 == 0 {
			title, body = fmt.Sprintf("Login times out %d", i), tk.Body
		}
		_, err := svc.UpdateTicketFrom(actor("alice"), tk.ID, title, body, readAt)
		return err
	})

	assert.Equal(t, 1, landed)
}
