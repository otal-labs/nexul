package main

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// TestLoops_ACommitStartsThePassTheyWouldHaveSleptUntil: each loop that sleeps until its next deadline goes again at the
// first commit, and ends with its context.
func TestLoops_ACommitStartsThePassTheyWouldHaveSleptUntil(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	quiet := slog.New(slog.DiscardHandler)
	type next = func() <-chan struct{}
	for name, run := range map[string]func(ctx context.Context, n next){
		"calendar reminders": func(ctx context.Context, n next) { f.svc.calendarSvc.RunReminderLoop(ctx, n, quiet) },
		"scheduled messages": func(ctx context.Context, n next) { f.svc.chatSvc.RunScheduleLoop(ctx, n, quiet) },
		"dns trials":         func(ctx context.Context, n next) { f.svc.dnsSvc.RunTrialLoop(ctx, n, quiet) },
		"settled docs":       func(ctx context.Context, n next) { docs.RunSettleLoop(ctx, f.store.Docs, n, quiet) },
		"exports":            func(ctx context.Context, n next) { f.svc.exportsSvc.Run(ctx, n) },
		"imports":            func(ctx context.Context, n next) { f.svc.importsSvc.Run(ctx, n) },
		"ticket claims":      func(ctx context.Context, n next) { f.svc.ticketsSvc.RunClaimExpiry(ctx, n, quiet) },
		"review reminder":    func(ctx context.Context, n next) { f.svc.authSvc.RunAccessReviewReminderLoop(ctx, n, quiet) },
		"shipped digests":    func(ctx context.Context, n next) { f.svc.notifSvc.RunShippedDigestLoop(ctx, n, quiet) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var commits wake.Broadcast
			passes, ended := make(chan struct{}), make(chan struct{})
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				defer close(ended)
				run(ctx, func() <-chan struct{} {
					committed := commits.Next()
					select {
					case passes <- struct{}{}:
					case <-ctx.Done():
					}
					return committed
				})
			}()
			soon := func(what string, c <-chan struct{}) {
				select {
				case <-c:
				case <-time.After(time.Minute):
					require.Fail(t, what)
				}
			}
			soon("the first pass never started", passes)
			commits.Notify()
			soon("a commit started no pass", passes)
			cancel()
			soon("the loop outlived its context", ended)
		})
	}
}
