package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/hostcred"
)

const (
	// ownerLinkPrefix keeps the two uses of the connect codes' table apart: a phone's code has no prefix, so neither opens
	// what the other does.
	ownerLinkPrefix = "nxo_"
	ownerLinkTTL    = 15 * time.Minute
	// ownerLinkPath is the web page the link opens. The token follows it as a fragment, which no browser sends and no log holds.
	ownerLinkPath = "/login/owner#"
)

var (
	errOwnerLinkGone      = apperrs.WithCode("invalid_code", fmt.Errorf("%w: this sign-in link was used, has expired, or a newer one was made", apperrs.ErrInvalid))
	errOwnerLinkThrottled = fmt.Errorf("%w: too many wrong sign-in links, try again in 10 minutes", apperrs.ErrRateLimited)
	errOwnerLinkUnwired   = fmt.Errorf("%w: owner links are not configured", apperrs.ErrUnauthorized)
	errNoOwnerToLink      = fmt.Errorf("%w: this instance has no active Owner to make a link for; if it was never set up, open it and finish the setup", apperrs.ErrNotFound)
)

// OwnerLinkStore is what an Owner's sign-in link needs beside the connect codes' table it is kept in (ADR 0602).
type OwnerLinkStore interface {
	// InstanceOwners is every active account holding the instance's own workspace's Owner role.
	InstanceOwners(ctx context.Context) ([]*User, error)
	// OwnerLinkMade and OwnerLinkUsed write the audit row of a link for owner.
	OwnerLinkMade(ctx context.Context, owner *User) error
	OwnerLinkUsed(ctx context.Context, owner *User) error
}

// OwnerLink is one sign-in link, told once. Path is the part to put after an address of the instance.
type OwnerLink struct {
	Owner       *User
	InstanceURL string
	Path        string
	ExpiresAt   time.Time
}

// OwnersToLink is who an owner link can be made for, by login.
func (s *Service) OwnersToLink(ctx context.Context) ([]*User, error) {
	if s.cfg.OwnerLinks == nil {
		return nil, errOwnerLinkUnwired
	}
	owners, err := s.cfg.OwnerLinks.InstanceOwners(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the instance's owners: %w", err)
	}
	if len(owners) == 0 {
		return nil, errNoOwnerToLink
	}
	slices.SortFunc(owners, func(a, b *User) int { return strings.Compare(a.Login, b.Login) })
	return owners, nil
}

// MintOwnerLink makes the one live sign-in link of the Owner called login, who may be left out while there is only one. The
// caller is whoever holds the machine the database is on, which is all the proof there is (ADR 0602).
func (s *Service) MintOwnerLink(ctx context.Context, login string) (OwnerLink, error) {
	owners, err := s.OwnersToLink(ctx)
	if err != nil {
		return OwnerLink{}, err
	}
	owner, err := pickOwner(owners, strings.TrimSpace(login))
	if err != nil {
		return OwnerLink{}, err
	}
	// Written first, so no link exists that the audit log doesn't tell of.
	if err := s.cfg.OwnerLinks.OwnerLinkMade(ctx, owner); err != nil {
		return OwnerLink{}, fmt.Errorf("record the link: %w", err)
	}
	raw, hash := hostcred.MintCredential(ownerLinkPrefix)
	now := s.cfg.Now().UTC()
	expires := now.Add(ownerLinkTTL)
	if err := s.cfg.ConnectCodes.ReplaceConnectCode(ctx, owner.ID, hash, "", false, now, expires); err != nil {
		return OwnerLink{}, fmt.Errorf("store the link: %w", err)
	}
	return OwnerLink{Owner: owner, InstanceURL: strings.TrimSuffix(s.InstanceURL(ctx), "/"), Path: ownerLinkPath + raw, ExpiresAt: expires}, nil
}

func pickOwner(owners []*User, login string) (*User, error) {
	if login == "" && len(owners) == 1 {
		return owners[0], nil
	}
	logins := make([]string, len(owners))
	for i, o := range owners {
		logins[i] = o.Login
		if login != "" && strings.EqualFold(o.Login, login) {
			return o, nil
		}
	}
	if login == "" {
		return nil, fmt.Errorf("%w: several people are Owner: %s; say whose link with --owner", apperrs.ErrInvalid, strings.Join(logins, ", "))
	}
	return nil, fmt.Errorf("%w: %s is no active Owner of this instance; an Owner is %s", apperrs.ErrNotFound, login, strings.Join(logins, " or "))
}

// RedeemOwnerLink trades a link's token for an ordinary session of its Owner, throttled per addr with the connect codes.
func (s *Service) RedeemOwnerLink(ctx context.Context, addr, token string) (string, error) {
	if s.cfg.OwnerLinks == nil || s.cfg.ConnectCodes == nil {
		return "", errOwnerLinkUnwired
	}
	now := s.cfg.Now()
	if s.exchanges.blocked(addr, now) {
		return "", errOwnerLinkThrottled
	}
	token = strings.TrimSpace(token)
	if !strings.HasPrefix(token, ownerLinkPrefix) {
		s.exchanges.fail(addr, now)
		return "", errOwnerLinkGone
	}
	userID, _, err := s.cfg.ConnectCodes.ConsumeConnectCode(ctx, crypto.Digest(token), now)
	if errors.Is(err, apperrs.ErrNotFound) {
		s.exchanges.fail(addr, now)
		return "", errOwnerLinkGone
	}
	if err != nil {
		return "", fmt.Errorf("take the owner link: %w", err)
	}
	owners, err := s.cfg.OwnerLinks.InstanceOwners(ctx)
	if err != nil {
		return "", fmt.Errorf("list the instance's owners: %w", err)
	}
	// Disabled or no Owner any more since the link was made.
	i := slices.IndexFunc(owners, func(o *User) bool { return o.ID == userID })
	if i < 0 {
		return "", errOwnerLinkGone
	}
	if err := s.cfg.OwnerLinks.OwnerLinkUsed(ctx, owners[i]); err != nil {
		return "", fmt.Errorf("record the sign-in: %w", err)
	}
	return s.CreateSession(ctx, userID)
}
