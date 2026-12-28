package imports

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// SourceSlack is a Slack workspace export, uploaded as the zip Slack makes; only its public channels come in.
const SourceSlack = "slack"

// SlackSource reads an uploaded Slack export one message at a time, so a large export never sits in memory.
type SlackSource struct {
	// open reads the export; tests count the bytes it hands out.
	open func(file string) (io.ReaderAt, int64, io.Closer, error)
	// maxEntries caps the files an export may hold; zero is MaxExportEntries.
	maxEntries int
}

// NewSlackSource reads exports from the files the import service keeps.
func NewSlackSource() *SlackSource {
	return &SlackSource{open: openFile}
}

func openFile(file string) (io.ReaderAt, int64, io.Closer, error) {
	f, err := os.Open(file) // #nosec G304 -- the path is the service's own upload path, built from validated ids
	if err != nil {
		return nil, 0, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close() //nolint:errcheck // the stat error is the one to report
		return nil, 0, nil, err
	}
	return f, st.Size(), f, nil
}

// Info implements Source.
func (s *SlackSource) Info() Info { return Info{Title: "Slack"} }

type slackChannel struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsArchived bool   `json:"is_archived"`
}

type slackUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
	Profile  struct {
		RealName    string `json:"real_name"`
		DisplayName string `json:"display_name"`
	} `json:"profile"`
}

type slackMessage struct {
	Subtype      string `json:"subtype"`
	User         string `json:"user"`
	Username     string `json:"username"`
	Text         string `json:"text"`
	TS           string `json:"ts"`
	ThreadTS     string `json:"thread_ts"`
	ParentUserID string `json:"parent_user_id"`
	UserProfile  struct {
		RealName string `json:"real_name"`
	} `json:"user_profile"`
	Files []struct {
		Name      string `json:"name"`
		Title     string `json:"title"`
		Permalink string `json:"permalink"`
	} `json:"files"`
}

// What reading an export may inflate to; the zip's own sizes are never trusted.
const (
	maxEntryBytes    = 256 << 20
	maxListBytes     = 32 << 20
	maxMessageBytes  = 4 << 20
	maxInflatedBytes = 32 << 30
)

// capped reads one entry of an export, failing once it inflates past the entry's cap, the room left for one message,
// or the export's total, so a small zip can never make the decoder buffer a huge value.
type capped struct {
	r io.Reader
	// inflated is the export's running total over this scan or import.
	inflated *int64
	// entry and window are what is left of the entry and of the message being decoded.
	entry, window int64
	name          string
}

func (c *capped) Read(p []byte) (int, error) {
	room := min(int64(len(p)), c.entry, c.window, maxInflatedBytes-*c.inflated)
	if room <= 0 {
		return 0, fmt.Errorf("%w: %s holds more than one import reads (%d MB a file, %d MB a message, %d GB in all)",
			apperrs.ErrInvalid, c.name, maxEntryBytes>>20, maxMessageBytes>>20, maxInflatedBytes>>30)
	}
	n, err := c.r.Read(p[:room])
	c.entry, c.window, *c.inflated = c.entry-int64(n), c.window-int64(n), *c.inflated+int64(n)
	return n, err
}

// slackExport is an open export: its public channels, each with its day files in date order, and who posted.
type slackExport struct {
	zr       *zip.Reader
	closer   io.Closer
	channels []slackChannel
	days     map[string][]*zip.File
	names    map[string]string
	inflated int64
}

func (s *SlackSource) read(job Job) (*slackExport, error) {
	if job.File == "" {
		return nil, fmt.Errorf("%w: from is the id the export's upload returned", apperrs.ErrInvalid)
	}
	ra, size, closer, err := s.open(job.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: no uploaded export %s; upload it again", apperrs.ErrInvalid, job.From)
	}
	if err != nil {
		return nil, fmt.Errorf("open the export: %w", err)
	}
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		_ = closer.Close() //nolint:errcheck // the zip error is the one to report
		return nil, fmt.Errorf("%w: the file is not a readable zip archive", apperrs.ErrInvalid)
	}
	if limit := cmp.Or(s.maxEntries, MaxExportEntries); len(zr.File) > limit {
		_ = closer.Close() //nolint:errcheck // the refusal is the one to report
		return nil, fmt.Errorf("%w: the export holds %d files, more than the %d one import reads", apperrs.ErrInvalid, len(zr.File), limit)
	}
	ex := &slackExport{zr: zr, closer: closer, days: map[string][]*zip.File{}, names: map[string]string{}}
	if err := ex.load(); err != nil {
		_ = closer.Close() //nolint:errcheck // the load error is the one to report
		return nil, err
	}
	return ex, nil
}

