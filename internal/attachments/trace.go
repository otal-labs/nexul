package attachments

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Trace caps: a zip inflates far past its upload size and a trace is a file no member wrote, so reading is bounded in
// bytes, lines, files and parallel parses, not only in the steps kept.
const (
	maxTraceBytes  = 64 << 20
	maxTraceLines  = 500_000
	maxTraceFiles  = 32
	maxZipEntries  = 4096
	maxTraceSteps  = 200
	maxStepText    = 300
	ctxCheckLines  = 4096
	parallelParses = 2
)

// parses holds a slot per trace being read, so a burst of requests queues instead of parsing all at once.
var parses = make(chan struct{}, parallelParses)

// TraceStep is one action a Playwright trace recorded, with the error it ended in, if any.
type TraceStep struct {
	Title string `json:"title"`
	Error string `json:"error,omitempty"`
}

// Trace is the step list read from a Playwright trace zip; its text came from a test run, not from a member.
type Trace struct {
	Steps     []TraceStep `json:"steps"`
	Failed    int         `json:"failed"`
	Truncated bool        `json:"truncated,omitempty"`
	scanned   int
	decoded   int
}

type traceEvent struct {
	Type    string `json:"type"`
	CallID  string `json:"callId"`
	Title   string `json:"title"`
	APIName string `json:"apiName"`
	Class   string `json:"class"`
	Method  string `json:"method"`
	Params  struct {
		Selector string `json:"selector"`
		URL      string `json:"url"`
	} `json:"params"`
	Error *struct {
		Message string `json:"message"`
		Error   *struct {
			Message string `json:"message"`
		} `json:"error"`
	} `json:"error"`
}

// ParseTrace reads the step list from a Playwright trace zip, refusing any file that holds no trace; it waits for a
// parse slot and stops when ctx ends.
func ParseTrace(ctx context.Context, data []byte) (*Trace, error) {
	select {
	case parses <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-parses }()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a Playwright trace: the file is not a zip", apperrs.ErrInvalid)
	}
	if len(zr.File) > maxZipEntries {
		return nil, fmt.Errorf("%w: not a Playwright trace: the zip holds more than %d files", apperrs.ErrInvalid, maxZipEntries)
	}
	files := slices.DeleteFunc(slices.Clone(zr.File), func(f *zip.File) bool { return !strings.HasSuffix(f.Name, ".trace") })
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: not a Playwright trace: the zip holds no .trace file", apperrs.ErrInvalid)
	}
	slices.SortFunc(files, func(a, b *zip.File) int { return strings.Compare(a.Name, b.Name) })
	r := &traceReader{t: &Trace{Steps: []TraceStep{}}, bytes: maxTraceBytes, lines: maxTraceLines, buf: make([]byte, 0, 64<<10)}
	if len(files) > maxTraceFiles {
		files, r.t.Truncated = files[:maxTraceFiles], true
	}
	for _, f := range files {
		if r.bytes <= 0 || r.lines <= 0 {
			r.t.Truncated = true
			break
		}
		if err := r.read(ctx, f); err != nil {
			return nil, err
		}
	}
	return r.t, nil
}

// traceReader carries what is left of the byte and line budgets, and one scan buffer, across a zip's trace files.
type traceReader struct {
	t     *Trace
	bytes int64
	lines int
	buf   []byte
}

func (r *traceReader) read(ctx context.Context, f *zip.File) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: not a Playwright trace: %s cannot be opened", apperrs.ErrInvalid, f.Name)
	}
	defer func() { _ = rc.Close() }() //nolint:errcheck // a file opened only to read has nothing to flush on close
	lr := &io.LimitedReader{R: rc, N: r.bytes}
	sc := bufio.NewScanner(lr)
	sc.Buffer(r.buf, 16<<20)
	open := map[string]int{}
	for sc.Scan() {
		if r.lines <= 0 {
			r.t.Truncated = true
			break
		}
		r.lines--
		r.t.scanned++
		if r.t.scanned%ctxCheckLines == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		line := sc.Bytes()
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		r.t.decoded++
		var ev traceEvent
		if json.Unmarshal(line, &ev) != nil || ev.CallID == "" {
			continue
		}
		r.t.add(ev, open)
	}
	r.bytes = lr.N
	if sc.Err() != nil || lr.N <= 0 {
		r.t.Truncated = true
	}
	return nil
}

// add records a before event as a step and puts an after event's error on the step it closes.
func (t *Trace) add(ev traceEvent, open map[string]int) {
	if ev.Type == "after" {
		i, ok := open[ev.CallID]
		msg := ev.errorMessage()
		if !ok || msg == "" {
			return
		}
		t.Steps[i].Error = clip(msg)
		t.Failed++
		return
	}
	title := ev.title()
	if ev.Type != "before" || title == "" {
		return
	}
	if len(t.Steps) >= maxTraceSteps {
		t.Truncated = true
		return
	}
	open[ev.CallID] = len(t.Steps)
	t.Steps = append(t.Steps, TraceStep{Title: clip(title)})
}

func (ev traceEvent) title() string {
	if ev.Title != "" {
		return ev.Title
	}
	name := ev.APIName
	if name == "" && ev.Method != "" {
		name = strings.TrimPrefix(ev.Class+"."+ev.Method, ".")
	}
	if name == "" {
		return ""
	}
	return strings.TrimSpace(name + " " + ev.Params.Selector + ev.Params.URL)
}

func (ev traceEvent) errorMessage() string {
	if ev.Error == nil {
		return ""
	}
	if ev.Error.Message != "" {
		return ev.Error.Message
	}
	if ev.Error.Error != nil {
		return ev.Error.Error.Message
	}
	return ""
}

// clip keeps one line of a step's text as plain text, since a stack or a page's HTML can follow the first, and a
// direction override could make a step read as something else.
func clip(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return fence.Plain(s, maxStepText)
}

// Trace reads an attachment's Playwright trace step list; requires read on the attachment's owner.
func (s *Service) Trace(ctx context.Context, id string) (*Trace, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return ParseTrace(ctx, a.Data)
}

// TraceName names a ticket's attachment that holds a Playwright trace, for a test result that links it; a file on
// another owner, or one that is no trace, is refused.
func (s *Service) TraceName(ctx context.Context, ticketID, id string) (string, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if a.TicketID != ticketID {
		return "", fmt.Errorf("%w: trace %s is not attached to this ticket; upload it to the ticket first", apperrs.ErrInvalid, id)
	}
	if _, err := ParseTrace(ctx, a.Data); err != nil {
		return "", fmt.Errorf("%w: %s is not a Playwright trace zip", apperrs.ErrInvalid, a.Name)
	}
	return a.Name, nil
}

// RequireImages refuses the first id that is not an image attached to the ticket, for a test result that shows them as
// its screenshots, from one read of the ticket's attachments; a ticket the caller may not read refuses every id alike.
func (s *Service) RequireImages(ctx context.Context, ticketID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	as, err := s.List(ctx, Owner{TicketID: ticketID})
	if err != nil && !permissions.Refused(err) {
		return err
	}
	images := map[string]bool{}
	for _, a := range as {
		images[a.ID] = strings.HasPrefix(a.ContentType, "image/")
	}
	for _, id := range ids {
		if !images[id] {
			return fmt.Errorf("%w: screenshot %s is not an image attached to this ticket; upload it to the ticket first (attachment_create with ticket_id)", apperrs.ErrInvalid, id)
		}
	}
	return nil
}
