package tickets_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

func (r *visualRig) field(t *testing.T, name string, kind tickets.FieldKind, options ...string) *tickets.Field {
	t.Helper()
	f, err := r.svc.CreateField(person(), "project-general", name, kind, options)
	require.NoError(t, err)
	return f
}

// valuesOf is the ticket's custom fields by name.
func (r *visualRig) valuesOf(t *testing.T, ticketID string) map[string]string {
	t.Helper()
	vs, err := r.svc.FieldValues(person(), ticketID)
	require.NoError(t, err)
	out := map[string]string{}
	for _, v := range vs {
		out[v.Name] = v.Value
	}
	return out
}

func TestCreateField_RefusesWhatAFieldCannotBe(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("Option %d", i)
	}
	for name, tc := range map[string]struct {
		project, field string
		kind           tickets.FieldKind
		options        []string
	}{
		"no project":         {"", "Customer", tickets.FieldText, nil},
		"an unknown kind":    {"project-general", "Customer", "number", nil},
		"no name":            {"project-general", "  ", tickets.FieldText, nil},
		"a long name":        {"project-general", strings.Repeat("é", 41), tickets.FieldText, nil},
		"a name of two rows": {"project-general", "Cust\nomer", tickets.FieldText, nil},
		"a hidden character": {"project-general", "Cust\u202eomer", tickets.FieldText, nil},
		"options on a text":  {"project-general", "Customer", tickets.FieldText, []string{"Acme"}},
		"a choice of none":   {"project-general", "Customer", tickets.FieldChoice, nil},
		"an empty option":    {"project-general", "Customer", tickets.FieldChoice, []string{"Acme", " "}},
		"an option twice":    {"project-general", "Customer", tickets.FieldChoice, []string{"Acme", " Acme"}},
		"too many options":   {"project-general", "Customer", tickets.FieldChoice, many},
	} {
		_, err := r.svc.CreateField(person(), tc.project, tc.field, tc.kind, tc.options)
		assert.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	fs, err := r.svc.ListFields(person(), "project-general", true)
	require.NoError(t, err)
	assert.Empty(t, fs)

	r.field(t, " Customer ", tickets.FieldChoice, " Acme ", "Globex")
	fs, err = r.svc.ListFields(person(), "project-general", false)
	require.NoError(t, err)
	require.Len(t, fs, 1)
	assert.Equal(t, "Customer", fs[0].Name)
	assert.Equal(t, []string{"Acme", "Globex"}, fs[0].Options)
	_, err = r.svc.CreateField(person(), "project-general", "customer", tickets.FieldText, nil)
	assert.ErrorIs(t, err, tickets.ErrFieldName)
	_, err = r.svc.CreateField(person(), "p-web", "Customer", tickets.FieldText, nil)
	assert.NoError(t, err, "another project has its own fields")
}

func TestCreateField_PastTheMost_CountsRemovedOnes(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	gone := true
	for i := range tickets.MaxFields {
		f := r.field(t, fmt.Sprintf("Field %d", i), tickets.FieldText)
		if i == 0 {
			_, err := r.svc.UpdateField(person(), f.ID, tickets.FieldPatch{Removed: &gone})
			require.NoError(t, err)
		}
	}
	_, err := r.svc.CreateField(person(), "project-general", "One more", tickets.FieldText, nil)
	assert.ErrorIs(t, err, tickets.ErrFieldsFull)
}

// TestUpdateField_RemovingHidesTheValuesAndRestoringBringsThemBack also keeps a value whose option is gone.
func TestUpdateField_RemovingHidesTheValuesAndRestoringBringsThemBack(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	f := r.field(t, "Customer", tickets.FieldChoice, "Acme", "Globex")
	_, err := r.svc.SetFieldValue(person(), r.dup.ID, "Customer", "Acme")
	require.NoError(t, err)

	yes, no := true, false
	_, err = r.svc.UpdateField(person(), f.ID, tickets.FieldPatch{Removed: &yes})
	require.NoError(t, err)
	assert.Empty(t, r.valuesOf(t, r.dup.ID))
	shown, err := r.svc.ListFields(person(), "project-general", false)
	require.NoError(t, err)
	assert.Empty(t, shown)
	_, err = r.svc.SetFieldValue(person(), r.dup.ID, "Customer", "Globex")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.ErrorContains(t, err, "has no custom fields")

	name, options := " Client ", []string{"Globex"}
	got, err := r.svc.UpdateField(person(), f.ID, tickets.FieldPatch{Name: &name, Options: &options, Removed: &no})
	require.NoError(t, err)
	assert.Equal(t, "Client", got.Name)
	assert.Equal(t, options, got.Options)
	assert.Equal(t, map[string]string{"Client": "Acme"}, r.valuesOf(t, r.dup.ID), "a value outlives its option")
	_, err = r.svc.SetFieldValue(person(), r.keep.ID, "Client", "Acme")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "nobody picks an option that is gone")
}

