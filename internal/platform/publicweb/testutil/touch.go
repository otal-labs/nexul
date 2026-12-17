// Package testutil holds checks the pages for people with no account share in their tests. It is exempt from the
// coverage gate (see the testing standard).
package testutil

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	styleBlock = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
	// A rule with no braces inside, so a media block's rules read as rules of their own.
	cssRule = regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	pixels  = regexp.MustCompile(`(\d+(?:\.\d+)?)px`)
	media   = regexp.MustCompile(`@media([^{]*)\{((?:[^{}]*\{[^{}]*\})*\s*)\}`)
)

// onPhone keeps the media blocks a phone in a touch context applies, so a size set only for a mouse or a wide screen
// never counts.
func onPhone(css string) string {
	return media.ReplaceAllStringFunc(css, func(block string) string {
		m := media.FindStringSubmatch(block)
		cond := strings.ReplaceAll(m[1], " ", "")
		if strings.Contains(cond, "(pointer:coarse)") || strings.Contains(cond, "(prefers-color-scheme:") {
			return m[2]
		}
		return ""
	})
}

// AssertTouchSizes fails when a field selector's font size resolves under 16px, which makes iOS zoom the page on
// focus, or when a field's or a tap target's min-height is under 44px, the touch floor (practices/design-language.md).
// Selectors are matched as written in the page's <style> blocks, such as "input" or ".send".
func AssertTouchSizes(t *testing.T, page string, fields, taps []string) {
	t.Helper()
	blocks := styleBlock.FindAllStringSubmatch(page, -1)
	require.NotEmpty(t, blocks, "the page has a <style> block")
	var css strings.Builder
	for _, b := range blocks {
		css.WriteString(b[1])
	}
	for _, f := range fields {
		size, height := resolve(css.String(), f)
		assert.GreaterOrEqual(t, pixelsOf(size), 16.0, "%s font size is %q", f, size)
		assert.GreaterOrEqual(t, pixelsOf(height), 44.0, "%s min-height is %q", f, height)
	}
	for _, s := range taps {
		_, height := resolve(css.String(), s)
		assert.GreaterOrEqual(t, pixelsOf(height), 44.0, "%s min-height is %q", s, height)
	}
}

// resolve reads the font size and min-height a selector ends with, taking its rules and "*" in source order.
// shortcut: source order, not specificity; holds while each page's universal rule comes first.
func resolve(css, selector string) (size, height string) {
	for _, m := range cssRule.FindAllStringSubmatch(onPhone(css), -1) {
		if !names(m[1], selector) {
			continue
		}
		for _, decl := range strings.Split(m[2], ";") {
			prop, value, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			prop, value = strings.TrimSpace(prop), strings.TrimSpace(value)
			switch prop {
			case "font":
				size = value
				if px := pixels.FindString(value); px != "" {
					size = px
				}
			case "font-size":
				size = value
			case "min-height":
				height = value
			}
		}
	}
	return size, height
}

func names(list, selector string) bool {
	for _, s := range strings.Split(list, ",") {
		s = strings.Join(strings.Fields(s), " ")
		if s == selector || s == "*" {
			return true
		}
	}
	return false
}

// pixelsOf is a px length's number, or 0 for anything else (inherit, em, unset), which fails the floor.
func pixelsOf(v string) float64 {
	m := pixels.FindStringSubmatch(v)
	if m == nil || m[0] != v {
		return 0
	}
	n, _ := strconv.ParseFloat(m[1], 64) //nolint:errcheck // the pattern matched only a number
	return n
}
