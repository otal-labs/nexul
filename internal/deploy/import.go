package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// ImportNetwork mirrors the runner domain's discovered-network shape so deploy never imports runner (ADR 0017).
type ImportNetwork struct {
	Name    string
	Address string
}

// DiscoveredContainer mirrors the runner domain's observed-container shape so deploy never imports runner (ADR 0017).
type DiscoveredContainer struct {
	Name     string
	Image    string
	Status   string
	Networks []ImportNetwork
	Ports    []string
	// TunnelID is the Cloudflare tunnel a discovered cloudflared container connects (runner read it off the token).
	TunnelID string
	// Project is the compose project its labels name, "" for none.
	Project string
}

// AdoptGatewayInput is what the dns domain needs to adopt a running tunnel as a gateway: the tunnel, the
// adopted cloudflared container row backing it, the networks it sits on, and the containers on the machine
// its routes may target (container name → services.id), so each routed hostname becomes an exposure.
type AdoptGatewayInput struct {
	TunnelID    string
	Machine     string
	ServiceID   string
	ServiceName string
	Networks    []string
	Targets     map[string]string
}

// AdoptedGateway reports what adopting one tunnel produced.
type AdoptedGateway struct {
	GatewayID string
	Exposed   []string
	Unmatched []string
}

// GatewayAdopter is the dns seam Import uses for a ticked tunnel gateway; deploy never imports dns (ADR 0017).
type GatewayAdopter interface {
	AdoptTunnelGateway(ctx context.Context, in AdoptGatewayInput) (*AdoptedGateway, error)
}

// GatewayAdoption is one ticked gateway's outcome in the import result: adopted with its hostnames, or the
// reason it could not be (no Cloudflare connector, no tunnel token on the container), never a failed import.
type GatewayAdoption struct {
	Name      string   `json:"name"`
	GatewayID string   `json:"gateway_id,omitempty"`
	Exposed   []string `json:"exposed"`
	Unmatched []string `json:"unmatched"`
	Error     string   `json:"error,omitempty"`
}

// MachineRef is a machine as a picker lists it.
type MachineRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MachineLookup resolves a machine id to its name, since Stack.Machine is the name, not the id (ADR 0017).
type MachineLookup interface {
	MachineName(ctx context.Context, machineID string) (string, error)
	// Machines lists every machine, past the machine checks DeployTargets applies.
	Machines(ctx context.Context) ([]MachineRef, error)
	// Named reports whether a machine has this name now, asking for that one alone.
	Named(ctx context.Context, name string) (bool, error)
	// FirstSeen is when the machine of this name was enrolled, or ErrNotFound.
	FirstSeen(ctx context.Context, name string) (time.Time, error)
}

