package toolrules

import (
	"bytes"
	"encoding/base64"
	"path"
	"slices"
	"strings"
)

// command is one simple command of a line: its words with quotes removed, and the files its redirects name.
type command struct {
	words     []string
	redirects []string
	// tail is part of another command here, whose files are looked at there.
	tail bool
	// unread is text nobody can read, or not in reasonable time.
	unread bool
}

const (
	// maxDepth stops a line that nests commands in commands from being followed for ever.
	maxDepth = 64
	// maxRead is how many characters are read for a line beyond maxReads times its own: a command inside another counts again
	// each time, so a few hundred characters of commands that run commands took many seconds.
	maxRead  = 1 << 17
	maxReads = 8
)

// syntax is whose rules a text is written by.
type syntax int

const (
	unixShell syntax = iota
	powerShell
	cmdShell
)

var (
	// runsRest are commands whose arguments hold another command to run.
	runsRest = []string{
		"sudo", "doas", "env", "command", "exec", "nohup", "nice", "ionice", "time", "timeout", "stdbuf", "setsid", "builtin", "xargs", "find", "parallel", "watch",
		"if", "then", "else", "elif", "do", "while", "until", "!", "{", "function", "return", "start", "call", "coproc", "flock", "strace", "winpty", "busybox", "runuser", "wsl",
	}
	shells      = []string{"sh", "bash", "zsh", "dash", "ksh", "fish"}
	powerShells = []string{"pwsh", "powershell", "pwsh-preview"}
	// runsText are commands one of whose arguments may be a whole line to run.
	runsText = []string{"env", "watch", "parallel", "su", "script", "flock"}
	// gitTakesValue are git's options before its subcommand that are followed by a value.
	gitTakesValue = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path"}
)

// splitLine is every command a shell would run for line, those inside $(…), backticks and sh -c '…' included. A line it can't
// read, such as one with a quote left open, is taken word by word, so it is held too tightly rather than not at all.
func splitLine(line string, by syntax) []command {
	return (&reader{left: maxRead + maxReads*len(line)}).split(line, by, 0)
}

// reader reads one line, and gives up on it once it has read as much as left allows.
type reader struct{ left int }

func (r *reader) split(line string, by syntax, depth int) []command {
	r.left -= len(line) + 1
	if depth > maxDepth || r.left < 0 {
		return []command{{unread: true}}
	}
	l := lexer{in: []rune(line), by: by}
	l.run()
	if l.open {
		return wordByWord(line)
	}
	var out []command
	for i, c := range l.commands {
		if c.piped && i > 0 {
			c.heredocs = append(c.heredocs, printed(l.commands[i-1], by)...)
		}
		out = append(out, r.expand(c, by, depth)...)
	}
	for _, inner := range l.nested {
		out = append(out, r.split(inner, by, depth+1)...)
	}
	// A program PowerShell starts reads \" as a quote, where PowerShell itself ends its string.
	if by == powerShell && strings.Contains(line, `\"`) {
		out = append(out, r.split(line, unixShell, depth+1)...)
	}
	return out
}

// printed is the text a command writes that only writes its arguments, or what it is given, which a shell it is piped into
// runs.
func printed(c parsed, by syntax) []string {
	words := c.words
	if len(words) == 0 {
		return nil
	}
	if base(words[0]) == "cat" {
		return c.heredocs
	}
	args := words[1:]
	if by == powerShell && len(args) == 0 { // a string on its own is written as it is
		args = words
	}
	if len(words) > 1 && !slices.Contains([]string{"echo", "printf", "write-output"}, base(words[0])) {
		return nil
	}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		args = args[1:]
	}
	return append([]string{strings.Join(args, " ")}, args...) // printf writes them one by one
}

