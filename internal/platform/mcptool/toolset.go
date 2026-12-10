package mcptool

import (
	"slices"
	"strings"
)

// Toolset is the slice of the MCP tools a token is served; a narrowed one neither lists nor runs the rest (ADR 0228).
type Toolset string

const (
	ToolsetFull        Toolset = "full"
	ToolsetReadOnly    Toolset = "read_only"
	ToolsetTicketsDocs Toolset = "tickets_docs"
)

// Toolsets are the built-in toolsets, widest first.
var Toolsets = []Toolset{ToolsetFull, ToolsetReadOnly, ToolsetTicketsDocs}

// ticketsDocsReads are the tool families Tickets and docs reads, and ticketsDocsWrites those it also changes; a ticket
// note is a message_post with a file, so messages and attachments come with tickets. account_get is the call every
// run's prompt opens with, to check it reaches Nexul; the rest of the account family stays out.
var (
	ticketsDocsReads  = []string{"workspace_", "project_", "conversation_", "mention_", "pull_request_", "skill_", "account_get"}
	ticketsDocsWrites = []string{"ticket_", "doc_", "memory_", "attachment_", "message_"}
)

// Valid reports a built-in toolset.
func (s Toolset) Valid() bool {
	return slices.Contains(Toolsets, s)
}

// Narrowed reports a toolset that leaves tools out; the empty toolset is a token from before toolsets, so full.
func (s Toolset) Narrowed() bool {
	return s != "" && s != ToolsetFull
}

// Allows reports whether the toolset serves t; an unknown toolset serves nothing, so a bad value fails closed. A
// narrowed toolset never serves a tool that hands out a credential, which would outlive the run's own token.
func (s Toolset) Allows(t Tool) bool {
	if s.Narrowed() && t.Hints.MintsCredential {
		return false
	}
	switch s {
	case "", ToolsetFull:
		return true
	case ToolsetReadOnly:
		return t.Hints.ReadOnly
	case ToolsetTicketsDocs:
		inFamily := func(prefix string) bool { return strings.HasPrefix(t.Name, prefix) }
		return slices.ContainsFunc(ticketsDocsWrites, inFamily) || t.Hints.ReadOnly && slices.ContainsFunc(ticketsDocsReads, inFamily)
	}
	return false
}
