package redact

import "strings"

// FramedCode reports a value that only its name or frame marks a secret, and that is code instead: an expression, or a
// text with no digit or no letter. A kind known by the value's own shape is never code.
func FramedCode(kind Kind, value string) bool {
	switch kind {
	case KindEnvSecret, KindField, KindBearer, KindURLPassword, KindNexulToken:
		return expression(value) || !strings.ContainsAny(value, "0123456789") || !strings.ContainsFunc(value, isLetter)
	}
	return false
}

// expression reports code standing where a value would: a call, an index, a template or an interpolation. A key's own
// alphabet (+ / = , ; & and a bare $) never counts, since a base64 key or a passphrase holds them as often as not.
func expression(value string) bool {
	return strings.ContainsAny(value, "(){}[]<>`") || strings.Contains(value, "${") || strings.Contains(value, "$(")
}

func isLetter(r rune) bool { return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' }
