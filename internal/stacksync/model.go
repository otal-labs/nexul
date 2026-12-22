// Package stacksync compares a project's stacks and hostnames with a file in one of its repositories (ADR 0450).
package stacksync

import (
	"fmt"
	"path"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Sync is a project's file: where it is, whether it is compared, and what the last push's comparison found.
type Sync struct {
	ProjectID string `json:"project_id"`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Path      string `json:"path"`
	Enabled   bool   `json:"enabled"`
	// EnabledBy is who saved it last: a push is compared with what that person may do now.
	EnabledBy string    `json:"enabled_by"`
	UpdatedAt time.Time `json:"updated_at"`
	// Commit is the newest push to the default branch, empty before one.
	Commit     string     `json:"commit"`
	ComparedAt *time.Time `json:"compared_at"`
	// Differences counts what the last comparison found to apply; Error is why it could not, empty once one works.
	Differences int    `json:"differences"`
	Error       string `json:"error"`
	// Asked numbers the pushes and saves that asked for a comparison, so one that lands during another is not lost.
	Asked int64 `json:"-"`
}

// Route is a hostname sent to a port of one of a stack's services.
type Route struct {
	Hostname string
	Service  string
	Port     int
}

// Stack is what a file can say of a stack, as Nexul holds it now. Env holds names, never a value.
type Stack struct {
	ID         string
	Name       string
	Slug       string
	Machine    string
	Strategy   string
	Repository string
	Branch     string
	Dockerfile string
	Compose    string
	Ports      []string
	Env        []string
	Routes     []Route
	// Services are the names of the services seen in it, which a hostname can be sent to.
	Services []string
	// Imported is a stack adopted from what ran already, which Nexul neither redeploys nor removes until it has a repository.
	Imported bool
	// Template names the service template it was made from, whose stacks a file leaves alone.
	Template string
}

// Edit is what a file asks of one stack: a nil field is left as it is.
type Edit struct {
	// StackID is empty for a stack to create.
	StackID    string
	Name       string
	Machine    string
	Repository *string
	Branch     *string
	Dockerfile *string
	Compose    *string
	Ports      *[]string
}

// The kinds of change a plan lists.
const (
	KindCreate   = "create_stack"
	KindChange   = "change_stack"
	KindHostname = "add_hostname"
)

// Field is one setting that differs: what Nexul holds now, and what the file says.
type Field struct {
	Name string `json:"name"`
	Now  string `json:"now"`
	File string `json:"file"`
}

// Change is one thing an apply would do; Blocked is why it can't, which holds back the whole plan.
type Change struct {
	Kind     string  `json:"kind"`
	Stack    string  `json:"stack"`
	Machine  string  `json:"machine"`
	Hostname string  `json:"hostname,omitempty"`
	Fields   []Field `json:"fields"`
	// Starts is what else the change deploys first: the gateway of a machine that has none.
	Starts  string `json:"starts,omitempty"`
	Blocked string `json:"blocked,omitempty"`

	edit Edit
	ask  HostnameAsk
}

// HostnameAsk is a hostname a plan would send to one of a stack's services.
type HostnameAsk struct {
	StackID string
	Route   Route
}

// HostnameAnswer is what adding it would do, for asks made in this order.
type HostnameAnswer struct {
	// Refused is why it can't be added; Waits why it can only be added after what is asked before it.
	Refused, Waits string
	Starts         string
	// Replaces is the wildcard that answers at the hostname now.
	Replaces string
}

// Unlisted is a stack, or one of its hostnames, that Nexul has and the file does not. Nothing removes it.
type Unlisted struct {
	Stack    string `json:"stack"`
	Machine  string `json:"machine"`
	Hostname string `json:"hostname,omitempty"`
}

// Plan is what applying the file would do now. Digest names this exact plan: an apply that sends another is refused.
type Plan struct {
	Digest     string     `json:"digest"`
	Repository string     `json:"repository"`
	Path       string     `json:"path"`
	Changes    []Change   `json:"changes"`
	Unlisted   []Unlisted `json:"not_in_file"`
	Notes      []string   `json:"notes"`
	Blocked    bool       `json:"blocked"`
}

// Applied is what an apply did, in order; Error says where it stopped, empty when it did everything.
type Applied struct {
	Done  []Change `json:"done"`
	Error string   `json:"error,omitempty"`
}

// cleanPath holds the file to a YAML file inside the repository.
func cleanPath(p string) (string, error) {
	p = strings.TrimPrefix(strings.TrimSpace(p), "/")
	ext := path.Ext(p)
	if !insideRepo(p) || (ext != ".yml" && ext != ".yaml") {
		return "", fmt.Errorf("%w: the file must be a .yml or .yaml file in the repository, such as nexul.yml", apperrs.ErrInvalid)
	}
	return path.Clean(p), nil
}

// insideRepo reports a relative path that never climbs out of the checkout, where another stack's files sit.
func insideRepo(p string) bool {
	clean := path.Clean(p)
	return p != "" && len(p) <= maxValue && !path.IsAbs(p) && clean != ".." && !strings.HasPrefix(clean, "../") && !strings.ContainsAny(p, "\\\x00")
}
