package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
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

func (a deployMachineLookupAdapter) FirstSeen(ctx context.Context, name string) (time.Time, error) {
	m, err := a.machines.GetByName(ctx, name)
	if err != nil {
		return time.Time{}, err
	}
	return m.FirstSeen, nil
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
		dc := deploy.DiscoveredContainer{Name: c.Name, Image: c.Image, Status: c.Status, Ports: c.Ports, TunnelID: c.TunnelID, Project: c.ComposeProject()}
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

func (r stackJobRunner) RunInContainer(ctx context.Context, in shelljob.Container, run shelljob.Run, sink shelljob.Sink) error {
	return r.handler.RunInContainer(ctx, in, runner.ShellRun{ID: run.ID, Script: run.Command, Timeout: run.Timeout}, runner.JobSink(sink))
}

func (r stackJobRunner) StopRun(ctx context.Context, runID string) error {
	return r.handler.CancelShell(ctx, runID)
}

// databaseRunner adapts the runner WS handler to deploy's DatabaseRunner seam (ADR 0017).
type databaseRunner struct{ handler *runner.Handler }

func (r databaseRunner) Online(machine string) bool { return r.handler.MachineOnline(machine) }

func (r databaseRunner) Work(ctx context.Context, w deploy.DatabaseWork) (deploy.DatabaseAnswer, error) {
	f, err := r.handler.WorkOnDatabase(ctx, runner.DumpWork{
		Machine: w.Machine, Slug: w.Slug, Container: w.Container, Script: w.Script, Timeout: w.Timeout,
		Dump: runner.Dump{Action: w.Do, File: w.File, Marker: w.Marker, SHA256: w.SHA256},
	})
	if errors.Is(err, runner.ErrDumpOutcomeUnknown) {
		return deploy.DatabaseAnswer{}, deploy.ErrDatabaseWorkUnknown
	}
	if err != nil {
		return deploy.DatabaseAnswer{}, err
	}
	return deploy.DatabaseAnswer{Error: f.Error, ExitCode: f.ExitCode, Size: f.Dump.Size, SHA256: f.Dump.SHA256, Tables: f.Dump.Tables, Says: f.Dump.Says,
		Data: f.Dump.Data, Prints: f.Dump.Prints, NeverStarted: f.Dump.NeverStarted}, nil
}

func (r databaseRunner) Open(ctx context.Context, machine, slug, file string) (io.ReadCloser, int64, error) {
	return r.handler.OpenDump(ctx, machine, slug, file)
}

func (r databaseRunner) Put(ctx context.Context, machine, slug, file, sum string, size int64, from io.Reader) error {
	return r.handler.PutDump(ctx, machine, slug, file, sum, size, from)
}

// imageScanner adapts the runner WS handler to deploy's ImageScanner seam (ADR 0017).
type imageScanner struct{ *runner.Handler }

func (s imageScanner) Online(machine string) bool { return s.MachineOnline(machine) }

// stackSleeper adapts the runner WS handler to deploy's StackSleeper seam (ADR 0017).
type stackSleeper struct{ *runner.Handler }

// wireCopyRoutes joins deploy's branch copies, which sleep and ask for a sign-in, to the routes dns gives their gateways.
func wireCopyRoutes(svc *coreServices, store *storage.Store, sleeper deploy.StackSleeper, authSecret string) {
	svc.deploySvc.SetSleep(store.StackSleep, sleeper, func(ctx context.Context, machine string) error {
		return svc.dnsSvc.SyncMachineRoutes(asServer(ctx), machine)
	})
	svc.deploySvc.SetPreviewLogin(store.PreviewSessions, crypto.DeriveKey("nexul preview login key:"+authSecret), func(ctx context.Context) string {
		if ses := auth.SessionFromCtx(ctx); ses != nil {
			return ses.ID
		}
		return ""
	})
	svc.dnsSvc.SetCopyRoutes(copyRoutes(svc.deploySvc))
}

// asServer is a request's context without whoever made it: a gateway must hear of a change also when its author may not see the
// gateway's own stack, which would leave a closed preview open.
func asServer(ctx context.Context) context.Context {
	return logging.CtxWithLogger(nobody{ctx}, logging.FromCtx(ctx))
}

// nobody is a context without its values, the person who asked among them.
type nobody struct{ context.Context }

func (nobody) Value(any) any { return nil }

// copyRoutes adapts deploy's sleeping copies to the routes dns gives a proxy gateway (ADR 0420).
func copyRoutes(svc *deploy.Service) dns.CopyRoutes {
	return dns.CopyRoutes{
		Sleeps: func(ctx context.Context, containerIDs []string) (map[string]dns.RouteState, error) {
			sleeps, err := svc.RouteStates(ctx, containerIDs)
			out := make(map[string]dns.RouteState, len(sleeps))
			for id, r := range sleeps {
				out[id] = dns.RouteState(r)
			}
			return out, err
		},
		Strays: func(ctx context.Context, machine string, exps []*dns.Exposure) ([]string, error) {
			routes := make([]deploy.GatewayRoute, 0, len(exps))
			for _, e := range exps {
				routes = append(routes, deploy.GatewayRoute{ID: e.ID, Container: e.ServiceID, Name: e.Service})
			}
			return svc.StrayRoutesToClose(ctx, machine, routes)
		},
		Closed: svc.IsClosedCopy,
		Path:   deploy.AsleepPath, AsleepSuffix: deploy.AsleepSuffix, CheckSuffix: deploy.CheckSuffix, CheckAgent: deploy.CheckAgent, CheckHeader: deploy.ProbeHeader,
		LoginPath: deploy.PreviewLoginPath, EnterRoute: deploy.PreviewEnterRoute, EnterPath: deploy.PreviewEnterPath, GatewayProof: svc.GatewayProof,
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
