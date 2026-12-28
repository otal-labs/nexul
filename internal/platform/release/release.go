// Package release is a small GitHub Releases client for the Nexul repo, shared by the runner download
// proxy and the /api/version handler so both hit the same 5-minute cache.
package release

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// repo is the GitHub repository releases are published to; calls carry a token when one is available.
const repo = "otal-labs/nexul"

// latestTTL bounds how long a channel's resolved latest release is served before re-checking GitHub.
const latestTTL = 5 * time.Minute

// Config wires the client to GitHub.
type Config struct {
	// TokenSource resolves the GitHub connector's token; nil or erroring means unauthenticated.
	TokenSource func(ctx context.Context) (string, error)
	// APIBase overrides the GitHub API root; defaults to https://api.github.com.
	APIBase string
	// HTTP performs the GitHub calls; defaults to a 2-minute timeout since binaries can be tens of MB.
	HTTP *http.Client
	// Keys are the public keys a release's signature is checked with; defaults to the ones compiled in.
	Keys []ed25519.PublicKey
}

// Release is one GitHub release.
type Release struct {
	Tag        string
	URL        string
	Prerelease bool
	Body       string
	Assets     []Asset
}

// Asset is one file attached to a Release.
type Asset struct {
	Name string
	URL  string
	Size int64
}

// Client looks up releases and streams their assets, caching the resolved "latest" release per channel.
type Client struct {
	cfg Config
	// now is the clock Latest checks the cache against; overridden only in tests to exercise the 5-minute expiry
	// without sleeping.
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
	list  listEntry
	// tags and files are what an updating runner makes the server ask for, so runners that reconnect together cost one request.
	tags  map[string]*shared[*Release]
	files map[string]*shared[[]byte]
}

// shared is one answer from GitHub, fetched by whoever asks first while the others wait for it.
type shared[T any] struct {
	get func() (T, error)
	at  time.Time
}

// share returns key's answer from entries, fetching it when there is none or it is 5 minutes old; an error is never kept.
func share[T any](c *Client, entries map[string]*shared[T], key string, fetch func() (T, error)) (T, error) {
	c.mu.Lock()
	entry := entries[key]
	if entry == nil || c.now().Sub(entry.at) >= latestTTL {
		entry = &shared[T]{get: sync.OnceValues(fetch), at: c.now()}
		entries[key] = entry
	}
	c.mu.Unlock()
	answer, err := entry.get()
	if err != nil {
		c.mu.Lock()
		if entries[key] == entry {
			delete(entries, key)
		}
		c.mu.Unlock()
	}
	return answer, err
}

type listEntry struct {
	releases []ghRelease
	at       time.Time
}

type cacheEntry struct {
	release *Release
	at      time.Time
}

// New wires a Client with cfg's defaults filled in.
func New(cfg Config) *Client {
	if cfg.APIBase == "" {
		cfg.APIBase = "https://api.github.com"
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 2 * time.Minute}
	}
	if cfg.Keys == nil {
		cfg.Keys = Keys()
	}
	return &Client{cfg: cfg, now: time.Now, cache: make(map[string]cacheEntry),
		tags: make(map[string]*shared[*Release]), files: make(map[string]*shared[[]byte])}
}

// refreshFloor keeps a refresh button from turning every click into a GitHub request (60 an hour unauthenticated).
const refreshFloor = 30 * time.Second

// Refresh drops cached answers older than refreshFloor, so the next Latest or Since asks GitHub again.
func (c *Client) Refresh() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for channel, entry := range c.cache {
		if now.Sub(entry.at) >= refreshFloor {
			delete(c.cache, channel)
		}
	}
	for tag, entry := range c.tags {
		if now.Sub(entry.at) >= refreshFloor {
			delete(c.tags, tag)
		}
	}
	if now.Sub(c.list.at) >= refreshFloor {
		c.list = listEntry{}
	}
}

// Latest resolves channel's newest release: "stable" and "dev" both GET releases/latest; "beta" lists releases
// and picks the first (newest) non-draft prerelease tag (one with a dash after the semver). Cached per channel for 5 minutes;
// errors are never cached.
func (c *Client) Latest(ctx context.Context, channel string) (*Release, error) {
	if rel, ok := c.cacheGet(channel); ok {
		return rel, nil
	}
	rel, err := c.fetchLatest(ctx, channel)
	if err != nil {
		return nil, err
	}
	c.cacheSet(channel, rel)
	return rel, nil
}

func (c *Client) fetchLatest(ctx context.Context, channel string) (*Release, error) {
	if channel == "beta" {
		return c.latestBeta(ctx)
	}
	return c.fetchRelease(ctx, "/repos/"+repo+"/releases/latest")
}

