package crashintake

import (
	"context"
	"errors"
	"net/http"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the intake to the HTTP/JSON gateway (ADR 0019), where the Crash intake automation calls it.
type Handler struct {
	svc *Service
}

// NewHandler wires the intake's route over svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type intakeRequest struct {
	Config
	Post
}

// Routes returns the intake endpoint, mounted under /api/crash-reports.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/crash-reports", h.intake)
	return mux
}

func (h *Handler) intake(w http.ResponseWriter, r *http.Request) {
	var req intakeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.Intake(r.Context(), req.Config, req.Post)
	if err != nil {
		httpx.WriteError(w, h.sendAgain(r.Context(), err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// sendAgain answers a failure that is the server's own with a 503 under a code of its own: a report sent twice still
// files one ticket, so the SDK's client may repeat this POST, which it doesn't after a RETRYABLE one (ADR 0291).
func (h *Handler) sendAgain(ctx context.Context, err error) error {
	for _, refused := range []error{apperrs.ErrNotFound, apperrs.ErrConflict, apperrs.ErrUnauthorized, apperrs.ErrForbidden, apperrs.ErrInvalid} {
		if errors.Is(err, refused) {
			return err
		}
	}
	h.svc.log.ErrorContext(ctx, "crash intake: a report failed", "error", err)
	return apperrs.WithCode("SEND_AGAIN", apperrs.Retryable(errors.New("the crash report could not be filed just now; it is safe to send it again")))
}
