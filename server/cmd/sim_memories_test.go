package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// simMemory is the model's memory: the words of its working copy, one per save, and of the copy agents read.
type simMemory struct {
	id      string
	working []string
	// published is nil until a copy is published.
	published []string
	deleted   bool
	// draftBy is who saved the draft waiting on it, "" when nothing waits.
	draftBy string
}

func (m *simModel) liveMemories() []*simMemory {
	var out []*simMemory
	for _, mem := range m.memories {
		if !mem.deleted {
			out = append(out, mem)
		}
	}
	return out
}

const simMaxMemories = 6

var simMemoryWord = regexp.MustCompile(`zz-m\d+`)

func (w *simWorld) memoryWord() string {
	w.m.words++
	return fmt.Sprintf("zz-m%d", w.m.words)
}

// via is how a memory save says it came in: over MCP for anything but a person's browser.
func (a simActor) via() string {
	if a.person() {
		return ""
	}
	return "mcp"
}

// publishes is the model's answer to whether a's save goes to agents at once.
func (w *simWorld) publishes(a simActor) bool {
	return !w.m.memoryReview || (a.person() && w.m.can(a, permissions.MemoriesPublish, pGeneral))
}

// publish records the working copy as the one agents read.
func (w *simWorld) publish(mem *simMemory) {
	mem.published, mem.draftBy = slices.Clone(mem.working), ""
	for _, word := range mem.working {
		w.m.publishedWords[word] = true
	}
}

