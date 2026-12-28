package secretref_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/secretref/secretreftest"
)

func TestRegistry_For(t *testing.T) {
	op := &secretreftest.Fake{}
	other := &secretreftest.Fake{SchemeName: "vault"}
	reg := secretref.NewRegistry(op, other)

	tests := []struct {
		name  string
		value string
		want  secretref.Resolver
		err   bool
	}{
		{"op reference", "op://v/i/f", op, false},
		{"literal", "hunter2", nil, true},
		{"malformed reference", "op://v/i", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := reg.For(tt.value)
			if tt.err {
				require.ErrorIs(t, err, secretref.ErrNoResolver)
				assert.NotContains(t, err.Error(), tt.value)
				return
			}
			require.NoError(t, err)
			assert.Same(t, tt.want, got)
		})
	}

	_, err := secretref.NewRegistry(other).For("op://v/i/f")
	require.ErrorIs(t, err, secretref.ErrNoResolver)
}
