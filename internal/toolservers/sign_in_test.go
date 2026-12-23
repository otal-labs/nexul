package toolservers

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// pending is a sign-in whose person comes back to grant and offers, or err.
type pending struct {
	url       string
	grant     Grant
	offers    []Offer
	err       error
	cancelled int
}

func (p *pending) URL() string { return p.url }
func (p *pending) Finish(context.Context, SignInBack) (Grant, []Offer, error) {
	return p.grant, p.offers, p.err
}
func (p *pending) Cancel() { p.cancelled++ }

func toSignIn(t *testing.T, change ...func(*Server)) *Server {
	t.Helper()
	return ready(t, "s-1", "linear", append([]func(*Server){func(s *Server) { s.SignIn = &SignIn{ClientID: "nexul", Issuer: "https://auth.example.com"} }}, change...)...)
}

func TestStartSignIn_RefusesWhatCannotBringItsPersonBack(t *testing.T) {
	t.Parallel()
	page := func(url string) func(*fixture) {
		return func(f *fixture) {
			f.far.signIn = func(SignIn) (PendingSignIn, error) { return &pending{url: url}, nil }
		}
	}
	for name, tc := range map[string]struct {
		set  func(*fixture)
		want error
		says string
	}{
		"a server with a key": {func(f *fixture) { f.repo.servers["s-1"].SignIn = nil }, apperrs.ErrInvalid, "has a key"},
		"no address": {func(f *fixture) { f.instanceURL = func(context.Context) (string, error) { return "", nil } },
			apperrs.ErrInvalid, "set the instance's address first"},
		"an address that cannot be read": {func(f *fixture) { f.instanceURL = func(context.Context) (string, error) { return "", errStore } }, errStore, ""},
		"a busy instance":                {func(f *fixture) { f.inAll = maxInAll }, apperrs.ErrConflict, "too many calls"},
		"a server that is away": {func(f *fixture) {
			f.far.signIn = func(SignIn) (PendingSignIn, error) { return nil, &Failure{Why: "did not answer in time"} }
		}, apperrs.ErrInvalid, "linear did not answer in time"},
		"a page without a state":  {page("https://auth.example.com/"), apperrs.ErrInvalid, "cannot open"},
		"a page that is a script": {page("javascript:alert(1)?state=st-1"), apperrs.ErrInvalid, "cannot open"},
		"a page of another kind":  {page("file://host/etc/passwd?state=st-1"), apperrs.ErrInvalid, "cannot open"},
		"a page that is no url":   {page("https://auth.example.com/%zz?state=st-1"), apperrs.ErrInvalid, "cannot open"},
	} {
		f := newFixture(t, toSignIn(t))
		tc.set(f)
		_, err := f.StartSignIn(as(t, "u-alice"), "s-1", "")
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorContains(t, err, tc.says, name)
		assert.Empty(t, f.signIns, name)
	}
}

// TestStartSignIn_ATypedSecretGoesToAnotherIssuerOnlyOnceAgreed: a server that names a new authorization server is
// told to the person, who says whether the secret may go there.
func TestStartSignIn_ATypedSecretGoesToAnotherIssuerOnlyOnceAgreed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, toSignIn(t))
	const moved = "https://login.example.org"
	f.far.signIn = func(app SignIn) (PendingSignIn, error) {
		if app.Issuer != moved {
			return nil, &Failure{Why: "moved", MovedTo: moved}
		}
		return &pending{url: moved + "/?state=st-1"}, nil
	}
	start, err := f.StartSignIn(as(t, "u-alice"), "s-1", "")
	require.NoError(t, err)
	assert.Equal(t, SignInStart{MovedFrom: "https://auth.example.com", MovedTo: moved}, start)
	assert.Empty(t, f.signIns)
	start, err = f.StartSignIn(as(t, "u-alice"), "s-1", moved)
	require.NoError(t, err)
	assert.Equal(t, SignInStart{URL: moved + "/?state=st-1"}, start)
	assert.Equal(t, "https://auth.example.com", f.repo.servers["s-1"].SignIn.Issuer, "kept once the sign-in is finished")
}

