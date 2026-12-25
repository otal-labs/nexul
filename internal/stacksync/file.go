package stacksync

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// Whoever may push writes the file, so it is read within these bounds or not at all.
const (
	maxFile   = 256 << 10
	maxStacks = 200
	maxList   = 200
	maxValue  = 200
)

var (
	namePattern     = regexp.MustCompile(`^[^\x00-\x1f\x7f]+$`)
	envPattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	repoPattern     = regexp.MustCompile(`^[A-Za-z0-9._-]+(@[a-z0-9._~:\[\]-]+)?/[A-Za-z0-9._-]+$`)
	branchPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/#+-]*$`)
	strategyPattern = regexp.MustCompile(`^(compose|run)$`)
	portPattern     = regexp.MustCompile(`^[0-9.:\[\]a-fA-F-]+(/(tcp|udp))?$`)
	hostnamePattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	yamlLine        = regexp.MustCompile(`line (\d+)`)
)

// fileStack is one stack as the file spells it; line is where it starts.
type fileStack struct {
	edit     Edit
	strategy string
	env      []string
	routes   []Route
	line     int
}

// lineError refuses the file at one line. It never carries what the line holds, which may be a secret.
func lineError(line int, format string, args ...any) error {
	return fmt.Errorf("%w: line %d: %s", apperrs.ErrInvalid, line, fmt.Sprintf(format, args...))
}

// parseFile reads the file whole or not at all: an unknown key, a repeated one or a value of the wrong shape refuses it.
func parseFile(text []byte) ([]fileStack, error) {
	if len(text) > maxFile {
		return nil, fmt.Errorf("%w: the file is over %d KiB", apperrs.ErrInvalid, maxFile>>10)
	}
	for i, line := range strings.Split(string(text), "\n") {
		if _, found := redact.Secrets(line); found > 0 {
			return nil, lineError(i+1, "this looks like a secret; take it out of the file and change it where it is used, since git keeps it")
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(text))
	var doc, more yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, syntaxError(err)
	}
	if err := dec.Decode(&more); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: the file must hold one YAML document", apperrs.ErrInvalid)
	}
	var stacks []fileStack
	version := false
	err := eachKey(doc.Content[0], "the file", func(key string, k, v *yaml.Node) error {
		switch key {
		case "version":
			version = v.Value == "1"
			if !version {
				return lineError(v.Line, "version must be 1")
			}
			return nil
		case "stacks":
			var err error
			stacks, err = parseStacks(v)
			return err
		}
		return lineError(k.Line, "unknown key; the file holds version and stacks")
	})
	if err != nil {
		return nil, err
	}
	if !version {
		return nil, lineError(1, "the file must start with version: 1")
	}
	return stacks, nil
}

func syntaxError(err error) error {
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: the file is empty", apperrs.ErrInvalid)
	}
	if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
		return fmt.Errorf("%w: line %s: not valid YAML", apperrs.ErrInvalid, m[1])
	}
	return fmt.Errorf("%w: the file is not valid YAML", apperrs.ErrInvalid)
}

// eachKey walks a mapping's keys once each; an alias or a merge would hide where a value came from, so both are refused.
func eachKey(n *yaml.Node, what string, visit func(key string, k, v *yaml.Node) error) error {
	if n.Kind != yaml.MappingNode {
		return lineError(n.Line, "%s must be a set of keys", what)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if v.Kind == yaml.AliasNode || k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
			return lineError(k.Line, "anchors, aliases and merges are not read; write the value out")
		}
		if seen[k.Value] {
			return lineError(k.Line, "this key is there twice")
		}
		seen[k.Value] = true
		if err := visit(k.Value, k, v); err != nil {
			return err
		}
	}
	return nil
}

func parseStacks(n *yaml.Node) ([]fileStack, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, lineError(n.Line, "stacks must be a list")
	}
	if len(n.Content) > maxStacks {
		return nil, lineError(n.Line, "over %d stacks", maxStacks)
	}
	out := make([]fileStack, 0, len(n.Content))
	hostnames := map[string]bool{}
	for _, item := range n.Content {
		st, err := parseStack(item)
		if err != nil {
			return nil, err
		}
		for _, r := range st.routes {
			if hostnames[r.Hostname] {
				return nil, lineError(st.line, "%s is there twice", r.Hostname)
			}
			hostnames[r.Hostname] = true
		}
		out = append(out, st)
	}
	return out, nil
}