// Since returns channel's releases newer than current, newest first, from the newest 30 on GitHub. The list is
// cached for 5 minutes; errors are never cached.
func (c *Client) Since(ctx context.Context, channel, current string) ([]Release, error) {
	releases, err := c.cachedList(ctx)
	if err != nil {
		return nil, err
	}
	var out []Release
	for _, r := range releases {
		if r.TagName == current {
			return out, nil
		}
		if r.Draft || isBetaTag(r.TagName) != (channel == "beta") {
			continue
		}
		out = append(out, *r.toRelease())
	}
	return out, nil
}

// noteSuffix is the " by @author in <pull URL>" tail GitHub's generated release notes put on every change line.
var noteSuffix = regexp.MustCompile(`\s+by @\S+ in \S+$`)

// Notes reads the change lines out of a GitHub-generated release body: one PR title per bullet, author and link dropped.
func (r Release) Notes() []string {
	var notes []string
	for _, line := range strings.Split(r.Body, "\n") {
		line = strings.TrimSpace(line)
		title, ok := strings.CutPrefix(line, "* ")
		if !ok {
			title, ok = strings.CutPrefix(line, "- ")
		}
		if !ok {
			continue
		}
		notes = append(notes, noteSuffix.ReplaceAllString(title, ""))
	}
	return notes
}

func (c *Client) cachedList(ctx context.Context) ([]ghRelease, error) {
	c.mu.Lock()
	entry := c.list
	c.mu.Unlock()
	if entry.releases != nil && c.now().Sub(entry.at) < latestTTL {
		return entry.releases, nil
	}
	releases, err := c.fetchList(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.list = listEntry{releases: releases, at: c.now()}
	c.mu.Unlock()
	return releases, nil
}

func isBetaTag(tag string) bool {
	return strings.Contains(tag, "-")
}

// ByTag fetches the release tagged tag, cached for 5 minutes.
func (c *Client) ByTag(ctx context.Context, tag string) (*Release, error) {
	ctx = context.WithoutCancel(ctx) // others may wait on this answer; the HTTP client's timeout still bounds it
	return share(c, c.tags, tag, func() (*Release, error) {
		return c.fetchRelease(ctx, "/repos/"+repo+"/releases/tags/"+url.PathEscape(tag))
	})
}

// Download streams the asset named name from rel; callers must close the returned reader.
func (c *Client) Download(ctx context.Context, rel *Release, name string) (io.ReadCloser, int64, error) {
	asset := findAsset(rel, name)
	if asset == nil {
		return nil, 0, fmt.Errorf("release asset %q: %w", name, apperrs.ErrNotFound)
	}
	body, err := c.fetchAssetBody(ctx, asset.URL)
	if err != nil {
		return nil, 0, err
	}
	return body, asset.Size, nil
}

// Checksums returns the sha256 of each of rel's files, keyed by name, from its checksums.txt once the signature beside it
// checks out. A release from before signing is taken at its word, and one with no checksums.txt yields an empty map.
func (c *Client) Checksums(ctx context.Context, rel *Release) (map[string]string, error) {
	checksums, err := c.SmallFile(ctx, rel, ChecksumsFile)
	if !Signed(rel.Tag) {
		if errors.Is(err, errNoAsset) {
			return map[string]string{}, nil
		}
		return ParseChecksums(string(checksums)), err
	}
	if err != nil {
		return nil, err
	}
	signature, err := c.SmallFile(ctx, rel, SignatureFile)
	if errors.Is(err, errNoAsset) {
		return nil, fmt.Errorf("%w %s: it has no %s", ErrUntrusted, rel.Tag, SignatureFile)
	}
	if err != nil {
		return nil, err
	}
	return VerifyChecksums(c.cfg.Keys, rel.Tag, checksums, signature)
}

// errNoAsset is a file the release does not have, told apart from a download that answered 404.
var errNoAsset = fmt.Errorf("the release has no such file: %w", apperrs.ErrNotFound)

// SmallFile returns one of rel's text files whole, cached for 5 minutes.
func (c *Client) SmallFile(ctx context.Context, rel *Release, name string) ([]byte, error) {
	asset := findAsset(rel, name)
	if asset == nil {
		return nil, fmt.Errorf("%s of %s: %w", name, rel.Tag, errNoAsset)
	}
	ctx = context.WithoutCancel(ctx) // as in ByTag
	return share(c, c.files, rel.Tag+"/"+name, func() ([]byte, error) { return c.readAsset(ctx, asset) })
}

func (c *Client) readAsset(ctx context.Context, asset *Asset) (_ []byte, err error) {
	body, err := c.fetchAssetBody(ctx, asset.URL)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, body.Close())
	}()
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", asset.Name, err)
	}
	return data, nil
}

// ParseChecksums reads sha256sum's "<sha256>  <name>" lines into a map keyed by name.
func ParseChecksums(data string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(data, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		out[strings.TrimPrefix(fields[len(fields)-1], "*")] = fields[0]
	}
	return out
}

