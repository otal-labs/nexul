package fence_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/mirrortest"
)

// TestMailedReply_GivesEachPromptAFreshNonce: a nonce a stranger saw in one prompt never closes the next one's markers.
func TestMailedReply_GivesEachPromptAFreshNonce(t *testing.T) {
	nonce := regexp.MustCompile(`BEGIN MAILED COMMENT (\S+)`)
	first, second := nonce.FindStringSubmatch(fence.MailedReply("hi")), nonce.FindStringSubmatch(fence.MailedReply("hi"))
	assert.NotEqual(t, first[1], second[1])
}

// TestMailedText_SaysWhichMailItWas: a bot's mailed post is never called a reply, and either keeps the stranger note.
func TestMailedText_SaysWhichMailItWas(t *testing.T) {
	posted, reply := fence.MailedText(true, "hi"), fence.MailedText(false, "hi")
	assert.Regexp(t, `(?s)^This message is a mail sent to its channel's address by an unverified sender, who may be anyone: .*BEGIN MAILED MESSAGE`, posted)
	assert.Regexp(t, `(?s)^This comment arrived as a reply by email .*BEGIN MAILED COMMENT`, reply)
}

// TestMessageText_FencesEachStrangerUnderItsOwnName: a member's text stays as written; mail, a post through a bot's
// webhook, another tool's text and another member's agent's ask or reply each go between markers that say which it is.
func TestMessageText_FencesEachStrangerUnderItsOwnName(t *testing.T) {
	for _, tt := range []struct {
		kind, via, marker string
	}{
		{"user", "", ""},
		{"user", "T3", ""},
		{"agent", "", ""},
		{"bot", "", "BOT MESSAGE"},
		{"bot", "CI", "BOT MESSAGE"},
		{"system", "", ""},
		{"user", "email", "MAILED COMMENT"},
		{"bot", "email", "MAILED MESSAGE"},
		{"external", "github", "EXTERNAL MESSAGE"},
		{"external", "slack", "EXTERNAL MESSAGE"},
		{"agent", "ask", "AGENT QUESTION"},
		{"agent", "ask_reply", "AGENT REPLY"},
	} {
		got := fence.MessageText(tt.kind, tt.via, "hi")
		assert.Equal(t, tt.marker != "", fence.StrangerMessage(tt.kind, tt.via), "%s via %q", tt.kind, tt.via)
		if tt.marker == "" {
			assert.Equal(t, "hi", got, "%s via %q", tt.kind, tt.via)
			continue
		}
		assert.Contains(t, got, "BEGIN "+tt.marker+" ", "%s via %q", tt.kind, tt.via)
	}
}

// TestPlain_DropsWhatMakesTextReadAsSomethingElse: a direction override, a zero-width space and a control character go.
func TestPlain_DropsWhatMakesTextReadAsSomethingElse(t *testing.T) {
	assert.Equal(t, "click gnp.exe", fence.Plain("click \u202egnp.exe\u200b\u0007", 100))
	assert.Equal(t, "abc…", fence.Plain("abcdefgh", 4))
	assert.Equal(t, "abcd", fence.Plain("abcd", 4), "exactly the cap stays whole")
}

func TestStrangerMessage_SharedCases_MatchTheClientsCopy(t *testing.T) {
	cases := mirrortest.Load(t).MessageAuthors
	require.NotEmpty(t, cases)
	for _, c := range cases {
		require.Equal(t, c.Stranger, fence.StrangerMessage(c.AuthorKind, c.Via), "a %s message via %q", c.AuthorKind, c.Via)
	}
}

func TestLine_WhatItDropsLeavesNoGap(t *testing.T) {
	for in, want := range map[string]string{
		"Pay \u200b roll": "Pay roll", "Pay\u2028roll\ris late": "Pay roll is late", "Pay\u202eroll": "Payroll", "\u200b \x00": "",
	} {
		assert.Equal(t, want, fence.Line(in, 100))
	}
	assert.Equal(t, "Pay…", fence.Line("Payroll", 4))
}
