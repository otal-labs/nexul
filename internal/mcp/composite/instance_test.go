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
	"github.com/otal-labs/nexul/internal/deploy"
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
	view sso.View
	saml sso.SAMLView
}

func (f *fakeSSOSettings) View(context.Context) (sso.View, error)         { return f.view, nil }
func (f *fakeSSOSettings) SAMLView(context.Context) (sso.SAMLView, error) { return f.saml, nil }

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

func (f *fakeBackupSettings) Propose(_ context.Context, p backups.Patch) (backups.View, error) {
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
	out, err := call(t, t.Context(), InstanceTools(d.l, d.s, d.m, d.b, d.a, fakeEmailSettings{}, d.k, fakePlayTraces{}, fakeScanSettings{}), "instance_update", args)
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
	tools := InstanceTools(&fakeLicenseKeeper{}, &fakeSSOSettings{}, &fakeSSOSettings{}, &fakeBrandingSettings{}, &fakeAuditSettings{}, e, &fakeBackupSettings{}, fakePlayTraces{}, fakeScanSettings{})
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

// closedEmail is the mail settings to a caller who may not read the instance's connectors.
type closedEmail struct{ fakeEmailSettings }

func (closedEmail) Settings(context.Context) (email.Settings, error) {
	return email.Settings{}, apperrs.ErrForbidden
}

// TestInstanceUpdate_AChangeMadeIsNeverAnsweredAsRefused: the answer reads every setting back, some of which the caller may change
// nothing about nor see.
func TestInstanceUpdate_AChangeMadeIsNeverAnsweredAsRefused(t *testing.T) {
	t.Parallel()
	s := &fakeSSOSettings{}
	tools := InstanceTools(&fakeLicenseKeeper{}, s, s, &fakeBrandingSettings{}, &fakeAuditSettings{}, closedEmail{}, &fakeBackupSettings{}, fakePlayTraces{}, fakeScanSettings{})

	out, err := call(t, t.Context(), tools, "instance_update", `{"license_key":"key-1"}`)

	require.NoError(t, err)
	got, ok := out.(instanceSettings)
	require.True(t, ok)
	assert.Equal(t, license.StateActive, got.License.State)
	assert.Nil(t, got.Email, "left out, not shown as switched off")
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

func TestInstanceUpdate_SingleSignOnIsAPersonsToChange(t *testing.T) {
	t.Parallel()
	for _, args := range []string{
		`{"sso":{"display_name":"Acme SSO"}}`, `{"sso":{"remove":true}}`, `{"sso":{}}`,
		`{"saml":{"metadata_url":"https://login.example.com/saml"}}`, `{"saml":{"remove":true}}`, `{"saml":{"rotate":true}}`, `{"saml":{"retire":true}}`,
	} {
		_, err := instanceCall(t, &fakeLicenseKeeper{key: "k"}, &fakeSSOSettings{}, args)
		require.ErrorIs(t, err, sso.ErrSettingsOnOwnDevice, args)
	}
}

func TestInstanceUpdate_ASettingThatFailsAfterAnotherApplied_SaysWhatWasChanged(t *testing.T) {
	t.Parallel()
	l, s := &fakeLicenseKeeper{}, &fakeSSOSettings{}

	_, err := instanceCall(t, l, s, `{"license_key":"key-1","sso":{"display_name":"x"}}`)

	var partial *mcptool.PartialError
	require.True(t, errors.As(err, &partial), "%v", err)
	assert.Equal(t, []string{"license_key"}, partial.Applied)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Equal(t, "key-1", l.key, "the key was saved before the provider was refused")

	_, err = instanceCall(t, &fakeLicenseKeeper{}, &fakeSSOSettings{}, `{"license_key":"bad","sso":{"display_name":"x"}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "nothing was changed", "a first step that fails changes nothing")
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

	b.calls = nil
	got, err := instanceCallWith(t, l, s, b, `{"branding":{"clear":false}}`)
	require.NoError(t, err)
	assert.Empty(t, b.calls)
	assert.Equal(t, "Acme", got.Branding.ProductName, "a block that asks for nothing still answers what is saved")

	b.calls, b.err = nil, apperrs.ErrForbidden
	_, err = instanceCallWith(t, l, s, b, `{"branding":{"product_name":"Acme","logo":""}}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Equal(t, []string{"update"}, b.calls, "a refused name leaves the logo sent with it alone")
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

	for _, nothing := range []string{`{}`, `{"remove":false}`, `{"retry_failed":false}`} {
		got, err = instanceCallAll(t, d, `{"audit":`+nothing+`}`)
		require.NoError(t, err)
		assert.Equal(t, 3, got.Audit.Dead, nothing)
	}
	assert.Equal(t, 1, a.retried, "a block that asks for nothing sends nothing")

	_, err = instanceCallAll(t, d, `{"audit":{"stream_enabled":true,"retry_failed":true}}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a retry after a patch is refused with the patch")
	assert.Empty(t, a.patches)
	assert.Equal(t, 1, a.retried)
}

// Where backups go is a person's own act (ADR 0309): over MCP a patch is only proposed (ADR 0607), while run_now and
// remove still work alone.
func TestInstanceUpdate_BackupsBlock_ProposesAPatchAndStartsAndRemovesAlone(t *testing.T) {
	t.Parallel()
	k := &fakeBackupSettings{}
	s := &fakeSSOSettings{}
	d := instanceSettingsOf{l: &fakeLicenseKeeper{}, s: s, m: s, b: &fakeBrandingSettings{}, a: &fakeAuditSettings{}, e: fakeEmailSettings{}, k: k}

	got, err := instanceCallAll(t, d, `{}`)
	require.NoError(t, err)
	assert.Equal(t, "acme-backups", got.Backups.Bucket, "the backups are read back whatever the call changed")
	assert.Empty(t, k.patches)

	_, err = instanceCallAll(t, d, `{"backups":{"enabled":false,"keep":14,"secret_access_key":"op://vault/s3/secret","run_now":true}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "run_now goes to the bucket saved now")
	assert.Empty(t, k.patches, "a refused call proposes nothing")
	assert.Zero(t, k.started, "and starts nothing")

	_, err = instanceCallAll(t, d, `{"backups":{"secret_access_key":"examplekey","run_now":true}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "never the key", "the key is the mistake to hear about first")
	assert.Zero(t, k.started)

	for _, args := range []string{`{"backups":{"secret_access_key":["examplekey"]}}`, `{"backups":"{\"secret_access_key\":\"examplekey\"}"}`} {
		_, err = instanceCallAll(t, d, args)
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.NotContains(t, err.Error(), "examplekey", args)
		assert.Contains(t, err.Error(), "backups", "it still says where the mistake is")
	}

	_, err = instanceCallAll(t, d, `{"backups":{"enabled":false,"keep":14,"secret_access_key":"op://vault/s3/secret"}}`)
	require.NoError(t, err)
	off, keep, ref := false, 14, "op://vault/s3/secret"
	assert.Equal(t, []backups.Patch{{Enabled: &off, Keep: &keep, SecretAccessKey: &ref}}, k.patches)
	assert.Zero(t, k.started)
	k.patches = nil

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

type fakeScanSettings struct{}

func (fakeScanSettings) ScanSwitch(context.Context) (deploy.ScanSwitch, error) {
	return deploy.ScanSwitch{}, nil
}

func (fakeScanSettings) SetScanSwitch(_ context.Context, on bool) (deploy.ScanSwitch, error) {
	return deploy.ScanSwitch{Enabled: on}, nil
}
