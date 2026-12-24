package main

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestOwnership_CrashAndErrorTicketsTakeTheirDeveloperAndStartNoDeveloperSetMoment walks ownership through the wired
// services: only stacks:write sets it, a service crash's ticket goes to the service's rule, an error's to its path's,
// each filed by the instance with its developer already on it, so no developer-set moment can start an auto play.
func TestOwnership_CrashAndErrorTicketsTakeTheirDeveloperAndStartNoDeveloperSetMoment(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f, "role-reader")
	d := f.svc.deploySvc
	switchCrashTickets(t, f, f.stack, true)
	own := deploy.Ownership{Owner: uOwner, Rules: []deploy.OwnerRule{{Service: "web", Owner: uWriter}, {Path: "*.py", Owner: uOwner}}}

	_, err := d.UpdateOwnership(as(uReader), f.stack, own)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading a stack doesn't set who its tickets go to")
	_, err = d.UpdateOwnership(as(uOwner), f.stack, deploy.Ownership{Owner: uOutsider})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "someone outside the project can't own its stack")
	_, err = d.UpdateOwnership(as(uOwner), f.stack, own)
	require.NoError(t, err)

	require.NoError(t, d.HandleContainerStopped(context.Background(), crashEvent(t, deploy.TopicContainerStopped, f.stack, "o1")))
	ts := projectTickets(t, f)
	crash := ts[slices.IndexFunc(ts, func(tk *tickets.Ticket) bool { return strings.Contains(tk.Title, "web crashed") })]
	assert.Equal(t, uWriter, crash.Developer)
	assert.Contains(t, crash.Body, "Developer u-writer, from this stack's ownership: the rule for service `web`.")
	assert.Empty(t, crash.Reporter.Login, "filed by the instance, whose tickets start no auto play")

	tr, err := f.svc.crashIntakeSvc.SetTracking(as(uOwner), f.stack, true)
	require.NoError(t, err)
	u, err := url.Parse(tr.DSN)
	require.NoError(t, err)
	rec := postEnvelope(t, crashintake.NewEnvelopeHandler(f.svc.crashIntakeSvc).Routes(), tr.DSN, u.User.Username(), sentryEnvelope(t, "KeyError", 1))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	ts = projectTickets(t, f)
	errTicket := ts[slices.IndexFunc(ts, func(tk *tickets.Ticket) bool { return strings.Contains(tk.Title, "KeyError") })]
	assert.Equal(t, uOwner, errTicket.Developer)
	assert.Contains(t, errTicket.Body, "from this stack's ownership: the rule for path `*.py`, matched against the file this error's report names.")
	assert.Equal(t, tickets.ActorKindAutomation, errTicket.Reporter.Kind)

	now := time.Now()
	require.NoError(t, f.store.Workspaces.Create(t.Context(), &tenancy.Workspace{ID: "ws-elsewhere", Name: "Elsewhere", Slug: "elsewhere", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-elsewhere", WorkspaceID: "ws-elsewhere", Name: "Elsewhere", CreatedAt: now, UpdatedAt: now}))
	_, err = d.UpdateOwnership(as(uOwner), f.stack, deploy.Ownership{OwnerRole: "role-elsewhere"})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "another workspace's role can't own this stack, nor is it named")
	assert.NotContains(t, err.Error(), "Elsewhere")
	v, err := d.UpdateOwnership(as(uOwner), f.stack, deploy.Ownership{OwnerRole: "role-writer"})
	require.NoError(t, err)
	assert.Equal(t, []deploy.RoleRota{{ID: "role-writer", Name: "Writer", OnNow: uWriter}}, v.Roles, "its one holder has every turn")

	assert.Zero(t, outboxCount(t, f.db, tickets.TopicDeveloperChanged), "the developer comes with ticket.created, never as a later change")
}
