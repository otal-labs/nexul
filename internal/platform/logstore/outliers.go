package logstore

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

// groupOutliers compares the slow or failed work of a window with the rest of it (ADR 0597).
const groupOutliers = "outliers"

const (
	// maxSample is the most lines read of one side; sampleAim is under it, so a sample that comes out large is not cut at its oldest end.
	maxSample = 1000
	sampleAim = 900
	// minCompared is the fewest lines a side needs before anything is said of it.
	minCompared = 5
	maxOutliers = 15
	maxShares   = 5
	maxExamples = 5
	// beyondChance is how strong the evidence for one value must be, high because hundreds of values are looked at.
	beyondChance = 10
)

// unranked are the columns that name one line or say how it was logged.
var unranked = []string{"_timestamp", "request_id", "trace_id", "path", "stack", "sample_rate", "suppressed"}

// failedColumns differ between failed and other work by what a failure is.
var failedColumns = []string{"body", "severity", "status", "outcome", "err", "error", "panic"}

// Outliers says what sets the selected work, slow or failed, apart from the rest of the window's.
// Kinds is the mix of requests and tool calls on each side; Fields compares like with like.
type Outliers struct {
	Selected Coverage  `json:"selected"`
	Rest     Coverage  `json:"rest"`
	Kinds    []Share   `json:"kinds,omitempty"`
	Fields   []Outlier `json:"fields"`
	Examples []Line    `json:"examples"`
	Note     string    `json:"note,omitempty"`
}

// Outlier is a field whose values are spread differently on the two sides. Score is the share of the work that would
// have to change its value for the sides to agree: 0 is alike, 1 is nothing in common.
type Outlier struct {
	Field  string  `json:"field"`
	Score  float64 `json:"score"`
	Values []Share `json:"values"`
}

// Share is how much of each side has one value, or has none when Absent.
type Share struct {
	Value    string  `json:"value,omitempty"`
	Absent   bool    `json:"absent,omitempty"`
	Selected float64 `json:"selected"`
	Rest     float64 `json:"rest"`
}

// readOutliers fills page with the comparison of the finished work clause lets through, from one sample a side.
func (r *Reader) readOutliers(ctx context.Context, q Query, schema []string, clause string, page *Page) error {
	if !slices.Contains(schema, "duration") {
		return nil
	}
	chosen, others := sidesSQL(q)
	ranked := rankedColumns(q, schema)
	// The selected lines are also shown as examples, so they come whole but for the stack, which can be long.
	whole := slices.DeleteFunc(selectable(schema), func(c string) bool { return c == "stack" })
	selected, selectedOf, err := r.sample(ctx, q, whole, and(clause, chosen))
	if err != nil {
		return err
	}
	cols := ranked
	if slices.Contains(schema, "sample_rate") {
		cols = append(slices.Clone(ranked), "sample_rate")
	}
	rest, restOf, err := r.sample(ctx, q, cols, and(clause, others))
	if err != nil {
		return err
	}
	page.Outliers = compare(q, ranked, selected, rest)
	page.Outliers.Selected.Matched, page.Outliers.Rest.Matched = selectedOf, restOf
	page.Total = len(page.Outliers.Fields)
	return nil
}

// sample reads at most maxSample of the lines clause selects, spread evenly over them.
func (r *Reader) sample(ctx context.Context, q Query, cols []string, clause string) (rows []map[string]any, matched int, err error) {
	matched, err = r.count(ctx, q, clause)
	if err != nil || matched == 0 {
		return nil, 0, err
	}
	rows, err = r.search(ctx, q, listSQL(cols, clause+sampleSQL(matched)), 0, maxSample)
	return rows, max(matched, len(rows)), err
}

// rankedColumns are the ones to compare: not what names a line, nor what q selects by.
func rankedColumns(q Query, schema []string) []string {
	selecting := failedColumns
	if q.SlowerThan > 0 {
		selecting = []string{"duration"}
	}
	return slices.DeleteFunc(selectable(schema), func(c string) bool {
		return slices.Contains(unranked, c) || slices.Contains(selecting, c)
	})
}

