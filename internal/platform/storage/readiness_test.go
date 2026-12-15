package storage

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReady(t *testing.T) {
	tests := []struct {
		name    string
		breaks  string
		wantErr string
		behind  bool
	}{
		{"a migrated database is ready", "", "", false},
		{"the newest migration missing is behind", `DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations)`, "is not applied", true},
		{"a core table missing a column the binary reads fails", `ALTER TABLE tickets RENAME COLUMN title TO heading`, "read tickets", false},
		{"no migrations table fails", `DROP TABLE schema_migrations`, "read schema_migrations", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newTestStore(t)
			if tt.breaks != "" {
				_, err := s.db.Exec(tt.breaks)
				require.NoError(t, err)
			}

			err := s.Ready(t.Context())

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
			require.Equal(t, tt.behind, errors.Is(err, ErrSchemaBehind))
		})
	}
}
