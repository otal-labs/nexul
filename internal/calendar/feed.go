package calendar

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// FeedPath is where a calendar app fetches a feed, its secret and ".ics" following (ADR 0264).
const FeedPath = "/api/calendar-feeds/"

// What one fetch reads, so a feed stays small however full the calendar is.
const (
	feedPast        = 31 * 24 * time.Hour
	feedAhead       = 183 * 24 * time.Hour
	maxFeedMeetings = 500
	maxFeedTickets  = 500
	maxFeedEvents   = 1000
	// maxFeedSecret bounds what the fetch hashes; a minted secret is 43 characters.
	maxFeedSecret = 64
)

// FeedRepo stores each person's feed secret, by hash only, and reads what their feed lists.
type FeedRepo interface {
	// FeedCreatedAt is when userID's feed address was made, ErrNotFound when they have none.
	FeedCreatedAt(ctx context.Context, userID string) (time.Time, error)
	// SaveFeed makes or replaces userID's feed secret and writes ev in the same transaction.
	SaveFeed(ctx context.Context, userID, secretHash string, at time.Time, ev eventbus.OutboxEvent) error
	// DeleteFeed switches userID's feed off and writes ev in the same transaction; none is not an error.
	DeleteFeed(ctx context.Context, userID string, ev eventbus.OutboxEvent) error
	// FeedOwner is the person whose feed secret hashes to secretHash and who can still sign in, else ErrNotFound.
	FeedOwner(ctx context.Context, secretHash string) (string, error)
	// FeedMeetings are up to limit uncancelled meetings of workspaceIDs userID organises or has not declined that may
	// fall in the range, each with its invitees.
	FeedMeetings(ctx context.Context, userID string, workspaceIDs []string, f RangeFilter, limit int) ([]*Meeting, error)
	// FeedTickets are up to limit tickets userID develops, due from..to inclusive, in projectIDs and not done.
	FeedTickets(ctx context.Context, userID string, projectIDs []string, from, to string, limit int) ([]FeedTicket, error)
}

// Reach is where a named person may read, so a feed is filtered as them at every fetch.
type Reach interface {
	ProjectsAnywhere(ctx context.Context, userID string, action permissions.Action) (workspaceIDs, projectIDs []string, err error)
}

// FeedTicket is a due ticket as a feed lists it.
type FeedTicket struct {
	ID            string
	WorkspaceSlug string
	Key           string
	Title         string
	DueOn         string
}

