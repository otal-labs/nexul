package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// planted is a text no member wrote, with where it was planted; it must reach an agent between marker lines.
var planted = regexp.MustCompile(`OUTSIDE\(([a-z_.]+)\)`)

func outside(where string) string { return "OUTSIDE(" + where + ")" }

// requireFenced fails unless a tool's answer holds the text planted at where, only between marker lines.
func requireFenced(t *testing.T, body, where string) {
	t.Helper()
	found := 0
	for _, f := range textFound(t, []byte(body)) {
		if f.planted == where {
			found++
			require.True(t, f.fenced, "%s is outside the marker lines in %s", where, f.at)
		}
	}
	require.NotZero(t, found, "%s is not in the answer: %s", where, body)
}

// foundText is planted text in an answer: the field it is in, and whether marker lines are around it.
type foundText struct {
	at, planted string
	fenced      bool
}

// textFound is every planted text of a tool's answer.
func textFound(t *testing.T, body []byte) []foundText {
	t.Helper()
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	var found []foundText
	for _, c := range out.Result.Content {
		var answer any
		if json.Unmarshal([]byte(c.Text), &answer) != nil {
			answer = c.Text
		}
		found = append(found, textIn(answer, "", false)...)
	}
	return found
}

var markerLines = regexp.MustCompile(`(?s)----- BEGIN ([A-Z ]+ \S+) -----(.*)----- END ([A-Z ]+ \S+) -----`)

func textIn(v any, at string, fenced bool) []foundText {
	var found []foundText
	switch v := v.(type) {
	case string:
		m := markerLines.FindStringSubmatch(v)
		for _, p := range planted.FindAllStringSubmatch(v, -1) {
			found = append(found, foundText{at, p[1], fenced || m != nil && m[1] == m[3] && strings.Contains(m[2], p[0])})
		}
	case []any:
		if len(v) > 2 {
			first, _ := v[0].(string)
			last, _ := v[len(v)-1].(string)
			m := markerLines.FindStringSubmatch(first + last)
			fenced = fenced || m != nil && m[1] == m[3]
		}
		for _, item := range v {
			found = append(found, textIn(item, at+"[]", fenced)...)
		}
	case map[string]any:
		for name, value := range v {
			found = append(found, textIn(value, strings.TrimPrefix(at+"."+name, "."), fenced)...)
		}
	}
	return found
}

// unfenced is v without the marker lines around its texts and lists, for a test about what is between them.
func unfenced(v any) any {
	switch v := v.(type) {
	case string:
		if m := markerLines.FindStringSubmatch(v); m != nil && strings.HasPrefix(v, "----- BEGIN OUTSIDE TEXT") {
			return strings.Trim(m[2], "\n")
		}
	case []any:
		if len(v) > 2 {
			if first, _ := v[0].(string); strings.HasPrefix(first, "----- BEGIN OUTSIDE TEXT") {
				v = v[1 : len(v)-1]
			}
		}
		for i := range v {
			v[i] = unfenced(v[i])
		}
		return v
	case map[string]any:
		for name := range v {
			v[name] = unfenced(v[name])
		}
	}
	return v
}
