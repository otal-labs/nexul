package github

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	githubapi "github.com/google/go-github/v71/github"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
)

// tokenRefreshMargin renews a token this long before it expires, so a clone never starts on one about to lapse.
const tokenRefreshMargin = 5 * time.Minute

// App reads GitHub as the GitHub App: a JWT signed with its private key mints a token per installation (ADR 0144).
type App struct {
	clientID string
	opts     []Option
	now      func() time.Time
	// reresolve answers a rejected key with its fresh PEM when its secret manager has one.
	reresolve func(ctx context.Context, stale string) (string, bool)

	mu     sync.Mutex
	key    *rsa.PrivateKey
	pem    string
	tokens map[int64]appToken
	owners map[string]appInstallation
}

type appToken struct {
	value   string
	expires time.Time
}

// appInstallation is the installation on one account: its id and the account's.
type appInstallation struct {
	id        int64
	accountID int64
}

// NewApp builds an App signing as clientID; now defaults to time.Now.
func NewApp(clientID string, key *rsa.PrivateKey, now func() time.Time, opts ...Option) *App {
	if now == nil {
		now = time.Now
	}
	return &App{clientID: clientID, key: key, opts: opts, now: now, tokens: map[int64]appToken{}, owners: map[string]appInstallation{}}
}

// asApp runs fn with a client signed as the App. A rejected key asks reresolve for its fresh value once, and fn runs
// again signed with it.
func (a *App) asApp(ctx context.Context, fn func(gh *githubapi.Client) error) error {
	err := a.runAsApp(fn)
	if !errors.Is(err, apperrors.ErrUnauthorized) || a.reresolve == nil {
		return err
	}
	a.mu.Lock()
	stale := a.pem
	a.mu.Unlock()
	fresh, ok := a.reresolve(ctx, stale)
	if !ok {
		return err
	}
	key, perr := githubapp.ParsePrivateKey(fresh)
	if perr != nil {
		return err
	}
	a.mu.Lock()
	a.key, a.pem = key, fresh
	a.mu.Unlock()
	return a.runAsApp(fn)
}

func (a *App) runAsApp(fn func(gh *githubapi.Client) error) error {
	gh, err := a.appClient()
	if err != nil {
		return err
	}
	return fn(gh)
}

func (a *App) appClient() (*githubapi.Client, error) {
	a.mu.Lock()
	key := a.key
	a.mu.Unlock()
	jwt, err := githubapp.SignJWT(a.clientID, key, a.now())
	if err != nil {
		return nil, err
	}
	return New(jwt, a.opts...).gh, nil
}

// InstallationToken returns a token for installation id, minted once and reused until shortly before it expires. It never
// carries Administration: GitHub hands out every permission granted unless asked for fewer, so one that has it is minted
// again without (ADR 0495).
func (a *App) InstallationToken(ctx context.Context, id int64) (string, error) {
	a.mu.Lock()
	cached, ok := a.tokens[id]
	a.mu.Unlock()
	if ok && a.now().Before(cached.expires.Add(-tokenRefreshMargin)) {
		return cached.value, nil
	}
	tok, err := a.mint(ctx, id, nil)
	if err != nil {
		return "", err
	}
	if less := withoutAdministration(tok.GetPermissions()); less != nil {
		if tok, err = a.mint(ctx, id, &githubapi.InstallationTokenOptions{Permissions: less}); err != nil {
			return "", err
		}
	}
	minted := appToken{value: tok.GetToken(), expires: tok.GetExpiresAt().Time}
	a.mu.Lock()
	a.tokens[id] = minted
	a.mu.Unlock()
	return minted.value, nil
}

func (a *App) mint(ctx context.Context, id int64, opts *githubapi.InstallationTokenOptions) (*githubapi.InstallationToken, error) {
	var tok *githubapi.InstallationToken
	err := a.asApp(ctx, func(gh *githubapi.Client) error {
		t, _, err := gh.Apps.CreateInstallationToken(ctx, id, opts)
		if err != nil {
			return fmt.Errorf("mint a token for installation %d: %w", id, mapErr(err))
		}
		if t.GetToken() == "" {
			return &apperrors.RefusedElsewhereError{Service: "GitHub", Reason: "it returned no installation token"}
		}
		tok = t
		return nil
	})
	return tok, err
}

// CloneToken mints a token that reads only owner/name's contents, what a runner clones with; it is never cached, so
// no other repository or permission of the installation ever reaches a runner.
func (a *App) CloneToken(ctx context.Context, owner, name string) (string, error) {
	return a.contentsToken(ctx, owner, name, "read")
}

// PushToken mints a token that writes only owner/name's contents, what the docs mirror pushes its branch with; it is
// never cached.
func (a *App) PushToken(ctx context.Context, owner, name string) (string, error) {
	return a.contentsToken(ctx, owner, name, "write")
}

