package auditlog

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
)

// receiver is a destination that records each request and answers with status.
type receiver struct {
	mu     sync.Mutex
	status int
	bodies [][]byte
	sigs   []string
}

func (rc *receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body) //nolint:errcheck // a bad request fails the test's checks on what the fake received
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.bodies = append(rc.bodies, body)
	rc.sigs = append(rc.sigs, r.Header.Get(webhooksig.Header))
	if rc.status == http.StatusFound {
		w.Header().Set("Location", "https://elsewhere.example.com")
	}
	w.WriteHeader(rc.status)
}

func (rc *receiver) received() []delivery {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	out := make([]delivery, 0, len(rc.bodies))
	for _, b := range rc.bodies {
		var d delivery
		_ = json.Unmarshal(b, &d) //nolint:errcheck // a bad request fails the test's checks on what the fake received
		out = append(out, d)
	}
	return out
}

func serveReceiver(t *testing.T, status int) (*receiver, string) {
	t.Helper()
	rc := &receiver{status: status}
	srv := httptest.NewServer(rc)
	t.Cleanup(srv.Close)
	return rc, srv.URL
}

// streamingTo is a harness whose stream is on, unlocked, and sends to url signed with s3cret.
func streamingTo(t *testing.T, url string) harness {
	t.Helper()
	h := newHarness(t, true)
	h.repo.st = Settings{StreamURL: url, StreamSecret: "s3cret", StreamEnabled: true}
	return h
}

func row(id string, at time.Time) Pending {
	return Pending{ID: id, ActorType: "user", ActorID: "u-alice", Action: "PATCH /api/tickets/t1", CreatedAt: at, Via: "run", ViaComputerID: "c-1", ViaTrailID: "trail-1", ChainSeq: 7, ChainHash: "ab12"}
}

func quietRelay(h harness) *Relay { return h.svc.NewRelay(nil, slog.New(slog.DiscardHandler)) }

func TestRelay_ADestinationThatDoesNotTake_TheRow_BacksOffAndKeepsIt(t *testing.T) {
	t.Parallel()
	refusedURL := "http://127.0.0.1:1" // a closed httptest server's port can be handed to a parallel test's server
	tests := []struct {
		name   string
		status int
		url    string
		want   string
	}{
		{"a 500", http.StatusInternalServerError, "", "answered 500"},
		{"a 4xx", http.StatusUnauthorized, "", "answered 401"},
		{"a redirect, never followed", http.StatusFound, "", "answered 302"},
		{"a refused connection", 0, refusedURL, "could not be reached"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			url := tt.url
			var rc *receiver
			if url == "" {
				rc, url = serveReceiver(t, tt.status)
			}
			h := streamingTo(t, url)
			h.queue.add(row("a-1", now))

			require.NoError(t, quietRelay(h).Flush(t.Context()))

			got := h.queue.row("a-1")
			assert.Equal(t, "pending", got.status)
			assert.Equal(t, 1, got.Attempts)
			assert.Equal(t, now.Add(time.Second), got.next, "the first retry waits a second")
			assert.Contains(t, got.reason, tt.want)
			assert.NotContains(t, got.reason, url, "the reason never repeats the destination")
			if rc != nil {
				assert.Len(t, rc.received(), 1, "a redirect is not followed to a second request")
			}

			require.NoError(t, quietRelay(h).Flush(t.Context()))
			assert.Equal(t, 1, h.queue.row("a-1").Attempts, "a row is not sent again before its retry is due")
		})
	}
}

func TestRelay_ADestinationOnTheMetadataAddress_IsDeadAtOnce_NamingTheRuleNotTheAddress(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	h := streamingTo(t, "https://169.254.169.254/latest/meta-data/")
	h.queue.add(row("a-1", now))

	require.NoError(t, quietRelay(h).Flush(ctx))

	got := h.queue.row("a-1")
	assert.Equal(t, "dead", got.status, "a refusal is final, never retried")
	assert.Contains(t, got.reason, "link-local")
	assert.NotContains(t, got.reason, "169.254", "the reason never names the address the destination resolved to")
}

// hang is a transport that never answers, until the request gives up.
type hang struct{}

func (hang) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

