package github

import (
	"testing"

	githubapi "github.com/google/go-github/v71/github"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestToPR_WhateverAPullRequestIsCalled_IsOnePlainLine: a listed or fetched pull request reads as a delivered one does.
func TestToPR_WhateverAPullRequestIsCalled_IsOnePlainLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		read := func(title string) string {
			return gitprovider.PRFromGitHub(&githubapi.PullRequest{Title: &title}).Title
		}
		fencetest.OneLine(t, read(fencetest.Line(t, "title")), read)
	})
}