// load reads channels.json and users.json, and files each channel's day files under it.
func (ex *slackExport) load() error {
	if err := ex.decodeFile("channels.json", &ex.channels); err != nil {
		return err
	}
	var users []slackUser
	if err := ex.decodeFile("users.json", &users); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, u := range users {
		ex.names[u.ID] = cmp.Or(u.Profile.RealName, u.RealName, u.Profile.DisplayName, u.Name)
	}
	byName := map[string]bool{}
	for _, c := range ex.channels {
		byName[c.Name] = true
	}
	for _, f := range ex.zr.File {
		dir, file := path.Split(f.Name)
		dir = strings.TrimSuffix(dir, "/")
		if byName[dir] && strings.HasSuffix(file, ".json") {
			ex.days[dir] = append(ex.days[dir], f)
		}
	}
	for _, files := range ex.days {
		slices.SortFunc(files, func(a, b *zip.File) int { return strings.Compare(a.Name, b.Name) })
	}
	slices.SortFunc(ex.channels, func(a, b slackChannel) int { return strings.Compare(a.Name, b.Name) })
	return nil
}

func (ex *slackExport) decodeFile(name string, into any) error {
	f, err := ex.zr.Open(name)
	if errors.Is(err, os.ErrNotExist) && name == "channels.json" {
		return fmt.Errorf("%w: the archive has no channels.json; upload the zip Slack's export made", apperrs.ErrInvalid)
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // an entry opened only to read has nothing to flush on close
	r := &capped{r: f, inflated: &ex.inflated, entry: maxListBytes, window: maxListBytes, name: name}
	if err := json.NewDecoder(r).Decode(into); err != nil {
		return cmp.Or(invalid(err), fmt.Errorf("%w: %s is not what a Slack export holds", apperrs.ErrInvalid, name))
	}
	return nil
}

// invalid is err when it already says why the export is refused, else nil.
func invalid(err error) error {
	if errors.Is(err, apperrs.ErrInvalid) {
		return err
	}
	return nil
}

// each hands every postable message of one day file to fn in order, decoding one at a time.
func (ex *slackExport) each(f *zip.File, fn func(slackMessage) error) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: %s cannot be read", apperrs.ErrInvalid, f.Name)
	}
	defer func() { _ = rc.Close() }() //nolint:errcheck // an entry opened only to read has nothing to flush on close
	r := &capped{r: rc, inflated: &ex.inflated, entry: maxEntryBytes, window: maxMessageBytes, name: f.Name}
	dec := json.NewDecoder(r)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return cmp.Or(invalid(err), fmt.Errorf("%w: %s is not a list of messages", apperrs.ErrInvalid, f.Name))
	}
	for r.window = maxMessageBytes; dec.More(); r.window = maxMessageBytes {
		var m slackMessage
		if err := dec.Decode(&m); err != nil {
			return cmp.Or(invalid(err), fmt.Errorf("%w: %s holds a message that cannot be read", apperrs.ErrInvalid, f.Name))
		}
		if !postable(m) {
			continue
		}
		if err := fn(m); err != nil {
			return err
		}
	}
	return nil
}

// postable leaves out join and leave notices and anything with nothing to show.
func postable(m slackMessage) bool {
	if m.TS == "" || m.Subtype == "channel_join" || m.Subtype == "channel_leave" {
		return false
	}
	return strings.TrimSpace(m.Text) != "" || len(m.Files) > 0
}

// Scan implements Source.
func (s *SlackSource) Scan(ctx context.Context, job Job) (Scan, error) {
	ex, err := s.read(job)
	if err != nil {
		return Scan{}, err
	}
	defer func() { _ = ex.closer.Close() }() //nolint:errcheck // an export opened only to read has nothing to flush on close
	found := Scan{From: job.From}
	authors := map[string]bool{}
	for _, c := range ex.channels {
		if c.IsArchived {
			found.Archived++
			continue
		}
		found.Channels++
		for _, f := range ex.days[c.Name] {
			err := ex.each(f, func(m slackMessage) error {
				found.Messages++
				authors[cmp.Or(m.User, m.Username)] = true
				if found.Messages > MaxMessages {
					return errTooMany
				}
				return ctx.Err()
			})
			if errors.Is(err, errTooMany) {
				return found, nil
			}
			if err != nil {
				return Scan{}, err
			}
		}
	}
	found.Authors = len(authors)
	return found, nil
}

