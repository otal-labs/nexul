package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad_AuthSecret(t *testing.T) {
	t.Run("env var wins and nothing is written", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("NEXUL_DB_PATH", filepath.Join(dir, "d.db"))
		t.Setenv("NEXUL_AUTH_SECRET", "from-env")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "from-env", cfg.AuthSecret)
		assert.NoFileExists(t, filepath.Join(dir, "auth-secret"))
	})

	t.Run("the 1Password token is read, then gone from the environment", func(t *testing.T) {
		t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
		t.Setenv("NEXUL_AUTH_SECRET", "s")
		t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops_acme-token")
		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "ops_acme-token", cfg.OnePasswordToken)
		_, inherited := os.LookupEnv("OP_SERVICE_ACCOUNT_TOKEN")
		assert.False(t, inherited, "a child process the server starts must not inherit the token")
	})

	t.Run("generated once next to the db and reused on the next load", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("NEXUL_DB_PATH", filepath.Join(dir, "data", "d.db"))
		t.Setenv("NEXUL_AUTH_SECRET", "")
		first, err := Load()
		require.NoError(t, err)
		assert.Len(t, first.AuthSecret, 64)

		b, err := os.ReadFile(filepath.Join(dir, "data", "auth-secret"))
		require.NoError(t, err)
		assert.Equal(t, first.AuthSecret+"\n", string(b))

		second, err := Load()
		require.NoError(t, err)
		assert.Equal(t, first.AuthSecret, second.AuthSecret)
	})
}

func TestLoad_AuthSecretThatIsASecretReference_IsRefusedAtStart(t *testing.T) {
	tests := []struct {
		name    string
		secret  string
		wantErr bool
	}{
		{"a reference", "op://vault/item/field", true},
		{"a malformed reference", "op://vault/item", true},
		{"a URL that is not a manager's scheme is a literal", "postgres://user:pw@host/db", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
			t.Setenv("NEXUL_AUTH_SECRET", tt.secret)
			_, err := Load()
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "must stay a local value")
			assert.ErrorContains(t, err, "ADR 0183")
			assert.NotContains(t, err.Error(), tt.secret, "the value never appears in the message")
		})
	}
}

func TestLoad_LogsURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr bool
	}{
		{"unset means no proxy", "", "", false},
		{"http with port", "http://127.0.0.1:5080", "http://127.0.0.1:5080", false},
		{"https", "https://logs.internal", "https://logs.internal", false},
		{"no scheme", "127.0.0.1:5080", "", true},
		{"unsupported scheme", "ftp://127.0.0.1", "", true},
		{"no host", "http://", "", true},
		{"unparseable", "http://[::1", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
			t.Setenv("NEXUL_AUTH_SECRET", "s")
			t.Setenv("NEXUL_LOGS_URL", tt.raw)
			cfg, err := Load()
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if tt.want == "" {
				assert.Nil(t, cfg.LogsURL)
				return
			}
			require.NotNil(t, cfg.LogsURL)
			assert.Equal(t, tt.want, cfg.LogsURL.String())
		})
	}
}

func TestLoad_Local(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    bool
		wantErr bool
	}{
		{"not a boolean fails", "yes", false, true},
		{"unset means a server install", "", false, false},
		{"1 marks a desktop install", "1", true, false},
		{"true marks a desktop install", "true", true, false},
		{"0 is a server install", "0", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
			t.Setenv("NEXUL_AUTH_SECRET", "s")
			t.Setenv("NEXUL_LOCAL", tt.raw)
			cfg, err := Load()
			if tt.wantErr {
				require.ErrorContains(t, err, "NEXUL_LOCAL")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.Local)
		})
	}
}

func TestLoad_TrustedProxies(t *testing.T) {
	t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
	t.Setenv("NEXUL_AUTH_SECRET", "s")
	t.Setenv("NEXUL_TRUSTED_PROXIES", "")
	cfg, err := Load()
	require.NoError(t, err)
	assert.Empty(t, cfg.TrustedProxies, "unset trusts no proxy")

	t.Setenv("NEXUL_TRUSTED_PROXIES", "127.0.0.1,172.17.0.0/16")
	cfg, err = Load()
	require.NoError(t, err)
	assert.Len(t, cfg.TrustedProxies, 2)

	t.Setenv("NEXUL_TRUSTED_PROXIES", "my-proxy")
	_, err = Load()
	require.ErrorContains(t, err, "NEXUL_TRUSTED_PROXIES")
}

func TestLoad_GivenSecretAndAMissingFolder_CreatesTheDatabaseFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh", "data")
	t.Setenv("NEXUL_DB_PATH", filepath.Join(dir, "nexul.db"))
	t.Setenv("NEXUL_AUTH_SECRET", "s")

	_, err := Load()

	require.NoError(t, err)
	assert.DirExists(t, dir)
}

func TestLoad_DatabaseFolderCannotBeMade_NamesTheSetting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a-file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	t.Setenv("NEXUL_DB_PATH", filepath.Join(file, "nexul.db"))
	t.Setenv("NEXUL_AUTH_SECRET", "s")

	_, err := Load()

	require.ErrorContains(t, err, "NEXUL_DB_PATH")
}

func TestLoad_LogSettings_RefuseABadValueNamingTheSetting(t *testing.T) {
	tests := []struct {
		name, key, raw, want string
	}{
		{"misspelt level", "NEXUL_LOG_LEVEL", "loud", `NEXUL_LOG_LEVEL "loud": want debug, info, warn or error`},
		{"level in capitals", "NEXUL_LOG_LEVEL", "DEBUG", `NEXUL_LOG_LEVEL "DEBUG": want debug, info, warn or error`},
		{"endpoint with no scheme", "NEXUL_OTLP_ENDPOINT", "not-a-url", `NEXUL_OTLP_ENDPOINT "not-a-url": want an http(s)://host URL`},
		{"endpoint with no host", "NEXUL_OTLP_ENDPOINT", "http://", `NEXUL_OTLP_ENDPOINT "http://": want an http(s)://host URL`},
		{"endpoint on another scheme", "NEXUL_OTLP_ENDPOINT", "ftp://logs.example.com", `NEXUL_OTLP_ENDPOINT "ftp://logs.example.com": want an http(s)://host URL`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
			t.Setenv("NEXUL_AUTH_SECRET", "s")
			t.Setenv(tt.key, tt.raw)

			_, err := Load()

			require.EqualError(t, err, tt.want)
		})
	}
}

func TestLoad_LogSettings_TakeEveryGoodValue(t *testing.T) {
	t.Setenv("NEXUL_DB_PATH", filepath.Join(t.TempDir(), "d.db"))
	t.Setenv("NEXUL_AUTH_SECRET", "s")
	t.Setenv("NEXUL_OTLP_ENDPOINT", "https://logs.example.com/api/default")
	for _, level := range []string{"debug", "info", "warn", "error"} {
		t.Setenv("NEXUL_LOG_LEVEL", level)
		cfg, err := Load()
		require.NoError(t, err, level)
		assert.Equal(t, level, cfg.LogLevel)
	}
}
