package newservice

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestPlan_RefusesATemplateNothingCanBeMadeFrom(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(*world, *Answers)
		want error
		says string
	}{
		"no template repository":         {func(w *world, _ *Answers) { w.source.IsTemplate = false }, apperrs.ErrInvalid, "is not a template repository"},
		"nothing to deploy":              {func(w *world, _ *Answers) { w.source.Candidates = nil }, apperrs.ErrInvalid, "no compose file or Dockerfile"},
		"a file it does not have":        {func(_ *world, a *Answers) { a.Path = "deploy/compose.yml" }, apperrs.ErrInvalid, "has no deploy/compose.yml"},
		"a service it does not have":     {func(_ *world, a *Answers) { a.Service = "api" }, apperrs.ErrInvalid, "no service called api"},
		"a template GitHub hides":        {func(w *world, _ *Answers) { w.fail["Source"] = apperrs.ErrNotFound }, apperrs.ErrNotFound, ""},
		"accounts that can't be read":    {func(w *world, _ *Answers) { w.fail["Accounts"] = errStore }, errStore, ""},
		"a name that can't be looked up": {func(w *world, _ *Answers) { w.fail["Origin"] = errStore }, errStore, ""},
		"a stack check that failed":      {func(w *world, _ *Answers) { w.fail["CheckStack"] = errStore }, errStore, ""},
		"a hostname check that failed":   {func(w *world, _ *Answers) { w.fail["CheckHostname"] = errStore }, errStore, ""},
	} {
		s, w := newWorld()
		a := answers()
		tc.set(w, &a)
		_, err := s.Plan(as(t, aliceIs), "pr-1", a)
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorContains(t, err, tc.says, name)
	}
}

func TestPlan_SaysWhatItWouldMakeAndWhere(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	w.hostname = HostnameAnswer{Starts: "The gateway of m1 is deployed first", Replaces: "*.example.com"}
	p, err := s.Plan(as(t, aliceIs), "pr-1", answers())
	require.NoError(t, err)
	assert.Equal(t, []PlanStep{
		{Kind: StepRepository, Makes: "Acme/orders, private, from acme/starter"}, {Kind: StepAttach, Makes: "Acme/orders in this project"},
		{Kind: StepStack, Makes: "orders on m1, from compose.yml"}, {Kind: StepDeploy, Makes: "its first deploy, from main"},
		{Kind: StepHostname, Makes: "orders.example.com, to web:3000"},
	}, p.Steps)
	assert.Equal(t, []string{"The gateway of m1 is deployed first.", "*.example.com answers at orders.example.com now; this takes its place there."}, p.Notes)
	assert.Equal(t, "Acme", p.Answers.Owner, "as GitHub writes it")
	assert.False(t, p.Blocked)
	assert.Empty(t, w.made)

	w.source.Env = []string{"DB_URL", "API_KEY"}
	a := answers()
	a.Hostname, a.Public, a.Path = "", true, "Dockerfile"
	p, err = s.Plan(as(t, aliceIs), "pr-1", a)
	require.NoError(t, err)
	require.Len(t, p.Steps, 3, "one whose variables nobody set is not deployed yet")
	assert.Contains(t, p.Steps[0].Makes, "public")
	assert.Contains(t, p.Steps[2].Makes, "from Dockerfile")
	require.Len(t, p.Notes, 1)
	assert.Contains(t, p.Notes[0], "DB_URL, API_KEY")
}

func TestPlan_WhatBlocksOneStepHoldsBackTheRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(*world)
		step int
		says string
	}{
		"an account the workspace does not use": {func(w *world) { w.accounts = []Account{{Login: "Bob"}, {Login: "Carol"}} }, 0, "it uses Bob, Carol"},
		"an instance without the App's key":     {func(w *world) { w.accounts[0].Access = AccessKey }, 0, "private key first"},
		"an App that does not ask yet":          {func(w *world) { w.accounts[0].Access, w.accounts[0].URL = AccessApp, "https://github.com/apps" }, 0, "Its owner sets it to Read and write at https://github.com/apps"},
		"an account that did not accept":        {func(w *world) { w.accounts[0].Access = AccessAccount }, 0, "Acme has not accepted"},
		"a name that is taken":                  {func(w *world) { w.held["acme/orders"] = Origin{FullName: "acme/Orders"} }, 0, "is on GitHub already"},
		"a stack nobody may make there":         {func(w *world) { w.fail["CheckStack"] = fmt.Errorf("%w: m1 is not yours", apperrs.ErrForbidden) }, 2, "m1 is not yours"},
		"a hostname that is taken":              {func(w *world) { w.hostname.Refused = "orders.example.com is taken" }, 4, "orders.example.com is taken"},
		"a hostname nobody may add":             {func(w *world) { w.fail["CheckHostname"] = fmt.Errorf("%w: no zone holds it", apperrs.ErrInvalid) }, 4, "no zone holds it"},
	} {
		s, w := newWorld()
		tc.set(w)
		p, err := s.Plan(as(t, aliceIs), "pr-1", answers())
		require.NoError(t, err, name)
		assert.True(t, p.Blocked, name)
		require.Len(t, p.Steps, 5, name)
		assert.Contains(t, p.Steps[tc.step].Blocked, tc.says, name)
		_, err = s.Start(as(t, aliceIs), "pr-1", answers())
		require.ErrorIs(t, err, apperrs.ErrConflict, name)
		require.ErrorContains(t, err, tc.says, name)
		assert.Empty(t, w.runs, name)
	}
}

func TestPlan_WhatOnlyMightFailHoldsNothingBack(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	w.held["acme/orders"] = Origin{FullName: "acme/shop"}
	w.hostname = HostnameAnswer{Refused: "Cloudflare did not answer", Unread: true}
	p, err := s.Plan(as(t, aliceIs), "pr-1", answers())
	require.NoError(t, err)
	assert.False(t, p.Blocked, "a renamed repository's old name is free, and a DNS provider that is away may be back by then")
	require.Len(t, p.Notes, 1)
	assert.Contains(t, p.Notes[0], "may fail: Cloudflare did not answer")
}
