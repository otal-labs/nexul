package t3clientv2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

const (
	// ruledInstancePrefix starts every instance OpenRuled makes; unlike a guest's, it carries no token and stays.
	ruledInstancePrefix = "nexul-rules-"
	// ruledCopyEnv records on such an instance what it was copied from, so a later turn can tell whether that has changed.
	ruledCopyEnv = "NEXUL_RULES_COPY_OF"
	ruledSuffix  = " (Nexul rules)"
	runsSuffix   = " (Nexul runs)"
)

// ruledID names base's instance for runs held to rules, runs on a token of their own, or both; hashes, since T3 bounds an id's
// length and letters. The computer's is in it because two Nexul instances can each know this T3 Code as a computer of theirs.
func ruledID(computerID, base string, hook harness.Hook, mcp harness.RunMCP) string {
	if mcp == (harness.RunMCP{}) {
		return ruledOf(computerID) + shortHash(base)
	}
	if hook == (harness.Hook{}) {
		return ruledOf(computerID) + shortHash(base+"\nruns")
	}
	return ruledOf(computerID) + shortHash(base+"\nrules and runs")
}

func ruledOf(computerID string) string {
	return ruledInstancePrefix + shortHash(computerID) + "-"
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func withoutRuled(providers []harness.Provider) []harness.Provider {
	return slices.DeleteFunc(providers, func(p harness.Provider) bool { return strings.HasPrefix(p.ID, ruledInstancePrefix) })
}

// OpenRuled implements harness.RuledInstances. Claude Code keeps its sessions in its home folder and T3 resumes one on any
// instance with the same home, so a thread that moves here, or back, goes on where it was.
func (h *Harness) OpenRuled(ctx context.Context, s harness.Session, base string, hook harness.Hook, mcp harness.RunMCP, idle bool) (id string, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return "", err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	instances, err := readInstances(ctx, c)
	if err != nil {
		return "", err
	}
	if mcp.InSettings && hook == (harness.Hook{}) && readsOwnSettings(instances[base]) {
		return base, nil
	}
	inst, err := ruledInstance(instances, base, hook, mcp)
	if err != nil {
		return "", err
	}
	id = ruledID(s.ComputerID, base, hook, mcp)
	if have, ok := instances[id]; ok && (!idle || sameCopy(have, inst)) {
		return id, h.awaitInstance(ctx, s, id)
	}
	ok, err := t3rpc.CanManageProviders(ctx, h.Options.HTTPClient, s.ServerURL, s.BearerToken)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("%w: Nexul's session with T3 Code on this computer predates rules for agents and runs on a token of their own; pair the computer again", apperrs.ErrConflict)
	}
	if _, err := c.Call(ctx, "server.updateSettings", updateSettings{Mutation: instanceMutation{Operation: "upsert", InstanceID: id, Instance: &inst}}); err != nil {
		return "", fmt.Errorf("add the t3 provider instance for Nexul's runs: %w", err)
	}
	return id, h.awaitInstance(ctx, s, id)
}

// readsOwnSettings is whether inst's agent finds its MCP servers in the settings of the home folder the Nexul app is in, so
// that a run's token reaches it with no copy (ADR 0614).
func readsOwnSettings(inst providerInstance) bool {
	home, _ := inst.Config["homePath"].(string)
	args := launchArgs(inst)
	elsewhere := func(flag string) bool { return strings.Contains(args, flag) }
	return home == "" && !slices.ContainsFunc([]string{"mcp-config", "--setting-sources", "--bare"}, elsewhere) &&
		!slices.ContainsFunc(inst.Environment, func(v envVar) bool {
			return slices.Contains([]string{"CLAUDE_CONFIG_DIR", "HOME", "USERPROFILE"}, strings.ToUpper(v.Name))
		})
}

// sameCopy is whether have is still inst: copied from the same settings, with the hook nobody has taken out since.
func sameCopy(have, inst providerInstance) bool {
	return copyOf(have) == copyOf(inst) && launchArgs(have) == launchArgs(inst)
}

func copyOf(inst providerInstance) string {
	i := slices.IndexFunc(inst.Environment, func(v envVar) bool { return v.Name == ruledCopyEnv })
	if i < 0 {
		return ""
	}
	return inst.Environment[i].Value
}

// ruledInstance is base's instance, or the built-in one of a driver with no settings of its own, whose agent asks hook and
// reaches Nexul through mcp.
func ruledInstance(instances map[string]providerInstance, base string, hook harness.Hook, mcp harness.RunMCP) (providerInstance, error) {
	inst, ok := instances[base]
	if !ok {
		inst = providerInstance{Driver: base}
	}
	args, suffix := "", runsSuffix
	if hook != (harness.Hook{}) {
		ruled, err := ruledArgs(inst, hook)
		if err != nil {
			return providerInstance{}, err
		}
		args, suffix = ruled, ruledSuffix
	}
	if mcp != (harness.RunMCP{}) {
		runs, err := runMCPArgs(inst, mcp)
		if err != nil {
			return providerInstance{}, err
		}
		args = strings.TrimSpace(runs + " " + args)
	}
	if slices.ContainsFunc(inst.Environment, func(v envVar) bool { return v.Sensitive || v.ValueRedacted }) {
		return providerInstance{}, fmt.Errorf("%w: %s on this computer keeps a secret setting Nexul cannot copy, so a run on it can't be held to this workspace's rules or have a token of its own; pick another provider or computer", apperrs.ErrConflict, base)
	}
	from, err := json.Marshal([]any{inst, hook, mcp})
	if err != nil {
		return providerInstance{}, fmt.Errorf("encode a t3 provider instance: %w", err)
	}
	config := maps.Clone(inst.Config)
	if config == nil {
		config = map[string]any{}
	}
	config["launchArgs"] = strings.TrimSpace(launchArgs(inst) + " " + args)
	name := inst.DisplayName
	if name == "" {
		name = "Claude"
	}
	enabled := true
	return providerInstance{
		Driver: inst.Driver, DisplayName: name + suffix, AccentColor: inst.AccentColor, Enabled: &enabled, UsageAccess: inst.UsageAccess, Config: config,
		Environment: append(slices.Clone(inst.Environment), envVar{Name: ruledCopyEnv, Value: shortHash(string(from))}),
	}, nil
}

