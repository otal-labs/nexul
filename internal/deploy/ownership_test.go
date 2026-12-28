package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

type fakeOwnership struct {
	rows   map[string]Ownership
	events []eventbus.OutboxEvent
	getErr error
}

func (f *fakeOwnership) Ownership(_ context.Context, stackID string) (Ownership, error) {
	return f.rows[stackID], f.getErr
}

func (f *fakeOwnership) SetOwnership(_ context.Context, stackID string, o Ownership, _ time.Time, evts ...eventbus.OutboxEvent) error {
	f.rows[stackID], f.events = o, append(f.events, evts...)
	return nil
}

// fakePeople knows accounts by id; members are the logins who may open proj-1, and github the GitHub accounts people
// linked to sign in.
type fakePeople struct {
	People
	logins  map[string]string
	members map[string]bool
	github  map[string]string
	// rotas are the workspace's roles by id: a name, then the logins on its rota in order.
	rotas map[string][]string
	// closed are the user ids who can't read the stack.
	closed map[string]bool
}

func (f *fakePeople) Rota(_ context.Context, _, roleID string) (string, []string, error) {
	r := f.rotas[roleID]
	if len(r) == 0 {
		return "", nil, nil
	}
	return r[0], r[1:], nil
}

func (f *fakePeople) ReadsStack(_ context.Context, userID, _, _ string) bool {
	return !f.closed[userID]
}

func (f *fakePeople) Member(_ context.Context, projectID, login string) (string, string, bool, error) {
	for id, l := range f.logins {
		if strings.EqualFold(l, login) {
			return id, l, projectID == "proj-1" && f.members[l], nil
		}
	}
	return "", "", false, nil
}

func (f *fakePeople) Logins(_ context.Context, userIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range userIDs {
		if l, ok := f.logins[id]; ok {
			out[id] = l
		}
	}
	return out, nil
}

func (f *fakePeople) ProjectMembers(_ context.Context, projectID string) (map[string]bool, error) {
	out := map[string]bool{}
	for id, l := range f.logins {
		out[id] = projectID == "proj-1" && f.members[l]
	}
	return out, nil
}

func (f *fakePeople) GitHubUsers(_ context.Context, logins []string) (map[string]string, error) {
	out := map[string]string{}
	for _, l := range logins {
		if id, ok := f.github[l]; ok {
			out[l] = id
		}
	}
	return out, nil
}

type fakeCodeOwnersFile struct {
	text  string
	found bool
	err   error
	reads int
	// meanwhile runs once the host has answered, before the answer is back.
	meanwhile func()
}

func (f *fakeCodeOwnersFile) ReadCodeOwners(context.Context, string, string, string) ([]byte, bool, error) {
	f.reads++
	text := f.text
	if f.meanwhile != nil {
		f.meanwhile()
	}
	return []byte(text), f.found, f.err
}

type ownershipFixture struct {
	crashFixture
	repo   *fakeOwnership
	people *fakePeople
	file   *fakeCodeOwnersFile
}

func newOwnershipFixture(t *testing.T, mutate ...func(*Stack)) ownershipFixture {
	t.Helper()
	repoStack := func(s *Stack) {
		s.BuildSource = &BuildSource{RepoOwner: "acme", RepoName: "api", Branch: "main", ComposePath: "docker-compose.yml"}
	}
	f := ownershipFixture{
		crashFixture: newCrashFixture(t, append([]func(*Stack){repoStack}, mutate...)...),
		repo:         &fakeOwnership{rows: map[string]Ownership{}},
		// carol is a member whose Nexul login matches a GitHub login she never linked; dave left the project.
		people: &fakePeople{
			logins:  map[string]string{"u-alice": "alice", "u-bob": "bob", "u-carol": "carol", "u-dave": "dave"},
			members: map[string]bool{"alice": true, "bob": true, "carol": true},
			github:  map[string]string{"alice-gh": "u-alice", "dave-gh": "u-dave"},
			rotas:   map[string][]string{"r-web": {"Web team", "alice", "bob"}, "r-empty": {"Night shift"}},
		},
		file: &fakeCodeOwnersFile{},
	}
	f.s.SetOwnership(f.repo, f.people, f.file)
	return f
}

func (f ownershipFixture) own(t *testing.T, o Ownership) {
	t.Helper()
	_, err := f.s.UpdateOwnership(t.Context(), "svc-1", o)
	require.NoError(t, err)
}

