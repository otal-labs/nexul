package storage

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

var fieldsAt = time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)

func newTestField(id, projectID, name string) *tickets.Field {
	return &tickets.Field{ID: id, ProjectID: projectID, Name: name, Kind: tickets.FieldChoice, Options: []string{"Acme", "Beta"}, CreatedAt: fieldsAt}
}

func newFieldStore(t *testing.T) *Store {
	t.Helper()
	s := newTestStore(t)
	seedProject(t, s, "p-2", "workspace-default", "TWO")
	require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField("f-1", "project-general", "Customer")))
	require.NoError(t, s.Tickets.Create(t.Context(), newTestTicket("t-1", "")))
	return s
}

func rename(name string) tickets.FieldChange {
	return func(f *tickets.Field) ([]eventbus.OutboxEvent, error) { f.Name = name; return nil, nil }
}

func TestTicketFields_AreOneProjectsInTheOrderTheyWereAdded(t *testing.T) {
	t.Parallel()
	s := newFieldStore(t)
	text := &tickets.Field{ID: "f-0", ProjectID: "project-general", Name: "Notes", Kind: tickets.FieldText, CreatedAt: fieldsAt.Add(time.Hour)}
	require.NoError(t, s.Tickets.CreateField(t.Context(), text, plainEvent("field.added")))
	require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField("f-2", "p-2", "Customer")), "a name is one project's")

	got, err := s.Tickets.ListFields(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, []*tickets.Field{newTestField("f-1", "project-general", "Customer"), text}, got)
	one, err := s.Tickets.GetField(t.Context(), "f-1")
	require.NoError(t, err)
	assert.Equal(t, newTestField("f-1", "project-general", "Customer"), one)
	assert.Equal(t, []string{"field.added"}, outboxTopicsOf(t, s))
}

func TestTicketFields_WritesThatAreRefusedLeaveTheFieldsAsTheyWere(t *testing.T) {
	t.Parallel()
	refused := errors.New("the caller said no")
	tests := []struct {
		name  string
		write func(*testing.T, *Store) error
		want  error
	}{
		{"a name the project has, in other capitals", func(t *testing.T, s *Store) error {
			return s.Tickets.CreateField(t.Context(), newTestField("f-2", "project-general", "CUSTOMER"))
		}, tickets.ErrFieldName},
		{"a new field whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.Tickets.CreateField(t.Context(), newTestField("f-2", "project-general", "Region"), unstorable())
		}, nil},
		{"a change to a field that is gone", func(t *testing.T, s *Store) error {
			return ign(s.Tickets.UpdateField(t.Context(), "gone", rename("Region")))
		}, apperrs.ErrNotFound},
		{"a change its caller refuses", func(t *testing.T, s *Store) error {
			return ign(s.Tickets.UpdateField(t.Context(), "f-1", func(f *tickets.Field) ([]eventbus.OutboxEvent, error) { f.Name = "Region"; return nil, refused }))
		}, refused},
		{"a change whose event cannot be kept", func(t *testing.T, s *Store) error {
			return ign(s.Tickets.UpdateField(t.Context(), "f-1", func(f *tickets.Field) ([]eventbus.OutboxEvent, error) {
				f.Name = "Region"
				return []eventbus.OutboxEvent{unstorable()}, nil
			}))
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newFieldStore(t)

			err := tt.write(t, s)

			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			got, err := s.Tickets.ListFields(t.Context(), "project-general")
			require.NoError(t, err)
			assert.Equal(t, []*tickets.Field{newTestField("f-1", "project-general", "Customer")}, got)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestTicketFields_ARemovedFieldGivesUpItsNameButNotItsPlace(t *testing.T) {
	t.Parallel()
	s := newFieldStore(t)
	got, err := s.Tickets.UpdateField(t.Context(), "f-1", func(f *tickets.Field) ([]eventbus.OutboxEvent, error) {
		f.Removed, f.Options = true, []string{"Acme"}
		return []eventbus.OutboxEvent{plainEvent("field.removed")}, nil
	})
	require.NoError(t, err)
	stored, err := s.Tickets.GetField(t.Context(), "f-1")
	require.NoError(t, err)
	assert.Equal(t, got, stored)
	assert.True(t, stored.Removed)
	assert.Equal(t, []string{"Acme"}, stored.Options)
	assert.Equal(t, []string{"field.removed"}, outboxTopicsOf(t, s))
	require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField("f-2", "project-general", "Customer")))
	restore := func(f *tickets.Field) ([]eventbus.OutboxEvent, error) { f.Removed = false; return nil, nil }
	require.ErrorIs(t, ign(s.Tickets.UpdateField(t.Context(), "f-1", restore)), tickets.ErrFieldName, "its name was given away")

	for i := 2; i < tickets.MaxFields; i++ {
		require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField(fmt.Sprintf("x-%d", i), "project-general", fmt.Sprintf("Field %d", i))))
	}
	require.ErrorIs(t, s.Tickets.CreateField(t.Context(), newTestField("f-3", "project-general", "Region")), tickets.ErrFieldsFull)
	require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField("f-3", "p-2", "Region")), "another project has room")
}

