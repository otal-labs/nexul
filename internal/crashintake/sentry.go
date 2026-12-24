package crashintake

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// The caps on what one event keeps, the most the ticket and the Errors tab show; maxSampleBytes holds a group's
// stored event under 64 KB even when JSON escaping inflates hostile text.
const (
	maxSampleBytes = 64 << 10
	maxExceptions  = 3
	maxFrames      = 30
	maxTags        = 20
	maxText        = 500
	maxTitle       = 200
	maxName        = 120
)

var (
	errNotAnEnvelope = errors.New("not a Sentry envelope")

	uuidPattern   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	hexPattern    = regexp.MustCompile(`(?i)\b(?:0x[0-9a-f]+|[0-9a-f]*[0-9][0-9a-f]*[a-f][0-9a-f]*|[0-9a-f]*[a-f][0-9a-f]*[0-9][0-9a-f]*)\b`)
	numberPattern = regexp.MustCompile(`\d+`)
	urlPattern    = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>]+`)
	// A backtick closes a quoted URL here, but not in urlPattern, where a password holding one would show.
	maskedURLPattern = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"'<>\x60]+`)
	closingBacktick  = regexp.MustCompile("`[.,:;)\\]}]*$")
	emailPattern     = regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}.-]+\.\p{L}{2,}`)
	// A single-quoted run holds no space, so the apostrophe in "doesn't" never pairs with a later quote.
	quotedPattern = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|'[^'\\s]*'")
	objectPattern = regexp.MustCompile(`\{\s*(?:"[^"]*"|'[^']*'|\w+)\s*:`)
	maskPattern   = regexp.MustCompile(`<\w+>`)
	wordPattern   = regexp.MustCompile(`\p{L}{2}`)

	bundlePattern = regexp.MustCompile(`^([^?]*[/\\])?([^/\\?]+?)((?:\.(?:min|chunk|bundle))*\.(?:js|mjs|cjs|css))(\?[^#]*)?$`)
	// The greedy name leaves the shortest tail that can be a hash, so "user-settings-DxK3f9Qa" keeps "user-settings".
	hashTailPattern  = regexp.MustCompile(`^(.+)[-.]([\w-]{8,})$`)
	hexHashPattern   = regexp.MustCompile(`^[0-9a-f]{8,}$`)
	upperHashPattern = regexp.MustCompile(`^[0-9A-Z]*[A-Z][0-9A-Z]*$`)
	wordsPattern     = regexp.MustCompile(`^` + wordPart + `(?:[-_]+` + wordPart + `)*$`)
	longWordPattern  = regexp.MustCompile(`[a-z]{5}`)
)

// wordPart is what a person names a file: lower case, capitals or camel case, each word with up to 4 digits after it, or
// a plain number.
const wordPart = `(?:(?:[A-Z]*|[A-Z]?[a-z]+)\d{0,4}(?:(?:[A-Z][a-z]{2,}|V)\d{0,4})*|\d+)`

// Sample is what Nexul keeps of one Sentry event: never request bodies, headers, cookies, query strings, user data,
// breadcrumbs or local variables, whatever the SDK sent.
type Sample struct {
	EventID     string      `json:"event_id,omitempty"`
	Level       string      `json:"level"`
	Platform    string      `json:"platform,omitempty"`
	Release     string      `json:"release,omitempty"`
	Environment string      `json:"environment,omitempty"`
	ServerName  string      `json:"server_name,omitempty"`
	Message     string      `json:"message,omitempty"`
	Exceptions  []Exception `json:"exceptions,omitempty"`
	Tags        []Tag       `json:"tags,omitempty"`
	Request     string      `json:"request,omitempty"`
}

// Exception is one raised exception of an event, its frames oldest first as Sentry sends them.
type Exception struct {
	Type   string  `json:"type"`
	Value  string  `json:"value,omitempty"`
	Module string  `json:"module,omitempty"`
	Frames []Frame `json:"frames,omitempty"`
}

// Frame is one stack frame, without its local variables or source lines.
type Frame struct {
	Filename string `json:"filename,omitempty"`
	Module   string `json:"module,omitempty"`
	Function string `json:"function,omitempty"`
	Line     int    `json:"line,omitempty"`
	InApp    bool   `json:"in_app,omitempty"`
}

