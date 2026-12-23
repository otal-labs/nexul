package gitea

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// HookPath is the receiver's route: one address, with its own secret, per attachment of a repository on a workspace's host.
const HookPath = "/hooks/git/{workspace}/{host}/{repo}/{version}"

// HookSource is the attachment a delivery's address says it is for: a repository's id on the host keyed Host, in one
// workspace, as attached with Version. Attaching it again makes another version, so the old address and its secret end.
type HookSource struct {
	WorkspaceID string
	Host        string
	RepoID      int64
	Version     string
}

// RepoPath starts every address this instance ever gave the repository's webhook in its workspace.
func (src HookSource) RepoPath() string {
	return "/hooks/git/" + url.PathEscape(src.WorkspaceID) + "/" + url.PathEscape(src.Host) + "/" + strconv.FormatInt(src.RepoID, 10) + "/"
}

// Path is the address below the instance's that src's webhook posts to.
func (src HookSource) Path() string { return src.RepoPath() + url.PathEscape(src.Version) }

// Attachment is an attached repository under the owner and name its project stores, never the ones a delivery claims.
type Attachment struct {
	Owner string
	Name  string
}

// Attachments answers which repository a delivery's address is.
type Attachments interface {
	// Attached is src's repository while its host is connected to its workspace, else ErrNotFound.
	Attached(ctx context.Context, src HookSource) (Attachment, error)
}

// Receiver takes a connected host's webhook deliveries. It checks and records one and answers: what a delivery stands for
// can take asking the host, which waits for the Translator, so a slow host never outlasts its own delivery.
type Receiver struct {
	secret  func(HookSource) string
	events  gitprovider.Recorder
	repos   Attachments
	refused logging.Occasional
}

// NewReceiver wires the receiver; secret is what the webhook of an attachment was created with.
func NewReceiver(secret func(HookSource) string, events gitprovider.Recorder, repos Attachments) *Receiver {
	return &Receiver{secret: secret, events: events, repos: repos}
}

// maxDelivery bounds a delivery, as the GitHub receiver does.
const maxDelivery = 25 << 20

func (h *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	repoID, err := strconv.ParseInt(r.PathValue("repo"), 10, 64)
	src := HookSource{WorkspaceID: r.PathValue("workspace"), Host: r.PathValue("host"), RepoID: repoID, Version: r.PathValue("version")}
	if err != nil || repoID < 1 {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxDelivery))
	if errors.As(err, new(*http.MaxBytesError)) {
		http.Error(w, "webhook delivery too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "the body was cut short", http.StatusBadRequest)
		return
	}
	if !signed(h.secret(src), body, r.Header.Get("X-Gitea-Signature")) {
		h.refused.Do(func(more int) {
			logging.FromCtx(r.Context()).Warn("git host webhook signature validation failed", "host", src.Host, "suppressed", more)
		})
		http.Error(w, "invalid webhook signature", http.StatusBadRequest)
		return
	}
	r, recorded := gitprovider.WholeDelivery(r)
	defer recorded()
	d, err := parseDelivery(body)
	if err != nil {
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}
	// The secret is this repository's own, so what it signs about another one is a forgery.
	if d.Repository.ID != repoID {
		http.Error(w, "the delivery is about another repository", http.StatusBadRequest)
		return
	}
	at, err := h.repos.Attached(r.Context(), src)
	if errors.Is(err, apperrors.ErrNotFound) {
		http.Error(w, "no project here uses this repository", http.StatusNotFound)
		return
	}
	if err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	event := r.Header.Get("X-Gitea-Event")
	envelope := &gitprovider.ProviderEvent{
		Provider: repohost.Connector, EventType: event, DeliveryID: r.Header.Get("X-Gitea-Delivery"), Action: d.Action, Payload: body, ReceivedAt: time.Now().UTC(),
		Repository: &gitprovider.RepositoryRef{
			ID: repoID, Name: at.Name, FullName: at.Owner + "/" + at.Name, Owner: at.Owner, HTMLURL: d.Repository.HTMLURL, DefaultBranch: d.Repository.DefaultBranch,
		},
	}
	receipt := receiptOf(src.Host, repoID, event, body) + gitprovider.TopicProviderEvent
	if err := h.events.Record(r.Context(), receipt, eventbus.OutboxEvent{ID: ids.New(), Topic: gitprovider.TopicProviderEvent, Payload: envelope}); err != nil {
		h.fail(r.Context(), w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// receiptOf starts the receipts of what a delivery is recorded as. The delivery id is not signed, so a replayed body under
// a new one is known by the body itself.
func receiptOf(host string, repoID int64, event string, body []byte) string {
	sum := sha256.Sum256(append([]byte(event+"\n"), body...))
	return "git-webhook:" + host + ":" + strconv.FormatInt(repoID, 10) + ":" + hex.EncodeToString(sum[:]) + ":"
}

// signed compares the hex HMAC-SHA256 of body in constant time; an empty secret signs nothing.
func signed(secret string, body []byte, signature string) bool {
	got, err := hex.DecodeString(signature)
	if err != nil || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

// fail answers 500, which the host keeps in the webhook's delivery log.
func (h *Receiver) fail(ctx context.Context, w http.ResponseWriter, err error) {
	logging.FromCtx(ctx).Error("git host webhook dispatch failed", "error", err)
	http.Error(w, "event dispatch failed", http.StatusInternalServerError)
}

// delivery is the part of every payload the receiver reads, whatever its type.
type delivery struct {
	Action     string  `json:"action"`
	Repository apiRepo `json:"repository"`
	Ref        string  `json:"ref"`
	RefType    string  `json:"ref_type"`
	Before     string  `json:"before"`
	After      string  `json:"after"`
	Pusher     apiUser `json:"pusher"`
	Sender     apiUser `json:"sender"`

	PullRequest *apiPR `json:"pull_request"`
	Review      struct {
		Content string `json:"content"`
	} `json:"review"`
	IsPull bool `json:"is_pull"`
	Issue  struct {
		Number int `json:"number"`
	} `json:"issue"`
	Comment struct {
		Body string  `json:"body"`
		User apiUser `json:"user"`
	} `json:"comment"`

	// SHA is the commit of a status, which Gitea sends. Its id is of another kind than the API's, so the statuses are read.
	SHA string `json:"sha"`
	// Run is Forgejo's word that a workflow ended, which sends no status.
	Run struct {
		CommitSHA  string  `json:"commit_sha"`
		Repository apiRepo `json:"repository"`
	} `json:"run"`
}

func parseDelivery(body []byte) (delivery, error) {
	var d delivery
	if err := json.Unmarshal(body, &d); err != nil {
		return d, err
	}
	// Forgejo's word on a workflow names the repository inside the run alone.
	if d.Repository.ID == 0 {
		d.Repository = d.Run.Repository
	}
	return d, nil
}