func TestUpdateField_RefusesABadPatchAndWhoMayNot(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	f := r.field(t, "Customer", tickets.FieldText)
	r.field(t, "Region", tickets.FieldText)
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		ctx   context.Context
		id    string
		patch tickets.FieldPatch
		want  error
	}{
		"no id":              {person(), " ", tickets.FieldPatch{}, apperrs.ErrInvalid},
		"an unknown field":   {person(), "f-none", tickets.FieldPatch{}, apperrs.ErrNotFound},
		"no name":            {person(), f.ID, tickets.FieldPatch{Name: str("")}, apperrs.ErrInvalid},
		"options on a text":  {person(), f.ID, tickets.FieldPatch{Options: &[]string{"Acme"}}, apperrs.ErrInvalid},
		"another's name":     {person(), f.ID, tickets.FieldPatch{Name: str("region")}, tickets.ErrFieldName},
		"a reader":           {signedIn("rita"), f.ID, tickets.FieldPatch{Name: str("Client")}, apperrs.ErrForbidden},
		"who can't see that": {signedIn("mallory"), f.ID, tickets.FieldPatch{Name: str("Client")}, apperrs.ErrNotFound},
	} {
		_, err := r.svc.UpdateField(tc.ctx, tc.id, tc.patch)
		assert.ErrorIs(t, err, tc.want, name)
	}
	fs, err := r.svc.ListFields(person(), "project-general", true)
	require.NoError(t, err)
	assert.Equal(t, "Customer", fs[0].Name)
}

func TestSetFieldValue_HoldsAValueToItsKind(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	r.field(t, "Customer", tickets.FieldText)
	r.field(t, "Tier", tickets.FieldChoice, "Gold", "Silver")
	r.field(t, "Renewal", tickets.FieldDate)
	for name, tc := range map[string]struct{ field, value, says string }{
		"no such field":    {"Budget", "9", "Customer, Tier, Renewal"},
		"another option":   {"Tier", "Bronze", "Gold, Silver"},
		"no day":           {"Renewal", "next week", "YYYY-MM-DD"},
		"a day of no year": {"Renewal", "2026-02-30", "YYYY-MM-DD"},
		"two lines":        {"Customer", "Acme\nGlobex", "one line"},
		"a long line":      {"Customer", strings.Repeat("a", 201), "at most 200"},
	} {
		_, err := r.svc.SetFieldValue(person(), r.dup.ID, tc.field, tc.value)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
		assert.ErrorContains(t, err, tc.says, name)
	}
	assert.Empty(t, r.valuesOf(t, r.dup.ID))

	for field, value := range map[string]string{"customer": " Acme ", "Tier": "Gold", "RENEWAL": "2027-01-31"} {
		_, err := r.svc.SetFieldValue(person(), r.dup.ID, field, value)
		require.NoError(t, err, field)
	}
	assert.Equal(t, map[string]string{"Customer": "Acme", "Tier": "Gold", "Renewal": "2027-01-31"}, r.valuesOf(t, r.dup.ID))
	assert.Empty(t, r.valuesOf(t, r.keep.ID))
}

// TestSetFieldValue_AnnouncesAChangeOnceAndTheSameValueNever: the history and the event carry what it was and what it is.
func TestSetFieldValue_AnnouncesAChangeOnceAndTheSameValueNever(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	f := r.field(t, "Customer", tickets.FieldText)
	changes := func() []tickets.FieldChangedEvent {
		rows, err := r.s.Outbox.Unpublished(t.Context(), 1000)
		require.NoError(t, err)
		var out []tickets.FieldChangedEvent
		for _, row := range rows {
			if row.Topic != tickets.TopicFieldChanged {
				continue
			}
			var e tickets.FieldChangedEvent
			require.NoError(t, json.Unmarshal(row.Payload, &e))
			out = append(out, e)
		}
		return out
	}

	set, err := r.svc.SetFieldValue(person(), r.dup.ID, f.ID, "Acme")
	require.NoError(t, err)
	assert.Equal(t, r.dup.Revision+1, set.Revision)
	again, err := r.svc.SetFieldValue(person(), r.dup.ID, f.ID, "Acme ")
	require.NoError(t, err)
	assert.Equal(t, set.Revision, again.Revision)
	cleared, err := r.svc.SetFieldValue(person(), r.dup.ID, f.ID, "")
	require.NoError(t, err)
	assert.Equal(t, set.Revision+1, cleared.Revision)
	assert.Empty(t, r.valuesOf(t, r.dup.ID))

	got := changes()
	require.Len(t, got, 2)
	assert.Equal(t, [2]string{"", "Acme"}, [2]string{got[0].From, got[0].To})
	assert.Equal(t, [2]string{"Acme", ""}, [2]string{got[1].From, got[1].To})
	assert.Equal(t, "Customer", got[0].Field)
}

