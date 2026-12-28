// Package toolrules says whether an agent's tool call breaks a workspace's rules (ADR 0510). A computer checks a call with
// it before the call runs, and the server tries a command against rules that are not in force yet.
package toolrules

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Kind is what a rule is matched against.
type Kind string

// The two kinds of rule; each one refuses, so no rule can loosen another.
const (
	// KindCommand refuses a shell command that starts with the pattern's words.
	KindCommand Kind = "command"
	// KindPath refuses a file, or a folder and everything in it, to every tool that names it.
	KindPath Kind = "path"
)

// MaxPattern caps a rule's pattern.
const MaxPattern = 200

// Rule refuses the tool calls its pattern matches.
type Rule struct {
	ID      string `json:"id"`
	Kind    Kind   `json:"kind" enum:"command,path" jsonschema:"command refuses a shell command by its first words; path refuses a file, or a folder and all in it."`
	Pattern string `json:"pattern" jsonschema:"Such as git push * master, or .env; * stands for any words of a command, or any part of a name."`
}

// Clean trims r and refuses a rule that could match nothing, or everything.
func (r Rule) Clean() (Rule, error) {
	r.Pattern = strings.TrimSpace(r.Pattern)
	if r.Kind != KindCommand && r.Kind != KindPath {
		return Rule{}, fmt.Errorf("%w: a rule's kind is command or path", apperrs.ErrInvalid)
	}
	if r.Pattern == "" || utf8.RuneCountInString(r.Pattern) > MaxPattern || strings.ContainsAny(r.Pattern, "\n\r\x00") {
		return Rule{}, fmt.Errorf("%w: a rule takes one line of 1 to %d characters", apperrs.ErrInvalid, MaxPattern)
	}
	if strings.Trim(r.Pattern, "*/~. \\") == "" {
		return Rule{}, fmt.Errorf("%w: %q would refuse everything; name a command or a file", apperrs.ErrInvalid, r.Pattern)
	}
	if r.Kind == KindCommand && strings.ContainsAny(r.Pattern, ";|&<>`$()") {
		return Rule{}, fmt.Errorf("%w: a command rule is one command's words, without ; | & or $: each command of a line is checked by itself", apperrs.ErrInvalid)
	}
	if r.Kind == KindCommand && base(strings.Fields(r.Pattern)[0]) == "*" {
		return Rule{}, fmt.Errorf("%w: a command rule starts with the command's name", apperrs.ErrInvalid)
	}
	if r.Kind == KindPath {
		return r.cleanPath()
	}
	return r, nil
}

// cleanPath writes the home folder one way, and refuses a path that could never match.
func (r Rule) cleanPath() (Rule, error) {
	for _, home := range []string{"$HOME/", "${HOME}/"} {
		if rest, ok := strings.CutPrefix(r.Pattern, home); ok {
			r.Pattern = "~/" + rest
		}
	}
	if strings.Contains(r.Pattern, "$") || strings.HasPrefix(r.Pattern, "~") && !strings.HasPrefix(r.Pattern, "~/") {
		return Rule{}, fmt.Errorf("%w: a path rule knows only ~/ for the home folder; write any other folder out", apperrs.ErrInvalid)
	}
	if slices.Contains(parts(slashed(r.Pattern)), "..") {
		return Rule{}, fmt.Errorf("%w: a path rule can't go up a folder with ..; write the folder out, or only the name", apperrs.ErrInvalid)
	}
	return r, nil
}

// Call is one tool call as the agent is about to make it.
type Call struct {
	Tool  string
	Input json.RawMessage
	// Cwd is the folder the call runs in and Home the person's home folder, for paths written against them.
	Cwd  string
	Home string
	// FoldCase compares paths as a file system that ignores case does.
	FoldCase bool
	// Resolve follows a path's links; nil compares paths as written.
	Resolve func(path string) string
	// Find lists the files a pattern names, a plain path naming itself while it is there; nil finds none.
	Find func(pattern string) []string
	// Keep is a folder nothing may name, and none of its parents be moved or removed; empty keeps none.
	Keep string
}

