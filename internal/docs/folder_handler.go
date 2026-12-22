package docs

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type saveFolderRequest struct {
	ProjectID string `json:"project_id"`
	ParentID  string `json:"parent_id"`
	Name      string `json:"name"`
}

type moveFolderRequest struct {
	ParentID string `json:"parent_id"`
}

type publishFolderRequest struct {
	Indexable bool `json:"indexable"`
}

type moveDocRequest struct {
	FolderID string `json:"folder_id"`
}

func (h *Handler) listFolders(w http.ResponseWriter, r *http.Request) {
	folders, err := h.svc.ListFolderViews(r.Context(), r.URL.Query().Get("project_id"))
	httpx.Reply(w, http.StatusOK, folders, err)
}

func (h *Handler) createFolder(w http.ResponseWriter, r *http.Request) {
	var req saveFolderRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.CreateFolder(r.Context(), req.ProjectID, req.ParentID, req.Name)
	httpx.Reply(w, http.StatusCreated, f, err)
}

func (h *Handler) renameFolder(w http.ResponseWriter, r *http.Request) {
	var req saveFolderRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.RenameFolder(r.Context(), r.PathValue("id"), req.Name)
	httpx.Reply(w, http.StatusOK, f, err)
}

// moveFolder puts the folder inside parent_id, or at the top when it is empty.
func (h *Handler) moveFolder(w http.ResponseWriter, r *http.Request) {
	var req moveFolderRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.MoveFolder(r.Context(), r.PathValue("id"), req.ParentID)
	httpx.Reply(w, http.StatusOK, f, err)
}

// deleteFolder deletes the folder and the folders inside it and moves all their docs to its parent, or to the project's
// default folder; it never deletes a doc.
func (h *Handler) deleteFolder(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteFolder(r.Context(), r.PathValue("id")))
}

func (h *Handler) move(w http.ResponseWriter, r *http.Request) {
	var req moveDocRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	d, err := h.svc.MoveToFolder(r.Context(), r.PathValue("id"), req.FolderID)
	httpx.Reply(w, http.StatusOK, d, err)
}

// publishFolder publishes the folder as a public site, or sets whether search engines may index it.
func (h *Handler) publishFolder(w http.ResponseWriter, r *http.Request) {
	var req publishFolderRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	f, err := h.svc.PublishFolder(r.Context(), r.PathValue("id"), req.Indexable)
	httpx.Reply(w, http.StatusOK, f, err)
}

// unpublishFolder takes the folder's site down at once.
func (h *Handler) unpublishFolder(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.UnpublishFolder(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, f, err)
}

// publishingResponse is what a publisher should know about how strangers reach this instance.
type publishingResponse struct {
	// ProxyUntrusted is true when requests arrive through a proxy whose forwarded addresses are not trusted, so every
	// reader of a public site shares one rate limit.
	ProxyUntrusted bool `json:"proxy_untrusted"`
}

func (h *Handler) publishing(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, publishingResponse{ProxyUntrusted: httpx.ProxyUntrusted(r)})
}
