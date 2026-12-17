package testutil

import (
	"database/sql"
	"fmt"
)

// OpenReadOnly opens a database file for storage.CheckInvariants without taking a write lock or creating anything.
func OpenReadOnly(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite read-only: %w", err)
	}
	return db, nil
}
