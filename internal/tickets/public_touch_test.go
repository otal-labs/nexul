package tickets

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/publicweb/testutil"
)

// Strangers open these pages on phones: a field under 16px zooms iOS on focus, a control under 44px misses the finger.
func TestPublicPages_KeepFieldsAt16pxAndControlsAt44px(t *testing.T) {
	var intake, board strings.Builder
	require.NoError(t, intakeTemplate.Execute(&intake, intakeView{Title: "Report a bug"}))
	require.NoError(t, boardTemplates.ExecuteTemplate(&board, "board", boardView{&PublicBoard{Title: "Ideas", Site: "acme"}, BoardVisitor{Address: "alice@example.com"}}))
	for _, tt := range []struct {
		name, page   string
		fields, taps []string
	}{
		{"intake form", intake.String(), []string{"input", "textarea"}, []string{"button"}},
		{"feedback board", board.String(), []string{"input", "textarea"}, []string{"button", ".back"}},
		{"widget", intakeWidget, []string{"input:not([type=checkbox])", "textarea"}, []string{".open", ".send", ".cancel", "label.check"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testutil.AssertTouchSizes(t, tt.page, tt.fields, tt.taps)
		})
	}
}

func TestPublicPages_ShowTypedTextInItsOwnDirection(t *testing.T) {
	const typed = "الزر لا يعمل (404)."
	request := BoardRequest{ID: "r-1", Title: typed, Body: typed}
	for name, tt := range map[string]struct {
		data  any
		shown int
	}{
		"board":   {boardView{&PublicBoard{Title: typed, Site: "acme", Requests: []BoardRequest{request}}, BoardVisitor{}}, 2},
		"request": {PublicRequest{Title: "Ideas", Site: "acme", Request: request, Comments: []BoardComment{{Body: typed}}}, 3},
	} {
		var page strings.Builder
		require.NoError(t, boardTemplates.ExecuteTemplate(&page, name, tt.data))
		testutil.AssertOwnDirection(t, page.String(), typed, tt.shown)
	}
	var intake strings.Builder
	require.NoError(t, intakeTemplate.Execute(&intake, intakeView{Title: typed, In: IntakeSubmission{Description: typed}}))
	testutil.AssertOwnDirection(t, strings.Replace(intake.String(), ` maxlength="10000">`, ">", 1), typed, 2)
}