func TestRelay_ADestinationThatNeverAnswers_TimesOutAfter15Seconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := streamingTo(t, "https://logs.example.com/nexul")
		h.svc.cfg.Client = &http.Client{Timeout: deliveryTimeout, Transport: hang{}}
		h.queue.add(row("a-1", now))
		start := time.Now()

		require.NoError(t, quietRelay(h).Flush(t.Context()))

		assert.Equal(t, deliveryTimeout, time.Since(start))
		assert.Contains(t, h.queue.row("a-1").reason, "did not answer within 15s")
	})
}

func TestRelay_SendsSignedRowsOldestFirst_AndARestartedRelaySendsWhatWasQueued(t *testing.T) {
	t.Parallel()
	rc, url := serveReceiver(t, http.StatusNoContent)
	h := streamingTo(t, url)
	h.queue.add(row("a-2", now.Add(-time.Minute)))
	h.queue.add(row("a-1", now.Add(-2*time.Minute)))

	require.NoError(t, quietRelay(h).Flush(t.Context()), "a relay that never saw the rows written sends them")

	got := rc.received()
	require.Len(t, got, 2)
	assert.Equal(t, []string{"a-1", "a-2"}, []string{got[0].ID, got[1].ID}, "a batch goes out in created_at order")
	assert.Equal(t, delivery{
		DeliveryID: got[0].DeliveryID, ID: "a-1", CreatedAt: now.Add(-2 * time.Minute), ActorType: "user", ActorID: "u-alice",
		Action: "PATCH /api/tickets/t1", InstanceURL: "https://nexul.example.com", Via: "run", ViaComputerID: "c-1", ViaTrailID: "trail-1",
		ChainSeq: 7, ChainHash: "ab12",
	}, got[0])
	var keys map[string]any
	require.NoError(t, json.Unmarshal(rc.bodies[0], &keys))
	assert.ElementsMatch(t, []string{"delivery_id", "id", "created_at", "actor_type", "actor_id", "token_id", "action", "instance_url",
		"via", "via_computer_id", "via_trail_id", "chain_seq", "chain_hash"}, slices.Collect(maps.Keys(keys)), "receivers parse the body: a field is only ever added")
	for i, body := range rc.bodies {
		assert.Equal(t, webhooksig.Sign("s3cret", body), rc.sigs[i], "the header is the body's signature")
	}
	assert.Equal(t, "delivered", h.queue.row("a-1").status)
	assert.Equal(t, now, h.queue.row("a-1").delivered)
}

func TestRelay_ARowWhose2xxWasNotRecorded_IsSentAgainWithTheSameID(t *testing.T) {
	t.Parallel()
	rc, url := serveReceiver(t, http.StatusOK)
	h := streamingTo(t, url)
	h.queue.add(row("a-1", now))
	h.queue.failDelivered = assertErr

	require.NoError(t, quietRelay(h).Flush(t.Context()))
	require.Equal(t, "pending", h.queue.row("a-1").status)
	require.NoError(t, quietRelay(h).Flush(t.Context()))

	got := rc.received()
	require.Len(t, got, 2, "at least once")
	assert.Equal(t, got[0].ID, got[1].ID, "the receiver dedupes on id")
	assert.NotEqual(t, got[0].DeliveryID, got[1].DeliveryID)
	assert.Equal(t, "delivered", h.queue.row("a-1").status)
}

var assertErr = io.ErrUnexpectedEOF

func TestRelay_EightFailures_MakeARowDead_AndRetryFailedSendsItAgain(t *testing.T) {
	t.Parallel()
	rc, url := serveReceiver(t, http.StatusServiceUnavailable)
	h := streamingTo(t, url)
	h.queue.add(row("a-1", now))
	relay := quietRelay(h)

	waits := []time.Duration{}
	for range relayMaxAttempts {
		require.NoError(t, relay.Flush(t.Context()))
		got := h.queue.row("a-1")
		if got.status == "dead" {
			break
		}
		waits = append(waits, got.next.Sub(*h.clock))
		*h.clock = got.next
	}

	got := h.queue.row("a-1")
	assert.Equal(t, "dead", got.status)
	assert.Equal(t, relayMaxAttempts, got.Attempts)
	assert.Equal(t, []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}, waits)
	v, err := h.svc.View(asOwner(t))
	require.NoError(t, err)
	assert.Equal(t, 1, v.Dead)
	assert.Contains(t, v.LastError, "answered 503")
	require.NoError(t, relay.Flush(t.Context()))
	assert.Len(t, rc.received(), relayMaxAttempts, "a dead row is not sent again by itself")

	rc.mu.Lock()
	rc.status = http.StatusOK
	rc.mu.Unlock()
	v, err = h.svc.RetryFailed(asOwner(t))
	require.NoError(t, err)
	assert.Equal(t, 0, v.Dead)
	assert.Equal(t, 1, v.Pending)
	require.NoError(t, relay.Flush(t.Context()))
	assert.Equal(t, "delivered", h.queue.row("a-1").status)
}

