package mcptool

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Rule is what giving one argument asks of the others. A call that breaks one is refused, so no tool answers as if it had
// done all of a call it did part of.
type Rule struct {
	Arg string
	// Only are the arguments that may go with Arg; the required ones, limit and offset always may. Nil sets no limit.
	Only []string
	// Needs are the arguments of which one must be given with Arg.
	Needs []string
}

// Only lets arg be given with the others named and nothing else.
func Only(arg string, with ...string) Rule { return Rule{Arg: arg, Only: append([]string{}, with...)} }

// Needs lets arg be given only when one of the others is.
func Needs(arg string, one ...string) Rule { return Rule{Arg: arg, Needs: one} }

// With holds the tool's calls to rules. It panics on a name the tool does not take, which only a programming error causes.
func (t Tool) With(rules ...Rule) Tool {
	for _, r := range rules {
		for _, name := range slices.Concat([]string{r.Arg}, r.Only, r.Needs) {
			if t.InputSchema.Properties[name] == nil {
				panic(fmt.Sprintf("mcptool: tool %s: a rule names %s, which it does not take", t.Name, name))
			}
		}
	}
	call := t.Call
	t.Rules = append(slices.Clone(t.Rules), rules...)
	t.Call = func(ctx context.Context, args json.RawMessage) (any, error) {
		if err := t.checkRules(args); err != nil {
			return nil, err
		}
		return call(ctx, args)
	}
	return t
}

func (t Tool) checkRules(args json.RawMessage) error {
	var sent map[string]json.RawMessage
	if json.Unmarshal(args, &sent) != nil {
		return nil // Call says what is wrong with it
	}
	given := []string{}
	for name, raw := range sent {
		if p := t.InputSchema.Properties[name]; p != nil && says(p, raw) {
			given = append(given, name)
		}
	}
	slices.Sort(given)
	for _, r := range t.Rules {
		if !slices.Contains(given, r.Arg) {
			continue
		}
		if err := r.check(given, t.InputSchema.Required); err != nil {
			return err
		}
	}
	return nil
}

func (r Rule) check(given, required []string) error {
	if r.Needs != nil && !slices.ContainsFunc(r.Needs, func(n string) bool { return slices.Contains(given, n) }) {
		return fmt.Errorf("%w: %s needs %s", apperrs.ErrInvalid, r.Arg, strings.Join(r.Needs, " or "))
	}
	if r.Only == nil {
		return nil
	}
	may := slices.Concat([]string{r.Arg, "limit", "offset"}, required, r.Only)
	extra := slices.DeleteFunc(slices.Clone(given), func(n string) bool { return slices.Contains(may, n) })
	if len(extra) == 0 {
		return nil
	}
	if len(r.Only) == 0 {
		return fmt.Errorf("%w: %s goes alone; nothing was done. Leave out %s, or send it in another call", apperrs.ErrInvalid, r.Arg, strings.Join(extra, ", "))
	}
	return fmt.Errorf("%w: %s goes only with %s; nothing was done. Leave out %s, or send it in another call",
		apperrs.ErrInvalid, r.Arg, strings.Join(r.Only, ", "), strings.Join(extra, ", "))
}

// says reports an argument that asks for something: a client may fill in every field it is shown, so null, an empty list and
// the zero of a field that cannot be null say nothing.
func says(p *jsonschema.Schema, raw json.RawMessage) bool {
	var v any
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return false
	}
	switch v := v.(type) {
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0 || len(p.Properties) > 0
	}
	nullable := slices.Contains(p.Types, "null")
	return nullable || (v != false && v != "" && v != 0.0)
}
