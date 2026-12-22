package eventbus_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func TestSplitAudience_TakesOffWhatToPeoplePutOnAndNothingElse(t *testing.T) {
	type gone struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}
	// The name quotes the key itself, as a person's own text may.
	payload := gone{Name: `"_audience": <b>`}
	plain, err := json.Marshal(struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}{payload.Name, []string{}})
	require.NoError(t, err)
	for name, tt := range map[string]struct {
		stored any
		want   []string
	}{
		"people named":       {eventbus.ToPeople(payload, []string{"u-alice", "u-bob"}), []string{"u-alice", "u-bob"}},
		"nobody named":       {eventbus.ToPeople(payload, nil), []string{}},
		"no audience at all": {json.RawMessage(plain), nil},
	} {
		stored, err := json.Marshal(tt.stored)
		require.NoError(t, err, name)
		got, audience := eventbus.SplitAudience(stored)
		assert.JSONEq(t, string(plain), string(got), name)
		assert.Equal(t, tt.want, audience, name)
	}
}

func TestToPeople_APayloadThatIsNoObjectIsRefused(t *testing.T) {
	_, err := json.Marshal(eventbus.ToPeople([]string{"a"}, []string{"u-alice"}))
	assert.Error(t, err)
}
