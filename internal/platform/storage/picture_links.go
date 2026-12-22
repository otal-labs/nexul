package storage

import (
	"context"
	"fmt"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/still"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

// pictureLinks keeps the link each uploaded picture is served at, because naming a picture's version reads all of it
// and every request reads the row of the person who made it. A commit that changes a user drops them all.
type pictureLinks struct {
	committed *sqlcgen.Queries
	users     *wake.Broadcast
	mu        sync.Mutex
	fence     <-chan struct{}
	kept      map[string]pictureLink
}

// pictureLink is the link of the picture a row had at bytes and updatedAt; a row that says otherwise has another one.
type pictureLink struct {
	bytes, updatedAt int64
	link             string
}

// of is the link of the picture of the row read through q, empty when the row has none. A transaction may undo what it
// reads, so it neither takes a kept link nor leaves one.
func (p *pictureLinks) of(ctx context.Context, q *sqlcgen.Queries, id string, bytes, updatedAt int64) (string, error) {
	if bytes <= 0 {
		return "", nil
	}
	if q != p.committed {
		return readPictureLink(ctx, q, id)
	}
	fence, kept := p.get(id)
	if kept.link != "" && kept.bytes == bytes && kept.updatedAt == updatedAt {
		return kept.link, nil
	}
	link, err := readPictureLink(ctx, q, id)
	if err != nil || link == "" {
		return "", err
	}
	p.put(fence, id, pictureLink{bytes: bytes, updatedAt: updatedAt, link: link})
	return link, nil
}

func readPictureLink(ctx context.Context, q *sqlcgen.Queries, id string) (string, error) {
	picture, err := q.GetUserPicture(ctx, id)
	if err != nil {
		return "", fmt.Errorf("get picture of %s: %w", id, notFoundIfNoRows(err))
	}
	if picture.String == "" {
		return "", nil
	}
	return still.PersonLink(id, picture.String), nil
}

func (p *pictureLinks) get(id string) (<-chan struct{}, pictureLink) {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.fence:
		p.fence, p.kept = nil, nil
	default:
	}
	if p.fence == nil {
		p.fence, p.kept = p.users.Next(), map[string]pictureLink{}
	}
	return p.fence, p.kept[id]
}

// put keeps a link read under fence; one read before a commit seen since is thrown away.
func (p *pictureLinks) put(fence <-chan struct{}, id string, l pictureLink) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if fence == p.fence {
		p.kept[id] = l
	}
}
