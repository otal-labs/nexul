package composite

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/ee/auditlog"
	"github.com/otal-labs/nexul/ee/branding"
	"github.com/otal-labs/nexul/ee/license"
	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays/traces"
)

type fakeLicenseKeeper struct {
	key  string
	auto bool
}

func (f *fakeLicenseKeeper) status() license.Status {
	if f.key == "" {
		return license.Status{State: license.StateNone}
	}
	return license.Status{State: license.StateActive, Licensee: "Acme", AutoRefresh: f.auto}
}
func (f *fakeLicenseKeeper) Status(context.Context) (license.Status, error) { return f.status(), nil }
func (f *fakeLicenseKeeper) Set(_ context.Context, key string) (license.Status, error) {
	if key == "bad" {
		return license.Status{}, apperrs.ErrInvalid
	}
	f.key = key
	return f.status(), nil
}
func (f *fakeLicenseKeeper) SetAutoRefresh(_ context.Context, on bool) (license.Status, error) {
	f.auto = on
	return f.status(), nil
}
func (f *fakeLicenseKeeper) Remove(context.Context) (license.Status, error) {
	f.key = ""
	return f.status(), nil
}

type fakeSSOSettings struct {
	view        sso.View
	patches     []sso.Patch
	saml        sso.SAMLView
	samlPatches []sso.SAMLPatch
	err         error
}

func (f *fakeSSOSettings) View(context.Context) (sso.View, error) { return f.view, nil }
func (f *fakeSSOSettings) Update(_ context.Context, p sso.Patch) (sso.View, error) {
	if f.err != nil {
		return sso.View{}, f.err
	}
	f.patches = append(f.patches, p)
	f.view.Configured = true
	return f.view, nil
}
func (f *fakeSSOSettings) Remove(context.Context) (sso.View, error) {
	f.view.Configured = false
	return f.view, nil
}

func (f *fakeSSOSettings) SAMLView(context.Context) (sso.SAMLView, error) { return f.saml, nil }
func (f *fakeSSOSettings) UpdateSAML(_ context.Context, p sso.SAMLPatch) (sso.SAMLView, error) {
	if f.err != nil {
		return sso.SAMLView{}, f.err
	}
	f.samlPatches = append(f.samlPatches, p)
	f.saml.Configured = true
	return f.saml, nil
}
func (f *fakeSSOSettings) RemoveSAML(context.Context) (sso.SAMLView, error) {
	f.saml.Configured = false
	return f.saml, nil
}
func (f *fakeSSOSettings) RotateSAMLCertificate(context.Context) (sso.SAMLView, error) {
	f.saml.SP.PreviousCertificate, f.saml.SP.Certificate = f.saml.SP.Certificate, "new"
	return f.saml, nil
}
func (f *fakeSSOSettings) RetireSAMLCertificate(context.Context) (sso.SAMLView, error) {
	f.saml.SP.PreviousCertificate = ""
	return f.saml, nil
}

type fakeBrandingSettings struct {
	calls []string
	patch branding.Patch
	logo  []byte
	err   error
}

func (f *fakeBrandingSettings) Get(context.Context) (branding.Settings, error) {
	return branding.Settings{ProductName: "Acme"}, f.err
}

func (f *fakeBrandingSettings) Update(_ context.Context, p branding.Patch) (branding.Settings, error) {
	f.calls, f.patch = append(f.calls, "update"), p
	return f.Get(context.Background())
}

func (f *fakeBrandingSettings) SetLogo(_ context.Context, data []byte) (branding.Settings, error) {
	f.calls, f.logo = append(f.calls, "set-logo"), data
	return f.Get(context.Background())
}

func (f *fakeBrandingSettings) RemoveLogo(context.Context) (branding.Settings, error) {
	f.calls = append(f.calls, "remove-logo")
	return f.Get(context.Background())
}

func (f *fakeBrandingSettings) Clear(context.Context) (branding.Settings, error) {
	f.calls = append(f.calls, "clear")
	return f.Get(context.Background())
}

type fakeAuditSettings struct {
	view    auditlog.View
	patches []auditlog.Patch
	removed bool
	retried int
}

