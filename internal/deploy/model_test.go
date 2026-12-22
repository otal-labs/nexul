package deploy

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/mirrortest"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestSlug(t *testing.T) {
	cases := []struct {
		name   string
		branch string
		maxLen int
		want   string
	}{
		{"lowercases", "Feature/Discord", 0, "feature-discord"},
		{"collapses runs of non-alnum", "feature//discord--bot", 0, "feature-discord-bot"},
		{"trims leading and trailing dashes", "-feature-", 0, "feature"},
		{"caps length", strings.Repeat("a", 100), 10, "aaaaaaaaaa"},
		{"trims a dash exposed by capping", "feature-" + strings.Repeat("a", 10), 8, "feature"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Slug(tc.branch, tc.maxLen))
		})
	}
}

// TestStack_Validate_RejectsMalformedSecretReferences: env values and a rule's overrides are both secret values,
// so a malformed reference in either is refused naming the variable and never echoing the value.
func TestStack_Validate_RejectsMalformedSecretReferences(t *testing.T) {
	base := Stack{Name: "api", Machine: "m1", Strategy: StrategyCompose}
	env := base
	env.Env = map[string]string{"DB_URL": "op://vaultonly", "OK": "postgres://example.com/db"}
	ov := base
	ov.ProjectID = "p1"
	ov.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "app"}
	ov.BranchDeployRules = []BranchDeployRule{{Pattern: "feat/*", DockerNetwork: "net1", Overrides: map[string]string{"QA_TOKEN": "op://vaultonly"}}}

	for name, s := range map[string]Stack{"env": env, "override": ov} {
		t.Run(name, func(t *testing.T) {
			err := s.Validate()
			assert.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Regexp(t, "DB_URL|QA_TOKEN", err.Error())
			assert.NotContains(t, err.Error(), "vaultonly")
		})
	}

	env.Env = map[string]string{"DB_URL": "op://acme/db/url"}
	assert.NoError(t, env.Validate())
}

