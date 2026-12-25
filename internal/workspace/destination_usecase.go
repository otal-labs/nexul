package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// destinations is the outbound half of notifications (ADR 0227): what a workspace's chosen events post outside Nexul.
type destinations struct {
	repo   DestinationRepo
	gate   DestinationGate
	stacks StackPlaces
	links  WorkspaceLinks
	client *http.Client
	// refuse is the dial's own rule (netguard.Outbound), asked again when a destination is saved; nil asks nothing.
	refuse func(netip.AddrPort) string
	sends  sends
}

// DestinationGate is Gate with the instance-wide question of who may close an account.
type DestinationGate interface {
	Gate
	HoldsAnywhere(ctx context.Context, userID string, action permissions.Action) (bool, error)
}

// WithDestinations wires notification destinations; without it no event leaves the instance. client is
// NewDestinationClient in production, and refuse the rule its dial checks, so saving a destination names the rule at once.
func (s *NotificationService) WithDestinations(repo DestinationRepo, gate DestinationGate, stacks StackPlaces, links WorkspaceLinks, client *http.Client, refuse func(netip.AddrPort) string) *NotificationService {
	s.dest = &destinations{repo: repo, gate: gate, stacks: stacks, links: links, client: client, refuse: refuse, sends: sends{inflight: map[string]bool{}, log: slog.Default()}}
	return s
}

func (s *NotificationService) destinationsWired() (*destinations, error) {
	if s.dest == nil {
		return nil, fmt.Errorf("%w: notification destinations are not set up on this server", apperrs.ErrInvalid)
	}
	return s.dest, nil
}

// ListDestinations is a workspace's destinations, each with its owner's name and its last send; it needs
// destinations:read there. A last send about something the reader cannot open keeps its outcome but not its line.
func (s *NotificationService) ListDestinations(ctx context.Context, workspaceID string) ([]*Destination, error) {
	d, err := s.destinationsWired()
	if err != nil {
		return nil, err
	}
	if err := d.gate.Require(ctx, workspaceID, permissions.DestinationsRead); err != nil {
		return nil, err
	}
	ds, err := d.repo.ListDestinations(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for _, dest := range ds {
		if dest.OwnerName, err = s.users.NameForUserID(ctx, dest.OwnerID); err != nil {
			return nil, fmt.Errorf("name the owner of destination %s: %w", dest.ID, err)
		}
		if last := dest.LastDelivery; last != nil && !s.readsDelivery(ctx, workspaceID, last) {
			last.Title = ""
		}
	}
	return ds, nil
}

// DestinationDeliveries is a destination's last DeliveryLogSize sends, newest first, without those about something the
// reader cannot open; it needs destinations:read.
func (s *NotificationService) DestinationDeliveries(ctx context.Context, id string) ([]*Delivery, error) {
	d, dest, err := s.destination(ctx, id, permissions.DestinationsRead)
	if err != nil {
		return nil, err
	}
	rows, err := d.repo.Deliveries(ctx, dest.ID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row *Delivery) bool { return !s.readsDelivery(ctx, dest.WorkspaceID, row) }), nil
}

