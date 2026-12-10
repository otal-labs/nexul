// Package secretscan reads what a push added to a repository's default branch and records the secrets in it, never
// their values (ADR 0283). It reuses the trail mask's shapes and learned values (redact.Find).
package secretscan

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Setting is one repository's secret scan, owned by the project the repository is attached to.
type Setting struct {
	ProjectID string `json:"project_id"`
	Owner     string `json:"owner"`
	Repo      string `json:"repo"`
	Enabled   bool   `json:"enabled"`
	// ScannedCommit is the head of the last push read, empty before the first.
	ScannedCommit string     `json:"scanned_commit,omitempty"`
	ScannedAt     *time.Time `json:"scanned_at,omitempty"`
	// Skipped counts pushes or files not read, at a budget or a busy instance; SkipReason is why the last was.
	Skipped    int    `json:"skipped"`
	SkipReason string `json:"skip_reason,omitempty"`
	// Open is how many findings wait, filled only for a reader who may see them.
	Open *int `json:"open,omitempty"`
}

// Finding is a secret one push added: its kind and place and a masked line, never the value.
type Finding struct {
	ID        string      `json:"id"`
	ProjectID string      `json:"project_id"`
	Owner     string      `json:"owner"`
	Repo      string      `json:"repo"`
	Commit    string      `json:"commit"`
	Path      string      `json:"path"`
	Line      int         `json:"line"`
	Kind      redact.Kind `json:"kind"`
	// Held is a value this instance holds, matched by value: certain, not a guess.
	Held    bool   `json:"held"`
	Excerpt string `json:"excerpt"`
	// Advice says how to make the value useless, by kind.
	Advice    string     `json:"advice"`
	FoundAt   time.Time  `json:"found_at"`
	Dismissed *Dismissal `json:"dismissed,omitempty"`
}

// Dismissal is who set a finding aside and why; restoring it clears it.
type Dismissal struct {
	ByID    string    `json:"by_id"`
	ByLogin string    `json:"by_login"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
}

// FileDiff is one file a push changed, as the git host's comparison gives it; Patch is empty for a binary or a file
// too large to show.
type FileDiff struct {
	Path  string
	Patch string
}

// Push is the slice of git.push the scan reads.
type Push struct {
	Owner         string `json:"owner"`
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	SHA           string `json:"sha"`
	Before        string `json:"before"`
	DefaultBranch string `json:"default_branch"`
}

// advice is what to do with a found value, by what it is.
func advice(kind redact.Kind) string {
	switch kind {
	case redact.KindHeld:
		return "This value is one Nexul holds: a connector credential, a token it made, or a secret in a stack's environment. Change it where Nexul keeps it, then dismiss this finding."
	case redact.KindNexulToken:
		return "If it is a live Nexul token, revoke it where it was made (Your settings, a computer, or an automation) and make a new one."
	}
	return "If it is real, revoke it with whoever issued it and make a new one; removing the line does not take it out of git history."
}
