package harness

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

func TestCapDetail_CutsOnARuneBoundary(t *testing.T) {
	long := strings.Repeat("é", MaxActivityDetail)
	got := CapDetail(long)
	assert.LessOrEqual(t, len(got), MaxActivityDetail)
	assert.True(t, strings.HasSuffix(got, "é"), "never ends mid-rune")
	assert.Equal(t, "short", CapDetail("short"))
}

func TestPreview_FlattensAndTruncates(t *testing.T) {
	assert.Equal(t, "a b c", Preview("a\n  b\t c", 10))
	assert.Equal(t, "abc…", Preview("abcdef", 3))
	assert.Equal(t, "", Preview("  \n ", 5))
}

func TestCleanOptions(t *testing.T) {
	tests := []struct {
		name    string
		in      []OptionSetting
		want    []OptionSetting
		wantErr bool
	}{
		{"none", nil, nil, false},
		{"choice and switch trimmed", []OptionSetting{{ID: " effort ", Value: " high "}, {ID: "fastMode", Value: false}},
			[]OptionSetting{{ID: "effort", Value: "high"}, {ID: "fastMode", Value: false}}, false},
		{"missing id", []OptionSetting{{ID: " ", Value: "high"}}, nil, true},
		{"blank choice", []OptionSetting{{ID: "effort", Value: "  "}}, nil, true},
		{"set twice", []OptionSetting{{ID: "effort", Value: "low"}, {ID: "effort", Value: "high"}}, nil, true},
		{"number", []OptionSetting{{ID: "effort", Value: 3.0}}, nil, true},
		{"object", []OptionSetting{{ID: "effort", Value: map[string]any{}}}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CleanOptions(tt.in)
			if tt.wantErr {
				assert.ErrorIs(t, err, apperrs.ErrInvalid)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// A detail over the cap is cut mid-escape, so it must be masked whole before the cut, where it is still valid JSON.
func TestCapDetail_MasksBeforeItCuts(t *testing.T) {
	learned := "acme-learned-value-9f2k"
	redact.Learn(learned)
	env := "API_SECRET=\"hunter2hunter2\"\n\t" + learned + "\nDB=postgres://app:p&ssw0rd&more@db/app\n" + `{"password":"hunter2hunter2"}` + "\n"
	raw, err := json.Marshal(map[string]any{"input": map[string]string{"cmd": "cat .env"}, "result": env + strings.Repeat("x", MaxActivityDetail)})
	require.NoError(t, err)

	got := CapDetail(string(raw))

	assert.LessOrEqual(t, len(got), MaxActivityDetail)
	for _, leaked := range []string{"hunter2hunter2", learned, "p&ssw0rd", `p&ssw0rd`} {
		assert.NotContains(t, got, leaked)
	}
}

func TestPreview_MasksBeforeItCuts(t *testing.T) {
	token := "dep_" + strings.Repeat("A1b2-", 9)
	assert.Equal(t, "curl -H "+redact.Placeholder, Preview("curl -H "+token, 40))
}
