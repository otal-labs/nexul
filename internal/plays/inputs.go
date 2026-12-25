package plays

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// InputType is what kind of value a play input takes (ADR 0293).
type InputType string

const (
	InputText    InputType = "text"
	InputNumber  InputType = "number"
	InputChoice  InputType = "choice"
	InputBoolean InputType = "boolean"
)

// Input is one value a play asks for when it is pressed, named in its instructions as the run's prompt lists it.
type Input struct {
	Name     string    `json:"name" jsonschema:"a-z, 0-9, _"`
	Type     InputType `json:"type" enum:"text,number,choice,boolean" jsonschema:"Kind."`
	Required bool      `json:"required,omitempty" jsonschema:"Must be set."`
	Default  string    `json:"default,omitempty" jsonschema:"If unset."`
	Options  []string  `json:"options,omitempty" jsonschema:"Choices."`
}

// Caps on a play's inputs: how many, how many choices each, and how long a value may be.
const (
	maxInputs       = 20
	maxInputOptions = 20
	maxInputOption  = 100
	maxInputValue   = 2000
	// shownOptions bounds how many of a choice's options a refusal names.
	shownOptions = 5
)

var inputName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// validateInputs checks a play's declared inputs, each default included.
func validateInputs(defs []Input) error {
	if len(defs) > maxInputs {
		return fmt.Errorf("%w: a play takes at most %d inputs", apperrs.ErrInvalid, maxInputs)
	}
	seen := map[string]bool{}
	for _, d := range defs {
		if !inputName.MatchString(d.Name) {
			return fmt.Errorf("%w: input name %q must be lower-case letters, digits and _, starting with a letter", apperrs.ErrInvalid, d.Name)
		}
		if seen[d.Name] {
			return fmt.Errorf("%w: input %q is declared twice", apperrs.ErrInvalid, d.Name)
		}
		seen[d.Name] = true
		if d.Type != InputText && d.Type != InputNumber && d.Type != InputChoice && d.Type != InputBoolean {
			return fmt.Errorf("%w: input %q type must be text, number, choice, or boolean", apperrs.ErrInvalid, d.Name)
		}
		if (d.Type == InputChoice) != (len(d.Options) > 0) || len(d.Options) > maxInputOptions {
			return fmt.Errorf("%w: input %q: a choice takes 1 to %d options, any other type none", apperrs.ErrInvalid, d.Name, maxInputOptions)
		}
		if slices.ContainsFunc(d.Options, func(o string) bool { return o == "" || utf8.RuneCountInString(o) > maxInputOption }) {
			return fmt.Errorf("%w: input %q: each option is 1 to %d characters", apperrs.ErrInvalid, d.Name, maxInputOption)
		}
		if d.Default == "" {
			continue
		}
		if _, err := inputValue(d, d.Default); err != nil {
			return fmt.Errorf("%w: default of %w", apperrs.ErrInvalid, err)
		}
	}
	return nil
}

// refuseAutoRunsWithout refuses a required input without a default while an auto play is on, since every automatic run
// would fail on it.
func refuseAutoRunsWithout(defs []Input) error {
	i := slices.IndexFunc(defs, func(d Input) bool { return d.Required && d.Default == "" })
	if i < 0 {
		return nil
	}
	return fmt.Errorf("%w: input %q is required and has no default, so every automatic run would fail on it; give it a "+
		"default or switch this play's auto plays off first", apperrs.ErrInvalid, defs[i].Name)
}

// resolveInputs checks a run's values against the play's inputs and returns each as text, defaults filled in; a run
// nobody is there to ask passes none, so a required input without a default refuses it.
func resolveInputs(defs []Input, given map[string]any) (map[string]string, error) {
	for name := range given {
		if !slices.ContainsFunc(defs, func(d Input) bool { return d.Name == name }) {
			return nil, fmt.Errorf("%w: play has no input %q", apperrs.ErrInvalid, name)
		}
	}
	var out map[string]string
	for _, d := range defs {
		raw, ok := given[d.Name]
		if !ok || raw == nil || raw == "" {
			if d.Default != "" {
				out = setInput(out, d.Name, d.Default)
				continue
			}
			if d.Required {
				return nil, fmt.Errorf("%w: input %q is required", apperrs.ErrInvalid, d.Name)
			}
			continue
		}
		v, err := inputValue(d, raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", apperrs.ErrInvalid, err)
		}
		out = setInput(out, d.Name, v)
	}
	return out, nil
}

// setInput keeps a run without values at a nil map, as a run of a play without inputs records none.
func setInput(m map[string]string, name, value string) map[string]string {
	if m == nil {
		m = map[string]string{}
	}
	m[name] = value
	return m
}

// inputValue is raw as d's type takes it, written as text; a JSON number or boolean and its text form are the same.
func inputValue(d Input, raw any) (string, error) {
	text, isText := raw.(string)
	switch d.Type {
	case InputNumber:
		return numberValue(d, raw)
	case InputBoolean:
		if b, ok := raw.(bool); ok {
			return strconv.FormatBool(b), nil
		}
		if b, err := strconv.ParseBool(strings.TrimSpace(text)); isText && err == nil {
			return strconv.FormatBool(b), nil
		}
		return "", fmt.Errorf("input %q takes true or false", d.Name)
	case InputChoice:
		if !isText || !slices.Contains(d.Options, text) {
			return "", fmt.Errorf("input %q takes one of its options, such as %s", d.Name, strings.Join(d.Options[:min(len(d.Options), shownOptions)], ", "))
		}
		return text, nil
	}
	if !isText || utf8.RuneCountInString(text) > maxInputValue {
		return "", fmt.Errorf("input %q takes text of at most %d characters", d.Name, maxInputValue)
	}
	return text, nil
}

// numberValue is raw as a finite number written as text; JSON never carries NaN or Inf, but their text forms parse.
func numberValue(d Input, raw any) (string, error) {
	n, ok := raw.(float64)
	if text, isText := raw.(string); isText {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		n, ok = parsed, err == nil
	}
	if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
		return "", fmt.Errorf("input %q takes a number", d.Name)
	}
	return strconv.FormatFloat(n, 'f', -1, 64), nil
}

// inputsBlocks lists a run's input values for its prompt, in the play's order; none when it has none.
func inputsBlocks(defs []Input, values map[string]string) []string {
	var b strings.Builder
	for _, d := range defs {
		if v, ok := values[d.Name]; ok {
			fmt.Fprintf(&b, "\n- %s: %q", d.Name, v)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	return []string{"Inputs for this run (the play's instructions name them):" + b.String()}
}

// inputsText is a play's inputs as one line for its change history.
func inputsText(defs []Input) string {
	parts := make([]string, 0, len(defs))
	for _, d := range defs {
		parts = append(parts, fmt.Sprintf("%s (%s)", d.Name, d.Type))
	}
	return strings.Join(parts, ", ")
}

// anyInputs hands a run's recorded values back as a press's, for a run started again.
func anyInputs(values map[string]string) map[string]any {
	out := make(map[string]any, len(values))
	for k, v := range values {
		out[k] = v
	}
	return out
}
