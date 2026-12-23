package gitea

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
)

// MayWrite reports whether login may push to the repository: whose reviews and forks count, as GitHub's author
// association says it in the payload itself.
func (c *Client) MayWrite(ctx context.Context, owner, name, login string) (bool, error) {
	var out struct {
		Permission string `json:"permission"`
	}
	if err := c.repo(ctx, http.MethodGet, owner, name, "/collaborators/"+url.PathEscape(login)+"/permission", nil, nil, &out); err != nil {
		return false, err
	}
	switch out.Permission {
	case "write", "admin", "owner":
		return true, nil
	}
	return false, nil
}

// OpenPRsAt lists the open pull requests whose head is sha, never one from a fork.
func (c *Client) OpenPRsAt(ctx context.Context, owner, name, sha string) ([]int, error) {
	open, err := c.ListPRs(ctx, owner, name, gitprovider.PROpts{State: "open", Limit: maxOpenPRs})
	if err != nil {
		return nil, err
	}
	numbers := []int{}
	for _, p := range open {
		if p.HeadSHA == sha && !p.Fork {
			numbers = append(numbers, p.Number)
		}
	}
	return numbers, nil
}

// maxOpenPRs is how many open pull requests, newest first, a commit's checks are matched to.
const maxOpenPRs = 200

type apiStatus struct {
	ID        int64  `json:"id"`
	Context   string `json:"context"`
	Status    string `json:"status"`
	TargetURL string `json:"target_url"`
}

// maxStatusPages bounds the statuses read of one commit: 1,000 checks at the hosts' own page size.
const maxStatusPages = 20

// Statuses lists the newest status of every check on sha, as the runs GitHub would name. A run's id counts within its commit.
func (c *Client) Statuses(ctx context.Context, owner, name, sha string) ([]gitprovider.CheckRun, error) {
	runs := []gitprovider.CheckRun{}
	seen := map[string]bool{}
	for page := 1; page <= maxStatusPages; page++ {
		var out struct {
			Statuses []apiStatus `json:"statuses"`
		}
		if err := c.repo(ctx, http.MethodGet, owner, name, "/commits/"+url.PathEscape(sha)+"/status", paged(page), nil, &out); err != nil {
			return nil, err
		}
		if len(out.Statuses) == 0 {
			return runs, nil
		}
		for _, s := range out.Statuses {
			if s.ID < 1 || s.Context == "" || seen[s.Context] {
				continue
			}
			seen[s.Context] = true
			runs = append(runs, c.checkRun(s, sha))
		}
	}
	return nil, fmt.Errorf("%w: %s has more checks on one commit than Nexul reads", apperrors.ErrInvalid, c.host.Key)
}

// checkRun reads a commit status as a check run: pending is under way, and error is a failure with another name.
func (c *Client) checkRun(s apiStatus, sha string) gitprovider.CheckRun {
	run := gitprovider.CheckRun{ID: s.ID, Name: s.Context, HeadSHA: sha, Status: "completed", URL: c.webURL(s.TargetURL)}
	switch s.Status {
	case "pending":
		run.Status = "in_progress"
	case "success", "skipped":
		run.Conclusion = s.Status
	case "warning":
		run.Conclusion = "neutral"
	default:
		run.Conclusion = "failure"
	}
	return run
}

// webURL is a check's link as a page to open: the host's own runs name a path on it, and a scheme that is no page's is
// left out, since whoever may post a status writes it.
func (c *Client) webURL(raw string) string {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		u, err := url.Parse(c.host.Address)
		if err != nil {
			return ""
		}
		return u.Scheme + "://" + u.Host + raw
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	return ""
}

type apiReview struct {
	ID       int64   `json:"id"`
	User     apiUser `json:"user"`
	State    string  `json:"state"`
	CommitID string  `json:"commit_id"`
}

// latestReview is login's newest review of a pull request, which its delivery names neither the id nor the commit of;
// false when there is none.
func (c *Client) latestReview(ctx context.Context, owner, name string, number int, login string) (apiReview, bool, error) {
	var found apiReview
	for page := 1; page <= maxRepoPages; page++ {
		var reviews []apiReview
		if err := c.repo(ctx, http.MethodGet, owner, name, "/pulls/"+strconv.Itoa(number)+"/reviews", paged(page), nil, &reviews); err != nil {
			return apiReview{}, false, err
		}
		if len(reviews) == 0 {
			break
		}
		for _, r := range reviews {
			if strings.EqualFold(r.User.Login, login) && r.ID > found.ID {
				found = r
			}
		}
	}
	return found, found.ID != 0, nil
}
