package permissions

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

type unreadKey struct{}

// unreadNote is the first read that failed since it was put on a context; outer is the note it was put inside.
type unreadNote struct {
	first error
	outer *unreadNote
}

// WithUnread carries on ctx a note of the first read behind its checks that failed. A failed read answers no; unread tells
// a caller for whom that no would be final, such as an event passed over for good.
func WithUnread(ctx context.Context) (checked context.Context, unread func() error) {
	outer, _ := ctx.Value(unreadKey{}).(*unreadNote)
	note := &unreadNote{outer: outer}
	return context.WithValue(ctx, unreadKey{}, note), func() error { return note.first }
}

// Unread reports an err that asking again could mend: a failure of the database, or one no class names.
func Unread(err error) bool {
	return err != nil && !slices.ContainsFunc(answers, func(answer error) bool { return errors.Is(err, answer) })
}

// answers are the errors that say what is so, such as a machine's name nobody bears any more: asking again changes nothing.
var answers = []error{apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrUnauthorized, apperrs.ErrInvalid, apperrs.ErrConflict, apperrs.ErrFatal}

// NoteUnread leaves err in ctx's notes when it is Unread.
func NoteUnread(ctx context.Context, err error) {
	if !Unread(err) {
		return
	}
	note, _ := ctx.Value(unreadKey{}).(*unreadNote)
	for ; note != nil; note = note.outer {
		if note.first == nil {
			note.first = err
		}
	}
}

// Sure is check's yes, and no when a read behind it failed: a scope or a rule that could not be read may hide a Deny. The
// cause is logged unless a caller further out is told of it.
func Sure(ctx context.Context, check func(context.Context) bool) bool {
	_, told := ctx.Value(unreadKey{}).(*unreadNote)
	checked, unread := WithUnread(ctx)
	held := check(checked)
	err := unread()
	if err == nil {
		return held
	}
	if !told && !errors.Is(err, context.Canceled) {
		logging.FromCtx(ctx).Error("access could not be read, so it is refused", "error", err)
	}
	return false
}

// ToldOf is Told for a check that hands back what it opens.
func ToldOf[T any](ctx context.Context, check func(context.Context) (T, error)) (T, error) {
	var got T
	err := Told(ctx, func(ctx context.Context) (err error) {
		got, err = check(ctx)
		return err
	})
	if err != nil {
		var none T
		return none, err
	}
	return got, nil
}

// Told is check's answer, or the read behind it that failed: told as a refusal, a fault reads as a thing that is gone.
func Told(ctx context.Context, check func(context.Context) error) error {
	checked, unread := WithUnread(ctx)
	err := check(checked)
	if fault := unread(); fault != nil && (err == nil || Refused(err)) {
		return fmt.Errorf("read access: %w", fault)
	}
	return err
}
