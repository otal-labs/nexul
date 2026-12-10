package plays

// FixPRKey is the built-in key of the ticket play whose seeded auto plays wake it when a linked pull request's check
// fails or a reviewer asks for changes (ADR 0223).
const FixPRKey = "fix-pr"

const fixPRLabel = "Fix PR with AI"

const fixPRDescription = "Fixes the ticket's open pull request when a check fails or a reviewer asks for changes, and pushes to the same branch."

const fixPRInstructions = "The ticket's pull request needs another pass: a check failed on its head, or a reviewer asked for changes. What woke this run is below: the failing checks with their links, or the review's text. " +
	"Check out the pull request's own branch and work there; never open a second pull request. If the branch's head is no longer the commit named below, someone pushed since: stop and say so. " +
	"For a failed check, read why it failed from its log on the repository host (for GitHub, `gh run view --log-failed` or the check's link), reproduce it locally with the project's own command, and fix the cause; never skip, disable or loosen a test or a check to make it pass. " +
	"For a review, read every comment of the review on the diff as well as its text, and address each one; when you disagree with one, reply on the pull request with your reason instead of changing the code. " +
	"Run the project's checks for the paths you touched, commit, and push to the pull request's branch. " +
	"Reply with what was wrong and what you changed, in a sentence or two, and say plainly when you could not fix it."

// fixPRAutoPlays are the seeded auto plays, off until someone switches them on: each runs on the ticket's developer at
// most once an hour per ticket, one at a time.
func fixPRAutoPlays() []AutoPlayInput {
	out := make([]AutoPlayInput, 0, 2)
	for _, m := range []Moment{MomentTicketCIFailed, MomentTicketChangesRequested} {
		out = append(out, AutoPlayInput{
			Moment: m, RunOn: RunOnDeveloper, OnceWithinMinutes: 60, OneAtATime: true,
			Conditions: Conditions{Match: MatchAll, Groups: []Group{}},
			Priority:   Priority{Rules: []PriorityRule{}, Otherwise: LevelNormal},
		})
	}
	return out
}
