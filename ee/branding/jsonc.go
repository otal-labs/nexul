package branding

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// parseJSONC reads a VS Code theme file: JSON with comments and trailing commas, as the editor itself accepts.
func parseJSONC(source string) (map[string]any, error) {
	clean := []byte(stripJSONC(strings.TrimPrefix(source, "\xef\xbb\xbf")))
	var out map[string]any
	dec := json.NewDecoder(bytes.NewReader(clean))
	if err := dec.Decode(&out); err != nil || out == nil {
		return nil, fmt.Errorf("%w: this is not a VS Code color theme file: it does not hold a JSON object", apperrs.ErrInvalid)
	}
	return out, nil
}

// stripJSONC drops // and /* */ comments and commas before a closing bracket, leaving strings untouched.
func stripJSONC(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '"' {
			end := stringEnd(src, i)
			out.WriteString(src[i : end+1])
			i = end
			continue
		}
		if c != '/' || i+1 == len(src) || (src[i+1] != '/' && src[i+1] != '*') {
			out.WriteByte(c)
			continue
		}
		end, ok := skipComment(src, i)
		if !ok {
			return out.String()
		}
		i = end
		out.WriteByte(' ')
	}
	return dropTrailingCommas(out.String())
}

// stringEnd returns the index of the quote closing the string opening at i, or of the last byte when none does.
func stringEnd(src string, i int) int {
	for j := i + 1; j < len(src); j++ {
		if src[j] == '\\' {
			j++
			continue
		}
		if src[j] == '"' {
			return j
		}
	}
	return len(src) - 1
}

// skipComment returns the index of the last byte of the comment opening at i; false when a block comment never closes.
func skipComment(src string, i int) (int, bool) {
	if src[i+1] == '/' {
		end := strings.IndexByte(src[i:], '\n')
		if end < 0 {
			return len(src) - 1, true
		}
		return i + end - 1, true
	}
	end := strings.Index(src[i+2:], "*/")
	if end < 0 {
		return 0, false
	}
	return i + end + 3, true
}

func dropTrailingCommas(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	for i := 0; i < len(src); i++ {
		if src[i] == '"' {
			end := stringEnd(src, i)
			out.WriteString(src[i : end+1])
			i = end
			continue
		}
		if src[i] == ',' && closesNext(src[i+1:]) {
			continue
		}
		out.WriteByte(src[i])
	}
	return out.String()
}

func closesNext(rest string) bool {
	rest = strings.TrimLeft(rest, " \t\r\n")
	return rest != "" && (rest[0] == '}' || rest[0] == ']')
}
