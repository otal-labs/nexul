package pairing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// MCPTools returns the computer tools: pairing, setup runs and confirmations (ADR 0063), MCP tokens, and the skills setup installs.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		computerListTool(s), computerCreateTool(s), computerPairTool(s), computerDeleteTool(s), computerProjectCreateTool(s),
		computerSetupRunTool(s), computerSetupUpdateTool(s), computerMCPTokenCreateTool(), computerMCPTokenDeleteTool(s),
		skillGetTool(),
	}
}

type computerListIn struct {
	ID            string                   `json:"id,omitempty" jsonschema:"One computer's id, to read it alone with its T3 projects and containers."`
	ContainerLogs *computerContainerLogsIn `json:"container_logs,omitzero" jsonschema:"With id only: also one Docker container's last log lines."`
	RunnerLogs    *computerRunnerLogsIn    `json:"runner_logs,omitzero" jsonschema:"With id only: also its Nexul app's (runner's) last log lines."`
	Commands      *computerCommandsIn      `json:"commands,omitzero" jsonschema:"With id only: also returns the commands run on it."`
	ProjectID     string                   `json:"project_id,omitempty" jsonschema:"Instead returns answers: where a run in this project would land now per set of needs, and computers passed_over, from stored facts."`
	Needs         [][]string               `json:"needs,omitempty" jsonschema:"With project_id: up to 20 sets of labels, such as [[], [\"gpu\"]]. Omit for a play needing none."`
	Provider      string                   `json:"provider,omitempty" jsonschema:"With model."`
	Model         string                   `json:"model,omitempty" jsonschema:"With project_id: the play's own model."`
	TeamSessions  bool                     `json:"team_sessions,omitempty" jsonschema:"true instead lists the live sessions teammates show, in projects you can open."`
	mcptool.PageArgs
}

type computerContainerLogsIn struct {
	Container string `json:"container" jsonschema:"The container's name, from this computer's containers."`
	Tail      int    `json:"tail,omitzero" jsonschema:"Last lines to return, 1 to 1000. Defaults to 200."`
}

type computerRunnerLogsIn struct {
	Lines int `json:"lines,omitzero" jsonschema:"Last lines to return, 1 to 1000. Defaults to 200."`
}

// computerRunnerLogs is the last lines the computer's runner logged.
type computerRunnerLogs struct {
	Lines []containerlog.Line `json:"lines"`
}

// computerContainerLogs is the last lines one container on the computer printed.
type computerContainerLogs struct {
	Container string              `json:"container"`
	Lines     []containerlog.Line `json:"lines"`
}

type computerCreateIn struct {
	Name string `json:"name,omitempty" jsonschema:"Unused; the person names it in the web app."`
	ID   string `json:"id,omitempty" jsonschema:"One of your computers. Omit for a new one."`
}

type computerPairIn struct {
	ID            string            `json:"id" jsonschema:"One of your computers, from computer_list."`
	Name          string            `json:"name,omitempty" jsonschema:"A new name. With it, or any field below, the call only changes those and does not pair."`
	Position      *int              `json:"position,omitempty" jsonschema:"Place in your order, 0 for first: runs go to the first computer that can take them."`
	RunsAtOnce    *int              `json:"runs_at_once,omitempty" jsonschema:"Play runs it takes at a time, 1 to 5; a queued run waits while all are full."`
	ChatProjectID *string           `json:"chat_project_id,omitempty" jsonschema:"The T3 project, from computer_list with this computer's id, that @Agent chats outside any project run in; empty clears it."`
	ShellEnabled  *bool             `json:"shell_enabled,omitempty" jsonschema:"Whether command_run may run commands on it; false also stops the ones running."`
	PlaysOff      *bool             `json:"plays_off,omitempty" jsonschema:"true keeps all runs off it; commands still run."`
	AutoPlaysOff  *bool             `json:"auto_plays_off,omitempty" jsonschema:"true keeps the runs auto plays start off it; a pressed run still lands there."`
	SkipWhenSpent *bool             `json:"skip_when_spent,omitempty" jsonschema:"true passes it over while its provider's usage, in facts, is spent."`
	Labels        *[]string         `json:"labels,omitempty" jsonschema:"Replaces its labels (a-z, 0-9, dashes); a play needing a label runs only where it is."`
	InOrder       *bool             `json:"in_order,omitempty" jsonschema:"Shared with you under Run agents: true adds it to your order (at position), false removes it."`
	Restart       bool              `json:"restart,omitempty" jsonschema:"Restart the Nexul app there, such as for a PATH saved since; it drops off for a few seconds."`
	InstallTool   string            `json:"install_tool,omitempty" enum:"git,gh" jsonschema:"Install this tool with the command computer_list shows under its facts' tools; ask the person first, since it runs their package manager. Where sudo wants a password it refuses: only the web's Install button takes one."`
	GitIdentity   bool              `json:"git_identity,omitempty" jsonschema:"Give git on the computer your GitHub name and no-reply email where it has none; it never replaces a name or email already set."`
	Checkout      *computerCheckout `json:"checkout,omitzero" jsonschema:"The T3 project runs in one repository of a project use here, replacing that repository's pick."`
}

