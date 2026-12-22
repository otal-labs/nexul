package plays

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

func (h *RunHandler) goalRuns(w http.ResponseWriter, r *http.Request) {
	g, err := h.runner.GoalRuns(r.Context(), r.PathValue("goalID"))
	httpx.Reply(w, http.StatusOK, g, err)
}

func (h *RunHandler) approveGoal(w http.ResponseWriter, r *http.Request) {
	var req GoalApprovalInput
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errApproveGoalOnDevice)
	if !ok {
		return
	}
	g, err := h.runner.ApproveGoal(own, r.PathValue("goalID"), req)
	httpx.Reply(w, http.StatusOK, g, err)
}

func (h *RunHandler) withdrawGoal(w http.ResponseWriter, r *http.Request) {
	g, err := h.runner.WithdrawGoal(r.Context(), r.PathValue("goalID"))
	httpx.Reply(w, http.StatusOK, g, err)
}

func (h *RunHandler) agreeToPiece(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errAgreePieceOnDevice)
	if !ok {
		return
	}
	g, err := h.runner.AgreeToPiece(own, r.PathValue("goalID"), r.PathValue("ticketID"))
	httpx.Reply(w, http.StatusOK, g, err)
}

func (h *RunHandler) withdrawPiece(w http.ResponseWriter, r *http.Request) {
	g, err := h.runner.WithdrawPiece(r.Context(), r.PathValue("goalID"), r.PathValue("ticketID"))
	httpx.Reply(w, http.StatusOK, g, err)
}

type goalOptInRequest struct {
	PlayID string `json:"play_id"`
	On     bool   `json:"on"`
}

func (h *RunHandler) setGoalOptIn(w http.ResponseWriter, r *http.Request) {
	var req goalOptInRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errAgreePieceOnDevice)
	if !ok {
		return
	}
	httpx.Reply(w, http.StatusOK, req, h.runner.SetGoalOptIn(own, req.PlayID, req.On))
}
