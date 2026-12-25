package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// fakeOwnerLinks holds the instance's Owners and every audit row a link wrote.
type fakeOwnerLinks struct {
	owners []*User
	rows   []string
	err    error
}

func (f *fakeOwnerLinks) InstanceOwners(context.Context) ([]*User, error) { return f.owners, nil }

func (f *fakeOwnerLinks) OwnerLinkMade(_ context.Context, o *User) error {
	return f.record("made " + o.Login)
}

func (f *fakeOwnerLinks) OwnerLinkUsed(_ context.Context, o *User) error {
	return f.record("used " + o.Login)
}

func (f *fakeOwnerLinks) record(row string) error {
	if f.err == nil {
		f.rows = append(f.rows, row)
	}
	return f.err
}

func newOwnerLinkHarness(t *testing.T) (*Service, *fakeOwnerLinks, *User) {
	t.Helper()
	s, _, id := newConnectHarness(t)
	owner, err := s.cfg.Users.GetUserByID(t.Context(), id)
	require.NoError(t, err)
	links := &fakeOwnerLinks{owners: []*User{owner}}
	s.cfg.OwnerLinks = links
	return s, links, owner
}

func tokenOf(link OwnerLink) string { return link.Path[len(ownerLinkPath):] }

func TestMintOwnerLink_WhoseLink(t *testing.T) {
	s, links, owner := newOwnerLinkHarness(t)
	bob := &User{ID: "u-bob", Login: "bob"}
	for name, tt := range map[string]struct {
		owners  []*User
		login   string
		want    string
		wantErr error
		says    string
	}{
		"no Owner yet":            {wantErr: apperrs.ErrNotFound, says: "finish the setup"},
		"the only one":            {owners: []*User{owner}, want: owner.Login},
		"several and none named":  {owners: []*User{owner, bob}, wantErr: apperrs.ErrInvalid, says: "bob"},
		"several and one named":   {owners: []*User{owner, bob}, login: " BOB ", want: "bob"},
		"someone who is no Owner": {owners: []*User{owner}, login: "mallory", wantErr: apperrs.ErrNotFound, says: "mallory"},
	} {
		t.Run(name, func(t *testing.T) {
			links.owners = tt.owners
			link, err := s.MintOwnerLink(t.Context(), tt.login)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				assert.ErrorContains(t, err, tt.says)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, link.Owner.Login)
		})
	}
}

func TestMintOwnerLink_WhenTheAuditRowCannotBeWritten_MakesNone(t *testing.T) {
	s, links, _ := newOwnerLinkHarness(t)
	links.err = errors.New("disk full")
	_, err := s.MintOwnerLink(t.Context(), "")
	require.ErrorContains(t, err, "disk full")
	assert.Zero(t, s.cfg.ConnectCodes.(*fakeConnectCodes).replace)
}

// Each way a link ends, and that nothing about it but its own token opens it.
func TestRedeemOwnerLink_SignsInOnceAndOnlyWhileTheLinkIsGood(t *testing.T) {
	for name, tt := range map[string]struct {
		spoil func(t *testing.T, s *Service, links *fakeOwnerLinks, link *OwnerLink)
		want  error
	}{
		"a good one": {spoil: func(*testing.T, *Service, *fakeOwnerLinks, *OwnerLink) {}},
		"used before": {want: errOwnerLinkGone, spoil: func(t *testing.T, s *Service, _ *fakeOwnerLinks, link *OwnerLink) {
			_, err := s.RedeemOwnerLink(t.Context(), "192.0.2.9", tokenOf(*link))
			require.NoError(t, err)
		}},
		"15 minutes old": {want: errOwnerLinkGone, spoil: func(_ *testing.T, s *Service, _ *fakeOwnerLinks, _ *OwnerLink) {
			at := s.cfg.Now().Add(ownerLinkTTL)
			s.cfg.Now = func() time.Time { return at }
		}},
		"a newer one made": {want: errOwnerLinkGone, spoil: func(t *testing.T, s *Service, _ *fakeOwnerLinks, _ *OwnerLink) {
			_, err := s.MintOwnerLink(t.Context(), "")
			require.NoError(t, err)
		}},
		"no Owner or disabled since": {want: errOwnerLinkGone, spoil: func(_ *testing.T, _ *Service, links *fakeOwnerLinks, _ *OwnerLink) {
			links.owners = nil
		}},
		"a phone's code in its place": {want: errOwnerLinkGone, spoil: func(t *testing.T, s *Service, _ *fakeOwnerLinks, link *OwnerLink) {
			code, err := s.IssueConnectCode(t.Context(), link.Owner.ID, "")
			require.NoError(t, err)
			link.Path = ownerLinkPath + normalizeConnectCode(code.Code)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s, links, owner := newOwnerLinkHarness(t)
			link, err := s.MintOwnerLink(t.Context(), "")
			require.NoError(t, err)
			tt.spoil(t, s, links, &link)
			before := len(links.rows)
			token, err := s.RedeemOwnerLink(t.Context(), "192.0.2.1", tokenOf(link))
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				assert.Len(t, links.rows, before, "a refused link signs nobody in, and says nothing of it")
				return
			}
			require.NoError(t, err)
			user, _, err := s.AuthenticateSession(t.Context(), token, "")
			require.NoError(t, err)
			assert.Equal(t, owner.ID, user.ID)
			assert.Equal(t, []string{"made " + owner.Login, "used " + owner.Login}, links.rows)
		})
	}
}

func TestRedeemOwnerLink_AsAPhonesCode_IsRefused(t *testing.T) {
	s, _, _ := newOwnerLinkHarness(t)
	link, err := s.MintOwnerLink(t.Context(), "")
	require.NoError(t, err)
	_, err = s.ExchangeConnectCode(t.Context(), "192.0.2.1", tokenOf(link), ConnectDevice{})
	require.ErrorIs(t, err, errInvalidConnectCode)
}

func TestRedeemOwnerLink_WrongOnesFromOneAddress_AreHeldOff(t *testing.T) {
	s, _, _ := newOwnerLinkHarness(t)
	for range exchangeMaxFailures {
		_, err := s.RedeemOwnerLink(t.Context(), "192.0.2.1", ownerLinkPrefix+"guess")
		require.ErrorIs(t, err, errOwnerLinkGone)
	}
	link, err := s.MintOwnerLink(t.Context(), "")
	require.NoError(t, err)
	_, err = s.RedeemOwnerLink(t.Context(), "192.0.2.1", tokenOf(link))
	require.ErrorIs(t, err, apperrs.ErrRateLimited)
	_, err = s.RedeemOwnerLink(t.Context(), "192.0.2.2", tokenOf(link))
	require.NoError(t, err, "someone elsewhere guessing locks no Owner out")
}
