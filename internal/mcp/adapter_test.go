package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/attachments"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

const testInstanceURL = "https://nexul.example"

type whoamiIn struct {
	Fail string  `json:"fail,omitempty" jsonschema:"invalid, internal, or empty."`
	Note *string `json:"note,omitempty" jsonschema:"Ignored; a pointer, so its full schema also allows null."`
}

func fakeServer() server {
	return server{
		tools: []mcptool.Tool{
			mcptool.New("thing_get", "Get thing", "Returns the caller's id. Fails on request. Used by the adapter tests.",
				mcptool.Hints{ReadOnly: true, Local: true},
				func(ctx context.Context, in whoamiIn) (any, error) {
					switch in.Fail {
					case "invalid":
						return nil, fmt.Errorf("%w: status_id is not a status of project REF; project_get lists them", apperrs.ErrInvalid)
					case "internal":
						return nil, errors.New("sqlite: disk I/O error at /data/nexul.db")
					}
					a, _ := identity.ActorFromCtx(ctx)
					return map[string]string{"actor": a.ID}, nil
				}),
			mcptool.New("thing_explode", "Explode thing", "Panics. Used by the adapter tests. Never returns.",
				mcptool.Hints{ReadOnly: true, Local: true},
				func(context.Context, struct{}) (any, error) {
					panic("tool bug")
				}),
			mcptool.New("thing_delete", "Delete thing", "Deletes a thing. Used by the adapter tests. Always succeeds.",
				mcptool.Hints{Idempotent: true},
				func(context.Context, struct{}) (any, error) { return mcptool.Gone("t-1"), nil }),
		},
		resources: []resource{{
			uri: "things://{id}", name: "thing", title: "Thing", mimeType: "text/plain",
			description: "A thing, for the adapter tests.",
			read: func(_ context.Context, id string) (string, error) {
				if id != "t-1" {
					return "", apperrs.ErrNotFound
				}
				return "thing one", nil
			},
		}},
		prompts:      workflowPrompts(),
		instructions: instructions,
	}
}

// asCaller stands in for RequireAuth + withIdentity: every request acts as user-1.
func asCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: "user-1"})))
	})
}

func newTestEndpoint(t *testing.T) *httptest.Server {
	t.Helper()
	h := fakeServer().handler(func(context.Context) (string, error) { return testInstanceURL, nil })
	srv := httptest.NewServer(asCaller(h))
	t.Cleanup(srv.Close)
	return srv
}

func connect(t *testing.T, url, revision string) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{Endpoint: url, DisableStandaloneSSE: true},
		&sdk.ClientSessionOptions{ProtocolVersion: revision})
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	return session
}

func textOf(t *testing.T, res *sdk.CallToolResult) string {
	t.Helper()
	require.Len(t, res.Content, 1)
	text, ok := res.Content[0].(*sdk.TextContent)
	require.True(t, ok)
	return text.Text
}

// Both eras must see the same surface: the modern stateless revision and the legacy handshake.
var revisions = []string{"2026-07-28", "2025-11-25"}

func TestAdapter_ToolFailuresAreResultsTheModelCanRead(t *testing.T) {
	for _, rev := range revisions {
		t.Run(rev, func(t *testing.T) {
			session := connect(t, newTestEndpoint(t).URL+"/mcp", rev)
			tests := []struct {
				name     string
				args     map[string]any
				contains string
				hides    string
			}{
				{"a domain error passes its message", map[string]any{"fail": "invalid"}, "project_get lists them", ""},
				{"an internal error is hidden behind a trace id", map[string]any{"fail": "internal"}, "internal error (trace ", "sqlite"},
				{"an argument the schema rejects", map[string]any{"fail": 7}, "invalid", ""},
				{"an unknown argument", map[string]any{"user_id": "u2"}, "invalid", ""},
			}
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: tt.args})
					require.NoError(t, err, "a tool failure is a result, not a protocol error")
					assert.True(t, res.IsError)
					text := textOf(t, res)
					assert.Contains(t, text, tt.contains)
					if tt.hides != "" {
						assert.NotContains(t, text, tt.hides)
					}
				})
			}
		})
	}
}

