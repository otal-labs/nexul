package fence_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/fence"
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

func TestStrangerMessage_IsMailOrAnotherToolsText(t *testing.T) {
	for _, tt := range []struct {
		kind, via string
		want      bool
	}{
		{"user", "", false},
		{"user", "T3", false},
		{"agent", "", false},
		{"bot", "", false},
		{"system", "", false},
		{"user", "email", true},
		{"bot", "email", true},
		{"external", "github", true},
		{"external", "slack", true},
	} {
		assert.Equal(t, tt.want, fence.StrangerMessage(tt.kind, tt.via), "%s via %q", tt.kind, tt.via)
	}
}

// TestPlain_DropsWhatMakesTextReadAsSomethingElse: a direction override, a zero-width space and a control character go.
func TestPlain_DropsWhatMakesTextReadAsSomethingElse(t *testing.T) {
	assert.Equal(t, "click gnp.exe", fence.Plain("click \u202egnp.exe\u200b\u0007", 100))
	assert.Equal(t, "abc…", fence.Plain("abcdefgh", 4))
}
