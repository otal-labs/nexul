// Package gitea implements gitprovider.GitProvider against a connected Gitea or Forgejo, whose API and webhooks are the
// same, over its HTTP API (ADR 0525).
package gitea

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

const (
	// requestTimeout bounds one call: a host that is away fails its own repositories and holds nothing else up.
	requestTimeout = 20 * time.Second
	// maxBody bounds an answer, which the host decides the size of.
	maxBody = 32 << 20
	// perPage is the most items these hosts hand out a page unless an admin raises it.
	perPage = 50
)

// Host is one connected host: what its API is reached with.
type Host struct {
	// Key names the host in a repository's owner; Address is its base URL with no slash at the end.
	Key     string
	Address string
	Token   string
	// CACert is the PEM of the host's own certificate authority, trusted beside the system's; "" trusts the system's alone.
	CACert string
}

// Client reads one host with its token.
type Client struct {
	host Host
	http *http.Client
}

var _ gitprovider.GitProvider = (*Client)(nil)

// New builds a client whose every connection, a redirect's too, is dialled only where refuse names no rule against it.
func New(h Host, refuse func(netip.AddrPort) string) (*Client, error) {
	c := netguard.Client(requestTimeout, refuse)
	t, ok := c.Transport.(*http.Transport)
	if !ok {
		return nil, errors.New("netguard built no http.Transport")
	}
	// A proxy's address would be the only one checked, and a kept connection would skip the check as it stands now.
	t.Proxy, t.DisableKeepAlives = nil, true
	if h.CACert != "" {
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(h.CACert)) {
			return nil, fmt.Errorf("%w: the certificate is not a PEM certificate", apperrors.ErrInvalid)
		}
		t.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	c.CheckRedirect = sameOrigin
	return &Client{host: h, http: c}, nil
}

var errRedirected = errors.New("redirected to another address")

// sameOrigin follows a redirect only within the host, as a renamed repository answers: anywhere else would be handed the token.
func sameOrigin(req *http.Request, via []*http.Request) error {
	first := via[0].URL
	if req.URL.Scheme != first.Scheme || !strings.EqualFold(req.URL.Host, first.Host) {
		return errRedirected
	}
	if len(via) > 3 {
		return errors.New("redirected too often")
	}
	return nil
}

// Identity is what a host says of itself and of the account its token belongs to.
type Identity struct {
	// Kind is "gitea" or "forgejo".
	Kind    string
	Version string
	Account string
}

// Check proves the host answers as Gitea or Forgejo and takes the token, with what Nexul reads first.
func (c *Client) Check(ctx context.Context) (Identity, error) {
	var version struct {
		Version string `json:"version"`
	}
	id := Identity{Kind: "gitea"}
	err := c.get(ctx, "/version", nil, &version)
	if errors.Is(err, apperrors.ErrNotFound) || (err == nil && version.Version == "") {
		return id, fmt.Errorf("%w: %s does not answer as Gitea or Forgejo; the address is the page its people sign in at", apperrors.ErrInvalid, c.host.Address)
	}
	if err != nil {
		return id, err
	}
	id.Version = fence.Line(version.Version, 60)
	// Forgejo names the Gitea API it keeps to in its version, such as 15.0.1+gitea-1.22.0.
	if strings.Contains(version.Version, "+gitea-") {
		id.Kind = "forgejo"
	}
	var me struct {
		Login string `json:"login"`
	}
	if err := c.get(ctx, "/user", nil, &me); err != nil {
		return id, err
	}
	id.Account = me.Login
	return id, c.get(ctx, "/user/repos", url.Values{"limit": {"1"}}, nil)
}

// CheckRead proves the token may read repositories, all a build's own token has to.
func (c *Client) CheckRead(ctx context.Context) error {
	return c.get(ctx, "/repos/search", url.Values{"limit": {"1"}}, nil)
}

type apiUser struct {
	Login     string `json:"login"`
	AvatarURL string `json:"avatar_url"`
}

