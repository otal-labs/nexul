package storage

import (
	"strings"
	"testing"

	"github.com/otal-labs/nexul/internal/platform/cjk"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// same is a filter value with the same shape as v (empty or blank, the current cycle, or set) but different text. A text with
// Chinese, Japanese or Korean in it is a shape of its own, which asks that index first (ADR 0600).
func same(v string) string {
	if strings.TrimSpace(v) == "" || v == tickets.CurrentCycle {
		return v
	}
	if cjk.Has(v) {
		return "字"
	}
	return "v"
}

// FuzzTicketsQuery: a ticket list's and a saved view's filter text reaches SQLite only as bound values, so the SQL
// text is the same for any values of the same shape, and any values run without an SQL error.
func FuzzTicketsQuery(f *testing.F) {
	f.Add(`"x' OR 1=1 --`, "NEAR(a b)", "2026-01-01", "') UNION SELECT", "current", "web-12", `"`, "a*b")
	f.Add("登录' OR 1=1 --", "超时 NEAR(a b)", "2026-01-01", "字", "current", `"登录" x`, "字", "a*b")
	f.Add("", "", "", "", "", "", "", "")
	db := newTestDB(f)
	f.Fuzz(func(t *testing.T, query, similar, due, status, category, search, label, developer string) {
		build := func(m func(string) string) pageQuery {
			cat, dev := m(category), m(developer)
			filter := tickets.TicketFilter{
				Query: m(query), SimilarTo: m(similar), DueFrom: m(due), DueTo: m(due), StatusID: m(status), CategoryID: &cat,
				Developer: &dev, IDs: []string{m(label)}, ParentID: m(status), ReleaseID: m(label), WorkspaceID: m(search),
				WaitingOn: m(developer), Priorities: []tickets.Priority{tickets.PriorityNone}, Ready: true, BlockedOnly: true,
				View: tickets.ViewFilter{Search: m(search), Labels: []string{m(label)}, StatusIDs: []string{m(status)}, TypeID: m(label), Developers: []string{m(developer)}},
			}
			return ticketsQuery(filter, tickets.TicketScope{ProjectIDs: []string{m(status)}})
		}
		real, shaped := build(func(s string) string { return s }), build(same)
		realSQL, _ := real.window(paging.Window{Limit: 10})
		shapedSQL, _ := shaped.window(paging.Window{Limit: 10})
		if realSQL != shapedSQL {
			t.Fatalf("the filter's text changed the SQL:\n%s\n%s", realSQL, shapedSQL)
		}
		if _, _, err := real.page(t.Context(), db, paging.Window{Limit: 10}); err != nil && !strings.Contains(err.Error(), "context") {
			t.Fatalf("filter values broke the query: %v", err)
		}
	})
}
