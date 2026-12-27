package t3clientv2

import (
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
)

// ledgerDriver keeps a count of everything its process spent, so a turn of its without otherUsage is missing some.
const ledgerDriver = "claudeAgent"

// attempt is one try at a run, which names the run of each provider turn it made.
type attempt struct {
	ID    string `json:"id"`
	RunID string `json:"runId"`
}

type providerTurn struct {
	ID            string `json:"id"`
	RunAttemptID  string `json:"runAttemptId"`
	NativeTurnRef struct {
		Driver string `json:"driver"`
	} `json:"nativeTurnRef"`
	StartedAt      string      `json:"startedAt"`
	CompletedAt    string      `json:"completedAt"`
	TurnTokenUsage *tokenUsage `json:"turnTokenUsage"`
}

// tokenUsage is T3's count for one provider turn: the main agent's, with the rest of the provider's own ledger beside it.
type tokenUsage struct {
	UsageStatus       string `json:"usageStatus"`
	InputTokens       int64  `json:"inputTokens"`
	OutputTokens      int64  `json:"outputTokens"`
	CachedInputTokens *int64 `json:"cachedInputTokens"`
	HasSubagents      bool   `json:"hasSubagents"`
	LocalCommand      bool   `json:"localCommand"`
	OtherUsage        *struct {
		InputTokens  int64 `json:"inputTokens"`
		OutputTokens int64 `json:"outputTokens"`
	} `json:"otherUsage"`
}

// usageCount is what a watch heard about its thread's tokens; attempts and turns outlive a snapshot's window.
type usageCount struct {
	attempts map[string]attempt
	turns    map[string]providerTurn
	// compacted is whether a followed run compacted its context, which the main agent's count may leave out.
	compacted bool
	// joined is a Watch that picked up a later run of the turn than its first, whose tokens it never hears of.
	joined bool
}

func (u *usageCount) reset(p projection) {
	for _, a := range p.Attempts {
		u.attempts[a.ID] = a
	}
	for _, t := range p.ProviderTurns {
		u.turns[t.ID] = t
	}
}

func (u *usageCount) event(e wireEvent) {
	switch e.Type {
	case "run-attempt.created", "run-attempt.updated":
		var a attempt
		if decode(e, &a) {
			u.attempts[a.ID] = a
		}
	case "provider-turn.updated":
		var t providerTurn
		if decode(e, &t) {
			u.turns[t.ID] = t
		}
	}
}

// tokens is every token the followed runs used, nil when T3 left any of them out: a guess is never shown (ADR 0605).
func (w *watch) tokens() *harness.TokenUsage {
	turns := w.providerTurns()
	if w.usage.joined || w.run.UserMessageID != w.messageID || w.interleaved() {
		return nil
	}
	first, last, ok := spanOf(turns)
	if !ok {
		return nil
	}
	subagents, ok := w.subagentsWithin(first, last)
	if !ok {
		return nil
	}
	needsLedger := subagents || w.usage.compacted || slices.ContainsFunc(turns, func(t providerTurn) bool { return t.TurnTokenUsage.HasSubagents })
	counts := make([]*harness.TokenUsage, 0, len(turns))
	for _, t := range turns {
		counts = append(counts, t.count(needsLedger))
	}
	return harness.SumUsage(counts)
}

// spanOf is the turns' first start and last end; false when there are none, or one has no times or no usage.
func spanOf(turns []providerTurn) (first, last time.Time, ok bool) {
	for i, t := range turns {
		from, to := itemTime(t.StartedAt), itemTime(t.CompletedAt)
		if from.IsZero() || to.IsZero() || t.TurnTokenUsage == nil {
			return first, last, false
		}
		if i == 0 || from.Before(first) {
			first = from
		}
		if to.After(last) {
			last = to
		}
	}
	return first, last, len(turns) > 0
}

// subagentsWithin is whether a subagent worked between first and last; ok is false when a followed run handed work to a
// thread of its own, whose count is not in this one, or a subagent worked across either end, into another turn's count.
func (w *watch) subagentsWithin(first, last time.Time) (within, ok bool) {
	for _, s := range w.subagents {
		if w.followed[s.RunID] && s.Origin != "provider_native" {
			return false, false
		}
		from, to := itemTime(s.StartedAt), itemTime(s.CompletedAt)
		if from.After(last) || !to.IsZero() && !to.After(first) {
			continue
		}
		if from.Before(first) || to.IsZero() || to.After(last) {
			return false, false
		}
		within = true
	}
	return within, true
}

// providerTurns is every provider turn of the followed runs, nil when one of those runs or tries has none.
func (w *watch) providerTurns() []providerTurn {
	byAttempt := map[string][]providerTurn{}
	for _, t := range w.usage.turns {
		byAttempt[t.RunAttemptID] = append(byAttempt[t.RunAttemptID], t)
	}
	var out []providerTurn
	counted := map[string]bool{}
	for _, a := range w.usage.attempts {
		if !w.followed[a.RunID] {
			continue
		}
		if len(byAttempt[a.ID]) == 0 {
			return nil
		}
		counted[a.RunID] = true
		out = append(out, byAttempt[a.ID]...)
	}
	if len(counted) < len(w.followed) {
		return nil
	}
	return out
}

// interleaved is whether a run outside the turn ran between its runs, which could hold tokens of its subagents.
func (w *watch) interleaved() bool {
	newest := w.newest(func(run) bool { return true })
	for id, r := range w.runs {
		if !w.followed[id] && r.StartedAt != nil && r.Ordinal > w.run.Ordinal && r.Ordinal < newest.Ordinal {
			return true
		}
	}
	return false
}

// count is the turn's whole count, nil when T3 says it is not complete or the provider's ledger is needed and absent.
func (t providerTurn) count(needsLedger bool) *harness.TokenUsage {
	u := t.TurnTokenUsage
	if u.UsageStatus != "complete" || u.LocalCommand {
		return nil
	}
	out := harness.TokenUsage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CachedInputTokens: u.CachedInputTokens}
	if u.OtherUsage == nil {
		if needsLedger || t.NativeTurnRef.Driver == ledgerDriver {
			return nil
		}
		return &out
	}
	out.InputTokens += u.OtherUsage.InputTokens
	out.OutputTokens += u.OtherUsage.OutputTokens
	if u.OtherUsage.InputTokens > 0 {
		out.CachedInputTokens = nil // T3 does not say how much of the rest came from the cache
	}
	return &out
}