func (f *fakeAuditSettings) View(context.Context) (auditlog.View, error) { return f.view, nil }
func (f *fakeAuditSettings) Update(_ context.Context, p auditlog.Patch) (auditlog.Saved, error) {
	f.patches = append(f.patches, p)
	return auditlog.Saved{View: f.view, NewSecret: "made-by-the-server"}, nil
}
func (f *fakeAuditSettings) Remove(context.Context) (auditlog.View, error) {
	f.removed = true
	return f.view, nil
}
func (f *fakeAuditSettings) RetryFailed(context.Context) (auditlog.View, error) {
	f.retried++
	v := f.view
	v.Dead = 0
	return v, nil
}

type fakeEmailSettings struct{}

func (fakeEmailSettings) Settings(context.Context) (email.Settings, error) {
	return email.Settings{}, nil
}
func (fakeEmailSettings) Update(context.Context, email.Patch) (email.Settings, error) {
	return email.Settings{}, nil
}
func (fakeEmailSettings) SendTest(context.Context, string) error { return nil }

type fakePlayTraces struct{}

func (fakePlayTraces) View(context.Context) (traces.Settings, error) { return traces.Settings{}, nil }
func (fakePlayTraces) SetEnabled(_ context.Context, on bool) (traces.Settings, error) {
	return traces.Settings{Enabled: on}, nil
}

type fakeBackupSettings struct {
	patches []backups.Patch
	removed bool
	started int
}

func (f *fakeBackupSettings) Summary(context.Context) (backups.Summary, error) {
	return backups.Summary{View: backups.View{Bucket: "acme-backups", SecretSet: true}, Total: f.started}, nil
}

func (f *fakeBackupSettings) Update(_ context.Context, p backups.Patch) (backups.View, error) {
	f.patches = append(f.patches, p)
	return backups.View{}, nil
}

func (f *fakeBackupSettings) Remove(context.Context) (backups.View, error) {
	f.removed = true
	return backups.View{}, nil
}

func (f *fakeBackupSettings) RunNow(context.Context) (backups.Backup, error) {
	f.started++
	return backups.Backup{}, nil
}

func instanceCall(t *testing.T, l LicenseKeeper, s *fakeSSOSettings, args string) (instanceSettings, error) {
	t.Helper()
	return instanceCallWith(t, l, s, &fakeBrandingSettings{}, args)
}

func instanceCallWith(t *testing.T, l LicenseKeeper, s *fakeSSOSettings, b BrandingSettings, args string) (instanceSettings, error) {
	t.Helper()
	return instanceCallAll(t, instanceSettingsOf{l: l, s: s, m: s, b: b, a: &fakeAuditSettings{}, e: fakeEmailSettings{}, k: &fakeBackupSettings{}}, args)
}

func instanceCallAll(t *testing.T, d instanceSettingsOf, args string) (instanceSettings, error) {
	t.Helper()
	out, err := call(t, t.Context(), InstanceTools(d.l, d.s, d.m, d.b, d.a, fakeEmailSettings{}, d.k, fakePlayTraces{}), "instance_update", args)
	if err != nil {
		return instanceSettings{}, err
	}
	return out.(instanceSettings), nil
}

// recordingEmail keeps the patch and the test address instance_update hands the email use-cases.
type recordingEmail struct {
	fakeEmailSettings
	patch  email.Patch
	tested string
}

func (r *recordingEmail) Update(_ context.Context, p email.Patch) (email.Settings, error) {
	r.patch = p
	return email.Settings{Configured: true, PasswordSet: true}, nil
}

func (r *recordingEmail) SendTest(_ context.Context, to string) error {
	r.tested = to
	return nil
}

