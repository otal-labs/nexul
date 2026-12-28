package deploy

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const (
	// DefaultRailpackPort is where an app built without a Dockerfile is told to listen.
	DefaultRailpackPort = 3000
	maxRailpackCommand  = 2000
	maxRailpackNames    = 50
)

// railpackLanguages are the providers of the Railpack version the runner pins, by its own names.
var railpackLanguages = []string{"cpp", "deno", "dotnet", "elixir", "gleam", "golang", "java", "node", "php", "python", "ruby", "rust", "shell", "staticfile", "zig"}

// RailpackBuild is what a person set of a build with no Dockerfile (ADR 0540). An empty command or language is found anew on
// each build.
type RailpackBuild struct {
	Language     string   `json:"language,omitempty" jsonschema:"The language to build it as; empty when Railpack finds it."`
	BuildCommand string   `json:"build_command,omitempty" jsonschema:"The command that builds it; empty when Railpack finds it."`
	StartCommand string   `json:"start_command,omitempty" jsonschema:"The command that starts it; empty when Railpack finds it."`
	Port         int      `json:"port" jsonschema:"The port the app listens on, given to it as PORT."`
	Variables    []string `json:"variables,omitempty" jsonschema:"The names of the stack's variables the build may read; it is given no other."`
}

var buildVariable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate holds the settings to what a build can be given.
func (b *RailpackBuild) Validate() error {
	if b.Language != "" && !slices.Contains(railpackLanguages, b.Language) {
		return fmt.Errorf("%w: the language must be one of %s", apperrs.ErrInvalid, strings.Join(railpackLanguages, ", "))
	}
	for what, command := range map[string]string{"build": b.BuildCommand, "start": b.StartCommand} {
		if utf8.RuneCountInString(command) > maxRailpackCommand || strings.ContainsAny(command, "\n\r\x00") {
			return fmt.Errorf("%w: the %s command must be one line of at most %d characters", apperrs.ErrInvalid, what, maxRailpackCommand)
		}
	}
	if b.Port < 1 || b.Port > 65535 {
		return fmt.Errorf("%w: the port must be between 1 and 65535", apperrs.ErrInvalid)
	}
	if len(b.Variables) > maxRailpackNames {
		return fmt.Errorf("%w: a build reads at most %d variables", apperrs.ErrInvalid, maxRailpackNames)
	}
	for _, name := range b.Variables {
		if !buildVariable.MatchString(name) {
			return fmt.Errorf("%w: %q is not a variable's name", apperrs.ErrInvalid, name)
		}
		if strings.HasPrefix(name, "RAILPACK_") {
			return fmt.Errorf("%w: %s is one of Railpack's own settings, which go into a railpack.json in the repository", apperrs.ErrInvalid, name)
		}
	}
	return nil
}

// withRailpackDefaults drops Railpack from a source that names a file to build, and fills in the rest.
func (bs *BuildSource) withRailpackDefaults(strategy Strategy) *BuildSource {
	if bs == nil || bs.Railpack == nil {
		return bs
	}
	out := *bs
	out.Railpack = nil
	if bs.Dockerfile != "" || bs.ComposePath != "" || strategy == StrategyCompose {
		return &out
	}
	b := *bs.Railpack
	b.Language, b.BuildCommand, b.StartCommand = strings.ToLower(strings.TrimSpace(b.Language)), strings.TrimSpace(b.BuildCommand), strings.TrimSpace(b.StartCommand)
	if b.Port == 0 {
		b.Port = DefaultRailpackPort
	}
	b.Variables = slices.Compact(slices.Sorted(slices.Values(b.Variables)))
	out.Railpack = &b
	return &out
}

// keepingRailpack keeps how a stack builds when an update says nothing of it, as one from a page opened before Nexul knew it
// does; a Dockerfile, a compose file or another repository ends it.
func (bs *BuildSource) keepingRailpack(existing *BuildSource, strategy Strategy) *BuildSource {
	if bs == nil || existing == nil || existing.Railpack == nil || bs.Railpack != nil || bs.Dockerfile != "" || bs.ComposePath != "" ||
		strategy != StrategyRun || !strings.EqualFold(bs.RepoOwner, existing.RepoOwner) || !strings.EqualFold(bs.RepoName, existing.RepoName) {
		return bs
	}
	out := *bs
	out.Railpack = existing.Railpack
	return &out
}