func TestFields_WithoutAStore_AreNone(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	r.svc.SetFields(nil)
	fs, err := r.svc.ListFields(person(), "project-general", true)
	require.NoError(t, err)
	assert.Empty(t, fs)
	assert.Empty(t, r.valuesOf(t, r.dup.ID))
	_, err = r.svc.CreateField(person(), "project-general", "Customer", tickets.FieldText, nil)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.svc.UpdateField(person(), "f-1", tickets.FieldPatch{})
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = r.svc.SetFieldValue(person(), r.dup.ID, "Customer", "Acme")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// failingFields fails one call to the store by name.
type failingFields struct {
	tickets.FieldRepo
	fail string
}

func (f failingFields) ListFields(ctx context.Context, projectID string) ([]*tickets.Field, error) {
	if f.fail == "fields" {
		return nil, errDisk
	}
	return f.FieldRepo.ListFields(ctx, projectID)
}

func (f failingFields) ListFieldValues(ctx context.Context, ticketID string) ([]tickets.FieldValue, error) {
	if f.fail == "values" {
		return nil, errDisk
	}
	return f.FieldRepo.ListFieldValues(ctx, ticketID)
}

// TestSetFieldValue_WhenAReadFails_WritesNothing: a value it could not read must not be recorded as having been empty.
func TestSetFieldValue_WhenAReadFails_WritesNothing(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	r.field(t, "Customer", tickets.FieldText)
	_, err := r.svc.SetFieldValue(person(), r.dup.ID, "Customer", "Acme")
	require.NoError(t, err)
	for _, fail := range []string{"fields", "values"} {
		r.svc.SetFields(failingFields{r.s.Tickets, fail})
		_, err = r.svc.SetFieldValue(person(), r.dup.ID, "Customer", "Globex")
		require.ErrorIs(t, err, errDisk, fail)
	}
	_, err = r.svc.FieldValues(person(), r.dup.ID)
	require.ErrorIs(t, err, errDisk)
	r.svc.SetFields(failingFields{r.s.Tickets, "fields"})
	_, err = r.svc.ListFields(person(), "project-general", false)
	require.ErrorIs(t, err, errDisk)
	r.svc.SetFields(r.s.Tickets)
	assert.Equal(t, map[string]string{"Customer": "Acme"}, r.valuesOf(t, r.dup.ID))
}

func TestFieldHandler_StatusesAndBodies(t *testing.T) {
	t.Parallel()
	r := newVisualRig(t)
	const fields = "/api/ticket-fields"
	values := "/api/tickets/" + r.dup.ID + "/fields"

	rec := r.call(person(), http.MethodPost, fields, "", `{"project_id":"project-general","name":"Tier","kind":"choice","options":["Gold"]}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var f tickets.Field
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &f))

	for name, tc := range map[string]struct {
		ctx                context.Context
		method, path, body string
		want               int
	}{
		"a list of no project":      {person(), http.MethodGet, fields, "", http.StatusBadRequest},
		"another project's list":    {signedIn("mallory"), http.MethodGet, fields + "?project_id=project-general", "", http.StatusForbidden},
		"a reader's new field":      {signedIn("rita"), http.MethodPost, fields, `{"project_id":"project-general","name":"Region","kind":"text"}`, http.StatusForbidden},
		"the same name":             {person(), http.MethodPost, fields, `{"project_id":"project-general","name":"tier","kind":"text"}`, http.StatusConflict},
		"a broken new field":        {person(), http.MethodPost, fields, `{`, http.StatusBadRequest},
		"a broken patch":            {person(), http.MethodPatch, fields + "/" + f.ID, `{`, http.StatusBadRequest},
		"a patch of none":           {person(), http.MethodPatch, fields + "/f-none", `{"removed":true}`, http.StatusNotFound},
		"a broken value":            {person(), http.MethodPatch, values, `{`, http.StatusBadRequest},
		"a reader's value":          {signedIn("rita"), http.MethodPatch, values, `{"field":"Tier","value":"Gold"}`, http.StatusForbidden},
		"another project's values":  {signedIn("mallory"), http.MethodGet, values, "", http.StatusForbidden},
		"an unknown ticket's value": {person(), http.MethodPatch, "/api/tickets/t-none/fields", `{"field":"Tier","value":"Gold"}`, http.StatusNotFound},
		"a value":                   {person(), http.MethodPatch, values, `{"field":"Tier","value":"Gold"}`, http.StatusOK},
	} {
		assert.Equal(t, tc.want, r.call(tc.ctx, tc.method, tc.path, "", tc.body).Code, name)
	}

	rec = r.call(signedIn("rita"), http.MethodGet, values, "", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `[{"field_id":"`+f.ID+`","name":"Tier","kind":"choice","value":"Gold"}]`, rec.Body.String())
	require.Equal(t, http.StatusOK, r.call(person(), http.MethodPatch, fields+"/"+f.ID, "", `{"removed":true}`).Code)
	list := func(query string) string {
		return r.call(signedIn("rita"), http.MethodGet, fields+"?project_id=project-general"+query, "", "").Body.String()
	}
	assert.JSONEq(t, `[]`, list(""))
	assert.Contains(t, list("&removed=true"), f.ID)
}
