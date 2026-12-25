package license

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// portal stands in for the license portal: it answers every request with status and body, and counts them.
type portal struct {
	*httptest.Server
	asked atomic.Int32
	last  atomic.Value // the last request body
	hdr   atomic.Value // the last request headers
}

func newPortal(t *testing.T, status int, body string) *portal {
	t.Helper()
	p := &portal{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.asked.Add(1)
		b, _ := io.ReadAll(r.Body) //nolint:errcheck // a bad request fails the test's checks on what the fake received
		p.last.Store(string(b))
		p.hdr.Store(r.Header.Clone())
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(p.Close)
	return p
}

func answer(key string) string {
	b, _ := json.Marshal(map[string]string{"key": key}) //nolint:errcheck // marshalling plain test values cannot fail
	return string(b)
}

// refreshing is a service holding a key that expires in held, with auto-refresh on, asking p.
func refreshing(t *testing.T, is issuer, held time.Duration, p *portal) (*Service, *fakeRepo) {
	t.Helper()
	repo := &fakeRepo{key: is.key(t, expiresIn(held)), auto: true}
	return newTestService(is, repo, testURL).WithPortal(p.URL), repo
}

func TestRefresh_ChangesNothingWhenTheAnswerCannotBeUsed(t *testing.T) {
	is := newIssuer(t)
	other := newIssuer(t)
	for name, tc := range map[string]struct {
		status int
		body   string
	}{
		"nothing newer yet": {http.StatusNoContent, ""},
		"never issued":      {http.StatusNotFound, ""},
		"portal down":       {http.StatusBadGateway, ""},
		"malformed answer":  {http.StatusOK, "{"},
		"empty key":         {http.StatusOK, `{"key":""}`},
		"a key for another site": {http.StatusOK, answer(is.key(t, func(c *Claims) {
			c.InstanceURL = "https://other.example.com"
			c.ExpiresAt = testNow.Add(400 * 24 * time.Hour)
		}))},
		"a bad signature":                  {http.StatusOK, answer(other.key(t, expiresIn(400*24*time.Hour)))},
		"an expired key":                   {http.StatusOK, answer(is.key(t, expiresIn(-time.Hour)))},
		"not a key":                        {http.StatusOK, answer("nope")},
		"a key no later than the held one": {http.StatusOK, answer(is.key(t, expiresIn(2*24*time.Hour)))},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPortal(t, tc.status, tc.body)
			s, repo := refreshing(t, is, 3*24*time.Hour, p)
			held := repo.key

			err := s.refresh(t.Context(), slog.New(slog.DiscardHandler))

			assert.Equal(t, int32(1), p.asked.Load())
			assert.Equal(t, held, repo.key, "a key that fails a check is discarded, never stored")
			assert.Empty(t, repo.events)
			if tc.status == http.StatusNoContent || tc.status == http.StatusNotFound {
				require.NoError(t, err)
			}
			if tc.status == http.StatusBadGateway || name == "a bad signature" {
				require.Error(t, err)
			}
		})
	}
}

func TestRefresh_AnUnreachablePortalChangesNothing(t *testing.T) {
	is := newIssuer(t)
	p := newPortal(t, http.StatusOK, "")
	s, repo := refreshing(t, is, 3*24*time.Hour, p)
	p.Close()
	held := repo.key

	require.Error(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))
	assert.Equal(t, held, repo.key)

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // the server notices a hung-up client only once the body is read
		<-r.Context().Done()
	}))
	defer slow.Close()
	s.WithPortal(slow.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	require.Error(t, s.refresh(ctx, slog.New(slog.DiscardHandler)), "a portal that never answers is given up on")
	assert.Equal(t, held, repo.key)
}

func TestRefresh_AsksOnlyWhenOnAndWithinSevenDays(t *testing.T) {
	is := newIssuer(t)
	t.Run("the setting is off", func(t *testing.T) {
		p := newPortal(t, http.StatusNoContent, "")
		s, repo := refreshing(t, is, 3*24*time.Hour, p)
		repo.auto = false
		require.NoError(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))
		assert.Zero(t, p.asked.Load())
	})
	t.Run("the key has time left", func(t *testing.T) {
		p := newPortal(t, http.StatusNoContent, "")
		s, _ := refreshing(t, is, 8*24*time.Hour, p)
		require.NoError(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))
		assert.Zero(t, p.asked.Load())
	})
	t.Run("no key is held", func(t *testing.T) {
		p := newPortal(t, http.StatusNoContent, "")
		s, repo := refreshing(t, is, 3*24*time.Hour, p)
		repo.key = ""
		require.NoError(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))
		assert.Zero(t, p.asked.Load())
	})
}

