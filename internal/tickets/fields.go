package tickets

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// FieldKind is what a custom field holds; it never changes, so no stored value is ever of the wrong kind.
type FieldKind string

const (
	FieldText   FieldKind = "text"
	FieldChoice FieldKind = "choice"
	FieldDate   FieldKind = "date"
)

// FieldCustom starts a custom field's name in a ticket's history, so one named "status" never reads as the status.
const FieldCustom = "field:"

// Field is a property a project adds to its own tickets (ADR 0380).
type Field struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Kind      FieldKind `json:"kind"`
	// Options are what a choice may be set to; empty for the other kinds.
	Options   []string  `json:"options"`
	Removed   bool      `json:"removed"`
	CreatedAt time.Time `json:"created_at"`
}

// FieldValue is a custom field a ticket holds a value in.
type FieldValue struct {
	FieldID string    `json:"field_id"`
	Name    string    `json:"name"`
	Kind    FieldKind `json:"kind"`
	Value   string    `json:"value"`
}

// FieldPatch changes a field; a nil part keeps its value. Removed hides it with its values, or brings both back.
type FieldPatch struct {
	Name    *string   `json:"name"`
	Options *[]string `json:"options"`
	Removed *bool     `json:"removed"`
}

const (
	// MaxFields is how many fields a project keeps, removed ones included, since a removed one keeps its values.
	MaxFields       = 50
	maxFieldOptions = 50
	maxFieldName    = 40
	maxFieldOption  = 60
	maxFieldText    = 200
)

// FieldChange changes a field as stored and returns its events, called inside the write.
type FieldChange func(*Field) ([]eventbus.OutboxEvent, error)

// FieldRepo persists custom fields and the values tickets hold in them.
type FieldRepo interface {
	// CreateField refuses with apperrs.ErrConflict a name another shown field has, or a project already at MaxFields.
	CreateField(ctx context.Context, f *Field, evts ...eventbus.OutboxEvent) error
	GetField(ctx context.Context, id string) (*Field, error)
	// ListFields returns every field of a project, removed ones included, oldest first.
	ListFields(ctx context.Context, projectID string) ([]*Field, error)
	UpdateField(ctx context.Context, id string, change FieldChange) (*Field, error)
	// ListFieldValues returns a ticket's values in the shown fields of the project it is in.
	ListFieldValues(ctx context.Context, ticketID string) ([]FieldValue, error)
	// SetFieldValue stores a value, or drops it when empty, and counts it as a change to the ticket.
	SetFieldValue(ctx context.Context, ticketID, fieldID, value string, changes []Change, evts ...eventbus.OutboxEvent) error
}

// SetFields wires custom fields; unset, a project has none.
func (s *Service) SetFields(r FieldRepo) { s.fields = r }

// ListFields returns a project's custom fields, the removed ones too when asked; it needs tickets:read there.
func (s *Service) ListFields(ctx context.Context, projectID string, removed bool) ([]*Field, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.TicketsRead); err != nil {
		return nil, err
	}
	if s.fields == nil {
		return []*Field{}, nil
	}
	fs, err := s.fields.ListFields(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list fields of project %s: %w", projectID, err)
	}
	return slices.DeleteFunc(fs, func(f *Field) bool { return f.Removed && !removed }), nil
}

// CreateField adds a field to a project's tickets; it needs projects:write, as the project's ticket types do.
func (s *Service) CreateField(ctx context.Context, projectID, name string, kind FieldKind, options []string) (*Field, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project_id is required", apperrs.ErrInvalid)
	}
	if err := s.require(ctx, projectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	if !slices.Contains([]FieldKind{FieldText, FieldChoice, FieldDate}, kind) {
		return nil, fmt.Errorf("%w: kind %q is not text, choice or date", apperrs.ErrInvalid, kind)
	}
	name, err := cleanFieldLine("a field's name", name, maxFieldName)
	if err != nil {
		return nil, err
	}
	if options, err = cleanOptions(kind, options); err != nil {
		return nil, err
	}
	if s.fields == nil {
		return nil, fmt.Errorf("%w: custom fields are not available", apperrs.ErrNotFound)
	}
	f := &Field{ID: ids.New(), ProjectID: projectID, Name: name, Kind: kind, Options: options, CreatedAt: s.now().UTC()}
	if err := s.fields.CreateField(ctx, f, fieldChanged(f)); err != nil {
		return nil, fmt.Errorf("create field: %w", err)
	}
	return f, nil
}

