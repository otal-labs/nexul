package docs

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// PublicationRepo persists which folders are published and reads what their sites show.
type PublicationRepo interface {
	// Publications returns the project's published folders by folder id.
	Publications(ctx context.Context, projectID string) (map[string]*Publication, error)
	// PublicationBySite returns the publication with that site id, with its folder's name; ErrNotFound for none.
	PublicationBySite(ctx context.Context, site string) (*Publication, error)
	// SavePublication publishes a folder, or changes only Indexable when it already is.
	SavePublication(ctx context.Context, p *Publication, evts ...eventbus.OutboxEvent) error
	DeletePublication(ctx context.Context, folderID string, evts ...eventbus.OutboxEvent) error
	// PublishedBodies returns the bodies of the docs among ids that are unarchived in the folder.
	PublishedBodies(ctx context.Context, folderID string, ids []string) ([]*Doc, error)
	// PublishedDocs returns up to limit unarchived docs of the folder by title, with only their ids, titles, versions and
	// edit times.
	PublishedDocs(ctx context.Context, folderID string, limit int) ([]*Doc, error)
}

// PublicFile is an attachment as a public site serves it.
type PublicFile struct {
	DocID       string
	Name        string
	ContentType string
	Data        []byte
}

// PublicFiles reads an attachment without a caller, for a published doc that references it; docs never imports
// attachments (ADR 0017).
type PublicFiles interface {
	PublicFile(ctx context.Context, id string) (*PublicFile, error)
}

// Publishing is what publishing folders needs beyond the docs repo.
type Publishing struct {
	Repo  PublicationRepo
	Files PublicFiles
	// Links keeps single docs' share links (ADR 0261); without it no doc can be shared.
	Links ShareLinkRepo
	// InstanceURL is the instance's address, which a site's links are built on.
	InstanceURL func(context.Context) (string, error)
}

// SetPublishing wires publishing; without it a folder can't be published and every site is not found.
func (s *Service) SetPublishing(p Publishing) {
	s.publishing = p
	s.searches = make(chan struct{}, publicSearches)
	s.texts = newPageTexts()
}

// PublicPath is where a site is served on the instance, the site id after it.
const PublicPath = "/pub/"

// siteID is 22 base64url characters, 128 random bits, so one site's address says nothing about another's.
var siteID = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// PublishFolder publishes a folder's docs as a public site (docs:publish), or sets whether search engines may index it
// when it already is. The default folder, which takes every new doc, is never published.
func (s *Service) PublishFolder(ctx context.Context, folderID string, indexable bool) (*Folder, error) {
	f, err := s.publishableFolder(ctx, folderID)
	if err != nil {
		return nil, err
	}
	if f.IsDefault {
		return nil, fmt.Errorf("%w: %s is the project's default folder, where every new doc lands; publish a folder of its own", apperrs.ErrInvalid, f.Name)
	}
	p := f.Public
	if p == nil {
		site, err := newSiteID()
		if err != nil {
			return nil, err
		}
		p = &Publication{FolderID: f.ID, Site: site, PublishedBy: actorID(ctx), PublishedAt: s.now().UTC()}
	}
	p.Indexable = indexable
	p.URL = s.siteURL(ctx, p.Site)
	published := *f
	published.Public = p
	if err := s.publishing.Repo.SavePublication(ctx, p, s.folderChanged(ctx, f, &published)); err != nil {
		return nil, fmt.Errorf("publish folder %s: %w", f.ID, err)
	}
	return &published, nil
}

// UnpublishFolder takes a folder's site down at once (docs:publish); a later publish gets a new address, so an old
// link never comes back. A folder that is not published is returned as it is.
func (s *Service) UnpublishFolder(ctx context.Context, folderID string) (*Folder, error) {
	f, err := s.publishableFolder(ctx, folderID)
	if err != nil {
		return nil, err
	}
	if f.Public == nil {
		return f, nil
	}
	unpublished := *f
	unpublished.Public = nil
	if err := s.publishing.Repo.DeletePublication(ctx, f.ID, s.folderChanged(ctx, f, &unpublished)); err != nil {
		return nil, fmt.Errorf("unpublish folder %s: %w", f.ID, err)
	}
	return &unpublished, nil
}

func (s *Service) folderChanged(ctx context.Context, from, to *Folder) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFolderUpdated, Payload: FolderUpdatedEvent{
		Folder: *to, PreviousName: from.Name, PreviousParentID: from.ParentID, ActorID: actorID(ctx),
	}}
}

