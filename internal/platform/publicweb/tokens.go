package publicweb

import _ "embed"

// Tokens is the style block every public page opens its <style> with, so a page names roles, never colours.
//
//go:embed tokens.css
var Tokens string
