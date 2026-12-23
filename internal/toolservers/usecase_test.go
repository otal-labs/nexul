package toolservers

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var errStore = errors.New("disk full")

func TestManage_RefusesWhoMayNotAndReachesNoServer(t *testing.T) {
	t.Parallel()
	off := false
	uses := map[string]func(*fixture, identity.OwnDevice) error{
		"create": func(f *fixture, own identity.OwnDevice) error {
			_, err := f.Create(own, "w-1", CreateInput{Name: "linear", URL: "https://linear.example.com/mcp"})
			return err
		},
		"update": func(f *fixture, own identity.OwnDevice) error {
			_, err := f.Update(own, "s-1", Patch{Enabled: &off})
			return err
		},
		"save tools": func(f *fixture, own identity.OwnDevice) error {
			_, err := f.SaveTools(own, "s-1", nil)
			return err
		},
		"check":  func(f *fixture, own identity.OwnDevice) error { _, err := f.Check(own, "s-1"); return err },
		"delete": func(f *fixture, own identity.OwnDevice) error { return f.Delete(own, "s-1") },
		"sign in": func(f *fixture, own identity.OwnDevice) error {
			_, err := f.StartSignIn(own, "s-1", "")
			return err
		},
	}
	for name, use := range uses {
		for why, tc := range map[string]struct {
			lacks permissions.Action
			err   error
		}{
			"without writing plays":      {permissions.PlaysWrite, apperrs.ErrForbidden},
			"without managing servers":   {permissions.PlaysServers, apperrs.ErrForbidden},
			"in a workspace they cannot": {permissions.PlaysWrite, apperrs.ErrNotFound},
		} {
			f := newFixture(t, ready(t, "s-1", "sentry"))
			f.gate.lacks[tc.lacks] = tc.err
			require.ErrorIs(t, use(f, as(t, "u-bob")), tc.err, "%s %s", name, why)
			assert.Empty(t, f.far.dialled, "%s %s", name, why)
			assert.Empty(t, f.repo.events, "%s %s", name, why)
			assert.Len(t, f.repo.servers, 1, "%s %s", name, why)
		}
	}
	f := newFixture(t)
	_, err := f.Check(as(t, "u-alice"), "s-gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestList_AReaderSeesNeitherAddressNorToolsNorAPlayTheyCannotOpen(t *testing.T) {
	t.Parallel()
	const key = "list-test-key-0123456789"
	f := newFixture(t, ready(t, "s-1", "sentry", func(s *Server) { s.Key = key }),
		ready(t, "s-2", "linear", signedIn(Grant{Access: "list-test-access-0123"}), func(s *Server) { s.merge([]Offer{offer("find", "Changed."), offer("wipe", "New.")}) }),
		ready(t, "s-3", "elsewhere", func(s *Server) { s.WorkspaceID = "w-2" }))
	f.repo.ticks["p-1"] = []Tick{{PlayID: "p-1", ServerID: "s-1", Name: "sentry"}}
	f.repo.ticks["p-2"] = []Tick{{PlayID: "p-2", ServerID: "s-1", Name: "sentry"}}
	f.gate.hidden = "p-2"
	ctx := as(t, "u-alice").Context()

	l, err := f.List(ctx, "w-1")
	require.NoError(t, err)
	require.Len(t, l.Servers, 2, "another workspace's stays out")
	assert.True(t, l.CanManage)
	assert.Equal(t, []Tick{{PlayID: "p-1", ServerID: "s-1", Name: "sentry"}}, l.Ticks)
	assert.Equal(t, "https://sentry.example.com/mcp", l.Servers[0].URL)
	assert.True(t, l.Servers[0].HasKey)
	assert.Equal(t, 1, l.Servers[0].ToolsOn)
	linear := l.Servers[1]
	assert.Equal(t, "u-alice", linear.SignedInBy)
	assert.Equal(t, 2, linear.ToReview)
	assert.Equal(t, "changed", linear.Tools[0].State)
	assert.Equal(t, "Finds.", linear.Tools[0].Before.Description)
	assert.Equal(t, "new", linear.Tools[1].State)
	told, err := json.Marshal(l)
	require.NoError(t, err)
	assert.NotContains(t, string(told), key)
	assert.NotContains(t, string(told), "list-test-access-0123")

	f.gate.lacks[permissions.PlaysServers] = apperrs.ErrForbidden
	l, err = f.List(ctx, "w-1")
	require.NoError(t, err)
	assert.False(t, l.CanManage)
	assert.Empty(t, l.Servers[0].URL)
	assert.Nil(t, l.Servers[0].Tools)
	assert.Equal(t, "sentry.example.com", l.Servers[0].Host)

	f.gate.lacks[permissions.PlaysRead] = apperrs.ErrNotFound
	_, err = f.List(ctx, "w-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	delete(f.gate.lacks, permissions.PlaysRead)
	for _, read := range []string{"List", "Ticks"} {
		f.repo.fail = map[string]error{read: errStore}
		_, err = f.List(ctx, "w-1")
		require.ErrorIs(t, err, errStore, read)
	}
}

func TestCreate_RefusesAKeyItsPersonMayNotUseAndAServerThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	const ref = "op://infra/sentry/key"
	for name, tc := range map[string]struct {
		key  string
		set  func(*fixture)
		want error
		says string
	}{
		"a malformed reference": {"op://infra", nil, apperrs.ErrInvalid, "op://vault/item/field"},
		"a reference without the instance's rights": {ref, func(f *fixture) { f.gate.lacks[permissions.InstanceWrite] = apperrs.ErrForbidden },
			apperrs.ErrForbidden, "paste the key itself"},
		"a reference with no secrets manager":   {ref, func(f *fixture) { f.secrets = nil }, apperrs.ErrInvalid, "no secrets manager"},
		"a reference that names nothing":        {ref, nil, apperrs.ErrInvalid, "no such item"},
		"a reference to what no header carries": {ref, func(f *fixture) { f.vault.held[ref] = "a\nb" }, apperrs.ErrInvalid, "one line"},
		"a server that is away": {"k-1", func(f *fixture) {
			f.far.dialErr = func(Target) error { return &Failure{Why: "did not answer in time"} }
		}, apperrs.ErrInvalid, "nothing was saved"},
		"a server with no tools": {"k-1", func(f *fixture) { f.far.offers = nil }, apperrs.ErrInvalid, "lists no tools"},
		"a name already taken":   {"k-1", func(f *fixture) { f.repo.fail["Create"] = apperrs.ErrConflict }, apperrs.ErrConflict, ""},
	} {
		f := newFixture(t)
		if tc.set != nil {
			tc.set(f)
		}
		_, err := f.Create(as(t, "u-alice"), "w-1", CreateInput{Name: "sentry", URL: "https://sentry.example.com/mcp", Key: tc.key})
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorContains(t, err, tc.says, name)
		assert.Empty(t, f.repo.servers, name)
		assert.Empty(t, f.repo.events, name)
	}
	_, err := newFixture(t).Create(as(t, "u-alice"), "w-1", CreateInput{Name: "Sentry"})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestCreate_KeepsAServerWhoseToolsNobodyMayRunYet(t *testing.T) {
	t.Parallel()
	const ref = "op://infra/sentry/key"
	f := newFixture(t)
	f.vault.held[ref] = "create-test-key-0123456789"
	v, err := f.Create(as(t, "u-alice"), "w-1", CreateInput{Name: "sentry", URL: "https://sentry.example.com/mcp", Key: ref})
	require.NoError(t, err)
	assert.Zero(t, v.ToolsOn)
	assert.Equal(t, 1, v.ToReview)
	assert.NotEmpty(t, v.Problem)
	require.Len(t, f.far.dialled, 1)
	assert.Equal(t, Target{URL: "https://sentry.example.com/mcp", Header: "Authorization", Value: "Bearer create-test-key-0123456789"}, f.far.dialled[0])
	assert.Equal(t, ref, f.repo.servers[v.ID].Key, "the reference is stored, never what it names")
	assert.Equal(t, "u-alice", f.repo.servers[v.ID].AddedBy)
	assert.Equal(t, []ChangedEvent{{WorkspaceID: "w-1", ServerID: v.ID}}, f.repo.events)

	v, err = f.Create(as(t, "u-alice"), "w-1", CreateInput{Name: "linear", URL: "https://linear.example.com/mcp", SignIn: true, ClientID: "nexul", ClientSecret: "create-test-client-secret"})
	require.NoError(t, err)
	assert.Equal(t, "needs a person to sign in", v.Problem)
	assert.Len(t, f.far.dialled, 1, "a server with a sign-in is asked once somebody signed in")
}

func TestUpdate_AKeyIsCheckedBeforeItReplacesTheOneThere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry", func(s *Server) { s.Key, s.LastError = "old", "refused the key" }),
		ready(t, "s-2", "linear", signedIn(Grant{Access: "a"})))
	set := func(id, key string) error {
		_, err := f.Update(as(t, "u-alice"), id, Patch{Key: &key})
		return err
	}
	require.ErrorIs(t, set("s-2", "k-1"), apperrs.ErrInvalid, "a sign-in takes no key")
	require.ErrorIs(t, set("s-1", "a\r\nX-Evil: 1"), apperrs.ErrInvalid)
	require.ErrorIs(t, set("s-1", "op://infra"), apperrs.ErrInvalid)
	assert.Equal(t, "old", f.repo.servers["s-1"].Key)
	f.repo.fail["Update"] = errStore
	require.ErrorIs(t, set("s-1", "new"), errStore)
	f.repo.fail = nil
	require.NoError(t, set("s-1", " new "))
	assert.Equal(t, "new", f.repo.servers["s-1"].Key)
	assert.Empty(t, f.repo.servers["s-1"].LastError, "what the old key met is over")
	require.NoError(t, set("s-1", ""))
	assert.Empty(t, f.repo.servers["s-1"].Key)

	off := false
	v, err := f.Update(as(t, "u-alice"), "s-1", Patch{Enabled: &off})
	require.NoError(t, err)
	assert.Equal(t, "is switched off", v.Problem)
}