// DeployTargets lists the machines the caller may Deploy to, so a picker offers only what a stack can be aimed at.
func (s *Service) DeployTargets(ctx context.Context) ([]MachineRef, error) {
	out := []MachineRef{}
	if s.machines == nil {
		return out, nil
	}
	if s.gate == nil {
		return out, permissions.Ungated(ctx)
	}
	all, err := s.machines.Machines(ctx)
	if err != nil {
		return nil, fmt.Errorf("list machines: %w", err)
	}
	for _, m := range all {
		err := s.gate.RequireMachine(ctx, m.ID, permissions.MachinesDeploy)
		if permissions.Refused(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// MachineDiscoverer fetches fresh observed facts for a machine's containers, the runner-domain seam Import
// uses instead of trusting client-supplied facts (ADR 0017).
type MachineDiscoverer interface {
	DiscoverContainers(ctx context.Context, machineID string) ([]DiscoveredContainer, error)
}

// ImportStackGroup is one compose project's ticked container names (spec §8).
type ImportStackGroup struct {
	Project    string   `json:"project"`
	Containers []string `json:"containers"`
}

// ImportRequest is the ticked selection from the machine-discovery wizard (spec §8). ProjectID is required:
// the spec doesn't say which workspace project an adopted stack belongs to, so Import asks for it explicitly,
// the same way a normal CreateStack does.
type ImportRequest struct {
	ProjectID  string             `json:"project_id"`
	Stacks     []ImportStackGroup `json:"stacks"`
	Standalone []string           `json:"standalone"`
	Gateways   []string           `json:"gateways"`
}

// ImportResult reports what Import adopted: the stacks, and each ticked gateway's outcome.
type ImportResult struct {
	Stacks   []*Stack          `json:"stacks"`
	Gateways []GatewayAdoption `json:"gateways"`
}

// Import adopts machine-discovery selections as unmanaged stacks (spec §8, issue 08): one stack per compose
// project (slug = project name) and one stack-of-one per standalone container, each filled from freshly
// observed facts. Re-import matches by container name within the machine's stack and updates observed facts;
// it never deletes.
func (s *Service) Import(ctx context.Context, machineID string, req ImportRequest) (*ImportResult, error) {
	if s.machines == nil || s.discoverer == nil {
		return nil, fmt.Errorf("%w: machine import is not configured", apperrs.ErrConflict)
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		return nil, fmt.Errorf("%w: project is required", apperrs.ErrInvalid)
	}
	if err := s.requireImport(ctx, machineID, req); err != nil {
		return nil, err
	}
	machineName, err := s.machines.MachineName(ctx, machineID)
	if err != nil {
		return nil, fmt.Errorf("resolve machine %s: %w", machineID, err)
	}
	byName, err := s.discovered(ctx, machineID)
	if err != nil {
		return nil, err
	}
	if err := s.requireUnclaimed(ctx, machineName, req); err != nil {
		return nil, err
	}
	if err := requireOwnProject(req.Stacks, byName); err != nil {
		return nil, err
	}

	stacks := make([]*Stack, 0, len(req.Stacks)+len(req.Standalone))
	for _, group := range req.Stacks {
		stack, err := s.importStack(ctx, req.ProjectID, machineName, group.Project, group.Containers, byName)
		if err != nil {
			return nil, err
		}
		stacks = append(stacks, stack)
	}
	for _, name := range req.Standalone {
		stack, err := s.importStack(ctx, req.ProjectID, machineName, name, []string{name}, byName)
		if err != nil {
			return nil, err
		}
		stacks = append(stacks, stack)
	}
	gateways := make([]GatewayAdoption, 0, len(req.Gateways))
	for _, name := range req.Gateways {
		// A gateway belongs to the instance, not to the project its routes happen to reach (ADR 0079).
		stack, err := s.importStack(ctx, "", machineName, name, []string{name}, byName)
		if err != nil {
			return nil, err
		}
		stacks = append(stacks, stack)
		gateways = append(gateways, s.adoptGateway(ctx, req.ProjectID, machineName, stack, byName[name]))
	}
	return &ImportResult{Stacks: stacks, Gateways: gateways}, nil
}

// discovered is what runs on the machine now, by container name.
func (s *Service) discovered(ctx context.Context, machineID string) (map[string]DiscoveredContainer, error) {
	observed, err := s.discoverer.DiscoverContainers(ctx, machineID)
	if err != nil {
		return nil, fmt.Errorf("discover machine %s: %w", machineID, err)
	}
	byName := make(map[string]DiscoveredContainer, len(observed))
	for _, c := range observed {
		byName[c.Name] = c
	}
	return byName, nil
}

// requireOwnProject refuses containers grouped under another name than their compose project's: a runner asked to run
// something in one tells whose it is by that label, or by its name (ADR 0480). One that is gone by now has nothing to say.
func requireOwnProject(groups []ImportStackGroup, byName map[string]DiscoveredContainer) error {
	for _, group := range groups {
		slug := Slug(group.Project, dnsLabelMaxLen)
		for _, name := range group.Containers {
			c, there := byName[name]
			if !there || Slug(c.Project, dnsLabelMaxLen) == slug || Slug(name, dnsLabelMaxLen) == slug {
				continue
			}
			if c.Project == "" {
				return fmt.Errorf("%w: container %q is in no compose project, so not in %q; import it as standalone", apperrs.ErrInvalid, name, group.Project)
			}
			return fmt.Errorf("%w: container %q is in the compose project %q, not %q; import it under that name", apperrs.ErrInvalid, name, c.Project, group.Project)
		}
	}
	return nil
}

// requireImport takes Deploy to on the machine, which a machine the caller can't see answers as not found, and
// stacks:write in the target project, and anywhere too, with dns:write, when a gateway, an instance stack, comes along.
func (s *Service) requireImport(ctx context.Context, machineID string, req ImportRequest) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	if err := s.gate.RequireMachine(ctx, machineID, permissions.MachinesDeploy); err != nil {
		return err
	}
	if err := s.requireIn(ctx, req.ProjectID, permissions.StacksWrite); err != nil {
		return err
	}
	if len(req.Gateways) == 0 {
		return nil
	}
	if err := s.requireIn(ctx, "", permissions.StacksWrite); err != nil {
		return err
	}
	return s.gate.RequireAnywhere(ctx, permissions.DNSWrite)
}

// requireUnclaimed refuses a selection that names a stack or a container another project has on the machine, before
// anything is written: a slug is unique per machine, whatever the project, and joining theirs would hand it over. A
// gateway may join the instance's own stack. Nor does a container leave a branch copy that asks for a sign-in. A stack the caller already has there still takes stacks:write on it.
func (s *Service) requireUnclaimed(ctx context.Context, machineName string, req ImportRequest) error {
	bySlug, byContainer, err := s.claimsOn(ctx, machineName)
	if err != nil {
		return err
	}
	picks := slices.Clone(req.Stacks)
	for _, name := range slices.Concat(req.Standalone, req.Gateways) {
		picks = append(picks, ImportStackGroup{Project: name, Containers: []string{name}})
	}
	firstGateway := len(req.Stacks) + len(req.Standalone)
	for i, pick := range picks {
		foreign := func(st *Stack) bool {
			return st != nil && st.ProjectID != req.ProjectID && (i < firstGateway || st.ProjectID != "")
		}
		holder := bySlug[Slug(pick.Project, dnsLabelMaxLen)]
		if foreign(holder) {
			return fmt.Errorf("%w: a stack outside this project is named %q on %s already", apperrs.ErrConflict, pick.Project, machineName)
		}
		if j := slices.IndexFunc(pick.Containers, func(name string) bool { return foreign(byContainer[name]) }); j >= 0 {
			return fmt.Errorf("%w: container %q on %s belongs to a stack outside this project", apperrs.ErrConflict, pick.Containers[j], machineName)
		}
		// Under a second stack, a hostname would lead to the preview past its sign-in.
		closed := func(st *Stack) bool { return st != nil && st.RequireLogin && st != holder }
		if j := slices.IndexFunc(pick.Containers, func(name string) bool { return closed(byContainer[name]) || closed(bySlug[name]) }); j >= 0 {
			return fmt.Errorf("%w: container %q on %s is a branch copy's that asks for a Nexul sign-in", apperrs.ErrConflict, pick.Containers[j], machineName)
		}
		if holder == nil {
			continue
		}
		if err := s.requireStack(ctx, holder, permissions.StacksWrite); err != nil {
			return err
		}
	}
	return nil
}

// claimsOn is every stack on the machine, by its slug and by the names of the containers it tracks.
func (s *Service) claimsOn(ctx context.Context, machineName string) (bySlug, byContainer map[string]*Stack, err error) {
	stacks, err := s.stacks.ListByProject(ctx, "")
	if err != nil {
		return nil, nil, fmt.Errorf("list stacks on %s: %w", machineName, err)
	}
	bySlug, byContainer = map[string]*Stack{}, map[string]*Stack{}
	byID, stackIDs := map[string]*Stack{}, []string{}
	for _, st := range stacks {
		if st.Machine == machineName {
			bySlug[st.Slug], byID[st.ID] = st, st
			stackIDs = append(stackIDs, st.ID)
		}
	}
	rows, err := s.services.ListByStacks(ctx, stackIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("list containers on %s: %w", machineName, err)
	}
	for _, r := range rows {
		if r.ContainerName != "" {
			byContainer[r.ContainerName] = byID[r.StackID]
		}
	}
	return bySlug, byContainer, nil
}

// adoptGateway turns a ticked cloudflared container into a dns gateway with one exposure per routed hostname.
// The container itself was already adopted as a stack-of-one so the canvas has a node for the gateway to sit
// on; anything that stops the gateway part lands on the row's Error instead of failing the import.
func (s *Service) adoptGateway(ctx context.Context, projectID, machineName string, stack *Stack, c DiscoveredContainer) GatewayAdoption {
	out := GatewayAdoption{Name: c.Name, Exposed: []string{}, Unmatched: []string{}}
	if c.TunnelID == "" {
		out.Error = "no tunnel token on the container, so there is no tunnel to adopt"
		return out
	}
	if s.adopter == nil {
		out.Error = "gateway adoption is not configured"
		return out
	}
	rows, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil || len(rows) == 0 {
		out.Error = fmt.Sprintf("adopted container row for %s is missing", c.Name)
		return out
	}
	targets, err := s.containerTargets(ctx, projectID, machineName)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	networks := make([]string, 0, len(c.Networks))
	for _, n := range c.Networks {
		networks = append(networks, n.Name)
	}
	adopted, err := s.adopter.AdoptTunnelGateway(ctx, AdoptGatewayInput{
		TunnelID: c.TunnelID, Machine: machineName, ServiceID: rows[0].ID, ServiceName: c.Name,
		Networks: networks, Targets: targets,
	})
	if err != nil {
		out.Error = err.Error()
		return out
	}
	out.GatewayID = adopted.GatewayID
	if adopted.Exposed != nil {
		out.Exposed = adopted.Exposed
	}
	if adopted.Unmatched != nil {
		out.Unmatched = adopted.Unmatched
	}
	return out
}

// containerTargets maps every container Nexul tracks on the machine within the project, by its runtime
// container name (what a tunnel ingress route names), to its services.id.
func (s *Service) containerTargets(ctx context.Context, projectID, machineName string) (map[string]string, error) {
	stacks, err := s.stacks.ListByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list stacks for project %s: %w", projectID, err)
	}
	var stackIDs []string
	for _, st := range stacks {
		if st.Machine == machineName {
			stackIDs = append(stackIDs, st.ID)
		}
	}
	rows, err := s.services.ListByStacks(ctx, stackIDs)
	if err != nil {
		return nil, fmt.Errorf("list containers for project %s on %s: %w", projectID, machineName, err)
	}
	targets := map[string]string{}
	for _, r := range rows {
		if r.ContainerName != "" {
			targets[r.ContainerName] = r.ID
		}
		targets[r.Name] = r.ID
	}
	return targets, nil
}

// importStack finds-or-creates the unmanaged stack for slugSource on machineName, upserts one container per
// name with its freshly observed facts, then publishes TopicStackCreated carrying the newly adopted rows: the
// topology subscriber anchors one node per container from that payload, so an event without them draws nothing.
func (s *Service) importStack(ctx context.Context, projectID, machineName, slugSource string, names []string, byName map[string]DiscoveredContainer) (*Stack, error) {
	slug, now := Slug(slugSource, dnsLabelMaxLen), s.now().UTC()
	stack, err := s.stackToImport(ctx, Stack{
		ID: ids.New(), ProjectID: projectID, Name: slugSource, Slug: slug, Machine: machineName,
		Strategy: StrategyCompose, Managed: false,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return nil, err
	}
	defer s.stackTurn(stack.ID)()
	// Read again in its turn: the save below writes the whole stack, so a variable set meanwhile must be in it.
	if stack, err = s.stacks.GetByID(ctx, stack.ID); err != nil {
		return nil, fmt.Errorf("get stack %s on %s: %w", slug, machineName, err)
	}
	// What is imported was found on this machine, whatever was left on another before.
	foundHere := stack.ContainersMachine != ""
	stack.ContainersMachine = ""
	known, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list containers for stack %s: %w", slug, err)
	}
	tracked := make(map[string]bool, len(known))
	for _, c := range known {
		tracked[c.Name] = true
	}
	for _, name := range names {
		if err := s.importContainer(ctx, stack.ID, slug, name, byName[name]); err != nil {
			return nil, err
		}
	}
	// Read the rows back rather than reusing the ids built above: Upsert keeps an existing row's id on re-import.
	adopted, err := s.services.ListByStack(ctx, stack.ID)
	if err != nil {
		return nil, fmt.Errorf("list containers for stack %s: %w", slug, err)
	}
	var newly []Container
	for _, c := range adopted {
		if !tracked[c.Name] {
			newly = append(newly, *c)
		}
	}
	if len(newly) == 0 && !foundHere {
		return stack, nil
	}
	stack.UpdatedAt = now
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicStackCreated, Payload: newStackEvent(*stack, newly)}
	if err := s.stacks.Update(ctx, stack, evt); err != nil {
		return nil, fmt.Errorf("publish adopted containers for stack %s: %w", slug, err)
	}
	return stack, nil
}