// FeedStatus is whether the caller has a feed; URL is set only in the answer that made it, the one time it is shown.
type FeedStatus struct {
	On        bool       `json:"on"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	URL       string     `json:"url,omitempty"`
}

var errFeedOnOwnDevice = fmt.Errorf("%w: a calendar feed address is handed only to a person signed in to Nexul; make or reset it on the Calendar page", apperrs.ErrForbidden)

// feedOwner is the person a feed call acts for, signed in on their own device: a token's access ends when revoked,
// and the standing address it could mint would not.
func feedOwner(ctx context.Context) (string, error) {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID, nil
}

// Feed says whether the caller has a feed and since when.
func (s *Service) Feed(own identity.OwnDevice) (*FeedStatus, error) {
	ctx := own.Context()
	userID, err := feedOwner(ctx)
	if err != nil {
		return nil, err
	}
	at, err := s.feeds.FeedCreatedAt(ctx, userID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &FeedStatus{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read calendar feed: %w", err)
	}
	return &FeedStatus{On: true, CreatedAt: &at}, nil
}

// MakeFeed makes the caller's feed address, or replaces it so the old one stops answering, and shows it this once.
func (s *Service) MakeFeed(own identity.OwnDevice) (*FeedStatus, error) {
	ctx := own.Context()
	userID, err := feedOwner(ctx)
	if err != nil {
		return nil, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("make a calendar feed secret: %w", err)
	}
	secret := base64.RawURLEncoding.EncodeToString(b)
	redact.Learn(secret)
	at := s.now().UTC().Truncate(time.Second)
	if err := s.feeds.SaveFeed(ctx, userID, hashFeedSecret(secret), at, feedChanged(userID, true)); err != nil {
		return nil, fmt.Errorf("save calendar feed: %w", err)
	}
	base, err := s.base(ctx)
	if err != nil {
		return nil, err
	}
	return &FeedStatus{On: true, CreatedAt: &at, URL: base + FeedPath + secret + ".ics"}, nil
}

// DeleteFeed switches the caller's feed off; its address answers as one that never existed.
func (s *Service) DeleteFeed(own identity.OwnDevice) error {
	ctx := own.Context()
	userID, err := feedOwner(ctx)
	if err != nil {
		return err
	}
	if err := s.feeds.DeleteFeed(ctx, userID, feedChanged(userID, false)); err != nil {
		return fmt.Errorf("delete calendar feed: %w", err)
	}
	return nil
}

func hashFeedSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// base is the instance's address without a trailing slash, empty while none is set.
func (s *Service) base(ctx context.Context) (string, error) {
	if s.instanceURL == nil {
		return "", nil
	}
	base, err := s.instanceURL(ctx)
	if err != nil {
		return "", fmt.Errorf("read the instance URL: %w", err)
	}
	return strings.TrimRight(base, "/"), nil
}

// FeedICS renders the feed whose secret this is, read as its owner now: their meetings and the tickets they develop
// that are due, in the projects they may still read. An unknown, rotated or switched-off secret is ErrNotFound alike;
// it is found by its hash, so no comparison runs over the secret itself.
func (s *Service) FeedICS(ctx context.Context, secret string) ([]byte, error) {
	if secret == "" || len(secret) > maxFeedSecret {
		return nil, apperrs.ErrNotFound
	}
	userID, err := s.feeds.FeedOwner(ctx, hashFeedSecret(secret))
	if err != nil {
		return nil, err
	}
	workspaceIDs, projectIDs, err := s.reach.ProjectsAnywhere(ctx, userID, permissions.TicketsRead)
	if err != nil {
		return nil, fmt.Errorf("reach of calendar feed: %w", err)
	}
	now := s.now().UTC()
	window := RangeFilter{From: now.Add(-feedPast), To: now.Add(feedAhead)}
	events, err := s.feedMeetings(ctx, userID, workspaceIDs, window)
	if err != nil {
		return nil, err
	}
	ts, err := s.feeds.FeedTickets(ctx, userID, projectIDs, window.From.Format(time.DateOnly), window.To.Format(time.DateOnly), maxFeedTickets)
	if err != nil {
		return nil, fmt.Errorf("read calendar feed tickets: %w", err)
	}
	base, err := s.base(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range ts {
		day, err := time.Parse(time.DateOnly, t.DueOn)
		if err != nil {
			continue
		}
		e := icsEvent{UID: "ticket-" + t.ID + "@nexul", Summary: "Due: " + t.Key + " " + t.Title, Start: day, End: day.AddDate(0, 0, 1), AllDay: true}
		if base != "" {
			e.URL = base + "/" + t.WorkspaceSlug + "/tickets/" + t.ID
		}
		events = append(events, e)
	}
	return writeICS(now, events[:min(len(events), maxFeedEvents)]), nil
}

// feedMeetings is each time the owner's meetings take place in the window, in order, at most maxFeedEvents.
func (s *Service) feedMeetings(ctx context.Context, userID string, workspaceIDs []string, window RangeFilter) ([]icsEvent, error) {
	ms, err := s.feeds.FeedMeetings(ctx, userID, workspaceIDs, window, maxFeedMeetings)
	if err != nil {
		return nil, fmt.Errorf("read calendar feed meetings: %w", err)
	}
	byMeeting, err := s.Expand(ctx, ms, window.From, window.To)
	if err != nil {
		return nil, err
	}
	var out []icsEvent
	for _, m := range ms {
		for _, o := range byMeeting[m.ID] {
			if len(out) == maxFeedEvents {
				return out, nil
			}
			out = append(out, icsEvent{
				UID: fmt.Sprintf("%s-%d@nexul", m.ID, o.Slot.Unix()), Summary: m.Title, Start: o.StartsAt, End: o.EndsAt, URL: m.Link,
			})
		}
	}
	return out, nil
}