func wordByWord(line string) []command {
	return suffixes(strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\r\n'\"`;|&()<>${}", r) }))
}

func suffixes(words []string) []command {
	out := make([]command, 0, len(words))
	for i := range words {
		out = append(out, command{words: words[i:], tail: i > 0})
	}
	return out
}

// expand is c, c without its assignments, and what it runs: every tail of a command that takes another as its arguments,
// and the script a shell is given.
func (r *reader) expand(c parsed, by syntax, depth int) []command {
	out := []command{{words: c.words, redirects: c.redirects}}
	words := c.words
	if by == powerShell {
		words = afterVariable(words)
	}
	for len(words) > 0 && assigns(words[0]) {
		words = words[1:]
	}
	if len(words) == 0 {
		return out
	}
	tails := []command{{words: words}}
	if slices.Contains(runsRest, base(words[0])) {
		tails = suffixes(words)
	}
	if slices.Contains(runsText, base(words[0])) {
		for _, w := range words[1:] {
			if strings.Contains(w, " ") {
				out = append(out, r.split(w, by, depth+1)...)
			}
		}
	}
	for i, t := range tails {
		t.tail = true
		out = append(out, t)
		out = append(out, r.script(t.words, c.heredocs, by, depth, i > 0)...)
		if r.left < 0 {
			return append(out, command{unread: true})
		}
	}
	return out
}

// afterVariable is what $out = … has PowerShell run.
func afterVariable(words []string) []string {
	if len(words) == 0 || !strings.HasPrefix(words[0], "$") {
		return words
	}
	if len(words) > 1 && strings.HasSuffix(words[1], "=") {
		return words[2:]
	}
	if _, value, ok := strings.Cut(words[0], "="); ok {
		return slices.DeleteFunc(append([]string{value}, words[1:]...), func(w string) bool { return w == "" })
	}
	return words
}

// script is the commands of the text eval or a shell is given to run; perhaps is that words may be no command of their own but
// arguments of the one before them.
func (r *reader) script(words, heredocs []string, by syntax, depth int, perhaps bool) []command {
	name, args := base(words[0]), words[1:]
	if name == "source" || words[0] == "." {
		return []command{{words: args, tail: true}}
	}
	line, isLine := lineOf(name, args, by)
	reads, given := r.shell(name, perhaps)
	if isLine {
		reads, given = by, func([]string, int) []command { return r.split(line, by, depth+1) }
	}
	if given == nil {
		return nil
	}
	for _, w := range args {
		r.left -= len(w) + 1
	}
	if r.left < 0 {
		return []command{{unread: true}}
	}
	out := given(args, depth)
	for _, doc := range heredocs {
		out = append(out, r.split(doc, reads, depth+1)...)
	}
	return out
}

// lineOf is the line a command such as eval runs, written by the rules of the text it is in.
func lineOf(name string, args []string, by syntax) (string, bool) {
	switch name {
	case "eval":
		return strings.Join(args, " "), true
	case "trap":
		return strings.Join(args[:min(1, len(args))], ""), true
	case "iex", "invoke-expression":
		return strings.Join(slices.DeleteFunc(slices.Clone(args), func(w string) bool { return strings.EqualFold(w, "-command") }), " "), true
	case "start-process", "saps":
		return started(args), true
	}
	return started(args), name == "start" && by == powerShell
}

// shell is whose rules the shell of a name reads by and what its arguments have it run, nil for anything else.
func (r *reader) shell(name string, perhaps bool) (syntax, func([]string, int) []command) {
	if name == "cmd" {
		return cmdShell, r.givenCmd
	}
	if slices.Contains(powerShells, name) {
		return powerShell, func(args []string, depth int) []command { return r.givenPowerShell(args, depth, perhaps) }
	}
	if slices.Contains(shells, name) {
		return unixShell, func(args []string, depth int) []command { return r.givenUnix(args, depth, name == "fish") }
	}
	return unixShell, nil
}

// started is the line Start-Process runs: its program and arguments, a list of them written with commas.
func started(args []string) string {
	args = slices.DeleteFunc(slices.Clone(args), func(w string) bool { return strings.HasPrefix(w, "-") })
	return strings.ReplaceAll(strings.Join(args, " "), ",", " ")
}

// shellWords are the options of a Unix shell written as words, which are no row of letters even after a single dash.
var shellWords = []string{"command", "init-command", "rcfile", "init-file", "norc", "noprofile", "noediting", "login", "posix", "restricted", "verbose", "no-config", "private"}

// givenUnix is what a shell's arguments have it run: the text -c is given, which is its first argument that is no option, or a
// script, which counts as a command of its own; and in fish the text -C is given before it.
func (r *reader) givenUnix(args []string, depth int, fish bool) (out []command) {
	text := false
	for i := 0; i < len(args); i++ {
		w := args[i]
		if w == "" || w[0] != '-' && w[0] != '+' {
			if text {
				return append(out, r.split(w, unixShell, depth+1)...)
			}
			return append(out, command{words: args[i:], tail: true})
		}
		o := unixOption(w, fish)
		if o.line != "" {
			out = append(out, r.split(o.line, unixShell, depth+1)...)
		}
		text = text || o.text
		if o.runs && i+1 < len(args) {
			out = append(out, r.split(args[i+1], unixShell, depth+1)...)
		}
		i += o.values
	}
	return out
}

// option is what one option of a Unix shell says of the arguments after it.
type option struct {
	line   string // it carries this line to run itself
	text   bool   // the first argument that is no option is text to run
	runs   bool   // its value is text to run
	values int    // how many values follow it
}

func unixOption(w string, fish bool) option {
	name, inline, _ := strings.Cut(strings.TrimLeft(w, "-+"), "=")
	first := fish && (w == "-C" || name == "init-command")
	switch {
	case inline != "" && (name == "command" || first):
		return option{line: inline}
	case first:
		return option{runs: true, values: 1}
	case name == "command":
		return option{text: true}
	case name == "rcfile" || name == "init-file":
		return option{values: 1}
	case strings.HasPrefix(w, "--") || slices.Contains(shellWords, name):
		return option{}
	}
	return option{text: strings.Contains(name, "c"), values: strings.Count(strings.ToLower(name), "o")} // such as -euo pipefail
}

// givenCmd is what cmd is given after /c, /k or /r, which may be written onto its other options and onto the command.
func (r *reader) givenCmd(args []string, depth int) []command {
	for i, w := range args {
		at := strings.IndexFunc(w, func(c rune) bool { return strings.ContainsRune("cCkKrR", c) })
		if strings.HasPrefix(w, "/") && at > 0 && w[at-1] == '/' {
			return r.given(slices.DeleteFunc(append([]string{w[at+1:]}, args[i+1:]...), func(w string) bool { return w == "" }), cmdShell, depth)
		}
	}
	return nil
}

// givenPowerShell is what follows -Command, or every argument word by word without one, as the first is a script's name or text
// depending on its version. PowerShell knows an option by any start of its name, and takes a slash or a long dash for its dash.
// What follows a script's name is the script's own.
func (r *reader) givenPowerShell(args []string, depth int, perhaps bool) []command {
	for i, w := range args {
		name := strings.TrimLeft(strings.ToLower(w), "-/–—―")
		option := name != strings.ToLower(w)
		if option && name != "" && strings.HasPrefix("file", name) {
			return []command{{words: args[i+1:], tail: true}}
		}
		if !option && strings.HasSuffix(name, ".ps1") {
			return []command{{words: args[i:], tail: true}}
		}
		if !option || name == "" {
			continue
		}
		if name == "ec" || strings.HasPrefix("encodedcommand", name) {
			if perhaps && !encoded(args[i+1:]) {
				break
			}
			return []command{{unread: true}}
		}
		if name == "cwa" || strings.HasPrefix("commandwithargs", name) {
			return append(r.given(args[i+1:], powerShell, depth), suffixes(args[:i])...)
		}
	}
	return wordByWord(strings.Join(args, " "))
}

// encoded is whether args begin with a command written in Base64, whose text has two bytes to a letter, or with a variable that
// may hold one; otherwise pwsh -e was only something to look for, as in rg pwsh -e foo.
func encoded(args []string) bool {
	if len(args) == 0 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(args[0])
	return strings.HasPrefix(args[0], "$") || err == nil && len(b)%2 == 0 && bytes.IndexByte(b, 0) >= 0
}

// given is the command words are, and the text they make joined: cmd and PowerShell read it so.
func (r *reader) given(words []string, by syntax, depth int) []command {
	if len(words) == 0 {
		return nil
	}
	return append(r.split(strings.Join(words, " "), by, depth+1), command{words: words, tail: true})
}

// base is the name a command's first word runs, without its folder; Windows finds it whatever its case.
func base(word string) string {
	name := strings.TrimPrefix(strings.ToLower(path.Base(slashed(word))), "@") // cmd's @ hides the line itself
	return strings.TrimSuffix(strings.TrimSuffix(name, ".exe"), ".cmd")
}

func assigns(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	return ok && name != "" && !strings.ContainsAny(name, "-/. ")
}

// starts is whether the command begins with want's words; * is any number of words, or any part of one. A folder before the
// command's name counts on neither side, so ./deploy.sh holds however the script is reached.
func (c command) starts(want []string) bool {
	if len(c.words) == 0 || len(want) == 0 || !strings.Contains(want[0], "*") && base(want[0]) != base(c.words[0]) {
		return false
	}
	want, words := slices.Clone(want), slices.Clone(c.words)
	want[0], words[0] = base(want[0]), base(words[0])
	if words[0] != "git" {
		return begins(want, words, "*")
	}
	words = append(words[:1], afterGitOptions(words[1:])...)
	return begins(want, words, "*") || len(words) > 1 && words[1] == "push" && begins(want, pushedTo(words), "*")
}

// pushedTo is a git push with each branch written as the one it changes: master for +master, HEAD:master and refs/heads/master.
func pushedTo(words []string) []string {
	out := slices.Clone(words)
	for i, w := range out[2:] {
		if strings.HasPrefix(w, "-") || strings.Contains(w, "://") || strings.Contains(w, "@") {
			continue
		}
		w = strings.TrimPrefix(w, "+")
		out[i+2] = strings.TrimPrefix(w[strings.LastIndex(w, ":")+1:], "refs/heads/")
	}
	return out
}

// afterGitOptions drops the options before git's subcommand, so git -C folder push is still git push.
func afterGitOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		takes := slices.Contains(gitTakesValue, words[0])
		words = words[1:]
		if takes && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}

