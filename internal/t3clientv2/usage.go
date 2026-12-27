package t3clientv2

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
)

const (
	// ledgerDriver keeps a count of everything its process spent, so a turn of its without otherUsage is missing some.
	ledgerDriver = "claudeAgent"
	// countsSince is the first T3 Code whose counts hold: older ones count a resumed session's or a late report's tokens twice.
	countsSince = "v0.1.17"
	// ledgerRestoredSince is the first Claude CLI that goes on with its ledger when a session is resumed.
	ledgerRestoredSince = "v2.1.280"
)

// attempt is one try at a run, which names the run of each provider turn it made.
type attempt struct {
	ID    string `json:"id"`
	RunID string `json:"runId"`
}

// providerThread is the provider's session, sent at each turn's end with that end as its updatedAt.
type providerThread struct {
	ID                     string            `json:"id"`
	UpdatedAt              string            `json:"updatedAt"`
	PendingBackgroundTasks []json.RawMessage `json:"pendingBackgroundTasks"`
}

type providerTurn struct {
	ID           string `json:"id"`
	RunAttemptID string `json:"runAttemptId"`
	// Ordinal is the turn's place on its provider thread, from 1.
	Ordinal          int    `json:"ordinal"`
	ProviderThreadID string `json:"providerThreadId"`
	NativeTurnRef    struct {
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
	// idle are the provider threads, as id@updatedAt, that had no background task going at that moment.
	idle map[string]bool
	// restarts is a Claude that begins its ledger at zero when a session is resumed.
	restarts bool
	// compacted is whether a followed run compacted its context, which the main agent's count may leave out.
	compacted bool
	// windowed is whether the newest snapshot left older history out.
	windowed bool
	// missed is a turn whose tokens cannot all be known here: part of it was never heard of, or this T3 Code miscounts.
	missed bool
}

func (u *usageCount) reset(p projection) {
	for _, a := range p.Attempts {
		u.attempts[a.ID] = a
	}
	for _, t := range p.ProviderTurns {
		u.turns[t.ID] = t
	}
	for _, t := range p.ProviderThreads {
		u.thread(t)
	}
}

func (u *usageCount) thread(t providerThread) {
	if len(t.PendingBackgroundTasks) == 0 {
		u.idle[t.ID+"@"+t.UpdatedAt] = true
	}
}

// leftNothing is whether t ended with no background task going. T3 drops the empty result such a task brings later, and
// what the ledger grew up to it, so no count carries on from a turn that left one.
func (u *usageCount) leftNothing(t providerTurn) bool {
	return u.idle[t.ProviderThreadID+"@"+t.CompletedAt]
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
	case "provider-thread.updated":
		var t providerThread
		if decode(e, &t) {
			u.thread(t)
		}
	}
}

// cutShort notes a snapshot whose window starts after the turn's own message: a subagent, a hand-off or a compaction of
// the turn may be older than it.
func (w *watch) cutShort(items []turnItem) {
	own := func(it turnItem) bool { return it.Type == "user_message" && it.MessageID == w.messageID }
	if w.run.ID != "" && w.usage.windowed && !slices.ContainsFunc(items, own) {
		w.usage.missed = true
	}
}

// count sets on end every token up to the followed runs' last reply, and nothing when T3 left any of them out: a guess is
// never shown (ADR 0605).
func (w *watch) count(end *harness.TurnResult) {
	turns := w.providerTurns()
	subagents, whole := w.ownSubagents(turns)
	if w.usage.missed || w.run.UserMessageID != w.messageID || !whole {
		return
	}
	after, through, ok := w.usage.ledgerSpan(turns)
	if !ok {
		return
	}
	needsLedger := subagents || w.usage.compacted
	counts := make([]*harness.TokenUsage, 0, len(turns))
	for _, t := range turns {
		counts = append(counts, t.count(needsLedger))
	}
	if end.Usage = harness.SumUsage(counts); end.Usage != nil {
		end.UsageAfter, end.UsageThrough = after, through
	}
}

// ledgerSpan is where on the provider's ledger the turns' counts start and end. A ledger's count holds what was spent since
// the turn before it was counted: that one's late calls, its subagents, all of it when it was stopped. So the turns must
// follow each other with no task left between them, and they stand alone only from the session's first. Empty for turns no
// ledger counted, and through for a turn nothing can carry on from.
func (u *usageCount) ledgerSpan(turns []providerTurn) (after, through string, ok bool) {
	var on []providerTurn
	for _, t := range turns {
		if t.TurnTokenUsage != nil && (t.NativeTurnRef.Driver == ledgerDriver || t.TurnTokenUsage.OtherUsage != nil) {
			on = append(on, t)
		}
	}
	if len(on) == 0 {
		return "", "", true
	}
	slices.SortFunc(on, func(a, b providerTurn) int { return cmp.Compare(a.Ordinal, b.Ordinal) })
	for i, t := range on {
		if t.Ordinal != on[0].Ordinal+i || t.ProviderThreadID != on[0].ProviderThreadID || i > 0 && !u.leftNothing(on[i-1]) {
			return "", "", false
		}
	}
	place := func(ordinal int) string { return fmt.Sprintf("%s#%d", on[0].ProviderThreadID, ordinal) }
	if first := on[0].Ordinal; first != 1 {
		after = place(first - 1)
	}
	if last := on[len(on)-1]; !u.restarts && u.leftNothing(last) {
		through = place(last.Ordinal)
	}
	return after, through, true
}

// ownSubagents is whether the followed runs had a subagent; whole is false when one worked past the last of turns, or was
// handed to a thread of its own, whose tokens are not in this count.
func (w *watch) ownSubagents(turns []providerTurn) (had, whole bool) {
	last := time.Time{}
	for _, t := range turns {
		if to := itemTime(t.CompletedAt); to.After(last) {
			last = to
		}
	}
	for _, s := range w.subagents {
		if !w.followed[s.RunID] {
			continue
		}
		if to := itemTime(s.CompletedAt); s.Origin != "provider_native" || to.IsZero() || to.After(last) {
			return true, false
		}
		had = true
	}
	return had, true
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

// count is the turn's whole count, nil when T3 says it is not complete or the provider's ledger is needed and absent.
func (t providerTurn) count(needsLedger bool) *harness.TokenUsage {
	u := t.TurnTokenUsage
	if u == nil || u.UsageStatus != "complete" || u.LocalCommand {
		return nil
	}
	out := harness.TokenUsage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CachedInputTokens: u.CachedInputTokens}
	if u.OtherUsage == nil {
		if needsLedger || u.HasSubagents || t.NativeTurnRef.Driver == ledgerDriver {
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