var simMemoryOps = []simOpDef{
	{kind: "memory.create", weight: 4, run: func(w *simWorld, a simActor, op simOp) {
		if len(w.m.memories) >= simMaxMemories {
			return
		}
		word := w.memoryWord()
		got, err := w.svc.memoriesSvc.Create(w.as(a), pGeneral, "Memory "+word, "Use when building.", word, op.B%2 == 0, a.via())
		w.classified("memory create", err)
		may := w.m.can(a, permissions.MemoriesWrite, pGeneral)
		if may != (err == nil) {
			w.violate("a memory is created exactly by who may write memories", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err != nil {
			return
		}
		mem := &simMemory{id: got.ID, working: []string{word}, draftBy: a.actor.ID}
		if w.publishes(a) {
			w.publish(mem)
		}
		w.m.memories = append(w.m.memories, mem)
	}},
	{kind: "memory.save", weight: 10, run: func(w *simWorld, a simActor, op simOp) {
		mem := pick(w.m.liveMemories(), op.A)
		if mem == nil {
			return
		}
		word := w.memoryWord()
		_, err := w.svc.memoriesSvc.Update(w.as(a), mem.id, "Memory "+word, "Use when building.", strings.Join(append(slices.Clone(mem.working), word), " "), true, a.via())
		w.classified("memory save", err)
		if !w.m.can(a, permissions.MemoriesWrite, pGeneral) {
			w.expect(simRefused(err), "a memory is saved only by who may write memories", "%s got %v", a.name, err)
			return
		}
		// Whoever reads no drafts never saves over one someone else left waiting, which they were not shown.
		if !a.person() && mem.draftBy != "" && mem.draftBy != a.actor.ID {
			w.expect(errors.Is(err, apperrs.ErrConflict), "a save never replaces another author's waiting draft", "%s saved over a draft: %v", a.name, err)
			return
		}
		if err != nil {
			w.violate("who may write memories saves one", "%s: %v", a.name, err)
			return
		}
		clean := mem.draftBy == ""
		mem.working = append(mem.working, word)
		// A waiting draft goes out only by a person's Publish or Discard, whatever the switch says.
		if clean && w.publishes(a) {
			w.publish(mem)
			return
		}
		mem.draftBy = a.actor.ID
	}},
	{kind: "memory.publish", weight: 6, run: func(w *simWorld, a simActor, op simOp) {
		mem := pick(w.m.liveMemories(), op.A)
		if mem == nil {
			return
		}
		var version int
		if err := w.db.QueryRow(`SELECT version FROM memories WHERE id = ?`, mem.id).Scan(&version); err != nil {
			w.violate("the store answers", "read memory %s: %v", mem.id, err)
			return
		}
		stale := op.B%4 == 0 && version > 1
		if stale {
			version--
		}
		own, err := w.own(a)
		if err == nil {
			_, err = w.svc.memoriesSvc.Publish(own, mem.id, version)
		}
		w.classified("memory publish", err)
		may := a.person() && w.m.can(a, permissions.MemoriesPublish, pGeneral) && !stale
		if may != (err == nil) {
			w.violate("only a person in their browser who may publish memories publishes one, at the version they reviewed", "%s (stale=%v): may=%v, got %v", a.name, stale, may, err)
			return
		}
		if err == nil {
			w.publish(mem)
		}
	}},
	{kind: "memory.discard", weight: 3, run: func(w *simWorld, a simActor, op simOp) {
		mem := pick(w.m.liveMemories(), op.A)
		if mem == nil {
			return
		}
		own, err := w.own(a)
		if err == nil {
			_, err = w.svc.memoriesSvc.Discard(own, mem.id, a.via())
		}
		w.classified("memory discard", err)
		may := a.person() && w.m.can(a, permissions.MemoriesPublish, pGeneral) && mem.published != nil
		if may != (err == nil) {
			w.violate("only a person in their browser who may publish memories discards a draft", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err == nil {
			mem.working, mem.draftBy = slices.Clone(mem.published), ""
		}
	}},
	{kind: "memory.review", weight: 3, run: func(w *simWorld, a simActor, op simOp) {
		on := op.B%3 != 0
		own, err := w.own(a)
		if err == nil {
			_, err = w.svc.memoriesSvc.SetReviewRequired(own, pGeneral, on)
		}
		w.classified("memory review", err)
		may := a.person() && w.m.can(a, permissions.MemoriesPublish, pGeneral)
		if may != (err == nil) {
			w.violate("only a person in their browser who may publish memories switches their review", "%s: may=%v, got %v", a.name, may, err)
			return
		}
		if err == nil {
			w.m.memoryReview = on
		}
	}},
}

// simRuleMemories: each memory's working copy and published copy hold exactly the words the model says, so a publish
// applied the version reviewed and nothing else, and no prompt named a word that was never published.
func simRuleMemories(w *simWorld) {
	for _, mem := range w.m.liveMemories() {
		var title, body, publishedTitle, publishedBody string
		var publishedVersion int
		err := w.db.QueryRow(`SELECT title, body, published_version, published_title, published_body FROM memories WHERE id = ?`, mem.id).
			Scan(&title, &body, &publishedVersion, &publishedTitle, &publishedBody)
		if err != nil {
			w.violate("the store answers", "read memory %s: %v", mem.id, err)
			return
		}
		if got := simMemoryWord.FindAllString(body, -1); !slices.Equal(got, mem.working) {
			w.violate("a memory's working copy holds every save", "memory %s holds %v, the model %v", mem.id, got, mem.working)
			return
		}
		got := simMemoryWord.FindAllString(publishedBody, -1)
		if (publishedVersion > 0) != (mem.published != nil) || !slices.Equal(got, mem.published) {
			w.violate("a memory's published copy is exactly the version a person published, or a save made with review off", "memory %s publishes %v (version %d), the model %v", mem.id, got, publishedVersion, mem.published)
			return
		}
		if len(mem.published) > 0 && !strings.Contains(publishedTitle, mem.published[len(mem.published)-1]) {
			w.violate("a memory's published title is the published copy's", "memory %s publishes the title %q over %v", mem.id, publishedTitle, mem.published)
			return
		}
	}
	w.promptMu.Lock()
	defer w.promptMu.Unlock()
	for _, word := range w.promptWords {
		if !w.m.publishedWords[word] {
			w.violate("a prompt names only published memories", "a prompt held %s, which was never published", word)
			return
		}
	}
	w.promptWords = w.promptWords[:0]
}
