// Package meaning holds the vectors search by meaning compares: how one is stored, and which of them are close (ADR 0550).
package meaning

import (
	"cmp"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/platform/paging"
)

const (
	// MaxDims is how many numbers of a vector are kept, one byte each; a longer one is cut (ADR 0550 has the measurements).
	MaxDims = 768
	// Nearest is how many items a search adds by meaning, at most.
	Nearest = 10
	// floor is the likeness below which two texts have nothing to do with each other, whatever the model.
	floor = 0.2
)

// normBytes lead a Vector: one over its length, so likeness needs no second pass over a stored vector.
const normBytes = 4

// Vector is one text's direction: its numbers scaled to a byte each, behind one over their length.
type Vector []byte

// Query is what a search compares stored vectors with; only those of its own Generation, one address and model, compare.
type Query struct {
	Generation string
	Vector     Vector
	// Until is when the search stops waiting, for a turn to read the vectors as for the vector itself; past it, the words
	// answer alone.
	Until time.Time
}

// Found is a page of word matches with what is close in meaning after the last of them.
type Found[T any] struct {
	Items []T
	// Near is how many of the last Items hold none of the words.
	Near int
	// Words is how many match by words in all, and All adds what is close in meaning, which pages after them.
	Words, All int
}

// After fills what is left of window w, once the page of word matches in it is read, with near: the ids close in meaning
// that hold none of the words, closest first. read returns those items in that order.
func After[T any](page []T, words int, near []string, w paging.Window, read func(ids []string) ([]T, error)) (Found[T], error) {
	found := Found[T]{Items: page, Words: words, All: words + len(near)}
	start := min(max(w.Offset-words, 0), len(near))
	end := min(start+w.Limit-len(page), len(near))
	if w.Offset+w.Limit <= words || start >= end {
		return found, nil
	}
	items, err := read(near[start:end])
	if err != nil {
		return Found[T]{}, err
	}
	found.Items, found.Near = append(page, items...), len(items)
	return found, nil
}

// Patience is how long a search may wait for its own text's vector.
type Patience int

const (
	// Quick waits a second at most, and not at all while the address is known to be slow.
	Quick Patience = iota
	// Later asks for the vector and answers by words alone, so they are as fast as with search by meaning off: a patient
	// search after it adds the rest.
	Later
	// Patient waits the call out, for a search whose word matches are on the screen already.
	Patient
)

// ErrNoDirection is an embedding of nothing but zeros, as some models answer a text they can't read with; nothing is like it.
var ErrNoDirection = errors.New("the model made nothing of the text")

// Pack makes the stored form of an embedding.
func Pack(embedding []float32) (Vector, error) {
	embedding = embedding[:min(len(embedding), MaxDims)]
	var top float64
	for _, x := range embedding {
		top = max(top, math.Abs(float64(x)))
	}
	if top == 0 || math.IsNaN(top) || math.IsInf(top, 0) {
		return nil, ErrNoDirection
	}
	v := make(Vector, normBytes+len(embedding))
	var square float64
	for i, x := range embedding {
		n := math.Round(float64(x) / top * math.MaxInt8)
		square += n * n
		v[normBytes+i] = byte(int8(n))
	}
	binary.LittleEndian.PutUint32(v, math.Float32bits(float32(1/math.Sqrt(square))))
	return v, nil
}

func (v Vector) norm() float32 { return math.Float32frombits(binary.LittleEndian.Uint32(v)) }

// Likeness is the closest of an item's vectors, stored end to end in item, to q: 1 for the same direction, 0 for none,
// and also 0 for vectors of another size.
func (q Query) Likeness(item []byte) float32 {
	size := len(q.Vector)
	if size <= normBytes || len(item)%size != 0 {
		return 0
	}
	var best float32
	for part := range slices.Chunk(item, size) {
		best = max(best, float32(dot(part[normBytes:], q.Vector[normBytes:]))*Vector(part).norm()*q.Vector.norm())
	}
	return best
}

func dot(a, b []byte) int32 {
	b = b[:len(a)]
	var sum int32
	for i := range a {
		sum += int32(int8(a[i])) * int32(int8(b[i]))
	}
	return sum
}

// Scored is an item and its likeness to a query.
type Scored struct {
	ID       string
	Likeness float32
}

// Closest returns the ids nearest in meaning, the closest first. Models spread their likenesses differently, so what
// counts as near is read off the items themselves: nearer to the best than to the average, or about as near as the best,
// which is what tells among a few. Pass only items the asker may open: what another item scores must not move the line.
func Closest(items []Scored) []string {
	if len(items) == 0 {
		return nil
	}
	slices.SortFunc(items, func(a, b Scored) int {
		return cmp.Or(cmp.Compare(b.Likeness, a.Likeness), cmp.Compare(a.ID, b.ID))
	})
	var sum float64
	for _, it := range items {
		sum += float64(it.Likeness)
	}
	best := items[0].Likeness
	halfway := best - (best-float32(sum/float64(len(items))))/2
	line := max(floor, min(halfway, best*0.9))
	ids := make([]string, 0, Nearest)
	for _, it := range items[:min(len(items), Nearest)] {
		if it.Likeness < line {
			break
		}
		ids = append(ids, it.ID)
	}
	return ids
}
