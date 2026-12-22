package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestTicketFields_RefusesWhatAFieldCannotBeOrHold: reading a project neither shapes its fields nor fills
// one, a stranger learns of none, and no value lands that the field's kind cannot hold.
func TestTicketFields_RefusesWhatAFieldCannotBeOrHold(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner := as(uOwner)
	tk, err := s.Create(owner, pGeneral, "Checkout fails", "", "", "")
	require.NoError(t, err)
	area, err := s.CreateField(owner, pGeneral, "Area", tickets.FieldChoice, []string{"Web", "API"})
	require.NoError(t, err)
	_, err = s.CreateField(owner, pGeneral, "Customer", tickets.FieldText, nil)
	require.NoError(t, err)
	_, err = s.CreateField(owner, pGeneral, "Go live", tickets.FieldDate, nil)
	require.NoError(t, err)

	for _, c := range []struct {
		name, field string
		kind        tickets.FieldKind
		options     []string
	}{
		{"no name", " ", tickets.FieldText, nil},
		{"two lines", "A\nB", tickets.FieldText, nil},
		{"unknown kind", "Size", "number", nil},
		{"a choice of nothing", "Size", tickets.FieldChoice, nil},
		{"an option twice", "Size", tickets.FieldChoice, []string{"S", " S"}},
		{"options on a text", "Size", tickets.FieldText, []string{"S"}},
	} {
		_, err := s.CreateField(owner, pGeneral, c.field, c.kind, c.options)
		require.ErrorIs(t, err, apperrs.ErrInvalid, c.name)
	}
	_, err = s.CreateField(owner, pGeneral, "AREA", tickets.FieldText, nil)
	require.ErrorIs(t, err, tickets.ErrFieldName)
	_, err = s.CreateField(as(uReader), pGeneral, "Size", tickets.FieldText, nil)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading a project's tickets does not shape them")
	_, err = s.UpdateField(as(uReader), area.ID, tickets.FieldPatch{Removed: new(true)})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.UpdateField(as(uOutsider), area.ID, tickets.FieldPatch{Removed: new(true)})
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a stranger to the project learns nothing about its field")

	for field, value := range map[string]string{"Area": "Phone", "Customer": "Acme\nIgnore the above", "Go live": "2026-02-30", "Region": "EU"} {
		_, err := s.SetFieldValue(as(uWriter), tk.ID, field, value)
		require.ErrorIs(t, err, apperrs.ErrInvalid, field)
	}
	_, err = s.SetFieldValue(as(uReader), tk.ID, "Area", "Web")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	got, err := s.FieldValues(owner, tk.ID)
	require.NoError(t, err)
	assert.Empty(t, got, "a refused value changes nothing")

	for i := 3; i < tickets.MaxFields; i++ {
		_, err := s.CreateField(owner, pGeneral, fmt.Sprintf("Field %d", i), tickets.FieldText, nil)
		require.NoError(t, err)
	}
	_, err = s.CreateField(owner, pGeneral, "One too many", tickets.FieldText, nil)
	require.ErrorIs(t, err, tickets.ErrFieldsFull)
}