// removers are commands that take a folder away, or shut it, with all that is in it.
var removers = []string{"rm", "rmdir", "mv", "unlink", "shred", "trash", "chmod", "chown", "del", "rd", "move", "remove-item", "move-item", "rename-item", "ri", "mi"}

// makers are commands whose arguments are files whether or not they are there yet.
var makers = []string{"touch", "tee", "mkdir"}

func (c command) makes() bool {
	at := c.name()
	return at < len(c.words) && slices.Contains(makers, base(c.words[at]))
}

func (c command) removes() bool {
	at := c.name()
	return at < len(c.words) && (slices.Contains(removers, base(c.words[at])) || base(c.words[at]) == "find" && slices.Contains(c.words, "-delete"))
}

// name is where the command's own name is, after its assignments.
func (c command) name() int {
	at := 0
	for at < len(c.words) && assigns(c.words[at]) {
		at++
	}
	return at
}

// paths are the words that may name a file: every argument, option value and side of a colon, but never
// the command's own name. The redirects are not among them.
func (c command) paths() []string {
	if c.tail && !c.removes() && !c.makes() {
		return nil
	}
	var out []string
	name := c.name()
	for i, w := range c.words {
		if _, value, ok := strings.Cut(w, "="); ok && value != "" {
			out = append(out, value)
		}
		if i == name || w == "" || w[0] == '-' || strings.Contains(w, "://") {
			continue
		}
		w = strings.TrimPrefix(w, "@")
		out = append(out, w)
		if before, after, ok := strings.Cut(w, ":"); ok && len(before) > 1 {
			out = append(out, before, after)
		}
	}
	return slices.DeleteFunc(out, func(w string) bool { return w == "" })
}

