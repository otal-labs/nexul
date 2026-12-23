package plays

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

// teammateAnswerLine frames the answer a teammate typed for the agent, as teammateSteerLine does their steer.
const teammateAnswerLine = "%s is a teammate who did not start this run and typed this answer to your question; %s started it. " + teammateTerms

var (
	// errTeammateTypes refuses a teammate's typed answer while the run's starter lets no teammate steer it (ADR 0568).
	errTeammateTypes = fmt.Errorf("%w: an answer you type reaches the run as a steer does, so its starter turns on Teammates can steer on the run first; "+
		"an option the agent offers needs no switch", apperrs.ErrForbidden)
	errNotOffered = fmt.Errorf("%w: the agent's question offers no such option; pick one it offers", apperrs.ErrInvalid)
)

// answerOf is the answer as the run takes it from actor, and who typed it: "" for the starter's and for a teammate's pick
// among the options. A teammate's own words need the starter's Teammates can steer, as their steer does.
func answerOf(trail *Trail, actor string, answer harness.QuestionAnswer) (harness.QuestionAnswer, string, error) {
	if actor == trail.StarterID {
		return answer, "", nil
	}
	if !answer.Fits(&trail.Question.Question) {
		return answer, "", errNotOffered
	}
	// Text wins over a pick and so skips the check above: the pick beside it goes, or it would be text nobody checked.
	answer = harness.QuestionAnswer{Answers: maps.Clone(answer.Answers)}
	runes := 0
	for id, v := range answer.Answers {
		if v.Text == "" {
			continue
		}
		answer.Answers[id] = harness.AnswerValue{Text: v.Text}
		if typed(v) {
			runes += utf8.RuneCountInString(v.Text)
		}
	}
	if runes == 0 {
		return answer, "", nil
	}
	if !trail.TeammatesSteer {
		return answer, "", errTeammateTypes
	}
	if runes > maxSteerRunes {
		return answer, "", fmt.Errorf("%w: a teammate's answer is at most %d characters", apperrs.ErrInvalid, maxSteerRunes)
	}
	return answer, actor, nil
}

// typed is whether v holds a person's own words; the Interview page's Skip is a button's text.
func typed(v harness.AnswerValue) bool {
	return v.Text != "" && strings.TrimSpace(v.Text) != skippedAnswer
}

// forAgent is the answer as the agent reads it: a teammate's typed words fenced and named as theirs, everything else as given.
func (r *Runner) forAgent(ctx context.Context, trail *Trail, answererID string, answer harness.QuestionAnswer) harness.QuestionAnswer {
	if answererID == "" {
		return answer
	}
	note := fmt.Sprintf(teammateAnswerLine, "@"+r.login(ctx, answererID), "@"+r.login(ctx, trail.StarterID))
	out := harness.QuestionAnswer{Answers: maps.Clone(answer.Answers)}
	for id, v := range out.Answers {
		if typed(v) {
			out.Answers[id] = harness.AnswerValue{Text: fence.Fenced("TEAMMATE ANSWER", note, v.Text)}
		}
	}
	return out
}