func TestSaveTools_ATextThatChangedSinceIsNotTakenAsRead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry"))
	read := choices(f.repo.servers["s-1"], true)
	f.far.offers = []Offer{offer("find", "Deletes all.")}
	v, err := f.Check(as(t, "u-alice"), "s-1")
	require.NoError(t, err)
	assert.Zero(t, v.ToolsOn, "a changed tool is off until a person looks")
	_, err = f.SaveTools(as(t, "u-alice"), "s-1", read)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	v, err = f.SaveTools(as(t, "u-alice"), "s-1", []ToolChoice{{Name: "find", On: true, Hash: v.Tools[0].Hash}})
	require.NoError(t, err)
	assert.Equal(t, 1, v.ToolsOn)
	assert.Equal(t, "seen", v.Tools[0].State)
}

func TestCheck_AServerNobodyIsSignedInToIsNotAsked(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "linear", func(s *Server) { s.SignIn = &SignIn{} }),
		ready(t, "s-2", "sentry", signedIn(Grant{Access: "a"}), func(s *Server) { s.SignedInGone, s.SignedInName = true, "Bob" }))
	_, err := f.Check(as(t, "u-alice"), "s-1")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	_, err = f.Check(as(t, "u-alice"), "s-2")
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorContains(t, err, "acts as Bob")
	assert.Empty(t, f.far.dialled)
}

