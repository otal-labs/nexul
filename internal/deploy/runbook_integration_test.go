package deploy_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// Each doc change that can take a runbook off a stack's page, or put it back, reads that stack again; the saves of an
// open doc, one every few seconds, do not.
func TestHandleRunbookDocChange_ReadsAgainTheStacksWhoseRunbooksMoved(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetRunbooks(store.StackRunbooks, nil)
	for _, q := range []string{
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at)
			VALUES ('s-1', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1), ('s-2', 'project-general', 'web', 'web', 'm1', 'compose', 1, 1)`,
		`INSERT INTO docs (id, project_id, folder_id, title, body, created_at, updated_at) VALUES ('doc-1', 'project-general', 'folder-general-main', 'Restart api', '', 1, 1)`,
		`INSERT INTO stack_runbooks (stack_id, doc_id, created_at) VALUES ('s-1', 'doc-1', 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	handle := func(topic, payload string) error {
		return svc.HandleRunbookDocChange(t.Context(), eventbus.Event{Topic: topic, Payload: json.RawMessage(payload)})
	}
	told := func() (stacks []string) {
		rows, err := db.Query(`SELECT json_extract(payload, '$.stack_id') FROM outbox WHERE topic = ?`, deploy.TopicRunbooksChanged)
		require.NoError(t, err)
		defer rows.Close() //nolint:errcheck // rows.Err reports it
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			stacks = append(stacks, id)
		}
		require.NoError(t, rows.Err())
		return stacks
	}
	require.NoError(t, handle("doc.updated", `{"doc":{"id":"doc-1","title":"Restart api"}}`))

	for _, tc := range []struct {
		name, topic, payload string
		want                 []string
	}{
		{"a save of its text", "doc.updated", `{"doc":{"id":"doc-1","title":"Restart api","body":"more"}}`, nil},
		{"another doc archived", "doc.updated", `{"doc":{"id":"doc-other","title":"Notes","archived":true}}`, nil},
		{"archived", "doc.updated", `{"doc":{"id":"doc-1","title":"Restart api","archived":true}}`, []string{"s-1"}},
		{"restored from the archive", "doc.updated", `{"doc":{"id":"doc-1","title":"Restart api"}}`, []string{"s-1"}},
		{"renamed", "doc.updated", `{"doc":{"id":"doc-1","title":"Restart the api"}}`, []string{"s-1"}},
		{"trashed", "doc.trashed", `{"id":"doc-1","project_id":"project-general"}`, []string{"s-1"}},
		{"restored from the trash", "doc.restored", `{"doc":{"id":"doc-1","title":"Restart the api"}}`, []string{"s-1"}},
		{"moved to a folder with rules of its own", "doc.moved", `{"doc":{"id":"doc-1","title":"Restart the api"}}`, []string{"s-1"}},
	} {
		_, err := db.Exec(`DELETE FROM outbox`)
		require.NoError(t, err)

		require.NoError(t, handle(tc.topic, tc.payload), tc.name)

		assert.Equal(t, tc.want, told(), tc.name)
	}

	require.ErrorIs(t, handle("doc.updated", `{`), apperrs.ErrFatal)
}
