package transcripts

import (
	"fmt"
	"net/http"
	"strconv"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts call notes to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the gateway over the given service.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

var (
	errNotesOnOwnDevice  = fmt.Errorf("%w: a call's notes are switched, answered, summarised and deleted by a person in their own signed-in session, not with a token", apperrs.ErrForbidden)
	errSpeechOnOwnDevice = fmt.Errorf("%w: set where speech is turned into text from your browser, not with a token", apperrs.ErrForbidden)
)

// Routes returns the endpoints of a running call's notes, its transcripts and the speech setting.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/call-notes/{conversationID}", h.state)
	mux.HandleFunc("POST /api/call-notes/{conversationID}", h.start)
	mux.HandleFunc("DELETE /api/call-notes/{conversationID}", h.stop)
	mux.HandleFunc("POST /api/call-notes/{conversationID}/seen", h.seen)
	mux.HandleFunc("POST /api/call-notes/{conversationID}/opt-out", h.optOut)
	mux.HandleFunc("GET /api/transcripts", h.list)
	mux.HandleFunc("GET /api/transcripts/{id}", h.read)
	mux.HandleFunc("DELETE /api/transcripts/{id}", h.delete)
	mux.HandleFunc("POST /api/transcripts/{id}/summary", h.summarise)
	mux.HandleFunc("DELETE /api/transcripts/{id}/summary", h.stopSummary)
	mux.HandleFunc("GET /api/instance/speech-service", h.speech)
	mux.HandleFunc("PUT /api/instance/speech-service", h.setSpeech)
	mux.HandleFunc("DELETE /api/instance/speech-service", h.removeSpeech)
	mux.HandleFunc("POST /api/instance/speech-service/test", h.testSpeech)
	return mux
}

func (h *Handler) state(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.State(r.Context(), r.PathValue("conversationID"), r.URL.Query().Get("connection"))
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.Start(own, r.PathValue("conversationID"))
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	done(w, h.svc.Stop(own, r.PathValue("conversationID")))
}

// SeenRequest names the notes a page shows the notice of, and the connection its person is in the call with.
type SeenRequest struct {
	TranscriptID string `json:"transcript_id"`
	Connection   string `json:"connection"`
	// SummaryAgent is whether the notice shown says that an agent gets the transcript.
	SummaryAgent bool `json:"summary_agent"`
}

func (h *Handler) seen(w http.ResponseWriter, r *http.Request) {
	var req SeenRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.Seen(own, r.PathValue("conversationID"), req)
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) optOut(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.OptOut(own, r.PathValue("conversationID"))
	httpx.Reply(w, http.StatusOK, st, err)
}

// TranscriptPage is one page of transcripts with how many there are.
type TranscriptPage struct {
	Items []Transcript `json:"items"`
	Total int          `json:"total"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	items, total, err := h.svc.List(r.Context(), r.URL.Query().Get("conversation_id"), r.URL.Query().Get("meeting_id"), window(r))
	httpx.Reply(w, http.StatusOK, TranscriptPage{Items: items, Total: total}, err)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Read(r.Context(), r.PathValue("id"), window(r))
	httpx.Reply(w, http.StatusOK, t, err)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	done(w, h.svc.Delete(own, r.PathValue("id")))
}

func (h *Handler) summarise(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	done(w, h.svc.Summarise(own, r.PathValue("id")))
}

func (h *Handler) stopSummary(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errNotesOnOwnDevice)
	if !ok {
		return
	}
	done(w, h.svc.StopSummary(own, r.PathValue("id")))
}

func (h *Handler) speech(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Speech(r.Context())
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) setSpeech(w http.ResponseWriter, r *http.Request) {
	var req modelservice.Patch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errSpeechOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.SetSpeech(own, req)
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) removeSpeech(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errSpeechOnOwnDevice)
	if !ok {
		return
	}
	done(w, h.svc.RemoveSpeech(own))
}

func (h *Handler) testSpeech(w http.ResponseWriter, r *http.Request) {
	var req modelservice.Patch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errSpeechOnOwnDevice)
	if !ok {
		return
	}
	tried, err := h.svc.TestSpeech(own, req)
	httpx.Reply(w, http.StatusOK, tried, err)
}

func done(w http.ResponseWriter, err error) {
	httpx.Reply(w, http.StatusOK, map[string]bool{"ok": true}, err)
}

// window reads limit and offset; one that is no number falls back like one out of range.
func window(r *http.Request) paging.Window {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))   //nolint:errcheck // zero is the default
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset")) //nolint:errcheck // zero is the start
	return paging.Window{Limit: limit, Offset: offset}
}