func TestRelay_NothingIsSent_WhileTheStreamCannotRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(h harness)
	}{
		{"the destination was removed", func(h harness) { h.repo.st.StreamURL = "" }},
		{"the stream is switched off", func(h harness) { h.repo.st.StreamEnabled = false }},
		{"the key is locked", func(h harness) { h.licenses.on = false }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rc, url := serveReceiver(t, http.StatusOK)
			h := streamingTo(t, url)
			h.queue.add(row("a-1", now))
			tt.setup(h)

			require.NoError(t, quietRelay(h).Flush(t.Context()))

			assert.Empty(t, rc.received())
			assert.Equal(t, "pending", h.queue.row("a-1").status, "queued rows stay for when the stream runs again")
			assert.False(t, h.svc.Streaming(t.Context()), "and no new row is queued")
		})
	}
}

func TestRelay_SettingsThatCannotBeRead_AreReturned(t *testing.T) {
	t.Parallel()
	h := streamingTo(t, "https://logs.example.com")
	h.repo.err = assertErr

	require.ErrorIs(t, quietRelay(h).Flush(t.Context()), assertErr)
	assert.False(t, h.svc.Streaming(t.Context()), "a row written now is kept, unstreamed")
}

func TestStreaming_IsOnOnlyWithADestinationAndTheKey(t *testing.T) {
	t.Parallel()
	h := streamingTo(t, "https://logs.example.com")
	assert.True(t, h.svc.Streaming(t.Context()))
}

func TestStreaming_KeepsItsAnswerUntilACommitOrAMinute_ButNeverAFailedRead(t *testing.T) {
	t.Parallel()
	h := streamingTo(t, "https://logs.example.com")
	var commits wake.Broadcast
	h.svc.cfg.Changed = commits.Next
	ctx := t.Context()

	h.repo.err = assertErr
	assert.False(t, h.svc.Streaming(ctx), "a failed read counts as off")
	h.repo.err = nil
	assert.True(t, h.svc.Streaming(ctx), "and is read again on the next write")

	h.repo.st.StreamEnabled = false
	assert.True(t, h.svc.Streaming(ctx), "kept while nothing it reads committed")
	commits.Notify()
	assert.False(t, h.svc.Streaming(ctx), "a commit clears it")

	h.licenses.on = false
	h.repo.st.StreamEnabled = true
	assert.False(t, h.svc.Streaming(ctx))
	h.licenses.on = true
	*h.clock = h.clock.Add(streamMemoFor)
	assert.True(t, h.svc.Streaming(ctx), "a key's own expiry commits nothing, so an answer lasts a minute at most")

	h.licenses.fails = 1
	commits.Notify()
	h.svc.Streaming(ctx)
	for write := 2; write <= 5; write++ {
		assert.True(t, h.svc.Streaming(ctx), "write %d streams: a key read that failed is not kept", write)
	}
}

// roundTrip answers every request with 200 and records its body, inside a synctest bubble.
type roundTrip struct {
	mu  sync.Mutex
	ids []string
}

func (rt *roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	var d delivery
	_ = json.NewDecoder(r.Body).Decode(&d) //nolint:errcheck // a bad request fails the test's checks on what the fake received
	rt.mu.Lock()
	rt.ids = append(rt.ids, d.ID)
	rt.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

func (rt *roundTrip) sent() []string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return append([]string{}, rt.ids...)
}

// The relay takes the wake before it reads, so a row committed during a pass is not left for the interval or a commit.
func TestRelayRun_ACommitDuringAPassIsNotMissed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := streamingTo(t, "https://logs.example.com")
		rt := &roundTrip{}
		h.svc.cfg.Client = &http.Client{Transport: rt}
		h.svc.cfg.Now = time.Now
		var commits wake.Broadcast
		h.queue.duringDue = func() {
			h.queue.add(row("late", time.Now()))
			commits.Notify()
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go h.svc.NewRelay(commits.Next, slog.New(slog.DiscardHandler)).Run(ctx)
		synctest.Wait()

		assert.Equal(t, []string{"late"}, rt.sent(), "sent with no time passing")
	})
}