// UpdateField renames a field, replaces a choice's options, or removes or restores it; it needs projects:write. A ticket
// keeps a value whose option is gone until someone changes it.
func (s *Service) UpdateField(ctx context.Context, id string, p FieldPatch) (*Field, error) {
	f, err := s.field(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.requireSeen(ctx, f.ProjectID); err != nil {
		return nil, fmt.Errorf("field %s: %w", id, err)
	}
	if err := s.require(ctx, f.ProjectID, permissions.ProjectsWrite); err != nil {
		return nil, err
	}
	if p.Name != nil {
		name, err := cleanFieldLine("a field's name", *p.Name, maxFieldName)
		if err != nil {
			return nil, err
		}
		p.Name = &name
	}
	if p.Options != nil {
		options, err := cleanOptions(f.Kind, *p.Options)
		if err != nil {
			return nil, err
		}
		p.Options = &options
	}
	f, err = s.fields.UpdateField(ctx, id, func(f *Field) ([]eventbus.OutboxEvent, error) {
		if p.Name != nil {
			f.Name = *p.Name
		}
		if p.Options != nil {
			f.Options = *p.Options
		}
		if p.Removed != nil {
			f.Removed = *p.Removed
		}
		return []eventbus.OutboxEvent{fieldChanged(f)}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("update field %s: %w", id, err)
	}
	return f, nil
}

// field loads a field without checking access, which its callers do.
func (s *Service) field(ctx context.Context, id string) (*Field, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: field id is required", apperrs.ErrInvalid)
	}
	if s.fields == nil {
		return nil, fmt.Errorf("field %s: %w", id, apperrs.ErrNotFound)
	}
	return s.fields.GetField(ctx, id)
}

// FieldValues returns the custom fields a ticket holds a value in; it needs tickets:read on the ticket.
func (s *Service) FieldValues(ctx context.Context, ticketID string) ([]FieldValue, error) {
	return readOf(ctx, s, ticketID, s.FieldValuesOf)
}

// FieldValuesOf is FieldValues for a ticket already loaded.
func (s *Service) FieldValuesOf(ctx context.Context, t *Ticket) ([]FieldValue, error) {
	if err := s.require(ctx, t.ProjectID, permissions.TicketsRead); err != nil {
		return nil, fmt.Errorf("fields of ticket %s: %w", t.ID, err)
	}
	if s.fields == nil {
		return []FieldValue{}, nil
	}
	vs, err := s.fields.ListFieldValues(ctx, t.ID)
	if err != nil {
		return nil, fmt.Errorf("fields of ticket %s: %w", t.ID, err)
	}
	return vs, nil
}

// SetFieldValue sets a ticket's value in one of its project's fields, named by id or by name ignoring case; an empty
// value clears it and the same one writes nothing.
func (s *Service) SetFieldValue(ctx context.Context, ticketID, field, value string) (*Ticket, error) {
	current, err := s.load(ctx, ticketID, permissions.TicketsWrite)
	if err != nil {
		return nil, fmt.Errorf("set a field of ticket %s: %w", ticketID, err)
	}
	f, err := s.ticketField(ctx, current.ProjectID, field)
	if err != nil {
		return nil, err
	}
	vs, err := s.fields.ListFieldValues(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("set %s of ticket %s: %w", f.Name, ticketID, err)
	}
	from := ""
	for _, v := range vs {
		if v.FieldID == f.ID {
			from = v.Value
		}
	}
	value = strings.TrimSpace(value)
	if value == from {
		return current, nil
	}
	if err := f.check(value); err != nil {
		return nil, err
	}
	updated := *current
	updated.Revision++
	actor := ActorOf(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFieldChanged, Payload: FieldChangedEvent{
		Ticket: updated, FieldID: f.ID, Field: f.Name, From: from, To: value, Actor: actor,
	}}
	if err := s.fields.SetFieldValue(ctx, ticketID, f.ID, value, s.changed(actor, FieldCustom+f.Name, from, value), evt); err != nil {
		return nil, fmt.Errorf("set %s of ticket %s: %w", f.Name, ticketID, err)
	}
	return &updated, nil
}

// ticketField finds one of a project's shown fields by id or name; its refusal names the ones there are.
func (s *Service) ticketField(ctx context.Context, projectID, ref string) (*Field, error) {
	var fs []*Field
	if s.fields != nil {
		all, err := s.fields.ListFields(ctx, projectID)
		if err != nil {
			return nil, fmt.Errorf("list fields of project %s: %w", projectID, err)
		}
		fs = all
	}
	fs = slices.DeleteFunc(fs, func(f *Field) bool { return f.Removed })
	name := strings.TrimSpace(ref)
	// The exact name first: two names may differ only in the case of a letter the store's index does not fold.
	for _, matches := range []func(*Field) bool{
		func(f *Field) bool { return f.ID == ref || f.Name == name },
		func(f *Field) bool { return strings.EqualFold(f.Name, name) },
	} {
		if i := slices.IndexFunc(fs, matches); i >= 0 {
			return fs[i], nil
		}
	}
	names := make([]string, len(fs))
	for i, f := range fs {
		names[i] = f.Name
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("%w: the ticket's project has no custom fields", apperrs.ErrInvalid)
	}
	return nil, fmt.Errorf("%w: %q is no field of the ticket's project, which has %s", apperrs.ErrInvalid, ref, strings.Join(names, ", "))
}

// check refuses a value the field's kind cannot hold; empty clears any kind.
func (f *Field) check(value string) error {
	if value == "" {
		return nil
	}
	switch f.Kind {
	case FieldChoice:
		if !slices.Contains(f.Options, value) {
			return fmt.Errorf("%w: %s takes one of %s", apperrs.ErrInvalid, f.Name, strings.Join(f.Options, ", "))
		}
		return nil
	case FieldDate:
		_, err := parseDay(f.Name, value)
		return err
	case FieldText:
		_, err := cleanFieldLine(f.Name, value, maxFieldText)
		return err
	}
	return fmt.Errorf("%w: field %s holds an unknown kind %q", apperrs.ErrInvalid, f.Name, f.Kind)
}

// cleanFieldLine trims one line of text shown in a ticket's properties, refusing an empty, long or multi-line one.
func cleanFieldLine(what, v string, most int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", fmt.Errorf("%w: %s is empty", apperrs.ErrInvalid, what)
	}
	if utf8.RuneCountInString(v) > most {
		return "", fmt.Errorf("%w: %s is at most %d characters", apperrs.ErrInvalid, what, most)
	}
	hidden := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }
	if !utf8.ValidString(v) || strings.ContainsFunc(v, hidden) {
		return "", fmt.Errorf("%w: %s is one line of plain text", apperrs.ErrInvalid, what)
	}
	return v, nil
}