// compare ranks cols by how differently the two sides' values are spread. The rest is weighed to the selected side's mix
// of requests and tool calls: each kind has fields of its own, and a difference in the mix would outrank its cause.
func compare(q Query, cols []string, selected, rest []map[string]any) *Outliers {
	out := &Outliers{Fields: []Outlier{}}
	a, b := weigh(selected, nil), weigh(rest, nil)
	target, mix := a.kinds(), b.kinds()
	rest = slices.DeleteFunc(rest, func(row map[string]any) bool { return target[kind(row)] == 0 })
	out.Selected.Covered, out.Rest.Covered = len(selected), len(rest)
	out.Note = tooFew(q, len(selected), len(rest))
	if out.Note != "" {
		out.Examples = examples(selected, func(map[string]any) bool { return true })
		return out
	}
	scale := map[string]float64{}
	for _, k := range slices.Sorted(maps.Keys(target)) {
		out.Kinds = append(out.Kinds, Share{Value: k, Selected: round(target[k]), Rest: round(mix[k])})
		if mix[k] > 0 {
			scale[k] = target[k] / mix[k]
		}
	}
	b = weigh(rest, scale)
	columns := map[string]string{}
	for _, col := range cols {
		if o, ok := outlier(col, a, b); ok {
			columns[o.Field] = col
			out.Fields = append(out.Fields, o)
		}
	}
	slices.SortFunc(out.Fields, func(x, y Outlier) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), strings.Compare(x.Field, y.Field))
	})
	out.Fields = out.Fields[:min(len(out.Fields), maxOutliers)]
	if len(out.Fields) == 0 {
		out.Note = "No field sets them apart: every difference within a kind is one chance alone could make."
		out.Examples = examples(selected, func(map[string]any) bool { return true })
		return out
	}
	field, top := out.Fields[0].Field, out.Fields[0].Values[0]
	out.Examples = examples(selected, func(row map[string]any) bool {
		// Any line shows a field the selected side only has less of.
		return top.Selected <= top.Rest || fieldValue(columns[field], row) == top.Value
	})
	return out
}

// examples are the newest few of rows that fit.
func examples(rows []map[string]any, fits func(map[string]any) bool) []Line {
	lines := []Line{}
	for _, row := range rows {
		if len(lines) < maxExamples && fits(row) {
			lines = append(lines, shape(row))
		}
	}
	return lines
}

// tooFew is why there is nothing to compare, empty when there is.
func tooFew(q Query, selected, rest int) string {
	what := "failed"
	if q.SlowerThan > 0 {
		what = "took " + q.SlowerThan.String() + " or longer"
	}
	switch {
	case selected == 0:
		return "No finished request or tool call here " + what + "."
	case selected < minCompared:
		return fmt.Sprintf("Only %d here %s, too few to compare: read them in examples, or widen the window.", selected, what)
	case rest < minCompared:
		return fmt.Sprintf("Only %d others of the same kind here to compare with, too few: widen the window or the filters.", rest)
	}
	return ""
}

// weighed is one side's lines, each counted as the requests it stands for. effective is how many equally weighted
// lines would say as much, since a few heavy ones say less.
type weighed struct {
	rows             []map[string]any
	weights          []float64
	total, effective float64
}

// weigh takes each line's weight times its kind's scale; a nil scale changes nothing.
func weigh(rows []map[string]any, scale map[string]float64) weighed {
	w := weighed{rows: rows, weights: make([]float64, len(rows))}
	squares := 0.0
	for i, row := range rows {
		w.weights[i] = float64(max(number(row["sample_rate"]), 1))
		if scale != nil {
			w.weights[i] *= scale[kind(row)]
		}
		w.total += w.weights[i]
		squares += w.weights[i] * w.weights[i]
	}
	w.effective = w.total * w.total / squares
	return w
}

