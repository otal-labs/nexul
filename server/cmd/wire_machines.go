package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
)

// deployGatewayAdopterAdapter adapts dns's AdoptTunnelGateway to deploy's GatewayAdopter seam (ADR 0017).
type deployGatewayAdopterAdapter struct {
	dns *dns.Service
}

func (a deployGatewayAdopterAdapter) AdoptTunnelGateway(ctx context.Context, in deploy.AdoptGatewayInput) (*deploy.AdoptedGateway, error) {
	adopted, err := a.dns.AdoptTunnelGateway(ctx, dns.AdoptTunnelGatewayInput{
		TunnelID: in.TunnelID, Machine: in.Machine, ServiceID: in.ServiceID, ServiceName: in.ServiceName,
		Networks: in.Networks, Targets: in.Targets,
	})
	if err != nil {
		return nil, err
	}
	return &deploy.AdoptedGateway{GatewayID: adopted.Gateway.ID, Exposed: adopted.Exposed, Unmatched: adopted.Unmatched}, nil
}

// runnerTunnelDescriberAdapter adapts dns's DescribeTunnel to runner's TunnelDescriber seam (ADR 0017: runner never
// imports dns), so the import door can show what a discovered cloudflared container already serves.
type runnerTunnelDescriberAdapter struct {
	dns *dns.Service
}

func (a runnerTunnelDescriberAdapter) DescribeTunnel(ctx context.Context, tunnelID string) (*runner.TunnelInfo, error) {
	info, err := a.dns.DescribeTunnel(ctx, tunnelID)
	if err != nil {
		return nil, err
	}
	out := &runner.TunnelInfo{ID: info.ID, Name: info.Name, Status: info.Status, Tracked: info.Tracked}
	for _, r := range info.Routes {
		out.Routes = append(out.Routes, runner.TunnelRoute{Hostname: r.Hostname, Service: r.Service})
	}
	for _, r := range info.Records {
		out.Records = append(out.Records, runner.TunnelRecord{Name: r.Name, Content: r.Content})
	}
	return out, nil
}

// deployMachineLookupAdapter adapts runner's machines to deploy's MachineLookup seam (ADR 0017: deploy never imports runner).
type deployMachineLookupAdapter struct {
	runner   *runner.Service
	machines *storage.MachinesRepo
}

func (a deployMachineLookupAdapter) MachineName(ctx context.Context, machineID string) (string, error) {
	return fieldOf(ctx, machineID, a.runner.GetMachine, func(m *runner.Machine) string { return m.Name })
}

// Machines lists every machine from storage, past the runner domain's own checks; DeployTargets filters them.
func (a deployMachineLookupAdapter) Machines(ctx context.Context) ([]deploy.MachineRef, error) {
	ms, err := a.machines.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.MachineRef, len(ms))
	for i, m := range ms {
		out[i] = deploy.MachineRef{ID: m.ID, Name: m.Name}
	}
	return out, nil
}