// publishableFolder reads a folder with its publication, for a caller holding docs:publish in its project.
func (s *Service) publishableFolder(ctx context.Context, id string) (*Folder, error) {
	if s.publishing.Repo == nil {
		return nil, fmt.Errorf("%w: publishing is not available", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("%w: folder id is required", apperrs.ErrInvalid)
	}
	f, err := s.repo.GetFolder(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get folder %s: %w", id, err)
	}
	if err := s.requireFolderDocs(ctx, f.ProjectID, f.ID, permissions.DocsPublish); err != nil {
		return nil, err
	}
	pubs, err := s.publishing.Repo.Publications(ctx, f.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("publications of project %s: %w", f.ProjectID, err)
	}
	s.withPublications(ctx, []*Folder{f}, pubs)
	return f, nil
}

// requireIntoPublic refuses putting a doc in a published folder, by a create, clone, import, move or restore, to
// anyone without docs:publish: the doc would be public from that moment. A scoped token needs the scope itself, and a
// call with no person behind it, such as a shipped automation's, is refused: nobody chose to publish.
func (s *Service) requireIntoPublic(ctx context.Context, projectID, folderID string) error {
	pubs, err := s.listPublications(ctx, projectID)
	if err != nil {
		return fmt.Errorf("publications of project %s: %w", projectID, err)
	}
	if _, ok := pubs[folderID]; !ok {
		return nil
	}
	if !publisher(ctx) || s.requireFolderDocs(ctx, projectID, folderID, permissions.DocsPublish) != nil {
		return fmt.Errorf("%w: that folder is published as a public site, so a doc in it is public to anyone; putting one there takes docs:publish", apperrs.ErrForbidden)
	}
	return nil
}

// requireFolderDocs is folderDocs for one folder, for a caller who is in its project.
func (s *Service) requireFolderDocs(ctx context.Context, projectID, folderID string, action permissions.Action) error {
	if err := s.requireProject(ctx, projectID, permissions.Member); err != nil {
		return err
	}
	answer, err := s.folderDocs(ctx, projectID, action)
	if err != nil {
		return fmt.Errorf("folder %s: %w", folderID, err)
	}
	return answer(folderID)
}

// folderDocs answers action on each folder of projectID as its rules decide it for a doc with no rule of its own: the
// project's answer, turned by a rule on the folder or one above it. A folder whose docs:read a rule denies is not found.
func (s *Service) folderDocs(ctx context.Context, projectID string, action permissions.Action) (func(folderID string) error, error) {
	if s.access == nil {
		return func(string) error { return permissions.Ungated(ctx) }, nil
	}
	reads, err := s.access.DocsWith(ctx, actorID(ctx), projectID, permissions.DocsRead)
	if err != nil {
		return nil, fmt.Errorf("%s in project %s: %w", permissions.DocsRead, projectID, err)
	}
	reach, err := s.access.DocsWith(ctx, actorID(ctx), projectID, action)
	if err != nil {
		return nil, fmt.Errorf("%s in project %s: %w", action, projectID, err)
	}
	return func(folderID string) error {
		if slices.Contains(reads.DeniedFolders, folderID) {
			return fmt.Errorf("%w: folder %s", apperrs.ErrNotFound, folderID)
		}
		if slices.Contains(reach.AllowedFolders, folderID) || (slices.Contains(reach.ProjectIDs, projectID) && !slices.Contains(reach.DeniedFolders, folderID)) {
			return nil
		}
		return fmt.Errorf("%w: no %s on folder %s", apperrs.ErrForbidden, action, folderID)
	}, nil
}

// withPublications sets each folder's publication with the site's address, none for a folder that is not published.
func (s *Service) withPublications(ctx context.Context, folders []*Folder, pubs map[string]*Publication) {
	for _, f := range folders {
		f.Public = nil
		p, ok := pubs[f.ID]
		if !ok {
			continue
		}
		p.URL = s.siteURL(ctx, p.Site)
		f.Public = p
	}
}

// listPublications reads a project's publications, none when publishing is not wired.
// FolderPublished says whether folderID of projectID is published as a public site; the default folder ("") never is.
func (s *Service) FolderPublished(ctx context.Context, projectID, folderID string) (bool, error) {
	if folderID == "" {
		return false, nil
	}
	pubs, err := s.listPublications(ctx, projectID)
	if err != nil {
		return false, fmt.Errorf("publications of project %s: %w", projectID, err)
	}
	_, ok := pubs[folderID]
	return ok, nil
}

func (s *Service) listPublications(ctx context.Context, projectID string) (map[string]*Publication, error) {
	if s.publishing.Repo == nil {
		return nil, nil
	}
	return s.publishing.Repo.Publications(ctx, projectID)
}

// siteURL is the site's address, empty when the instance has none yet.
func (s *Service) siteURL(ctx context.Context, site string) string {
	if s.publishing.InstanceURL == nil {
		return ""
	}
	base, err := s.publishing.InstanceURL(ctx)
	if err != nil || base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + PublicPath + site + "/"
}

func newSiteID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make site id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// publication resolves a site id from a request, not found for anything that is not a published site.
func (s *Service) publication(ctx context.Context, site string) (*Publication, error) {
	if s.publishing.Repo == nil || !siteID.MatchString(site) {
		return nil, fmt.Errorf("site %s: %w", site, apperrs.ErrNotFound)
	}
	p, err := s.publishing.Repo.PublicationBySite(ctx, site)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("site %s: %w", site, apperrs.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("site %s: %w", site, err)
	}
	return p, nil
}
