package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logstore"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// MCPTools returns the machine and instance tools: machines with their runners and queue, discovery, and upgrades.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		machineListTool(s),
		machineDiscoverTool(s),
		machineUpdateTool(s),
		instanceGetTool(s),
		instanceUpgradeTool(s),
	}
}

type machineListIn struct {
	ID       string             `json:"id,omitempty" jsonschema:"One machine's id, to read it alone."`
	Commands *machineCommandsIn `json:"commands,omitzero" jsonschema:"With id only: also returns the commands run on its runners."`
	Metrics  *machineMetricsIn  `json:"metrics,omitzero" jsonschema:"With id only: also returns its disk and memory percent over time."`
	mcptool.PageArgs
}

type machineCommandsIn struct {
	JobID string `json:"job_id,omitempty" jsonschema:"One command's job_id, to read it with its output; omit for the newest 10 without output."`
}

type machineMetricsIn struct {
	Hours int `json:"hours,omitempty" jsonschema:"Hours back, 1 to 168; default 24."`
}

// mcpCommandsListed is how many recent commands machine_list returns with commands.
const mcpCommandsListed = 10

type machineResult struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	StackRoot        string    `json:"stack_root"`
	ReportedHostname string    `json:"reported_hostname,omitempty"`
	LastSeen         time.Time `json:"last_seen"`
	// Actions are what you hold on this machine: machines:see, machines:deploy, machines:write (Manage), machines:delete,
	// machines:shell (Run commands).
	Actions permissions.Set `json:"actions"`
	Runners []runnerResult  `json:"runners"`
	// ShellEnabled is whether command_run may run commands on its runners.
	ShellEnabled bool           `json:"shell_enabled"`
	Commands     []shelljob.Job `json:"commands,omitempty"`
	// DiskAlert is the machine's disk rule switch; DiskAlertSince is when its disk went over it, absent while under.
	DiskAlert      bool            `json:"disk_alert"`
	DiskAlertSince *time.Time      `json:"disk_alert_since,omitempty"`
	Metrics        *MachineMetrics `json:"metrics,omitempty"`
	// AutomationsHosts are the automations hosts filed under this machine; their ids are host_delete's, as is the machine's own.
	AutomationsHosts []automationsHostResult `json:"automations_hosts"`
}

type automationsHostResult struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Connected bool      `json:"connected"`
	LastSeen  time.Time `json:"last_seen"`
}

// runnerResult and jobResult name a job's stack and machine in CONTEXT.md terms, not the wire's service and target.
type runnerResult struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Version    string     `json:"version"`
	Connected  bool       `json:"connected"`
	LastSeen   time.Time  `json:"last_seen"`
	RunningJob *jobResult `json:"running_job"`
	// Shell is "off" when the runner's own switch refuses commands whatever the machine's says; "on", or absent offline.
	Shell string `json:"shell,omitempty"`
	// Managers is each secrets manager the runner can name, with its state ("ready", "token rejected" or "unreachable").
	Managers []ManagerState `json:"managers"`
}