type apiRepo struct {
	ID            int64   `json:"id"`
	Owner         apiUser `json:"owner"`
	Name          string  `json:"name"`
	DefaultBranch string  `json:"default_branch"`
	HTMLURL       string  `json:"html_url"`
	Empty         bool    `json:"empty"`
	Permissions   struct {
		Admin bool `json:"admin"`
	} `json:"permissions"`
}

func (c *Client) toRepo(r apiRepo) *gitprovider.Repo {
	owner := repohost.Join(r.Owner.Login, c.host.Key)
	return &gitprovider.Repo{
		ID: r.ID, Owner: owner, Name: r.Name, FullName: owner + "/" + r.Name, DefaultBranch: r.DefaultBranch,
		HTMLURL: c.host.Address + "/" + url.PathEscape(r.Owner.Login) + "/" + url.PathEscape(r.Name),
		Empty:   r.Empty, Admin: r.Permissions.Admin,
	}
}

// maxRepoPages bounds what a listing walks: 1,000 repositories at the default page size.
const maxRepoPages = 20

// ListRepos lists the repositories the token's account owns, was added to, or has through an organisation.
func (c *Client) ListRepos(ctx context.Context) ([]*gitprovider.Repo, error) {
	out := []*gitprovider.Repo{}
	for page := 1; page <= maxRepoPages; page++ {
		var repos []apiRepo
		if err := c.get(ctx, "/user/repos", paged(page), &repos); err != nil {
			return nil, err
		}
		if len(repos) == 0 {
			break
		}
		for _, r := range repos {
			out = append(out, c.toRepo(r))
		}
	}
	return out, nil
}

// GetRepo implements gitprovider.GitProvider; a renamed repository answers under its old name too.
func (c *Client) GetRepo(ctx context.Context, owner, name string) (*gitprovider.Repo, error) {
	var r apiRepo
	if err := c.repo(ctx, http.MethodGet, owner, name, "", nil, nil, &r); err != nil {
		return nil, err
	}
	return c.toRepo(r), nil
}

// repoByID is what the host calls the repository with id now, whatever a delivery says.
func (c *Client) repoByID(ctx context.Context, id int64) (*gitprovider.Repo, error) {
	var r apiRepo
	if err := c.get(ctx, "/repositories/"+strconv.FormatInt(id, 10), nil, &r); err != nil {
		return nil, fmt.Errorf("repository %d on %s: %w", id, c.host.Key, err)
	}
	if r.ID != id {
		return nil, fmt.Errorf("%w: %s answered for another repository than %d", apperrors.ErrInvalid, c.host.Key, id)
	}
	return c.toRepo(r), nil
}

type apiPR struct {
	Number         int        `json:"number"`
	Title          string     `json:"title"`
	Body           string     `json:"body"`
	State          string     `json:"state"`
	Merged         bool       `json:"merged"`
	MergeCommitSHA string     `json:"merge_commit_sha"`
	User           apiUser    `json:"user"`
	Head           apiPRSide  `json:"head"`
	Base           apiPRSide  `json:"base"`
	MergedAt       *time.Time `json:"merged_at"`
}

type apiPRSide struct {
	Ref    string `json:"ref"`
	SHA    string `json:"sha"`
	RepoID int64  `json:"repo_id"`
}

// fork is a head in another repository than its base, or in one that is gone.
func (p apiPR) fork() bool { return p.Head.RepoID != p.Base.RepoID }

// maxTitle bounds a pull request's title, which anyone who can open one writes.
const maxTitle = 1000

func toPR(p apiPR) *gitprovider.PR {
	pr := &gitprovider.PR{
		Number: p.Number, Title: fence.Line(p.Title, maxTitle), Body: p.Body, State: gitprovider.PRState(p.State), Merged: p.Merged,
		HeadSHA: p.Head.SHA, BaseBranch: p.Base.Ref, Author: p.User.Login, Fork: p.fork(),
	}
	// A fork's branch lives in another repository, so it is no branch of this one.
	if !pr.Fork {
		pr.HeadBranch = p.Head.Ref
	}
	return pr
}

