// Package fence puts text nobody vetted, such as a mail or a crash report, in a markdown code block no reader closes early.
package fence

import (
	"regexp"
	"strings"
)

// zwsp goes between the backticks of a run, so the text reads the same while no line ends in three of them.
const zwsp = "\u200b"

var runs = regexp.MustCompile("`{3,}")

// Block is text inside a ```lang fence. Every run of three or more backticks in text gets a zero-width space between
// its backticks, since the phone's reader closes a fence at any line ending in three whatever opened it; the longest
// run left is two, so the three-backtick fence is longer than any run inside.
func Block(lang, text string) string {
	text = runs.ReplaceAllStringFunc(text, func(run string) string { return strings.Join(strings.Split(run, ""), zwsp) })
	return "```" + lang + "\n" + text + "\n```"
}