func TestAdapter_APanickingToolFailsAloneAndTheServerKeepsServing(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_explode", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Contains(t, textOf(t, res), "internal error (trace ")

	res, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.False(t, res.IsError)
}

func TestAdapter_ToolsRunAsTheCaller(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	assert.JSONEq(t, `{"actor":"user-1"}`, textOf(t, res))
}

func TestAdapter_ToolsCarryTitlesAndHints(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	res, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	byName := map[string]*sdk.Tool{}
	for _, tool := range res.Tools {
		byName[tool.Name] = tool
	}
	get, del := byName["thing_get"], byName["thing_delete"]
	require.NotNil(t, get)
	require.NotNil(t, del)
	assert.Equal(t, "Get thing", get.Title)
	assert.True(t, get.Annotations.ReadOnlyHint)
	assert.False(t, *get.Annotations.DestructiveHint, "a read is never destructive")
	assert.True(t, get.Annotations.IdempotentHint, "a read is safe to repeat")
	assert.False(t, *get.Annotations.OpenWorldHint, "a Local tool stays in Nexul's database")
	assert.False(t, del.Annotations.ReadOnlyHint)
	assert.True(t, *del.Annotations.DestructiveHint, "the zero Hints are the conservative default")
	assert.True(t, del.Annotations.IdempotentHint)
	assert.Equal(t, "private", res.CacheScope)
	assert.Positive(t, res.TTLMs)
}

func TestAdapter_AdvertisesACompactSchemaAndValidatesTheFullOne(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	res, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	i := slices.IndexFunc(res.Tools, func(tool *sdk.Tool) bool { return tool.Name == "thing_get" })
	require.GreaterOrEqual(t, i, 0)
	wire, err := json.Marshal(res.Tools[i].InputSchema)
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"object","properties":{
		"fail":{"type":"string","description":"invalid, internal, or empty."},
		"note":{"type":"string","description":"Ignored; a pointer, so its full schema also allows null."}}}`, string(wire))

	call, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: map[string]any{"note": nil}})
	require.NoError(t, err)
	assert.False(t, call.IsError, "the full schema still accepts what the compact one leaves out")
	call, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: map[string]any{"user_id": "u2"}})
	require.NoError(t, err)
	assert.True(t, call.IsError, "an unknown key is still refused")
}

func TestAdapter_AdvertisesOnlyWhatItImplements(t *testing.T) {
	for _, rev := range revisions {
		t.Run(rev, func(t *testing.T) {
			session := connect(t, newTestEndpoint(t).URL+"/mcp", rev)
			init := session.InitializeResult()
			require.NotNil(t, init)
			caps := init.Capabilities
			require.NotNil(t, caps.Tools)
			assert.False(t, caps.Tools.ListChanged)
			wire, err := json.Marshal(caps)
			require.NoError(t, err)
			assert.NotContains(t, string(wire), `"logging"`, "logging is deprecated and not implemented")
			assert.Nil(t, caps.Completions)
			assert.Equal(t, instructions, init.Instructions)
		})
	}
}

func TestAdapter_Resources(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])

	res, err := session.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "things://t-1"})
	require.NoError(t, err)
	require.Len(t, res.Contents, 1)
	assert.Equal(t, "thing one", res.Contents[0].Text)
	assert.Equal(t, 0, res.TTLMs, "live content is never cached")
	assert.Equal(t, "private", res.CacheScope)

	_, err = session.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "things://missing"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Resource not found")

	templates, err := session.ListResourceTemplates(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, templates.ResourceTemplates, 1)
	assert.Equal(t, "things://{id}", templates.ResourceTemplates[0].URITemplate)
}

func TestAdapter_PromptsEnforceRequiredArguments(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	_, err := session.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "create_ticket_from_doc"})
	require.Error(t, err)

	res, err := session.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "create_ticket_from_doc", Arguments: map[string]string{"doc_id": "d-1"}})
	require.NoError(t, err)
	require.Len(t, res.Messages, 1)
	text, ok := res.Messages[0].Content.(*sdk.TextContent)
	require.True(t, ok)
	assert.Contains(t, text.Text, "d-1")
}

func TestAdapter_ShipRepositoryOnlyExposesWhenAHostnameIsGiven(t *testing.T) {
	var ship prompt
	for _, p := range workflowPrompts() {
		if p.name == "ship_repository" {
			ship = p
		}
	}
	args := map[string]string{"owner": "o", "repo": "r", "project_id": "p", "machine": "m"}
	assert.NotContains(t, ship.render(args), "exposure_create")
	args["hostname"] = "app.example.com"
	assert.Contains(t, ship.render(args), "app.example.com")
}

func TestAdapter_RefusesForeignOrigins(t *testing.T) {
	srv := newTestEndpoint(t)
	tests := []struct {
		name   string
		origin string
		want   int
	}{
		{"a foreign origin is refused", "https://evil.example", http.StatusForbidden},
		{"the instance's own origin passes", testInstanceURL, http.StatusOK},
		{"no origin (a non-browser client) passes", "", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/mcp", strings.NewReader(body))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
			assert.Equal(t, tt.want, resp.StatusCode)
		})
	}
}

func TestAdapter_OriginCheckWithoutAnInstanceURLRefusesBrowsers(t *testing.T) {
	assert.False(t, allowedOrigin(t.Context(), nil, testInstanceURL))
	assert.False(t, allowedOrigin(t.Context(), func(context.Context) (string, error) { return "", nil }, testInstanceURL))
	assert.False(t, allowedOrigin(t.Context(), func(context.Context) (string, error) { return "", assert.AnError }, testInstanceURL))
	assert.True(t, allowedOrigin(t.Context(), func(context.Context) (string, error) { return testInstanceURL + "/", nil }, testInstanceURL))
}

func TestAdapter_RateLimitsPerActor(t *testing.T) {
	l := &limiters{byActor: map[string]*rate.Limiter{}}
	for range callBurst {
		require.Zero(t, l.wait("user-1"))
	}
	assert.Positive(t, l.wait("user-1"), "past the burst, the caller waits")
	assert.Zero(t, l.wait("user-2"), "each actor has its own budget")
}

func TestToolErrorMessage_PartialUpdatesSayWhatApplied(t *testing.T) {
	internalFailure := &mcptool.PartialError{Applied: []string{"title", "status_id"}, Err: errors.New("sqlite: locked")}
	message, internal := toolErrorMessage(internalFailure, "trace-1")
	assert.True(t, internal)
	assert.Equal(t, "internal error (trace trace-1); already applied: title, status_id", message)

	domainFailure := &mcptool.PartialError{Applied: []string{"title"}, Err: fmt.Errorf("type_id: %w: no such type", apperrs.ErrInvalid)}
	message, internal = toolErrorMessage(domainFailure, "trace-2")
	assert.False(t, internal)
	assert.Equal(t, "type_id: invalid: no such type; already applied: title", message)
}

// A git host or a computer that cannot be reached right now is worth retrying later, and the HTTP gateway says so with
// a 503 and the reason. Over MCP it read as a bare internal error: a real Review with AI run whose host was down
// retried three times, guessed its comment was too long, and never learned the host was the problem. The text is the
// gateway's own for the same failure, through a real MCP call and a real HTTP error response.
func TestToolErrorMessage_AFailureWorthRetryingReadsAsOverHTTP(t *testing.T) {
	for _, failure := range []error{
		fmt.Errorf("read acme/shop#7 from its git host: %w; nothing was posted", apperrs.Retryable(errors.New("dial tcp: connection refused"))),
		fmt.Errorf("%w: at most 10 calls a second", apperrs.ErrRateLimited),
	} {
		s := fakeServer()
		s.tools = append(s.tools, mcptool.New("thing_retry", "Retry thing", "Fails as worth retrying. Used by the adapter tests.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(context.Context, struct{}) (any, error) { return nil, failure }))
		srv := httptest.NewServer(asCaller(s.handler(func(context.Context) (string, error) { return testInstanceURL, nil })))
		res, err := connect(t, srv.URL+"/mcp", revisions[0]).CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_retry", Arguments: map[string]any{}})
		srv.Close()
		require.NoError(t, err)
		require.True(t, res.IsError)

		rec := httptest.NewRecorder()
		httpx.WriteError(rec, failure)
		var overHTTP httpx.Envelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &overHTTP))
		assert.Contains(t, []int{http.StatusServiceUnavailable, http.StatusTooManyRequests}, rec.Code)
		assert.Equal(t, overHTTP.Message, textOf(t, res), "the same words over MCP as over HTTP")
		_, internal := toolErrorMessage(failure, "trace-1")
		assert.False(t, internal, "the caller can act on it, so it is not logged as Nexul's own failure")
	}
}

// Nexul's own failure still tells the caller nothing but its trace id: no SQL, path, stack or wrapped cause.
func TestToolErrorMessage_AnInternalFailureSaysNothingOfItsCause(t *testing.T) {
	cause := fmt.Errorf("save ticket t-1: %w", fmt.Errorf("sqlite: UNIQUE constraint failed: tickets.number at /data/nexul.db\ngoroutine 12 [running]:\nmain.go:41: %w", sql.ErrConnDone))
	message, internal := toolErrorMessage(cause, "trace-9")
	assert.True(t, internal)
	assert.Equal(t, "internal error (trace trace-9)", message)
}

func TestResultText(t *testing.T) {
	text, err := resultText("already text")
	require.NoError(t, err)
	assert.Equal(t, "already text", text)

	text, err = resultText(mcptool.Gone("x"))
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"x","deleted":true}`, text)

	text, err = resultText(mcptool.Page[string]{})
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0,"has_more":false}`, text, "a nil slice reaches the model as [], never null")

	_, err = resultText(map[string]any{"bad": make(chan int)})
	require.Error(t, err)
	var syntax *json.UnsupportedTypeError
	assert.ErrorAs(t, err, &syntax)
}

func TestResultContent_FilesArriveAsWhatTheModelCanUse(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n")
	tests := []struct {
		name  string
		file  mcptool.File
		check func(t *testing.T, c sdk.Content)
	}{
		{"a raster image is an image", mcptool.File{MIMEType: "image/png", Data: png}, func(t *testing.T, c sdk.Content) {
			img, ok := c.(*sdk.ImageContent)
			require.True(t, ok)
			assert.Equal(t, "image/png", img.MIMEType)
			assert.Equal(t, png, img.Data)
		}},
		{"text is text", mcptool.File{MIMEType: "text/plain; charset=utf-8", Data: []byte("hello")}, func(t *testing.T, c sdk.Content) {
			text, ok := c.(*sdk.TextContent)
			require.True(t, ok)
			assert.Equal(t, "hello", text.Text)
		}},
		{"an image models cannot read is a blob", mcptool.File{URI: "attachments://a-1", MIMEType: "image/bmp", Data: []byte("BM")}, func(t *testing.T, c sdk.Content) {
			res, ok := c.(*sdk.EmbeddedResource)
			require.True(t, ok)
			assert.Equal(t, "attachments://a-1", res.Resource.URI)
			assert.Equal(t, []byte("BM"), res.Resource.Blob)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.file.Meta = map[string]string{"id": "a-1"}
			content, err := resultContent(tt.file)
			require.NoError(t, err)
			require.Len(t, content, 2)
			meta, ok := content[0].(*sdk.TextContent)
			require.True(t, ok)
			assert.JSONEq(t, `{"id":"a-1"}`, meta.Text)
			tt.check(t, content[1])
		})
	}
	t.Run("unserializable metadata fails", func(t *testing.T) {
		_, err := resultContent(mcptool.File{Meta: make(chan int)})
		require.Error(t, err)
	})
}

func TestAdapter_AnImageResultReachesTheClientAsAnImage(t *testing.T) {
	s := fakeServer()
	s.tools = append(s.tools, mcptool.New("thing_picture_get", "Get picture", "Returns a picture. Used by the adapter tests. Always succeeds.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(context.Context, struct{}) (any, error) {
			return mcptool.File{Meta: map[string]string{"id": "a-1"}, MIMEType: "image/png", Data: []byte("\x89PNG\r\n\x1a\n")}, nil
		}))
	srv := httptest.NewServer(asCaller(s.handler(func(context.Context) (string, error) { return testInstanceURL, nil })))
	t.Cleanup(srv.Close)
	res, err := connect(t, srv.URL+"/mcp", revisions[0]).CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_picture_get", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.Len(t, res.Content, 2)
	img, ok := res.Content[1].(*sdk.ImageContent)
	require.True(t, ok)
	assert.Equal(t, []byte("\x89PNG\r\n\x1a\n"), img.Data)
}

func TestAdapter_TakesARequestTheSizeOfAnEncodedUpload(t *testing.T) {
	session := connect(t, newTestEndpoint(t).URL+"/mcp", revisions[0])
	encodedUpload := strings.Repeat("A", attachments.MaxSize/3*4)
	res, err := session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_get", Arguments: map[string]any{"fail": encodedUpload}})
	require.NoError(t, err)
	assert.False(t, res.IsError)
}

func TestToolHandler_ASignInGrant_MayNotCallAToolThatMintsACredential(t *testing.T) {
	called := 0
	tool := mcptool.New("thing_token_create", "Mint", "Mints.", mcptool.Hints{Local: true, MintsCredential: true},
		func(context.Context, struct{}) (any, error) { called++; return "dep_secret", nil })
	handler := toolHandler(tool, &limiters{byActor: map[string]*rate.Limiter{}}, nil, nil, slog.New(slog.DiscardHandler))
	req := &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: tool.Name, Arguments: json.RawMessage(`{}`)}}

	res, err := handler(identity.WithActor(t.Context(), identity.Actor{ID: "u1", Grant: "client-1"}), req)
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Zero(t, called, "the tool never runs for a grant")

	res, err = handler(identity.WithActor(t.Context(), identity.Actor{ID: "u1"}), req)
	require.NoError(t, err)
	assert.False(t, res.IsError, "a pasted token may")
	assert.Equal(t, 1, called)
}

func TestProjectKeys(t *testing.T) {
	resolve := func(_ context.Context, idOrKey string) (string, error) {
		switch idOrKey {
		case "WEB":
			return "p-web", nil
		case "API":
			return "", apperrs.ErrConflict
		}
		return idOrKey, nil
	}
	tests := []struct {
		name     string
		args     string
		wantArgs string
		wantErr  error
	}{
		{"an ambiguous key fails before the tool runs", `{"project_id":"API"}`, "", apperrs.ErrConflict},
		{"a key becomes the id, other fields kept", `{"project_id":"WEB","title":"T"}`, `{"project_id":"p-web","title":"T"}`, nil},
		{"an id is passed through as sent", `{"project_id": "p-1"}`, `{"project_id": "p-1"}`, nil},
		{"arguments without project_id are untouched", `{"t3_project_id":"WEB"}`, `{"t3_project_id":"WEB"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			call := projectKeys(func(_ context.Context, args json.RawMessage) (any, error) { got = string(args); return nil, nil }, "project_id", resolve)
			_, err := call(t.Context(), json.RawMessage(tt.args))
			require.ErrorIs(t, err, tt.wantErr)
			assert.Equal(t, tt.wantArgs, got)
		})
	}
}