// computerCheckout is one picked checkout on a computer: the T3 project runs in one repository of a project use there.
type computerCheckout struct {
	ProjectID   string `json:"project_id" jsonschema:"From project_list."`
	Repository  string `json:"repository,omitempty" jsonschema:"owner/name from project_get; empty if it has none."`
	T3ProjectID string `json:"t3_project_id" jsonschema:"From computer_list with id."`
}

type computerDeleteIn struct {
	ID string `json:"id" jsonschema:"The computer's id, from computer_list."`
}

type computerProjectCreateIn struct {
	ID         string `json:"id" jsonschema:"The computer's id, from computer_list."`
	Repository string `json:"repository,omitempty" jsonschema:"The repository to clone, as owner/name; project_get lists a project's repositories. Give this or name, not both."`
	Name       string `json:"name,omitempty" jsonschema:"The folder name of a new empty project, with no slashes. Give this or repository, not both."`
}

type computerIDIn struct {
	ComputerID string `json:"computer_id" jsonschema:"The computer's id, from computer_list."`
}

type computerSetupRunIn struct {
	ComputerID   string                             `json:"computer_id" jsonschema:"The paired computer's id, from computer_list."`
	Provider     string                             `json:"provider,omitempty" jsonschema:"One provider's driver kind, for example codex, to run alone after its turn failed. Omit to run every provider."`
	Model        string                             `json:"model,omitempty" jsonschema:"With provider only: the model slug, as the harness lists it. Omit for the provider's default."`
	Providers    []string                           `json:"providers,omitempty" jsonschema:"Without provider only: the driver kinds to set up, for example [\"claude\", \"opencode\"]; the rest are remembered as skipped. Omit to run every provider."`
	Models       map[string]string                  `json:"models,omitempty" jsonschema:"Without provider only: the model slug per provider, keyed by driver kind, for example {\"codex\": \"gpt-5-mini\"}. A provider left out uses its default."`
	ModelOptions map[string][]harness.OptionSetting `json:"model_options,omitempty" jsonschema:"Options each provider's picked model runs with, keyed by driver kind like models, for example {\"codex\": [{\"id\": \"reasoningEffort\", \"value\": \"high\"}]}: a choice id for a select option, true or false for a switch, as the harness lists them per model. Only applies beside a picked model."`
	Folder       string                             `json:"folder,omitempty" jsonschema:"The absolute folder the turns run in, one a T3 Code project on that computer opens, for example /home/me/code/app. Omit for the pairing default."`
	SkillsOnly   bool                               `json:"skills_only,omitempty" jsonschema:"true only updates Nexul's skills and goes alone with computer_id: one turn on the first confirmed provider, on its saved model and folder."`
	Stop         bool                               `json:"stop,omitempty" jsonschema:"true with provider stops that provider's running setup or skills turn; it ends failed as Stopped."`
	Forget       bool                               `json:"forget,omitempty" jsonschema:"true with provider removes a provider T3 Code no longer lists from the computer's setup: its confirmation and its turns. One T3 Code still lists is refused; switch it off instead."`
}

type computerSetupUpdateIn struct {
	ComputerID    string   `json:"computer_id" jsonschema:"The paired computer's id, from computer_list."`
	Provider      string   `json:"provider,omitempty" jsonschema:"A provider's driver kind, for example claude, codex, or opencode, to change that provider's confirmation. Omit for the computer's overall confirmation."`
	Confirmed     bool     `json:"confirmed" jsonschema:"true confirms, false withdraws."`
	Skills        []string `json:"skills,omitempty" jsonschema:"With provider and confirmed true, required: the skill names this session's harness reported as discovered, for example [\"tdd\", \"nexul-memory\"]."`
	SkillsVersion string   `json:"skills_version,omitempty" jsonschema:"Without provider and with confirmed true: the skills_version skill_get returns, once every Nexul skill is written into every path it lists. Recorded for every confirmed provider."`
}

