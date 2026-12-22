package access

import (
	"context"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

type unreadKey struct{}

// WithUnread carries on ctx a note of the first read behind its checks that failed. A failed read answers no, which is
// right for a request; unread tells a caller for whom that no would be final, such as an event passed over for good.
func WithUnread(ctx context.Context) (checked context.Context, unread func() error) {
	var first error
	return context.WithValue(ctx, unreadKey{}, &first), func() error { return first }
}

// NoteUnread leaves err in ctx's note unless it is an answer, a refusal or something not found, rather than a failure.
func NoteUnread(ctx context.Context, err error) {
	first, ok := ctx.Value(unreadKey{}).(*error)
	if ok && *first == nil && err != nil && !permissions.Refused(err) {
		*first = err
	}
}
