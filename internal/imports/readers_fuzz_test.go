package imports

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/fence"
)

// Imported text is written outside this instance, so a reader's output grows with its input, never faster.
func boundedBy(t *testing.T, out string, in int) {
	t.Helper()
	if limit := 16*in + 1024; len(out) > limit {
		t.Fatalf("%d bytes of input became %d bytes of markdown, past %d", in, len(out), limit)
	}
}

// FuzzADFMarkdown: Jira's rich text converts to markdown no larger than a fixed multiple of the document.
func FuzzADFMarkdown(f *testing.F) {
	f.Add(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a` + "`" + `b","marks":[{"type":"code"},{"type":"strong"},{"type":"link","attrs":{"href":"javascript:x"}}]}]}]}`)
	f.Add(`{"content":[{"type":"bulletList","content":[{"content":[{"type":"blockquote","content":[{"type":"codeBlock","attrs":{"language":"go"},"content":[{"text":"` + "```" + `"}]}]}]}]}]}`)
	f.Add(`{"content":[{"type":"heading","attrs":{"level":99},"content":[{"type":"mention","attrs":{"text":"@alice"}},{"type":"hardBreak"}]}]}`)
	f.Fuzz(func(t *testing.T, raw string) {
		out := adfMarkdown(json.RawMessage(raw))
		boundedBy(t, out, len(raw))
	})
}

// FuzzNotionMarkdown: a Notion page's blocks convert to markdown no larger than a fixed multiple of the blocks.
func FuzzNotionMarkdown(f *testing.F) {
	f.Add(`[{"type":"paragraph","paragraph":{"rich_text":[{"plain_text":" a ","annotations":{"bold":true,"code":false}}]}},{"type":"quote","quote":{"rich_text":[{"plain_text":"q"}]},"children":[{"type":"quote","quote":{"rich_text":[{"plain_text":"r\nr"}]}}]}]`)
	f.Add(`[{"type":"table","children":[{"type":"table_row","table_row":{"cells":[[{"plain_text":"a|b"}],[]]}},{"type":"table_row","table_row":{"cells":[]}}]},{"type":"code","code":{"language":"Go","rich_text":[{"plain_text":"` + "```" + `"}]}}]`)
	f.Fuzz(func(t *testing.T, raw string) {
		var blocks []notionBlock
		if json.Unmarshal([]byte(raw), &blocks) != nil {
			return
		}
		out := testWriter().blocks(blocks)
		boundedBy(t, out, len(raw))
	})
}

// FuzzSlackExport: an uploaded export's channels, people and day files scan and import alike, every message with an
// author, whatever the files hold.
func FuzzSlackExport(f *testing.F) {
	f.Add(`[{"id":"C1","name":"general"},{"id":"C2","name":"old","is_archived":true}]`, `[{"id":"U1","profile":{"real_name":"Alice"}}]`,
		`[{"user":"U1","text":"hi <@U1> <#C2|old> <!here> <https://example.com|site> &amp;","ts":"1709280000.000100"},{"subtype":"channel_join","ts":"1"},{"text":"r","ts":"2.5","thread_ts":"1","parent_user_id":"U1","files":[{"name":"a.png","permalink":"https://example.com/a"}]}]`)
	f.Add(`[{"id":"C1","name":"general"}]`, ``, `[{"text":"x","ts":"99999999999999999.9"},{"text":"y","ts":"-62135596801"}]`)
	f.Fuzz(func(t *testing.T, channels, users, day string) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, body := range map[string]string{"channels.json": channels, "users.json": users, "general/2024-03-01.json": day} {
			if body == "" {
				continue
			}
			w, _ := zw.Create(name)      //nolint:errcheck // writing a zip in memory cannot fail
			_, _ = w.Write([]byte(body)) //nolint:errcheck // writing a zip in memory cannot fail
		}
		_ = zw.Close() //nolint:errcheck // writing a zip in memory cannot fail
		export := buf.Bytes()
		src := &SlackSource{open: func(string) (io.ReaderAt, int64, io.Closer, error) {
			return bytes.NewReader(export), int64(len(export)), io.NopCloser(nil), nil
		}}
		scan, scanErr := src.Scan(t.Context(), Job{File: "export.zip"})
		sink := &recordingSink{}
		importErr := src.Import(t.Context(), Job{File: "export.zip"}, sink)
		if (scanErr == nil) != (importErr == nil) {
			t.Fatalf("scan said %v, import said %v", scanErr, importErr)
		}
		if scanErr != nil {
			return
		}
		if scan.Messages != len(sink.messages) {
			t.Fatalf("scan counted %d messages, import posted %d", scan.Messages, len(sink.messages))
		}
		for _, m := range sink.messages {
			// The sink names a message by plainLine of its author, or Unknown, whatever a source hands it.
			if name := plainLine(m.Author); !utf8.ValidString(m.Body) || strings.ContainsFunc(name, fence.Hidden) || strings.ContainsAny(name, "\n\t") {
				t.Fatalf("message %+v has invalid text or an author that is not one plain line", m)
			}
			boundedBy(t, m.Body, len(day)+len(users))
		}
	})
}
