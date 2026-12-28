package docs

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// A link lives ShareDays days unless its maker picks 1 to MaxShareDays, and a doc holds at most maxLiveLinks at once.
const (
	ShareDays    = 30
	MaxShareDays = 365
	maxLiveLinks = 20
)

// ShareLink is a doc's read-only link for anyone who holds it (ADR 0261); only its secret's hash is kept.
type ShareLink struct {
	ID        string    `json:"id"`
	DocID     string    `json:"doc_id"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
	// LastUsedOn is the last day (UTC, YYYY-MM-DD) someone opened it, empty until someone does.
	LastUsedOn string `json:"last_used_on"`
}

// CreatedShareLink is the one answer that holds the link itself: only its hash is kept, so nothing shows it again.
type CreatedShareLink struct {
	ShareLink
	URL string `json:"url"`
}

// SharedDoc is the doc a live link opens, with only its id, title, folder, version and edit time.
type SharedDoc struct {
	LinkID     string
	LastUsedOn string
	Doc        *Doc
}

// ShareLinkRepo keeps share links.
type ShareLinkRepo interface {
	CreateShareLink(ctx context.Context, l *ShareLink, tokenHash []byte, evts ...eventbus.OutboxEvent) error
	// ShareLinks returns up to limit of the doc's links unexpired at now, oldest first.
	ShareLinks(ctx context.Context, docID string, now time.Time, limit int) ([]*ShareLink, error)
	// DeleteShareLink reports false when the doc has no such link.
	DeleteShareLink(ctx context.Context, docID, id string, evts ...eventbus.OutboxEvent) (bool, error)
	// SharedDoc reads the doc a live link opens; ErrNotFound for an unknown or expired link, an archived or trashed
	// doc, or an archived workspace.
	SharedDoc(ctx context.Context, tokenHash []byte, now time.Time) (*SharedDoc, error)
	// TouchShareLink stamps the day the link was last opened.
	TouchShareLink(ctx context.Context, id, day string) error
}

// shareToken is a link's secret: 43 base64url characters, 256 random bits, a length no site id has.
var shareToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

var errShareLinkOnOwnDevice = fmt.Errorf("%w: create a share link in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// CreateShareLink gives a doc a read-only link anyone holding it can open for days days (0 for ShareDays). It makes
// private writing public, so it takes docs:publish and the person's own web or phone session: a token, an agent's sign-in,
// MCP or viewing as someone can't, as a link minted there lands in a transcript outside the instance.
func (s *Service) CreateShareLink(own identity.OwnDevice, docID string, days int) (*CreatedShareLink, error) {
	ctx := own.Context()
	if s.publishing.Links == nil {
		return nil, fmt.Errorf("%w: share links are not available", apperrs.ErrInvalid)
	}
	if days == 0 {
		days = ShareDays
	}
	if days < 1 || days > MaxShareDays {
		return nil, fmt.Errorf("%w: a link lasts 1 to %d days", apperrs.ErrInvalid, MaxShareDays)
	}
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, err
	}
	if err := s.requireDocPublish(ctx, d); err != nil {
		return nil, err
	}
	if d.Archived {
		return nil, fmt.Errorf("%w: doc %s is archived; restore it first", apperrs.ErrInvalid, d.ID)
	}
	defer s.sharing.Take(d.ID)()
	now := s.now().UTC()
	live, err := s.publishing.Links.ShareLinks(ctx, d.ID, now, maxLiveLinks)
	if err != nil {
		return nil, fmt.Errorf("share links of doc %s: %w", d.ID, err)
	}
	if len(live) >= maxLiveLinks {
		return nil, fmt.Errorf("%w: doc %s already has %d live links; revoke one first", apperrs.ErrInvalid, d.ID, maxLiveLinks)
	}
	token := crypto.RandomToken(32)
	redact.Learn(token)
	hash := sha256.Sum256([]byte(token))
	l := &ShareLink{ID: ids.New(), DocID: d.ID, CreatedBy: identity.ActorID(ctx), CreatedAt: now, ExpiresAt: now.AddDate(0, 0, days)}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicShareLinkCreated, Payload: ShareLinkEvent{Link: *l, ProjectID: d.ProjectID, ActorID: l.CreatedBy}}
	if err := s.publishing.Links.CreateShareLink(ctx, l, hash[:], evt); err != nil {
		return nil, fmt.Errorf("create share link of doc %s: %w", d.ID, err)
	}
	created := &CreatedShareLink{ShareLink: *l, URL: s.siteURL(ctx, token)}
	if created.URL == "" {
		created.URL = PublicPath + token + "/"
	}
	return created, nil
}

// ShareLinks lists a doc's live links, without their secrets, to anyone who reads the doc.
func (s *Service) ShareLinks(ctx context.Context, docID string) ([]*ShareLink, error) {
	d, err := s.Get(ctx, docID)
	if err != nil {
		return nil, err
	}
	if s.publishing.Links == nil {
		return []*ShareLink{}, nil
	}
	links, err := s.publishing.Links.ShareLinks(ctx, d.ID, s.now().UTC(), maxLiveLinks)
	if err != nil {
		return nil, fmt.Errorf("share links of doc %s: %w", d.ID, err)
	}
	return links, nil
}

// RevokeShareLink kills a link at once (docs:publish): its next request answers as a missing page.
func (s *Service) RevokeShareLink(ctx context.Context, docID, linkID string) error {
	if s.publishing.Links == nil {
		return fmt.Errorf("share link %s: %w", linkID, apperrs.ErrNotFound)
	}
	d, err := s.Get(ctx, docID)
	if err != nil {
		return err
	}
	if err := s.requireDocPublish(ctx, d); err != nil {
		return err
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicShareLinkRevoked, Payload: ShareLinkRevokedEvent{Link: ShareLinkRef{ID: linkID, DocID: d.ID}, ProjectID: d.ProjectID, ActorID: identity.ActorID(ctx)}}
	found, err := s.publishing.Links.DeleteShareLink(ctx, d.ID, linkID, evt)
	if err != nil {
		return fmt.Errorf("revoke share link %s: %w", linkID, err)
	}
	if !found {
		return fmt.Errorf("share link %s of doc %s: %w", linkID, d.ID, apperrs.ErrNotFound)
	}
	return nil
}

// requireLinksRevived refuses bringing an archived or trashed doc back to anyone without docs:publish while it has a
// live link: that link opens it again.
func (s *Service) requireLinksRevived(ctx context.Context, d *Doc) error {
	if s.publishing.Links == nil {
		return nil
	}
	live, err := s.publishing.Links.ShareLinks(ctx, d.ID, s.now().UTC(), 1)
	if err != nil {
		return fmt.Errorf("share links of doc %s: %w", d.ID, err)
	}
	if len(live) == 0 {
		return nil
	}
	publishes, err := permissions.ToldOf(ctx, func(ctx context.Context) (bool, error) {
		return s.publisher(ctx) && s.canPublishDoc(ctx, d), nil
	})
	if err != nil || publishes {
		return err
	}
	return fmt.Errorf("%w: this doc has a live share link, so restoring it makes it public again; that takes docs:publish, or revoke the link first", apperrs.ErrForbidden)
}

// requireDocPublish is docs:publish on the doc by its own rules, as every per-doc verb is, for a caller that may publish.
func (s *Service) requireDocPublish(ctx context.Context, d *Doc) error {
	if !s.publisher(ctx) {
		return fmt.Errorf("%w: sharing a doc publicly takes docs:publish, and this credential doesn't carry it", apperrs.ErrForbidden)
	}
	return s.require(ctx, d.ID, permissions.DocsPublish)
}

// canPublishDoc is docs:publish on the doc by its own rules, read as if out of the trash for a doc still in it.
func (s *Service) canPublishDoc(ctx context.Context, d *Doc) bool {
	if d.DeletedAt == nil {
		return s.can(ctx, d.ID, permissions.DocsPublish)
	}
	return s.access != nil && s.access.CanBeforeTrash(ctx, identity.ActorID(ctx), d.ID, permissions.DocsPublish)
}

// publisher is a call a person stands behind whose credential may publish: a scoped token needs the docs:publish scope
// itself, whatever its creator may do, and a call with no person behind it, such as a shipped automation's, never may, nor a run whose words
// no person has read.
func (s *Service) publisher(ctx context.Context) bool {
	actor, ok := identity.ActorFromCtx(ctx)
	return !s.writesPrivately(ctx) && ok && actor.ID != "" && (actor.Scopes == nil || slices.Contains(actor.Scopes, string(permissions.DocsPublish)))
}

// ownSession is a person on their own device session, and not over MCP.
func ownSession(ctx context.Context) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return ctx.Value(viaMCPKey{}) == nil && a.OnOwnDevice()
}

// sharedSite is the one-page site a live link opens, and stamps the day it was opened, at most one write a day a link.
func (s *Service) sharedSite(ctx context.Context, token string) (*Site, error) {
	notFound := fmt.Errorf("share link: %w", apperrs.ErrNotFound)
	if s.publishing.Links == nil {
		return nil, notFound
	}
	hash := sha256.Sum256([]byte(token))
	now := s.now().UTC()
	sd, err := s.publishing.Links.SharedDoc(ctx, hash[:], now)
	if err != nil {
		return nil, fmt.Errorf("share link: %w", err)
	}
	if day := now.Format(time.DateOnly); sd.LastUsedOn != day {
		if err := s.publishing.Links.TouchShareLink(ctx, sd.LinkID, day); err != nil {
			return nil, fmt.Errorf("stamp share link %s: %w", sd.LinkID, err)
		}
	}
	path := PublicPath + token + "/"
	return &Site{ID: sd.LinkID, Name: strings.TrimSpace(sd.Doc.Title), Base: path, Path: path, Pages: []*Doc{sd.Doc}, Link: true, docID: sd.Doc.ID}, nil
}