// The mail server every notification goes through is a person's own act (ADR 0309): over MCP a patch is refused and
// stores nothing, and a test send alone still goes.
func TestInstanceUpdate_EmailRefusesAPatchAndStillSendsATest(t *testing.T) {
	t.Parallel()
	e := &recordingEmail{}
	tools := InstanceTools(&fakeLicenseKeeper{}, &fakeSSOSettings{}, &fakeSSOSettings{}, &fakeBrandingSettings{}, &fakeAuditSettings{}, e, &fakeBackupSettings{}, fakePlayTraces{})
	_, err := call(t, t.Context(), tools, "instance_update", `{"email":{"password":"p4ss","enabled":true,"test_to":"alice@example.com","inbound_secret":"s3cret","inbound_enabled":true}}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "change the mail settings in the web app")
	assert.Equal(t, email.Patch{}, e.patch, "nothing is stored")
	assert.Empty(t, e.tested, "and nothing is sent after a refused patch")

	_, err = call(t, t.Context(), tools, "instance_update", `{"email":{"test_to":"alice@example.com"}}`)
	require.NoError(t, err)
	assert.Equal(t, "alice@example.com", e.tested, "a test send alone changes no setting")
}

func TestInstanceUpdate_ReadsBothSettingsBackWhateverItChanged(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{}, &fakeSSOSettings{}

	got, err := instanceCall(t, l, s, `{}`)
	require.NoError(t, err)
	assert.Equal(t, license.StateNone, got.License.State, "an omitted field changes nothing")

	got, err = instanceCall(t, l, s, `{"license_key":"key-1"}`)
	require.NoError(t, err)
	assert.Equal(t, license.StateActive, got.License.State)
	assert.False(t, got.SSO.Configured, "the sso settings are read back, not skipped")

	got, err = instanceCall(t, l, s, `{"license_key":""}`)
	require.NoError(t, err)
	assert.Equal(t, license.StateNone, got.License.State)
	assert.Empty(t, l.key)
}

func TestInstanceUpdate_LicenseAutoRefreshIsSetAndShown(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{key: "k"}, &fakeSSOSettings{}

	got, err := instanceCall(t, l, s, `{"license_auto_refresh":true}`)
	require.NoError(t, err)
	assert.True(t, got.License.AutoRefresh)
	assert.True(t, l.auto)

	got, err = instanceCall(t, l, s, `{}`)
	require.NoError(t, err)
	assert.True(t, got.License.AutoRefresh, "read back when nothing changes it")
}

func TestInstanceUpdate_SSOFieldsPassThroughAsAPatch(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{key: "k"}, &fakeSSOSettings{}

	got, err := instanceCall(t, l, s, `{"sso":{"display_name":"Acme SSO","only":false}}`)
	require.NoError(t, err)
	assert.True(t, got.SSO.Configured)
	require.Len(t, s.patches, 1)
	assert.Equal(t, "Acme SSO", *s.patches[0].DisplayName)
	assert.False(t, *s.patches[0].Only, "false is a value, not an omission")
	assert.Nil(t, s.patches[0].IssuerURL, "an omitted field is left alone")
	assert.Nil(t, s.patches[0].ClientSecret)

	got, err = instanceCall(t, l, s, `{"sso":{"remove":true,"display_name":"ignored"}}`)
	require.NoError(t, err)
	assert.False(t, got.SSO.Configured)
	assert.Len(t, s.patches, 1, "remove ignores the other fields")
}

func TestInstanceUpdate_SAMLFieldsPassThroughAsAPatch(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{key: "k"}, &fakeSSOSettings{}

	got, err := instanceCall(t, l, s, `{"saml":{"metadata_url":"https://login.example.com/saml","only":false}}`)
	require.NoError(t, err)
	assert.True(t, got.SAML.Configured)
	require.Len(t, s.samlPatches, 1)
	assert.Equal(t, "https://login.example.com/saml", *s.samlPatches[0].MetadataURL)
	assert.False(t, *s.samlPatches[0].Only, "false is a value, not an omission")
	assert.Nil(t, s.samlPatches[0].MetadataXML, "an omitted field is left alone")
	assert.Empty(t, s.patches, "the OIDC settings are not touched")

	got, err = instanceCall(t, l, s, `{"saml":{"remove":true,"display_name":"ignored"}}`)
	require.NoError(t, err)
	assert.False(t, got.SAML.Configured)
	assert.Len(t, s.samlPatches, 1, "remove ignores the other fields")
}

func TestInstanceUpdate_SAMLRotateAndRetireReachTheirUseCases(t *testing.T) {
	t.Parallel()
	s := &fakeSSOSettings{saml: sso.SAMLView{SP: sso.SPValues{Certificate: "old"}}}

	got, err := instanceCall(t, &fakeLicenseKeeper{}, s, `{"saml":{"rotate":true}}`)
	require.NoError(t, err)
	assert.Equal(t, "old", got.SAML.SP.PreviousCertificate)

	got, err = instanceCall(t, &fakeLicenseKeeper{}, s, `{"saml":{"retire":true}}`)
	require.NoError(t, err)
	assert.Empty(t, got.SAML.SP.PreviousCertificate)
	assert.Empty(t, s.samlPatches, "neither is a settings patch")
}

func TestInstanceUpdate_ASettingThatFailsAfterAnotherApplied_SaysWhatWasChanged(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{}, &fakeSSOSettings{err: apperrs.ErrInvalid}

	_, err := instanceCall(t, l, s, `{"license_key":"key-1","sso":{"display_name":"x"}}`)

	var partial *mcptool.PartialError
	require.True(t, errors.As(err, &partial), "%v", err)
	assert.Equal(t, []string{"license_key"}, partial.Applied)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Equal(t, "key-1", l.key, "the key was saved before the provider was refused")

	_, err = instanceCall(t, &fakeLicenseKeeper{}, &fakeSSOSettings{}, `{"license_key":"bad","sso":{"display_name":"x"}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "nothing was changed", "a first step that fails changes nothing")
}

func TestInstanceUpdate_AnUnknownSSOFieldIsRefused(t *testing.T) {
	t.Parallel()
	_, err := instanceCall(t, &fakeLicenseKeeper{}, &fakeSSOSettings{}, `{"sso":{"client_secrt":"typo"}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a mistyped field is never taken for an omitted one")
}

func TestInstanceUpdate_BrandingFieldsReachTheirUseCases(t *testing.T) {
	t.Parallel()
	l, s, b := &fakeLicenseKeeper{}, &fakeSSOSettings{}, &fakeBrandingSettings{}

	got, err := instanceCallWith(t, l, s, b, `{}`)
	require.NoError(t, err)
	assert.Equal(t, "Acme", got.Branding.ProductName, "branding is read back whatever the call changed")
	assert.Empty(t, b.calls)

	_, err = instanceCallWith(t, l, s, b, `{"branding":{"product_name":"Acme Hub","accent":"#2563eb","theme_file":"{}","remove_theme":"light","css":"a{color:red}"}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"update"}, b.calls)
	assert.Equal(t, "Acme Hub", *b.patch.ProductName)
	assert.Equal(t, "#2563eb", *b.patch.Accent)
	assert.Equal(t, "{}", *b.patch.Theme)
	assert.Equal(t, "light", b.patch.RemoveTheme)
	assert.Equal(t, "a{color:red}", *b.patch.CSS)
}

func TestInstanceUpdate_BrandingLogoTravelsAsADataURL(t *testing.T) {
	t.Parallel()
	l, s, b := &fakeLicenseKeeper{}, &fakeSSOSettings{}, &fakeBrandingSettings{}
	png := []byte("\x89PNG\r\n\x1a\nbody")

	_, err := instanceCallWith(t, l, s, b, `{"branding":{"logo":"data:image/png;base64,`+base64.StdEncoding.EncodeToString(png)+`"}}`)
	require.NoError(t, err)
	assert.Equal(t, png, b.logo)
	assert.Equal(t, []string{"set-logo"}, b.calls, "a logo alone saves no other branding")

	_, err = instanceCallWith(t, l, s, b, `{"branding":{"logo":""}}`)
	require.NoError(t, err)
	assert.Equal(t, "remove-logo", b.calls[len(b.calls)-1])

	for _, bad := range []string{`"not a data url"`, `"data:image/png,raw"`, `"data:image/png;base64,@@@"`} {
		_, err = instanceCallWith(t, l, s, b, `{"branding":{"logo":`+bad+`}}`)
		require.ErrorIs(t, err, apperrs.ErrInvalid, bad)
	}

	b.calls = nil
	_, err = instanceCallWith(t, l, s, b, `{"branding":{"clear":true,"product_name":"ignored"}}`)
	require.NoError(t, err)
	assert.Equal(t, []string{"clear"}, b.calls, "clear removes everything and nothing else is applied")
}

func TestInstanceUpdate_ABrandingRefusalAfterAKeyWasSaved_SaysWhatWasChanged(t *testing.T) {
	t.Parallel()
	l := &fakeLicenseKeeper{}
	_, err := instanceCallWith(t, l, &fakeSSOSettings{}, &fakeBrandingSettings{err: apperrs.ErrForbidden}, `{"license_key":"key-1","branding":{"product_name":"x"}}`)
	var partial *mcptool.PartialError
	require.True(t, errors.As(err, &partial), "%v", err)
	assert.Equal(t, []string{"license_key"}, partial.Applied)
	assert.Equal(t, "key-1", l.key)
}

func TestInstanceUpdate_AuditRefusesRetentionAndStreamButRemovesAndReads(t *testing.T) {
	t.Parallel()
	a := &fakeAuditSettings{view: auditlog.View{RetentionDays: 45}}
	s := &fakeSSOSettings{}
	d := instanceSettingsOf{l: &fakeLicenseKeeper{}, s: s, m: s, b: &fakeBrandingSettings{}, a: a, e: fakeEmailSettings{}, k: &fakeBackupSettings{}}

	got, err := instanceCallAll(t, d, `{}`)
	require.NoError(t, err)
	assert.Equal(t, 45, got.Audit.RetentionDays, "the audit settings are read back whatever the call changed")
	assert.Empty(t, a.patches)

	for _, patch := range []string{`{"retention_days":365}`, `{"stream_url":"https://logs.example.com"}`, `{"stream_enabled":false}`, `{"stream_secret":"s3cret"}`} {
		_, err = instanceCallAll(t, d, `{"audit":`+patch+`}`)
		require.ErrorIs(t, err, apperrs.ErrForbidden, patch)
		assert.Contains(t, err.Error(), "change the audit log's retention or stream in the web app", patch)
	}
	assert.Empty(t, a.patches, "a refused patch stores nothing")
	b, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "made-by-the-server", "a secret the server made never reaches the model")

	_, err = instanceCallAll(t, d, `{"audit":{"remove":true,"retention_days":90}}`)
	require.NoError(t, err)
	assert.True(t, a.removed)
	assert.Empty(t, a.patches, "remove ignores the other fields")
}

