package mail

import (
	"regexp"
	"strings"
	"unicode"
)

// ReplyAbove is the start of the line a mail that takes replies opens with, after "--- ", so a reply is cut there in any
// client that quotes it.
const ReplyAbove = "Reply above this line"

var (
	// attribution is the line a client writes above a quote: Gmail, Apple Mail, Thunderbird, and their German, French,
	// Spanish, Italian, Dutch and Portuguese forms.
	attribution = regexp.MustCompile(`(?i)^(on|am|le|el|il|op|em)\s.*\s(wrote|schrieb|a écrit|escribió|ha scritto|schreef|escreveu)(\s.*)?:$`)
	// quoteRule is Outlook's rule or "Original Message" banner, or a forwarded message's banner, in those languages.
	quoteRule = regexp.MustCompile(`(?i)^(_{10,}|-{2,}\s*(original message|forwarded message|ursprüngliche nachricht|message d'origine|mensaje original|messaggio originale|oorspronkelijk bericht|mensagem original)\s*-{2,}|begin forwarded message:)$`)
	// headerFrom and headerSent open the header block Outlook writes above a quote, in those languages; it names addresses.
	headerFrom = regexp.MustCompile(`(?i)^(from|von|de|van|da)\s?:\s`)
	headerSent = regexp.MustCompile(`(?i)^(sent|date|gesendet|datum|envoyé|enviado|enviada|verzonden|inviato|data)(\s\w+)?\s?:\s`)
	// sentFrom is a client's signature line, such as "Sent from my iPhone".
	sentFrom = regexp.MustCompile(`(?i)^(sent from my |get outlook for |sent from outlook)`)
)

// ReplyText is what a person wrote in a reply: what is above the quote, cut at the mail's own "--- Reply above this line",
// a client's attribution line, or Outlook's or a forward's header; with nothing above a quote written with "> ", the lines
// below it that are not quoted, as a bottom-posted or inline reply has them. A signature after "-- " and trailing quoted
// or "Sent from my" lines go either way. A mail whose quote it cannot find keeps all its text.
func ReplyText(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		quote, angled := quoteStarts(lines, i)
		if !quote {
			continue
		}
		if own := tidy(lines[:i]); own != "" || !angled {
			return own
		}
		return tidy(unquoted(lines[i+1:]))
	}
	return tidy(lines)
}

// quoteStarts says the quoted mail begins at line i, and whether it is a quote written with "> " below an attribution or
// the mail's own marker, rather than Outlook's header and the mail as it was.
func quoteStarts(lines []string, i int) (quote, angled bool) {
	line := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), "> "))
	if strings.HasPrefix(line, "--- "+ReplyAbove) || attribution.MatchString(line) {
		return true, true
	}
	if quoteRule.MatchString(line) {
		return true, false
	}
	if i+1 >= len(lines) {
		return false, false
	}
	next := strings.TrimSpace(lines[i+1])
	// Gmail wraps a long attribution onto a second line.
	if attribution.MatchString(line + " " + next) {
		return true, true
	}
	return headerFrom.MatchString(line) && headerSent.MatchString(next), false
}

// unquoted keeps the lines below a quote's start that the person wrote: neither quoted nor another quote's start.
func unquoted(lines []string) []string {
	var own []string
	for i, line := range lines {
		quote, _ := quoteStarts(lines, i)
		if quote || strings.HasPrefix(strings.TrimSpace(line), ">") {
			continue
		}
		own = append(own, line)
	}
	return own
}

// tidy drops a signature after "-- " and trailing blank, quoted and "Sent from my" lines.
func tidy(lines []string) string {
	for i, line := range lines {
		if strings.TrimRightFunc(line, unicode.IsSpace) == "--" && i > 0 {
			lines = lines[:i]
			break
		}
	}
	for len(lines) > 0 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last != "" && !strings.HasPrefix(last, ">") && !sentFrom.MatchString(last) {
			break
		}
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