func findAsset(rel *Release, name string) *Asset {
	for i := range rel.Assets {
		if rel.Assets[i].Name == name {
			return &rel.Assets[i]
		}
	}
	return nil
}

func (c *Client) cacheGet(channel string) (*Release, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[channel]
	if !ok || c.now().Sub(entry.at) >= latestTTL {
		return nil, false
	}
	return entry.release, true
}

func (c *Client) cacheSet(channel string, rel *Release) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache[channel] = cacheEntry{release: rel, at: c.now()}
}

// ghRelease is the subset of GitHub's release API response this package needs.
type ghRelease struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	Prerelease  bool      `json:"prerelease"`
	Draft       bool      `json:"draft"`
	Body        string    `json:"body"`
	Assets      []ghAsset `json:"assets"`
	CreatedAt   time.Time `json:"created_at"`
	PublishedAt time.Time `json:"published_at"`
}

// when orders releases: published, or created for a draft that never was.
func (r ghRelease) when() time.Time {
	if r.PublishedAt.IsZero() {
		return r.CreatedAt
	}
	return r.PublishedAt
}

type ghAsset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Size int64  `json:"size"`
}

func (r ghRelease) toRelease() *Release {
	assets := make([]Asset, len(r.Assets))
	for i, a := range r.Assets {
		assets[i] = Asset(a)
	}
	return &Release{Tag: r.TagName, URL: r.HTMLURL, Prerelease: r.Prerelease, Body: r.Body, Assets: assets}
}

// latestBeta lists the newest 30 releases and picks the first non-draft prerelease tag (v0.2.0-beta-003, not v0.2.0).
func (c *Client) latestBeta(ctx context.Context) (*Release, error) {
	releases, err := c.fetchList(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range releases {
		if r.Draft {
			continue
		}
		if isBetaTag(r.TagName) {
			return r.toRelease(), nil
		}
	}
	return nil, fmt.Errorf("no beta release found: %w", apperrs.ErrNotFound)
}

// fetchList lists the newest 30 releases, newest published first.
func (c *Client) fetchList(ctx context.Context) (_ []ghRelease, err error) {
	req, err := c.newRequest(ctx, c.cfg.APIBase+"/repos/"+repo+"/releases?per_page=30")
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req, "list releases")
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()
	var releases []ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("decode releases: %w", err)
	}
	// The phone app shares the repository under phone-v* and android-v* tags; only v* tags carry the server binaries.
	releases = slices.DeleteFunc(releases, func(r ghRelease) bool { return !strings.HasPrefix(r.TagName, "v") })
	// GitHub orders this list by tag text, which puts beta.9 above beta.10; newest first means by publish time.
	sort.SliceStable(releases, func(i, j int) bool { return releases[i].when().After(releases[j].when()) })
	return releases, nil
}

func (c *Client) fetchRelease(ctx context.Context, path string) (_ *Release, err error) {
	req, err := c.newRequest(ctx, c.cfg.APIBase+path)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req, "fetch release")
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("decode release: %w", err)
	}
	return rel.toRelease(), nil
}

// fetchAssetBody GETs an asset's download URL; the caller owns the body. Go rightly drops Authorization on a 302.
func (c *Client) fetchAssetBody(ctx context.Context, assetURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build asset request: %w", err)
	}
	req.Header.Set("Accept", "application/octet-stream")
	if token := c.token(ctx); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return nil, apperrs.Retryable(fmt.Errorf("fetch release asset: %w", err))
	}
	if resp.StatusCode != http.StatusOK {
		statusErr := statusError(resp.StatusCode, "fetch release asset")
		return nil, errors.Join(statusErr, resp.Body.Close())
	}
	return resp.Body, nil
}

func (c *Client) newRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token := c.token(ctx); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req, nil
}

func (c *Client) do(req *http.Request, action string) (*http.Response, error) {
	resp, err := c.cfg.HTTP.Do(req)
	if err != nil {
		return nil, apperrs.Retryable(fmt.Errorf("%s: %w", action, err))
	}
	if resp.StatusCode != http.StatusOK {
		statusErr := statusError(resp.StatusCode, action)
		return nil, errors.Join(statusErr, resp.Body.Close())
	}
	return resp, nil
}

// token falls back to unauthenticated when the connector source fails (GitHub not connected yet).
func (c *Client) token(ctx context.Context) string {
	if c.cfg.TokenSource == nil {
		return ""
	}
	token, err := c.cfg.TokenSource(ctx)
	if err != nil {
		slog.Default().Debug("release token source unavailable; calling GitHub unauthenticated", "error", err)
		return ""
	}
	return token
}

// statusError names the status; a 404 reports that the release or asset is missing.
func statusError(status int, action string) error {
	if status == http.StatusNotFound {
		return fmt.Errorf("%s: status %d, release or asset not found: %w", action, status, apperrs.ErrNotFound)
	}
	return fmt.Errorf("%s: status %d: %w", action, status, apperrs.ErrRetryable)
}