func TestUpdateOwnership_Refuses(t *testing.T) {
	rules := make([]OwnerRule, maxOwnerRules+1)
	for i := range rules {
		rules[i] = OwnerRule{Service: fmt.Sprint("s", i), Owner: "alice"}
	}
	tests := []struct {
		name  string
		stack func(*Stack)
		o     Ownership
	}{
		{"an instance stack", func(s *Stack) { s.ProjectID = "" }, Ownership{Owner: "alice"}},
		{"a branch deployment, which follows its base", func(s *Stack) { s.DerivedFrom = "base" }, Ownership{Owner: "alice"}},
		{"an owner who can't open the project", nil, Ownership{Owner: "dave"}},
		{"an owner nobody signs in as", nil, Ownership{Owner: "mallory"}},
		{"a rule with neither a service nor a path", nil, Ownership{Rules: []OwnerRule{{Owner: "alice"}}}},
		{"a rule with both", nil, Ownership{Rules: []OwnerRule{{Service: "web", Path: "src/", Owner: "alice"}}}},
		{"a path GitHub's syntax has no form for", nil, Ownership{Rules: []OwnerRule{{Path: "!src/", Owner: "alice"}}}},
		{"a rule without an owner", nil, Ownership{Rules: []OwnerRule{{Service: "web"}}}},
		{"an owner that is a person and a role", nil, Ownership{Owner: "alice", OwnerRole: "r-web"}},
		{"a role the workspace doesn't have", nil, Ownership{OwnerRole: "r-elsewhere"}},
		{"a rule for a role the workspace doesn't have", nil, Ownership{Rules: []OwnerRule{{Service: "web", Role: "r-elsewhere"}}}},
		{"a rule for a team and a service", nil, Ownership{Rules: []OwnerRule{{Service: "web", Team: "@acme/web", Owner: "alice"}}}},
		{"a rule for a GitHub user, who maps through a linked account only", nil, Ownership{Rules: []OwnerRule{{Team: "@carol", Owner: "carol"}}}},
		{"too many rules", nil, Ownership{Rules: rules}},
		{"CODEOWNERS on a stack with no repository", func(s *Stack) { s.BuildSource = nil }, Ownership{CodeOwners: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mutate []func(*Stack)
			if tt.stack != nil {
				mutate = append(mutate, tt.stack)
			}
			f := newOwnershipFixture(t, mutate...)
			_, err := f.s.UpdateOwnership(t.Context(), "svc-1", tt.o)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Empty(t, f.repo.rows, "nothing is stored")
		})
	}

	t.Run("a rule whose owner was removed says how to save", func(t *testing.T) {
		f := newOwnershipFixture(t)
		_, err := f.s.UpdateOwnership(t.Context(), "svc-1", Ownership{Rules: []OwnerRule{{Service: "web", Owner: "bob"}, {Service: "worker"}}})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.ErrorContains(t, err, "rule 2 has no owner, or its owner's account was removed: pick another or remove the rule")
	})

	t.Run("a server without ownership wired", func(t *testing.T) {
		f := newCrashFixture(t)
		_, err := f.s.UpdateOwnership(t.Context(), "svc-1", Ownership{Owner: "alice"})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
	})
}

// The settings card saves the whole ownership for each change, so one dead owner must not hold back a change to another.
func TestUpdateOwnership_ChangesOnePartWhileAnotherNamesSomeoneGone(t *testing.T) {
	f := newOwnershipFixture(t)
	f.people.rotas["r-gone"] = []string{"Old team", "alice"}
	web, worker := OwnerRule{Service: "web", Role: "r-gone"}, OwnerRule{Service: "worker", Role: "r-gone"}
	left, removed := OwnerRule{Path: "src/", Owner: "bob"}, OwnerRule{Path: "docs/", Owner: "carol"}
	f.own(t, Ownership{OwnerRole: "r-gone", Rules: []OwnerRule{web, worker, left, removed}})
	delete(f.people.rotas, "r-gone")
	delete(f.people.logins, "u-carol")
	f.people.members["bob"] = false

	v, err := f.s.Ownership(t.Context(), "svc-1")
	require.NoError(t, err)
	shown := func(r OwnerRule) OwnerRule { r.OwnerID = ""; return r }
	rules := []OwnerRule{shown(v.Rules[1]), shown(v.Rules[2]), shown(v.Rules[3])}
	assert.Empty(t, rules[2].Owner, "an account no longer active has no login to send back")

	f.own(t, Ownership{OwnerRole: "r-gone", Rules: rules})
	assert.Len(t, f.repo.rows["svc-1"].Rules, 3, "one of two rules for a deleted role goes")
	assert.Equal(t, "u-carol", f.repo.rows["svc-1"].Rules[2].OwnerID, "a removed person's rule stays theirs")

	f.own(t, Ownership{Rules: rules})
	assert.Empty(t, f.repo.rows["svc-1"].OwnerRole, "the deleted owner role clears while its rule stays")

	_, err = f.s.UpdateOwnership(t.Context(), "svc-1", Ownership{Rules: append(rules, OwnerRule{Service: "api", Owner: "dave"})})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "someone outside the project still can't be newly named")
}