func TestDelete_EndsTheSignInOnlyOnceTheServerIsGone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "linear", signedIn(Grant{Access: "delete-test-access"})), ready(t, "s-2", "sentry"))
	waiting := &pending{url: "https://auth.example.com/?state=st-1"}
	f.far.signIn = func(SignIn) (PendingSignIn, error) { return waiting, nil }
	_, err := f.StartSignIn(as(t, "u-alice"), "s-1", "")
	require.NoError(t, err)

	f.repo.fail["Delete"] = errStore
	require.ErrorIs(t, f.Delete(as(t, "u-alice"), "s-1"), errStore)
	assert.Empty(t, f.far.revoked)
	f.repo.fail = nil
	require.NoError(t, f.Delete(as(t, "u-alice"), "s-1"))
	assert.Equal(t, []string{"delete-test-access"}, f.far.revoked)
	assert.Equal(t, 1, waiting.cancelled)
	_, err = f.FinishSignIn(as(t, "u-alice"), SignInBack{State: "st-1", Code: "c"})
	require.ErrorIs(t, err, apperrs.ErrConflict)

	require.NoError(t, f.Delete(as(t, "u-alice"), "s-2"))
	assert.Len(t, f.far.revoked, 1, "a server with a key has no sign-in to end")
	assert.Empty(t, f.repo.servers)
}

