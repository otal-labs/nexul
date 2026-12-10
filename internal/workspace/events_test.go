package workspace

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestTextMentions_AStrangersTicketNotifiesNobody: an @login typed into a mail, a public form or a feedback board request
// is a stranger's, so it tells that member nothing on create or on any move (ADR 0243, ADR 0300).
func TestTextMentions_AStrangersTicketNotifiesNobody(t *testing.T) {
	for _, kind := range []string{"email", "form", "public"} {
		ref := ticketRef{Title: "hi @alice", Body: "see @bob"}
		ref.Reporter.Kind = kind
		assert.Empty(t, ref.textMentions(), kind)
	}
	ref := ticketRef{Title: "hi @alice"}
	ref.Reporter.Kind = "user"
	assert.Equal(t, []string{"alice"}, ref.textMentions(), "a member's @login still tells them")
}