func TestUpdateOwnership_KeepsPeopleByIDSoALoginChangeFollowsThem(t *testing.T) {
	f := newOwnershipFixture(t)
	v, err := f.s.UpdateOwnership(t.Context(), "svc-1", Ownership{Owner: "@Alice", Rules: []OwnerRule{{Service: " web ", Owner: "bob"}}})
	require.NoError(t, err)
	assert.Equal(t, "alice", v.Owner, "the account's own login, without the @ or the typed case")
	stored := f.repo.rows["svc-1"]
	assert.Equal(t, "u-alice", stored.OwnerID)
	assert.Equal(t, OwnerRule{Service: "web", Owner: "bob", OwnerID: "u-bob"}, stored.Rules[0])
	require.Len(t, f.repo.events, 1)
	assert.Equal(t, TopicOwnershipChanged, f.repo.events[0].Topic)

	f.people.logins["u-alice"] = "alice-renamed"
	v, err = f.s.Ownership(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Equal(t, "alice-renamed", v.Owner)
	assert.Equal(t, "bob", v.Rules[0].Owner)
}

func TestCrashTickets_GoToTheStacksOwnership(t *testing.T) {
	tests := []struct {
		name      string
		o         *Ownership
		service   string
		developer string
		reason    string
	}{
		{"a stack without ownership files as before", nil, "web", "", ""},
		{"the owner", &Ownership{Owner: "alice"}, "web", "alice", "the stack's owner"},
		{"a rule for the crashed service wins over the owner", &Ownership{Owner: "alice", Rules: []OwnerRule{{Service: "web", Owner: "bob"}}}, "web", "bob", "the rule for service `web`"},
		{"a rule for another service doesn't", &Ownership{Owner: "alice", Rules: []OwnerRule{{Service: "worker", Owner: "bob"}}}, "web", "alice", "the stack's owner"},
		{"the last matching rule wins", &Ownership{Rules: []OwnerRule{{Service: "web", Owner: "bob"}, {Service: "WEB", Owner: "carol"}}}, "web", "carol", "the rule for service `WEB`"},
		{"a path rule leaves a crash to the owner", &Ownership{Owner: "alice", Rules: []OwnerRule{{Path: "*", Owner: "bob"}}}, "web", "alice", "the stack's owner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newOwnershipFixture(t)
			if tt.o != nil {
				f.own(t, *tt.o)
			}
			require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped, func(p *OutageEvent) { p.Service = tt.service })))
			require.Len(t, f.desk.filed, 1)
			got := f.desk.filed[0]
			assert.Equal(t, tt.developer, got.developer)
			if tt.reason == "" {
				assert.NotContains(t, got.body, "ownership")
				return
			}
			assert.Contains(t, got.body, "Developer "+tt.developer+", from this stack's ownership: "+tt.reason+".")
			assert.Contains(t, got.body, "it grants no access")
		})
	}
}

