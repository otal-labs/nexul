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
)

// Trace caps: a zip inflates far past its upload size, so reading stops at maxTraceBytes and the list at maxTraceSteps.
const (
	maxTraceBytes = 64 << 20
	maxTraceSteps = 200
	maxStepText   = 300
)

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

// ParseTrace reads the step list from a Playwright trace zip, refusing any file that holds no trace.
func ParseTrace(data []byte) (*Trace, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a Playwright trace: the file is not a zip", apperrs.ErrInvalid)
	}
	files := slices.DeleteFunc(slices.Clone(zr.File), func(f *zip.File) bool { return !strings.HasSuffix(f.Name, ".trace") })
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: not a Playwright trace: the zip holds no .trace file", apperrs.ErrInvalid)
	}
	slices.SortFunc(files, func(a, b *zip.File) int { return strings.Compare(a.Name, b.Name) })
	t := &Trace{Steps: []TraceStep{}}
	budget := int64(maxTraceBytes)
	for _, f := range files {
		if err := t.read(f, &budget); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (t *Trace) read(f *zip.File, budget *int64) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("%w: not a Playwright trace: %s cannot be opened", apperrs.ErrInvalid, f.Name)
	}
	defer func() { _ = rc.Close() }()
	lr := &io.LimitedReader{R: rc, N: *budget}
	sc := bufio.NewScanner(lr)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	open := map[string]int{}
	for sc.Scan() {
		var ev traceEvent
		if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.CallID == "" {
			continue
		}
		t.add(ev, open)
	}
	*budget = lr.N
	if lr.N <= 0 {
		t.Truncated = true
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

// clip keeps one line of a step's text, since a stack or a page's HTML can follow the first.
func clip(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) <= maxStepText {
		return s
	}
	return strings.ToValidUTF8(s[:maxStepText], "") + "…"
}

// Trace reads an attachment's Playwright trace step list; requires read on the attachment's owner.
func (s *Service) Trace(ctx context.Context, id string) (*Trace, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return ParseTrace(a.Data)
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
	if _, err := ParseTrace(a.Data); err != nil {
		return "", fmt.Errorf("%w: %s is not a Playwright trace zip", apperrs.ErrInvalid, a.Name)
	}
	return a.Name, nil
}
