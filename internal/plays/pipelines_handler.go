package plays

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

func (h *RunHandler) pipelineRoutes(mux *httpx.ServeMux) {
	mux.HandleFunc("GET /api/plays/pipelines", h.listPipelines)
	mux.HandleFunc("POST /api/plays/pipelines", h.savePipeline)
	mux.HandleFunc("PUT /api/plays/pipelines/{pipelineID}", h.savePipeline)
	mux.HandleFunc("DELETE /api/plays/pipelines/{pipelineID}", h.deletePipeline)
	mux.HandleFunc("GET /api/plays/pipeline-runs", h.pipelineOn)
	mux.HandleFunc("POST /api/plays/pipeline-runs", h.startPipeline)
	mux.HandleFunc("POST /api/plays/pipeline-runs/{runID}/decision", h.decideGate)
	mux.HandleFunc("POST /api/plays/pipeline-runs/{runID}/resume", h.onPipelineRun((*Runner).ResumePipeline))
	mux.HandleFunc("POST /api/plays/pipeline-runs/{runID}/cancel", h.onPipelineRun((*Runner).CancelPipeline))
}

type pipelinesResponse struct {
	Pipelines []*Pipeline `json:"pipelines"`
}

func (h *RunHandler) listPipelines(w http.ResponseWriter, r *http.Request) {
	list, err := h.runner.Pipelines(r.Context(), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, pipelinesResponse{Pipelines: list}, err)
}

// savePipeline creates one, or replaces the one the path names.
func (h *RunHandler) savePipeline(w http.ResponseWriter, r *http.Request) {
	var in PipelineInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.runner.SavePipeline(r.Context(), r.PathValue("pipelineID"), in)
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *RunHandler) deletePipeline(w http.ResponseWriter, r *http.Request) {
	if err := h.runner.DeletePipeline(r.Context(), r.PathValue("pipelineID")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pipelineRunResponse is the newest pipeline on a ticket, null when none ever started.
type pipelineRunResponse struct {
	Run *PipelineRun `json:"run"`
}

func (h *RunHandler) pipelineOn(w http.ResponseWriter, r *http.Request) {
	run, err := h.runner.PipelineOn(r.Context(), r.URL.Query().Get("ticket_id"))
	httpx.Reply(w, http.StatusOK, pipelineRunResponse{Run: run}, err)
}

type startPipelineRequest struct {
	PipelineID string `json:"pipeline_id"`
	TicketID   string `json:"ticket_id"`
	// Rev is the pipeline as the person read it before they pressed.
	Rev int `json:"rev"`
}

func (h *RunHandler) startPipeline(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errStartPipelineOnDevice)
	if !ok {
		return
	}
	var req startPipelineRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.runner.StartPipeline(own, req.PipelineID, req.TicketID, req.Rev)
	httpx.Reply(w, http.StatusCreated, pipelineRunResponse{Run: run}, err)
}

func (h *RunHandler) decideGate(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDecideGateOnDevice)
	if !ok {
		return
	}
	var req PipelineDecision
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.runner.DecideGate(own, r.PathValue("runID"), req)
	httpx.Reply(w, http.StatusOK, pipelineRunResponse{Run: run}, err)
}

func (h *RunHandler) onPipelineRun(do func(*Runner, identity.OwnDevice, string) (*PipelineRun, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		own, ok := httpx.OwnDevice(w, r, errStartPipelineOnDevice)
		if !ok {
			return
		}
		run, err := do(h.runner, own, r.PathValue("runID"))
		httpx.Reply(w, http.StatusOK, pipelineRunResponse{Run: run}, err)
	}
}
