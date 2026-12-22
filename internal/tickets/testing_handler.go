package tickets

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

func (h *Handler) testTarget(w http.ResponseWriter, r *http.Request) {
	target, err := h.svc.TestTarget(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, target, err)
}

func (h *Handler) testPass(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.TestPass(r.Context(), r.PathValue("id"), TestReport{}, false)
	httpx.Reply(w, http.StatusOK, t, err)
}

func (h *Handler) testFail(w http.ResponseWriter, r *http.Request) {
	var req TestReport
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.TestFail(r.Context(), r.PathValue("id"), req, false)
	httpx.Reply(w, http.StatusOK, t, err)
}

func (h *Handler) classifyTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Classification string `json:"classification"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.ClassifyTest(r.Context(), r.PathValue("id"), r.PathValue("resultID"), req.Classification, false)
	httpx.Reply(w, http.StatusOK, t, err)
}

type reviewRequest struct {
	HeadSHA string `json:"head_sha"`
	Body    string `json:"body"`
}

func (h *Handler) reviewPR(w http.ResponseWriter, r *http.Request) {
	var req reviewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	review, err := h.svc.ReviewPR(r.Context(), r.PathValue("id"), req.HeadSHA, req.Body)
	httpx.Reply(w, http.StatusCreated, review, err)
}
