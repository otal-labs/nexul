package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.EpisodeRepo = (*EpisodesRepo)(nil)

// EpisodesRepo backs deploy.EpisodeRepo: reads over outages, error-rate episodes and the records their timelines
// gather. It writes nothing.
type EpisodesRepo struct {
	q *sqlcgen.Queries
}

// commentCut bounds a comment's text on a timeline line; the ticket holds the rest.
const commentCut = 280

func (r *EpisodesRepo) Get(ctx context.Context, id string) (*deploy.Episode, error) {
	o, err := r.q.EpisodeGetOutage(ctx, id)
	if err == nil {
		return &deploy.Episode{Kind: deploy.EpisodeKindOutage, Outage: toOutage(o)}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("get outage %s: %w", id, err)
	}
	e, err := r.q.EpisodeGetErrorRate(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get episode %s: %w", id, notFoundIfNoRows(err))
	}
	return &deploy.Episode{Kind: deploy.EpisodeKindErrorRate, ErrorRate: toErrorRateEpisode(e)}, nil
}

func (r *EpisodesRepo) CrashTicket(ctx context.Context, stackID, subject string) (*deploy.EpisodeTicket, error) {
	row, err := r.q.EpisodeCrashTicket(ctx, sqlcgen.EpisodeCrashTicketParams{StackID: stackID, Subject: subject})
	if err != nil {
		return nil, fmt.Errorf("get crash ticket of %s: %w", subject, notFoundIfNoRows(err))
	}
	return &deploy.EpisodeTicket{
		ID: row.ID, Key: fmt.Sprintf("%s-%d", row.Prefix, row.Number), Title: row.Title, Done: row.Done != 0,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}, nil
}

func (r *EpisodesRepo) Lesson(ctx context.Context, ticketID string) (*deploy.EpisodeLine, error) {
	row, err := r.q.EpisodeLesson(ctx, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get lesson of ticket %s: %w", ticketID, notFoundIfNoRows(err))
	}
	return &deploy.EpisodeLine{At: time.Unix(row.ProposedAt, 0).UTC(), Kind: deploy.LineLesson, ID: row.ID, Title: row.Title, Status: row.State}, nil
}

// Lines runs one statement per source the query names, each cut at its limit.
func (r *EpisodesRepo) Lines(ctx context.Context, q deploy.EpisodeQuery) ([]deploy.EpisodeLine, error) {
	since, until, lim := q.Since.Unix(), q.Until.Unix(), int64(q.Limit)
	var out []deploy.EpisodeLine
	if q.Stack {
		more, err := r.stackLines(ctx, q, since, until, lim)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	if q.TicketID != "" {
		rows, err := r.q.EpisodeTicketComments(ctx, sqlcgen.EpisodeTicketCommentsParams{TicketID: nullString(q.TicketID), Since: since, Until: until, BeforeID: q.BeforeKey, Lim: lim})
		if err != nil {
			return nil, fmt.Errorf("list comments of ticket %s: %w", q.TicketID, err)
		}
		for _, m := range rows {
			out = append(out, deploy.EpisodeLine{At: time.Unix(m.CreatedAt, 0).UTC(), Kind: deploy.LineComment, ID: m.ID, Title: cutText(m.Body), Status: m.AuthorKind, ActorID: m.AuthorID, Key: m.ID})
		}
	}
	if q.SendsWorkspace != "" {
		rows, err := r.q.EpisodeSends(ctx, sqlcgen.EpisodeSendsParams{WorkspaceID: q.SendsWorkspace, StackID: q.StackID, Since: since, Until: until, BeforeID: q.BeforeKey, Lim: lim})
		if err != nil {
			return nil, fmt.Errorf("list sends of stack %s: %w", q.StackID, err)
		}
		for _, n := range rows {
			out = append(out, deploy.EpisodeLine{At: time.Unix(n.CreatedAt, 0).UTC(), Kind: deploy.LineSent, ID: n.ID, Title: n.Event, Detail: n.Kind, Status: n.Status, Key: n.ID})
		}
	}
	return out, nil
}

// stackLines are the stack's own records in the window: its deploys, the play runs on it and the errors first seen.
func (r *EpisodesRepo) stackLines(ctx context.Context, q deploy.EpisodeQuery, since, until, lim int64) ([]deploy.EpisodeLine, error) {
	deploys, err := r.q.EpisodeDeploys(ctx, sqlcgen.EpisodeDeploysParams{StackID: nullString(q.StackID), Since: since, Until: until, BeforeID: q.BeforeKey, Lim: lim})
	if err != nil {
		return nil, fmt.Errorf("list deploys of stack %s: %w", q.StackID, err)
	}
	out := make([]deploy.EpisodeLine, 0, len(deploys))
	for _, row := range deploys {
		d := toDeploy(row)
		out = append(out, deploy.EpisodeLine{At: d.CreatedAt, Kind: deploy.LineDeploy, ID: d.ID, Title: d.Ref, Detail: d.Commit, Status: string(d.Status), Key: d.ID})
	}
	trails, err := r.q.EpisodeTrails(ctx, sqlcgen.EpisodeTrailsParams{StackID: q.StackID, Since: since, Until: until, BeforeID: q.BeforeKey, Lim: lim})
	if err != nil {
		return nil, fmt.Errorf("list runs on stack %s: %w", q.StackID, err)
	}
	for _, t := range trails {
		out = append(out, deploy.EpisodeLine{
			At: time.Unix(t.StartedAt, 0).UTC(), Kind: deploy.LineRun, ID: t.ID, Title: t.PlayLabel, Status: t.State, ActorID: t.StarterID, Key: t.ID,
			Run: &deploy.RunOwner{WorkspaceID: t.WorkspaceID, ProjectID: t.ProjectID, PlayID: t.PlayID, StarterID: t.StarterID},
		})
	}
	groups, err := r.q.EpisodeErrorGroups(ctx, sqlcgen.EpisodeErrorGroupsParams{StackID: q.StackID, Since: since, Until: until, BeforeID: q.BeforeKey, Lim: lim})
	if err != nil {
		return nil, fmt.Errorf("list errors of stack %s: %w", q.StackID, err)
	}
	for _, g := range groups {
		out = append(out, deploy.EpisodeLine{At: time.Unix(g.FirstSeen, 0).UTC(), Kind: deploy.LineError, ID: g.ID, Title: g.Title, Detail: g.Culprit, Status: fmt.Sprint(g.EventCount), Key: g.ID})
	}
	return out, nil
}

// cutText is a comment's text on one line, cut at commentCut characters.
func cutText(body string) string {
	text := strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(text) <= commentCut {
		return text
	}
	return string([]rune(text)[:commentCut]) + "…"
}