// computerResult is a computer as an agent reads it: no bearer token, and its setup and MCP token only on a list.
type computerResult struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Kind             harness.Kind           `json:"kind"`
	ServerURL        string                 `json:"server_url"`
	Paired           bool                   `json:"paired"`
	SessionExpiresAt *time.Time             `json:"session_expires_at,omitempty"`
	HarnessVersion   string                 `json:"harness_version,omitempty"`
	Runner           *ComputerRunner        `json:"runner,omitempty"`
	PairError        string                 `json:"pair_error,omitempty"`
	Setup            *Setup                 `json:"setup,omitempty"`
	MCPToken         *MCPToken              `json:"mcp_token,omitempty"`
	T3Projects       []harness.Project      `json:"t3_projects,omitempty"`
	T3ProjectsError  string                 `json:"t3_projects_error,omitempty"`
	EnrolledHostname string                 `json:"enrolled_hostname,omitempty"`
	Facts            *Facts                 `json:"facts,omitempty"`
	FactsAt          *time.Time             `json:"facts_at,omitempty"`
	Containers       []Container            `json:"containers,omitempty"`
	ContainersError  string                 `json:"containers_error,omitempty"`
	Sessions         []LiveSession          `json:"sessions,omitempty"`
	SessionsError    string                 `json:"sessions_error,omitempty"`
	ContainerLogs    *computerContainerLogs `json:"container_logs,omitempty"`
	RunnerLogs       *computerRunnerLogs    `json:"runner_logs,omitempty"`
	Commands         []shelljob.Job         `json:"commands,omitempty"`
	SharedRuns       []SharedRun            `json:"shared_runs,omitempty"`
	ShellEnabled     bool                   `json:"shell_enabled"`
	PlaysOff         bool                   `json:"plays_off,omitempty"`
	AutoPlaysOff     bool                   `json:"auto_plays_off,omitempty"`
	SkipWhenSpent    bool                   `json:"skip_when_spent,omitempty"`
	ShowSessions     bool                   `json:"show_sessions,omitempty"`
	Unfinished       bool                   `json:"unfinished,omitempty"`
	CreatedAt        *time.Time             `json:"created_at,omitempty"`
	Labels           []string               `json:"labels,omitempty"`
	DerivedLabels    []string               `json:"derived_labels,omitempty"`
	Shared           *SharedComputer        `json:"shared,omitempty"`
	Position         int                    `json:"position"`
	RunsAtOnce       int                    `json:"runs_at_once"`
	Running          int                    `json:"running"`
	ChatProjectID    string                 `json:"chat_project_id,omitempty"`
	// Checkouts are the T3 projects picked on the computer, one per project repository; set only when it was asked for alone.
	Checkouts []computerCheckout `json:"checkouts,omitzero"`
}

func toComputerResult(c Computer) computerResult {
	r := computerResult{
		ID: c.ID, Name: c.Name, Kind: c.Kind, ServerURL: c.ServerURL, Paired: c.Paired(), HarnessVersion: c.HarnessVersion, Runner: c.Runner,
		PairError: c.PairError, EnrolledHostname: c.EnrolledHostname, Facts: c.Facts, FactsAt: c.FactsAt, Position: c.Position, RunsAtOnce: c.RunsAtOnce, Running: c.Running,
		ChatProjectID: c.ChatProjectID, ShellEnabled: c.ShellEnabled, PlaysOff: c.PlaysOff, AutoPlaysOff: c.AutoPlaysOff, SkipWhenSpent: c.SkipWhenSpent, ShowSessions: c.ShowSessions, Labels: c.Labels, DerivedLabels: c.DerivedLabels,
	}
	if c.Unfinished {
		r.Unfinished, r.CreatedAt = true, &c.CreatedAt
	}
	if r.Paired {
		r.SessionExpiresAt = &c.TokenExpiresAt
	}
	return r
}

func computerListTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_list", "List paired computers",
		"Lists the computers you own in your order, each with its "+
			"position, runs_at_once, running, chat_project_id, setup confirmation (overall, per provider, newest "+
			"setup turn) and its MCP token's metadata, never the token. With id it adds its picked checkouts and the agent sessions going on there. "+
			"paired false means no harness session yet (pair_error says why); "+
			"no runner means it runs no agent work until its person moves it to the Nexul app in the "+
			"web app; no setup.confirmed_at needs setup first, which with no mcp_token its person runs in the web app. One with a runner carries facts "+
			"only you can read. With id it also lists its Docker containers; "+
			"container_logs and runner_logs (lines cut at 2000 characters) need its Nexul app connected. Computers shared with you follow, named "+
			"\"<owner>'s <computer> (shared)\", with runner state and shared (owner and your permissions: "+
			"computers:see, computers:run_agents, computers:run_commands, computers:read_logs); computers:read_logs "+
			"adds containers and both logs, container env values hidden. Its owner shares one with "+
			"permission_overwrite_update on resource_type computer.",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in computerListIn) (any, error) {
			userID := mcpActorID(ctx)
			if in.TeamSessions {
				team, err := s.TeamSessions(ctx)
				if err != nil {
					return nil, err
				}
				return mcptool.Paginate(team, in.PageArgs), nil
			}
			if in.ProjectID != "" {
				if len(in.Needs) == 0 {
					in.Needs = [][]string{nil}
				}
				asks := make([]PlacementAsk, 0, len(in.Needs))
				for _, needs := range in.Needs {
					asks = append(asks, PlacementAsk{Needs: needs, Provider: in.Provider, Model: in.Model})
				}
				answers, err := s.PlacementAnswers(ctx, userID, in.ProjectID, asks)
				if err != nil {
					return nil, err
				}
				return map[string]any{"answers": answers}, nil
			}
			computers, err := s.ListComputers(ctx, userID)
			if err != nil {
				return nil, err
			}
			if in.ID != "" {
				computers = slices.DeleteFunc(computers, func(c Computer) bool { return c.ID != in.ID })
			}
			if in.ID != "" && len(computers) == 0 {
				return nil, fmt.Errorf("%w: computer %s is not one of yours; computer_list without id lists them", apperrs.ErrNotFound, in.ID)
			}
			out := make([]computerResult, 0, len(computers))
			for _, c := range computers {
				r, err := listedComputer(ctx, s, userID, c, in.ID != "")
				if err != nil {
					return nil, err
				}
				out = append(out, r)
			}
			if in.ID != "" {
				if err := addComputerReads(ctx, s, userID, computers[0], in, &out[0]); err != nil {
					return nil, err
				}
			}
			return mcptool.Paginate(out, in.PageArgs), nil
		}).With(
		mcptool.Only("project_id", "needs", "provider", "model"),
		mcptool.Only("team_sessions", "limit", "offset"),
		mcptool.Needs("needs", "project_id"),
		mcptool.Needs("model", "project_id"),
		mcptool.Needs("provider", "model"),
		mcptool.Needs("container_logs", "id"),
		mcptool.Needs("runner_logs", "id"),
		mcptool.Needs("commands", "id"),
	)
}

// addComputerReads adds the logs and commands asked for alongside one computer.
func addComputerReads(ctx context.Context, s *Service, userID string, c Computer, in computerListIn, r *computerResult) error {
	var err error
	if in.ContainerLogs != nil {
		if r.ContainerLogs, err = containerLogsFor(ctx, s, userID, c, *in.ContainerLogs); err != nil {
			return err
		}
	}
	if in.RunnerLogs != nil {
		if r.RunnerLogs, err = runnerLogsFor(ctx, s, userID, c, *in.RunnerLogs); err != nil {
			return err
		}
	}
	if in.Commands != nil {
		r.Commands, err = commandsFor(ctx, s, userID, c, *in.Commands)
	}
	return err
}

// listedComputer adds the setup and MCP token reads, and the T3 projects and containers only when one computer was asked for.
func listedComputer(ctx context.Context, s *Service, userID string, c Computer, live bool) (computerResult, error) {
	if c.Shared != nil {
		r := computerResult{ID: c.ID, Name: c.SharedName(), Runner: c.Runner, Shared: c.Shared}
		if c.Shared.InOrder {
			r.Position = c.Position
		}
		if live && c.Shared.Permissions.Has(permissions.ComputersLogs) {
			r.Containers, r.ContainersError = listedContainers(ctx, s, userID, c)
		}
		return r, nil
	}
	r := toComputerResult(c)
	setup, err := s.GetSetup(ctx, userID, c.ID)
	if err != nil {
		return r, err
	}
	r.Setup = &setup
	if r.MCPToken, err = s.GetMCPToken(ctx, userID, c.ID); err != nil {
		return r, err
	}
	if !live {
		return r, nil
	}
	if r.Paired {
		if err := addT3Reads(ctx, s, userID, &r); err != nil {
			return r, err
		}
	}
	if r.Checkouts, err = pickedCheckouts(ctx, s, userID, c.ID); err != nil {
		return r, err
	}
	if r.SharedRuns, err = s.ListSharedRuns(ctx, userID, c.ID); err != nil {
		return r, err
	}
	if c.Facts != nil && c.Facts.Docker != nil && c.Facts.Docker.Available {
		r.Containers, r.ContainersError = listedContainers(ctx, s, userID, c)
	}
	return r, nil
}

