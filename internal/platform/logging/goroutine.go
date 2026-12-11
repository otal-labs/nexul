package logging

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// Go runs fn on a goroutine of its own; a panic there writes one error line with name and the stack instead of
// ending the process, which an unrecovered panic on any goroutine does. Every goroutine starts here (a guard in
// internal/platform/boundaries holds the source to it).
func Go(logger *slog.Logger, name string, fn func()) {
	go func() {
		defer Recover(logger, name)
		fn()
	}()
}

// Recover is Go's guard for a function run another way, a WaitGroup's or a timer's: defer it as its first statement.
func Recover(logger *slog.Logger, name string) {
	if p := recover(); p != nil {
		logPanic(logger, name, p)
	}
}

// loopPauseMax caps the pause before a loop that keeps panicking runs again: one line a minute stays readable.
const loopPauseMax = time.Minute

// Loop runs fn on a goroutine until ctx ends or fn returns; a panic writes one error line and runs fn again after a
// pause that doubles from a second to a minute, so one bad pass never stops a background loop for good.
func Loop(ctx context.Context, logger *slog.Logger, name string, fn func(context.Context)) {
	go func() {
		for pause := time.Second; ; pause = min(pause*2, loopPauseMax) {
			if !loopOnce(ctx, logger, name, fn) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
		}
	}()
}

// loopOnce reports whether fn panicked.
func loopOnce(ctx context.Context, logger *slog.Logger, name string, fn func(context.Context)) (panicked bool) {
	defer func() {
		if p := recover(); p != nil {
			logPanic(logger, name, p)
			panicked = true
		}
	}()
	fn(ctx)
	return false
}

func logPanic(logger *slog.Logger, name string, p any) {
	if logger == nil {
		logger = slog.Default()
	}
	logger.Error("goroutine panicked", "goroutine", name, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
}