// Kept is what Check returns for a call that reaches for Call.Keep.
var Kept = &Rule{Kind: KindPath}

// Unread is what Check returns for a command it cannot read, encoded or nested too deep, whatever the rules.
var Unread = &Rule{Kind: KindCommand, Pattern: "(one that can't be read; write it out plainly)"}

// pathKeys are the inputs agent tools name a file or a folder in.
var pathKeys = []string{"file_path", "notebook_path", "path"}

// Check returns the first rule the call breaks, or nil. Any tool's command is read as a shell command line, however deep in
// its input it is, so a tool that runs one elsewhere, or later as a stack's job, is held as the shell itself is. An input it
// can't read is an error, which must stop the call.
func Check(rules []Rule, c Call) (*Rule, error) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal(c.Input, &input); err != nil || input == nil {
		return nil, errors.Join(errors.New("the tool's input is not an object"), err)
	}
	for _, key := range slices.Sorted(maps.Keys(input)) {
		if name := text(input[key]); name != "" && named(pathKeys, key) {
			if r := c.breaksPath(rules, c.absolute(name, c.Cwd)); r != nil {
				return r, nil
			}
		}
	}
	var whole any
	if err := json.Unmarshal(c.Input, &whole); err != nil {
		return nil, err
	}
	for _, line := range commandsIn(whole, nil) {
		if r := c.breaksLine(rules, line); r != nil {
			return r, nil
		}
	}
	return nil, nil
}

// commandKeys are the inputs a tool takes a command to run in. workspace_list's try_command runs none: it asks these rules.
var commandKeys = []string{"command", "build_command", "start_command"}

// named is whether key is one of keys in any case, as Go's JSON reads a field: a tool may take Command for its command.
func named(keys []string, key string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, key) })
}

// commandsIn adds every command in a tool's input to found, in the order of the field names.
func commandsIn(input any, found []string) []string {
	if list, ok := input.([]any); ok {
		for _, item := range list {
			found = commandsIn(item, found)
		}
	}
	fields, _ := input.(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if !named(commandKeys, name) {
			found = commandsIn(fields[name], found)
			continue
		}
		if line := commandLine(fields[name]); line != "" {
			found = append(found, line)
		}
	}
	return found
}

// commandLine is a command as one line: written as one, or as a list of its words.
func commandLine(command any) string {
	if line, ok := command.(string); ok {
		return line
	}
	list, _ := command.([]any)
	words := make([]string, 0, len(list))
	for _, item := range list {
		if word, ok := item.(string); ok {
			words = append(words, "'"+strings.ReplaceAll(word, "'", `'\''`)+"'")
		}
	}
	return strings.Join(words, " ")
}

func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// breaksLine checks each command of a line, following cd for the paths of those after it.
func (c Call) breaksLine(rules []Rule, line string) *Rule {
	cwd, by := c.Cwd, unixShell
	if c.Tool == "PowerShell" {
		by = powerShell
	}
	for _, cmd := range splitLine(line, by) {
		if cmd.unread {
			return Unread
		}
		for i := range rules {
			if rules[i].Kind == KindCommand && cmd.starts(strings.Fields(rules[i].Pattern)) {
				return &rules[i]
			}
		}
		if r := c.breaksFiles(rules, cmd, cwd); r != nil {
			return r
		}
		if len(cmd.words) == 2 && cmd.words[0] == "cd" {
			cwd = c.absolute(cmd.words[1], cwd)
		}
	}
	return nil
}

// breaksFiles checks the files a command names. A bare word such as build is one only while a file of that name is there, or
// where the command makes it: a redirect's target, or an argument of touch.
func (c Call) breaksFiles(rules []Rule, cmd command, cwd string) *Rule {
	if !cmd.tail {
		for _, target := range cmd.redirects {
			if r := c.breaksPath(rules, c.absolute(target, cwd)); r != nil {
				return r
			}
		}
	}
	removes, makes := cmd.removes(), cmd.makes()
	for _, word := range cmd.paths() {
		full := c.absolute(word, cwd)
		if c.Keep != "" && removes && begins(parts(full), parts(slashed(c.Keep)), "**") {
			return Kept
		}
		var names []string
		if c.Find != nil {
			names = c.Find(full)
		}
		if makes || strings.ContainsAny(word, `./\~`) {
			names = append(names, full)
		}
		for _, name := range names {
			if r := c.breaksPath(rules, slashed(name)); r != nil {
				return r
			}
		}
	}
	return nil
}