// errTooMany stops a scan once it has counted past what one import takes.
var errTooMany = errors.New("over the message limit")

// Import implements Source: channel by channel, day by day, checkpointing after each day file.
func (s *SlackSource) Import(ctx context.Context, job Job, sink Sink) error {
	ex, err := s.read(job)
	if err != nil {
		return err
	}
	defer func() { _ = ex.closer.Close() }() //nolint:errcheck // an export opened only to read has nothing to flush on close
	passed := job.Cursor == ""
	for _, c := range ex.channels {
		if c.IsArchived {
			continue
		}
		for _, f := range ex.days[c.Name] {
			if !passed {
				passed = f.Name == job.Cursor
				continue
			}
			err := ex.each(f, func(m slackMessage) error {
				return sink.Message(ctx, Message{
					SourceID: c.ID + "/" + m.TS, Channel: c.ID, ChannelName: c.Name, Author: ex.author(m),
					Body: ex.body(m), At: slackTime(m.TS),
				})
			})
			if err != nil {
				return err
			}
			if err := sink.Checkpoint(ctx, f.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (ex *slackExport) author(m slackMessage) string {
	return cmp.Or(ex.names[m.User], m.UserProfile.RealName, m.Username, m.User, "Unknown")
}

// body is the message as markdown: a reply says whose thread it answers, and files stay links to Slack.
func (ex *slackExport) body(m slackMessage) string {
	var b strings.Builder
	if m.ThreadTS != "" && m.ThreadTS != m.TS {
		fmt.Fprintf(&b, "> Reply in a thread started by %s\n\n", cmp.Or(ex.names[m.ParentUserID], "someone"))
	}
	b.WriteString(ex.text(m.Text))
	for _, f := range m.Files {
		name := cmp.Or(f.Title, f.Name, "file")
		if f.Permalink == "" {
			fmt.Fprintf(&b, "\n\nFile: %s", name)
			continue
		}
		fmt.Fprintf(&b, "\n\nFile: [%s](%s)", name, f.Permalink)
	}
	return strings.TrimSpace(b.String())
}

// slackMarkup is Slack's <...> markup: a person, a channel, a broadcast, or a link with an optional label.
var slackMarkup = regexp.MustCompile(`<([^<>|]+)(?:\|([^<>]*))?>`)

// slackBold is Slack's *bold*, which markdown reads as italics, or code, whose asterisks are its own.
var slackBold = regexp.MustCompile("(?s:```.*?```)|`[^`\n]*`|\\B\\*([^\\s*](?:[^*\n]*[^\\s*])?)\\*\\B")

// text turns Slack markup into plain markdown; a person stays a name, never a mention of anyone here.
func (ex *slackExport) text(s string) string {
	s = slackBold.ReplaceAllStringFunc(s, func(part string) string {
		if part[0] == '*' {
			return "*" + part + "*"
		}
		return part
	})
	s = slackMarkup.ReplaceAllStringFunc(s, func(tag string) string {
		parts := slackMarkup.FindStringSubmatch(tag)
		target, label := parts[1], parts[2]
		switch {
		case strings.HasPrefix(target, "@"):
			return "@" + cmp.Or(ex.names[target[1:]], label, target[1:])
		case strings.HasPrefix(target, "#"):
			return "#" + cmp.Or(label, target[1:])
		case strings.HasPrefix(target, "!"):
			return cmp.Or(label, strings.TrimPrefix(target, "!"))
		case label != "":
			return "[" + label + "](" + target + ")"
		}
		return target
	})
	return html.UnescapeString(s)
}

// slackTime reads a Slack ts, seconds and microseconds since the epoch, as a time; zero when it cannot.
func slackTime(ts string) time.Time {
	sec, frac, _ := strings.Cut(ts, ".")
	s, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		return time.Time{}
	}
	us, _ := strconv.ParseInt((frac + "000000")[:6], 10, 64) //nolint:errcheck // the fraction was cut to six digits; one that is not a number reads as whole seconds
	return time.Unix(s, us*1000).UTC()
}
