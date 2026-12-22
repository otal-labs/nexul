package access

import (
	"context"
	"errors"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

type unreadKey struct{}

// WithUnread carries on ctx a note of the first read behind its checks that failed. A failed read answers no, which is
// right for a request; unread tells a caller for whom that no would be final, such as an event passed over for good.
func WithUnread(ctx context.Context) (checked context.Context, unread func() error) {
	var first error
	return context.WithValue(ctx, unreadKey{}, &first), func() error { return first }
}

// answers are the errors that say what is so, such as a machine's name nobody bears any more: asking again changes nothing.
var answers = []error{apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrUnauthorized, apperrs.ErrInvalid, apperrs.ErrConflict, apperrs.ErrFatal}

// NoteUnread leaves err in ctx's note when asking again could mend it: a failure of the database, or one no class names.
func NoteUnread(ctx context.Context, err error) {
	first, ok := ctx.Value(unreadKey{}).(*error)
	if !ok || *first != nil || err == nil {
		return
	}
	for _, answer := range answers {
		if errors.Is(err, answer) {
			return
		}
	}
	*first = err
}
