package plays

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// casePage is a window of a play's cases and how many there are in all.
type casePage struct {
	Items []Case `json:"items"`
	Total int    `json:"total"`
}

func (h *RunHandler) listCases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	items, total, err := h.runner.ListCases(r.Context(), q.Get("play_id"), q.Get("archived") == "true", paging.Window{Offset: offset})
	httpx.Reply(w, http.StatusOK, casePage{Items: items, Total: total}, err)
}

func (h *RunHandler) getCase(w http.ResponseWriter, r *http.Request) {
	c, err := h.runner.GetCase(r.Context(), r.PathValue("caseID"))
	httpx.Reply(w, http.StatusOK, c, err)
}

func (h *RunHandler) deleteCase(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errCaseChangeOnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.runner.DeleteCase(own, r.PathValue("caseID")))
}

func (h *RunHandler) saveCase(w http.ResponseWriter, r *http.Request) {
	var in CaseInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errCaseOnDevice)
	if !ok {
		return
	}
	c, err := h.runner.SaveCase(own, r.PathValue("trailID"), in)
	httpx.Reply(w, http.StatusCreated, c, err)
}

func (h *RunHandler) archiveCase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Archived bool `json:"archived"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errCaseChangeOnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.runner.ArchiveCase(own, r.PathValue("caseID"), in.Archived))
}

func (h *RunHandler) runCase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		// Versions are the play's instruction versions to run, one run each.
		Versions []int `json:"versions"`
		// Shown is what GET answered as the case's shown, so nothing the person did not read is run.
		Shown string `json:"shown"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errRunCaseOnDevice)
	if !ok {
		return
	}
	runs, err := h.runner.RunCase(own, r.PathValue("caseID"), in.Versions, in.Shown)
	httpx.Reply(w, http.StatusCreated, runs, err)
}

func (h *RunHandler) stopCaseRun(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errCaseChangeOnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.runner.StopCaseRun(own, r.PathValue("runID")))
}