// kinds is each kind's share of the side.
func (w weighed) kinds() map[string]float64 {
	shares := map[string]float64{}
	for i, row := range w.rows {
		shares[kind(row)] += w.weights[i] / w.total
	}
	return shares
}

func kind(row map[string]any) string {
	switch {
	case row["tool"] != nil:
		return "tool call"
	case row["route"] != nil:
		return "request"
	}
	return "other"
}

// outlier compares col on the two sides. A value whose shares chance could explain counts as part of one "other", so
// neither a long tail nor a small sample reads as a difference. ok is false when that leaves nothing.
func outlier(col string, selected, rest weighed) (o Outlier, ok bool) {
	shares := map[string]*Share{}
	carrying := 0
	tally := func(side weighed, share func(*Share) *float64) {
		for i, row := range side.rows {
			v := fieldValue(col, row)
			if v != "" {
				carrying++
			}
			if shares[v] == nil {
				shares[v] = &Share{Value: v, Absent: v == ""}
			}
			*share(shares[v]) += side.weights[i]
		}
	}
	tally(selected, func(s *Share) *float64 { return &s.Selected })
	tally(rest, func(s *Share) *float64 { return &s.Rest })
	distinct := len(shares)
	if shares[""] != nil {
		distinct--
	}
	// An id nearly every line has its own of says nothing about the next one.
	if distinct*2 > carrying {
		return Outlier{}, false
	}
	apart, other := 0.0, 0.0
	for _, v := range slices.Sorted(maps.Keys(shares)) {
		s := *shares[v]
		s.Selected, s.Rest = s.Selected/selected.total, s.Rest/rest.total
		if evidence(s, selected.effective, rest.effective) < beyondChance {
			continue
		}
		apart += math.Abs(s.Selected - s.Rest)
		other += s.Rest - s.Selected
		s.Selected, s.Rest = round(s.Selected), round(s.Rest)
		o.Values = append(o.Values, s)
	}
	slices.SortStableFunc(o.Values, func(a, b Share) int { return cmp.Compare(b.Selected-b.Rest, a.Selected-a.Rest) })
	o.Values = o.Values[:min(len(o.Values), maxShares)]
	o.Field, o.Score = fieldName(col), round((apart+math.Abs(other))/2)
	return o, len(o.Values) > 0
}

// evidence is the log-likelihood ratio (G-test) of a value having two shares rather than one, for m and n lines.
func evidence(s Share, m, n float64) float64 {
	both := (s.Selected*m + s.Rest*n) / (m + n)
	return m*divergence(s.Selected, both) + n*divergence(s.Rest, both)
}

func divergence(p, q float64) float64 {
	term := func(p, q float64) float64 {
		// A share a rounding error past 0 or 1 is no evidence.
		if p <= 0 || q <= 0 {
			return 0
		}
		return p * math.Log(p/q)
	}
	return term(p, q) + term(1-p, 1-q)
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

// fieldName is what a line calls col.
func fieldName(col string) string {
	switch col {
	case "body":
		return "message"
	case "severity":
		return "level"
	}
	return col
}

// fieldValue is row's value of col as a line shows it, empty when it has none.
func fieldValue(col string, row map[string]any) string {
	v := row[col]
	switch col {
	case "source":
		return cmp.Or(clean(text(v)), "server")
	case "severity":
		return strings.ToLower(clean(text(v)))
	case "duration":
		return magnitude(time.Duration(number(v)))
	}
	if v == nil {
		return ""
	}
	return clean(fmt.Sprint(v))
}

// magnitude puts a duration in one of a few ranges, since no two are equal.
func magnitude(d time.Duration) string {
	switch {
	case d < 10*time.Millisecond:
		return "under 10ms"
	case d < 100*time.Millisecond:
		return "10ms to 100ms"
	case d < time.Second:
		return "100ms to 1s"
	case d < 10*time.Second:
		return "1s to 10s"
	}
	return "10s or longer"
}
