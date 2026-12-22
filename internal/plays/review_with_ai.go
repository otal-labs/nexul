package plays

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// ReviewKey is the built-in key of the ticket play that reviews a ticket's linked pull request, read-only (ADR 0220).
const ReviewKey = "review-with-ai"

const reviewLabel = "Review with AI"

const reviewDescription = "Reviews the ticket's open pull request at its exact head, read-only, and posts one advisory comment on it."

const reviewInstructions = "Review this ticket's pull request as a second reader who did not write it, and post one advisory comment.\n" +
	"\n" +
	"1. Read the ticket with `ticket_get` and its thread with `message_list`. The open pull requests linked to it and the head commit each is pinned to are named below; with none, stop and say so.\n" +
	"2. In the project checkout you are running in, fetch the pinned head and check it out detached, then read its diff against the base branch named below. Review that commit only. This play only reads: never commit, push, merge, approve, close or edit the pull request or its branch, and never move or edit the ticket.\n" +
	"3. Check the change against the ticket's acceptance criteria and the project's memories: what is missing, wrong, untested or risky. Run the project's tests where that is quick. Each finding names the file and line and what goes wrong; leave nits out.\n" +
	"4. Post one comment per pull request with `ticket_review_report`, passing the ticket, the pinned `head_sha` and your findings as `body`, whose first line is the verdict: looks good, or needs changes. When it is refused because the head moved or that head was already reviewed, post nothing more and say so.\n" +
	"\n" +
	"Reply with the verdict, each finding in one line, and the comment's link."

// reviewAutoPlay is the seeded auto play: a ticket entering review with a linked pull request is reviewed on the
// computer of whoever moved it, off until a workspace switches it on.
func reviewAutoPlay() AutoPlayInput {
	review := StageReview
	return AutoPlayInput{
		Moment: MomentTicketEnteredStage, MomentStage: &review, RunOn: RunOnCauser,
		Conditions: Conditions{Match: MatchAll, Groups: []Group{{Match: MatchAll, Rules: []Rule{
			{Field: FieldLinkedPR, Op: OpSet},
		}}}},
		Priority: Priority{Rules: []PriorityRule{}, Otherwise: LevelNormal},
	}
}

// PullRequestHead is an open pull request linked to a ticket, pinned to the head its git host reports now.
type PullRequestHead struct {
	Owner, Repo string
	Number      int
	Base, Head  string
	// Branch is the head's branch, "" when its host did not say.
	Branch string
	// Fork and OutsideProject mark a head a heal run must not check out, run or push from.
	Fork, OutsideProject bool
}

// ticketBlocks is what a ticket run's prompt says about the ticket's links and, for a review run, its pull requests.
func (r *Runner) ticketBlocks(ctx context.Context, play *Play, trail *Trail) ([]string, error) {
	links, err := r.linkBlocks(ctx, trail.TargetType, trail.TargetID)
	if err != nil {
		return nil, err
	}
	review, err := r.reviewBlock(ctx, play, trail)
	if err != nil {
		return nil, err
	}
	if review != "" {
		links = append(links, review)
	}
	failing, err := r.healBlock(ctx, play, trail)
	if err != nil {
		return nil, err
	}
	return append(links, failing...), nil
}

// headsHeader introduces, per built-in play that reads its ticket's diff, the pull requests pinned to their heads.
var headsHeader = map[string]string{
	ReviewKey:   "Review these open pull requests, each pinned to its head commit; pass that head as `head_sha`:",
	TestPlanKey: "Plan tests for these open pull requests, each read at its head commit against its base branch:",
	HealKey:     "Heal the failing tests of these open pull requests, each read at its head commit against its base branch:",
}

// reviewBlock names a review or test plan run's pull requests and the head each is pinned to; "" for any other play or
// target.
func (r *Runner) reviewBlock(ctx context.Context, play *Play, trail *Trail) (string, error) {
	header, ok := headsHeader[play.BuiltinKey]
	if !ok || trail.TargetType != TargetTicket || r.links == nil {
		return "", nil
	}
	read := r.links.PullRequestHeads
	if play.BuiltinKey == HealKey {
		read = r.links.HealHeads
	}
	heads, err := read(ctx, trail.TargetID)
	if errors.Is(err, errHeadsNotRead) {
		return "It would check each open linked pull request's head with its git host as it starts.", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the pull requests of ticket %s: %w", trail.TargetID, err)
	}
	if err := refuseUnsafeHeal(play, heads); err != nil {
		return "", err
	}
	if len(heads) == 0 && play.BuiltinKey == HealKey {
		return "", fmt.Errorf("%w: ticket %s has no open linked pull request whose tests to heal", apperrs.ErrInvalid, trail.TargetID)
	}
	if len(heads) == 0 {
		return "This ticket has no open linked pull request.", nil
	}
	lines := []string{header}
	for _, h := range heads {
		base := ""
		if h.Base != "" {
			base = fmt.Sprintf(" into `%s`", h.Base)
		}
		lines = append(lines, fmt.Sprintf("- %s/%s#%d%s, head `%s`", h.Owner, h.Repo, h.Number, base, h.Head))
	}
	return strings.Join(lines, "\n"), nil
}

// refuseUnsafeHeal refuses a heal run any head it would run tests from and branch off inside the project's repository
// with the presser's sign-in, when that head is a fork's or another repository's.
func refuseUnsafeHeal(play *Play, heads []PullRequestHead) error {
	if play.BuiltinKey != HealKey {
		return nil
	}
	for _, h := range heads {
		if h.Fork {
			return fmt.Errorf("%w: %s/%s#%d comes from a fork, whose tests a heal run would run and push from with your sign-in", apperrs.ErrInvalid, h.Owner, h.Repo, h.Number)
		}
		if h.OutsideProject {
			return fmt.Errorf("%w: %s/%s#%d is not in one of this project's repositories", apperrs.ErrInvalid, h.Owner, h.Repo, h.Number)
		}
	}
	return nil
}