// onDestinationChanged tells everyone who may see the workspace's destinations that one was switched off with the account
// that set it up: they may have relied on it, and they can switch it on again or ask someone who can.
func (s *NotificationService) onDestinationChanged(ctx context.Context, e DestinationChangedEvent) error {
	if !e.OwnerClosed || s.dest == nil || s.members == nil || s.access == nil {
		return nil
	}
	d, err := s.dest.repo.GetDestination(ctx, e.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	userIDs, err := s.members.ListMemberUserIDs(ctx, d.WorkspaceID)
	if err != nil {
		return fmt.Errorf("list members for workspace %s: %w", d.WorkspaceID, err)
	}
	userIDs, err = reached(ctx, userIDs, func(ctx context.Context, id string) bool {
		return s.access.HasPermission(ctx, id, d.WorkspaceID, permissions.DestinationsRead)
	})
	if err != nil {
		return err
	}
	n := notice{subjectType: SubjectDestination, subjectID: d.ID, workspaceID: d.WorkspaceID,
		subjectTitle: d.Name + " was switched off, since the account that set it up was disabled or removed"}
	return s.fanOutByUserID(ctx, evtKey(ctx), n, KindDestinationOff, userIDs)
}

// StoppingWith is the destinations that stop when userID's account is disabled or removed, for whoever may do that or
// move a sign-in, which disables an account too. It names those whose workspace lets the asker read them, and counts the rest.
func (s *NotificationService) StoppingWith(ctx context.Context, userID string) (*StoppingDestinations, error) {
	d, err := s.destinationsWired()
	if err != nil {
		return nil, err
	}
	closes := false
	for _, action := range []permissions.Action{permissions.AccountsWrite, permissions.AccountsDelete, permissions.SignInsMove} {
		held, err := d.gate.HoldsAnywhere(ctx, actorID(ctx), action)
		if err != nil {
			return nil, fmt.Errorf("check %s: %w", action, err)
		}
		closes = closes || held
	}
	if !closes {
		return nil, fmt.Errorf("%w: accounts:write, accounts:delete or sign_ins:move required", apperrs.ErrForbidden)
	}
	owned, err := d.repo.DestinationsOf(ctx, strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	out := &StoppingDestinations{Destinations: []OwnedDestination{}}
	for _, o := range owned {
		err := d.gate.Require(ctx, o.WorkspaceID, permissions.DestinationsRead)
		if permissions.Refused(err) {
			out.Others++
			continue
		}
		if err != nil {
			return nil, err
		}
		out.Destinations = append(out.Destinations, o)
	}
	return out, nil
}

// readsDelivery is whether the caller may open what a send was about; a test is about nothing.
func (s *NotificationService) readsDelivery(ctx context.Context, workspaceID string, row *Delivery) bool {
	if row.SubjectType == "" {
		return true
	}
	n := notice{subjectType: row.SubjectType, subjectID: row.SubjectID, workspaceID: workspaceID, projectID: row.ProjectID}
	return s.canOpen(ctx, n, actorID(ctx))
}

// ErrDestinationOnOwnDevice refuses adding or changing where notifications are sent to anything but a person's own
// session: a token's access ends when it is revoked, while a destination it pointed out of the instance would not.
var ErrDestinationOnOwnDevice = fmt.Errorf("%w: add a notification destination in the web app, or change one in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// CreateDestination adds a destination to a workspace; it needs destinations:write there. A signed webhook given no
// secret gets one the server makes, returned this once.
func (s *NotificationService) CreateDestination(own identity.OwnDevice, workspaceID string, in DestinationInput) (SavedDestination, error) {
	ctx := own.Context()
	d, err := s.destinationsWired()
	if err != nil {
		return SavedDestination{}, err
	}
	if err := d.gate.Require(ctx, workspaceID, permissions.DestinationsWrite); err != nil {
		return SavedDestination{}, err
	}
	dest, err := s.newDestination(ctx, workspaceID, in)
	if err != nil {
		return SavedDestination{}, err
	}
	if err := d.repo.CreateDestination(ctx, dest, destinationChanged(dest, false)); err != nil {
		return SavedDestination{}, err
	}
	saved := SavedDestination{Destination: dest}
	if strings.TrimSpace(in.Secret) == "" {
		saved.NewSecret = dest.Secret
	}
	return saved, nil
}

func (s *NotificationService) newDestination(ctx context.Context, workspaceID string, in DestinationInput) (*Destination, error) {
	name, err := checkDestinationName(in.Name)
	if err != nil {
		return nil, err
	}
	if err := checkDestinationKind(in.Kind); err != nil {
		return nil, err
	}
	host, err := checkDestinationURL(in.URL)
	if err != nil {
		return nil, err
	}
	if err := s.dest.reachable(ctx, host); err != nil {
		return nil, err
	}
	secret := strings.TrimSpace(in.Secret)
	if err := checkDestinationSecret(in.Kind, secret); err != nil {
		return nil, err
	}
	events, err := checkAlertEvents(in.Events)
	if err != nil {
		return nil, err
	}
	projectID, err := s.checkDestinationProject(ctx, workspaceID, in.ProjectID)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	dest := &Destination{
		ID: ids.New(), WorkspaceID: workspaceID, Name: name, Kind: in.Kind, URL: strings.TrimSpace(in.URL), URLHost: host,
		Events: events, ProjectID: projectID, Enabled: true, OwnerID: actorID(ctx), CreatedAt: now, UpdatedAt: now, Secret: secret,
	}
	if in.Kind != DestinationWebhook || secret != "" {
		return dest, nil
	}
	dest.Secret = newSigningSecret()
	return dest, nil
}

// UpdateDestination patches a destination; it needs destinations:write. Whoever changes its URL, events or project
// becomes its owner, whose access every later send is checked against, so nobody points a wider reader's destination
// at their own endpoint. rotate_secret gives a webhook a new signing secret, returned this once.
func (s *NotificationService) UpdateDestination(own identity.OwnDevice, id string, p DestinationPatch) (SavedDestination, error) {
	ctx := own.Context()
	d, dest, err := s.destination(ctx, id, permissions.DestinationsWrite)
	if err != nil {
		return SavedDestination{}, err
	}
	change, err := s.checkedPatch(ctx, dest, p)
	if err != nil {
		return SavedDestination{}, err
	}
	var saved SavedDestination
	if p.RotateSecret && dest.Kind != DestinationWebhook {
		return SavedDestination{}, fmt.Errorf("%w: only a webhook destination has a signing secret to rotate", apperrs.ErrInvalid)
	}
	// One lost with its address gets a new one with the new address, or it would be signed with nothing.
	if p.RotateSecret || (p.URL != nil && dest.Kind == DestinationWebhook && dest.Secret == "") {
		saved.NewSecret = newSigningSecret()
	}
	saved.Destination, err = d.repo.UpdateDestination(ctx, dest.ID, func(now *Destination) {
		change(now)
		if saved.NewSecret != "" {
			now.Secret = saved.NewSecret
		}
		now.UpdatedAt = s.now().UTC()
	}, destinationChanged(dest, false))
	if err != nil {
		return SavedDestination{}, err
	}
	return saved, nil
}

// checkedPatch checks p before the write, since a check asks the network and the project's access, and returns what it
// sets, so the write leaves every other field as it is stored then.
func (s *NotificationService) checkedPatch(ctx context.Context, dest *Destination, p DestinationPatch) (func(*Destination), error) {
	var sets []func(*Destination)
	if p.Name != nil {
		name, err := checkDestinationName(*p.Name)
		if err != nil {
			return nil, err
		}
		sets = append(sets, func(d *Destination) { d.Name = name })
	}
	if p.URL != nil {
		host, err := checkDestinationURL(*p.URL)
		if err != nil {
			return nil, err
		}
		if err := s.dest.reachable(ctx, host); err != nil {
			return nil, err
		}
		sets = append(sets, func(d *Destination) { d.URL, d.URLHost, d.OwnerID = strings.TrimSpace(*p.URL), host, actorID(ctx) })
	}
	if p.Events != nil {
		events, err := checkAlertEvents(*p.Events)
		if err != nil {
			return nil, err
		}
		sets = append(sets, func(d *Destination) { d.Events, d.OwnerID = events, actorID(ctx) })
	}
	if p.ProjectID != nil {
		projectID, err := s.checkDestinationProject(ctx, dest.WorkspaceID, *p.ProjectID)
		if err != nil {
			return nil, err
		}
		sets = append(sets, func(d *Destination) { d.ProjectID, d.OwnerID = projectID, actorID(ctx) })
	}
	if p.Enabled != nil {
		sets = append(sets, func(d *Destination) {
			d.Enabled = *p.Enabled
			if d.Enabled {
				d.Failures = 0
			}
			// It sends only what an active owner may read, so whoever switches on a closed account's becomes its owner.
			if d.Enabled && d.OwnerClosed {
				d.OwnerID, d.OwnerClosed = actorID(ctx), false
			}
		})
	}
	return func(d *Destination) {
		for _, set := range sets {
			set(d)
		}
	}, nil
}

// DeleteDestination removes a destination with its delivery log; it needs destinations:write.
func (s *NotificationService) DeleteDestination(ctx context.Context, id string) error {
	d, dest, err := s.destination(ctx, id, permissions.DestinationsWrite)
	if err != nil {
		return err
	}
	return d.repo.DeleteDestination(ctx, dest.ID, destinationChanged(dest, true))
}

// TestDestination sends a test message now, switched off or not, and records the result in its log, without counting
// towards switching it off; it needs destinations:write. A refused send is the returned delivery's error, not the call's.
func (s *NotificationService) TestDestination(ctx context.Context, id string) (*Delivery, error) {
	_, dest, err := s.destination(ctx, id, permissions.DestinationsWrite)
	if err != nil {
		return nil, err
	}
	link, err := s.pageLink(ctx, dest.WorkspaceID, "/configuration/notifications")
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	row := &Delivery{
		ID: ids.New(), DestinationID: dest.ID, EventKey: "test:" + ids.New(), Event: AlertTest, Title: "Test from Nexul: " + dest.Name + " is set up",
		Link: link, Status: DeliverySent, Attempts: 1, NextAttemptAt: now, CreatedAt: now,
	}
	status, sendErr := s.post(ctx, dest, row)
	row.HTTPStatus = status
	if sendErr != nil {
		row.Status, row.Error = DeliveryFailed, sendErr.Error()
	}
	if err := s.dest.repo.Enqueue(ctx, []*Delivery{row}, destinationChanged(dest, false)); err != nil {
		return nil, err
	}
	return row, nil
}

// destination reads one destination and checks the caller holds action in its workspace; one they cannot see is not
// found.
func (s *NotificationService) destination(ctx context.Context, id string, action permissions.Action) (*destinations, *Destination, error) {
	d, err := s.destinationsWired()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil, fmt.Errorf("%w: a destination id is required", apperrs.ErrInvalid)
	}
	dest, err := d.repo.GetDestination(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil, fmt.Errorf("%w: destination %s; notification_list with destinations true lists a workspace's", apperrs.ErrNotFound, id)
	}
	if err != nil {
		return nil, nil, err
	}
	if err := d.gate.Require(ctx, dest.WorkspaceID, action); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil, nil, fmt.Errorf("destination %s: %w", id, apperrs.ErrNotFound)
		}
		return nil, nil, err
	}
	return d, dest, nil
}

