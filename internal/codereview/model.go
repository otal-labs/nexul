package codereview

import (
	"slices"
	"strings"
	"time"
)

// Status is derived from git provider webhook events (ADR 0034); the latest review wins.
type Status string

const (
	StatusPending          Status = "pending"
	StatusApproved         Status = "approved"
	StatusChangesRequested Status = "changes_requested"
	StatusMerged           Status = "merged"
	StatusClosed           Status = "closed"
)

// CodeReview is one record per PR (repository + PR number), not per ticket (ADR 0034).
type CodeReview struct {
	ID        string    `json:"id"`
	PRNumber  int       `json:"pr_number"`
	Repo      string    `json:"repo"`
	Status    Status    `json:"status"`
	Reviewer  string    `json:"reviewer"`
	CreatedAt time.Time `json:"created_at"`
	// Checks is read from CheckRuns by the service; the repo fills CheckRuns.
	Checks    CheckState `json:"checks"`
	CheckRuns []CheckRun `json:"check_runs"`
}

// CheckState is what a pull request's check runs on its newest commit add up to (ADR 0218).
type CheckState string

const (
	ChecksNone    CheckState = "none"
	ChecksPending CheckState = "pending"
	ChecksPassing CheckState = "passing"
	ChecksFailing CheckState = "failing"
)

// CheckRun is one CI check on a pull request, mirrored from git.check_run; Status is queued, in_progress or completed.
type CheckRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	URL        string `json:"html_url,omitempty"`
}

// HeadMove is a push to a pull request as its host tells it: the commit it is at now, the one before when that is known, and
// the host's time of it.
type HeadMove struct {
	SHA, Before string
	At          time.Time
}

// After reports whether m comes after what is kept: known, the head of kept. Deliveries arrive in any order and more than
// once, and a host's times are whole seconds, so one of the same second counts only when it goes on from known.
func (m HeadMove) After(kept time.Time, known string) bool {
	if m.At.IsZero() || m.At.UnixMilli() == kept.UnixMilli() {
		return m.Before != "" && m.Before == known
	}
	return m.At.After(kept)
}

// Passed reports whether a completed run's conclusion lets the pull request through, as GitHub's merge box reads it.
func (c CheckRun) Passed() bool {
	return c.Conclusion == "success" || c.Conclusion == "neutral" || c.Conclusion == "skipped"
}

// checkState adds runs up: pending while any is not completed, failing once any completed run did not pass.
func checkState(runs []CheckRun) CheckState {
	if len(runs) == 0 {
		return ChecksNone
	}
	state := ChecksPassing
	for _, r := range runs {
		if r.Status != "completed" {
			state = ChecksPending
			continue
		}
		if !r.Passed() {
			return ChecksFailing
		}
	}
	return state
}

// mergeRun folds run into runs: the newest run of each name wins, and runs on any commit but the newest drop out.
// Run ids only grow on GitHub, so the highest id names the newest commit; a late, older delivery changes nothing.
func mergeRun(runs []CheckRun, run CheckRun) []CheckRun {
	out := make([]CheckRun, 0, len(runs)+1)
	for _, r := range runs {
		if r.Name != run.Name {
			out = append(out, r)
			continue
		}
		if r.ID > run.ID || (r.ID == run.ID && r.Status == "completed") {
			return runs
		}
	}
	out = append(out, run)
	newest := out[0]
	for _, r := range out {
		if r.ID > newest.ID {
			newest = r
		}
	}
	kept := out[:0]
	for _, r := range out {
		if r.HeadSHA == newest.HeadSHA {
			kept = append(kept, r)
		}
	}
	slices.SortFunc(kept, func(a, b CheckRun) int { return strings.Compare(a.Name, b.Name) })
	return kept
}
