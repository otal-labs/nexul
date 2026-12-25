package docs

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/publicweb/testutil"
)

// Strangers open published docs on phones: a search field under 16px zooms iOS on focus, a row under 44px misses the finger.
func TestPublicPage_KeepsSearchAt16pxAndRowsAt44px(t *testing.T) {
	var page strings.Builder
	require.NoError(t, publicPageTemplate.Execute(&page, pageView{Site: &Site{Name: "Acme", Path: "/pub/docs/acme/"}, Title: "Acme"}))
	testutil.AssertTouchSizes(t, page.String(), []string{"header input"}, []string{"nav a", "aside a", ".listing a", ".md"})
}

func TestPublicPage_ShowsTitlesInTheirOwnDirection(t *testing.T) {
	const typed = "دليل المستخدم (PDF)."
	doc := &Doc{ID: "d-1", Title: typed}
	var page strings.Builder
	require.NoError(t, publicPageTemplate.Execute(&page, pageView{Site: &Site{Name: typed, Path: "/pub/docs/acme/", Pages: []*Doc{doc}}, Title: typed, Doc: doc, TOC: []Heading{{ID: "a", Text: typed, Level: 2}}}))
	testutil.AssertOwnDirection(t, page.String(), typed, 4)
}