// ListPRs implements gitprovider.GitProvider, newest first.
func (c *Client) ListPRs(ctx context.Context, owner, name string, opts gitprovider.PROpts) ([]*gitprovider.PR, error) {
	limit := cmp.Or(opts.Limit, perPage)
	out := []*gitprovider.PR{}
	for page := 1; len(out) < limit; page++ {
		q := paged(page)
		q.Set("state", cmp.Or(opts.State, "open"))
		var prs []apiPR
		if err := c.repo(ctx, http.MethodGet, owner, name, "/pulls", q, nil, &prs); err != nil {
			return nil, err
		}
		if len(prs) == 0 {
			break
		}
		for _, p := range prs {
			out = append(out, toPR(p))
		}
	}
	return out[:min(len(out), limit)], nil
}

func (c *Client) pull(ctx context.Context, owner, name string, number int) (apiPR, error) {
	var p apiPR
	err := c.repo(ctx, http.MethodGet, owner, name, "/pulls/"+strconv.Itoa(number), nil, nil, &p)
	return p, err
}

// GetPR implements gitprovider.GitProvider.
func (c *Client) GetPR(ctx context.Context, owner, name string, number int) (*gitprovider.PR, error) {
	p, err := c.pull(ctx, owner, name, number)
	if err != nil {
		return nil, err
	}
	return toPR(p), nil
}

// PRsForCommit implements gitprovider.GitProvider: the pull request sha merged, else those among the newest whose head it
// is, which is as far as these hosts' API can look.
func (c *Client) PRsForCommit(ctx context.Context, owner, name, sha string) ([]*gitprovider.PR, error) {
	var p apiPR
	err := c.repo(ctx, http.MethodGet, owner, name, "/commits/"+url.PathEscape(sha)+"/pull", nil, nil, &p)
	if err == nil {
		return []*gitprovider.PR{toPR(p)}, nil
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return nil, err
	}
	newest, err := c.ListPRs(ctx, owner, name, gitprovider.PROpts{State: "all", Limit: 2 * perPage})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(newest, func(p *gitprovider.PR) bool { return p.HeadSHA != sha }), nil
}

// MergedInto implements gitprovider.GitProvider: the merge commit is in sha when sha lacks none of its commits.
func (c *Client) MergedInto(ctx context.Context, owner, name string, number int, sha string) (bool, error) {
	p, err := c.pull(ctx, owner, name, number)
	if err != nil {
		return false, err
	}
	if !p.Merged || p.MergeCommitSHA == "" {
		return false, fmt.Errorf("%w: PR %s/%s#%d has not merged", apperrors.ErrConflict, owner, name, number)
	}
	var cmp struct {
		TotalCommits int `json:"total_commits"`
	}
	if err := c.repo(ctx, http.MethodGet, owner, name, "/compare/"+url.PathEscape(sha)+"..."+url.PathEscape(p.MergeCommitSHA), nil, nil, &cmp); err != nil {
		return false, err
	}
	return cmp.TotalCommits == 0, nil
}

// webhookEvents are what the receiver reads. Gitea alone knows "status" and Forgejo alone the action_run ones; each leaves
// out what it does not know without a word, so a hook with either is not stale. pull_request_review stands for the three outcomes below on some versions.
var webhookEvents = []string{
	"push", "delete", "repository", "pull_request", "pull_request_sync", "pull_request_comment", "pull_request_review",
	"pull_request_review_approved", "pull_request_review_rejected", "pull_request_review_comment", "status",
	"action_run_failure", "action_run_recover", "action_run_success",
}

// neededEvents are the ones a hook without is brought up to date for.
var neededEvents = []string{"push", "delete", "pull_request", "pull_request_comment"}

type apiHook struct {
	ID     int64             `json:"id,omitempty"`
	Type   string            `json:"type,omitempty"`
	Active bool              `json:"active"`
	Events []string          `json:"events"`
	Config map[string]string `json:"config,omitempty"`
}

// CreateWebhook implements gitprovider.GitProvider, returning the hook id.
func (c *Client) CreateWebhook(ctx context.Context, owner, name string, cfg gitprovider.WebhookConfig) (string, error) {
	in := apiHook{Type: "gitea", Active: true, Events: webhookEvents, Config: map[string]string{"url": cfg.URL, "content_type": "json", "secret": cfg.Secret}}
	var out apiHook
	if err := c.repo(ctx, http.MethodPost, owner, name, "/hooks", nil, in, &out); err != nil {
		return "", err
	}
	return strconv.FormatInt(out.ID, 10), nil
}

