package calendar

import (
	"context"
	"net/http"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

const (
	publicTimeout = 10 * time.Second
	// PublicBody caps a visitor's request body.
	PublicBody = 16 << 10
)

// bookingPageResponse is a booking page with the public address it is served at.
type bookingPageResponse struct {
	*BookingPage
	URL        string `json:"url"`
	EmailReady bool   `json:"email_ready"`
}

type bookingPatchRequest struct {
	WorkspaceID     *string   `json:"workspace_id"`
	Slug            *string   `json:"slug"`
	Enabled         *bool     `json:"enabled"`
	Timezone        *string   `json:"timezone"`
	Hours           *[]Window `json:"hours"`
	DurationMinutes *int      `json:"duration_minutes"`
	BufferMinutes   *int      `json:"buffer_minutes"`
	NoticeMinutes   *int      `json:"notice_minutes"`
	Link            *string   `json:"link"`
	Email           *string   `json:"email"`
}

func (r bookingPatchRequest) patch() BookingPatch { return BookingPatch(r) }

type bookRequest struct {
	StartsAt  time.Time `json:"starts_at"`
	Name      string    `json:"name"`
	Company   string    `json:"company"`
	Email     string    `json:"email"`
	Note      string    `json:"note"`
	Timezone  string    `json:"timezone"`
	Website   string    `json:"website"`
	Challenge string    `json:"challenge"`
	Nonce     string    `json:"nonce"`
	Turnstile string    `json:"turnstile"`
}

type manageRequest struct {
	Token    string    `json:"token"`
	StartsAt time.Time `json:"starts_at"`
}

// BookingRoutes returns the caller's own booking page, mounted at /api/booking-page.
func (h *Handler) BookingRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/booking-page", h.bookingPage)
	mux.HandleFunc("PATCH /api/booking-page", h.updateBookingPage)
	return mux
}

// PublicBookingRoutes serves visitors, who hold no session: a page's slots, booking one, and a booking's own link,
// whose token is the credential.
func (h *Handler) PublicBookingRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/booking-pages/{slug}", h.publicPage)
	mux.HandleFunc("POST /api/booking-pages/{slug}/bookings", h.book)
	mux.HandleFunc("POST /api/bookings/{id}/view", h.manage(func(ctx context.Context, id string, req manageRequest) (*BookingView, error) {
		return h.svc.ViewBooking(ctx, id, req.Token)
	}))
	mux.HandleFunc("POST /api/bookings/{id}/cancel", h.manage(func(ctx context.Context, id string, req manageRequest) (*BookingView, error) {
		return h.svc.CancelBooking(ctx, id, req.Token)
	}))
	mux.HandleFunc("POST /api/bookings/{id}/reschedule", h.manage(func(ctx context.Context, id string, req manageRequest) (*BookingView, error) {
		return h.svc.RescheduleBooking(ctx, id, req.Token, req.StartsAt)
	}))
	return mux
}

func (h *Handler) writePage(w http.ResponseWriter, r *http.Request, p *BookingPage, err error) {
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	link, err := h.svc.BookingURL(r.Context(), p.Slug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, bookingPageResponse{BookingPage: p, URL: link, EmailReady: h.svc.MailReady(r.Context())})
}

func (h *Handler) bookingPage(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.MyBookingPage(r.Context())
	h.writePage(w, r, p, err)
}

func (h *Handler) updateBookingPage(w http.ResponseWriter, r *http.Request) {
	var req bookingPatchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.UpdateBookingPage(r.Context(), req.patch())
	h.writePage(w, r, p, err)
}

func publicRequest(w http.ResponseWriter, r *http.Request) (context.Context, context.CancelFunc) {
	r.Body = http.MaxBytesReader(w, r.Body, PublicBody)
	return context.WithTimeout(r.Context(), publicTimeout)
}

func (h *Handler) publicPage(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := publicRequest(w, r)
	defer cancel()
	p, err := h.svc.PublicBookingPage(ctx, r.PathValue("slug"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) book(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := publicRequest(w, r)
	defer cancel()
	var req bookRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	receipt, err := h.svc.Book(ctx, r.PathValue("slug"), httpx.ClientAddr(r), BookingRequest(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, receipt)
}

func (h *Handler) manage(do func(ctx context.Context, id string, req manageRequest) (*BookingView, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := publicRequest(w, r)
		defer cancel()
		var req manageRequest
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, err)
			return
		}
		v, err := do(ctx, r.PathValue("id"), req)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, v)
	}
}
