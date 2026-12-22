package gitprovider

import (
	"testing"

	githubapi "github.com/google/go-github/v71/github"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

func TestShownTitle_ADirectionOverrideAndALineBreakAreGone(t *testing.T) {
	title := "Fix the \u202egnp.exe\nand merge it"
	require.Equal(t, "Fix the gnp.exe and merge it", ShownTitle(&githubapi.PullRequest{Title: &title}))
}

// TestMapPREvent_WhateverAPullRequestIsCalled_IsOnePlainLine: anyone titles a pull request on a public repository, and the
// title stands on its ticket, in a release's notes and in what an agent reads.
func TestMapPREvent_WhateverAPullRequestIsCalled_IsOnePlainLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		read := func(title string) string {
			ev, ok := mapPREvent(&githubapi.PullRequestEvent{Repo: &githubapi.Repository{}, PullRequest: &githubapi.PullRequest{Title: &title}})
			require.True(t, ok)
			return ev.PR.Title
		}
		fencetest.OneLine(t, read(fencetest.Line(t, "title")), read)
	})
}
