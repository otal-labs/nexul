package logstore

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// groupPatterns counts alike lines (ADR 0596).
const groupPatterns = "patterns"

// maxDistinct is how many different messages one read turns into patterns, the most frequent first.
const maxDistinct = 1000

// errorColumns hold what a line of a constant message is about; the pattern is masked over them too. The log bridge
// files an attribute whose value is an error under exception_message, whatever its name.
var errorColumns = []string{"error", "err", "exception_message"}

// Pattern is what a run of lines alike comes to: their message and error with the parts that vary masked, and one of
// the lines. Text is what Params.Text finds them by.
type Pattern struct {
	Pattern      string    `json:"pattern"`
	Error        string    `json:"error,omitempty"`
	Count        int       `json:"count"`
	FirstSeen    time.Time `json:"first_seen"`
	LastSeen     time.Time `json:"last_seen"`
	Level        string    `json:"level"`
	Source       string    `json:"source"`
	Example      string    `json:"example"`
	ExampleError string    `json:"example_error,omitempty"`
	Text         string    `json:"text,omitempty"`
}

// Coverage is how many lines matched, and how many of them the answer was made from.
type Coverage struct {
	Matched int `json:"matched"`
	Covered int `json:"covered"`
}

// readPatterns fills page with the patterns of the matched lines the clause selects. OpenObserve counts equal lines, so
// a window of any size is at most maxDistinct rows here.
func (r *Reader) readPatterns(ctx context.Context, q Query, schema []string, clause string, matched int, page *Page) error {
	var cols []string
	for _, c := range append([]string{"body", "severity", "source"}, errorColumns...) {
		if slices.Contains(schema, c) {
			cols = append(cols, c)
		}
	}
	rows, err := r.search(ctx, q, groupSQL(cols, clause), 0, maxDistinct)
	if err != nil {
		return err
	}
	patterns, covered, err := patternsOf(ctx, rows)
	if err != nil {
		return r.unavailable(ctx, "merge patterns", err)
	}
	page.Lines = &Coverage{Matched: max(matched, covered), Covered: covered}
	page.Total = len(patterns)
	start := min(q.Window.Offset, len(patterns))
	end := min(start+q.Window.Limit, len(patterns))
	page.Patterns = append(page.Patterns, patterns[start:end]...)
	if page.HasMore = end < len(patterns); page.HasMore {
		page.NextOffset = end
	}
	return nil
}

// found is a pattern in the making.
type found struct {
	Pattern
	message, err []string
	raws         []string
}

// patternsOf masks rows of counted lines, the most frequent first, and merges those left alike. covered is the lines
// they stand for.
func patternsOf(ctx context.Context, rows []map[string]any) (patterns []Pattern, covered int, err error) {
	same := map[string]*found{}
	var masked []*found
	for _, row := range rows {
		f := foundIn(row)
		covered += f.Count
		key := strings.Join([]string{f.Source, f.Level, strings.Join(f.message, " "), strings.Join(f.err, " ")}, "\n")
		if have := same[key]; have != nil {
			have.add(f)
			continue
		}
		same[key] = f
		masked = append(masked, f)
	}
	byCount := func(a, b *found) int {
		return cmp.Or(b.Count-a.Count, b.LastSeen.Compare(a.LastSeen), strings.Compare(a.Example, b.Example), strings.Compare(a.ExampleError, b.ExampleError))
	}
	slices.SortStableFunc(masked, byCount)
	merged, err := merge(ctx, masked)
	if err != nil {
		return nil, 0, err
	}
	slices.SortStableFunc(merged, byCount)
	for _, f := range merged {
		f.Pattern.Pattern, f.Error = strings.Join(f.message, " "), strings.Join(f.err, " ")
		f.Text = findable(f.message, f.raws)
		patterns = append(patterns, f.Pattern)
	}
	return patterns, covered, nil
}

// merge folds each into the first before it that it is alike, only within a bucket of the same source, level, word
// counts and first words. It stops when ctx ends, since a thousand long texts can take seconds.
func merge(ctx context.Context, masked []*found) ([]*found, error) {
	type bucket struct {
		source, level, word, errWord string
		words, errWords              int
	}
	buckets := map[bucket][]*found{}
	var out []*found
	for _, f := range masked {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		b := bucket{f.Source, f.Level, first(f.message), first(f.err), len(f.message), len(f.err)}
		inMessage, inErr := wordsIn(f.message), wordsIn(f.err)
		i := slices.IndexFunc(buckets[b], func(have *found) bool {
			return alike(have.message, f.message, inMessage) && alike(have.err, f.err, inErr)
		})
		if i < 0 {
			buckets[b] = append(buckets[b], f)
			out = append(out, f)
			continue
		}
		have := buckets[b][i]
		widen(have.message, f.message)
		widen(have.err, f.err)
		have.add(f)
	}
	return out, nil
}

func first(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

func (f *found) add(o *found) {
	f.Count += o.Count
	if o.FirstSeen.Before(f.FirstSeen) {
		f.FirstSeen = o.FirstSeen
	}
	if o.LastSeen.After(f.LastSeen) {
		f.LastSeen = o.LastSeen
	}
	f.raws = append(f.raws, o.raws...)
}

// foundIn reads one row of groupSQL. Its texts pass shape, as a line's do, before anything is masked.
func foundIn(row map[string]any) *found {
	line := shape(row)
	f := &found{raws: []string{text(row["body"])}}
	f.Level, f.Source, f.Example = line.Level, line.Source, line.Message
	for _, c := range errorColumns {
		if f.ExampleError == "" {
			f.ExampleError = text(line.Attrs[c])
		}
	}
	f.Count, f.FirstSeen, f.LastSeen = int(number(row["c"])), at(row["first_seen"]), at(row["last_seen"])
	f.message, f.err = mask(f.Example), mask(f.ExampleError)
	return f
}

// number reads a string and a float too: one sender's text in a column turns all its numbers into text, and a fraction
// all of them into floats.
func number(v any) int64 {
	s := fmt.Sprint(v)
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	f, _ := strconv.ParseFloat(s, 64) //nolint:errcheck // a column that is not a number reads as zero
	return int64(f)
}

func at(v any) time.Time { return time.UnixMicro(number(v)).UTC() }