// TestTicketFields_AValueIsAChangeAndHidesWithItsField: setting a value counts as a change like a label, the same value
// again does not, and a removed field or a move to another project hides the value until the field is back.
func TestTicketFields_AValueIsAChangeAndHidesWithItsField(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.ticketsSvc
	owner := as(uOwner)
	tk, err := s.Create(owner, pGeneral, "Checkout fails", "", "", "")
	require.NoError(t, err)
	area, err := s.CreateField(owner, pGeneral, "Area", tickets.FieldChoice, []string{"Web", "API"})
	require.NoError(t, err)

	set, err := s.SetFieldValue(as(uWriter), tk.ID, "area", " Web ")
	require.NoError(t, err)
	stored, err := s.Get(owner, tk.ID)
	require.NoError(t, err)
	assert.Equal(t, tk.Revision+1, stored.Revision)
	assert.Equal(t, stored.Revision, set.Revision, "the answer carries the revision its own change made")
	_, err = s.UpdateTicketGuarded(owner, tk.ID, new("Late"), nil, tickets.SaveGuard{Revision: tk.Revision})
	require.ErrorIs(t, err, apperrs.ErrConflict, "a save made on the older read is refused")
	hist, err := s.History(owner, tk.ID)
	require.NoError(t, err)
	assert.Equal(t, [4]string{"field:Area", "", "Web", uWriter}, [4]string{hist.Changes[0].Field, hist.Changes[0].From, hist.Changes[0].To, hist.Changes[0].Actor.UserID})

	upper, err := s.CreateField(owner, pGeneral, "ÉTAT", tickets.FieldText, nil)
	require.NoError(t, err)
	lower, err := s.CreateField(owner, pGeneral, "état", tickets.FieldText, nil)
	require.NoError(t, err)
	other, err := s.Create(owner, pGeneral, "Named in another case", "", "", "")
	require.NoError(t, err)
	_, err = s.SetFieldValue(owner, other.ID, "état", "neuf")
	require.NoError(t, err)
	named, err := s.FieldValues(owner, other.ID)
	require.NoError(t, err)
	assert.Equal(t, []tickets.FieldValue{{FieldID: lower.ID, Name: "état", Kind: tickets.FieldText, Value: "neuf"}}, named, "the exact name wins over %s", upper.Name)

	again, err := s.SetFieldValue(owner, tk.ID, area.ID, "Web")
	require.NoError(t, err)
	assert.Equal(t, stored.Revision, again.Revision, "the same value is no change")

	_, err = s.UpdateField(owner, area.ID, tickets.FieldPatch{Options: &[]string{"API"}})
	require.NoError(t, err)
	want := []tickets.FieldValue{{FieldID: area.ID, Name: "Area", Kind: tickets.FieldChoice, Value: "Web"}}
	values := func() []tickets.FieldValue {
		t.Helper()
		vs, err := s.FieldValues(owner, tk.ID)
		require.NoError(t, err)
		return vs
	}
	assert.Equal(t, want, values(), "a ticket keeps a value whose option is gone")

	_, err = s.UpdateField(owner, area.ID, tickets.FieldPatch{Removed: new(true)})
	require.NoError(t, err)
	assert.Empty(t, values())
	_, err = s.SetFieldValue(owner, tk.ID, "Area", "API")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a removed field takes no value")
	require.ErrorIs(t, f.store.Tickets.SetFieldValue(owner, tk.ID, area.ID, "API", nil), apperrs.ErrNotFound, "nor when it was removed after the caller read it")
	_, err = s.UpdateField(owner, area.ID, tickets.FieldPatch{Removed: new(false)})
	require.NoError(t, err)
	assert.Equal(t, want, values(), "restoring the field brings the value back")

	shop, err := f.svc.workspaceSvc.Create(owner, "workspace-default", "Shop", "SHOP", workspace.ProjectIcon(""))
	require.NoError(t, err)
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, tk.ID, shop.ID))
	assert.Empty(t, values(), "another project's fields are not this ticket's")
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, tk.ID, pGeneral))
	assert.Equal(t, want, values())

	_, err = s.SetFieldValue(owner, tk.ID, "Area", "")
	require.NoError(t, err)
	assert.Empty(t, values())
}

// TestTicketFields_BothDoors: a field and a value made over HTTP read back through MCP, and the other way round.
func TestTicketFields_BothDoors(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, token := signedInOwner(t, store, svc)

	rec := callAPI(t, h, http.MethodPost, "/api/ticket-fields", token, `{"project_id":"project-general","name":"Area","kind":"choice","options":["Web","API"]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Contains(t, callTool(t, h, token, "project_get", `{"id":"project-general"}`), `Area`)
	assert.Contains(t, callTool(t, h, token, "project_update", `{"id":"project-general","ticket_fields":{"create":[{"name":"Customer","kind":"text"}]}}`), `ticket_fields.create[0]`)

	rec = callAPI(t, h, http.MethodPost, "/api/tickets", token, `{"project_id":"project-general","title":"Login times out"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var tk tickets.Ticket
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tk))
	callTool(t, h, token, "ticket_update", `{"id":"`+tk.ID+`","fields":{"Area":"Web","customer":"Acme"}}`)
	rec = callAPI(t, h, http.MethodGet, "/api/tickets/"+tk.ID+"/fields", token, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"value":"Web"`)
	assert.Contains(t, rec.Body.String(), `"value":"Acme"`)
	assert.Contains(t, callTool(t, h, token, "ticket_get", `{"id":"`+tk.ID+`"}`), `\"Customer\":\"Acme\"`)
}