type parsed struct {
	words     []string
	redirects []string
	heredocs  []string
	// piped is that it reads what the command before it writes.
	piped bool
}

// heredoc is a here-document whose text starts on the next line, and the place of the command it is for.
type heredoc struct {
	end string
	of  int
}

// lexer reads the parts of shell syntax that decide where one command ends and the next begins.
type lexer struct {
	in []rune
	at int
	by syntax

	word     strings.Builder
	inWord   bool
	redirect bool
	current  parsed
	// hereString is that the next word is what the command reads, as after <<<.
	hereString bool
	heredocs   []heredoc
	commands   []parsed
	nested     []string
	open       bool // a quote or a $( never closed
}

func (l *lexer) peek(n int) rune {
	if l.at+n < len(l.in) {
		return l.in[l.at+n]
	}
	return 0
}

func (l *lexer) run() {
	for l.at < len(l.in) && !l.open {
		l.step(l.in[l.at])
	}
	l.endCommand()
}

func (l *lexer) step(r rune) {
	if l.skipped(r) || l.escaped(r) || l.quoted(r) || l.ends(r) {
		return
	}
	l.add(r)
	l.at++
}

// skipped takes r when it starts a comment.
func (l *lexer) skipped(r rune) bool {
	if r == '<' && l.peek(1) == '#' && l.by == powerShell {
		l.skipPast("#>")
		return true
	}
	if r != '#' || l.inWord || l.by == cmdShell {
		return false
	}
	for l.at < len(l.in) && l.in[l.at] != '\n' {
		l.at++
	}
	return true
}

