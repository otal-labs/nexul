package main

import (
	"bufio"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// releasedRule is what every failure below says: phones, paired computers, runners and agents run released builds
// against this server for weeks.
const releasedRule = "a released client relies on it: the API only grows, so ship the new one beside it; to retire it " +
	"on purpose, delete its line from server/cmd/testdata/released_api/ in the same pull request and name the ADR that decides it"

// releasedLines reads one snapshot file of what the newest release serves, skipping blank and # lines.
func releasedLines(t *testing.T, name string) []string {
	t.Helper()
	f, err := os.Open("testdata/released_api/" + name)
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // read-only
	var out []string
	for s := bufio.NewScanner(f); s.Scan(); {
		if line := strings.TrimSpace(s.Text()); line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	require.NotEmpty(t, out, name)
	return out
}

// TestReleasedAPI_EveryRouteStillServed fails when a route the release served is gone: every /api route from the
// router's OpenAPI document, and every other pattern (sockets, sign-in, MCP, public pages) from the source walk.
func TestReleasedAPI_EveryRouteStillServed(t *testing.T) {
	t.Parallel()
	h, _, _ := newRouter(t)
	served := map[string]bool{}
	for _, route := range allRoutes(t, h) {
		served[pathParam.ReplaceAllString(route, "{}")] = true
	}
	for _, root := range []string{".", "../../internal", "../../ee"} {
		for pattern := range handleCalls(t, root, func(string, string) bool { return true }) {
			if p, err := strconv.Unquote(pattern); err == nil {
				served[pathParam.ReplaceAllString(p, "{}")] = true
			}
		}
	}
	for _, route := range releasedLines(t, "routes.txt") {
		assert.True(t, served[route], "%s is no longer served; %s", route, releasedRule)
	}
}

// TestReleasedAPI_EveryLiveTopicStillPushed fails when a topic a released app listens for is no longer pushed.
func TestReleasedAPI_EveryLiveTopicStillPushed(t *testing.T) {
	t.Parallel()
	for _, topic := range releasedLines(t, "live_topics.txt") {
		_, ok := liveRules[topic]
		assert.True(t, ok, "live topic %s is no longer pushed; %s", topic, releasedRule)
	}
}

// TestReleasedAPI_EveryFieldStillSent fails when a JSON field of a type the HTTP API, MCP results or a socket sends is
// gone: the tickets, docs, messages, runs, stacks and computers that phones and agents read.
func TestReleasedAPI_EveryFieldStillSent(t *testing.T) {
	t.Parallel()
	sent := map[string]bool{}
	for _, v := range []any{attachments.Attachment{}, auth.User{}, automations.Automation{}, automations.Frame{}, calendar.Meeting{},
		chat.Conversation{}, chat.Message{}, deploy.Deploy{}, deploy.Stack{}, docs.Doc{}, docs.DocListItem{}, docs.Folder{},
		memories.Memory{}, pairing.Computer{}, plays.Play{}, plays.Trail{}, roles.Role{}, runner.Frame{}, runner.Runner{},
		tenancy.Member{}, tenancy.Workspace{}, tickets.Ticket{}, workspace.Category{}, workspace.Notification{},
		workspace.Project{}, workspace.Status{}, workspace.TicketType{}} {
		typ := reflect.TypeOf(v)
		for _, field := range jsonFields(typ) {
			sent[typ.String()+" "+field] = true
		}
	}
	for _, field := range releasedLines(t, "fields.txt") {
		assert.True(t, sent[field], "%s is no longer sent; %s", field, releasedRule)
	}
}

// jsonFields is the JSON names typ encodes, with an untagged embedded struct's fields flattened in as encoding/json does.
func jsonFields(typ reflect.Type) []string {
	var out []string
	for i := range typ.NumField() {
		f := typ.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		embedded := f.Type
		if embedded.Kind() == reflect.Pointer {
			embedded = embedded.Elem()
		}
		if f.Anonymous && name == "" && embedded.Kind() == reflect.Struct {
			out = append(out, jsonFields(embedded)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, name)
	}
	return out
}

// TestReleasedAPI_EveryFrameTypeStillKnown fails when the server stops knowing a frame a released runner or
// automations host sends, which it would then skip.
func TestReleasedAPI_EveryFrameTypeStillKnown(t *testing.T) {
	t.Parallel()
	for _, line := range releasedLines(t, "frames.txt") {
		peer, frameType, ok := strings.Cut(line, " ")
		require.True(t, ok, line)
		raw := []byte(`{"type":` + strconv.Quote(frameType) + `}`)
		switch peer {
		case "runner":
			_, err := runner.ParseFrame(raw)
			assert.False(t, errors.Is(err, runner.ErrUnknownFrame), "runner frame %s is unknown; %s", frameType, releasedRule)
		case "automations":
			_, err := automations.ParseFrame(raw)
			assert.False(t, err != nil && strings.Contains(err.Error(), "unknown frame type"), "automations frame %s is unknown; %s", frameType, releasedRule)
		default:
			t.Errorf("frames.txt names an unknown peer in %q", line)
		}
	}
}
