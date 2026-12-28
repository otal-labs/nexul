package toolrules

import (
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
	maxDepth = 8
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
		"if", "then", "else", "elif", "do", "while", "until", "!", "{", "start", "call",
	}
	shells      = []string{"sh", "bash", "zsh", "dash", "ksh", "fish"}
	powerShells = []string{"pwsh", "powershell"}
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
	for _, c := range l.commands {
		out = append(out, r.expand(c, by, depth)...)
	}
	for _, inner := range l.nested {
		out = append(out, r.split(inner, by, depth+1)...)
	}
	return out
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
	for _, t := range tails {
		t.tail = true
		out = append(out, t)
		out = append(out, r.script(t.words, c.heredocs, by, depth)...)
		if r.left < 0 {
			return append(out, command{unread: true})
		}
	}
	return out
}

// script is the commands of the text eval or a shell is given to run.
func (r *reader) script(words, heredocs []string, by syntax, depth int) []command {
	name := base(words[0])
	switch name {
	case "eval", "iex", "invoke-expression":
		return r.split(strings.Join(words[1:], " "), by, depth+1)
	case "start-process", "saps":
		return r.split(started(words[1:]), by, depth+1)
	case "source", ".":
		return []command{{words: words[1:], tail: true}}
	}
	reads, given := unixShell, r.givenUnix
	if name == "cmd" {
		reads, given = cmdShell, r.givenCmd
	}
	if slices.Contains(powerShells, name) {
		reads, given = powerShell, r.givenPowerShell
	}
	if reads == unixShell && !slices.Contains(shells, name) {
		return nil
	}
	out := given(words[1:], depth)
	for _, doc := range heredocs {
		out = append(out, r.split(doc, reads, depth+1)...)
	}
	return out
}

// started is the line Start-Process runs: its program and arguments, a list of them written with commas.
func started(args []string) string {
	args = slices.DeleteFunc(slices.Clone(args), func(w string) bool { return strings.HasPrefix(w, "-") })
	return strings.ReplaceAll(strings.Join(args, " "), ",", " ")
}

// shellTakesValue are the options before a shell's script that are followed by a value.
var shellTakesValue = []string{"-o", "+o", "-O", "+O", "--rcfile", "--init-file"}

// givenUnix is what a shell's arguments have it run: the text -c is given, which is its first argument that is no option, or a
// script, which counts as a command of its own.
func (r *reader) givenUnix(args []string, depth int) []command {
	text := false
	for i := 0; i < len(args); i++ {
		w := args[i]
		if inline, ok := strings.CutPrefix(w, "--command="); ok {
			return r.split(inline, unixShell, depth+1)
		}
		if !strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "+") {
			if text {
				return r.split(w, unixShell, depth+1)
			}
			return []command{{words: args[i:], tail: true}}
		}
		text = text || w == "--command" || !strings.HasPrefix(w, "--") && strings.Contains(w, "c")
		if slices.Contains(shellTakesValue, w) {
			i++
		}
	}
	return nil
}

// givenCmd is what cmd is given after /c or /k, which may be written onto its other options and onto the command.
func (r *reader) givenCmd(args []string, depth int) []command {
	for i, w := range args {
		at := strings.IndexFunc(w, func(c rune) bool { return strings.ContainsRune("cCkK", c) })
		if strings.HasPrefix(w, "/") && at > 0 && w[at-1] == '/' {
			return r.given(slices.DeleteFunc(append([]string{w[at+1:]}, args[i+1:]...), func(w string) bool { return w == "" }), cmdShell, depth)
		}
	}
	return nil
}

// givenPowerShell is what follows -Command, or every argument word by word without one, as the first is a script's name or text
// depending on its version. PowerShell knows an option by any start of its name, and takes a slash or a long dash for its dash.
func (r *reader) givenPowerShell(args []string, depth int) []command {
	for i, w := range args {
		name := strings.TrimLeft(strings.ToLower(w), "-/–—―")
		if name == "" || name == strings.ToLower(w) {
			continue
		}
		if name == "ec" || strings.HasPrefix("encodedcommand", name) {
			return []command{{unread: true}}
		}
		if name == "cwa" || strings.HasPrefix("commandwithargs", name) {
			return append(r.given(args[i+1:], powerShell, depth), suffixes(args[:i])...)
		}
	}
	return wordByWord(strings.Join(args, " "))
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
	return strings.TrimSuffix(strings.ToLower(path.Base(slashed(word))), ".exe")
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
	heredocs []string // delimiters whose text starts on the next line
	commands []parsed
	nested   []string
	open     bool // a quote or a $( never closed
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
	if l.quoted(r) {
		return
	}
	switch {
	case r == '#' && !l.inWord && l.by != cmdShell:
		for l.at < len(l.in) && l.in[l.at] != '\n' {
			l.at++
		}
	case r == '\n':
		l.endCommand()
		l.at++
		l.readHeredocs()
	case r == '<' || r == '>':
		l.startRedirect(r)
	case r == '&' && l.peek(1) == '>': // &> names no command of its own
		l.at++
	case strings.ContainsRune(";|&()", r), l.by == powerShell && strings.ContainsRune("{}", r):
		l.endCommand()
		l.at++
	case strings.ContainsRune(" \t\r", r):
		l.endWord()
		l.at++
	default:
		l.add(r)
		l.at++
	}
}

// quoted takes r when it starts something read whole: an escape, a quote, or a command inside the line.
func (l *lexer) quoted(r rune) bool {
	switch {
	case r == l.escape():
		if next := l.peek(1); next != 0 && next != '\n' {
			l.add(next)
		}
		l.at += 2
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
	if r == '<' && n == 2 {
		l.at += n
		if l.peek(0) == '-' {
			l.at++
		}
		l.heredocs = append(l.heredocs, l.delimiter())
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
	for _, end := range l.heredocs {
		var body []string
		for l.at < len(l.in) {
			stop := l.at
			for stop < len(l.in) && l.in[stop] != '\n' {
				stop++
			}
			line := string(l.in[l.at:stop])
			l.at = min(stop+1, len(l.in))
			if strings.TrimLeft(line, "\t") == end {
				break
			}
			body = append(body, line)
		}
		if n := len(l.commands); n > 0 {
			l.commands[n-1].heredocs = append(l.commands[n-1].heredocs, strings.Join(body, "\n"))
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
	if l.redirect {
		l.redirect = false
		l.current.redirects = append(l.current.redirects, word)
		return
	}
	l.current.words = append(l.current.words, word)
}

func (l *lexer) endCommand() {
	l.endWord()
	l.redirect = false
	if len(l.current.words) > 0 || len(l.current.redirects) > 0 {
		l.commands = append(l.commands, l.current)
	}
	l.current = parsed{}
}
