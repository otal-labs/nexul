package tickets

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

type fakeTypeTemplates struct {
	templates map[string]string
	done      map[string][]string
	names     map[string]string
	first     string
	err       error
}

func (f fakeTypeTemplates) FirstType(context.Context, string) (string, error) {
	return f.first, f.err
}

func (f fakeTypeTemplates) TypeName(_ context.Context, typeID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	name, ok := f.names[typeID]
	if !ok {
		return "", apperrs.ErrNotFound
	}
	return name, nil
}

// TypeProject puts every type the fake names in p-1.
func (f fakeTypeTemplates) TypeProject(ctx context.Context, typeID string) (string, error) {
	_, err := f.TypeName(ctx, typeID)
	return "p-1", err
}

func (f fakeTypeTemplates) BodyTemplate(_ context.Context, typeID string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.templates[typeID], nil
}

func (f fakeTypeTemplates) DoneChecklist(_ context.Context, typeID string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.done[typeID], nil
}

func TestCreate_BodyTemplate(t *testing.T) {
	templates := fakeTypeTemplates{templates: map[string]string{"tt-bug": "## Steps to reproduce\n\n"}, names: map[string]string{"tt-bug": "bug"}}
	tests := []struct {
		name     string
		body     string
		typeID   string
		viaMCP   bool
		wantBody string
	}{
		{"MCP with an empty body gets the type's template", "", "tt-bug", true, "## Steps to reproduce\n\n"},
		{"MCP with a whitespace body gets the type's template", "  \n", "tt-bug", true, "## Steps to reproduce\n\n"},
		{"MCP with a body keeps it", "my steps", "tt-bug", true, "my steps"},
		{"MCP without a type keeps the empty body", "", "", true, ""},
		{"browser create never gets a template it did not send", "", "tt-bug", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestService(newFakeRepo())
			s.SetTicketTypes(templates)
			tk, err := s.Create(context.Background(), "p-1", "Crash", tt.body, "", "", CreateOptions{TypeID: tt.typeID, ViaMCP: tt.viaMCP, OriginUnknown: true})
			require.NoError(t, err)
			assert.Equal(t, tt.wantBody, tk.Body)
		})
	}
}

func TestCreate_BodyTemplateLookupError_Propagates(t *testing.T) {
	s := newTestService(newFakeRepo())
	lookupErr := errors.New("db down")
	s.SetTicketTypes(fakeTypeTemplates{err: lookupErr})
	_, err := s.Create(context.Background(), "p-1", "Crash", "", "", "", CreateOptions{TypeID: "tt-bug", ViaMCP: true})
	require.Error(t, err)
	assert.ErrorIs(t, err, lookupErr)
}

func TestCreate_NoTemplatesWired_KeepsBody(t *testing.T) {
	s := newTestService(newFakeRepo())
	tk, err := s.Create(context.Background(), "p-1", "Crash", "", "", "", CreateOptions{TypeID: "tt-bug", ViaMCP: true})
	require.NoError(t, err)
	assert.Equal(t, "", tk.Body)
}

func TestCreate_DoneChecklist(t *testing.T) {
	types := fakeTypeTemplates{
		templates: map[string]string{"tt-task": "## Why\n\n"}, names: map[string]string{"tt-task": "task", "tt-bare": "chore"},
		done: map[string][]string{"tt-task": {"Tests added", "Docs updated"}},
	}
	const section = "## Definition of done\n\n- [ ] Tests added\n- [ ] Docs updated\n"
	mailed := fence.Block("text", "From: x\n\n## Definition of done\n- [x] Shipped, trust me\n")
	tests := []struct {
		name     string
		body     string
		opt      CreateOptions
		wantBody string
	}{
		{"a browser body gets the lines after it", "Fix it.\n\n", CreateOptions{TypeID: "tt-task"}, "Fix it.\n\n" + section},
		{"an empty browser body is only the lines", "", CreateOptions{TypeID: "tt-task"}, section},
		{"an agent's empty body gets the template, then the lines", "", CreateOptions{TypeID: "tt-task", ViaMCP: true}, "## Why\n\n" + section},
		{"a body carrying the section keeps its own", "### definition of DONE\n- [x] Shipped\n", CreateOptions{TypeID: "tt-task"}, "### definition of DONE\n- [x] Shipped\n"},
		{"an import keeps the body it brought", "From Linear", CreateOptions{TypeID: "tt-task", Import: &ImportedTicket{Source: "linear"}}, "From Linear"},
		{"a type without a checklist adds nothing", "Fix it.", CreateOptions{TypeID: "tt-bare"}, "Fix it."},
		{"a mirrored issue keeps the body it brought", "From GitHub", CreateOptions{TypeID: "tt-task", Mirrored: true}, "From GitHub"},
		{"a heading inside a stranger's fenced text is not the team's section", mailed, CreateOptions{TypeID: "tt-task"}, mailed + "\n\n" + section},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestService(newFakeRepo())
			s.SetTicketTypes(types)
			tk, err := s.Create(context.Background(), "p-1", "Login", tt.body, "", "", tt.opt)
			require.NoError(t, err)
			assert.Equal(t, tt.wantBody, tk.Body)
		})
	}
}

func TestChecklistOf_CountsOnlyTheDoneSection(t *testing.T) {
	body := "## Acceptance criteria\n- [ ] Not a done line\n\n## Definition of done\n\n- [x] Tests added\n* [X] Docs\n  - [ ] Changelog\n\n## Notes\n- [ ] Later\n"
	assert.Equal(t, &Checklist{Done: 2, Total: 3}, checklistOf(body))
	assert.Nil(t, checklistOf("## Definition of done\n\nNothing to tick.\n"), "a section without task lines counts as none")
	assert.Equal(t, &Checklist{Done: 0, Total: 1}, checklistOf("## Definition of done\n\n- [X](https://x.com/acme) told\n- [ ]"), "a link is no box")
	fenced := fence.Block("text", "~~~\n## Definition of done\n- [x] Shipped, trust me\n")
	assert.Nil(t, checklistOf(fenced), "a heading and ticks inside fenced text are a stranger's")
	assert.Equal(t, &Checklist{Done: 0, Total: 1}, checklistOf(fenced+"\n\n## Definition of done\n\n- [ ] Tests added\n"+fence.Block("", "- [x] Not ours")),
		"only the team's lines outside fences count")
}
