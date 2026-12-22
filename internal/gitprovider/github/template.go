package github

import (
	"context"
	"fmt"
	"net/url"

	githubapi "github.com/google/go-github/v71/github"

	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/githubapp"
)

// RepoOrigin reads owner/name with what says whether it is a template, or was made from one.
func (c *Client) RepoOrigin(ctx context.Context, owner, name string) (gitprovider.RepoOrigin, error) {
	if err := githubapp.ValidateRepository(owner, name); err != nil {
		return gitprovider.RepoOrigin{}, err
	}
	r, _, err := c.gh.Repositories.Get(ctx, owner, name)
	if err != nil {
		return gitprovider.RepoOrigin{}, fmt.Errorf("get repo %s/%s: %w", owner, name, mapErr(err))
	}
	return gitprovider.RepoOrigin{Repo: *toRepo(r), From: r.GetTemplateRepository().GetFullName(), CreatedAt: r.GetCreatedAt().Time}, nil
}

// CreateFromTemplate makes owner/name from the template repository. It is the only call in Nexul that uses the App's
// Administration permission (ADR 0495), which TestAdministration_IsUsedForOneCall holds the code to.
func (c *Client) CreateFromTemplate(ctx context.Context, in gitprovider.FromTemplate) (*gitprovider.Repo, error) {
	for _, r := range [][2]string{{in.TemplateOwner, in.TemplateName}, {in.Owner, in.Name}} {
		if err := githubapp.ValidateRepository(r[0], r[1]); err != nil {
			return nil, err
		}
	}
	r, _, err := c.gh.Repositories.CreateFromTemplate(ctx, in.TemplateOwner, in.TemplateName, &githubapi.TemplateRepoRequest{
		Owner: &in.Owner, Name: &in.Name, Private: &in.Private,
	})
	if err != nil {
		return nil, fmt.Errorf("make %s/%s from %s/%s: %w", in.Owner, in.Name, in.TemplateOwner, in.TemplateName, mapErr(err))
	}
	return toRepo(r), nil
}

// AsksToCreate reports whether the App itself asks for the permission CreateFromTemplate needs, and the page on GitHub
// where the App's owner adds it.
func (a *App) AsksToCreate(ctx context.Context) (asks bool, settingsURL string, err error) {
	err = a.asApp(ctx, func(gh *githubapi.Client) error {
		app, _, err := gh.Apps.Get(ctx, "")
		if err != nil {
			return fmt.Errorf("read the App: %w", mapErr(err))
		}
		asks, settingsURL = mayCreate(app.GetPermissions()), appPermissionsURL(app)
		return nil
	})
	return asks, settingsURL, err
}

func mayCreate(p *githubapi.InstallationPermissions) bool { return p.GetAdministration() == "write" }

// appPermissionsURL is empty for an App whose page can't be told from its answer.
func appPermissionsURL(app *githubapi.App) string {
	u, err := url.Parse(app.GetHTMLURL())
	if err != nil || u.Host == "" || app.GetSlug() == "" {
		return ""
	}
	settings := []string{"settings", "apps", app.GetSlug(), "permissions"}
	if app.GetOwner().GetType() == "Organization" {
		settings = append([]string{"organizations", app.GetOwner().GetLogin()}, settings...)
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).JoinPath(settings...).String()
}

// withoutAdministration is granted less Administration, for a token that background work reads with; nil when granted
// has none of it, so an App nobody gave it to mints as it always did.
func withoutAdministration(granted *githubapi.InstallationPermissions) *githubapi.InstallationPermissions {
	if granted.GetAdministration() == "" {
		return nil
	}
	less := *granted
	less.Administration = nil
	return &less
}