func TestFinishSignIn_RefusesAndKeepsNothing(t *testing.T) {
	t.Parallel()
	good := Grant{ClientID: "nexul", Access: "finish-test-access-1", Refresh: "finish-test-refresh-1"}
	for name, tc := range map[string]struct {
		person  string
		back    SignInBack
		set     func(*fixture, *pending)
		want    error
		says    string
		revoked bool
	}{
		"a state nobody started":     {"u-alice", SignInBack{State: "st-9", Code: "c"}, nil, apperrs.ErrConflict, "start it again", false},
		"someone else's":             {"u-bob", SignInBack{State: "st-1", Code: "c"}, nil, apperrs.ErrForbidden, "someone else started", false},
		"a person let out":           {"u-alice", SignInBack{State: "st-1", Error: "access_denied"}, nil, apperrs.ErrConflict, "did not let you in", false},
		"no code":                    {"u-alice", SignInBack{State: "st-1"}, nil, apperrs.ErrConflict, "did not let you in", false},
		"a right lost meanwhile":     {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(f *fixture, _ *pending) { f.gate.lacks[permissions.PlaysServers] = apperrs.ErrForbidden }, apperrs.ErrForbidden, "", false},
		"a code the server refuses":  {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(_ *fixture, p *pending) { p.err = &Failure{Why: "refused the code"} }, apperrs.ErrConflict, "refused the code", false},
		"no token":                   {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(_ *fixture, p *pending) { p.grant.Access = "" }, apperrs.ErrConflict, "cannot keep", false},
		"a token of two lines":       {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(_ *fixture, p *pending) { p.grant.Refresh = "a\nb" }, apperrs.ErrConflict, "cannot keep", false},
		"an account with no tools":   {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(_ *fixture, p *pending) { p.offers = nil }, apperrs.ErrConflict, "lists no tools", true},
		"a row that is not written":  {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(f *fixture, _ *pending) { f.repo.fail["Update"] = errStore }, errStore, "", true},
		"a server turned to a key":   {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(f *fixture, _ *pending) { f.repo.servers["s-1"].SignIn = nil }, apperrs.ErrInvalid, "not a sign-in", true},
		"a server removed meanwhile": {"u-alice", SignInBack{State: "st-1", Code: "c"}, func(f *fixture, _ *pending) { delete(f.repo.servers, "s-1") }, apperrs.ErrNotFound, "", false},
	} {
		f := newFixture(t, toSignIn(t))
		p := &pending{url: "https://auth.example.com/?state=st-1", grant: good, offers: []Offer{offer("find", "Finds.")}}
		f.far.signIn = func(SignIn) (PendingSignIn, error) { return p, nil }
		_, err := f.StartSignIn(as(t, "u-alice"), "s-1", "")
		require.NoError(t, err, name)
		if tc.set != nil {
			tc.set(f, p)
		}
		_, err = f.FinishSignIn(as(t, tc.person), tc.back)
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorContains(t, err, tc.says, name)
		assert.NotContains(t, err.Error(), good.Access, name)
		if srv := f.repo.servers["s-1"]; srv != nil && srv.SignIn != nil {
			assert.Nil(t, srv.SignIn.Grant, name)
		}
		assert.Equal(t, tc.revoked, len(f.far.revoked) == 1, "%s: a grant nobody keeps is ended", name)
		assert.Empty(t, f.repo.events, name)
		if tc.back.State == "st-1" {
			_, err = f.FinishSignIn(as(t, "u-alice"), SignInBack{State: "st-1", Code: "c"})
			require.ErrorIs(t, err, apperrs.ErrConflict, "%s: a state works once", name)
			assert.Equal(t, 1, p.cancelled, name)
		}
	}
}

func TestFinishSignIn_TakesTheEarlierOnesPlace(t *testing.T) {
	t.Parallel()
	for before, revoked := range map[string][]string{"nexul": nil, "another-app": {"replace-test-before"}} {
		f := newFixture(t, toSignIn(t, signedIn(Grant{ClientID: before, Access: "replace-test-before"})))
		first := &pending{url: "https://auth.example.com/?state=st-1"}
		second := &pending{url: "https://auth.example.com/?state=st-2", grant: Grant{ClientID: "nexul", Access: "replace-test-after", Issuer: "https://login.example.org"},
			offers: []Offer{offer("find", "Finds."), offer("wipe", "New.")}}
		for _, p := range []*pending{first, second} {
			f.far.signIn = func(SignIn) (PendingSignIn, error) { return p, nil }
			_, err := f.StartSignIn(as(t, "u-bob"), "s-1", "")
			require.NoError(t, err)
		}
		assert.Equal(t, 1, first.cancelled, "starting again gives up the earlier one")
		v, err := f.FinishSignIn(as(t, "u-bob"), SignInBack{State: "st-2", Code: "c"})
		require.NoError(t, err)
		assert.Equal(t, "u-bob", v.SignedInBy)
		assert.Equal(t, 1, v.ToolsOn, "a tool a person read stays on")
		assert.Equal(t, 1, v.ToReview)
		assert.Equal(t, "https://login.example.org", f.repo.servers["s-1"].SignIn.Issuer)
		assert.Equal(t, revoked, f.far.revoked, "ending one token of the same app could end the new one too")
	}
}

