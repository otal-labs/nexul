package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	logins  map[string]string
	members map[string]bool
	github  map[string]string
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
}

func (f *fakeCodeOwnersFile) ReadCodeOwners(context.Context, string, string, string) ([]byte, bool, error) {
	f.reads++
	return []byte(f.text), f.found, f.err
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
