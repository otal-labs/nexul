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