func TestTicketFields_OptionsThatCannotBeReadAreAnError(t *testing.T) {
	t.Parallel()
	s := newFieldStore(t)
	_, err := s.db.ExecContext(t.Context(), `UPDATE ticket_fields SET options = '{'`)
	require.NoError(t, err)
	require.ErrorContains(t, ign(s.Tickets.GetField(t.Context(), "f-1")), "decode options of field f-1")
	require.ErrorContains(t, ign(s.Tickets.ListFields(t.Context(), "project-general")), "decode options of field f-1")
	require.ErrorContains(t, ign(s.Tickets.UpdateField(t.Context(), "f-1", rename("Region"))), "decode options of field f-1")
}

func TestTicketFieldValues_SetChangeAndClear(t *testing.T) {
	t.Parallel()
	s := newFieldStore(t)
	require.NoError(t, s.Tickets.CreateField(t.Context(), &tickets.Field{ID: "f-0", ProjectID: "project-general", Name: "Due", Kind: tickets.FieldDate, CreatedAt: fieldsAt.Add(time.Hour)}))
	require.NoError(t, s.Tickets.CreateField(t.Context(), newTestField("f-2", "p-2", "Customer")))
	revision := func() int {
		tk, err := s.Tickets.GetByID(t.Context(), "t-1")
		require.NoError(t, err)
		return tk.Revision
	}
	values := func() map[string]string {
		got, err := s.Tickets.ListFieldValues(t.Context(), "t-1")
		require.NoError(t, err)
		out := map[string]string{}
		for _, v := range got {
			out[v.Name] = v.Value
		}
		return out
	}
	set := func(fieldID, value string, evts ...eventbus.OutboxEvent) error {
		change := tickets.Change{ID: "ch-" + fieldID + value, Field: tickets.FieldCustom + fieldID, To: value, CreatedAt: fieldsAt}
		return s.Tickets.SetFieldValue(t.Context(), "t-1", fieldID, value, []tickets.Change{change}, evts...)
	}
	start := revision()

	require.NoError(t, set("f-1", "", plainEvent("cleared nothing")))
	assert.Equal(t, start, revision(), "clearing what was never set is no change")
	require.NoError(t, set("f-0", "2027-01-01"))
	require.NoError(t, set("f-1", "Beta"))
	require.NoError(t, set("f-1", "Acme", plainEvent("value.set")))
	assert.Equal(t, start+3, revision())
	got, err := s.Tickets.ListFieldValues(t.Context(), "t-1")
	require.NoError(t, err)
	assert.Equal(t, []tickets.FieldValue{{FieldID: "f-1", Name: "Customer", Kind: tickets.FieldChoice, Value: "Acme"}, {FieldID: "f-0", Name: "Due", Kind: tickets.FieldDate, Value: "2027-01-01"}}, got)
	history, err := s.Tickets.ListChanges(t.Context(), "t-1")
	require.NoError(t, err)
	assert.Len(t, history, 4, "each beside the ticket's own start")

	require.ErrorIs(t, set("f-2", "Acme"), apperrs.ErrNotFound, "another project's field")
	require.ErrorIs(t, s.Tickets.SetFieldValue(t.Context(), "gone", "f-1", "Acme", nil), apperrs.ErrNotFound)
	require.Error(t, set("f-1", "Late", unstorable()))
	require.ErrorIs(t, set("f-1", "Acme"), apperrs.ErrConflict, "a change already in the history")
	assert.Equal(t, map[string]string{"Customer": "Acme", "Due": "2027-01-01"}, values())
	assert.Equal(t, start+3, revision())

	require.NoError(t, set("f-0", ""))
	assert.Equal(t, map[string]string{"Customer": "Acme"}, values())
	_, err = s.Tickets.UpdateField(t.Context(), "f-1", func(f *tickets.Field) ([]eventbus.OutboxEvent, error) { f.Removed = true; return nil, nil })
	require.NoError(t, err)
	assert.Empty(t, values(), "a removed field hides its values")
	require.ErrorIs(t, set("f-1", "Beta"), apperrs.ErrNotFound)
	assert.Equal(t, []string{"value.set"}, outboxTopicsOf(t, s))
}