// ends takes r when it ends a word or a command.
func (l *lexer) ends(r rune) bool {
	switch {
	case r == '\n':
		l.endCommand()
		l.at++
		l.readHeredocs()
	case r == '<' || r == '>':
		l.startRedirect(r)
	case r == '&' && l.peek(1) == '>': // &> names no command of its own
		l.at++
	case strings.ContainsRune(" \t\r", r), l.by == cmdShell && strings.ContainsRune(",;", r):
		l.endWord()
		l.at++
	case strings.ContainsRune(";|&()", r), l.by == powerShell && strings.ContainsRune("{}", r):
		l.endCommand()
		l.current.piped = r == '|' && l.peek(1) != '|' && (l.at == 0 || l.in[l.at-1] != '|')
		l.at++
	default:
		return false
	}
	return true
}

// skipPast goes on after the next end, or to the end of the line without one, and returns what is before it.
func (l *lexer) skipPast(end string) string {
	before, _, _ := strings.Cut(string(l.in[l.at:]), end)
	l.at = min(l.at+len([]rune(before+end)), len(l.in))
	return before
}

// escaped takes r when it is the escape character, and what follows it as it is; a line's end is left out.
func (l *lexer) escaped(r rune) bool {
	if r != l.escape() {
		return false
	}
	if l.peek(1) == '\r' && l.peek(2) == '\n' {
		l.at++
	}
	if next := l.peek(1); next != 0 && next != '\n' && next != '\r' {
		l.add(next)
	}
	l.at += 2
	return true
}

// quoted takes r when it starts something read whole: a quote, or a command or a variable inside the line.
func (l *lexer) quoted(r rune) bool {
	if l.by == powerShell && l.powerShellQuoted(r) {
		return true
	}
	switch {
	case r == '\'' && l.by != cmdShell:
		l.add([]rune(l.until('\''))...)
	case r == '"':
		l.doubleQuoted()
	case r == '`' && l.by == unixShell:
		l.nested = append(l.nested, l.until('`'))
		l.inWord = true
	case r == '$' && l.peek(1) == '(':
		l.at++
		l.nested = append(l.nested, l.parenthesised())
		l.inWord = true
	default:
		return false
	}
	return true
}

// powerShellQuoted takes a here-string, @' to '@ on a line of its own, and a variable in braces.
func (l *lexer) powerShellQuoted(r rune) bool {
	if r == '$' && l.peek(1) == '{' {
		l.at++
		l.add([]rune("${" + l.until('}') + "}")...)
		return true
	}
	quote := l.peek(1)
	if r != '@' || quote != '\'' && quote != '"' || l.peek(2) != '\r' && l.peek(2) != '\n' {
		return false
	}
	l.at += 2
	l.add([]rune(l.skipPast("\n" + string(quote) + "@"))...)
	return true
}

// escape is the character that takes the one after it as it is.
func (l *lexer) escape() rune {
	switch l.by {
	case powerShell:
		return '`'
	case cmdShell:
		return '^'
	}
	return '\\'
}

func (l *lexer) add(rs ...rune) {
	l.inWord = true
	for _, r := range rs {
		l.word.WriteRune(r)
	}
}