// parseStack reads one stack. Mounts, commands, networks and branch rules have no key: each can reach a machine's own
// files or another project's containers, so they are set in the app alone.
func parseStack(n *yaml.Node) (fileStack, error) {
	st := fileStack{line: n.Line}
	texts := map[string]struct {
		pattern *regexp.Regexp
		into    **string
	}{
		"repository": {repoPattern, &st.edit.Repository}, "branch": {branchPattern, &st.edit.Branch},
		"dockerfile": {nil, &st.edit.Dockerfile}, "compose_path": {nil, &st.edit.Compose},
	}
	err := eachKey(n, "a stack", func(key string, k, v *yaml.Node) (err error) {
		if t, ok := texts[key]; ok {
			value, err := scalar(v, key, t.pattern)
			if err == nil && t.pattern == nil && !insideRepo(value) {
				err = lineError(v.Line, "%s must be a path inside the repository", key)
			}
			*t.into = &value
			return err
		}
		switch key {
		case "name":
			st.edit.Name, err = scalar(v, key, namePattern)
		case "machine":
			st.edit.Machine, err = scalar(v, key, namePattern)
		case "strategy":
			st.strategy, err = scalar(v, key, strategyPattern)
		case "ports":
			var ports []string
			ports, err = scalars(v, key, portPattern)
			st.edit.Ports = &ports
		case "env":
			st.env, err = parseEnv(v)
		case "hostnames":
			st.routes, err = parseRoutes(v)
		default:
			err = lineError(k.Line, "unknown key; a stack holds name, machine, strategy, repository, branch, compose_path, dockerfile, ports, env and hostnames")
		}
		return err
	})
	if err != nil {
		return st, err
	}
	if st.edit.Name == "" || st.edit.Machine == "" {
		return st, lineError(st.line, "a stack needs a name and a machine")
	}
	return st, nil
}

// parseEnv reads variable names; a value given to one is refused without repeating it.
func parseEnv(n *yaml.Node) ([]string, error) {
	const names = "env is a list of variable names; a value never goes in the file, set it in the app"
	if n.Kind != yaml.SequenceNode {
		return nil, lineError(n.Line, names)
	}
	for _, item := range n.Content {
		if item.Kind != yaml.ScalarNode || !envPattern.MatchString(item.Value) {
			return nil, lineError(item.Line, names)
		}
	}
	return scalars(n, "env", envPattern)
}