// addT3Reads adds a computer's T3 projects and live sessions, asking for the second only once it answered the first, so
// one that is off is waited for once.
func addT3Reads(ctx context.Context, s *Service, userID string, r *computerResult) error {
	r.T3Projects, r.T3ProjectsError = listedT3Projects(ctx, s, userID, r.ID)
	if r.T3ProjectsError != "" {
		return nil
	}
	sessions, err := s.ComputerSessions(ctx, userID, r.ID)
	if err != nil {
		return err
	}
	r.Sessions, r.SessionsError = sessions.Sessions, sessions.Unread
	return nil
}

// pickedCheckouts are the caller's picks on computerID across the projects they can open.
func pickedCheckouts(ctx context.Context, s *Service, userID, computerID string) ([]computerCheckout, error) {
	links, err := s.ListProjectLinks(ctx, userID)
	if err != nil {
		return nil, err
	}
	var out []computerCheckout
	for _, l := range links {
		for _, c := range l.Checkouts {
			if c.ComputerID == computerID {
				out = append(out, computerCheckout{ProjectID: l.ProjectID, Repository: c.Repository, T3ProjectID: c.HarnessProjectID})
			}
		}
	}
	return out, nil
}

// listedT3Projects asks the computer's harness for its projects; a failure is a line, not the call's.
func listedT3Projects(ctx context.Context, s *Service, userID, computerID string) ([]harness.Project, string) {
	projects, err := s.ListProjects(ctx, userID, computerID)
	if err != nil {
		logging.FromCtx(ctx).Warn("computer t3 projects unavailable", "computer_id", computerID, "err", err)
		return nil, "T3 Code on this computer didn't list its projects; check it is running, then ask again."
	}
	return projects, ""
}

// listedContainers asks the computer's runner for its containers; like the T3 projects, a failure is a line, not the call's.
// A computer whose runner reported no Docker has none to list, which is no failure, for its owner and a sharee alike.
func listedContainers(ctx context.Context, s *Service, userID string, c Computer) ([]Container, string) {
	containers, err := s.ListContainers(ctx, userID, c.ID)
	if err != nil {
		if errors.Is(err, apperrs.ErrConflict) {
			return nil, ""
		}
		logging.FromCtx(ctx).Warn("computer containers unavailable", "computer_id", c.ID, "err", err)
		return nil, fmt.Sprintf("%s didn't list its containers; check its Nexul app is connected, then ask again.", c.Name)
	}
	return containers, ""
}

func containerLogsFor(ctx context.Context, s *Service, userID string, c Computer, in computerContainerLogsIn) (*computerContainerLogs, error) {
	lines, err := s.ContainerLogSnapshot(ctx, userID, c.ID, in.Container, agentTail(in.Tail))
	if err != nil {
		return nil, offlineLogs(err, in.Container, c)
	}
	containerlog.CutForAgent(lines)
	return &computerContainerLogs{Container: in.Container, Lines: lines}, nil
}

func runnerLogsFor(ctx context.Context, s *Service, userID string, c Computer, in computerRunnerLogsIn) (*computerRunnerLogs, error) {
	lines, err := s.RunnerLogSnapshot(ctx, userID, c.ID, agentTail(in.Lines))
	if err != nil {
		return nil, offlineLogs(err, "the Nexul app", c)
	}
	containerlog.CutForAgent(lines)
	return &computerRunnerLogs{Lines: lines}, nil
}

func agentTail(n int) int {
	if n < 1 {
		return containerlog.DefaultTail
	}
	return n
}

// offlineLogs turns the retryable error, which the model would see as an internal one, into the offline case it can act on.
func offlineLogs(err error, what string, c Computer) error {
	if errors.Is(err, apperrs.ErrRetryable) {
		return fmt.Errorf("%w: the logs of %s are unavailable, %s's Nexul app is offline or did not answer; retry once it reconnects",
			apperrs.ErrConflict, what, c.Name)
	}
	return err
}

// computerProposal is computer_create's answer: what to ask the person to do in the web app, where only they mint the
// install command (ADR 0295).
type computerProposal struct {
	Proposed bool            `json:"proposed"`
	Computer *computerResult `json:"computer,omitempty"`
	Next     string          `json:"next"`
}

func computerCreateTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_create", "Propose a computer",
		"Proposes adding one of your computers; it mints and changes nothing. Its install command carries a one-time "+
			"code only the person mints, in Nexul's web or phone app: next says what to ask them to do there. They can paste you "+
			"the line it gives for an agent on that computer, whose link lists the steps. Pass id for one of your "+
			"computers with no runner yet, or one paired before the Nexul app; computer_list shows runner.connected "+
			"once it connects.",
		mcptool.Hints{ReadOnly: true},
		func(ctx context.Context, in computerCreateIn) (any, error) {
			return proposeComputer(ctx, s, in)
		})
}