// project_get's own id is the project: an agent handed ticket ACME-1 asks for project ACME, and that must not be not found.
func TestAdapter_AProjectToolTakesAKeyAsItsID(t *testing.T) {
	type projectIn struct {
		ID string `json:"id" jsonschema:"The project's id."`
	}
	var got string
	s := fakeServer()
	s.tools = append(s.tools, mcptool.New("project_get", "Get project", "Returns a project. Used by the adapter tests. Always succeeds.",
		mcptool.Hints{ReadOnly: true, Local: true},
		func(_ context.Context, in projectIn) (any, error) { got = in.ID; return map[string]string{}, nil }))
	s.projectID = func(_ context.Context, idOrKey string) (string, error) {
		if idOrKey == "ACME" {
			return "p-acme", nil
		}
		return idOrKey, nil
	}
	srv := httptest.NewServer(asCaller(s.handler(func(context.Context) (string, error) { return testInstanceURL, nil })))
	t.Cleanup(srv.Close)
	res, err := connect(t, srv.URL+"/mcp", revisions[0]).CallTool(t.Context(), &sdk.CallToolParams{Name: "project_get", Arguments: map[string]any{"id": "ACME"}})
	require.NoError(t, err)
	require.False(t, res.IsError)
	assert.Equal(t, "p-acme", got)
}