// checkDestinationProject takes "" for every project, or a project of the workspace the caller may open.
func (s *NotificationService) checkDestinationProject(ctx context.Context, workspaceID, projectID string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", nil
	}
	refused := fmt.Errorf("%w: project_id is not a project of this workspace you can open; project_list lists them", apperrs.ErrInvalid)
	if s.projects == nil {
		return "", refused
	}
	p, err := s.projects.Get(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && p.WorkspaceID != workspaceID) {
		return "", refused
	}
	if err != nil {
		return "", err
	}
	err = s.dest.gate.RequireProject(ctx, projectID, permissions.Member)
	if permissions.Refused(err) {
		return "", refused
	}
	return projectID, err
}

func destinationChanged(d *Destination, removed bool) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicDestinationChanged, Payload: DestinationChangedEvent{ID: d.ID, WorkspaceID: d.WorkspaceID, Removed: removed}}
}

// newSigningSecret is 32 random bytes as hex, the key a receiver checks X-Nexul-Signature with.
func newSigningSecret() string {
	secret := crypto.RandomHex(32)
	redact.Learn(secret)
	return secret
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}

// reachable refuses a destination whose host is, or resolves to, an address the dial would refuse, naming the host and
// the rule but not the address, which is the server's network's to know. A name that does not resolve now is left to
// the send, whose dial checks again whatever it resolves to then.
func (d *destinations) reachable(ctx context.Context, host string) error {
	if d.refuse == nil {
		return nil
	}
	addrs := []netip.Addr{}
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = append(addrs, ip)
	}
	if len(addrs) == 0 {
		lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		resolved, err := net.DefaultResolver.LookupNetIP(lookup, "ip", host)
		if err != nil {
			return nil
		}
		addrs = resolved
	}
	for _, a := range addrs {
		if why := d.refuse(netip.AddrPortFrom(a, 443)); why != "" {
			return fmt.Errorf("%w: %s is %s", apperrs.ErrInvalid, host, why)
		}
	}
	return nil
}