// ruledArgs are the launch arguments that make Claude Code run hook before each tool call and each prompt. They outrank every
// settings file a run could write, disableAllHooks included; only an organization's managed settings outrank them.
func ruledArgs(inst providerInstance, hook harness.Hook) (string, error) {
	if inst.Driver != harness.DriverClaude {
		return "", fmt.Errorf("%w: this workspace has rules for agents, and only Claude can be held to them, not %s; pick Claude for this run", apperrs.ErrConflict, inst.Driver)
	}
	if strings.Contains(launchArgs(inst), "--settings") {
		return "", fmt.Errorf("%w: Claude on this computer has a --settings launch argument in T3 Code, which the one that holds a run to this workspace's rules would replace; move those settings to Claude's settings file", apperrs.ErrConflict)
	}
	if strings.Contains(hook.Command, "'") {
		return "", fmt.Errorf("%w: the Nexul app on this computer is in a folder with a quote in its name, so a run can't be held to rules there", apperrs.ErrConflict)
	}
	asks := []any{map[string]any{"hooks": []any{map[string]string{"type": "command", "command": hook.Command, "shell": hook.Shell, "onFailure": "block"}}}}
	settings, err := json.Marshal(map[string]any{"disableAllHooks": false, "hooks": map[string]any{"PreToolUse": asks, "UserPromptSubmit": asks}})
	if err != nil {
		return "", fmt.Errorf("encode the settings that hold a run to rules: %w", err)
	}
	return settingsArg + "'" + string(settings) + "'", nil
}

// runMCPArgs give Claude Code a nexul server whose headers a command prints each time it connects, and once more when a call is
// refused, in place of the one it was set up with; its other servers stay.
func runMCPArgs(inst providerInstance, mcp harness.RunMCP) (string, error) {
	if inst.Driver != harness.DriverClaude {
		return "", fmt.Errorf("%w: only Claude can be handed a run's own token, not %s", apperrs.ErrConflict, inst.Driver)
	}
	if strings.Contains(launchArgs(inst), strings.TrimSpace(mcpConfigArg)) {
		return "", fmt.Errorf("%w: Claude on this computer has an --mcp-config launch argument in T3 Code, which the one that gives a run its own token would replace; add those servers to Claude's own settings", apperrs.ErrConflict)
	}
	if strings.Contains(mcp.URL+mcp.HeadersHelper, "'") {
		return "", fmt.Errorf("%w: the MCP address or the Nexul app's folder has a quote in it, so a run can't have a token of its own there", apperrs.ErrConflict)
	}
	server, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"nexul": map[string]any{"type": "http", "url": mcp.URL, "headersHelper": mcp.HeadersHelper}}})
	if err != nil {
		return "", fmt.Errorf("encode the run's MCP config: %w", err)
	}
	return mcpConfigArg + "'" + string(server) + "'", nil
}

// A copy's own launch arguments end where the first of these, Nexul's, begins.
const (
	settingsArg  = "--settings "
	mcpConfigArg = "--mcp-config "
)

// RetireRuled implements harness.RuledInstances.
func (h *Harness) RetireRuled(ctx context.Context, s harness.Session) (err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	instances, err := readInstances(ctx, c)
	if err != nil {
		return err
	}
	for id, inst := range instances {
		if !strings.HasPrefix(id, ruledOf(s.ComputerID)) {
			continue
		}
		own, _, _ := strings.Cut(launchArgs(inst), mcpConfigArg)
		own, _, _ = strings.Cut(own, settingsArg)
		// T3 Code drops a config whose last field a person cleared, and it holds no hook then.
		if inst.Config != nil {
			inst.Config = maps.Clone(inst.Config)
			inst.Config["launchArgs"] = strings.TrimSpace(own)
		}
		inst.Environment = slices.DeleteFunc(slices.Clone(inst.Environment), func(v envVar) bool { return v.Name == ruledCopyEnv })
		inst.DisplayName = strings.NewReplacer(ruledSuffix, " (from Nexul)", runsSuffix, " (from Nexul)").Replace(inst.DisplayName)
		if _, err := c.Call(ctx, "server.updateSettings", updateSettings{Mutation: instanceMutation{Operation: "upsert", InstanceID: id, Instance: &inst}}); err != nil {
			return fmt.Errorf("take the hook out of t3 provider instance %s: %w", id, err)
		}
	}
	return nil
}

func launchArgs(inst providerInstance) string {
	own, _ := inst.Config["launchArgs"].(string)
	return own
}

var _ harness.RuledInstances = (*Harness)(nil)
