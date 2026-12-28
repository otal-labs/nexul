package mail

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/textproto"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/encoding/htmlindex"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Bounds on one received mail; a mail past them is refused or cut, never stored whole.
const (
	MaxInbound     = 10 << 20
	MaxText        = 64 << 10
	MaxAttachments = 10
	maxParts       = 64
	maxDepth       = 4
	maxSubject     = 200
)

// ErrTooLarge is a mail over MaxInbound, refused unread past the cap.
var ErrTooLarge = fmt.Errorf("%w: the mail is over %d MB", apperrs.ErrInvalid, MaxInbound>>20)

// Inbound is one received mail as Nexul reads it. Nothing in it is trusted: From is what the mail claims.
type Inbound struct {
	// MessageID is the Message-ID without angle brackets, or a hash of the mail when it has none.
	MessageID string
	// From is the bare address the From header names, lowercased, unverified.
	From string
	// FromHeader is the From header as written, on one line, for showing the mail as it arrived.
	FromHeader string
	Subject    string
	Date       time.Time
	// Text is the plain text part, or the HTML part reduced to text when there is no plain one.
	Text string
	// TextCut says Text was longer than MaxText and was cut there.
	TextCut     bool
	Attachments []Attachment
	// Dropped counts the attachments past MaxAttachments.
	Dropped int
	// Automatic says why a machine sent the mail, such as an auto-reply or a bounce, read from its headers; "" for a person's.
	Automatic string
	// Feed says every machine marker it carries is a list's, a bulk sender's or auto-generated mail's, never an
	// auto-reply's or a bounce's: a channel takes such mail, a ticket address does not (ADR 0278).
	Feed bool
	// UnknownCharset names a text part's charset nothing here can decode, its bytes kept with "�" for the rest.
	UnknownCharset string
}

// Attachment is one file a received mail carried.
type Attachment struct {
	Name string
	Data []byte
}

// ParseInbound reads a raw RFC 5322 mail with the standard library, reducing HTML to text and keeping at most
// MaxAttachments files.
func ParseInbound(raw []byte) (Inbound, error) {
	if len(raw) > MaxInbound {
		return Inbound{}, ErrTooLarge
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return Inbound{}, fmt.Errorf("%w: not a mail: %w", apperrs.ErrInvalid, err)
	}
	in := Inbound{
		MessageID:  strings.Trim(strings.TrimSpace(msg.Header.Get("Message-Id")), "<>"),
		FromHeader: oneLine(decodeWords(msg.Header.Get("From")), 320),
		Subject:    oneLine(decodeWords(msg.Header.Get("Subject")), maxSubject),
	}
	if in.MessageID == "" || len(in.MessageID) > 255 {
		sum := sha256.Sum256(raw)
		in.MessageID = "sha256." + hex.EncodeToString(sum[:])
	}
	if from, err := msg.Header.AddressList("From"); err == nil && len(from) > 0 {
		in.From = strings.ToLower(from[0].Address)
	}
	if date, err := msg.Header.Date(); err == nil {
		in.Date = date.UTC()
	}
	in.Automatic, in.Feed = automatic(msg.Header, in.From)
	w := walker{in: &in}
	if err := w.walk(textproto.MIMEHeader(msg.Header), msg.Body, 0); err != nil {
		return Inbound{}, err
	}
	in.Text = w.plain
	if strings.TrimSpace(in.Text) == "" {
		in.Text = htmlText(w.html)
	}
	in.Text = strings.TrimSpace(strings.ReplaceAll(in.Text, "\r\n", "\n"))
	if len(in.Text) > MaxText {
		in.Text, in.TextCut = strings.ToValidUTF8(in.Text[:MaxText], ""), true
	}
	return in, nil
}

// automatic reads the headers auto-responders, mailing lists and mail servers mark their mail with (RFC 3834, RFC 2919,
// RFC 3464); a mail answered or filed from them is how two systems start mailing each other in a loop. Any marker drops
// it from a ticket address; feed says the markers are only a list's, a bulk sender's or auto-generated mail's.
func automatic(h netmail.Header, from string) (reason string, feed bool) {
	if reason = replyOrBounce(h, from); reason != "" {
		return reason, false
	}
	reason = feedMarker(h)
	return reason, reason != ""
}