// asToolset stands in for a run's token held to toolset.
func asToolset(toolset string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: "user-1", Toolset: toolset})))
	})
}

func TestAdapter_ANarrowedToolsetNeitherListsNorRunsTheToolsItLeavesOut(t *testing.T) {
	tests := []struct {
		toolset string
		listed  []string
	}{
		{"read_only", []string{"thing_get", "thing_explode"}},
		{"an unknown toolset fails closed", nil},
	}
	for _, tt := range tests {
		t.Run(tt.toolset, func(t *testing.T) {
			h := fakeServer().handler(func(context.Context) (string, error) { return testInstanceURL, nil })
			srv := httptest.NewServer(asToolset(tt.toolset, h))
			t.Cleanup(srv.Close)
			session := connect(t, srv.URL+"/mcp", revisions[0])

			res, err := session.ListTools(t.Context(), nil)
			require.NoError(t, err)
			var listed []string
			for _, tool := range res.Tools {
				listed = append(listed, tool.Name)
			}
			assert.ElementsMatch(t, tt.listed, listed)
			_, err = session.CallTool(t.Context(), &sdk.CallToolParams{Name: "thing_delete", Arguments: map[string]any{}})
			assert.ErrorContains(t, err, "unknown tool", "a tool left out is refused, not only hidden")
		})
	}
}

func TestToolHandler_AChangingToolThatPanics_IsStillAudited(t *testing.T) {
	tool := mcptool.New("thing_update", "Update thing", "Panics after its change. Used by the adapter tests. Never returns.",
		mcptool.Hints{Local: true}, func(context.Context, struct{}) (any, error) { panic("tool bug") })
	var audited []string
	record := func(_ context.Context, name string) { audited = append(audited, name) }
	handler := toolHandler(tool, &limiters{byActor: map[string]*rate.Limiter{}}, record, nil, slog.New(slog.DiscardHandler))

	assert.Panics(t, func() {
		_, _ = handler(t.Context(), &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: "thing_update", Arguments: json.RawMessage(`{}`)}}) //nolint:errcheck // it panics before it returns
	})

	assert.Equal(t, []string{"thing_update"}, audited)
}