func TestCrashTickets_ARolesRotaPicksOnePersonAWeek(t *testing.T) {
	sunday := time.Date(2026, 12, 20, 23, 59, 0, 0, time.UTC)
	file := func(t *testing.T, f ownershipFixture, at time.Time, outage string) filedTicket {
		t.Helper()
		f.s.now = func() time.Time { return at }
		f.desk.closed["t1"], f.desk.closed["t2"] = true, true
		n := len(f.desk.filed)
		require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped, func(p *OutageEvent) { p.OutageID = outage })))
		require.Len(t, f.desk.filed, n+1)
		return f.desk.filed[n]
	}

	t.Run("the turn passes on Monday at 00:00 UTC and comes round again", func(t *testing.T) {
		f := newOwnershipFixture(t)
		f.own(t, Ownership{OwnerRole: "r-web"})
		first := file(t, f, sunday, "o-1")
		second := file(t, f, sunday.Add(time.Minute), "o-2")
		third := file(t, f, sunday.Add(7*24*time.Hour+time.Minute), "o-3")
		assert.ElementsMatch(t, []string{"alice", "bob"}, []string{first.developer, second.developer})
		assert.Equal(t, first.developer, third.developer)
		assert.Contains(t, first.body, "the stack's owner, the role `Web team`, whose weekly rota is on "+first.developer+" now.")
	})

	t.Run("nobody on the rota files it unassigned and says why", func(t *testing.T) {
		f := newOwnershipFixture(t)
		f.own(t, Ownership{OwnerRole: "r-empty"})
		got := file(t, f, sunday, "o-1")
		assert.Empty(t, got.developer)
		assert.Contains(t, got.body, "No developer, though this stack has an ownership: the stack's owner is the role `Night shift`, whose weekly rota has nobody who can open this project.")
	})

	t.Run("a rule's empty rota passes to the owner, and a deleted role too", func(t *testing.T) {
		f := newOwnershipFixture(t)
		f.own(t, Ownership{Owner: "carol", Rules: []OwnerRule{{Service: "web", Role: "r-empty"}}})
		got := file(t, f, sunday, "o-1")
		assert.Equal(t, "carol", got.developer)
		assert.Contains(t, got.body, "Passed over: the rule for service `web` is the role `Night shift`, whose weekly rota has nobody")

		delete(f.people.rotas, "r-empty")
		got = file(t, f, sunday, "o-2")
		assert.Equal(t, "carol", got.developer)
		assert.Contains(t, got.body, "names a role that no longer exists")
	})
}

func TestAssigneeFor_ACodeOwnersTeamGoesToItsRulesRota(t *testing.T) {
	f := newOwnershipFixture(t)
	f.file.text, f.file.found = "* @acme/web\n/docs/ @acme/writers\n", true
	f.own(t, Ownership{CodeOwners: true, Rules: []OwnerRule{{Team: "@Acme/Web", Role: "r-web"}}})

	a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", "src/api/x.py")
	require.NoError(t, err)
	assert.Contains(t, []string{"alice", "bob"}, a.Login)
	assert.Contains(t, a.Reason, "through the rule for team `@Acme/Web`, the role `Web team`, whose weekly rota is on "+a.Login+" now, quoted below")

	a, err = f.s.AssigneeFor(t.Context(), "svc-1", "", "docs/x.md")
	require.NoError(t, err)
	assert.Empty(t, a.Login, "a team no rule names maps to nobody")

	v, err := f.s.Ownership(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"@acme/web": "role Web team"}, v.File.Mapped)
	assert.Equal(t, []string{"@acme/writers"}, v.File.Unmapped)
}

func TestCrashTickets_AServiceNameCannotBreakOutOfItsReason(t *testing.T) {
	f := newOwnershipFixture(t)
	f.own(t, Ownership{Rules: []OwnerRule{{Service: "web`\n\n# x", Owner: "bob"}}})

	require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped, func(p *OutageEvent) { p.Service = "web`\n\n# x" })))
	require.Len(t, f.desk.filed, 1)
	assert.Contains(t, f.desk.filed[0].body, "the rule for service `web'  # x`.")
}

func TestCrashTickets_PassOverSomeoneWhoLeftTheProject(t *testing.T) {
	f := newOwnershipFixture(t)
	f.own(t, Ownership{Owner: "alice", Rules: []OwnerRule{{Service: "web", Owner: "bob"}}})
	f.people.members["bob"] = false

	require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped)))
	require.Len(t, f.desk.filed, 1)
	assert.Equal(t, "alice", f.desk.filed[0].developer)
	assert.Contains(t, f.desk.filed[0].body, "Passed over: the rule for service `web` names someone who can no longer open this project.")

	f.people.members["alice"] = false
	f.desk.closed["t1"] = true
	require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped, func(p *OutageEvent) { p.OutageID = "o-2" })))
	require.Len(t, f.desk.filed, 2)
	assert.Empty(t, f.desk.filed[1].developer, "with nobody left the ticket is filed unassigned")
}

func TestCrashTickets_AnOwnershipThatCannotBeReadFilesTheTicketUnassigned(t *testing.T) {
	f := newOwnershipFixture(t)
	f.own(t, Ownership{Owner: "alice"})
	f.repo.getErr = errors.New("boom")

	require.NoError(t, f.s.HandleContainerStopped(t.Context(), outageEvent(t, TopicContainerStopped)))
	require.Len(t, f.desk.filed, 1)
	assert.Empty(t, f.desk.filed[0].developer)
}

