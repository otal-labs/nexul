package pairing

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/otal-labs/nexul/internal/platform/containerlog"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

type runCommandRequest struct {
	Command        string `json:"command"`
	Shell          string `json:"shell"`
	Cwd            string `json:"cwd"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func (h *Handler) runCommand(w http.ResponseWriter, r *http.Request) {
	var req runCommandRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	job, err := h.svc.RunCommand(r.Context(), actorID(r), r.PathValue("id"), shelljob.Input{
		Command: req.Command, Shell: req.Shell, Cwd: req.Cwd, Timeout: time.Duration(req.TimeoutSeconds) * time.Second, Adapter: shelljob.AdapterWeb,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, job)
}

func (h *Handler) listCommands(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	win := paging.Window{Limit: limit, Offset: offset}.Clamped()
	jobs, total, err := h.svc.ListShellJobs(r.Context(), actorID(r), r.PathValue("id"), win)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mcptool.PageOf(jobs, total, win))
}

func (h *Handler) listSharedRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := h.svc.ListSharedRuns(r.Context(), actorID(r), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (h *Handler) getCommand(w http.ResponseWriter, r *http.Request) {
	job, err := h.svc.GetShellJob(r.Context(), actorID(r), r.PathValue("jobID"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, job)
}

func (h *Handler) cancelCommand(w http.ResponseWriter, r *http.Request) {
	job, err := h.svc.CancelShellJob(r.Context(), actorID(r), r.PathValue("jobID"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, job)
}

// CommandOutputSocket streams one command's output from its first line to its computer's owner or the person who ran
// it, live while it runs.
func (h *Handler) CommandOutputSocket(w http.ResponseWriter, r *http.Request) {
	userID, jobID := actorID(r), r.PathValue("jobID")
	may := func(ctx context.Context) error {
		_, err := h.svc.GetShellJob(ctx, userID, jobID)
		return err
	}
	containerlog.ServeSocket(w, r, may, func(ctx context.Context, _ int, _ bool) (containerlog.Feed, error) {
		return h.svc.OpenShellOutput(ctx, userID, jobID)
	})
}

func (h *Handler) openTerminal(w http.ResponseWriter, r *http.Request) {
	var req shelljob.TerminalSize
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	job, err := h.svc.OpenTerminal(r.Context(), actorID(r), r.PathValue("id"), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, job)
}

// TerminalSocket carries a terminal the caller opened, until either end closes it.
func (h *Handler) TerminalSocket(w http.ResponseWriter, r *http.Request) {
	userID, jobID := actorID(r), r.PathValue("jobID")
	may := func(ctx context.Context) error { return h.svc.mayUseTerminal(ctx, userID, jobID) }
	shelljob.ServeTerminal(w, r, may, func(ctx context.Context, accept func() (shelljob.TerminalStream, error)) error {
		return h.svc.AttachTerminal(ctx, userID, jobID, accept)
	})
}
