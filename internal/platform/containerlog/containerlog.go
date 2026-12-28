// Package containerlog serves container logs read live from Docker through a runner (ADR 0091): a snapshot of the
// last lines over HTTP, or a live tail over a WebSocket per viewer.
package containerlog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
)

// DefaultTail is how many lines a read starts from when the caller names none.
const DefaultTail = 200

const (
	// agentLineChars cuts a longer line an agent reads, so one runaway line never floods its context.
	agentLineChars  = 2000
	snapshotTimeout = 30 * time.Second
	// writeTimeout drops a viewer whose socket has not taken one message in this long.
	writeTimeout = 10 * time.Second
)

const (
	mask       = "••••"
	maskMinLen = 6
)

// LineMaxBytes is what a runner sends of one line, ending a longer one in cutMark.
const (
	LineMaxBytes = 8 << 10
	cutMark      = "…"
)

// Line is one line a container printed, with its timestamp and stream.
type Line struct {
	TS     string `json:"ts"`
	Stream string `json:"stream"`
	Line   string `json:"line"`
}

// Feed is one open stream: Next returns the lines since the last call, io.EOF once it ended; Close stops it.
type Feed interface {
	Next(ctx context.Context) ([]Line, error)
	Close()
}

// Open starts a stream from the last tail lines; follow keeps it open for new ones.
type Open func(ctx context.Context, tail int, follow bool) (Feed, error)

// Lines is the body of the snapshot route and of every live socket message.
type Lines struct {
	Lines []Line `json:"lines"`
}

// Snapshot reads the last tail lines without following them; what names the container in an error.
func Snapshot(ctx context.Context, open Open, tail int, what string) ([]Line, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	feed, err := open(ctx, tail, false)
	if err != nil {
		return nil, err
	}
	defer feed.Close()
	out := []Line{}
	for {
		lines, err := feed.Next(ctx)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: the runner did not send the logs of %s in time", apperrs.ErrRetryable, what)
		}
		if err != nil {
			return nil, fmt.Errorf("logs of %s: %w", what, err)
		}
		out = append(out, lines...)
	}
}

// Mask hides env values in what a container prints.
type Mask struct {
	*strings.Replacer
	values []string
}

// EnvMask masks env values of six or more characters, longest first so one holding another goes whole (ADR 0091), and
// each line of a value of several, since output is read line by line.
func EnvMask(env map[string]string) *Mask {
	var values []string
	for _, v := range env {
		values = append(values, v)
		if strings.Contains(v, "\n") {
			for line := range strings.SplitSeq(v, "\n") {
				values = append(values, strings.TrimSpace(line))
			}
		}
	}
	values = slices.DeleteFunc(values, func(v string) bool { return utf8.RuneCountInString(v) < maskMinLen })
	slices.SortFunc(values, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(values))
	for _, v := range values {
		pairs = append(pairs, v, mask)
	}
	return &Mask{Replacer: strings.NewReplacer(pairs...), values: values}
}

// Line hides the values in one line as a runner sent it, the start of one that the runner's own cut left at its end included.
func (m *Mask) Line(line string) string {
	kept, cut := strings.CutSuffix(line, cutMark)
	if !cut || len(kept) <= LineMaxBytes-utf8.UTFMax {
		return m.Replace(line)
	}
	left := 0
	for _, v := range m.values {
		for n := len(v); n > left; n-- {
			if strings.HasSuffix(kept, v[:n]) {
				left = n
			}
		}
	}
	if left > 0 {
		kept = kept[:len(kept)-left] + mask
	}
	return m.Replace(kept) + cutMark
}

// CutForAgent cuts every line past agentLineChars, in place.
func CutForAgent(lines []Line) {
	for i := range lines {
		if utf8.RuneCountInString(lines[i].Line) > agentLineChars {
			lines[i].Line = string([]rune(lines[i].Line)[:agentLineChars]) + "…"
		}
	}
}

// Tail reads ?tail=, defaulting to DefaultTail; the runner caps it.
func Tail(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("tail")
	if raw == "" {
		return DefaultTail, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: tail must be a whole number of lines", apperrs.ErrInvalid)
	}
	return n, nil
}

// ServeSnapshot answers the snapshot route with the last ?tail= lines.
func ServeSnapshot(w http.ResponseWriter, r *http.Request, open Open, what string) {
	tail, err := Tail(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	lines, err := Snapshot(r.Context(), open, tail, what)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, Lines{Lines: lines})
}

// ServeSocket serves one viewer's live tail for as long as may lets them read it; a refusal answers before the upgrade,
// and closing the socket stops the stream on the runner.
func ServeSocket(w http.ResponseWriter, r *http.Request, may opensocket.Check, open Open) {
	tail, err := Tail(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	feed, err := open(r.Context(), tail, true)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	defer feed.Close()
	conn, err := opensocket.Accept(w, r, may)
	if err != nil {
		return
	}
	ctx := conn.CloseRead(r.Context())
	for {
		lines, err := feed.Next(ctx)
		if err != nil {
			closeSocket(conn, err)
			return
		}
		data, err := jsonx.Marshal(Lines{Lines: lines})
		if err != nil {
			closeSocket(conn, err)
			return
		}
		if err := conn.WriteWithin(ctx, writeTimeout, websocket.MessageText, data); err != nil {
			_ = conn.CloseNow() //nolint:errcheck // the viewer is gone or stuck; nothing is left to tell it
			return
		}
	}
}

// closeSocket tells the viewer why its stream ended; Close cuts the reason to what a close frame holds, between letters.
func closeSocket(conn *opensocket.Conn, err error) {
	if errors.Is(err, io.EOF) {
		_ = conn.Close(websocket.StatusNormalClosure, "the stream ended") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}
	if errors.Is(err, context.Canceled) {
		_ = conn.CloseNow() //nolint:errcheck // the viewer closed first
		return
	}
	_ = conn.Close(websocket.StatusTryAgainLater, err.Error()) //nolint:errcheck // the close frame is a courtesy; the connection ends either way
}