// ListWebhooks implements gitprovider.GitProvider.
func (c *Client) ListWebhooks(ctx context.Context, owner, name string) ([]gitprovider.Webhook, error) {
	var out []gitprovider.Webhook
	for page := 1; page <= maxRepoPages; page++ {
		var hooks []apiHook
		if err := c.repo(ctx, http.MethodGet, owner, name, "/hooks", paged(page), nil, &hooks); err != nil {
			return nil, err
		}
		if len(hooks) == 0 {
			break
		}
		for _, h := range hooks {
			lacks := slices.ContainsFunc(neededEvents, func(e string) bool { return !slices.Contains(h.Events, e) }) ||
				(!slices.Contains(h.Events, "status") && !slices.Contains(h.Events, "action_run_success"))
			out = append(out, gitprovider.Webhook{ID: strconv.FormatInt(h.ID, 10), URL: h.Config["url"], Stale: lacks || !h.Active})
		}
	}
	return out, nil
}

// UpdateWebhook implements gitprovider.GitProvider.
func (c *Client) UpdateWebhook(ctx context.Context, owner, name, hookID string) error {
	return c.repo(ctx, http.MethodPatch, owner, name, "/hooks/"+url.PathEscape(hookID), nil, apiHook{Active: true, Events: webhookEvents}, nil)
}

// DeleteWebhook implements gitprovider.GitProvider.
func (c *Client) DeleteWebhook(ctx context.Context, owner, name, hookID string) error {
	return c.repo(ctx, http.MethodDelete, owner, name, "/hooks/"+url.PathEscape(hookID), nil, nil, nil)
}

// maxTreePages bounds a tree walk: 50,000 entries at the hosts' own page size.
const maxTreePages = 50

// GetTree implements gitprovider.GitProvider; a repository with no commits has an empty tree.
func (c *Client) GetTree(ctx context.Context, owner, name, ref string) ([]gitprovider.TreeEntry, error) {
	ref, err := c.resolveRef(ctx, owner, name, ref)
	if err != nil || ref == "" {
		return []gitprovider.TreeEntry{}, err
	}
	out := []gitprovider.TreeEntry{}
	for page := 1; page <= maxTreePages; page++ {
		var tree struct {
			Tree []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			} `json:"tree"`
			TotalCount int `json:"total_count"`
		}
		q := url.Values{"recursive": {"true"}, "per_page": {"1000"}, "page": {strconv.Itoa(page)}}
		if err := c.repo(ctx, http.MethodGet, owner, name, "/git/trees/"+url.PathEscape(ref), q, nil, &tree); err != nil {
			return nil, err
		}
		for _, e := range tree.Tree {
			out = append(out, gitprovider.TreeEntry{Path: e.Path, Type: e.Type})
		}
		if len(tree.Tree) == 0 || len(out) >= tree.TotalCount {
			break
		}
	}
	return out, nil
}

// GetFile implements gitprovider.GitProvider.
func (c *Client) GetFile(ctx context.Context, owner, name, ref, path string) ([]byte, error) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i, s := range segments {
		if s == "" || s == "." || s == ".." {
			return nil, fmt.Errorf("%w: %q is no path of a file", apperrors.ErrInvalid, path)
		}
		segments[i] = url.PathEscape(s)
	}
	q := url.Values{}
	if ref != "" {
		q.Set("ref", ref)
	}
	var raw []byte
	err := c.repo(ctx, http.MethodGet, owner, name, "/raw/"+strings.Join(segments, "/"), q, nil, &raw)
	return raw, err
}

// resolveRef is ref, or the default branch when it is empty; "" for a repository with no commits.
func (c *Client) resolveRef(ctx context.Context, owner, name, ref string) (string, error) {
	if ref != "" {
		return ref, nil
	}
	r, err := c.GetRepo(ctx, owner, name)
	if err != nil || r.Empty {
		return "", err
	}
	return r.DefaultBranch, nil
}

