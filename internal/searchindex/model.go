// Package searchindex keeps a vector of every ticket's and doc's text, made at an address the Owner sets, so search also
// finds by meaning (ADR 0550).
package searchindex

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// MaxParts is how many vectors the index holds, some 25,000 tickets and docs, which a search compares in under a
	// quarter of a second (ADR 0550). Past it, items are found by their words alone.
	MaxParts = 50_000
	// partRunes is how much text one vector stands for; small models read little more.
	partRunes = 1500
	// itemParts caps one item's vectors; what a long doc says after them is found by its words.
	itemParts = 16
	// batchItems is how many items one pass sends.
	batchItems = 8
	// callTexts is how many texts one request carries.
	callTexts = 16
)

// The kinds of item the index holds.
const (
	KindTicket = "ticket"
	KindDoc    = "doc"
)

// Settings are the saved address and what the index made with it is known by; the zero value is off.
type Settings struct {
	modelservice.Settings
	// Generation names the address and model the stored vectors come from.
	Generation string
	// Dims is how many numbers the model answered with when it was saved.
	Dims int
	// Problem is why the address last failed, empty while it answers.
	Problem string
	// KeyLost marks a key sealed under another auth secret, as after a restore onto a new machine.
	KeyLost   bool
	UpdatedBy string
	UpdatedAt time.Time
}

// On reports whether search by meaning is set up.
func (s Settings) On() bool { return s.URL != "" }

// Counts is how far the index is.
type Counts struct {
	Items int
	Parts int
	// Held is the room kept for items whose text changed, which count as if they were still in.
	Held    int
	Waiting int
	Refused int
}

func (c Counts) full() bool { return c.Parts+c.Held >= MaxParts }

// fitted gives each of items, in turn, the vectors it may have: the room it held and what the index has left. One there
// is no room for waits, so the index never passes MaxParts; a text cut short here is found by its words past the cut.
func (c Counts) fitted(items []Item) []Item {
	room := max(0, MaxParts-c.Parts-c.Held)
	fit := make([]Item, 0, len(items))
	for _, it := range items {
		it.Parts = min(itemParts, it.Held+room)
		if it.Parts == 0 {
			continue
		}
		it.Parts = len(it.texts())
		room -= max(0, it.Parts-it.Held)
		fit = append(fit, it)
	}
	return fit
}

// Item is one ticket or doc with the text its vectors are made of.
type Item struct {
	Kind  string
	ID    string
	Title string
	Body  string
	// Held is how many vectors the index keeps room for, those the item had when its text changed.
	Held int
	// Vectors are its parts' vectors end to end, once made.
	Vectors []byte
	Parts   int
}

// texts cuts the item into what is sent, one text per vector; each carries the title, which says what a later part is
// about. Secrets are masked before the cut, which could hide half of one. Parts is the most it may have.
func (i Item) texts() []string {
	title, _ := redact.Secrets(i.Title)
	body, _ := redact.Secrets(i.Body)
	body = strings.TrimSpace(body)
	var out []string
	for len(out) < i.Parts {
		part := body
		if utf8.RuneCountInString(body) > partRunes {
			part = cutAtSpace(body)
		}
		out = append(out, strings.TrimSpace(title+"\n\n"+part))
		if body = strings.TrimSpace(body[len(part):]); body == "" {
			break
		}
	}
	return out
}

// cutAtSpace is text's first partRunes runes, ended at a space when one is near the end.
func cutAtSpace(text string) string {
	end := 0
	for range partRunes {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	if at := strings.LastIndexAny(text[:end], " \n\t"); at > end*3/4 {
		return text[:at]
	}
	return text[:end]
}

// View is the setting as the Owner's card reads it; the key is never in it.
type View struct {
	On     bool   `json:"on"`
	URL    string `json:"url"`
	Model  string `json:"model"`
	KeySet bool   `json:"key_set"`
	// State is off, filling, ready, full or failing.
	State string `json:"state"`
	// Problem is why the address last failed, while State is failing.
	Problem string `json:"problem,omitempty"`
	// Indexed, Waiting and Refused count tickets and docs: found by meaning, still to be sent, and turned down by the address.
	Indexed int `json:"indexed"`
	Waiting int `json:"waiting"`
	Refused int `json:"refused"`
}

// The states of a View.
const (
	StateOff     = "off"
	StateFilling = "filling"
	StateReady   = "ready"
	StateFull    = "full"
	StateFailing = "failing"
)

const keyLost = "the saved key can't be read on this server; enter it again"

func viewOf(st Settings, c Counts) View {
	v := View{On: st.On(), URL: st.URL, Model: st.Model, KeySet: st.Key != "", State: StateOff}
	if !v.On {
		return v
	}
	v.Indexed, v.Waiting, v.Refused, v.Problem = c.Items, c.Waiting, c.Refused, st.Problem
	if st.KeyLost {
		v.Problem = keyLost
	}
	switch {
	case v.Problem != "":
		v.State = StateFailing
	case c.Waiting == 0:
		v.State = StateReady
	case c.full():
		v.State = StateFull
	default:
		v.State = StateFilling
	}
	return v
}

// Tried is what a test of an address found.
type Tried struct {
	// Dims is how many numbers the model answers with.
	Dims int `json:"dims"`
	// TookMS is how long one short text took.
	TookMS int64 `json:"took_ms"`
}
