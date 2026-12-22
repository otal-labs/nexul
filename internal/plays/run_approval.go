package plays

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// approvalWait is how long a call waits on its token owner's approval before it expires (ADR 0236).
const approvalWait = 30 * time.Minute

// approvalPayload is the slice of approval.requested and approval.decided a run reads.
type approvalPayload struct {
	ApprovalID string `json:"approval_id"`
	UserID     string `json:"user_id"`
	Status     string `json:"status"`
}

// HandleApproval holds the silence window of a person's live runs open while a call of theirs waits on their approval,
// whose silence is not the harness's; the event names no run, so every run that person started is held.
func (r *Runner) HandleApproval(_ context.Context, ev eventbus.Event) error {
	var p approvalPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	r.mu.Lock()
	live := make([]*trailObserver, 0, len(r.runs))
	for _, o := range r.runs {
		live = append(live, o)
	}
	r.mu.Unlock()
	for _, o := range live {
		o.approval(p.UserID, p.ApprovalID, p.Status == "pending")
	}
	return nil
}

// approval notes a call of userID waiting on their approval, or answered; the window an unanswered one holds open
// runs out once it has expired and the usual window has passed.
func (o *trailObserver) approval(userID, approvalID string, pending bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.done.Load() || o.trail.StarterID != userID {
		return
	}
	if pending {
		if o.asked == nil {
			o.asked = map[string]bool{}
		}
		o.asked[approvalID] = true
		if o.trail.State != TrailWaiting {
			o.timer.Reset(o.window())
		}
		return
	}
	if !o.asked[approvalID] {
		return
	}
	delete(o.asked, approvalID)
	if len(o.asked) == 0 && o.trail.State != TrailWaiting {
		o.timer.Reset(o.window())
	}
}