func TestRelayRun_SendsAtStart_OnACommit_AndWhenARetryComesDue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := streamingTo(t, "https://logs.example.com")
		rt := &roundTrip{}
		h.svc.cfg.Client = &http.Client{Transport: rt}
		h.svc.cfg.Now = time.Now
		var mu sync.Mutex
		current := make(chan struct{})
		wake := func() <-chan struct{} {
			mu.Lock()
			defer mu.Unlock()
			return current
		}
		commit := func() {
			mu.Lock()
			close(current)
			current = make(chan struct{})
			mu.Unlock()
		}
		h.queue.add(row("a-1", time.Now()))
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			h.svc.NewRelay(wake, slog.New(slog.DiscardHandler)).Run(ctx)
			close(done)
		}()

		synctest.Wait()
		assert.Equal(t, []string{"a-1"}, rt.sent(), "what is queued goes out at start")

		h.queue.add(row("a-2", time.Now()))
		commit()
		synctest.Wait()
		assert.Equal(t, []string{"a-1", "a-2"}, rt.sent(), "a commit wakes the relay at once")

		h.queue.add(row("a-3", time.Now().Add(10*time.Second)))
		commit()
		synctest.Wait()
		time.Sleep(10*time.Second - time.Nanosecond)
		synctest.Wait()
		assert.Len(t, rt.sent(), 2, "not before its time")
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		assert.Equal(t, []string{"a-1", "a-2", "a-3"}, rt.sent(), "sent when its time comes")

		cancel()
		<-done
	})
}

// NEXUL-504: an idle relay used to read the stream settings, and the queue while on, every 5 seconds.
func TestRelayRun_AnIdleRelayReadsNothingUntilACommit(t *testing.T) {
	for _, tc := range []struct {
		name   string
		on     bool
		queued bool
	}{
		{"on with nothing queued", true, false},
		{"off with rows queued", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := streamingTo(t, "https://logs.example.com")
				h.repo.st.StreamEnabled = tc.on
				h.svc.cfg.Client = &http.Client{Transport: &roundTrip{}}
				h.svc.cfg.Now = time.Now
				if tc.queued {
					h.queue.add(row("a-1", time.Now()))
				}
				var commits wake.Broadcast
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				go h.svc.NewRelay(commits.Next, slog.New(slog.DiscardHandler)).Run(ctx)
				synctest.Wait()
				gets, reads := h.repo.gets.Load(), h.queue.readCount()

				time.Sleep(time.Hour)
				synctest.Wait()
				assert.Equal(t, gets, h.repo.gets.Load(), "no settings read in an idle hour")
				assert.Equal(t, reads, h.queue.readCount(), "no queue read in an idle hour")
			})
		})
	}
}

func TestRelayPass_WaitsForTheNextRetry_ACommit_OrTheIntervalAfterAFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		arrange func(h harness)
		want    time.Duration
		wantErr bool
	}{
		{"the settings read fails", func(h harness) { h.repo.err = assertErr }, relayInterval, true},
		{"the stream is off", func(h harness) { h.repo.st.StreamEnabled = false; h.queue.add(row("a-1", now)) }, -1, false},
		{"the license read fails with a row due", func(h harness) { h.licenses.fails = 1; h.queue.add(row("a-1", now)) }, relayInterval, true},
		{"nothing is queued", func(harness) {}, -1, false},
		{"a retry waits a minute", func(h harness) { h.queue.add(row("a-1", now.Add(time.Minute))) }, time.Minute, false},
		{"a row is still due after its mark failed", func(h harness) {
			h.queue.add(row("a-1", now))
			h.queue.failDelivered = assertErr
		}, relayInterval, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := streamingTo(t, "https://logs.example.com")
			h.svc.cfg.Client = &http.Client{Transport: &roundTrip{}}
			tc.arrange(h)
			wait, err := quietRelay(h).pass(t.Context())
			assert.Equal(t, tc.wantErr, err != nil, "err: %v", err)
			assert.Equal(t, tc.want, wait)
		})
	}
}