// Tag is one of the event's tags.
type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ParseEnvelope reads up to maxEvents event items of a Sentry envelope and stops there, since no DSN takes more in a
// minute; every other item type (transactions, sessions, client reports, attachments) is read past and dropped.
func ParseEnvelope(body []byte, maxEvents int) ([]Sample, error) {
	br := bytes.NewReader(body)
	r := bufio.NewReader(br)
	if _, err := jsonLine(r); err != nil {
		return nil, fmt.Errorf("%w: the header: %w", errNotAnEnvelope, err)
	}
	var out []Sample
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(bytes.TrimSpace(line)) == 0 {
			return out, nil
		}
		var item struct {
			Type   string `json:"type"`
			Length *int   `json:"length"`
		}
		if err := json.Unmarshal(line, &item); err != nil {
			return nil, fmt.Errorf("%w: an item header: %w", errNotAnEnvelope, err)
		}
		payload, err := itemPayload(r, item.Length, r.Buffered()+br.Len())
		if err != nil {
			return nil, err
		}
		if item.Type != "event" {
			continue
		}
		s, err := parseEvent(payload)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
		if len(out) == maxEvents {
			return out, nil
		}
	}
}

func jsonLine(r *bufio.Reader) (json.RawMessage, error) {
	line, err := r.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var raw json.RawMessage
	return raw, json.Unmarshal(line, &raw)
}

// itemPayload reads length bytes and the newline after them, or up to the next newline when the item gives no length;
// a length past the left bytes is refused before anything is allocated for it.
func itemPayload(r *bufio.Reader, length *int, left int) ([]byte, error) {
	if length == nil {
		line, err := r.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		return bytes.TrimSuffix(line, []byte("\n")), nil
	}
	if *length < 0 || *length > left {
		return nil, fmt.Errorf("%w: an item's length %d is outside the %d bytes left", errNotAnEnvelope, *length, left)
	}
	payload := make([]byte, *length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, fmt.Errorf("%w: an item is shorter than its length", errNotAnEnvelope)
	}
	if b, err := r.ReadByte(); err == nil && b != '\n' {
		if err := r.UnreadByte(); err != nil {
			return nil, err
		}
	}
	return payload, nil
}

type rawEvent struct {
	EventID     string          `json:"event_id"`
	Level       string          `json:"level"`
	Platform    string          `json:"platform"`
	Release     string          `json:"release"`
	Environment string          `json:"environment"`
	ServerName  string          `json:"server_name"`
	Message     json.RawMessage `json:"message"`
	LogEntry    *logEntry       `json:"logentry"`
	Exception   json.RawMessage `json:"exception"`
	Tags        json.RawMessage `json:"tags"`
	Request     *struct {
		Method string `json:"method"`
		URL    string `json:"url"`
	} `json:"request"`
}

type logEntry struct {
	Formatted string `json:"formatted"`
	Message   string `json:"message"`
}

type rawException struct {
	Type       string `json:"type"`
	Value      string `json:"value"`
	Module     string `json:"module"`
	Stacktrace *struct {
		Frames []struct {
			Filename string `json:"filename"`
			Module   string `json:"module"`
			Function string `json:"function"`
			Lineno   int    `json:"lineno"`
			InApp    bool   `json:"in_app"`
		} `json:"frames"`
	} `json:"stacktrace"`
}

func parseEvent(payload []byte) (Sample, error) {
	var e rawEvent
	if err := json.Unmarshal(payload, &e); err != nil {
		return Sample{}, fmt.Errorf("%w: an event: %w", errNotAnEnvelope, err)
	}
	s := Sample{
		EventID: clip(e.EventID, 64), Level: clip(cmp.Or(e.Level, "error"), 16), Platform: clip(e.Platform, 64),
		Release: clip(e.Release, maxName), Environment: clip(e.Environment, 64), ServerName: clip(e.ServerName, maxName),
		Message: clip(eventMessage(e), maxText), Tags: eventTags(e.Tags),
	}
	if e.Request != nil {
		s.Request = strings.TrimSpace(clip(e.Request.Method, 16) + " " + withoutQuery(e.Request.URL))
	}
	excs, err := eventExceptions(e.Exception)
	if err != nil {
		return Sample{}, err
	}
	s.Exceptions = excs
	return s, nil
}