func proposeComputer(ctx context.Context, s *Service, in computerCreateIn) (*computerProposal, error) {
	userID := mcpActorID(ctx)
	if userID == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	if in.ID == "" {
		return &computerProposal{Proposed: true, Next: "Ask the person to open Computers in Nexul, press Add a computer, " +
			"and run its command on the computer, or paste you the line under Or ask an agent there."}, nil
	}
	c, err := s.ownComputer(ctx, userID, in.ID)
	if err != nil {
		return nil, err
	}
	r := toComputerResult(*c)
	button := "Add this computer again"
	if c.ServerURL != "" && c.ServerURL != runnerAddress(c.ID) {
		button = "Move"
	}
	return &computerProposal{Proposed: true, Computer: &r, Next: "Ask the person to open this computer under Computers in Nexul, " +
		"press " + button + ", and run its command there, or paste you the line under Or ask an agent there."}, nil
}

func computerPairTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_pair", "Pair computer",
		"Pairs T3 Code on one of your computers now through its Nexul app, minting a one-time token there and "+
			"exchanging it for a harness session. A computer its person added in the web or phone app pairs, and re-pairs "+
			"before its session ends, on its own once its Nexul app connects. Returns the computer; its person sets it up "+
			"next, in the web app.",
		mcptool.Hints{},
		func(ctx context.Context, in computerPairIn) (any, error) {
			c, err := pairComputer(ctx, s, in)
			if err != nil {
				return nil, err
			}
			if c.Shared != nil {
				return listedComputer(ctx, s, mcpActorID(ctx), *c, false)
			}
			return toComputerResult(*c), nil
		}).With(
		mcptool.Only("restart"),
		mcptool.Only("install_tool"),
		mcptool.Only("git_identity"),
		mcptool.Only("checkout"),
		mcptool.Only("in_order", "position"),
	)
}

func pairComputer(ctx context.Context, s *Service, in computerPairIn) (*Computer, error) {
	userID := mcpActorID(ctx)
	if in.InOrder != nil {
		return placeShared(ctx, s, userID, in)
	}
	if act := computerAction(s, userID, in); act != nil {
		if err := act(ctx); err != nil {
			return nil, err
		}
		return s.ownComputer(ctx, userID, in.ID)
	}
	patch := ComputerPatch{RunsAtOnce: in.RunsAtOnce, ChatProjectID: in.ChatProjectID, ShellEnabled: in.ShellEnabled, PlaysOff: in.PlaysOff, AutoPlaysOff: in.AutoPlaysOff, SkipWhenSpent: in.SkipWhenSpent, Labels: in.Labels}
	if in.Name == "" && in.Position == nil && patch == (ComputerPatch{}) {
		return s.PairComputer(ctx, userID, in.ID)
	}
	if in.Position != nil {
		if err := s.MoveComputer(ctx, userID, in.ID, *in.Position); err != nil {
			return nil, err
		}
	}
	if in.Name != "" {
		patch.Name = &in.Name
	}
	return s.UpdateComputer(ctx, userID, in.ID, patch)
}

// computerAction is the one thing in asks to do instead of pairing or changing the computer's settings; nil for none.
func computerAction(s *Service, userID string, in computerPairIn) func(context.Context) error {
	if in.Restart {
		return func(ctx context.Context) error { return s.RestartApp(ctx, userID, in.ID) }
	}
	if in.InstallTool != "" {
		return func(ctx context.Context) error { return s.InstallTool(ctx, userID, in.ID, in.InstallTool, "") }
	}
	if in.GitIdentity {
		return func(ctx context.Context) error {
			_, err := s.SetGitIdentity(ctx, userID, in.ID)
			return err
		}
	}
	if in.Checkout != nil {
		pick := Checkout{ComputerID: in.ID, Repository: in.Checkout.Repository, HarnessProjectID: in.Checkout.T3ProjectID}
		return func(ctx context.Context) error { return s.PickCheckout(ctx, userID, in.Checkout.ProjectID, pick) }
	}
	return nil
}

func computerDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_delete", "Delete computer",
		"Removes one of your computers: retires its Nexul app, which removes itself from the computer, revokes its MCP "+
			"token, then deletes it. Agent work can no longer run there; only its person can add it again, in the web or phone app. A failed step "+
			"keeps the computer, so calling this again retries it.",
		mcptool.Hints{Idempotent: true},
		func(ctx context.Context, in computerDeleteIn) (any, error) {
			if err := s.DeleteComputer(ctx, mcpActorID(ctx), in.ID); err != nil {
				return nil, err
			}
			return mcptool.Gone(in.ID), nil
		})
}

func computerProjectCreateTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_project_create", "Add a project to a computer",
		"Adds a T3 project to one of your paired computers so plays and @Agent turns can run in it; use it "+
			"when computer_list with the computer's id lists none for the work. With repository the Nexul app there "+
			"clones it with a read-only token, so the computer needs no GitHub sign-in (an older app, or no GitHub App "+
			"key, leaves it to the computer's own git credentials); with name it makes an empty folder, which a "+
			"computer with no T3 project needs for setup, or returns the T3 project already in that folder. Either lands in the folder most of the computer's T3 "+
			"projects share, or ~/Code when it has none. Returns the new project's id, the t3_project_id play_run "+
			"takes, once the clone is done; a failed clone leaves no project behind, and on a computer paired before "+
			"cloning existed it fails until computer_pair pairs it again.",
		mcptool.Hints{Additive: true},
		func(ctx context.Context, in computerProjectCreateIn) (any, error) {
			return s.AddProject(ctx, mcpActorID(ctx), in.ID, in.Repository, in.Name)
		})
}

func computerSetupRunTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_setup_run", "Run computer setup",
		"Starts setup again on one of your computers that has its MCP token; the first setup is its person's, in the web app. Runs one "+
			"setup turn per provider its harness lists, each connecting Nexul's MCP server, "+
			"installing the default skills and nexul-memory, and confirming through computer_setup_update. Pass "+
			"providers to set up only some (the rest are remembered as skipped), or provider to rerun one "+
			"provider's turn after it failed; on a confirmed provider that re-verifies. Pass skills_only when "+
			"computer_list shows skills_outdated on confirmed providers: one short turn on the first confirmed "+
			"provider rewrites Nexul's skills from skill_get and reports the version for all. Returns at once with "+
			"the run; computer_list shows each turn's state. Pass folder to run in any project folder when the "+
			"default is gone. One setup or skills update runs per computer at a time. Pass stop with provider to stop "+
			"that provider's running turn, or forget with provider to remove one T3 Code no longer lists.",
		mcptool.Hints{},
		func(ctx context.Context, in computerSetupRunIn) (any, error) {
			if in.Stop || in.Forget {
				return stopOrForget(ctx, s, in)
			}
			if in.SkillsOnly {
				return updateSkills(ctx, s, in)
			}
			if in.Provider == "" && in.Model != "" {
				return nil, fmt.Errorf("%w: model applies to one provider; pass provider too, or models to pick per provider", apperrs.ErrInvalid)
			}
			if in.Provider != "" && len(in.Models) > 0 {
				return nil, fmt.Errorf("%w: models applies to a run of every provider; with provider pass model instead", apperrs.ErrInvalid)
			}
			if in.Provider != "" && len(in.Providers) > 0 {
				return nil, fmt.Errorf("%w: providers applies to a run of several providers; with provider pass just that one", apperrs.ErrInvalid)
			}
			if in.Provider == "" {
				return s.StartSetup(ctx, mcpActorID(ctx), in.ComputerID, in.Models, in.ModelOptions, in.Folder, in.Providers)
			}
			return s.RetrySetupProvider(ctx, mcpActorID(ctx), in.ComputerID, in.Provider, in.Model, in.ModelOptions[in.Provider], in.Folder)
		})
}

// stopOrForget is computer_setup_run's stop and forget modes, each acting on one provider.
func stopOrForget(ctx context.Context, s *Service, in computerSetupRunIn) (any, error) {
	if in.Provider == "" || (in.Stop && in.Forget) || in.SkillsOnly || in.Model != "" || len(in.Providers) > 0 || len(in.Models) > 0 || len(in.ModelOptions) > 0 || in.Folder != "" {
		return nil, fmt.Errorf("%w: stop or forget goes alone with computer_id and provider", apperrs.ErrInvalid)
	}
	if in.Forget {
		if err := s.ForgetSetupProvider(ctx, mcpActorID(ctx), in.ComputerID, in.Provider); err != nil {
			return nil, err
		}
		return map[string]any{"forgotten": in.Provider}, nil
	}
	if err := s.StopSetupProvider(ctx, mcpActorID(ctx), in.ComputerID, in.Provider); err != nil {
		return nil, err
	}
	return map[string]any{"stopped": in.Provider}, nil
}

// updateSkills is computer_setup_run's skills_only mode, which picks its own provider, model, and folder.
func updateSkills(ctx context.Context, s *Service, in computerSetupRunIn) (*SetupRun, error) {
	if in.Provider != "" || in.Model != "" || len(in.Providers) > 0 || len(in.Models) > 0 || len(in.ModelOptions) > 0 || in.Folder != "" {
		return nil, fmt.Errorf("%w: skills_only goes alone with computer_id; it runs on the first confirmed provider with its saved model and folder", apperrs.ErrInvalid)
	}
	return s.UpdateSkills(ctx, mcpActorID(ctx), in.ComputerID)
}

func computerSetupUpdateTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_setup_update", "Update setup confirmation",
		"Confirms or withdraws a setup confirmation on one of your paired computers; agent work runs there only while "+
			"both its overall confirmation and its provider's are set. With provider and confirmed true it records "+
			"that Nexul's MCP server is connected to that provider and its harness reports the given skills; "+
			"without provider it confirms the computer overall, the last step of setup. Confirmed false "+
			"withdraws the one named, and withdrawing the overall confirmation also revokes the computer's MCP token. "+
			"With skills_version and confirmed true, alone, it records that version for every confirmed provider "+
			"and confirms nothing. Returns the computer's setup.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in computerSetupUpdateIn) (any, error) {
			if in.SkillsVersion != "" && (in.Provider != "" || len(in.Skills) > 0 || !in.Confirmed) {
				return nil, fmt.Errorf("%w: skills_version goes alone with computer_id and confirmed true", apperrs.ErrInvalid)
			}
			if in.SkillsVersion != "" {
				return s.RecordSkillsVersion(ctx, mcpActorID(ctx), in.ComputerID, in.SkillsVersion)
			}
			if len(in.Skills) > 0 && (in.Provider == "" || !in.Confirmed) {
				return nil, fmt.Errorf("%w: skills go only with provider and confirmed true", apperrs.ErrInvalid)
			}
			return updateSetup(ctx, s, mcpActorID(ctx), in)
		})
}

func updateSetup(ctx context.Context, s *Service, userID string, in computerSetupUpdateIn) (Setup, error) {
	if in.Provider == "" && in.Confirmed {
		return s.ConfirmSetup(ctx, userID, in.ComputerID)
	}
	if in.Provider == "" {
		return s.UnconfirmSetup(ctx, userID, in.ComputerID)
	}
	if in.Confirmed {
		return s.ConfirmProviderSetup(ctx, userID, in.ComputerID, in.Provider, in.Skills)
	}
	return s.UnconfirmProviderSetup(ctx, userID, in.ComputerID, in.Provider)
}

func computerMCPTokenCreateTool() mcptool.Tool {
	return mcptool.New("computer_mcp_token_create", "Create computer MCP token",
		"Always refused: only a person, signed in to the web app, mints a paired computer's MCP token. "+
			"Ask them to open the computer under Computers and run its setup, which mints one. "+
			"computer_list shows whether it has one.",
		mcptool.Hints{Local: true, PersonOnly: errMintOnOwnDevice},
		func(context.Context, computerIDIn) (any, error) { return struct{}{}, errMintOnOwnDevice })
}

func computerMCPTokenDeleteTool(s *Service) mcptool.Tool {
	return mcptool.New("computer_mcp_token_delete", "Delete computer MCP token",
		"Revokes one of your paired computers' MCP token, so its providers lose Nexul's MCP server until "+
			"its person mints a new one in the web app. Returns the revoked token's id. "+
			"computer_list shows which computers have one.",
		mcptool.Hints{Idempotent: true, Local: true},
		func(ctx context.Context, in computerIDIn) (any, error) {
			userID := mcpActorID(ctx)
			token, err := s.GetMCPToken(ctx, userID, in.ComputerID)
			if err != nil {
				return nil, err
			}
			if token == nil {
				return nil, fmt.Errorf("%w: computer %s has no MCP token; its person mints one in the web app", apperrs.ErrNotFound, in.ComputerID)
			}
			if err := s.RevokeMCPToken(ctx, userID, in.ComputerID); err != nil {
				return nil, err
			}
			return mcptool.Gone(token.ID), nil
		})
}

func mcpActorID(ctx context.Context) string {
	if a, ok := identity.ActorFromCtx(ctx); ok {
		return a.ID
	}
	return ""
}

// placeShared puts a computer shared with userID in their order or takes it out, and returns it as they see it.
func placeShared(ctx context.Context, s *Service, userID string, in computerPairIn) (*Computer, error) {
	if !*in.InOrder {
		if err := s.RemoveFromOrder(ctx, userID, in.ID); err != nil {
			return nil, err
		}
		return s.sharedComputer(ctx, userID, in.ID)
	}
	if err := s.AddToOrder(ctx, userID, in.ID); err != nil {
		return nil, err
	}
	if in.Position != nil {
		if err := s.MoveComputer(ctx, userID, in.ID, *in.Position); err != nil {
			return nil, err
		}
	}
	return s.sharedComputer(ctx, userID, in.ID)
}