const codeOwnersText = "* @ops-team ops@example.com\n/src/api/ @carol @alice-gh\n/src/jobs/ @dave-gh\n"

func TestAssigneeFor_AnErrorsFile(t *testing.T) {
	tests := []struct {
		name      string
		o         Ownership
		file      string
		developer string
		reason    string
	}{
		{"a path rule wins over CODEOWNERS", Ownership{CodeOwners: true, Rules: []OwnerRule{{Path: "src/api/", Owner: "bob"}}}, "/app/src/api/x.py", "bob", "the rule for path `src/api/`, matched against the file this error's report names."},
		{"CODEOWNERS maps a GitHub user through the account they linked", Ownership{CodeOwners: true}, "app:///src/api/x.py", "alice", "line 2 of the CODEOWNERS of acme/api, matched against the file this error's report names"},
		{"a team, an email and an unlinked GitHub user map to nobody", Ownership{Owner: "bob", CodeOwners: true}, "README.md", "bob", "the stack's owner"},
		{"a linked GitHub user who left the project maps to nobody", Ownership{Owner: "bob", CodeOwners: true}, "src/jobs/run.py", "bob", "the stack's owner"},
		{"CODEOWNERS off reads nothing", Ownership{Owner: "bob"}, "src/api/x.py", "bob", "the stack's owner"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newOwnershipFixture(t)
			f.file.text, f.file.found = codeOwnersText, true
			f.own(t, tt.o)
			a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", tt.file)
			require.NoError(t, err)
			assert.Equal(t, tt.developer, a.Login)
			assert.Contains(t, a.Reason, "Developer "+tt.developer+", from this stack's ownership: "+tt.reason)
			if !tt.o.CodeOwners {
				assert.Zero(t, f.file.reads)
			}
		})
	}
}

func TestAssigneeFor_QuotesTheCodeOwnersLineInsideAFence(t *testing.T) {
	f := newOwnershipFixture(t)
	f.file.text, f.file.found = codeOwnersText, true
	f.own(t, Ownership{CodeOwners: true})

	a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", "src/api/x.py")
	require.NoError(t, err)
	assert.Equal(t, "alice", a.Login, "carol's Nexul login matches the line's first owner, but no one linked that GitHub account")
	assert.True(t, strings.HasSuffix(a.Reason, "it grants no access.\n\n```text\n/src/api/ @carol @alice-gh\n```"), a.Reason)
}

func TestAssigneeFor_ReadsCodeOwnersOncePerPushNotPerError(t *testing.T) {
	f := newOwnershipFixture(t)
	f.file.text, f.file.found = codeOwnersText, true
	f.own(t, Ownership{CodeOwners: true})
	assignee := func() string {
		a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", "src/api/x.py")
		require.NoError(t, err)
		return a.Login
	}
	push := func(owner, repo, branch string) {
		raw, err := json.Marshal(pushed{Owner: owner, Repo: repo, Branch: branch})
		require.NoError(t, err)
		require.NoError(t, f.s.HandleCodeOwnersPush(t.Context(), eventbus.Event{Topic: "git.push", Payload: raw}))
	}

	for range 5 {
		assert.Equal(t, "alice", assignee())
	}
	assert.Equal(t, 1, f.file.reads)

	push("acme", "other", "main")
	push("acme", "api", "feature")
	assignee()
	assert.Equal(t, 1, f.file.reads, "a push elsewhere changes nothing this stack reads")

	f.file.text = "/src/api/ @nobody-linked\n"
	push("Acme", "API", "main")
	assert.Empty(t, assignee(), "the push's new CODEOWNERS applies to the next error")
	assert.Equal(t, 2, f.file.reads)

	push("acme", "api", "main")
	f.file.meanwhile = func() {
		f.file.text, f.file.meanwhile = "/src/api/ @alice-gh\n", nil
		push("acme", "api", "main")
	}
	assert.Empty(t, assignee())
	assert.Equal(t, "alice", assignee(), "what was read before a push is not kept past it")

	require.ErrorIs(t, f.s.HandleCodeOwnersPush(t.Context(), eventbus.Event{Topic: "git.push", Payload: []byte("{")}), apperrs.ErrFatal)
}