// UpdateIssue implements gitprovider.GitProvider for the one change Nexul makes here: closing or reopening a pull request.
func (c *Client) UpdateIssue(ctx context.Context, owner, name string, number int, p gitprovider.IssuePatch) (*gitprovider.Issue, error) {
	if p.State == nil || p.Title != nil || p.Body != nil || p.Labels != nil || p.Assignees != nil {
		return nil, c.noIssues()
	}
	var out struct {
		Number int    `json:"number"`
		State  string `json:"state"`
	}
	if err := c.repo(ctx, http.MethodPatch, owner, name, "/issues/"+strconv.Itoa(number), nil, map[string]string{"state": *p.State}, &out); err != nil {
		return nil, err
	}
	return &gitprovider.Issue{Number: out.Number, State: out.State, Labels: []string{}, Assignees: []string{}}, nil
}

// CreateIssueComment implements gitprovider.GitProvider, which a pull request's conversation takes too.
func (c *Client) CreateIssueComment(ctx context.Context, owner, name string, number int, body string) (*gitprovider.IssueComment, error) {
	var out struct {
		ID        int64     `json:"id"`
		Body      string    `json:"body"`
		User      apiUser   `json:"user"`
		HTMLURL   string    `json:"html_url"`
		CreatedAt time.Time `json:"created_at"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := c.repo(ctx, http.MethodPost, owner, name, "/issues/"+strconv.Itoa(number)+"/comments", nil, map[string]string{"body": body}, &out); err != nil {
		return nil, err
	}
	return &gitprovider.IssueComment{
		ID: out.ID, Body: out.Body, Author: out.User.Login, AuthorAvatarURL: out.User.AvatarURL, HTMLURL: out.HTMLURL,
		CreatedAt: out.CreatedAt, UpdatedAt: out.UpdatedAt,
	}, nil
}

// noIssues is every issue call's answer: issue sync and import work with GitHub alone.
func (c *Client) noIssues() error {
	return fmt.Errorf("%w: Nexul syncs and imports issues from GitHub only, not from %s", apperrors.ErrInvalid, c.host.Key)
}

// ListIssues implements gitprovider.GitProvider.
func (c *Client) ListIssues(context.Context, string, string, gitprovider.IssueOpts) ([]*gitprovider.Issue, int, error) {
	return nil, 0, c.noIssues()
}

// GetIssue implements gitprovider.GitProvider.
func (c *Client) GetIssue(context.Context, string, string, int) (*gitprovider.Issue, error) {
	return nil, c.noIssues()
}

// CreateIssue implements gitprovider.GitProvider.
func (c *Client) CreateIssue(context.Context, string, string, gitprovider.IssueInput) (*gitprovider.Issue, error) {
	return nil, c.noIssues()
}

// ListIssueComments implements gitprovider.GitProvider.
func (c *Client) ListIssueComments(context.Context, string, string, int, time.Time) ([]*gitprovider.IssueComment, error) {
	return nil, c.noIssues()
}

// UpdateIssueComment implements gitprovider.GitProvider.
func (c *Client) UpdateIssueComment(context.Context, string, string, int64, string) (*gitprovider.IssueComment, error) {
	return nil, c.noIssues()
}

// DeleteIssueComment implements gitprovider.GitProvider.
func (c *Client) DeleteIssueComment(context.Context, string, string, int64) error {
	return c.noIssues()
}

func paged(page int) url.Values {
	return url.Values{"limit": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
}

// repoPath is the API path of a repository, whose owner must be on this host: another host's name never meets this token.
func (c *Client) repoPath(owner, name string) (string, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return "", err
	}
	account, key := repohost.Split(owner)
	if key != c.host.Key {
		return "", fmt.Errorf("%w: %s/%s is not on %s", apperrors.ErrInvalid, owner, name, c.host.Key)
	}
	return "/repos/" + url.PathEscape(account) + "/" + url.PathEscape(name), nil
}

// repo calls a path under one repository.
func (c *Client) repo(ctx context.Context, method, owner, name, path string, q url.Values, in, out any) error {
	base, err := c.repoPath(owner, name)
	if err != nil {
		return err
	}
	if err := c.do(ctx, method, base+path, q, in, out); err != nil {
		return fmt.Errorf("%s/%s: %w", owner, name, err)
	}
	return nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, q, nil, out)
}

// send makes one API call and hands back an answer that is a success, whose body the caller closes.
func (c *Client) send(ctx context.Context, method, path string, q url.Values, in any) (*http.Response, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, fmt.Errorf("encode the request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	address := c.host.Address + "/api/v1" + path
	if len(q) > 0 {
		address += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return nil, fmt.Errorf("%w: %s is no address to call", apperrors.ErrInvalid, c.host.Key)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if c.host.Token != "" {
		req.Header.Set("Authorization", "token "+c.host.Token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.unanswered(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_ = resp.Body.Close() //nolint:errcheck // the status says it all
		return nil, c.refused(resp)
	}
	return resp, nil
}

// do makes one API call and decodes the answer into out, a *[]byte for the answer as it is.
func (c *Client) do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	resp, err := c.send(ctx, method, path, q, in)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the body was read or is not needed
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return c.unanswered(err)
	}
	if len(answer) > maxBody {
		return fmt.Errorf("%w: %s answered with more than Nexul reads", apperrors.ErrInvalid, c.host.Key)
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = answer
		return nil
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("%w: %s did not answer as Gitea or Forgejo", apperrors.ErrInvalid, c.host.Key)
	}
	return nil
}

// unanswered is a call that got no answer, in words a person reads: never the address it resolved to, which is the
// server's own network's to know.
func (c *Client) unanswered(err error) error {
	if rule := netguard.RuleOf(err); rule != "" {
		return fmt.Errorf("%w: %w: the address of %s is %s", apperrors.ErrInvalid, netguard.ErrRefused, c.host.Key, rule)
	}
	if errors.Is(err, errRedirected) {
		return fmt.Errorf("%w: %s redirects to another address, which Nexul does not send its token to; connect that address instead", apperrors.ErrInvalid, c.host.Key)
	}
	var untrusted *tls.CertificateVerificationError
	if errors.As(err, &untrusted) {
		return fmt.Errorf("%w: the certificate of %s is not one this server trusts; add the certificate of its authority to the connection", apperrors.ErrInvalid, c.host.Key)
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	return apperrors.Retryable(apperrors.WithCode("git_host_unreachable", fmt.Errorf("%s could not be reached", c.host.Key)))
}

// refused is an answer that is no success. The host's own text stays out: on a private network it could be any service's.
func (c *Client) refused(resp *http.Response) error {
	switch status := resp.StatusCode; {
	case status == http.StatusUnauthorized:
		return &apperrors.RefusedElsewhereError{Service: c.host.Key, Reason: "it does not take the token, which may have been deleted; the workspace's Owner replaces it in Configuration → Git hosts"}
	case status == http.StatusForbidden:
		return &apperrors.RefusedElsewhereError{Service: c.host.Key, Reason: "the token or its account may not do this"}
	case status == http.StatusNotFound || status == http.StatusGone:
		return fmt.Errorf("%w: %s has nothing there that its account can open", apperrors.ErrNotFound, c.host.Key)
	case status == http.StatusTooManyRequests:
		wait, _ := strconv.Atoi(resp.Header.Get("Retry-After")) //nolint:errcheck // without a number the wait is the default
		return &apperrors.RetryAfterError{Wait: time.Duration(min(max(wait, 1), 3600)) * time.Second, Err: fmt.Errorf("%s asked to wait", c.host.Key)}
	case status == http.StatusConflict || status == http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %s says it does not fit what is there", apperrors.ErrConflict, c.host.Key)
	case status >= 500:
		return apperrors.Retryable(apperrors.WithCode("git_host_unreachable", fmt.Errorf("%s answered with an error of its own (%d)", c.host.Key, status)))
	}
	return fmt.Errorf("%w: %s refused the request (%d)", apperrors.ErrInvalid, c.host.Key, resp.StatusCode)
}
