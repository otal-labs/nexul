package storage

import (
	"fmt"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

// noticeProjects reads the project a notice is about, per kind of subject, from the notice row n; it is what hides a
// notice from someone who lost the project. "" is a subject in no project. A new kind takes a line here or the test fails.
// hand-written: sqlc cannot express a fragment four queries share.
// The commonest kinds come first: each row tests them in this order.
var noticeProjects = []noticeSubject{
	{workspace.SubjectTicket, "(SELECT t.project_id FROM tickets t WHERE t.id = n.subject_id)"},
	{workspace.SubjectDoc, "(SELECT d.project_id FROM docs d WHERE d.id = n.subject_id)"},
	{workspace.SubjectMemory, "(SELECT m.project_id FROM memories m WHERE m.id = n.subject_id)"},
	{workspace.SubjectStack, "(SELECT st.project_id FROM stacks st WHERE st.id = n.subject_id)"},
	{workspace.SubjectInterview, "n.subject_id"},
	{workspace.SubjectShipped, "n.subject_id"},
	{workspace.SubjectSecretFindings, "n.subject_id"},
	{workspace.SubjectOnCall, "n.subject_id"},
	{workspace.SubjectOnCallWeek, "substr(n.subject_id, 1, instr(n.subject_id, ':') - 1)"},
	{workspace.SubjectMemoryProposals, "n.subject_id"},
	{workspace.SubjectDocsMirror, "n.subject_id"},
	{workspace.SubjectMailAddress, "n.subject_id"},
	{workspace.SubjectComputer, ""},
	{workspace.SubjectMeeting, ""},
	{workspace.SubjectSweep, ""},
	{workspace.SubjectAutomation, ""},
	{workspace.SubjectSecretsManager, ""},
	{workspace.SubjectMachine, ""},
	{workspace.SubjectDestination, ""},
	{workspace.SubjectBackups, ""},
	{workspace.SubjectAccessReview, ""},
	{workspace.SubjectInstance, ""},
	{workspace.SubjectApproval, ""},
	{workspace.SubjectRunCaps, ""},
	{workspace.SubjectConversation, ""},
}

type noticeSubject struct {
	subject workspace.SubjectType
	project string
}

// noticeProject is noticeProjects as one expression, read at read time because a doc or ticket can move after the notice
// was sent; each row looks up its own subject's table only.
var noticeProject = func() string {
	var b strings.Builder
	b.WriteString("COALESCE(CASE n.subject_type")
	for _, s := range noticeProjects {
		if s.project != "" {
			fmt.Fprintf(&b, " WHEN '%s' THEN %s", s.subject, s.project)
		}
	}
	b.WriteString(" END, '')")
	return b.String()
}()

// aboutReadable leaves out a notice from a workspace its reader left (ADR 0140), one naming a ticket, doc, memory or stack they
// cannot read now, being gone, in the trash or taken from them, and one about a project they cannot open. Each row looks up its
// own subject alone, once.
func (q *pageQuery) aboutReadable(reach permissions.InboxReach) {
	const in = " IN (SELECT value FROM json_each(?))"
	memories := idsJSON(reach.Memories)
	docs, docArgs := readClause("d", &reach.Docs)
	stacks, stackArgs := projectStackClause(reach.Stacks)
	args := slices.Concat([]any{idsJSON(reach.WorkspaceIDs), idsJSON(reach.Tickets)}, docArgs, stackArgs, []any{memories, memories, idsJSON(reach.ProjectIDs)})
	q.where("(n.workspace_id = '' OR n.workspace_id"+in+") AND CASE n.subject_type"+
		" WHEN 'ticket' THEN EXISTS (SELECT 1 FROM tickets t WHERE t.id = n.subject_id AND t.project_id"+in+")"+
		" WHEN 'doc' THEN EXISTS (SELECT 1 FROM docs d WHERE d.id = n.subject_id AND "+trashClause(false)+" AND "+docs+")"+
		" WHEN 'stack' THEN EXISTS (SELECT 1 FROM stacks s WHERE s.id = n.subject_id AND "+stacks+")"+
		" WHEN 'memory' THEN EXISTS (SELECT 1 FROM memories m WHERE m.id = n.subject_id AND m.project_id"+in+")"+
		" WHEN 'memory_proposals' THEN n.subject_id"+in+
		" ELSE "+noticeProject+" IN (SELECT '' UNION ALL SELECT value FROM json_each(?)) END", args...)
}
