package tickets

import (
	"regexp"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// EvidenceChecklist is the ticket.evidence_changed cause of a ticked or unticked done line.
const EvidenceChecklist = "checklist"

// DoneHeading opens the section a ticket type's definition of done is copied into (ADR 0258).
const DoneHeading = "## Definition of done"

// Checklist is how many of a ticket's definition-of-done lines are ticked, out of all it has.
type Checklist struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

var (
	doneSection = regexp.MustCompile(`(?im)^#{1,6}[ \t]+definition of done[ \t]*$`)
	nextHeading = regexp.MustCompile(`(?m)^#{1,6}[ \t]`)
	taskLine    = regexp.MustCompile(`(?m)^[ \t]*[-*+][ \t]+\[([ xX])\](?:[ \t]|$)`)
	fenceLine   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
)

// outsideFences blanks every line of a fenced code block, so a heading or tick inside text a stranger sent, such as a
// mail, is never read as the team's.
func outsideFences(body string) string {
	lines := strings.Split(body, "\n")
	open := ""
	for i, l := range lines {
		m := fenceLine.FindStringSubmatch(l)
		switch {
		case open == "" && m != nil:
			open, lines[i] = m[1], ""
		case open != "" && m != nil && m[1][0] == open[0] && len(m[1]) >= len(open) && strings.TrimSpace(l[len(m[0]):]) == "":
			open, lines[i] = "", ""
		case open != "":
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// checklistOf counts the task lines under a body's Definition of done heading; nil when it has none.
func checklistOf(body string) *Checklist {
	body = outsideFences(body)
	loc := doneSection.FindStringIndex(body)
	if loc == nil {
		return nil
	}
	rest := body[loc[1]:]
	if next := nextHeading.FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	c := &Checklist{}
	for _, m := range taskLine.FindAllStringSubmatch(rest, -1) {
		c.Total++
		if m[1] != " " {
			c.Done++
		}
	}
	if c.Total == 0 {
		return nil
	}
	return c
}

// withChecklist appends a type's definition of done to a new ticket's body once; a body already carrying the
// section, written by hand or by an agent, keeps its own.
func withChecklist(body string, lines []string) string {
	if len(lines) == 0 || doneSection.MatchString(outsideFences(body)) {
		return body
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(body, "\n"))
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString(DoneHeading + "\n\n")
	for _, l := range lines {
		b.WriteString("- [ ] " + l + "\n")
	}
	return b.String()
}

// checklistMoved is ticket.evidence_changed for a body write that ticks, unticks, adds or drops a done line, so open
// pages and boards reread the block.
func (s *Service) checklistMoved(t Ticket, before string) []eventbus.OutboxEvent {
	was, now := checklistOf(before), checklistOf(t.Body)
	if !s.evidenceWired() || (was == nil) == (now == nil) && (was == nil || *was == *now) {
		return nil
	}
	return []eventbus.OutboxEvent{evidenceChanged(t.ID, t.ProjectID, EvidenceChecklist, "")}
}
