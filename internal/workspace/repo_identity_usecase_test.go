package workspace

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchDeliveredRepo(t *testing.T) {
	t.Parallel()
	app := RepoRef{Owner: "acme", Name: "app", FullName: "acme/app", GitHubID: 42}
	unnumbered := RepoRef{Owner: "acme", Name: "app", FullName: "acme/app"}
	web := RepoRef{Owner: "acme", Name: "web", FullName: "acme/web", GitHubID: 7}
	tests := []struct {
		name    string
		have    []RepoRef
		repoErr error
		id      int64
		owner   string
		want    []RepoRef
		wantErr bool
	}{
		{"a lookup failure fails the delivery", []RepoRef{app}, errors.New("db"), 42, "acme", []RepoRef{app}, true},
		{"the id under a new owner follows the transfer", []RepoRef{app}, nil, 42, "globex",
			[]RepoRef{{Owner: "globex", Name: "app", FullName: "globex/app", GitHubID: 42}}, false},
		{"an attachment with no id takes the delivery's", []RepoRef{unnumbered}, nil, 42, "acme", []RepoRef{app}, false},
		{"an id another attachment already holds is not given to this name", []RepoRef{{Owner: "acme", Name: "app", FullName: "acme/app", GitHubID: 9}}, nil, 42, "acme",
			[]RepoRef{{Owner: "acme", Name: "app", FullName: "acme/app", GitHubID: 9}}, false},
		{"a delivery with no id changes nothing", []RepoRef{unnumbered}, nil, 0, "acme", []RepoRef{unnumbered}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := newFakeRepo()
			repo.repos["p1"] = append([]RepoRef(nil), tt.have...)
			repo.repoErr = tt.repoErr
			svc := NewService(repo, nil, nil, nil, nil, nil)

			err := svc.MatchDeliveredRepo(t.Context(), tt.id, tt.owner, "app")
			if tt.wantErr {
				require.Error(t, err)
			}
			if !tt.wantErr {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, repo.repos["p1"])
		})
	}

	t.Run("renamed onto another attachment keeps both and still takes the delivery", func(t *testing.T) {
		t.Parallel()
		repo := newFakeRepo()
		repo.repos["p1"] = []RepoRef{app, web}
		svc := NewService(repo, nil, nil, nil, nil, nil)

		require.NoError(t, svc.MatchDeliveredRepo(t.Context(), 42, "acme", "web"))
		assert.Equal(t, []RepoRef{app, web}, repo.repos["p1"])
	})
}