func eventMessage(e rawEvent) string {
	if e.LogEntry != nil {
		return cmp.Or(e.LogEntry.Formatted, e.LogEntry.Message)
	}
	var text string
	if json.Unmarshal(e.Message, &text) == nil {
		return text
	}
	var le logEntry
	if json.Unmarshal(e.Message, &le) == nil {
		return cmp.Or(le.Formatted, le.Message)
	}
	return ""
}

// eventExceptions reads exception as {"values": [...]} or, from older SDKs, the bare list; the newest is last.
func eventExceptions(raw json.RawMessage) ([]Exception, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var values []rawException
	var wrapped struct {
		Values []rawException `json:"values"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil {
		values = wrapped.Values
	}
	if values == nil {
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, fmt.Errorf("%w: the exception is neither a list nor values: %w", errNotAnEnvelope, err)
		}
	}
	values = values[max(0, len(values)-maxExceptions):]
	out := make([]Exception, 0, len(values))
	for _, v := range values {
		ex := Exception{Type: clip(v.Type, maxName), Value: clip(v.Value, maxText), Module: clip(v.Module, maxName)}
		if v.Stacktrace != nil {
			frames := v.Stacktrace.Frames[max(0, len(v.Stacktrace.Frames)-maxFrames):]
			for _, f := range frames {
				ex.Frames = append(ex.Frames, Frame{Filename: clip(f.Filename, maxName), Module: clip(f.Module, maxName),
					Function: clip(f.Function, maxName), Line: f.Lineno, InApp: f.InApp})
			}
		}
		out = append(out, ex)
	}
	return out, nil
}

// eventTags reads tags as an object or as a list of [key, value] pairs, the two shapes SDKs send.
func eventTags(raw json.RawMessage) []Tag {
	var out []Tag
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for k, v := range obj {
			out = append(out, Tag{Key: clip(k, maxName), Value: clip(fmt.Sprint(v), maxName)})
		}
	}
	var pairs [][2]any
	if json.Unmarshal(raw, &pairs) == nil {
		for _, p := range pairs {
			out = append(out, Tag{Key: clip(fmt.Sprint(p[0]), maxName), Value: clip(fmt.Sprint(p[1]), maxName)})
		}
	}
	slices.SortFunc(out, func(a, b Tag) int { return strings.Compare(a.Key, b.Key) })
	return out[:min(len(out), maxTags)]
}

func withoutQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return clip(u.String(), maxText)
}

// clip scrubs s and cuts it to at most n bytes on a rune boundary.
func clip(s string, n int) string {
	s = scrub(strings.TrimSpace(s))
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// scrub hides what ingested text most often leaks: a URL's userinfo and its query.
func scrub(s string) string {
	s = urlPattern.ReplaceAllStringFunc(s, func(raw string) string {
		scheme, rest, _ := strings.Cut(raw, "://")
		end := len(rest)
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			end = i
		}
		if at := strings.LastIndex(rest[:end], "@"); at >= 0 {
			rest = "[redacted]" + rest[at:]
		}
		if q := strings.Index(rest, "?"); q >= 0 {
			tail := closingBacktick.FindString(rest[q:])
			if h := strings.Index(rest[q:], "#"); h >= 0 {
				tail = rest[q+h:]
			}
			rest = rest[:q] + "?[redacted]" + tail
		}
		return scheme + "://" + rest
	})
	return s
}

// fit is the sample as stored: without its frames and tags when its JSON would pass maxSampleBytes.
func (s Sample) fit() Sample {
	b, err := json.Marshal(s)
	if err == nil && len(b) <= maxSampleBytes {
		return s
	}
	excs := make([]Exception, len(s.Exceptions))
	for i, ex := range s.Exceptions {
		excs[i] = Exception{Type: ex.Type, Value: ex.Value, Module: ex.Module}
	}
	s.Exceptions, s.Tags = excs, nil
	return s
}

// Grouping is how an event joins a group: its fingerprint, and the title and culprit a new group takes.
type Grouping struct {
	Fingerprint string
	Title       string
	Culprit     string
}

// Group is the event's grouping: an exception by its type and top frame, in-app first, without line numbers so an
// edit elsewhere in the file keeps the group, nor a bundle's content hash, so the next build does too; a message by its
// text with what varies between repeats masked.
func (s Sample) Group() Grouping {
	if n := len(s.Exceptions); n > 0 {
		ex := s.Exceptions[n-1]
		frame := topFrame(ex.Frames)
		culprit := frameName(frame)
		title := strings.TrimSuffix(oneLine(ex.Type)+": "+oneLine(ex.Value), ": ")
		return Grouping{Fingerprint: fingerprint("exception", ex.Type, frameName(withoutHash(frame))), Title: clip(cmp.Or(title, "Error"), maxTitle), Culprit: oneLine(culprit)}
	}
	const noMessage = "Event without a message"
	if s.Message != "" {
		return Grouping{Fingerprint: fingerprint("message", s.Level, maskValues(s.Message)), Title: clip(cmp.Or(oneLine(s.Message), noMessage), maxTitle)}
	}
	return Grouping{Fingerprint: fingerprint("event", s.Level), Title: noMessage}
}

// oneLine is text as a reader sees it, on one line: whoever holds a DSN writes it, and it names the group and its ticket.
// Fingerprints read the text as sent, so a group stored before a change here keeps taking its events.
func oneLine(s string) string {
	return fence.Line(s, maxText)
}

// CulpritFile is the file of the frame the group's culprit names, the newest app frame; "" for a message.
func (s Sample) CulpritFile() string {
	if n := len(s.Exceptions); n > 0 {
		return topFrame(s.Exceptions[n-1].Frames).Filename
	}
	return ""
}

func topFrame(frames []Frame) Frame {
	for _, f := range slices.Backward(frames) {
		if f.InApp {
			return f
		}
	}
	if len(frames) == 0 {
		return Frame{}
	}
	return frames[len(frames)-1]
}

func frameName(f Frame) string {
	where := cmp.Or(f.Module, f.Filename)
	if f.Function == "" {
		return where
	}
	if where == "" {
		return f.Function
	}
	return f.Function + " in " + where
}

// withoutHash is the frame without the content hash in its bundle's name, and with the file's query masked as clip masks
// a URL's; any other frame comes back as sent, so its stored group keeps taking its events.
func withoutHash(f Frame) Frame {
	m := bundlePattern.FindStringSubmatch(f.Filename)
	if m == nil {
		return f
	}
	dir, stem, ext, query := m[1], m[2], m[3], m[4]
	name := stem
	if tail := hashTailPattern.FindStringSubmatch(stem); tail != nil && isHash(tail[2]) {
		name = tail[1]
	}
	if query != "" {
		query = "?[redacted]"
	}
	f.Filename = dir + name + ext + query
	f.Module = strings.ReplaceAll(f.Module, stem, name)
	return f
}

// isHash reports whether the end of a bundle's name is a content hash. A hash that reads as words is taken for a name,
// which splits a group; the other mistake would merge two files.
func isHash(s string) bool {
	if len(s) == 8 && upperHashPattern.MatchString(s) {
		return true
	}
	if wordsPattern.MatchString(s) {
		return false
	}
	return hexHashPattern.MatchString(s) || (s != strings.ToLower(s) && !longWordPattern.MatchString(s))
}

// maskValues replaces URLs, email addresses, quoted values, uuids, hex ids and numbers, so "user 41 not found" and
// "user 42 not found" read the same; URLs and addresses go first, while they are still whole. Quoted text stays where it
// is what the message says: in a logged object, or with no word beside it.
func maskValues(text string) string {
	text = maskedURLPattern.ReplaceAllString(text, "<url>")
	text = emailPattern.ReplaceAllString(text, "<email>")
	masked := maskIDs(quotedPattern.ReplaceAllString(text, "<quoted>"))
	if objectPattern.MatchString(text) || !wordPattern.MatchString(maskPattern.ReplaceAllString(masked, "")) {
		return maskIDs(text)
	}
	return masked
}

func maskIDs(text string) string {
	text = uuidPattern.ReplaceAllString(text, "<id>")
	text = hexPattern.ReplaceAllString(text, "<hex>")
	return numberPattern.ReplaceAllString(text, "<n>")
}

func fingerprint(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