func TestCallTool_ASignInIsRenewedOnceForEveryCaller(t *testing.T) {
	t.Parallel()
	f := newFixture(t, toSignIn(t, signedIn(Grant{Access: "renew-test-access-1", Refresh: "renew-test-refresh-1", Expires: noon.Add(30 * time.Second)})))
	f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
	f.far.refresh = func(Grant) (Grant, error) {
		return Grant{Access: "renew-test-access-2", Refresh: "renew-test-refresh-2", Expires: noon.Add(time.Hour)}, nil
	}
	var wg sync.WaitGroup
	for range maxAtOnce {
		wg.Go(func() {
			_, _, err := f.CallTool(t.Context(), "run", "outside_linear_find", nil)
			assert.NoError(t, err)
		})
	}
	wg.Wait()
	assert.Equal(t, 1, f.far.refreshed, "a second refresh with a spent token ends the sign-in at some servers")
	for _, d := range f.far.dialled {
		assert.Equal(t, "Bearer renew-test-access-2", d.Value)
	}
	assert.Equal(t, "renew-test-refresh-2", f.repo.servers["s-1"].SignIn.Grant.Refresh)
}

func TestCallTool_ATokenRefusedBeforeItsTimeIsRenewedOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, toSignIn(t, signedIn(Grant{Access: "refused-test-access-1", Refresh: "refused-test-refresh-1"})))
	f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
	f.far.refresh = func(Grant) (Grant, error) {
		return Grant{Access: "refused-test-access-2", Refresh: "refused-test-refresh-2"}, nil
	}
	call := func() error {
		_, _, err := f.CallTool(t.Context(), "run", "outside_linear_find", nil)
		return err
	}
	f.far.dialErr = func(d Target) error {
		if strings.HasSuffix(d.Value, "-1") {
			return &Failure{Why: "refused the sign-in", Unauthorized: true}
		}
		return nil
	}
	require.NoError(t, call())
	assert.Equal(t, 1, f.far.refreshed)

	f.far.dialErr = func(Target) error { return &Failure{Why: "refused the sign-in", Unauthorized: true} }
	for range 3 {
		require.ErrorContains(t, call(), "refuses the sign-in it just renewed")
	}
	assert.Equal(t, 1, f.far.refreshed, "a server that refuses every token is not asked for more")
}

func TestCallTool_ASignInThatCannotBeRenewed(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		grant   Grant
		refresh func(Grant) (Grant, error)
		update  error
		says    string
		kept    bool
		revoked []string
	}{
		"ends when the server ended it": {Grant{Access: "a-1", Refresh: "r-1"}, func(Grant) (Grant, error) {
			return Grant{}, &Failure{Why: "ended the sign-in", SignedOut: true}
		}, nil, "ended the sign-in", false, nil},
		"ends with nothing to renew it with": {Grant{Access: "a-1"}, nil, nil, "sign in again", false, nil},
		"stays when the server is away": {Grant{Access: "a-1", Refresh: "r-1"}, func(Grant) (Grant, error) {
			return Grant{}, &Failure{Why: "did not answer in time"}
		}, nil, "did not answer in time", true, nil},
		"stays on a token no header carries": {Grant{Access: "a-1", Refresh: "r-1"}, func(Grant) (Grant, error) {
			return Grant{Access: "a\nb"}, nil
		}, nil, "cannot keep", true, nil},
		"ends the new one when it is not written": {Grant{Access: "a-1", Refresh: "r-1"}, func(Grant) (Grant, error) {
			return Grant{Access: "a-2"}, nil
		}, errStore, "disk full", true, []string{"a-2"}},
	} {
		tc.grant.Expires = noon
		f := newFixture(t, toSignIn(t, signedIn(tc.grant)))
		f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
		f.far.refresh, f.repo.fail["Update"] = tc.refresh, tc.update
		_, _, err := f.CallTool(t.Context(), "run", "outside_linear_find", nil)
		require.ErrorContains(t, err, tc.says, name)
		assert.Empty(t, f.far.dialled, name)
		assert.Equal(t, tc.kept, f.repo.servers["s-1"].SignIn.Grant != nil, name)
		assert.Equal(t, tc.revoked, f.far.revoked, name)
		if !tc.kept {
			assert.Contains(t, f.repo.servers["s-1"].LastError, tc.says, name)
			assert.Len(t, f.repo.events, 1, "%s: the open page says to sign in again", name)
		}
	}
}

// TestGrant_ReadsTheRowAgainUnderItsTurn: what a caller saw before it waited may be gone by its turn.
func TestGrant_ReadsTheRowAgainUnderItsTurn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, toSignIn(t), ready(t, "s-2", "sentry"))
	var failed *Failure
	_, err := f.grant(t.Context(), "s-2", "")
	require.ErrorAs(t, err, &failed)
	_, err = f.grant(t.Context(), "s-1", "")
	require.ErrorAs(t, err, &failed)
	assert.Equal(t, "needs a person to sign in", failed.Why)
	_, err = f.grant(t.Context(), "s-gone", "")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	release, err := f.hold(t.Context(), "s-1")
	require.NoError(t, err)
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = f.grant(gone, "s-1", "")
	require.True(t, errors.As(err, &failed))
	assert.Equal(t, "did not answer in time", failed.Why)
	release()
}