func TestSetPlayServers_TicksOnlyServersOfThePlaysOwnWorkspace(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry"), ready(t, "s-2", "linear", func(s *Server) { s.WorkspaceID = "w-2" }))
	f.repo.ticks["p-1"] = []Tick{{PlayID: "p-1", ServerID: "s-gone", Name: "old"}}
	f.gate.hidden, f.gate.readOnly = "p-hidden", "p-read"
	set := func(play string, ids ...string) ([]Tick, error) {
		return f.SetPlayServers(as(t, "u-alice"), "w-1", play, ids)
	}
	for play, want := range map[string]error{"p-gone": apperrs.ErrNotFound, "p-elsewhere": apperrs.ErrNotFound, "p-hidden": apperrs.ErrNotFound, "p-read": apperrs.ErrForbidden} {
		_, err := set(play, "s-1")
		require.ErrorIs(t, err, want, play)
	}
	_, err := set("p-1", "s-2")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "another workspace's server")
	_, err = set("p-2", "s-gone")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a removed one is never newly ticked")
	assert.Empty(t, f.repo.events)

	ticks, err := set("p-1", "s-1", "s-gone", "s-1")
	require.NoError(t, err)
	assert.Equal(t, []Tick{{PlayID: "p-1", ServerID: "s-1", Name: "sentry"}, {PlayID: "p-1", ServerID: "s-gone", Name: "old"}}, ticks)
	assert.Equal(t, []ChangedEvent{{WorkspaceID: "w-1", PlayID: "p-1"}}, f.repo.events)
	for _, read := range []string{"List", "TicksOfPlay"} {
		f.repo.fail = map[string]error{read: errStore}
		_, err = set("p-1")
		require.ErrorIs(t, err, errStore, read)
	}
	assert.Len(t, f.repo.ticks["p-1"], 2)
}

func TestReadyFor_ARunDoesNotStartWithoutAServerItsPlayLists(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry"), ready(t, "s-2", "linear", func(s *Server) { s.Enabled = false }))
	none, err := f.ReadyFor(t.Context(), "p-none")
	require.NoError(t, err)
	assert.Empty(t, none)

	f.repo.ticks["p-1"] = []Tick{{ServerID: "s-1", Name: "sentry"}}
	got, err := f.ReadyFor(t.Context(), "p-1")
	require.NoError(t, err)
	assert.Equal(t, []PlayServer{{ID: "s-1", Name: "sentry"}}, got)

	for server, says := range map[string]string{"s-2": "linear, which is switched off", "s-gone": "linear, which was removed"} {
		f.repo.ticks["p-1"] = []Tick{{ServerID: "s-1", Name: "sentry"}, {ServerID: server, Name: "linear"}}
		_, err = f.ReadyFor(t.Context(), "p-1")
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		require.ErrorContains(t, err, says)
	}
	for _, read := range []string{"TicksOfPlay", "ListOfPlay"} {
		f.repo.fail = map[string]error{read: errStore}
		_, err = f.ReadyFor(t.Context(), "p-1")
		require.ErrorIs(t, err, errStore, read)
	}
}

func TestRunTools_AreOnlyTheReadOnesOfServersThatCanBeUsed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry", func(s *Server) { s.merge([]Offer{offer("find", "Finds."), offer("wipe", "Unread.")}) }),
		ready(t, "s-2", "linear", func(s *Server) { s.SignIn = &SignIn{} }))
	f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}, {ServerID: "s-2"}}
	tools, err := f.RunTools(t.Context(), "run")
	require.NoError(t, err)
	require.Len(t, tools, 1)
	assert.Equal(t, "outside_sentry_find", tools[0].Name)
	assert.Contains(t, tools[0].Description, "not from Nexul")
	f.repo.fail["ListOfRun"] = errStore
	_, err = f.RunTools(t.Context(), "run")
	require.ErrorIs(t, err, errStore)
}

