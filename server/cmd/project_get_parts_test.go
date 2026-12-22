package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/mcp/composite"
)

// TestProjectGet_AMemberWithoutProjectsReadGetsTheBoardTheyFileOn: the writer is in the project and writes tickets but
// does not hold projects:read. The board's own routes answer them its columns, categories and ticket types, so
// project_get does too, leaving out only the parts that take projects:read (its repositories and the like).
func TestProjectGet_AMemberWithoutProjectsReadGetsTheBoardTheyFileOn(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc
	statuses, err := s.workspaceSvc.ListStatusesByProject(as(uWriter), pGeneral)
	require.NoError(t, err, "the board's columns, as GET /api/statuses gives them")
	require.NotEmpty(t, statuses)

	get := tool(t, composite.ProjectTools(s.workspaceSvc, s.ticketsSvc, s.docsSvc, s.issueSyncSvc, s.emailSvc, s.secretScanSvc, s.deploySvc), "project_get")
	out, err := get.Call(as(uWriter), json.RawMessage(`{"id":"`+pGeneral+`"}`))
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var got struct {
		ID           string `json:"id"`
		Statuses     []any  `json:"statuses"`
		TicketTypes  []any  `json:"ticket_types"`
		Repositories []any  `json:"repositories"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, pGeneral, got.ID)
	assert.Len(t, got.Statuses, len(statuses))
	assert.NotEmpty(t, got.TicketTypes)
	assert.Empty(t, got.Repositories, "repositories take projects:read")

	_, err = get.Call(as(uOutsider), json.RawMessage(`{"id":"`+pGeneral+`"}`))
	assert.Error(t, err, "someone outside the project still gets nothing")
}
