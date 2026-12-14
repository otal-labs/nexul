package publicweb

import (
	"maps"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// block returns the body of the first rule that opens with head at the start of a line.
func block(t *testing.T, css, head string) string {
	t.Helper()
	at := strings.Index(css, "\n"+head+" {")
	require.GreaterOrEqual(t, at, 0, "no %q block", head)
	body := css[at+len(head)+3:]
	depth := 1
	for i, c := range body {
		depth += map[rune]int{'{': 1, '}': -1}[c]
		if depth == 0 {
			return body[:i]
		}
	}
	require.Fail(t, "unclosed block", head)
	return ""
}

// props reads a block's custom properties, whitespace collapsed so layout never counts as drift.
func props(body string) map[string]string {
	out := map[string]string{}
	for _, decl := range strings.Split(cssComment.ReplaceAllString(body, ""), ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(decl), ":")
		if !ok || !strings.HasPrefix(name, "--") {
			continue
		}
		out[name] = strings.Join(strings.Fields(value), " ")
	}
	return out
}

// over lays a dark block on its light one, as a dark block names only the roles it changes.
func over(light, dark map[string]string) map[string]string {
	out := maps.Clone(light)
	maps.Copy(out, dark)
	return out
}

// Every role the public pages share has the web app's value in light and in dark, so a token changes in one place's
// review and the pages follow it.
func TestTokens_MatchTheWebApp(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/index.css")
	require.NoError(t, err)
	web := "\n" + cssComment.ReplaceAllString(string(raw), "")
	webLight := props(block(t, web, ":root"))
	webDark := over(webLight, props(block(t, web, ".dark")))

	shared := "\n" + cssComment.ReplaceAllString(Tokens, "")
	media := block(t, shared, "@media (prefers-color-scheme: dark)")
	light := props(block(t, shared, ":root"))
	dark := over(light, props(block(t, "\n"+strings.TrimSpace(media), ":root")))

	require.NotEmpty(t, light)
	for name, value := range light {
		require.Contains(t, webLight, name, "%s is not a role of web/src/index.css", name)
		assert.Equal(t, webLight[name], value, "%s in light", name)
		assert.Equal(t, webDark[name], dark[name], "%s in dark", name)
	}
	for name := range dark {
		assert.Contains(t, light, name, "%s has a dark value and no light one", name)
	}
}
