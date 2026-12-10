package tickets

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// healHost is a git host whose pull requests are acme/shop's own unless named a fork's, failing every read with readErr.
type healHost struct {
	forks   map[int]bool
	readErr error
}

func (healHost) RequireRepo(context.Context, string, string) error { return nil }

func (h healHost) PR(_ context.Context, owner, repo string, number int) (PRHead, error) {
	if h.readErr != nil {
		return PRHead{}, h.readErr
	}
	return PRHead{Owner: owner, Repo: repo, Number: number, Base: "main", Head: "abc1234", Open: true, Fork: h.forks[number]}, nil
}

func (healHost) Comment(context.Context, string, string, int, string) (string, error) { return "", nil }

type shopRepos struct{}

func (shopRepos) HasRepo(_ context.Context, _, owner, repo string) (bool, error) {
	return owner == "acme" && repo == "shop", nil
}

func healTicket(t *testing.T, host PRHost, refs ...PRRef) (*Service, string) {
	t.Helper()
	s := newTestService(newFakeRepo())
	s.SetPRReviews(host, nil)
	s.SetProjectRepos(shopRepos{})
	created, err := s.Create(context.Background(), "p-1", "Rename Save", "", "", "")
	require.NoError(t, err)
	for _, ref := range refs {
		require.NoError(t, s.LinkPR(context.Background(), created.ID, ref))
	}
	return s, created.ID
}

func TestHealHeads_RefusesAHostItCannotReadRatherThanTheHeadStoredAtLinkTime(t *testing.T) {
	s, id := healTicket(t, healHost{readErr: errors.New("502 bad gateway")}, PRRef{Owner: "acme", Repo: "shop", Number: 12, SHA: "0000000"})

	_, err := s.HealHeads(context.Background(), id)
	require.ErrorContains(t, err, "502 bad gateway")

	heads, err := s.PRHeads(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, "0000000", heads[0].Head, "the lenient read a prompt-only play uses still falls back")
}

func TestHealHeads_NoGitConnection_Refuses(t *testing.T) {
	s, id := healTicket(t, nil, PRRef{Owner: "acme", Repo: "shop", Number: 12, SHA: "0000000"})

	_, err := s.HealHeads(context.Background(), id)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestHealHeads_MarksAForksHeadAndAnotherRepositorys(t *testing.T) {
	s, id := healTicket(t, healHost{forks: map[int]bool{13: true}},
		PRRef{Owner: "acme", Repo: "shop", Number: 12, SHA: "0000000"},
		PRRef{Owner: "acme", Repo: "shop", Number: 13, SHA: "0000000"},
		PRRef{Owner: "outsider", Repo: "not-this-project", Number: 1, SHA: "0000000"})

	heads, err := s.HealHeads(context.Background(), id)
	require.NoError(t, err)
	got := map[int][2]bool{}
	for _, h := range heads {
		got[h.Number] = [2]bool{h.Fork, h.OutsideProject}
	}
	assert.Equal(t, map[int][2]bool{12: {false, false}, 13: {true, false}, 1: {false, true}}, got)
}
