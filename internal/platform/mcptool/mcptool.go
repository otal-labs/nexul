// Package mcptool is the MCP tool contract every domain declares its tools with; only internal/mcp speaks the protocol.
package mcptool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Hints are the tool annotations clients decide confirmations from; each zero value is the protocol's conservative default.
type Hints struct {
	// ReadOnly: the tool changes nothing.
	ReadOnly bool
	// Additive: the tool only adds, never overwrites or deletes. Ignored when ReadOnly.
	Additive bool
	// Idempotent: repeating the call with the same arguments changes nothing more. Ignored when ReadOnly.
	Idempotent bool
	// Local: the tool touches only Nexul's own database, never GitHub, Cloudflare, a harness, or a machine.
	Local bool
	// MintsCredential: the result hands out a token, link or install command, so a sign-in grant may not call it (ADR 0204).
	MintsCredential bool
	// PersonOnly answers every call, whatever credential makes it, before anything else runs: the act is a person's, in
	// the app, and the tool stays to say so (ADR 0309).
	PersonOnly error
}

// Tool is one MCP tool: what tools/list shows and the handler tools/call runs.
type Tool struct {
	Name        string
	Title       string
	Description string
	Hints       Hints
	InputSchema *jsonschema.Schema
	// Rules are what its arguments ask of each other, set by With.
	Rules []Rule
	// Call receives the raw arguments object; tools built with New validate and decode it before the handler runs.
	Call func(ctx context.Context, args json.RawMessage) (any, error)
}

// New builds a Tool whose input schema is inferred from In, and whose Call validates the arguments against it,
// decodes them into In, and runs h. It panics when In has no JSON Schema, which only a programming error causes.
func New[In any](name, title, description string, hints Hints, h func(ctx context.Context, in In) (any, error)) Tool {
	in, err := schemaOf[In]()
	if err != nil {
		panic(fmt.Sprintf("mcptool: tool %s: %v", name, err))
	}
	return Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Hints:       hints,
		InputSchema: in.schema,
		Call: func(ctx context.Context, raw json.RawMessage) (any, error) {
			args, err := decode[In](in.resolved, raw)
			if err != nil {
				return nil, err
			}
			return h(ctx, args)
		},
	}
}

// inferred is an input type's schema; whoever lists it changes a copy.
type inferred struct {
	schema   *jsonschema.Schema
	resolved *jsonschema.Resolved
}

// schemas keeps each input type's schema once inferred: it depends on the type alone, and the tools are listed for the MCP
// server and again for what a token may ask before.
var schemas sync.Map

func schemaOf[In any]() (inferred, error) {
	key := reflect.TypeFor[In]()
	if kept, ok := schemas.Load(key); ok {
		return kept.(inferred), nil
	}
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		return inferred{}, err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return inferred{}, err
	}
	kept, _ := schemas.LoadOrStore(key, inferred{schema, resolved})
	return kept.(inferred), nil
}

// staleSchemaHint: a stateless server can't tell a client holding a pre-upgrade tool list that the tools changed.
const staleSchemaHint = "If they match the schema you were given, your tool list is from an older Nexul: reconnect to its MCP server to load the current tools"

// wrongType is the value a schema error quotes, which may be a key sent in the wrong shape.
var wrongType = regexp.MustCompile(`(?s)\btype: .* has type`)

func decode[In any](resolved *jsonschema.Resolved, args json.RawMessage) (In, error) {
	var in In
	args = bytes.TrimSpace(args)
	if len(args) == 0 || bytes.Equal(args, []byte("null")) {
		args = []byte("{}")
	}
	var instance any
	if err := json.Unmarshal(args, &instance); err != nil {
		return in, fmt.Errorf("%w: arguments are not valid JSON: %v", apperrs.ErrInvalid, err)
	}
	if err := resolved.Validate(instance); err != nil {
		return in, fmt.Errorf("%w: the arguments do not match this tool's input schema: %s. %s", apperrs.ErrInvalid, wrongType.ReplaceAllString(err.Error(), "type: this has type"), staleSchemaHint)
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return in, fmt.Errorf("%w: %v", apperrs.ErrInvalid, err)
	}
	return in, nil
}

// DefaultLimit and MaxLimit bound every list a tool returns.
const (
	DefaultLimit = paging.DefaultLimit
	MaxLimit     = paging.MaxLimit
)

// PageArgs is embedded in a list tool's input so every list takes the same limit and offset.
type PageArgs struct {
	Limit  int `json:"limit,omitzero" jsonschema:"1 to 100, default 50."`
	Offset int `json:"offset,omitzero" jsonschema:"The last page's next_offset."`
}

// Window is the stretch of the list the arguments ask for; out-of-range values fall back to the defaults.
func (p PageArgs) Window() paging.Window {
	return paging.Window{Offset: p.Offset, Limit: p.Limit}.Clamped()
}

// Page is a bounded slice of a list plus what the caller needs to fetch the rest.
type Page[T any] struct {
	Items      []T  `json:"items"`
	Total      int  `json:"total"`
	HasMore    bool `json:"has_more"`
	NextOffset int  `json:"next_offset,omitzero"`
}

// PageOf shapes the items a use-case read at w from a list total long, after its filters and access.
func PageOf[T any](items []T, total int, w paging.Window) Page[T] {
	end := w.Offset + len(items)
	page := Page[T]{Items: items, Total: total, HasMore: end < total}
	if page.HasMore {
		page.NextOffset = end
	}
	return page
}

// Paginate pages a list that arrives whole, from an external API or a handful of configuration rows; a list read
// from a table that grows pages in SQL and shapes its result with PageOf instead (ADR 0140).
func Paginate[T any](items []T, p PageArgs) Page[T] {
	w := p.Window()
	start := min(w.Offset, len(items))
	end := min(start+w.Limit, len(items))
	return PageOf(items[start:end], len(items), paging.Window{Offset: start, Limit: w.Limit})
}

// PartialError is an update that applied some steps before one failed; the adapter shows Applied even when it must
// hide Err, because each step committed on its own.
type PartialError struct {
	Applied []string
	Err     error
}

func (e *PartialError) Error() string {
	return fmt.Sprintf("%v; already applied: %s", e.Err, strings.Join(e.Applied, ", "))
}

func (e *PartialError) Unwrap() error { return e.Err }

// StepErr says which steps already took effect when a later one failed; with none, err is the whole answer.
func StepErr(applied []string, step string, err error) error {
	if len(applied) == 0 {
		return err
	}
	return &PartialError{Applied: applied, Err: fmt.Errorf("%s: %w", step, err)}
}

// Deleted is what every delete tool returns, so the model can confirm the effect.
type Deleted struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

// Gone reports id as deleted.
func Gone(id string) Deleted {
	return Deleted{ID: id, Deleted: true}
}

// File is a result that carries a file: Meta goes out as JSON text beside the bytes, which the adapter shows by
// MIMEType as an image the model can see, as text, or as a binary resource at URI.
type File struct {
	Meta     any
	URI      string
	MIMEType string
	Data     []byte
	// Outside is a file no person uploaded, such as a mail's.
	Outside bool
}