type jobResult struct {
	ID      string      `json:"id"`
	Kind    RequestKind `json:"kind"`
	Stack   string      `json:"stack,omitempty"`
	Machine string      `json:"machine,omitempty"`
	// TriggeredBy is who started the job.
	TriggeredBy string `json:"triggered_by,omitempty"`
	// RequestedAt is when a queued job began to wait; StartedAt is when a runner took a running job.
	RequestedAt *time.Time `json:"requested_at,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	// OtherStack is a job of a stack whose deploys the caller may not read, so the rest is left out.
	OtherStack bool `json:"other_stack,omitempty"`
}

// machineList pages the machines; the queue and any runner not yet tied to a machine ride along unpaged.
type machineList struct {
	mcptool.Page[machineResult]
	UnassignedRunners []runnerResult `json:"unassigned_runners,omitempty"`
	// UnassignedAutomationsHosts are hosts filed under a machine no runner has joined.
	UnassignedAutomationsHosts []automationsHostResult `json:"unassigned_automations_hosts,omitempty"`
	// OpenEnrollments are the unused codes the caller may revoke; their ids are host_delete's code_id.
	OpenEnrollments []OpenEnrollment `json:"open_enrollments,omitempty"`
	Queue           []jobResult      `json:"queue"`
}

func machineListTool(s *Service) mcptool.Tool {
	return mcptool.New("machine_list", "List machines",
		"Lists the machines you can see with their stack root, runners, automations hosts, and queued deploys, whose "+
			"job ids are deploy ids for deploy_list. Use a machine's name as stack_create's machine, its id for "+
			"machine_discover, machine_import and, with kind machine, host_delete, and a runner's id as command_run's "+
			"runner_id. open_enrollments lists unused "+
			"enrollment codes you may revoke, never the codes themselves; host_delete revokes one by its id.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(ctx context.Context, in machineListIn) (any, error) {
			machines, err := s.ListMachineViews(ctx)
			if err != nil {
				return nil, err
			}
			runners, err := s.ListRunners(ctx)
			if err != nil {
				return nil, err
			}
			queue, err := s.ListQueue(ctx)
			if err != nil {
				return nil, err
			}
			r, err := s.reach(ctx)
			if err != nil {
				return nil, err
			}
			hosts, err := s.listAutomationsHosts(ctx, r, machines)
			if err != nil {
				return nil, err
			}
			codes, err := s.ListEnrollments(ctx)
			if err != nil {
				return nil, err
			}
			results, unassigned := groupRunners(machines, runners)
			results, unassignedHosts := groupAutomationsHosts(results, hosts)
			if in.ID != "" {
				return oneMachine(ctx, s, results, in)
			}
			jobs := make([]jobResult, 0, len(queue))
			for _, q := range queue {
				jobs = append(jobs, jobResult{ID: q.ID, Kind: q.Kind, Stack: q.Service, Machine: q.Target, TriggeredBy: q.TriggeredBy, RequestedAt: timePtr(q.RequestedAt), OtherStack: q.OtherStack})
			}
			return machineList{
				Page: mcptool.Paginate(results, in.PageArgs), UnassignedRunners: unassigned,
				UnassignedAutomationsHosts: unassignedHosts, OpenEnrollments: codes, Queue: jobs,
			}, nil
		}).With(mcptool.Needs("commands", "id"), mcptool.Needs("metrics", "id"))
}

// oneMachine is the machine in.ID names, with its commands when asked for; one the caller can't see is not found.
func oneMachine(ctx context.Context, s *Service, results []machineResult, in machineListIn) (machineResult, error) {
	i := slices.IndexFunc(results, func(m machineResult) bool { return m.ID == in.ID })
	if i < 0 {
		return machineResult{}, fmt.Errorf("%w: machine %s; machine_list lists them", apperrs.ErrNotFound, in.ID)
	}
	m := results[i]
	if in.Metrics != nil {
		hours := cmp.Or(in.Metrics.Hours, 24)
		metrics, err := s.MachineMetrics(ctx, m.ID, hours)
		if err != nil {
			return machineResult{}, err
		}
		m.Metrics = metrics
	}
	if in.Commands == nil {
		return m, nil
	}
	if in.Commands.JobID == "" {
		jobs, _, err := s.ListShellJobs(ctx, m.ID, paging.Window{Limit: mcpCommandsListed})
		m.Commands = jobs
		return m, err
	}
	job, err := s.GetShellJob(ctx, in.Commands.JobID)
	if err != nil {
		return machineResult{}, err
	}
	if job.MachineID != m.ID {
		return machineResult{}, fmt.Errorf("%w: command %s did not run on %s", apperrs.ErrNotFound, in.Commands.JobID, m.Name)
	}
	job.TailForAgent()
	m.Commands = []shelljob.Job{*job}
	return m, nil
}

// groupRunners files each runner under its machine by name; a runner whose machine is unresolved is returned apart.
func groupRunners(machines []MachineView, runners []RunnerView) ([]machineResult, []runnerResult) {
	byName := make(map[string][]runnerResult, len(machines))
	var unassigned []runnerResult
	known := make(map[string]bool, len(machines))
	for _, m := range machines {
		known[m.Name] = true
	}
	for _, r := range runners {
		if !known[r.Machine] {
			unassigned = append(unassigned, toRunnerResult(r))
			continue
		}
		byName[r.Machine] = append(byName[r.Machine], toRunnerResult(r))
	}
	out := make([]machineResult, 0, len(machines))
	for _, m := range machines {
		rs := byName[m.Name]
		out = append(out, machineResult{
			ID: m.ID, Name: m.Name, StackRoot: m.StackRoot, ReportedHostname: m.ReportedHostname,
			LastSeen: m.LastSeen, Actions: m.Actions, Runners: rs, ShellEnabled: m.ShellEnabled,
			DiskAlert: m.DiskAlert, DiskAlertSince: m.DiskAlertSince,
		})
	}
	return out, unassigned
}

// groupAutomationsHosts files each host under the machine of its name; a host on no known machine is returned apart.
func groupAutomationsHosts(machines []machineResult, hosts []AutomationsHost) ([]machineResult, []automationsHostResult) {
	index := make(map[string]int, len(machines))
	for i := range machines {
		index[machines[i].Name] = i
		machines[i].AutomationsHosts = []automationsHostResult{}
	}
	var unassigned []automationsHostResult
	for _, h := range hosts {
		r := automationsHostResult{ID: h.ID, Name: h.Name, Version: h.Version, Connected: h.Connected, LastSeen: h.LastSeen}
		i, ok := index[h.Machine]
		if !ok {
			unassigned = append(unassigned, r)
			continue
		}
		machines[i].AutomationsHosts = append(machines[i].AutomationsHosts, r)
	}
	return machines, unassigned
}

func toRunnerResult(r RunnerView) runnerResult {
	out := runnerResult{ID: r.ID, Name: r.Name, Version: r.Version, Connected: r.Connected, LastSeen: r.LastSeen, Shell: r.Shell, Managers: r.Managers}
	if out.Managers == nil {
		out.Managers = []ManagerState{}
	}
	if j := r.RunningJob; j != nil {
		out.RunningJob = &jobResult{ID: j.ID, Kind: j.Kind, Stack: j.Service, TriggeredBy: j.TriggeredBy, StartedAt: timePtr(j.StartedAt), OtherStack: j.OtherStack}
	}
	return out
}

// timePtr leaves a zero time out of the result, as a job from before the field existed has none.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

type machineDiscoverIn struct {
	ID string `json:"id" jsonschema:"The machine's id, from machine_list."`
}

func machineDiscoverTool(s *Service) mcptool.Tool {
	return mcptool.New("machine_discover", "Discover machine",
		"Asks an idle runner on the machine what is running there and returns the containers no stack tracks yet "+
			"(compose projects, standalone containers, cloudflared gateways with their routed hostnames) plus the "+
			"machine's docker networks. Use it before machine_import and pass the names it returns. It changes nothing, "+
			"needs Manage on the machine, and fails if no runner there is connected and idle.",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in machineDiscoverIn) (any, error) {
			grouped, err := s.DiscoverForImport(ctx, in.ID)
			if errors.Is(err, apperrs.ErrNotFound) {
				return nil, fmt.Errorf("%w; machine_list lists machines", err)
			}
			if err != nil {
				return nil, err
			}
			return withoutLabels(grouped), nil
		})
}

type machineUpdateIn struct {
	ID        string `json:"id" jsonschema:"The machine's id, from machine_list."`
	DiskAlert *bool  `json:"disk_alert,omitempty" jsonschema:"Turns its disk rule on or off."`
}

func machineUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("machine_update", "Update machine",
		"Changes a machine's settings and returns it. disk_alert is off until set; on, a root disk over 85 percent for "+
			"10 minutes tells the machine's managers, and again once back under. It needs Manage on the machine.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in machineUpdateIn) (any, error) {
			return s.UpdateMachine(ctx, in.ID, MachinePatch{DiskAlert: in.DiskAlert})
		})
}

// withoutLabels drops docker labels, compose and image metadata the choice of what to import never needs.
func withoutLabels(g GroupedDiscovery) GroupedDiscovery {
	strip := func(cs []DiscoveredContainer) {
		for i := range cs {
			cs[i].Labels = nil
		}
	}
	for _, st := range g.Stacks {
		strip(st.Containers)
	}
	strip(g.Standalone)
	strip(g.Gateways)
	return g
}

func instanceGetTool(s *Service) mcptool.Tool {
	return mcptool.New("instance_get", "Get instance",
		"Returns the instance's running version and release channel, the channel's newest release, whether an upgrade "+
			"can start now and if not why, the latest upgrade record, and the enterprise license (licensee, features, expiry, "+
			"state) the single sign-on settings (sso for OIDC, saml), the branding (product name, accent, themes, css), the "+
			"audit log's days kept and stream, email, its SMTP server and whether mail is on, and backups, the nightly backup's bucket and newest copies (instance_update changes them). Poll it after instance_upgrade; refresh asks "+
			"GitHub for a release from the last few minutes. Pass logs to also read the instance's own logs (server, "+
			"browser, runners, automations hosts), newest first, 100 lines by default, at most 500; pass the result's "+
			"until back with next_offset for the next page. It needs logs:read besides instance:read and never includes a "+
			"container's output; stack_get with logs reads that.",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in instanceGetIn) (any, error) {
			if in.Refresh {
				s.RefreshReleases()
			}
			status, err := s.UpgradeStatus(ctx)
			if err != nil {
				return nil, err
			}
			detail := instanceDetail{UpgradeStatus: status}
			if err := s.readInstanceSettings(ctx, &detail); err != nil {
				return nil, err
			}
			if in.StylingGuide {
				detail.StylingGuide = s.stylingGuide
			}
			if in.Logs == nil {
				return detail, nil
			}
			page, err := s.InstanceLogs(ctx, *in.Logs)
			detail.Logs = &page
			return detail, err
		})
}

// readInstanceSettings fills each settings read the server wired in.
func (s *Service) readInstanceSettings(ctx context.Context, detail *instanceDetail) error {
	for _, r := range []struct {
		read func(context.Context) (any, error)
		into *any
	}{
		{s.license, &detail.License}, {s.sso, &detail.SSO}, {s.saml, &detail.SAML}, {s.branding, &detail.Branding},
		{s.audit, &detail.Audit}, {s.email, &detail.Email}, {s.backups, &detail.Backups},
		{s.searchIndex, &detail.SearchIndex},
	} {
		if r.read == nil {
			continue
		}
		v, err := r.read(ctx)
		if err != nil {
			return err
		}
		*r.into = v
	}
	return nil
}

// instanceDetail is instance_get's answer: the upgrade facts, the enterprise license, and the logs read when asked for.
type instanceDetail struct {
	UpgradeStatus
	License      any            `json:"license,omitempty"`
	SSO          any            `json:"sso,omitempty"`
	SAML         any            `json:"saml,omitempty"`
	Branding     any            `json:"branding,omitempty"`
	Audit        any            `json:"audit,omitempty"`
	Email        any            `json:"email,omitempty"`
	Backups      any            `json:"backups,omitempty"`
	SearchIndex  any            `json:"search_index,omitempty"`
	StylingGuide string         `json:"styling_guide,omitempty"`
	Logs         *logstore.Page `json:"logs,omitempty"`
}

func instanceUpgradeTool(s *Service) mcptool.Tool {
	return mcptool.New("instance_upgrade", "Upgrade instance",
		"Upgrades the instance to its channel's newest release, as the settings page's Upgrade button does: it runs "+
			"`nexul upgrade` on the host, which restarts every Nexul service, so the server goes away for a while. It is "+
			"refused with the reason when instance_get says an upgrade cannot start. Returns the pending upgrade record; "+
			"poll instance_get for the outcome.",
		mcptool.Hints{},
		func(ctx context.Context, _ struct{}) (any, error) {
			return s.RequestUpgrade(ctx, mcpUpgradeActor(ctx))
		})
}

type instanceGetIn struct {
	Refresh      bool             `json:"refresh,omitempty" jsonschema:"Skip the few-minute release cache and ask GitHub for the newest release now."`
	Logs         *logstore.Params `json:"logs,omitzero" jsonschema:"Also read the instance's own logs, filtered by these optional fields. Needs logs:read."`
	StylingGuide bool             `json:"styling_guide,omitempty" jsonschema:"Also return how to write the branding's css."`
}

// mcpUpgradeActor is upgrade provenance for an MCP call (ADR 0049): "<user id>:mcp", empty with no actor.
func mcpUpgradeActor(ctx context.Context) string {
	a, ok := identity.ActorFromCtx(ctx)
	if !ok || a.ID == "" {
		return ""
	}
	return a.ID + ":mcp"
}
