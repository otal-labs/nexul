package publicweb

import _ "embed"

// Tokens opens every public page's <style> with the roles of web/src/index.css they use; TestTokens_MatchTheWebApp holds it to them.
//
//go:embed tokens.css
var Tokens string
