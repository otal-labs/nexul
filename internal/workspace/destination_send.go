package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
)

// deliveryTimeout bounds one send, which holds only its own destination's queue.
const deliveryTimeout = 10 * time.Second

// refusedTarget is a send the outbound rule refused, naming the rule but not the address, which is the server's own
// network's to know; sending again reaches the same address, so it is never retried.
type refusedTarget struct{ rule string }

func (r *refusedTarget) Error() string { return "refused: the address is " + r.rule }

// errUnreachable is all a person learns of a send that got no answer, so nothing about the server's own network shows.
var errUnreachable = errors.New("the destination could not be reached")

// errLostAddress is a send to a destination whose address or signing secret was sealed under another auth secret, as
// after a restore without the old one.
var errLostAddress = errors.New("this server can no longer read the destination's address or signing secret, since its auth secret changed; enter the address again")

func (d *Destination) lost() bool {
	return d.URL == "" || d.Kind == DestinationWebhook && d.Secret == ""
}

// NewDestinationClient dials only the addresses refuse names no rule for, checked at the address each dial connects
// to, through no proxy, and keeps a redirect as the answer (ADR 0306).
func NewDestinationClient(refuse func(netip.AddrPort) string) *http.Client {
	dial := netguard.OutboundDialer(deliveryTimeout, refuse)
	return &http.Client{
		Timeout: deliveryTimeout,
		// A connection kept from an earlier delivery would skip the dial's check, which must see the switch as it is now.
		Transport: &http.Transport{
			DialContext: dial.DialContext, Proxy: nil, DisableKeepAlives: true, TLSHandshakeTimeout: deliveryTimeout, ResponseHeaderTimeout: deliveryTimeout,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// alert is one event as its destinations get it: what it is about (for the owner's access and the project filter), a
// key unique to it, the line people read, and the page it links to under its workspace.
type alert struct {
	event AlertEvent
	key   string
	n     notice
	title string
	path  string
}

// sendAlert queues a for every enabled destination of its workspace subscribed to its event, and returns: the relay
// sends. A destination whose owner can no longer read the subject gets a skipped row instead, so its log says why it
// went quiet. The (destination, key) pair is unique, so a redelivered event queues nothing more.
func (s *NotificationService) sendAlert(ctx context.Context, a alert) error {
	if s.dest == nil || a.n.workspaceID == "" {
		return nil
	}
	ctx, unread := permissions.WithUnread(ctx)
	projectID := a.n.projectID
	if a.n.subjectType == SubjectTicket {
		projectID = s.ticketProject(ctx, a.n)
	}
	ds, err := s.dest.repo.DestinationsFor(ctx, a.n.workspaceID, projectID, a.event)
	if err != nil || len(ds) == 0 {
		return err
	}
	link, err := s.pageLink(ctx, a.n.workspaceID, a.path)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	rows := make([]*Delivery, 0, len(ds))
	for _, d := range ds {
		row := &Delivery{
			ID: ids.New(), DestinationID: d.ID, EventKey: a.key, Event: a.event, Title: a.title, Link: link, SubjectType: a.n.subjectType,
			SubjectID: a.n.subjectID, ProjectID: projectID, Status: DeliveryPending, NextAttemptAt: now, CreatedAt: now,
		}
		if !s.canOpen(ctx, a.n, d.OwnerID) {
			row.Status, row.Error = DeliverySkipped, "its owner can no longer read this"
		}
		rows = append(rows, row)
	}
	if err := unread(); err != nil {
		return fmt.Errorf("read which destinations hear of it: %w", err)
	}
	return s.dest.repo.Enqueue(ctx, rows)
}

// post sends one message and returns the receiver's status; any answer but a 2xx is an error naming it.
func (s *NotificationService) post(ctx context.Context, d *Destination, row *Delivery) (int, error) {
	if d.lost() {
		return 0, errLostAddress
	}
	body, err := messageBody(d, row, s.now().UTC())
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(body))
	if err != nil {
		return 0, errUnreachable
	}
	req.Header.Set("Content-Type", "application/json")
	if d.Kind == DestinationWebhook {
		req.Header.Set(webhooksig.Header, webhooksig.Sign(d.Secret, body))
	}
	resp, err := s.dest.client.Do(req)
	if rule := netguard.RuleOf(err); rule != "" {
		return 0, &refusedTarget{rule: rule}
	}
	if err != nil {
		return 0, errUnreachable
	}
	defer func() { _ = resp.Body.Close() }()                      //nolint:errcheck // the body was read or is not needed; a close error changes nothing
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) //nolint:errcheck // drained only so the connection is reused; the status decides
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, fmt.Errorf("the destination answered %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

// webhookMessage is a signed webhook's body; a receiver dedupes on event_id, since delivery is at least once.
type webhookMessage struct {
	EventID     string     `json:"event_id"`
	Event       AlertEvent `json:"event"`
	Title       string     `json:"title"`
	URL         string     `json:"url,omitempty"`
	WorkspaceID string     `json:"workspace_id"`
	SubjectType string     `json:"subject_type,omitempty"`
	SubjectID   string     `json:"subject_id,omitempty"`
	SentAt      time.Time  `json:"sent_at"`
}

// messageBody is the one short message each kind takes: the title and a link back, nothing else from the event.
func messageBody(d *Destination, row *Delivery, now time.Time) ([]byte, error) {
	switch d.Kind {
	case DestinationSlack:
		return json.Marshal(map[string]string{"text": slackText(row.Title, row.Link)})
	case DestinationDiscord:
		// No mention in a name can ping a Discord server.
		return json.Marshal(map[string]any{"content": strings.TrimSpace(row.Title + "\n" + row.Link), "allowed_mentions": map[string][]string{"parse": {}}})
	}
	return json.Marshal(webhookMessage{
		EventID: row.EventKey, Event: row.Event, Title: row.Title, URL: row.Link, WorkspaceID: d.WorkspaceID,
		SubjectType: string(row.SubjectType), SubjectID: row.SubjectID, SentAt: now,
	})
}

var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// slackText escapes what Slack reads as markup, so a stack's name can't become a link or a mention.
func slackText(title, link string) string {
	text := slackEscaper.Replace(title)
	if link == "" {
		return text
	}
	return text + " <" + link + "|Open in Nexul>"
}

// pageLink is the absolute address of a page under a workspace, empty while the instance has no address.
func (s *NotificationService) pageLink(ctx context.Context, workspaceID, path string) (string, error) {
	if s.dest.links == nil {
		return "", nil
	}
	base, err := s.dest.links.WorkspaceURL(ctx, workspaceID)
	if err != nil {
		return "", fmt.Errorf("link to workspace %s: %w", workspaceID, err)
	}
	if base == "" {
		return "", nil
	}
	return strings.TrimRight(base, "/") + path, nil
}

// onDeployUpdated sends a failed deploy once, keyed by the deploy: its log lines after the failure repeat the status.
func (s *NotificationService) onDeployUpdated(ctx context.Context, e deployUpdatedEvent) error {
	if s.dest == nil || e.Status != "failed" || s.dest.stacks == nil {
		return nil
	}
	name, projectID, workspaceID, err := s.dest.stacks.StackPlace(ctx, e.StackID)
	if err != nil {
		return err
	}
	return s.sendAlert(ctx, alert{
		event: AlertDeployFailed, key: "deploy_failed:" + e.ID,
		n:     notice{subjectType: SubjectStack, subjectID: e.StackID, workspaceID: workspaceID, projectID: projectID},
		title: fmt.Sprintf("Deploy failed on %s", name), path: "/stacks/" + e.StackID + "/deploys/" + e.ID,
	})
}

func (s *NotificationService) alertServiceDown(ctx context.Context, e serviceOutageEvent) error {
	st := e.stackNotice
	return s.sendAlert(ctx, alert{
		event: AlertServiceDown, key: evtKey(ctx), n: notice{subjectType: SubjectStack, subjectID: st.StackID, workspaceID: st.WorkspaceID, projectID: st.ProjectID},
		title: fmt.Sprintf("%s crashed on %s: %s", e.Service, e.StackName, exitReason(e)), path: "/stacks/" + st.StackID,
	})
}

func (s *NotificationService) alertErrorRate(ctx context.Context, e errorRateEvent) error {
	st := e.stackNotice
	return s.sendAlert(ctx, alert{
		event: AlertErrorRate, key: evtKey(ctx), n: notice{subjectType: SubjectStack, subjectID: st.StackID, workspaceID: st.WorkspaceID, projectID: st.ProjectID},
		title: fmt.Sprintf("5xx at %s on %s over the last %d minutes, above %s", percentText(e.PeakPercent), e.StackName, e.WindowMinutes, percentText(e.LimitPercent)),
		path:  "/stacks/" + st.StackID,
	})
}

// alertCheckFailed goes to the destinations taking service_down: a stack failing its check from outside is down too.
func (s *NotificationService) alertCheckFailed(ctx context.Context, e checkEvent) error {
	st := e.stackNotice
	return s.sendAlert(ctx, alert{
		event: AlertServiceDown, key: evtKey(ctx), n: notice{subjectType: SubjectStack, subjectID: st.StackID, workspaceID: st.WorkspaceID, projectID: st.ProjectID},
		title: checkFailedText(e), path: "/stacks/" + st.StackID,
	})
}

// alertPlayWaiting names the play, never its target's title, which may be a ticket's or a doc's.
func (s *NotificationService) alertPlayWaiting(ctx context.Context, e playRunFinishedEvent) error {
	n := playNotice(e, "")
	title := fmt.Sprintf("%s is waiting on an answer", e.PlayLabel)
	if e.Reminder {
		title = fmt.Sprintf("%s is still waiting on an answer", e.PlayLabel)
	}
	if e.WaitsFor != "" {
		title = fmt.Sprintf("%s still waits for %s", e.PlayLabel, e.WaitsFor)
	}
	return s.sendAlert(ctx, alert{event: AlertPlayWaiting, key: evtKey(ctx), n: n, title: title, path: subjectPath(n)})
}

// subjectPath is the page a play's target opens on, the inbox for a kind with no page of its own.
func subjectPath(n notice) string {
	switch n.subjectType {
	case SubjectTicket:
		return "/tickets/" + n.subjectID
	case SubjectDoc:
		return "/docs/" + n.subjectID
	case SubjectStack:
		return "/stacks/" + n.subjectID
	case SubjectInterview:
		return "/projects/" + n.subjectID + "/interview"
	}
	return "/inbox"
}
