package plays

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestPlay_Validate(t *testing.T) {
	progress := StageProgress
	bogus := Stage("bogus")
	tests := []struct {
		name    string
		play    Play
		wantErr bool
	}{
		{"valid ticket play", Play{Label: "Fix", Type: TypeTicket, ShowWhenStage: &progress, Repository: RepositoryApp}, false},
		{"valid doc play", Play{Label: "Doc", Type: TypeDoc, Repository: RepositoryTests}, false},
		{"empty label", Play{Label: "  ", Type: TypeDoc}, true},
		{"invalid type", Play{Label: "X", Type: "bogus"}, true},
		{"ticket play missing stage", Play{Label: "Fix", Type: TypeTicket}, true},
		{"ticket play invalid stage", Play{Label: "Fix", Type: TypeTicket, ShowWhenStage: &bogus}, true},
		{"doc play with stage", Play{Label: "Doc", Type: TypeDoc, ShowWhenStage: &progress}, true},
		{"valid interview play", Play{Label: "Interview", Type: TypeInterview, Repository: RepositoryApp}, false},
		{"a repository that is neither role", Play{Label: "Doc", Type: TypeDoc, Repository: "docs"}, true},
		{"a toolset that is not built in", Play{Label: "Doc", Type: TypeDoc, Repository: RepositoryApp, Toolset: "admin"}, true},
		{"a need outside the label rule", Play{Label: "Doc", Type: TypeDoc, Repository: RepositoryApp, Needs: []string{"staging keys"}}, true},
		{"interview play with stage", Play{Label: "Interview", Type: TypeInterview, ShowWhenStage: &progress}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.play.Validate()
			if tt.wantErr {
				require.ErrorIs(t, err, apperrs.ErrInvalid)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestPlay_Validate_NormalizesNeeds(t *testing.T) {
	t.Parallel()
	progress := StageProgress
	p := Play{Label: "Fix", Type: TypeTicket, ShowWhenStage: &progress, Repository: RepositoryApp, Needs: []string{" GPU ", "gpu", "windows-vm"}}

	require.NoError(t, p.Validate())
	assert.Equal(t, []string{"gpu", "windows-vm"}, p.Needs)
}