// until reads from after the quote at l.at to its close, and leaves l.at past it.
func (l *lexer) until(quote rune) string {
	start := l.at + 1
	for i := start; i < len(l.in); i++ {
		if l.in[i] == quote {
			l.at = i + 1
			return string(l.in[start:i])
		}
	}
	l.open, l.at = true, len(l.in)
	return ""
}

func (l *lexer) doubleQuoted() {
	l.inWord = true
	for l.at++; l.at < len(l.in); {
		switch r := l.in[l.at]; {
		case r == '"':
			l.at++
			return
		case r == '\\' && l.by == unixShell:
			if next := l.peek(1); next != '\n' {
				if !strings.ContainsRune("\"\\$`", next) {
					l.add(r)
				}
				l.add(next)
			}
			l.at += 2
		case r == '`' && l.by == unixShell:
			l.nested = append(l.nested, l.until('`'))
		case r == '`' && l.by == powerShell:
			l.add(l.peek(1))
			l.at += 2
		case r == '$' && l.peek(1) == '(':
			l.at++
			l.nested = append(l.nested, l.parenthesised())
		default:
			l.add(r)
			l.at++
		}
	}
	l.open = true
}

// parenthesised is the text between the ( at l.at and its match, quotes inside it respected.
func (l *lexer) parenthesised() string {
	start, depth := l.at+1, 0
	var quote rune
	for ; l.at < len(l.in); l.at++ {
		r := l.in[l.at]
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\\':
			l.at++
		case '\'', '"':
			quote = r
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			l.at++
			return string(l.in[start : l.at-1])
		}
	}
	l.open = true
	return ""
}

func (l *lexer) startRedirect(r rune) {
	// A number right before it is the stream it redirects, not a word.
	if strings.Trim(l.word.String(), "0123456789") == "" {
		l.word.Reset()
		l.inWord = false
	}
	l.endWord()
	n := 1
	for l.peek(n) == r {
		n++
	}
	if r == '<' && n == 3 {
		l.at += n
		l.hereString = true
		return
	}
	if r == '<' && n == 2 {
		l.at += n
		if l.peek(0) == '-' {
			l.at++
		}
		l.heredocs = append(l.heredocs, heredoc{end: l.delimiter(), of: len(l.commands)})
		return
	}
	l.at += n
	if l.peek(0) == '&' || l.peek(0) == '|' {
		l.at++
	}
	if l.peek(0) == '(' {
		l.nested = append(l.nested, l.parenthesised())
		return
	}
	l.redirect = true
}

func (l *lexer) delimiter() string {
	for l.peek(0) == ' ' {
		l.at++
	}
	start := l.at
	for l.at < len(l.in) && !strings.ContainsRune(" \t\n;|&<>()", l.in[l.at]) {
		l.at++
	}
	return strings.Trim(string(l.in[start:l.at]), `'"\`)
}

// readHeredocs takes the lines each waiting << names as that command's input, not as commands.
func (l *lexer) readHeredocs() {
	for _, h := range l.heredocs {
		var body []string
		for l.at < len(l.in) {
			stop := l.at
			for stop < len(l.in) && l.in[stop] != '\n' {
				stop++
			}
			line := string(l.in[l.at:stop])
			l.at = min(stop+1, len(l.in))
			if strings.TrimLeft(line, "\t") == h.end {
				break
			}
			body = append(body, line)
		}
		if h.of < len(l.commands) {
			l.commands[h.of].heredocs = append(l.commands[h.of].heredocs, strings.Join(body, "\n"))
		}
	}
	l.heredocs = nil
}

func (l *lexer) endWord() {
	if !l.inWord {
		return
	}
	word := l.word.String()
	l.word.Reset()
	l.inWord = false
	if l.hereString {
		l.hereString = false
		l.current.heredocs = append(l.current.heredocs, word)
		return
	}
	if l.redirect {
		l.redirect = false
		l.current.redirects = append(l.current.redirects, word)
		return
	}
	l.current.words = append(l.current.words, word)
}

func (l *lexer) endCommand() {
	l.endWord()
	l.redirect, l.hereString = false, false
	if len(l.current.words) > 0 || len(l.current.redirects) > 0 {
		l.commands = append(l.commands, l.current)
	}
	l.current = parsed{}
}