func TestInstanceUpdate_RetryFailed_SendsTheDeadAgainAloneButNotAfterAPatch(t *testing.T) {
	t.Parallel()
	a := &fakeAuditSettings{view: auditlog.View{Stats: auditlog.Stats{Dead: 3}}}
	s := &fakeSSOSettings{}
	d := instanceSettingsOf{l: &fakeLicenseKeeper{}, s: s, m: s, b: &fakeBrandingSettings{}, a: a, e: fakeEmailSettings{}, k: &fakeBackupSettings{}}

	got, err := instanceCallAll(t, d, `{"audit":{"retry_failed":true}}`)
	require.NoError(t, err)
	assert.Equal(t, 1, a.retried)
	assert.Empty(t, a.patches, "a retry alone saves nothing")
	assert.Zero(t, got.Audit.Dead)

	_, err = instanceCallAll(t, d, `{"audit":{"stream_enabled":true,"retry_failed":true}}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a retry after a patch is refused with the patch")
	assert.Empty(t, a.patches)
	assert.Equal(t, 1, a.retried)
}

// Where backups go is a person's own act (ADR 0309): over MCP a patch is refused, while run_now and remove still work
// alone.
func TestInstanceUpdate_BackupsBlock_RefusesAPatchAndStartsAndRemovesAlone(t *testing.T) {
	t.Parallel()
	k := &fakeBackupSettings{}
	s := &fakeSSOSettings{}
	d := instanceSettingsOf{l: &fakeLicenseKeeper{}, s: s, m: s, b: &fakeBrandingSettings{}, a: &fakeAuditSettings{}, e: fakeEmailSettings{}, k: k}

	got, err := instanceCallAll(t, d, `{}`)
	require.NoError(t, err)
	assert.Equal(t, "acme-backups", got.Backups.Bucket, "the backups are read back whatever the call changed")
	assert.Empty(t, k.patches)

	_, err = instanceCallAll(t, d, `{"backups":{"enabled":false,"keep":14,"secret_access_key":"op://vault/s3/secret","run_now":true}}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Contains(t, err.Error(), "change where backups go in the web app")
	assert.Empty(t, k.patches, "a refused patch stores nothing")
	assert.Zero(t, k.started, "and starts nothing")

	got, err = instanceCallAll(t, d, `{"backups":{"run_now":true}}`)
	require.NoError(t, err)
	assert.Empty(t, k.patches, "run_now alone saves nothing")
	assert.Equal(t, 1, got.Backups.Total, "the answer is read after the backup started")

	_, err = instanceCallAll(t, d, `{"backups":{"remove":true,"keep":3}}`)
	require.NoError(t, err)
	assert.True(t, k.removed)
	assert.Empty(t, k.patches, "remove sends nothing else")

	_, err = instanceCallAll(t, d, `{"backups":{"restore":"nexul-v1.0.0-20260301T020000.db"}}`)
	require.Error(t, err, "a restore is never an update's side effect")
}
