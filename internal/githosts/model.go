// Package githosts holds the Gitea and Forgejo instances a workspace connected with a bot account's token, whose
// repositories its projects attach beside GitHub's (ADR 0525).
package githosts

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Kind is the software a host runs; the two share one API.
type Kind string

const (
	KindGitea   Kind = "gitea"
	KindForgejo Kind = "forgejo"
)

// Host is one connected host. Every member sees which hosts their repositories are on; Access is there only for who may
// change the connection, and the credentials are in no answer at all.
type Host struct {
	ID string `json:"id"`
	// Key is what a repository's owner names the host by, as in acme@git.example.com.
	Key     string  `json:"key"`
	Kind    Kind    `json:"kind"`
	Address string  `json:"address"`
	Access  *Access `json:"access,omitempty"`

	WorkspaceID string `json:"-"`
	Token       string `json:"-"`
	// CloneToken is what builds clone with, "" for Token.
	CloneToken string `json:"-"`
	CACert     string `json:"-"`
	Identity   `json:"-"`
	// ConnectedBy is the person whose token it is, the last to set one.
	ConnectedBy string    `json:"-"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`
}

// Access is what the people who manage a connection read of it.
type Access struct {
	Account       string    `json:"account"`
	Version       string    `json:"version"`
	Repositories  int       `json:"repositories"`
	HasCloneToken bool      `json:"has_clone_token"`
	HasCACert     bool      `json:"has_ca_cert"`
	ConnectedAt   time.Time `json:"connected_at"`
}

// BuildToken is the token a runner clones with.
func (h Host) BuildToken() string {
	if h.CloneToken != "" {
		return h.CloneToken
	}
	return h.Token
}

// Identity is what a host says of itself and of its token's account.
type Identity struct {
	Kind    Kind
	Version string
	Account string
}

// Input connects a host.
type Input struct {
	Address    string `json:"address"`
	Token      string `json:"token"`
	CloneToken string `json:"clone_token"`
	CACert     string `json:"ca_cert"`
}

// Patch changes a connection's credentials; the address stays, since a repository's name holds it.
type Patch struct {
	Token *string `json:"token"`
	// CloneToken and CACert are cleared by an empty string.
	CloneToken *string `json:"clone_token"`
	CACert     *string `json:"ca_cert"`
}

// Repo stores hosts, their tokens sealed.
type Repo interface {
	// Create answers ErrConflict for a host the workspace already connected.
	Create(ctx context.Context, h *Host, evts ...eventbus.OutboxEvent) error
	// Update applies change to the stored row in the transaction that saves it.
	Update(ctx context.Context, id string, change func(*Host), evts ...eventbus.OutboxEvent) (*Host, error)
	Delete(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	Get(ctx context.Context, id string) (*Host, error)
	GetByKey(ctx context.Context, workspaceID, key string) (*Host, error)
	List(ctx context.Context, workspaceID string) ([]*Host, error)
	// RepoCounts is how many repositories the workspace's projects attach from each host, by key.
	RepoCounts(ctx context.Context, workspaceID string) (map[string]int, error)
}

// Prober calls a host with the credentials a person gave.
type Prober interface {
	// Probe proves the host answers and takes h's tokens.
	Probe(ctx context.Context, h Host) (Identity, error)
}

// TopicHostChanged names a git host connected, changed or disconnected, so an open settings page reads it again.
const TopicHostChanged = "git_host.changed"

// HostChangedEvent is the payload of git_host.changed; it names the host, never its token.
type HostChangedEvent struct {
	ID          string `json:"id" jsonschema:"The connection that changed."`
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace it belongs to."`
	Host        string `json:"host" jsonschema:"What its repositories' owners name it by, such as git.example.com."`
	Removed     bool   `json:"removed,omitempty" jsonschema:"True when it was disconnected."`
}

// Topics are what this domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicHostChanged, Payload: HostChangedEvent{}}}
}