// cleanOptions trims a choice's options, dropping none: a choice needs at least one, each once, and no other kind has any.
func cleanOptions(kind FieldKind, options []string) ([]string, error) {
	if kind != FieldChoice {
		if len(options) > 0 {
			return nil, fmt.Errorf("%w: only a choice field takes options", apperrs.ErrInvalid)
		}
		return []string{}, nil
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("%w: a choice field needs at least one option", apperrs.ErrInvalid)
	}
	if len(options) > maxFieldOptions {
		return nil, fmt.Errorf("%w: a choice field takes at most %d options", apperrs.ErrInvalid, maxFieldOptions)
	}
	out := make([]string, 0, len(options))
	for _, o := range options {
		o, err := cleanFieldLine("an option", o, maxFieldOption)
		if err != nil {
			return nil, err
		}
		if slices.Contains(out, o) {
			return nil, fmt.Errorf("%w: option %q is there twice", apperrs.ErrInvalid, o)
		}
		out = append(out, o)
	}
	return out, nil
}

func fieldChanged(f *Field) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFieldsChanged, Payload: FieldsChangedEvent{ProjectID: f.ProjectID, FieldID: f.ID}}
}

// ErrFieldName is a name another shown field of the project has; ErrFieldsFull a project at MaxFields.
var (
	ErrFieldName  = fmt.Errorf("%w: another field of the project has that name", apperrs.ErrConflict)
	ErrFieldsFull = fmt.Errorf("%w: a project keeps at most %d fields, removed ones included", apperrs.ErrConflict, MaxFields)
)
