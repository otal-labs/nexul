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
}

// maxDepth stops a line that nests commands in commands from being followed for ever.
const maxDepth = 8

var (
	// runsRest are commands whose arguments hold another command to run.
	runsRest = []string{
		"sudo", "doas", "env", "command", "exec", "nohup", "nice", "ionice", "time", "timeout", "stdbuf", "setsid", "builtin", "xargs", "find", "parallel", "watch",
		"if", "then", "else", "elif", "do", "while", "until", "!", "{",
	}
	shells      = []string{"sh", "bash", "zsh", "dash", "ksh", "fish"}
	powershells = []string{"pwsh", "powershell"}
	// gitTakesValue are git's options before its subcommand that are followed by a value.
	gitTakesValue = []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path"}
)

// splitLine is every command a shell would run for line, those inside $(…), backticks and sh -c '…' included. A line it can't
// read, such as one with a quote left open, is taken word by word, so it is held too tightly rather than not at all.
func splitLine(line string, powershell bool) []command {
	return split(line, powershell, 0)
}

func split(line string, powershell bool, depth int) []command {
	if depth > maxDepth {
		return nil
	}
	l := lexer{in: []rune(line), literalBackslash: powershell}
	l.run()
	if l.open {
		words := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\r\n'\"`;|&()<>$", r) })
		return suffixes(words)
	}
	var out []command
	for _, c := range l.commands {
		out = append(out, expand(c, powershell, depth)...)
	}
	for _, inner := range l.nested {
		out = append(out, split(inner, powershell, depth+1)...)
	}
	return out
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
func expand(c parsed, powershell bool, depth int) []command {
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
		out = append(out, script(t.words, c.heredocs, powershell, depth)...)
	}
	return out
}

// script is the commands of the text eval or a shell is given to run.
func script(words, heredocs []string, powershell bool, depth int) []command {
	if base(words[0]) == "eval" {
		return split(strings.Join(words[1:], " "), powershell, depth+1)
	}
	if words[0] == "source" || words[0] == "." {
		return []command{{words: words[1:], tail: true}}
	}
	name := strings.ToLower(base(words[0])) // Windows finds a program whatever its case
	if name == "cmd" {
		return after(words, isCmdRun, false, depth)
	}
	if slices.Contains(powershells, name) {
		return append(after(words, isPowerShellRun, true, depth), suffixes(words[1:])...)
	}
	if !slices.Contains(shells, name) {
		return nil
	}
	out := given(words[1:], powershell, depth)
	for _, doc := range heredocs {
		out = append(out, split(doc, powershell, depth+1)...)
	}
	return out
}

// shellTakesValue are the options before a shell's script that are followed by a value.
var shellTakesValue = []string{"-o", "+o", "-O", "+O", "--rcfile", "--init-file"}

// after is what runs once the option isRun knows is given: every word behind it, joined, which is how cmd and PowerShell
// read them.
func after(words []string, isRun func(string) bool, powershell bool, depth int) []command {
	at := slices.IndexFunc(words, isRun)
	if at < 0 {
		return nil
	}
	return split(strings.Join(words[at+1:], " "), powershell, depth+1)
}

// isCmdRun is cmd's /c and /k, whose slash a Unix shell on Windows wants doubled.
func isCmdRun(word string) bool {
	return slices.Contains([]string{"/c", "/k"}, strings.ToLower(strings.Replace(word, "//", "/", 1)))
}

// isPowerShellRun is -Command, which PowerShell knows by any start of its name.
func isPowerShellRun(word string) bool {
	name, ok := strings.CutPrefix(strings.ToLower(word), "-")
	return ok && name != "" && strings.HasPrefix("command", name)
}

// given is what a shell's arguments have it run: the text after -c, or a script, which counts as a command of its own.
func given(args []string, powershell bool, depth int) []command {
	for i := 0; i < len(args); i++ {
		w := args[i]
		option := strings.HasPrefix(w, "-") || strings.HasPrefix(w, "+")
		if !option {
			return []command{{words: args[i:], tail: true}}
		}
		if !strings.HasPrefix(w, "--") && strings.HasSuffix(w, "c") {
			return split(strings.Join(args[i+1:min(i+2, len(args))], " "), powershell, depth+1)
		}
		if slices.Contains(shellTakesValue, w) {
			i++
		}
	}
	return nil
}

// base is the name a command's first word runs, without its folder.
func base(word string) string {
	return strings.TrimSuffix(path.Base(slashed(word)), ".exe")
}

func assigns(word string) bool {
	name, _, ok := strings.Cut(word, "=")
	return ok && name != "" && !strings.ContainsAny(name, "-/. ")
}

// starts is whether the command begins with want's words; * is any number of words, or any part of one. A folder before the
// command's name counts on neither side, so ./deploy.sh holds however the script is reached.
func (c command) starts(want []string) bool {
	if len(c.words) == 0 || len(want) == 0 {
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
	return at < len(c.words) && (slices.Contains(removers, strings.ToLower(base(c.words[at]))) || base(c.words[at]) == "find" && slices.Contains(c.words, "-delete"))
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
	in               []rune
	at               int
	literalBackslash bool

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
	case r == '#' && !l.inWord:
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
	case strings.ContainsRune(";|&()", r):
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
	case r == '\\' && !l.literalBackslash:
		if next := l.peek(1); next != 0 && next != '\n' {
			l.add(next)
		}
		l.at += 2
	case r == '\'':
		l.add([]rune(l.until('\''))...)
	case r == '"':
		l.doubleQuoted()
	case r == '`' && !l.literalBackslash:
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
		case r == '\\' && !l.literalBackslash:
			if next := l.peek(1); next != '\n' {
				if !strings.ContainsRune("\"\\$`", next) {
					l.add(r)
				}
				l.add(next)
			}
			l.at += 2
		case r == '`' && !l.literalBackslash:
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