func TestRefresh_StoresANewerKeyAfterTheSameChecksAPastedOneGets(t *testing.T) {
	is := newIssuer(t)
	next := is.key(t, expiresIn(400*24*time.Hour))
	p := newPortal(t, http.StatusOK, answer(next))
	s, repo := refreshing(t, is, 6*24*time.Hour, p)
	held := repo.key

	require.NoError(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))

	assert.Equal(t, next, repo.key)
	require.Len(t, repo.events, 1)
	assert.Equal(t, TopicChanged, repo.events[0].Topic)
	assert.Empty(t, repo.events[0].Payload.(ChangedEvent).ChangedBy)
	var sent map[string]string
	require.NoError(t, json.Unmarshal([]byte(p.last.Load().(string)), &sent))
	assert.Equal(t, map[string]string{"key": held}, sent, "the request is the held key and nothing else")
	hdr := p.hdr.Load().(http.Header)
	assert.Equal(t, "application/json", hdr.Get("Content-Type"))
	assert.Empty(t, hdr.Get("User-Agent"))
	assert.Empty(t, hdr.Get("Authorization"))
	assert.Empty(t, hdr.Get("Cookie"))
}

func TestRefreshLoop_TriesAsTheServerStarts(t *testing.T) {
	p := newPortal(t, http.StatusNoContent, "")
	s, _ := refreshing(t, newIssuer(t), 3*24*time.Hour, p)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		s.RunRefreshLoop(ctx, time.Hour, slog.New(slog.DiscardHandler))
		close(done)
	}()
	assert.Eventually(t, func() bool { return p.asked.Load() == 1 }, 30*time.Second, 5*time.Millisecond)
	cancel()
	<-done
}

func TestRefreshLoop_TriesOnEachTickUntilStopped(t *testing.T) {
	is := newIssuer(t)
	p := newPortal(t, http.StatusNoContent, "")
	s, _ := refreshing(t, is, 3*24*time.Hour, p)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		s.RunRefreshLoop(ctx, 5*time.Millisecond, slog.New(slog.DiscardHandler))
		close(done)
	}()
	require.Eventually(t, func() bool { return p.asked.Load() >= 2 }, 5*time.Second, 5*time.Millisecond)
	cancel()
	<-done
}

func TestSetAutoRefresh_NeedsTheRightToChangeTheKey(t *testing.T) {
	is := newIssuer(t)
	repo := &fakeRepo{}
	s := newTestService(is, repo, testURL)

	_, err := s.SetAutoRefresh(asMember(t), true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.False(t, repo.auto)
	assert.Empty(t, repo.events)

	st, err := s.SetAutoRefresh(asOwner(t), true)
	require.NoError(t, err)
	assert.True(t, st.AutoRefresh)
	require.Len(t, repo.events, 1)
	assert.Equal(t, TopicAutoRefreshChanged, repo.events[0].Topic)

	st, err = s.Status(asMember(t))
	require.NoError(t, err)
	assert.True(t, st.AutoRefresh, "anyone who can read the license sees the setting")

	st, err = s.SetAutoRefresh(asOwner(t), false)
	require.NoError(t, err)
	assert.False(t, st.AutoRefresh)
}

// The portal's answer is about the key that was held when it was asked.
func TestRefresh_TheOwnerChangesTheKeyMeanwhile_TheirChangeStays(t *testing.T) {
	is := newIssuer(t)
	pasted := is.key(t, expiresIn(30*24*time.Hour))
	for name, tc := range map[string]struct {
		change func(s *Service) error
		want   string
	}{
		"they remove it":            {func(s *Service) error { _, err := s.Remove(asOwner(t)); return err }, ""},
		"they paste another":        {func(s *Service) error { _, err := s.Set(asOwner(t), pasted); return err }, pasted},
		"they turn the refresh off": {func(s *Service) error { _, err := s.SetAutoRefresh(asOwner(t), false); return err }, "held"},
	} {
		t.Run(name, func(t *testing.T) {
			var s *Service
			var repo *fakeRepo
			p := &portal{}
			p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				assert.NoError(t, tc.change(s))
				_, _ = w.Write([]byte(answer(is.key(t, expiresIn(400*24*time.Hour))))) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			}))
			t.Cleanup(p.Close)
			s, repo = refreshing(t, is, 6*24*time.Hour, p)
			want := tc.want
			if want == "held" {
				want = repo.key
			}
			require.NoError(t, s.refresh(t.Context(), slog.New(slog.DiscardHandler)))
			assert.Equal(t, want, repo.key)
		})
	}
}
