package chat

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestMessageList_WhateverAStrangerPosts_StandsBetweenFreshMarkers: every message no member wrote, however it came in,
// reaches an agent only between markers its text cannot know.
func TestMessageList_WhateverAStrangerPosts_StandsBetweenFreshMarkers(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		a, text := rapid.SampledFrom(fencetest.Strangers()).Draw(t, "author"), fencetest.Text(t, "text")
		reader := rapid.SampledFrom([]string{"u-1", "u-2"}).Draw(t, "reader")
		m := &Message{ID: "m-1", AuthorID: "u-1", AuthorKind: AuthorKind(a.Kind), Via: a.Via, Body: text}
		fencetest.Between(t, toMessageResult(m, nil, reader).Body, text)
	})
}