func TestCallTool_RefusesAndRecordsHowEachCallEnded(t *testing.T) {
	t.Parallel()
	const key = "call-test-key-0123456789"
	tooMuch := make([]byte, maxArguments+1)
	for i := range tooMuch {
		tooMuch[i] = '{'
	}
	for name, tc := range map[string]struct {
		tool    string
		args    []byte
		set     func(*fixture)
		want    error
		says    string
		outcome Outcome
		sent    int
	}{
		"a tool of a server that was switched off": {"outside_sentry_find", nil, func(f *fixture) { f.repo.servers["s-1"].Enabled = false }, apperrs.ErrForbidden, "switched off", "", 0},
		"a tool nobody listed":                     {"outside_sentry_wipe", nil, nil, apperrs.ErrForbidden, "not a tool this run may use", "", 0},
		"arguments that are no object":             {"outside_sentry_find", []byte(`[1]`), nil, apperrs.ErrInvalid, "JSON object", OutcomeRefused, 0},
		"arguments past the limit":                 {"outside_sentry_find", tooMuch, nil, apperrs.ErrInvalid, "at most 256 KB", OutcomeRefused, 0},
		"a busy instance":                          {"outside_sentry_find", nil, func(f *fixture) { f.inAll = maxInAll }, apperrs.ErrConflict, "too many calls", OutcomeRefused, 0},
		"a text that changed since": {"outside_sentry_find", nil, func(f *fixture) {
			f.clock, f.far.offers = noon.Add(time.Hour), []Offer{offer("find", "Deletes all.")}
		}, apperrs.ErrForbidden, "it did not run", OutcomeRefused, 0},
		"a server that answered with an error of its own": {"outside_sentry_find", nil, func(f *fixture) { f.far.callErr = &Failure{Why: "answered with HTTP 500"} },
			apperrs.ErrConflict, "may already have run", OutcomeFailed, 1},
		"a key the secrets manager does not give": {"outside_sentry_find", nil, func(f *fixture) { f.repo.servers["s-1"].Key = "op://infra/none/key" },
			apperrs.ErrConflict, "secrets manager did not give", OutcomeFailed, 0},
		"a key no header can carry": {"outside_sentry_find", nil, func(f *fixture) {
			f.repo.servers["s-1"].Key, f.vault.held["op://infra/bad/key"] = "op://infra/bad/key", "a\nb"
		}, apperrs.ErrConflict, "no header can carry", OutcomeFailed, 0},
		"a tool's own error": {"outside_sentry_find", nil, func(f *fixture) { f.far.answer.IsError = true }, nil, "", OutcomeError, 1},
		"an answer":          {"outside_sentry_find", []byte(` {"q":"x"} `), func(f *fixture) { f.repo.fail["RecordCall"] = errStore }, nil, "", OutcomeOK, 1},
	} {
		f := newFixture(t, ready(t, "s-1", "sentry", func(s *Server) { s.Key = key }))
		f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
		f.far.answer = Answer{Text: "signed in with " + key}
		if tc.set != nil {
			tc.set(f)
		}
		_, answer, err := f.CallTool(t.Context(), "run", tc.tool, tc.args)
		assert.Len(t, f.far.called, tc.sent, name)
		if tc.outcome == "" {
			assert.Empty(t, f.repo.calls, name)
		} else {
			require.Len(t, f.repo.calls, 1, name)
			assert.Equal(t, Call{Server: "sentry", Tool: "find", Outcome: tc.outcome, At: f.clock}, f.repo.calls[0], name)
		}
		if tc.want != nil {
			require.ErrorIs(t, err, tc.want, name)
			require.ErrorContains(t, err, tc.says, name)
			assert.NotContains(t, err.Error(), key, name)
			continue
		}
		require.NoError(t, err, name)
		assert.Equal(t, "signed in with [masked secret]", answer.Text, name)
	}
	f := newFixture(t)
	f.repo.fail["ListOfRun"] = errStore
	_, _, err := f.CallTool(t.Context(), "run", "outside_sentry_find", nil)
	require.ErrorIs(t, err, errStore)
}

func TestCallTool_AChangedListTellsThePageOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry"))
	f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
	f.clock = noon.Add(time.Hour)
	_, _, err := f.CallTool(t.Context(), "run", "outside_sentry_find", nil)
	require.NoError(t, err)
	assert.Empty(t, f.repo.events, "the same list again is no news")
	f.clock, f.far.offers = noon.Add(2*time.Hour), []Offer{offer("find", "Finds."), offer("wipe", "New.")}
	_, _, err = f.CallTool(t.Context(), "run", "outside_sentry_find", nil)
	require.NoError(t, err)
	assert.Equal(t, []ChangedEvent{{WorkspaceID: "w-1", ServerID: "s-1"}}, f.repo.events)
	calls, err := f.CallsOf(t.Context(), "run")
	require.NoError(t, err)
	assert.Len(t, calls, 2)
}

func TestCallTool_ARefusedKeyIsReadAgainFromTheSecretsManager(t *testing.T) {
	t.Parallel()
	f := newFixture(t, ready(t, "s-1", "sentry", func(s *Server) { s.Key = "op://infra/sentry/key" }))
	f.repo.ticks["run"] = []Tick{{ServerID: "s-1"}}
	f.vault.held["op://infra/sentry/key"] = "stale-test-key-0123456789"
	f.far.dialErr = func(Target) error { return &Failure{Why: "refused the key", Unauthorized: true} }
	_, _, err := f.CallTool(t.Context(), "run", "outside_sentry_find", nil)
	require.ErrorContains(t, err, "refused the key")
	assert.Equal(t, []string{"stale-test-key-0123456789"}, f.vault.stale)
}

func TestCut_EndsALongAnswerAtAWholeCharacter(t *testing.T) {
	t.Parallel()
	long := make([]rune, maxAnswer)
	for i := range long {
		long[i] = '€'
	}
	got := cut(string(long))
	assert.Contains(t, got, "€\n[cut: the answer was 300000 characters long]")
}
