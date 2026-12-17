package calendar

import (
	"errors"
	"net/http"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// FeedRoutes serve the caller's own feed address, mounted under /api/calendar-feed: whether it is on, making or
// resetting it, and switching it off.
func (h *Handler) FeedRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/calendar-feed", func(w http.ResponseWriter, r *http.Request) {
		own, ok := httpx.OwnDevice(w, r, errFeedOnOwnDevice)
		if !ok {
			return
		}
		out, err := h.svc.Feed(own)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("PUT /api/calendar-feed", func(w http.ResponseWriter, r *http.Request) {
		own, ok := httpx.OwnDevice(w, r, errFeedOnOwnDevice)
		if !ok {
			return
		}
		out, err := h.svc.MakeFeed(own)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("DELETE /api/calendar-feed", func(w http.ResponseWriter, r *http.Request) {
		own, ok := httpx.OwnDevice(w, r, errFeedOnOwnDevice)
		if !ok {
			return
		}
		if err := h.svc.DeleteFeed(own); err != nil {
			httpx.WriteError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

// A calendar app refreshes a feed every few minutes at most, so each address gets 1 a second with a burst of 10; the
// route-wide limit is a backstop far above that.
const (
	feedsPerAddress  = 1
	feedAddressBurst = 10
	feedsPerSecond   = 50
	feedBurst        = 100
	maxFeedAddresses = 10_000
)

// FeedHandler serves calendar apps the feed at FeedPath{secret}.ics with no session; the secret is the credential.
type FeedHandler struct {
	svc   *Service
	limit *httpx.AddrLimiter
}

// NewFeedHandler serves the public feed route.
func NewFeedHandler(svc *Service) *FeedHandler {
	return &FeedHandler{svc: svc, limit: httpx.NewAddrLimiter(feedsPerAddress, feedAddressBurst, feedsPerSecond, feedBurst, maxFeedAddresses)}
}

// ServeHTTP answers an unknown, reset or switched-off address with the same 404, so a caller learns nothing from it.
func (h *FeedHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.limit.Allow(r) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	secret, ok := strings.CutSuffix(r.PathValue("file"), ".ics")
	if !ok {
		http.NotFound(w, r)
		return
	}
	body, err := h.svc.FeedICS(r.Context(), secret)
	if errors.Is(err, apperrs.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	// private: the feed is one person's; no ETag, whose changes would tell a watcher when their calendar did.
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = w.Write(body) //nolint:errcheck // the client has gone; nothing to tell it
}