// replyOrBounce is an auto-reply's, a loop's or a bounce's marker, which nothing ever takes.
func replyOrBounce(h netmail.Header, from string) string {
	for _, v := range h["Auto-Submitted"] {
		v, _, _ = strings.Cut(v, "(")
		if v = strings.ToLower(strings.TrimSpace(v)); v != "no" && v != "auto-generated" {
			return "it is an automatic reply or notice"
		}
	}
	for _, key := range []string{"X-Autoreply", "X-Autorespond", "X-Loop"} {
		if _, ok := h[key]; ok {
			return "it is an automatic reply or notice"
		}
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "auto_reply", "auto-reply":
		return "it is an automatic reply or notice"
	}
	local, _, _ := strings.Cut(from, "@")
	local, _, _ = strings.Cut(local, "+")
	// Read as text, since a report with a malformed parameter is still a report.
	report := strings.HasPrefix(strings.ToLower(strings.TrimSpace(h.Get("Content-Type"))), "multipart/report")
	if local == "mailer-daemon" || local == "postmaster" || strings.TrimSpace(h.Get("Return-Path")) == "<>" || report {
		return "it is a bounce or delivery report"
	}
	return ""
}

// feedMarker is a list's, a bulk sender's or auto-generated mail's marker: a newsletter or an alert.
func feedMarker(h netmail.Header) string {
	for _, v := range h["Auto-Submitted"] {
		v, _, _ = strings.Cut(v, "(")
		if strings.EqualFold(strings.TrimSpace(v), "auto-generated") {
			return "it is an automatic reply or notice"
		}
	}
	for _, key := range []string{"X-Auto-Response-Suppress", "X-Autogenerated"} {
		if _, ok := h[key]; ok {
			return "it is an automatic reply or notice"
		}
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Precedence"))) {
	case "bulk", "junk", "list":
		return "it is bulk or list mail"
	}
	if h.Get("List-Id") != "" {
		return "it is bulk or list mail"
	}
	return ""
}

// walker collects a mail's first plain and HTML text and its files, part by part.
type walker struct {
	in    *Inbound
	plain string
	html  string
	parts int
}

func (w *walker) walk(header textproto.MIMEHeader, body io.Reader, depth int) error {
	w.parts++
	if w.parts > maxParts {
		return nil
	}
	mediaType, params, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil {
		mediaType, params = "text/plain", map[string]string{}
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		return w.multipart(body, params["boundary"], depth)
	}
	data, err := io.ReadAll(decoded(header.Get("Content-Transfer-Encoding"), body))
	if err != nil {
		return fmt.Errorf("%w: a part of the mail does not decode: %w", apperrs.ErrInvalid, err)
	}
	disposition, dparams, err := mime.ParseMediaType(header.Get("Content-Disposition"))
	if err != nil {
		disposition = ""
	}
	name := decodeWords(dparams["filename"])
	if name == "" {
		name = decodeWords(params["name"])
	}
	switch {
	case name != "" || disposition == "attachment":
		w.attach(name, data)
	case mediaType == "text/plain" && w.plain == "":
		w.plain = w.text(data, params["charset"])
	case mediaType == "text/html" && w.html == "":
		w.html = w.text(data, params["charset"])
	}
	return nil
}

func (w *walker) multipart(body io.Reader, boundary string, depth int) error {
	if depth >= maxDepth || boundary == "" {
		return nil
	}
	mr := multipart.NewReader(body, boundary)
	for {
		part, err := mr.NextRawPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: a multipart mail does not parse: %w", apperrs.ErrInvalid, err)
		}
		if err := w.walk(part.Header, part, depth+1); err != nil {
			return err
		}
	}
}

func (w *walker) attach(name string, data []byte) {
	if len(data) == 0 {
		return
	}
	if len(w.in.Attachments) >= MaxAttachments {
		w.in.Dropped++
		return
	}
	// Cleaned first: a name of only spaces or hidden characters is empty once cleaned.
	if name = oneLine(name, 255); name == "" {
		name = "attachment"
	}
	w.in.Attachments = append(w.in.Attachments, Attachment{Name: name, Data: data})
}

