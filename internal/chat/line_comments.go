package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

// DiffLine is the line of a pull request's diff a message is about, with the head commit its number was read at.
type DiffLine = fence.DiffLine

// The sides of a diff: a removed line has a number only on the old one.
const (
	SideNew = "new"
	SideOld = "old"
)

const (
	maxDiffPath = 1000
	maxDiffLine = 10_000_000
	// maxLineComments bounds the web's one read of a ticket's line comments, the newest of them.
	maxLineComments = 500
)

var (
	repoName  = regexp.MustCompile(`^[\w.-]{1,100}/[\w.-]{1,100}$`)
	commitSHA = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
)

// PullRequests is chat's seam onto ticket links and repositories (ADR 0017).
type PullRequests interface {
	// Commentable refuses a pull request that is not linked to the ticket, or whose source code the caller may not read.
	Commentable(ctx context.Context, ticketID, repo string, number int) error
}

// SetPullRequests wires the lookup line comments need; without it none can be posted.
func (s *Service) SetPullRequests(p PullRequests) { s.prs = p }

// PostLineComment posts a comment on a line of a pull request linked to the thread's ticket. It is a message like any
// other there: only an @Agent in it starts a turn, which is told the line.
func (s *Service) PostLineComment(ctx context.Context, conversationID, authorID, body string, line DiffLine, turn AgentTurn) (*Message, error) {
	line, err := cleanDiffLine(line)
	if err != nil {
		return nil, err
	}
	c, err := s.requireConversation(ctx, strings.TrimSpace(conversationID), strings.TrimSpace(authorID))
	if err != nil {
		return nil, err
	}
	if c.Kind != KindTicketThread || s.prs == nil {
		return nil, fmt.Errorf("%w: a line comment belongs to a ticket's thread", apperrs.ErrInvalid)
	}
	if err := s.prs.Commentable(ctx, c.TicketID, line.Repo, line.Number); err != nil {
		return nil, fmt.Errorf("comment on %s#%d: %w", line.Repo, line.Number, err)
	}
	return s.postUserMessage(ctx, c.ID, authorID, body, &line, turn)
}

// LineComments returns the newest comments on a ticket's diffs, oldest first, for whoever reads its thread; a ticket nobody
// has written on has none, and no thread is started.
func (s *Service) LineComments(ctx context.Context, ticketID, callerID string) (DocComments, error) {
	c, err := s.ExistingThread(ctx, KindTicketThread, ticketID, callerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return DocComments{Comments: []*Message{}}, nil
	}
	if err != nil {
		return DocComments{}, err
	}
	ms, err := s.repo.ListLineComments(ctx, c.ID, maxLineComments)
	if err != nil {
		return DocComments{}, err
	}
	return DocComments{ConversationID: c.ID, Comments: ms}, nil
}

// diffLineRef is a line as message_post takes it, owner/name#number@commit:line:path, a removed one's number below zero.
var diffLineRef = regexp.MustCompile(`^([^#\s]+)#(\d{1,9})@([0-9A-Fa-f]+):(-?)(\d{1,8}):(.+)$`)

func parseDiffLine(ref string) (DiffLine, error) {
	m := diffLineRef.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return DiffLine{}, fmt.Errorf("%w: diff_line is owner/name#number@head_sha:line:path, such as acme/app#7@abc1234:12:web/app.ts", apperrs.ErrInvalid)
	}
	// Both are digits short enough to fit, so neither fails.
	number, _ := strconv.Atoi(m[2]) //nolint:errcheck // matched above
	line, _ := strconv.Atoi(m[5])   //nolint:errcheck // matched above
	l := DiffLine{Repo: m[1], Number: number, Commit: m[3], Line: line, Side: SideNew, Path: m[6]}
	if m[4] == "-" {
		l.Side = SideOld
	}
	return l, nil
}

// cleanDiffLine refuses a line no diff has. The path is kept as the pull request spells it, so it is found again, and is
// refused when it holds a line break or another control character.
func cleanDiffLine(l DiffLine) (DiffLine, error) {
	l.Repo, l.Commit = strings.TrimSpace(l.Repo), strings.ToLower(strings.TrimSpace(l.Commit))
	if l.Side == "" {
		l.Side = SideNew
	}
	switch {
	case !repoName.MatchString(l.Repo) || l.Number < 1:
		return l, fmt.Errorf("%w: a line comment names its pull request by repo, as owner/name, and number", apperrs.ErrInvalid)
	case l.Path == "" || utf8.RuneCountInString(l.Path) > maxDiffPath || !utf8.ValidString(l.Path) || strings.ContainsFunc(l.Path, unicode.IsControl):
		return l, fmt.Errorf("%w: path is a changed file's path, at most %d characters", apperrs.ErrInvalid, maxDiffPath)
	case l.Line < 1 || l.Line > maxDiffLine:
		return l, fmt.Errorf("%w: line is the line's number, from 1", apperrs.ErrInvalid)
	case l.Side != SideNew && l.Side != SideOld:
		return l, fmt.Errorf("%w: side %q is not new or old", apperrs.ErrInvalid, l.Side)
	case !commitSHA.MatchString(l.Commit):
		return l, fmt.Errorf("%w: commit is the head commit the diff was read at", apperrs.ErrInvalid)
	}
	return l, nil
}