// stackToImport is the stack that has fresh's slug on its machine already, or fresh, created.
func (s *Service) stackToImport(ctx context.Context, fresh Stack) (*Stack, error) {
	stack, err := s.stacks.GetBySlugAndMachine(ctx, fresh.Slug, fresh.Machine)
	if err == nil {
		return stack, nil
	}
	if !errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("get stack %s on %s: %w", fresh.Slug, fresh.Machine, err)
	}
	fresh = applyStackDefaults(fresh)
	if err := s.stacks.Create(ctx, &fresh); err != nil {
		return nil, fmt.Errorf("create unmanaged stack %s: %w", fresh.Slug, err)
	}
	return &fresh, nil
}

// importContainer upserts one observed container by (stack, name); an unmatched name (discovery ran again and
// no longer sees it) still gets a row so the wizard's ticked selection is honored, just with facts left blank.
func (s *Service) importContainer(ctx context.Context, stackID, slug, name string, c DiscoveredContainer) error {
	svc := &Container{
		ID: ids.New(), StackID: stackID, Name: name, ContainerName: name,
		Image: c.Image, Status: mapObservedStatus(c.Status), Ports: c.Ports, ObservedAt: s.now().UTC(),
	}
	for _, n := range c.Networks {
		svc.Networks = append(svc.Networks, Network(n))
	}
	if err := s.services.Upsert(ctx, svc); err != nil {
		return fmt.Errorf("upsert container %s for stack %s: %w", name, slug, err)
	}
	return nil
}

// mapObservedStatus folds docker's container states onto the domain's ServiceStatus enum (spec §8: "status
// from the report").
func mapObservedStatus(dockerStatus string) ServiceStatus {
	switch dockerStatus {
	case "running":
		return ServiceStatusRunning
	case "exited", "dead":
		return ServiceStatusExited
	default:
		return ServiceStatusStopped
	}
}
