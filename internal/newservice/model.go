// Package newservice starts a service from a template repository: the repository, its stack and its hostname (ADR 0495).
package newservice

import (
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
)

// Answers are what the form asks. A run keeps them, so carrying on uses the same ones.
type Answers struct {
	Template string `json:"template,omitempty" jsonschema:"The template repository, owner/name."`
	Owner    string `json:"owner,omitempty" jsonschema:"The GitHub account it goes in, one this workspace uses."`
	Name     string `json:"name,omitempty" jsonschema:"The repository's name, and its stack's."`
	Public   bool   `json:"public,omitempty" jsonschema:"True makes it public."`
	Machine  string `json:"machine,omitempty" jsonschema:"The machine's name, from machine_list."`
	Path     string `json:"path,omitempty" jsonschema:"The compose file or Dockerfile, from repository_scan; the first by default."`
	Hostname string `json:"hostname,omitempty" jsonschema:"Where it answers, such as app.example.com."`
	Service  string `json:"service,omitempty" jsonschema:"The compose service behind it; first naming a port by default."`
	Port     int    `json:"port,omitempty" jsonschema:"That service's port."`
}

// maxRepoName is GitHub's longest repository name.
const maxRepoName = 100

func (a Answers) clean() (Answers, error) {
	for _, s := range []*string{&a.Template, &a.Owner, &a.Name, &a.Machine, &a.Path, &a.Hostname, &a.Service} {
		*s = strings.TrimSpace(*s)
	}
	a.Hostname = strings.ToLower(strings.TrimSuffix(a.Hostname, "."))
	owner, name := a.template()
	if githubapp.ValidateRepository(owner, name) != nil {
		return a, fmt.Errorf("%w: the template is a GitHub repository, written owner/name", apperrs.ErrInvalid)
	}
	if a.Owner == "" {
		return a, fmt.Errorf("%w: pick the GitHub account to make the repository in", apperrs.ErrInvalid)
	}
	if len(a.Name) > maxRepoName || githubapp.ValidateRepository(a.Owner, a.Name) != nil {
		return a, fmt.Errorf("%w: a repository's name is up to %d letters, numbers, dots, hyphens and underscores", apperrs.ErrInvalid, maxRepoName)
	}
	if a.Machine == "" {
		return a, fmt.Errorf("%w: pick the machine to deploy on", apperrs.ErrInvalid)
	}
	if a.Port < 0 || a.Port > 65535 {
		return a, fmt.Errorf("%w: the port must be from 1 to 65535", apperrs.ErrInvalid)
	}
	return a, nil
}

func (a Answers) template() (owner, name string) {
	owner, name, _ = strings.Cut(a.Template, "/")
	return owner, name
}

func (a Answers) repo() string { return a.Owner + "/" + a.Name }

// The steps of a run, in order.
const (
	StepRepository = "repository"
	StepAttach     = "attach"
	StepStack      = "stack"
	StepDeploy     = "deploy"
	StepHostname   = "hostname"
)

// Status is where a step is.
type Status string

const (
	StatusWaiting Status = "waiting"
	StatusRunning Status = "running"
	StatusDone    Status = "done"
	StatusFailed  Status = "failed"
)

// Step is one thing a run makes. Ref names what it made: the repository's owner/name, the stack's or deploy's id, or the
// hostname.
type Step struct {
	Kind   string `json:"kind"`
	Status Status `json:"status"`
	Ref    string `json:"ref,omitempty"`
	// Error is why it failed, empty otherwise.
	Error string `json:"error,omitempty"`
}

// Run is one service being started, kept until its person dismisses it. Only they see it.
type Run struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	UserID    string    `json:"-"`
	Answers   Answers   `json:"answers"`
	Steps     []Step    `json:"steps"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// AskedAt is when GitHub was last asked for the repository with no clear answer back, zero otherwise.
	AskedAt time.Time `json:"-"`
}

// Finished reports that every step is done.
func (r Run) Finished() bool { return r.done() == len(r.Steps) }

func (r Run) done() int {
	n := 0
	for _, s := range r.Steps {
		if s.Status == StatusDone {
			n++
		}
	}
	return n
}

func (r Run) ref(kind string) string {
	for _, s := range r.Steps {
		if s.Kind == kind {
			return s.Ref
		}
	}
	return ""
}

// Access is whether an account lets the GitHub App make a repository, or who has to change that.
type Access string

const (
	AccessReady Access = "ready"
	// AccessApp is an App that doesn't ask for the permission yet: the App's owner adds it.
	AccessApp Access = "app"
	// AccessAccount is an account whose owner has not accepted the permission the App asks for.
	AccessAccount Access = "account"
	// AccessKey is an instance without the App's private key.
	AccessKey Access = "key"
)

// Account is a GitHub account a new repository can go in: one the caller's own GitHub sign-in sees with the App
// installed, and a project of the workspace already uses.
type Account struct {
	Login     string `json:"login"`
	Type      string `json:"type"`
	AvatarURL string `json:"avatar_url"`
	Access    Access `json:"access"`
	// URL is the page on GitHub where the missing permission is given, empty when nothing is missing.
	URL string `json:"page,omitempty"`
	// ManageURL is where the account picks the repositories the App can open.
	ManageURL string `json:"-"`
}

// Candidate is a compose file or Dockerfile a repository can deploy from.
type Candidate struct {
	Kind     string             `json:"kind"`
	Path     string             `json:"path"`
	Services []CandidateService `json:"services"`
}

// CandidateService is one service a candidate declares.
type CandidateService struct {
	Name  string `json:"name"`
	Ports []int  `json:"ports"`
}

// Source is what a scan of a repository found.
type Source struct {
	IsTemplate bool
	Branch     string
	Candidates []Candidate
	// Env are the variables its .env.example names.
	Env []string
}

// Origin is a repository on GitHub with where it came from.
type Origin struct {
	FullName  string
	From      string
	CreatedAt time.Time
}

// StackAsk is the stack a run makes. Repo is empty while the repository isn't there yet.
type StackAsk struct {
	Name, Machine      string
	Owner, Repo        string
	Branch, Kind, Path string
}

// HostnameAsk routes a hostname to a service's port. StackID is empty while the stack isn't there yet.
type HostnameAsk struct {
	StackID  string
	Stack    StackAsk
	Hostname string
	Service  string
	Port     int
}

// HostnameAnswer is what adding a hostname would do.
type HostnameAnswer struct {
	Refused string
	// Unread is a refusal only because the DNS provider did not answer.
	Unread bool
	// Starts is the gateway it deploys first, Replaces the wildcard that answers there now.
	Starts, Replaces string
}

// PlanStep is one thing a run would make; Blocked is why it can't, which holds back the whole run.
type PlanStep struct {
	Kind    string `json:"kind"`
	Makes   string `json:"makes"`
	Blocked string `json:"blocked,omitempty"`
}

// Plan is what starting the service would make, read without making anything.
type Plan struct {
	Answers Answers    `json:"answers"`
	Steps   []PlanStep `json:"steps"`
	Notes   []string   `json:"notes"`
	// Account is the one the repository goes in, null when the workspace uses no such account.
	Account *Account `json:"account"`
	Blocked bool     `json:"blocked"`
}