func (a deployMachineLookupAdapter) Named(ctx context.Context, name string) (bool, error) {
	_, err := a.machines.GetByName(ctx, name)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// deployMachineDiscovererAdapter adapts runner's discovery to deploy's MachineDiscoverer seam (ADR 0017); Import
// uses this instead of trusting client-supplied facts about a machine's containers.
type deployMachineDiscovererAdapter struct {
	runner *runner.Service
}

func (a deployMachineDiscovererAdapter) DiscoverContainers(ctx context.Context, machineID string) ([]deploy.DiscoveredContainer, error) {
	report, err := a.runner.Discover(ctx, machineID)
	if err != nil {
		return nil, err
	}
	out := make([]deploy.DiscoveredContainer, 0, len(report.Containers))
	for _, c := range report.Containers {
		dc := deploy.DiscoveredContainer{Name: c.Name, Image: c.Image, Status: c.Status, Ports: c.Ports, TunnelID: c.TunnelID}
		for _, n := range c.Networks {
			dc.Networks = append(dc.Networks, deploy.ImportNetwork{Name: n.Name, Address: n.Address})
		}
		out = append(out, dc)
	}
	return out, nil
}

// deployLogSourceAdapter adapts the runner WS handler's log streams to deploy's LogSource seam (ADR 0017).
type deployLogSourceAdapter struct {
	handler *runner.Handler
}

func (a deployLogSourceAdapter) OpenLogs(ctx context.Context, machine, container string, tail int, follow bool) (deploy.LogFeed, error) {
	feed, err := a.handler.OpenLogs(ctx, machine, container, tail, follow)
	if err != nil {
		return nil, err
	}
	return runnerLogFeed{feed: feed}, nil
}

// stackJobRunner adapts the runner WS handler to deploy's JobRunner seam (ADR 0017).
type stackJobRunner struct {
	handler *runner.Handler
}

func (r stackJobRunner) Online(machine string) bool { return r.handler.MachineOnline(machine) }

func (r stackJobRunner) RunInContainer(ctx context.Context, machine, container string, run shelljob.Run, sink shelljob.Sink) error {
	return r.handler.RunInContainer(ctx, machine, container, runner.ShellRun{ID: run.ID, Script: run.Command, Timeout: run.Timeout}, runner.JobSink(sink))
}

func (r stackJobRunner) StopRun(ctx context.Context, runID string) error {
	return r.handler.CancelShell(ctx, runID)
}

// stackSleeper adapts the runner WS handler to deploy's StackSleeper seam (ADR 0017).
type stackSleeper struct{ *runner.Handler }

// sleepRoutes adapts deploy's sleeping copies to the routes dns gives a proxy gateway (ADR 0420).
func sleepRoutes(svc *deploy.Service) dns.SleepRoutes {
	return dns.SleepRoutes{
		Sleeps: func(ctx context.Context, containerIDs []string) (map[string]dns.RouteSleep, error) {
			sleeps, err := svc.RouteSleeps(ctx, containerIDs)
			out := make(map[string]dns.RouteSleep, len(sleeps))
			for id, r := range sleeps {
				out[id] = dns.RouteSleep(r)
			}
			return out, err
		},
		Path: deploy.AsleepPath, AsleepSuffix: deploy.AsleepSuffix, CheckSuffix: deploy.CheckSuffix, CheckAgent: deploy.CheckAgent,
	}
}

type runnerLogFeed struct {
	feed *runner.LogFeed
}

func (f runnerLogFeed) Next(ctx context.Context) ([]containerlog.Line, error) {
	lines, err := f.feed.Next(ctx)
	out := make([]containerlog.Line, len(lines))
	for i, l := range lines {
		out[i] = containerlog.Line(l)
	}
	return out, err
}

func (f runnerLogFeed) Close() { f.feed.Close() }

// runnerHostKind adapts the runner use-cases to the shared host_create and host_delete MCP tools.
type runnerHostKind struct {
	svc *runner.Service
}

func (k runnerHostKind) Enroll(ctx context.Context, name, machine string) (any, error) {
	return k.svc.CreateEnrollment(ctx, name, machine)
}

func (k runnerHostKind) Remove(ctx context.Context, id string) error {
	return k.svc.RemoveRunner(ctx, id)
}

func (k runnerHostKind) RevokeCode(ctx context.Context, id string) error {
	return k.svc.RevokeEnrollment(ctx, id)
}

// machineHostKind lets host_delete remove a machine, so deleting one costs no tool of its own; a machine is never enrolled.
type machineHostKind struct {
	svc *runner.Service
}

func (k machineHostKind) Enroll(context.Context, string, string) (any, error) {
	return nil, fmt.Errorf("%w: a machine appears when a runner enrolls on it; use host_create with kind runner and a machine name", apperrs.ErrInvalid)
}

func (k machineHostKind) Remove(ctx context.Context, id string) error {
	return k.svc.DeleteMachine(ctx, id)
}

// automationsHostKind adapts the automations host use-cases to the shared host_create and host_delete MCP tools.
type automationsHostKind struct {
	svc *automations.HostsService
}

func (k automationsHostKind) Enroll(ctx context.Context, name, machine string) (any, error) {
	return k.svc.CreateEnrollment(ctx, name, machine)
}

func (k automationsHostKind) Remove(ctx context.Context, id string) error {
	return k.svc.Remove(ctx, id)
}

// runnerAutomationsHostsAdapter lets machine_list file automations hosts under their machines (ADR 0017: runner
// never imports automations).
type runnerAutomationsHostsAdapter struct {
	svc *automations.HostsService
}

func (a runnerAutomationsHostsAdapter) ListAutomationsHosts(ctx context.Context) ([]runner.AutomationsHost, error) {
	hosts, err := a.svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]runner.AutomationsHost, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, runner.AutomationsHost{ID: h.ID, Name: h.Name, Machine: h.Machine, Version: h.Version, Connected: h.Connected, LastSeen: h.LastSeen})
	}
	return out, nil
}