func TestAssigneeFor_AskesAgainOnlyAfterAWaitWhenTheHostFails(t *testing.T) {
	f := newOwnershipFixture(t)
	f.file.err = errors.New("host down")
	f.own(t, Ownership{Owner: "bob", CodeOwners: true})

	for range 3 {
		a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", "src/api/x.py")
		require.NoError(t, err)
		assert.Equal(t, "bob", a.Login)
		assert.Contains(t, a.Reason, "CODEOWNERS could not be read")
	}
	assert.Equal(t, 1, f.file.reads)

	later := f.s.now().Add(codeOwnersRetry)
	f.s.now = func() time.Time { return later }
	f.file.err, f.file.text, f.file.found = nil, codeOwnersText, true
	a, err := f.s.AssigneeFor(t.Context(), "svc-1", "", "src/api/x.py")
	require.NoError(t, err)
	assert.Equal(t, "alice", a.Login)
	assert.Equal(t, 2, f.file.reads)
}

func TestOwnership_ShowsEachCodeOwnersOwnerMappedOrNot(t *testing.T) {
	f := newOwnershipFixture(t)
	f.file.text, f.file.found = codeOwnersText+"src/[x] @alice-gh\n", true
	f.own(t, Ownership{CodeOwners: true})

	v, err := f.s.Ownership(t.Context(), "svc-1")
	require.NoError(t, err)
	require.NotNil(t, v.File)
	assert.Equal(t, "acme/api", v.File.Repository)
	assert.Len(t, v.File.Lines, 3)
	assert.Equal(t, 1, v.File.Skipped)
	assert.Equal(t, map[string]string{"@alice-gh": "alice"}, v.File.Mapped)
	assert.Equal(t, []string{"@carol", "@dave-gh", "@ops-team", "ops@example.com"}, v.File.Unmapped)

	f.file.found = false
	f.own(t, Ownership{CodeOwners: false})
	f.own(t, Ownership{CodeOwners: true})
	v, err = f.s.Ownership(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.True(t, v.File.Found, "the cached file stands until a push")
}

func TestStackUpdate_OwnershipPatchKeepsWhatItDoesNotName(t *testing.T) {
	f := newOwnershipFixture(t)
	_, err := call(t, f.s, "stack_update", `{"id":"svc-1","ownership":{"owner":"alice","rules":[{"service":"web","owner":"bob"}]}}`)
	require.NoError(t, err)

	got, err := call(t, f.s, "stack_update", `{"id":"svc-1","ownership":{"codeowners":true}}`)
	require.NoError(t, err)
	v := got.(stackUpdated).Ownership
	require.NotNil(t, v)
	assert.Equal(t, "alice", v.Owner)
	assert.True(t, v.CodeOwners)
	assert.Len(t, v.Rules, 1)

	got, err = call(t, f.s, "stack_get", `{"id":"svc-1"}`)
	require.NoError(t, err)
	assert.Contains(t, asJSON(t, got), `"ownership":{"owner":"alice","rules":[{"service":"web","owner":"bob"}],"codeowners":true`)

	_, err = call(t, f.s, "stack_update", `{"id":"svc-1","ownership":{"owner":"","rules":[],"codeowners":false}}`)
	require.NoError(t, err)
	got, err = call(t, f.s, "stack_get", `{"id":"svc-1"}`)
	require.NoError(t, err)
	assert.NotContains(t, asJSON(t, got), `"ownership"`, "cleared, the stack files tickets as before")

	_, err = call(t, f.s, "stack_update", `{"id":"svc-1","ownership":{"owner":"dave"}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestOwnershipHandler_AClientFromBeforeRolesKeepsTheStacksRole(t *testing.T) {
	f := newOwnershipFixture(t)
	f.own(t, Ownership{OwnerRole: "r-web"})
	put := func(body string) Ownership {
		rec := httptest.NewRecorder()
		NewHandler(f.s).Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/stacks/svc-1/ownership", strings.NewReader(body)))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return f.repo.rows["svc-1"]
	}

	assert.Equal(t, "r-web", put(`{"owner":"","rules":[],"codeowners":true}`).OwnerRole)
	assert.Empty(t, put(`{"owner":"","owner_role":"","rules":[],"codeowners":true}`).OwnerRole)
	f.own(t, Ownership{OwnerRole: "r-web"})
	named := put(`{"owner":"alice","rules":[],"codeowners":true}`)
	assert.Equal(t, "u-alice", named.OwnerID)
	assert.Empty(t, named.OwnerRole, "naming a person replaces the role")
}
