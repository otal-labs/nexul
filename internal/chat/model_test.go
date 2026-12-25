package chat

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseMentions(t *testing.T) {
	t.Run("no mentions", func(t *testing.T) {
		assert.Nil(t, ParseMentions("just a plain message"))
	})
	t.Run("user mention", func(t *testing.T) {
		got := ParseMentions("hey @oscar can you look at this")
		assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "oscar"}}, got)
	})
	t.Run("agent mention is case-insensitive but stores the canonical handle", func(t *testing.T) {
		got := ParseMentions("@agent please summarize this thread")
		assert.Equal(t, []Mention{{Kind: MentionAgent, Handle: AgentHandle}}, got)
	})
	t.Run("mixed mentions preserve first-seen order and dedupe", func(t *testing.T) {
		got := ParseMentions("@oscar @Agent thoughts? cc @oscar again")
		assert.Equal(t, []Mention{
			{Kind: MentionUser, Handle: "oscar"},
			{Kind: MentionAgent, Handle: AgentHandle},
		}, got)
	})
	t.Run("the domain of an email address is never a mention", func(t *testing.T) {
		assert.Nil(t, ParseMentions("write to ann@bob.example.com or a.b@globex.example.com"))
		got := ParseMentions("ann@bob.example.com, cc @sam")
		assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "sam"}}, got)
	})
	t.Run("a login that is an email address is one handle", func(t *testing.T) {
		got := ParseMentions("@lena.r+x@mail.example.com. And @bob.")
		assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "lena.r+x@mail.example.com"}, {Kind: MentionUser, Handle: "bob"}}, got)
	})
	t.Run("hyphenated login", func(t *testing.T) {
		got := ParseMentions("@oscar-97 take a look")
		assert.Equal(t, []Mention{{Kind: MentionUser, Handle: "oscar-97"}}, got)
	})
}

func TestNoteFileName_ALongNameIsCutBetweenLetters(t *testing.T) {
	assert.Equal(t, "x"+strings.Repeat("é", maxNoteNameLen/2-1)+".md", noteFileName("x"+strings.Repeat("é", 200)))
}
