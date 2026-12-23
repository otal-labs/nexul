package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unrevised are the writes to a ticket's row that are no change a save could lose (ADR 0351).
var unrevised = map[string]string{
	"MakeRoomAtTicketPosition":  "a neighbour's drop pushes the card down",
	"ShiftTickets":              "a neighbour's drop moves the card along",
	"SetTicketFinishedAt":       "stamped from its pull requests",
	"ClearTicketFinishedAt":     "stamped from its pull requests",
	"ClaimTicketDeveloperLogin": "the same person, by the id they signed in to",
	"ClaimTicketTesterLogin":    "the same person, by the id they signed in to",
	"RehomeTicketBoard":         "MoveTicketProject counts the move in the same transaction",
	"TakeTicketClaim":           "a claim is held beside the ticket, often by the one about to save",
	"RenewTicketClaim":          "a claim is held beside the ticket",
	"ReleaseTicketClaim":        "a claim is held beside the ticket",
	"LapseTicketClaims":         "a claim is held beside the ticket",
}

// TestTicketRevision_EveryWriteOfTheRowCountsOrSaysWhyNot fails on a new UPDATE of tickets that neither moves the
// revision nor is listed, since a save made before it would land over it unseen.
func TestTicketRevision_EveryWriteOfTheRowCountsOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("queries/*.sql")
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		for _, query := range strings.Split(string(raw), "-- name: ")[1:] {
			if !strings.Contains(query, "UPDATE tickets SET") {
				continue
			}
			name, _, _ := strings.Cut(query, " ")
			seen[name] = true
			counts := strings.Contains(query, "revision = revision + 1")
			assert.NotEqual(t, counts, unrevised[name] != "", "%s in %s: set revision = revision + 1, or say in unrevised why it is no change", name, file)
		}
	}
	for name := range unrevised {
		assert.True(t, seen[name], "%s is gone; drop it from unrevised", name)
	}
}
