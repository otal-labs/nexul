package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestParseDiffLine(t *testing.T) {
	for _, ref := range []string{"", "web/app.ts:12", "acme/app#7:12:web/app.ts", "acme/app#7@abc1234:web/app.ts", "acme/app#7@abc1234:12:", "acme/app#7@main:12:a.ts"} {
		_, err := parseDiffLine(ref)
		require.ErrorIs(t, err, apperrs.ErrInvalid, ref)
	}
	got, err := parseDiffLine("acme/app#7@abc1234:-12:web/a:b c.ts")
	require.NoError(t, err)
	assert.Equal(t, DiffLine{Repo: "acme/app", Number: 7, Commit: "abc1234", Line: 12, Side: SideOld, Path: "web/a:b c.ts"}, got)
}

func TestParseDiffLine_NamesARepositoryOnAConnectedGitHost(t *testing.T) {
	got, err := parseDiffLine("acme@git.example.com:3000/app#7@abc1234:12:web/app.ts")
	require.NoError(t, err)
	got, err = cleanDiffLine(got)
	require.NoError(t, err)
	assert.Equal(t, DiffLine{Repo: "acme@git.example.com:3000/app", Number: 7, Commit: "abc1234", Line: 12, Side: SideNew, Path: "web/app.ts"}, got)
}
