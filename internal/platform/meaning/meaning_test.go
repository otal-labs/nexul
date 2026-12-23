package meaning

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/paging"
)

func TestPack_RefusesAVectorWithoutADirection(t *testing.T) {
	for name, v := range map[string][]float32{"none": nil, "zeros": {0, 0}, "not a number": {float32(math.Inf(1)), 1}} {
		_, err := Pack(v)
		require.Error(t, err, name)
	}
}

// The index's size and a search's time are both this many bytes a part (ADR 0550): a bigger one needs new measurements.
func TestPack_KeepsAtMost768NumbersOneByteEach(t *testing.T) {
	long := make([]float32, 3072)
	for i := range long {
		long[i] = float32(i%7) - 3
	}
	v, err := Pack(long)
	require.NoError(t, err)
	assert.Len(t, v, 4+768)
}

func TestLikeness_IsTheClosestPartsCosine(t *testing.T) {
	pack := func(x ...float32) Vector {
		v, err := Pack(x)
		require.NoError(t, err)
		return v
	}
	q := Query{Vector: pack(3, 4, 0)}
	item := append(pack(0, 0, 1), pack(30, 40, 0)...)
	assert.InDelta(t, 1, q.Likeness(item), 0.01, "one part of two points the same way, whatever its length")
	assert.InDelta(t, 0.6, q.Likeness(pack(1, 0, 0)), 0.01)
	assert.Zero(t, q.Likeness(pack(3, 4)), "a vector of another size compares with nothing")
	assert.Zero(t, q.Likeness(nil))
}

func TestClosest_KeepsWhatStandsOutFromTheRest(t *testing.T) {
	rest := func(near ...Scored) []Scored {
		for range 40 {
			near = append(near, Scored{ID: "other", Likeness: 0.4})
		}
		return near
	}
	assert.Equal(t, []string{"a", "b"}, Closest(rest(Scored{"b", 0.7}, Scored{"a", 0.8}, Scored{"c", 0.5})))
	assert.Equal(t, []string{"a", "b"}, Closest([]Scored{{"b", 0.75}, {"a", 0.8}, {"c", 0.4}}), "two good matches among few are both kept")
	assert.Empty(t, Closest(nil))
	assert.Empty(t, Closest([]Scored{{"a", 0.1}}), "nothing has anything to do with it")
	var many []Scored
	for range 30 {
		many = append(many, Scored{ID: "same", Likeness: 0.9})
	}
	assert.Len(t, Closest(many), Nearest)
}

// Pages run through the word matches and then on into what is close in meaning, each item once.
func TestAfter_PagesOnFromTheWordsIntoWhatIsClose(t *testing.T) {
	words, near := []string{"w1", "w2", "w3"}, []string{"n1", "n2"}
	var all []string
	for offset := 0; offset < 6; offset += 2 {
		w := paging.Window{Offset: offset, Limit: 2}
		page := words[min(offset, 3):min(offset+2, 3)]
		found, err := After(append([]string{}, page...), len(words), near, w, func(ids []string) ([]string, error) { return ids, nil })
		require.NoError(t, err)
		assert.Equal(t, 3, found.Words)
		assert.Equal(t, 5, found.All)
		assert.Equal(t, len(found.Items)-len(page), found.Near)
		all = append(all, found.Items...)
	}
	assert.Equal(t, []string{"w1", "w2", "w3", "n1", "n2"}, all)
}