func TestBranchDeployRule_Validate(t *testing.T) {
	t.Run("empty pattern is invalid", func(t *testing.T) {
		err := BranchDeployRule{DockerNetwork: "app-net"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("multiple wildcards are invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "feature/*/*", DockerNetwork: "app-net"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("a leading wildcard is invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "*/feature", DockerNetwork: "app-net"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("missing docker network is invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "main"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("a wildcard rule with an explicit name suffix is invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "app-net", NameSuffix: "qa"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("an invalid name suffix is rejected", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "dev", DockerNetwork: "app-net", NameSuffix: "QA env"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("a hostname template with no port is invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "main", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com"}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("an exact rule with no name suffix is valid (in place)", func(t *testing.T) {
		assert.NoError(t, BranchDeployRule{Pattern: "main", DockerNetwork: "app-net"}.Validate())
	})
	t.Run("a wildcard rule is valid", func(t *testing.T) {
		assert.NoError(t, BranchDeployRule{Pattern: "feature/*", DockerNetwork: "app-net"}.Validate())
	})
	t.Run("a hostname template with a port is valid", func(t *testing.T) {
		assert.NoError(t, BranchDeployRule{Pattern: "main", DockerNetwork: "app-net", HostnameTemplate: "{branch}.example.com", Port: 8080}.Validate())
	})
	t.Run("overrides on an in-place rule are invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "main", DockerNetwork: "app-net", Overrides: map[string]string{"DATABASE_URL": "x"}}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("an override with an empty key is invalid", func(t *testing.T) {
		err := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "app-net", Overrides: map[string]string{" ": "x"}}.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("overrides on a cloning rule are valid", func(t *testing.T) {
		assert.NoError(t, BranchDeployRule{Pattern: "dev", DockerNetwork: "qa-net", NameSuffix: "qa", Overrides: map[string]string{"DATABASE_URL": "x"}}.Validate())
		assert.NoError(t, BranchDeployRule{Pattern: "feature/*", DockerNetwork: "qa-net", Overrides: map[string]string{"DATABASE_URL": "x"}}.Validate())
	})
	t.Run("every service's hostname needs a copy with a hostname", func(t *testing.T) {
		for _, r := range []BranchDeployRule{
			{Pattern: "feature/*", DockerNetwork: "app-net", ExposeAll: true},
			{Pattern: "main", DockerNetwork: "app-net", HostnameTemplate: "app.example.com", Port: 80, ExposeAll: true},
		} {
			require.ErrorIs(t, r.Validate(), apperrs.ErrInvalid)
		}
	})
}

func TestBranchDeployRule_ApplyOverrides(t *testing.T) {
	base := map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://prod"}
	tests := []struct {
		name      string
		overrides map[string]string
		want      map[string]string
	}{
		{"no overrides keeps the base values", nil, map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://prod"}},
		{"an override replaces the base value", map[string]string{"DATABASE_URL": "postgres://qa"}, map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://qa"}},
		{"an override adds a key the base lacks", map[string]string{"DEBUG": "1"}, map[string]string{"PORT": "8080", "DATABASE_URL": "postgres://prod", "DEBUG": "1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BranchDeployRule{Pattern: "feature/*", Overrides: tt.overrides}.ApplyOverrides(base)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, "postgres://prod", base["DATABASE_URL"], "the base map is never modified")
		})
	}
}

func TestBranchDeployRule_Matches(t *testing.T) {
	t.Run("exact pattern matches only that branch", func(t *testing.T) {
		r := BranchDeployRule{Pattern: "main"}
		assert.True(t, r.Matches("main"))
		assert.False(t, r.Matches("mainline"))
	})
	t.Run("wildcard matches the prefix", func(t *testing.T) {
		r := BranchDeployRule{Pattern: "feature/*"}
		assert.True(t, r.Matches("feature/discord-integration"))
		assert.False(t, r.Matches("main"))
		assert.False(t, r.Matches("feature")) // no trailing slash, no match
	})
}

func TestBranchDeployRule_DerivesCloneAndCloneSuffix(t *testing.T) {
	t.Run("exact rule with empty suffix deploys in place", func(t *testing.T) {
		r := BranchDeployRule{Pattern: "main", DockerNetwork: "app-net"}
		assert.False(t, r.DerivesClone())
	})
	t.Run("exact rule with a suffix derives one stable clone", func(t *testing.T) {
		r := BranchDeployRule{Pattern: "dev", DockerNetwork: "app-net", NameSuffix: "qa"}
		assert.True(t, r.DerivesClone())
		assert.Equal(t, "qa", r.CloneSuffix("dev"))
	})
	t.Run("wildcard rule always derives, keyed by the branch slug", func(t *testing.T) {
		r := BranchDeployRule{Pattern: "feature/*", DockerNetwork: "app-net"}
		assert.True(t, r.DerivesClone())
		assert.Equal(t, "feature-discord-integration", r.CloneSuffix("feature/discord-integration"))
	})
}

func TestBranchDeployRule_HostnameLabel(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		branch  string
		want    string
	}{
		{"wildcard keeps only the matched part", "feature/*", "feature/security-test", "security-test"},
		{"dots and capitals become dashes and lowercase", "feature/*", "feature/Dot.Test", "dot-test"},
		{"nested slashes become dashes", "staging/*", "staging/eu/west", "eu-west"},
		{"empty match falls back to the whole branch", "feature/*", "feature/", "feature"},
		{"exact rule uses the whole branch", "release/v1.2", "release/v1.2", "release-v1-2"},
		{"long branch is trimmed to a DNS label", "feature/*", "feature/" + strings.Repeat("a", 70), strings.Repeat("a", 63)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := BranchDeployRule{Pattern: tt.pattern, DockerNetwork: "app-net"}
			assert.Equal(t, tt.want, r.HostnameLabel(tt.branch))
		})
	}
}

func TestStack_Validate_BranchDeployRules(t *testing.T) {
	t.Run("wildcard rule requires a build source", func(t *testing.T) {
		stack := validStack()
		stack.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
		err := stack.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
	t.Run("wildcard rule is fine with a build source", func(t *testing.T) {
		stack := validStack()
		stack.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "api"}
		stack.BranchDeployRules = []BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "app-net"}}
		assert.NoError(t, stack.Validate())
	})
	t.Run("an invalid rule fails validation", func(t *testing.T) {
		stack := validStack()
		stack.BranchDeployRules = []BranchDeployRule{{Pattern: "", DockerNetwork: "app-net"}}
		err := stack.Validate()
		assert.True(t, errors.Is(err, apperrs.ErrInvalid))
	})
}

func TestSlug_SharedCases_MatchTheClientsCopy(t *testing.T) {
	cases := mirrortest.Load(t).Slugs
	assert.NotEmpty(t, cases)
	for _, c := range cases {
		assert.Equal(t, c.Want, Slug(c.Text, 0), c.Text)
	}
}
