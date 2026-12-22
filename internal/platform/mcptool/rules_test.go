package mcptool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestWith_RefusesWhatWouldBeLeftOut(t *testing.T) {
	type in struct {
		Where string `json:"where"`
		ID    string `json:"id,omitempty"`
		Log   *struct {
			Lines int `json:"lines,omitempty"`
		} `json:"log,omitempty"`
		Only  bool              `json:"only,omitempty"`
		Lock  *bool             `json:"lock,omitempty"`
		Names []string          `json:"names,omitempty"`
		Env   map[string]string `json:"env,omitempty"`
		PageArgs
	}
	tool := New("x_list", "X", "x", Hints{}, func(context.Context, in) (any, error) { return "ran", nil }).With(Only("only", "names"), Needs("log", "id"))
	for _, tt := range []struct{ name, args, says string }{
		{"alone", `{"where":"w","only":true}`, ""},
		{"with what it may go with, and a page", `{"where":"w","only":true,"names":["a"],"offset":50}`, ""},
		{"with another", `{"where":"w","only":true,"id":"a","env":{"K":"v"}}`, "only goes only with names; nothing was done. Leave out env, id"},
		{"a client that fills every field in", `{"where":"w","only":true,"id":"","log":null,"lock":null,"names":[],"env":{}}`, ""},
		{"the zero of a field that can be null is a choice", `{"where":"w","only":true,"lock":false}`, "Leave out lock"},
		{"the argument itself not set", `{"where":"w","only":false,"id":"a"}`, ""},
		{"an empty object asks for its defaults", `{"where":"w","log":{}}`, "log needs id"},
		{"with what it needs", `{"where":"w","id":"a","log":{}}`, ""},
		{"an unknown argument is the schema's to refuse", `{"where":"w","only":true,"nope":1}`, "do not match this tool's input schema"},
		{"no arguments", ``, "do not match this tool's input schema"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, err := tool.Call(t.Context(), json.RawMessage(tt.args))
			if tt.says == "" {
				require.NoError(t, err)
				assert.Equal(t, "ran", out)
				return
			}
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.ErrorContains(t, err, tt.says)
		})
	}
	assert.PanicsWithValue(t, "mcptool: tool x_list: a rule names gone, which it does not take", func() { tool.With(Only("only", "gone")) })
}
