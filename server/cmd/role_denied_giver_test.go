package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// A Deny on one machine or instance area holds for what someone gives too: they can't put the permission in a second
// account's hands, by giving it their role or by adding the permission to a role it holds (ADR 0151).
func TestRoles_ADenyOnAMachineOrAnArea_HoldsForWhatTheDeniedPersonGives(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, kind, id string
		denied         permissions.Action
		to             access.Targets
	}{
		{"by name on a machine", "machine", machineM1, permissions.MachinesDeploy, access.Targets{UserIDs: []string{uManager}}},
		{"See by name on a machine", "machine", machineM1, permissions.MachinesSee, access.Targets{UserIDs: []string{uManager}}},
		{"by name on an instance area", "instance_area", permissions.SignInProviders, permissions.InstanceWrite, access.Targets{UserIDs: []string{uManager}}},
		{"by a role on an instance area", "instance_area", permissions.SignInProviders, permissions.InstanceWrite, access.Targets{RoleIDs: []string{"role-ops"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx, now := t.Context(), time.Now()
			ops := grant("members:write", "roles:write", "machines:deploy", "instance:write")
			for _, r := range []*roles.Role{{ID: "role-ops", Name: "Ops", Permissions: ops}, {ID: "role-second", Name: "Second"}} {
				r.WorkspaceID, r.CreatedAt, r.UpdatedAt = wsDefault, now, now
				require.NoError(t, f.store.Roles.Create(ctx, r))
			}
			withMachineM1(t, f, "role-ops", "role-second")
			s := f.svc.tenancySvc
			require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, uManager, []string{"role-ops"}, []string{"role-manager"}))
			require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, uPlain, []string{"role-second"}, nil))
			give := func() error {
				return s.UpdateMemberRoles(as(uManager), uManager, wsDefault, uPlain, []string{"role-ops"}, nil)
			}
			widen := func() error {
				_, err := f.svc.rolesSvc.Update(as(uManager), wsDefault, "role-second", uManager, "Second", nil, grant("machines:deploy", "instance:write"), nil, nil)
				return err
			}
			rule := func(state string) {
				require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, tc.kind, []string{tc.id}, tc.to, []permissions.Action{tc.denied}, state))
			}

			rule(access.StateDeny)
			require.ErrorIs(t, give(), apperrs.ErrForbidden)
			require.ErrorIs(t, widen(), apperrs.ErrForbidden)
			_, err := f.store.Settings.Set(ctx, "https://nexul.example.com")
			require.NoError(t, err)
			_, err = f.svc.invitationSvc.Create(as(uManager), uManager, tenancy.CreateInvitationInput{Grants: []*tenancy.InvitationGrant{{WorkspaceID: wsDefault, RoleID: "role-ops"}}})
			require.ErrorIs(t, err, apperrs.ErrForbidden)

			rule(access.StateFallback)
			require.NoError(t, widen(), "with the Deny lifted they give what they hold")
			require.NoError(t, give())
		})
	}
}

// A machine the giver can't see stops them only by denying See or the action itself: a tick left without See, whatever it
// says about another action, does not. The refusal says a machine may be the reason and never which.
func TestRoles_AMachineTheGiverCannotSee_CountsOnlyByItsDeny(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		action  permissions.Action
		state   string
		refused bool
	}{
		{"a Deny on Run commands", permissions.MachinesShell, access.StateDeny, false},
		{"an Allow on Deploy to", permissions.MachinesDeploy, access.StateAllow, false},
		{"a Deny on Deploy to", permissions.MachinesDeploy, access.StateDeny, true},
		{"a Deny on See", permissions.MachinesSee, access.StateDeny, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx, now := t.Context(), time.Now()
			for _, r := range []*roles.Role{{ID: "role-ops", Name: "Ops", Permissions: grant("members:write", "machines:deploy")}, {ID: "role-devops", Name: "DevOps", Permissions: grant("machines:deploy")}} {
				r.WorkspaceID, r.CreatedAt, r.UpdatedAt = wsDefault, now, now
				require.NoError(t, f.store.Roles.Create(ctx, r))
			}
			withMachineM1(t, f)
			s := f.svc.tenancySvc
			require.NoError(t, s.UpdateMemberRoles(as(uOwner), uOwner, wsDefault, uManager, []string{"role-ops"}, nil))
			require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "machine", []string{machineM1}, access.Targets{RoleIDs: []string{"role-ops"}}, []permissions.Action{tc.action}, tc.state))

			err := s.UpdateMemberRoles(as(uManager), uManager, wsDefault, uPlain, []string{"role-devops"}, nil)
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			require.ErrorContains(t, err, "one you can't see included")
			require.NotContains(t, err.Error(), machineM1)
		})
	}
}