func parseRoutes(n *yaml.Node) ([]Route, error) {
	if n.Kind != yaml.SequenceNode || len(n.Content) > maxList {
		return nil, lineError(n.Line, "hostnames must be a list of at most %d", maxList)
	}
	out := make([]Route, 0, len(n.Content))
	for _, item := range n.Content {
		var r Route
		err := eachKey(item, "a hostname", func(key string, k, v *yaml.Node) (err error) {
			switch key {
			case "hostname":
				r.Hostname, err = scalar(v, key, hostnamePattern)
			case "service":
				r.Service, err = scalar(v, key, namePattern)
			case "port":
				r.Port, err = strconv.Atoi(v.Value)
				if err != nil || r.Port < 1 || r.Port > 65535 {
					err = lineError(v.Line, "port must be a number from 1 to 65535")
				}
			default:
				err = lineError(k.Line, "unknown key; a hostname holds hostname, service and port")
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		if r.Hostname == "" || r.Service == "" || r.Port == 0 {
			return nil, lineError(item.Line, "a hostname needs hostname, service and port")
		}
		out = append(out, r)
	}
	return out, nil
}

// holds is whether the file can hold value under a key with this pattern; the export asks it too, so it reads back.
func holds(value string, pattern *regexp.Regexp) bool {
	return value != "" && utf8.RuneCountInString(value) <= maxValue && (pattern == nil || pattern.MatchString(value))
}

func scalar(n *yaml.Node, key string, pattern *regexp.Regexp) (string, error) {
	if n.Kind != yaml.ScalarNode || !holds(n.Value, pattern) {
		return "", lineError(n.Line, "%s is empty, too long or has characters it can't hold; leave the key out to keep what Nexul has", key)
	}
	return n.Value, nil
}

func scalars(n *yaml.Node, key string, pattern *regexp.Regexp) ([]string, error) {
	if n.Kind != yaml.SequenceNode || len(n.Content) > maxList {
		return nil, lineError(n.Line, "%s must be a list of at most %d", key, maxList)
	}
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		v, err := scalar(item, key, pattern)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

const fileHeader = `# This project's stacks in Nexul. A change here is only compared until someone applies it.
# env lists names alone: never put a value or a secret in this file. A key left out keeps what Nexul has.
`

// The export's shape, in the order parseStack reads it.
type outFile struct {
	Version int        `yaml:"version"`
	Stacks  []outStack `yaml:"stacks"`
}

type outStack struct {
	Name       string     `yaml:"name"`
	Machine    string     `yaml:"machine"`
	Strategy   string     `yaml:"strategy"`
	Repository string     `yaml:"repository,omitempty"`
	Branch     string     `yaml:"branch,omitempty"`
	Compose    string     `yaml:"compose_path,omitempty"`
	Dockerfile string     `yaml:"dockerfile,omitempty"`
	Ports      []string   `yaml:"ports,omitempty"`
	Env        []string   `yaml:"env,omitempty"`
	Hostnames  []outRoute `yaml:"hostnames,omitempty"`
}

type outRoute struct {
	Hostname string `yaml:"hostname"`
	Service  string `yaml:"service"`
	Port     int    `yaml:"port"`
}

func exportFile(stacks []Stack) (string, error) {
	out := outFile{Version: 1, Stacks: []outStack{}}
	var skipped strings.Builder
	for _, s := range stacks {
		if !holds(s.Name, namePattern) || !holds(s.Machine, namePattern) {
			fmt.Fprintf(&skipped, "# Left out: %q on %q, a name this file can't hold.\n", s.Name, s.Machine)
			continue
		}
		if s.Template != "" {
			fmt.Fprintf(&skipped, "# Left out: %s on %s, made from a service template.\n", s.Name, s.Machine)
			continue
		}
		o, left := exportStack(s)
		if len(left) > 0 {
			fmt.Fprintf(&skipped, "# Left out: what this file can't hold of %s on %s: %s.\n", s.Name, s.Machine, strings.Join(left, ", "))
		}
		out.Stacks = append(out.Stacks, o)
	}
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := errors.Join(enc.Encode(out), enc.Close()); err != nil {
		return "", fmt.Errorf("write the stacks file: %w", err)
	}
	return fileHeader + skipped.String() + b.String(), nil
}

// exportStack is s as the file spells it, and the keys that hold something parseStack would refuse: a key left out keeps
// what Nexul has, where a refused one refuses every stack in the file.
func exportStack(s Stack) (o outStack, left []string) {
	keep := func(key, value string, ok bool) string {
		if value == "" || ok {
			return value
		}
		left = append(left, key)
		return ""
	}
	o = outStack{
		Name: s.Name, Machine: s.Machine, Strategy: s.Strategy,
		Repository: keep("repository", s.Repository, holds(s.Repository, repoPattern)),
		Branch:     keep("branch", s.Branch, holds(s.Branch, branchPattern)),
		Compose:    keep("compose_path", s.Compose, holds(s.Compose, nil) && insideRepo(s.Compose)),
		Dockerfile: keep("dockerfile", s.Dockerfile, holds(s.Dockerfile, nil) && insideRepo(s.Dockerfile)),
		Ports:      s.Ports,
	}
	// Part of the ports would read as a change to them.
	if len(s.Ports) > maxList || slices.ContainsFunc(s.Ports, func(p string) bool { return !holds(p, portPattern) }) {
		o.Ports, left = nil, append(left, "ports")
	}
	o.Env = slices.DeleteFunc(slices.Clone(s.Env), func(name string) bool { return !holds(name, envPattern) })
	o.Env = o.Env[:min(len(o.Env), maxList)]
	if len(o.Env) < len(s.Env) {
		left = append(left, "some of env")
	}
	for _, r := range s.Routes {
		if len(o.Hostnames) < maxList && holds(r.Service, namePattern) && holds(r.Hostname, hostnamePattern) {
			o.Hostnames = append(o.Hostnames, outRoute(r))
		}
	}
	if len(o.Hostnames) < len(s.Routes) {
		left = append(left, "some of hostnames")
	}
	return o, left
}