func (c Call) breaksPath(rules []Rule, written string) *Rule {
	names := []string{written}
	if c.Resolve != nil {
		if real := c.Resolve(written); real != "" && slashed(real) != written {
			names = append(names, slashed(real))
		}
	}
	for _, n := range names {
		if c.Keep != "" && c.covers(c.Keep, n) {
			return Kept
		}
	}
	for i := range rules {
		if rules[i].Kind != KindPath {
			continue
		}
		for _, n := range names {
			if c.covers(rules[i].Pattern, n) {
				return &rules[i]
			}
		}
	}
	return nil
}

func slashed(p string) string { return strings.ReplaceAll(p, `\`, "/") }

func rooted(p string) bool {
	return strings.HasPrefix(p, "/") || len(p) > 1 && p[1] == ':'
}

// absolute is name written from the root, against cwd and the home folder.
func (c Call) absolute(name, cwd string) string {
	name = slashed(name)
	for _, home := range []string{"~", "$HOME", "${HOME}"} {
		if rest, ok := strings.CutPrefix(name, home); ok && (rest == "" || rest[0] == '/') {
			name = slashed(c.Home) + rest
		}
	}
	if !rooted(name) {
		name = slashed(cwd) + "/" + name
	}
	return path.Clean(name)
}

// covers is whether pattern names full or a folder above it: a bare name at any depth, a rooted pattern from the root, and
// any other at any depth.
func (c Call) covers(pattern, full string) bool {
	pattern = slashed(pattern)
	home := strings.HasPrefix(pattern, "~/")
	if home {
		pattern = slashed(c.Home) + pattern[1:]
	}
	if c.FoldCase {
		pattern, full = strings.ToLower(pattern), strings.ToLower(full)
	}
	fromRoot := home || rooted(pattern)
	want, have := parts(strings.TrimSuffix(pattern, "/**")), parts(full)
	if fromRoot {
		return under(want, have)
	}
	for at := range have {
		if under(want, have[at:]) {
			return true
		}
	}
	return false
}

func parts(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' })
}

// under is whether want matches the front of have, so a folder covers what is in it; ** is any number of folders.
func under(want, have []string) bool {
	return begins(slices.DeleteFunc(slices.Clone(want), func(p string) bool { return p == "." }), have, "**")
}

// begins is whether want matches the front of have, the word many standing for any number of words. Each stretch between two
// of those is taken where it first fits, which is enough since what follows want is free.
func begins(want, have []string, many string) bool {
	for i, stretch := range stretches(want, many) {
		at := 0
		for !fits(stretch, have[at:]) {
			// Only a stretch after a many may start later.
			if at++; i == 0 || at > len(have) {
				return false
			}
		}
		have = have[at+len(stretch):]
	}
	return true
}

func stretches(want []string, many string) [][]string {
	out := [][]string{{}}
	for _, w := range want {
		if w == many {
			out = append(out, []string{})
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], w)
	}
	return out
}

func fits(stretch, have []string) bool {
	if len(stretch) > len(have) {
		return false
	}
	for i, w := range stretch {
		if !glob(w, have[i]) {
			return false
		}
	}
	return true
}

// glob matches s whole, * standing for any characters.
func glob(pattern, s string) bool {
	pieces := strings.Split(pattern, "*")
	if len(pieces) == 1 {
		return pattern == s
	}
	first, last := pieces[0], pieces[len(pieces)-1]
	if len(s) < len(first)+len(last) || !strings.HasPrefix(s, first) || !strings.HasSuffix(s, last) {
		return false
	}
	s = s[len(first) : len(s)-len(last)]
	for _, p := range pieces[1 : len(pieces)-1] {
		_, rest, ok := strings.Cut(s, p)
		if !ok {
			return false
		}
		s = rest
	}
	return true
}
