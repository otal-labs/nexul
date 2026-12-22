package deploy

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func (h *Handler) listJobs(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ListJobs(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) createJob(w http.ResponseWriter, r *http.Request) {
	var in JobInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.CreateJob(r.Context(), r.PathValue("id"), in)
	httpx.Reply(w, http.StatusCreated, out, err)
}

func (h *Handler) updateJob(w http.ResponseWriter, r *http.Request) {
	var in JobInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.UpdateJob(r.Context(), r.PathValue("id"), r.PathValue("job_id"), in)
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) deleteJob(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteJob(r.Context(), r.PathValue("id"), r.PathValue("job_id")))
}

func (h *Handler) listJobRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	win := paging.Window{Limit: limit, Offset: offset}.Clamped()
	runs, total, err := h.svc.ListJobRuns(r.Context(), r.PathValue("id"), q.Get("job_id"), win)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mcptool.PageOf(runs, total, win))
}

func (h *Handler) getJobRun(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.GetJobRun(r.Context(), r.PathValue("id"), r.PathValue("run_id"))
	httpx.Reply(w, http.StatusOK, out, err)
}