func decoded(encoding string, body io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		return quotedprintable.NewReader(body)
	}
	return body
}

// text reads data in its declared charset, marking one nothing here decodes.
func (w *walker) text(data []byte, charset string) string {
	out, ok := utf8(data, charset)
	if !ok {
		w.in.UnknownCharset = charset
	}
	return out
}

// utf8 reads data in its declared charset by its WHATWG label; a charset no label names keeps the bytes that are UTF-8
// and replaces the rest, and says so.
func utf8(data []byte, charset string) (string, bool) {
	charset = strings.ToLower(strings.TrimSpace(charset))
	if charset == "" || charset == "utf-8" || charset == "us-ascii" {
		return strings.ToValidUTF8(string(data), "�"), true
	}
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return strings.ToValidUTF8(string(data), "�"), false
	}
	out, err := enc.NewDecoder().Bytes(data)
	if err != nil {
		return strings.ToValidUTF8(string(data), "�"), false
	}
	return strings.ToValidUTF8(string(out), "�"), true
}

// wordDecoder decodes RFC 2047 words in any charset a WHATWG label names, so a subject reads as written.
var wordDecoder = &mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(input), nil
}}

// decodeWords decodes RFC 2047 encoded words, keeping the raw text when a charset is unknown.
func decodeWords(s string) string {
	out, err := wordDecoder.DecodeHeader(s)
	if err != nil {
		return strings.ToValidUTF8(s, "�")
	}
	return out
}

// oneLine drops control characters, so a value can never start a new line, and format characters (direction overrides,
// zero-width spaces), so a subject or a file's name reads as what it is, and cuts it to limit runes.
func oneLine(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > limit {
		return strings.TrimRight(string(r[:limit]), " ")
	}
	return s
}

// blockTags start a new line when reducing HTML to text.
var blockTags = map[string]bool{
	"br": true, "p": true, "div": true, "li": true, "tr": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "blockquote": true, "pre": true, "table": true, "ul": true, "ol": true, "hr": true,
}

// hiddenTags hold no readable text. A head is not one: its end tag may be left out, and what it holds is hidden by itself.
var hiddenTags = map[string]bool{"script": true, "style": true, "title": true}

// htmlText keeps the text of an HTML part and drops every tag; the result is shown as plain text, so a tag that
// slips through is harmless.
func htmlText(s string) string {
	var b strings.Builder
	hidden := ""
	for s != "" {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			lt = len(s)
		}
		if hidden == "" {
			b.WriteString(strings.Join(strings.Fields(html.UnescapeString(s[:lt])), " ") + " ")
		}
		s = s[lt:]
		// A "<" in a script or a style starts no tag, so only its own end tag is looked for.
		if hidden != "" && s != "" && !hasPrefixFold(s, "</"+hidden) {
			s = s[1:]
			continue
		}
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s, "-->")
			if end < 0 {
				break
			}
			s = s[end+3:]
			continue
		}
		gt := strings.IndexByte(s, '>')
		if gt < 0 {
			break
		}
		tag := strings.ToLower(s[1:gt])
		s = s[gt+1:]
		hidden = afterTag(&b, tag, hidden)
	}
	return tidyLines(b.String())
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// afterTag starts a line at a block tag and tracks which hidden element the text is inside, if any.
func afterTag(b *strings.Builder, tag, hidden string) string {
	closing := strings.HasPrefix(tag, "/")
	name := strings.FieldsFunc(strings.TrimPrefix(tag, "/"), func(r rune) bool { return r == ' ' || r == '/' || r == '\t' || r == '\n' })
	if len(name) == 0 {
		return hidden
	}
	if hidden != "" {
		if closing && name[0] == hidden {
			return ""
		}
		return hidden
	}
	if !closing && hiddenTags[name[0]] {
		return name[0]
	}
	if blockTags[name[0]] {
		b.WriteString("\n")
	}
	return ""
}

// tidyLines trims each line and keeps at most one blank line in a row.
func tidyLines(text string) string {
	var lines []string
	blank := 0
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			blank++
		}
		if line != "" {
			blank = 0
		}
		if blank < 2 {
			lines = append(lines, line)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