func (a *App) contentsToken(ctx context.Context, owner, name, access string) (string, error) {
	inst, err := a.installationFor(ctx, owner, name)
	if err != nil {
		return "", err
	}
	tok, err := a.mint(ctx, inst.id, &githubapi.InstallationTokenOptions{
		Repositories: []string{name},
		Permissions:  &githubapi.InstallationPermissions{Contents: &access},
	})
	if err != nil {
		a.forget(owner)
		return "", err
	}
	return tok.GetToken(), nil
}

// AccountOf is the id of the account whose installation covers owner/name.
func (a *App) AccountOf(ctx context.Context, owner, name string) (int64, error) {
	inst, err := a.installationFor(ctx, owner, name)
	if err != nil {
		return 0, err
	}
	return inst.accountID, nil
}

// ForRepo is a Client reading owner/name with its installation's token.
func (a *App) ForRepo(ctx context.Context, owner, name string) (*Client, error) {
	inst, err := a.installationFor(ctx, owner, name)
	if err != nil {
		return nil, err
	}
	tok, err := a.InstallationToken(ctx, inst.id)
	if err != nil {
		a.forget(owner)
		return nil, err
	}
	return New(tok, a.opts...), nil
}

// forget drops owner's installation, since a reinstalled App gets a new installation id on the same account.
func (a *App) forget(owner string) {
	a.mu.Lock()
	delete(a.owners, strings.ToLower(owner))
	a.mu.Unlock()
}

// installationFor finds the installation covering owner/name; an App has one per account, so it is kept per owner.
func (a *App) installationFor(ctx context.Context, owner, name string) (appInstallation, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return appInstallation{}, err
	}
	key := strings.ToLower(owner)
	a.mu.Lock()
	cached, ok := a.owners[key]
	a.mu.Unlock()
	if ok {
		return cached, nil
	}
	var found appInstallation
	err := a.asApp(ctx, func(gh *githubapi.Client) error {
		inst, _, err := gh.Apps.FindRepositoryInstallation(ctx, owner, name)
		if err != nil {
			return fmt.Errorf("find the App's installation on %s/%s: %w", owner, name, mapErr(err))
		}
		found = appInstallation{id: inst.GetID(), accountID: inst.GetAccount().GetID()}
		return nil
	})
	if err != nil {
		return appInstallation{}, err
	}
	a.mu.Lock()
	a.owners[key] = found
	a.mu.Unlock()
	return found, nil
}

// eachInstallation walks every installation of the App, a page of 100 at a time.
func (a *App) eachInstallation(ctx context.Context, fn func(*githubapi.Installation)) error {
	var all []*githubapi.Installation
	err := a.asApp(ctx, func(gh *githubapi.Client) error {
		all = nil // a retry after a rejected key lists again from the first page
		opts := &githubapi.ListOptions{PerPage: 100}
		for {
			installs, resp, err := gh.Apps.ListInstallations(ctx, opts)
			if err != nil {
				return fmt.Errorf("list the App's installations: %w", mapErr(err))
			}
			all = append(all, installs...)
			if resp == nil || resp.NextPage == 0 {
				return nil
			}
			opts.Page = resp.NextPage
		}
	})
	if err != nil {
		return err
	}
	for _, inst := range all {
		fn(inst)
	}
	return nil
}

// InstallationAccounts lists every installation of the App with its account, one request per hundred.
func (a *App) InstallationAccounts(ctx context.Context) ([]*gitprovider.Installation, error) {
	var out []*gitprovider.Installation
	err := a.eachInstallation(ctx, func(inst *githubapi.Installation) {
		out = append(out, toInstallation(inst))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AppCache keeps one App per key, client ID and server, so its tokens outlive the request that minted them.
type AppCache struct {
	// Reresolve answers a rejected private key with its fresh PEM when its secret manager has one.
	Reresolve func(ctx context.Context, stale string) (string, bool)

	mu  sync.Mutex
	fp  [sha256.Size]byte
	app *App
}

// Get returns the App for these settings, building it on first use or after any of them changed.
func (c *AppCache) Get(clientID, privateKey, baseURL string) (*App, error) {
	fp := sha256.Sum256([]byte(clientID + "\x00" + privateKey + "\x00" + baseURL))
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.app != nil && c.fp == fp {
		return c.app, nil
	}
	key, err := githubapp.ParsePrivateKey(privateKey)
	if err != nil {
		return nil, err
	}
	var opts []Option
	if baseURL != "" {
		u, err := url.Parse(baseURL)
		if err != nil {
			return nil, fmt.Errorf("%w: parse base url: %v", apperrors.ErrInvalid, err)
		}
		opts = append(opts, WithBaseURL(u))
	}
	c.app, c.fp = NewApp(clientID, key, nil, opts...), fp
	c.app.pem, c.app.reresolve = privateKey, c.Reresolve
	return c.app, nil
}
