package collab

import (
	"encoding/json"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// MaxFrameBytes is generous but finite, since full-state commits for large docs dwarf incremental updates.
const MaxFrameBytes = 16 << 20

// message type constants (protocol v1) are additive-only: never renamed, so older clients degrade gracefully.
const (
	msgHello    = "hello"
	msgInit     = "init"
	msgUpdate   = "update"
	msgCommit   = "commit"
	msgPresence = "presence"
	msgLeave    = "leave"
	msgSeed     = "seed"  // server→client: load the body it carries into the empty room; only one joiner is told
	msgReset    = "reset" // server→client: a server-side write replaced the room's state; drop yours and rejoin
)

// ClientMsg is the wire shape of a client→server frame.
type ClientMsg struct {
	Type     string `json:"type"`
	ClientID int    `json:"client_id,omitempty"` // y client id (hello, presence)
	Update   string `json:"update,omitempty"`    // base64 Y.js update (update/commit)
	Payload  string `json:"payload,omitempty"`   // base64 awareness state (presence)
	BaseSeq  int64  `json:"base_seq,omitempty"`  // commit: highest seq already applied
	Title    string `json:"title,omitempty"`     // commit: converged title (LWW)
	Body     string `json:"body,omitempty"`      // commit: converged canonical body
	Leftover bool   `json:"leftover,omitempty"`  // commit: nobody edited; it holds what the replay had and the saved text lacks
}

// ServerMsg is the wire shape of a server→client frame.
type ServerMsg struct {
	Type     string         `json:"type"`
	From     string         `json:"from,omitempty"`      // actor id that authored the relay
	ClientID int            `json:"client_id,omitempty"` // y client id (presence/leave routing, commit author)
	Seq      int64          `json:"seq,omitempty"`       // stored seq of the payload/state
	Snapshot *StoredUpdate  `json:"snapshot,omitempty"`  // init: newest full-state commit
	Updates  []StoredUpdate `json:"updates,omitempty"`   // init: increments the snapshot may not hold
	Payload  string         `json:"payload,omitempty"`   // relayed update/awareness payload
	Presence []PresenceMsg  `json:"presence,omitempty"`  // init: current roster
	Title    string         `json:"title,omitempty"`     // commit: new canonical title, when it changed
	Refused  bool           `json:"refused,omitempty"`   // commit: the state is kept in the room, and the body was not saved
	// BaseSeq is how far a saved commit's text goes, and for a refused one how far the room had come: a later commit that
	// goes as far holds what was refused.
	BaseSeq int64 `json:"base_seq,omitempty"`
	// Behind is a commit refused because another landed that its author had not heard of: it commits again at once.
	Behind bool `json:"behind,omitempty"`
	// Leftover is set on the answer to a leftover commit, which held nobody's new typing.
	Leftover bool `json:"leftover,omitempty"`
	// Saved names the saved text (init, commit), so a browser back in a room that lost its state knows whether that changed.
	Saved string `json:"saved,omitempty"`
	// Body is the saved text to load (seed): the page's own copy may be from before a write it has not heard of.
	Body string `json:"body,omitempty"`
	// Seeds tells a joiner that it gets the seed (init), and Unseeded that the saved text is blank, which sends none.
	Seeds    bool `json:"seeds,omitempty"`
	Unseeded bool `json:"unseeded,omitempty"`
	// Awaits tells a joiner that another one is still to load the text (init), so nothing can be typed before it is there.
	Awaits bool `json:"awaits,omitempty"`
}

// PresenceMsg is one participant's awareness state, relayed to a new joiner so it sees who is already present.
type PresenceMsg struct {
	ClientID int    `json:"client_id"`
	Payload  string `json:"payload"`
}

// parseClientMsg drops unknown types for forward compatibility, but rejects malformed frames.
func parseClientMsg(raw []byte) (ClientMsg, error) {
	var m ClientMsg
	if err := json.Unmarshal(raw, &m); err != nil {
		return ClientMsg{}, fmt.Errorf("parse collab frame: %w", err)
	}
	switch m.Type {
	case msgHello:
		if m.ClientID <= 0 {
			return ClientMsg{}, fmt.Errorf("%w: hello needs a positive client_id", apperrs.ErrInvalid)
		}
	case msgUpdate:
		if strings.TrimSpace(m.Update) == "" {
			return ClientMsg{}, fmt.Errorf("%w: update needs a payload", apperrs.ErrInvalid)
		}
	case msgCommit:
		if strings.TrimSpace(m.Update) == "" {
			return ClientMsg{}, fmt.Errorf("%w: commit needs a full-state update", apperrs.ErrInvalid)
		}
	case msgPresence:
		if strings.TrimSpace(m.Payload) == "" {
			return ClientMsg{}, fmt.Errorf("%w: presence needs a payload", apperrs.ErrInvalid)
		}
	default:
		return ClientMsg{}, fmt.Errorf("%w: unknown collab frame type %q", apperrs.ErrInvalid, m.Type)
	}
	return m, nil
}
