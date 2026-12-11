package plays

import (
	"strconv"
	"strings"
	"testing"
)

// FuzzInputsBlock: a pressed play's values are anyone's text, so each reaches the prompt as one quoted line that reads
// back as the value, and never as a line of its own that names another input.
func FuzzInputsBlock(f *testing.F) {
	f.Add("hi\"\n- other: \"x\"", "1e3", "true", "b")
	f.Add("\u202e\x00\xff", "NaN", "maybe", "z")
	f.Fuzz(func(t *testing.T, text, number, boolean, choice string) {
		defs := []Input{
			{Name: "text_in", Type: InputText}, {Name: "num", Type: InputNumber}, {Name: "flag", Type: InputBoolean},
			{Name: "pick", Type: InputChoice, Options: []string{"a", "b"}},
		}
		values, err := resolveInputs(defs, map[string]any{"text_in": text, "num": number, "flag": boolean, "pick": choice})
		if err != nil {
			return
		}
		blocks := inputsBlocks(defs, values)
		if len(values) == 0 {
			return
		}
		lines := strings.Split(blocks[0], "\n")[1:]
		if len(lines) != len(values) {
			t.Fatalf("%d values became %d lines: %q", len(values), len(lines), blocks[0])
		}
		i := 0
		for _, d := range defs {
			if _, set := values[d.Name]; !set {
				continue
			}
			name, quoted, ok := strings.Cut(strings.TrimPrefix(lines[i], "- "), ": ")
			i++
			got, err := strconv.Unquote(quoted)
			if !ok || name != d.Name || err != nil || got != values[d.Name] {
				t.Fatalf("line %q does not read back as %s=%q", lines[i-1], d.Name, values[d.Name])
			}
		}
		if n, err := strconv.ParseFloat(values["num"], 64); values["num"] != "" && err != nil || values["num"] != "" && strconv.FormatFloat(n, 'f', -1, 64) != values["num"] {
			t.Fatalf("number %q does not round-trip", values["num"])
		}
	})
}
