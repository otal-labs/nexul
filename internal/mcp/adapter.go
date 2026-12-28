// Package mcp is the Model Context Protocol adapter: the official SDK's stateless Streamable HTTP handler over the
// tools, resources, and prompts the domains declare (ADR 0067).
package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/platform/auditnote"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// listTTL is how long a client may reuse tools/list and the other lists: fixed per process, so only an upgrade changes them.
const listTTL = 5 * time.Minute

// Per-actor tool-call budget: generous for an agent's parallel reads, tight enough that a loop cannot starve the writer.
const (
	callsPerSecond = 10
	callBurst      = 40
)

// server is the adapter's content: what it serves, independent of which domains supplied it.
type server struct {
	tools        []mcptool.Tool
	resources    []resource
	prompts      []prompt
	instructions string
	logger       *slog.Logger
	// memo starts each request's memo of access reads; nil leaves the context as it arrived.
	memo func(context.Context) context.Context
	// audit records a call to a tool that changes state (ADR 0138); nil records nothing.
	audit func(ctx context.Context, tool string)
	// projectID resolves a project key such as REF to its id for any tool's project_id; nil takes ids only.
	projectID func(ctx context.Context, idOrKey string) (string, error)
	// gate holds a call its token asks before until its owner approves it (ADR 0236); nil lets every call through.
	gate Gate
	// outside serves the tools of the MCP servers a run's play lists (ADR 0530); nil serves none.
	outside OutsideTools
}

// Gate decides whether a call runs now: nil runs it, an error answers it instead and it does not run.
type Gate func(ctx context.Context, tool string, mintsCredential bool, args json.RawMessage) error

// handler builds one SDK server per toolset and serves each request the one its token is held to, so a tool a
// narrowed toolset leaves out is neither listed nor callable (ADR 0228); all of them sit behind the origin check.
func (s server) handler(instanceURL func(context.Context) (string, error)) http.Handler {
	logger := s.logger
	if logger == nil {
		logger = slog.Default()
	}
	limits := ratelimit.NewKeyed(callsPerSecond, callBurst, 0)
	// Each is built when the first call asks for it: a start is not held up by one nobody uses.
	servers := map[mcptool.Toolset]func() *sdk.Server{}
	for _, toolset := range append(slices.Clone(mcptool.Toolsets), closedToolset) {
		servers[toolset] = sync.OnceValue(func() *sdk.Server { return s.sdkServer(toolset, limits, logger) })
	}
	h := sdk.NewStreamableHTTPHandler(func(r *http.Request) *sdk.Server {
		actor, _ := identity.ActorFromCtx(r.Context())
		srv, ok := servers[mcptool.Toolset(cmp.Or(actor.Toolset, string(mcptool.ToolsetFull)))]
		if !ok {
			return servers[closedToolset]()
		}
		return srv()
	}, &sdk.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		PropagateRequestCancellation: true,
		MaxRequestBodyBytes:          maxRequestBody,
		// Bearer auth on every request makes DNS rebinding useless, and the guard would 403 a same-host reverse proxy.
		DisableLocalhostProtection: true,
	})
	return originGuard(instanceURL, h)
}

// closedToolset names no toolset, so its server allows no tool: a token held to one this version doesn't know gets it.
const closedToolset mcptool.Toolset = "closed"

// sdkServer is the SDK server for one toolset: the tools it allows, and every resource and prompt.
func (s server) sdkServer(toolset mcptool.Toolset, limits *ratelimit.Keyed, logger *slog.Logger) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{Name: "nexul", Title: "Nexul", Version: version.Version}, &sdk.ServerOptions{
		Instructions: s.instructions,
		Capabilities: &sdk.ServerCapabilities{
			Tools:     &sdk.ToolCapabilities{},
			Resources: &sdk.ResourceCapabilities{},
			Prompts:   &sdk.PromptCapabilities{},
		},
		SetCacheable: setCacheable,
	})
	outside := func(next sdk.MethodHandler) sdk.MethodHandler { return next }
	if s.outside != nil && (toolset == "" || toolset.Valid()) {
		outside = outsideCalls{tools: s.outside, limits: limits, audit: s.audit, gate: s.gate, logger: logger}.middleware
	}
	srv.AddReceivingMiddleware(recoverPanics(logger), memoize(s.memo), outside, keptToolList())
	for _, t := range s.tools {
		if !toolset.Allows(t) {
			continue
		}
		if s.projectID != nil {
			t.Call = projectKeys(t.Call, "project_id", s.projectID)
			if strings.HasPrefix(t.Name, "project_") { // a project tool's own id names a project too
				t.Call = projectKeys(t.Call, "id", s.projectID)
			}
		}
		srv.AddTool(sdkTool(t), toolHandler(t, limits, s.audit, s.gate, logger))
	}
	for _, r := range s.resources {
		r.register(srv, logger)
	}
	for _, p := range s.prompts {
		srv.AddPrompt(p.sdkPrompt(), p.handler())
	}
	return srv
}

// recoverPanics keeps one handler's panic from taking the process down: the SDK runs handlers on goroutines with no
// recover of their own, unlike net/http.
func recoverPanics(logger *slog.Logger) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (result sdk.Result, err error) {
			defer func() {
				p := recover()
				if p == nil {
					return
				}
				traceID := logging.TraceIDFromCtx(ctx)
				if traceID == "" {
					traceID = logging.NewTraceID()
				}
				logger.Error("mcp handler panicked", "trace_id", traceID, "method", method, "panic", p, "stack", string(debug.Stack()))
				if method == "tools/call" {
					result, err = errorResult(internalMessage(traceID)), nil
					return
				}
				result, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: internalMessage(traceID)}
			}()
			return next(ctx, method, req)
		}
	}
}

// memoize runs every request, a tool call or a resource read, on a context of its own memo (ADR 0135).
func memoize(memo func(context.Context) context.Context) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if memo != nil {
				ctx = memo(ctx)
			}
			return next(ctx, method, req)
		}
	}
}

// maxRequestBody fits attachment_create carrying a whole upload as base64, so an agent's cap matches a person's.
const maxRequestBody = attachments.MaxSize/3*4 + 1<<20

func sdkTool(t mcptool.Tool) *sdk.Tool {
	// A read changes nothing, so it is neither destructive nor at risk from a repeat, whatever the other hints say.
	destructive, openWorld := !t.Hints.ReadOnly && !t.Hints.Additive, !t.Hints.Local
	return &sdk.Tool{
		Name:        t.Name,
		Title:       t.Title,
		Description: t.Description,
		InputSchema: advertised(t.InputSchema),
		Annotations: &sdk.ToolAnnotations{
			Title:           t.Title,
			ReadOnlyHint:    t.Hints.ReadOnly,
			DestructiveHint: &destructive,
			IdempotentHint:  t.Hints.Idempotent || t.Hints.ReadOnly,
			OpenWorldHint:   &openWorld,
		},
	}
}

// advertised is the schema tools/list shows, without what costs every session context and steers no call: a
// pointer's null alternative and the closed-object marker. Calls still validate against the full schema (ADR 0171).
func advertised(full *jsonschema.Schema) *jsonschema.Schema {
	s := full.CloneSchemas()
	compact(s)
	return s
}

func compact(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Types) == 2 && s.Types[0] == "null" {
		s.Type, s.Types = s.Types[1], nil
	}
	if s.AdditionalProperties != nil && s.AdditionalProperties.Not != nil && reflect.ValueOf(*s.AdditionalProperties.Not).IsZero() {
		s.AdditionalProperties = nil
	}
	for _, p := range s.Properties {
		compact(p)
	}
	compact(s.Items)
	compact(s.AdditionalProperties)
}

// toolHandler runs a tool as the caller and turns every failure into an isError result the model can read.
func toolHandler(t mcptool.Tool, limits *ratelimit.Keyed, audit func(context.Context, string), gate Gate, logger *slog.Logger) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		traceID := logging.TraceIDFromCtx(ctx)
		if traceID == "" {
			traceID = logging.NewTraceID()
			ctx = logging.CtxWithTraceID(ctx, traceID)
		}
		actor, _ := identity.ActorFromCtx(ctx)
		log := logger.With("trace_id", traceID, "tool", t.Name, "actor", actor.ID)
		if wait := waitFor(limits.Of(actor.ID)); wait > 0 {
			log.Warn("mcp tool call rate limited")
			return errorResult(fmt.Sprintf("Too many tool calls; retry in %s.", wait.Round(time.Second))), nil
		}
		if refused := credentialRefusal(t, actor); refused != "" {
			return errorResult(refused), nil
		}
		if refused := heldDocRefusal(ctx, t.Name, req.Params.Arguments); refused != "" {
			return errorResult(refused), nil
		}
		// A read changes nothing, so it never waits on an approval; one that mints a credential still meets the gate.
		if gate != nil && (!t.Hints.ReadOnly || t.Hints.MintsCredential) {
			if err := gate(ctx, t.Name, t.Hints.MintsCredential, req.Params.Arguments); err != nil {
				message, internal := toolErrorMessage(err, traceID)
				if internal {
					log.Error("mcp tool call gate failed", "err", err)
					return errorResult(message), nil
				}
				log.Info("mcp tool call held", "outcome", errorClass(err))
				return errorResult(message), nil
			}
		}
		start := time.Now()
		ctx = auditnote.With(ctx)
		if audit != nil && !t.Hints.ReadOnly {
			// Deferred, because a tool that panics may already have made its change.
			defer audit(ctx, t.Name)
		}
		out, err := t.Call(logging.CtxWithLogger(ctx, log), req.Params.Arguments)
		if err != nil {
			message, internal := toolErrorMessage(heldRefusal(actor, err), traceID)
			if internal {
				log.Error("mcp tool call failed", "duration", time.Since(start), "err", err)
				return errorResult(message), nil
			}
			// A domain error's text can quote the arguments, which carry bodies and secrets; log only its class.
			log.Info("mcp tool call refused", "duration", time.Since(start), "outcome", errorClass(err))
			return errorResult(message), nil
		}
		content, err := resultContent(t.Name, out)
		if err != nil {
			log.Error("mcp tool result not serializable", "err", err)
			return errorResult(internalMessage(traceID)), nil
		}
		log.Info("mcp tool call", "duration", time.Since(start))
		return &sdk.CallToolResult{Content: content}, nil
	}
}

// credentialRefusal is why the request's credential may not call t at all, or "" when it may.
func credentialRefusal(t mcptool.Tool, actor identity.Actor) string {
	if t.Hints.PersonOnly != nil {
		return t.Hints.PersonOnly.Error()
	}
	if t.Hints.MintsCredential && actor.Grant != "" {
		return "A signed-in app cannot create credentials; revoking it must cut it off. Use a personal access token for this."
	}
	if t.Hints.MintsCredential && actor.Run {
		return "A run's own token cannot create credentials; one would outlive the run. Ask the person to do it in Nexul."
	}
	if len(actor.Projects) > 0 && !inProject[t.Name] {
		return t.Name + " reaches outside a project, and this token is held to some projects. Use a token with no projects for it."
	}
	return ""
}

// errNotHeld is every refusal a token held to projects gets, so none tells a project outside its scope apart from one
// that does not exist, whichever use-case words it (ADR 0249).
var errNotHeld = fmt.Errorf("%w: it does not exist, or it is outside the projects this token is held to", apperrs.ErrNotFound)

// heldRefusal is err as a token held to projects hears it: a not found or a refusal reads as errNotHeld.
func heldRefusal(actor identity.Actor, err error) error {
	if len(actor.Projects) == 0 || !errors.Is(err, apperrs.ErrNotFound) && !errors.Is(err, apperrs.ErrForbidden) {
		return err
	}
	var partial *mcptool.PartialError
	if errors.As(err, &partial) {
		return &mcptool.PartialError{Applied: partial.Applied, Err: errNotHeld}
	}
	return errNotHeld
}

// projectKeys lets a tool's top-level field name a project by its key, swapped for the id before the tool decodes its
// arguments, so every tool takes a key without each one resolving it.
func projectKeys(call func(context.Context, json.RawMessage) (any, error), field string, resolve func(context.Context, string) (string, error)) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		var fields map[string]json.RawMessage
		var named string
		if !bytes.Contains(args, []byte(`"`+field+`"`)) || json.Unmarshal(args, &fields) != nil || json.Unmarshal(fields[field], &named) != nil {
			return call(ctx, args)
		}
		id, err := resolve(ctx, named)
		if err != nil {
			return nil, err
		}
		if id == named {
			return call(ctx, args)
		}
		fields[field], err = json.Marshal(id)
		if err != nil {
			return nil, fmt.Errorf("encode project id: %w", err)
		}
		args, err = json.Marshal(fields)
		if err != nil {
			return nil, fmt.Errorf("encode arguments: %w", err)
		}
		return call(ctx, args)
	}
}

func errorResult(message string) *sdk.CallToolResult {
	return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: message}}}
}

// toolErrorMessage passes a known sentinel's message through and hides everything else, as the HTTP gateway does.
func toolErrorMessage(err error, traceID string) (message string, internal bool) {
	var partial *mcptool.PartialError
	if errors.As(err, &partial) {
		message, internal = toolErrorMessage(partial.Err, traceID)
		return message + "; already applied: " + strings.Join(partial.Applied, ", "), internal
	}
	for _, known := range []error{apperrs.ErrInvalid, apperrs.ErrNotFound, apperrs.ErrConflict, apperrs.ErrForbidden, apperrs.ErrUnauthorized} {
		if errors.Is(err, known) {
			return err.Error(), false
		}
	}
	// Any other failure the HTTP gateway explains, such as one worth retrying later, reads as it does there.
	if status, _, message := httpx.Answer(err); status != http.StatusInternalServerError {
		return message, false
	}
	return internalMessage(traceID), true
}

func errorClass(err error) string {
	for _, known := range []error{apperrs.ErrInvalid, apperrs.ErrNotFound, apperrs.ErrConflict, apperrs.ErrForbidden, apperrs.ErrUnauthorized, apperrs.ErrRateLimited, apperrs.ErrRetryable, apperrs.ErrFatal} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return "internal"
}

func internalMessage(traceID string) string {
	return "internal error (trace " + traceID + ")"
}

func resultContent(tool string, out any) ([]sdk.Content, error) {
	f, isFile := out.(mcptool.File)
	if isFile {
		out = f.Meta
	}
	text, err := resultText(out)
	if err != nil {
		return nil, err
	}
	if text, err = fenceOutside(tool, text); err != nil {
		return nil, err
	}
	content := []sdk.Content{&sdk.TextContent{Text: text}}
	if !isFile {
		return content, nil
	}
	return append(content, fileContent(f)), nil
}

// modelImageTypes are the image formats model APIs accept; any other image travels as a blob.
var modelImageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

func fileContent(f mcptool.File) sdk.Content {
	if slices.Contains(modelImageTypes, f.MIMEType) {
		return &sdk.ImageContent{Data: f.Data, MIMEType: f.MIMEType}
	}
	if strings.HasPrefix(f.MIMEType, "text/") {
		return &sdk.TextContent{Text: fileText(f)}
	}
	return &sdk.EmbeddedResource{Resource: &sdk.ResourceContents{URI: f.URI, MIMEType: f.MIMEType, Blob: f.Data}}
}

// fileText is a text file as the model reads it: one no person uploaded, such as a mail's, is fenced like any outside text.
func fileText(f mcptool.File) string {
	if !f.Outside {
		return string(f.Data)
	}
	return fencedText(string(f.Data))
}

func resultText(out any) (string, error) {
	if s, ok := out.(string); ok {
		return s, nil
	}
	b, err := jsonx.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// setCacheable gives the lists and discovery a short private TTL, private since a run's token lists fewer tools;
// resource reads set their own zero TTL.
func setCacheable(_ context.Context, req sdk.Request, c *sdk.Cacheable) {
	if _, ok := req.(*sdk.ReadResourceRequest); ok {
		return
	}
	c.TTLMs = int(listTTL / time.Millisecond)
	c.CacheScope = "private"
}

// waitFor returns zero when the call may run now, otherwise how long until it could.
func waitFor(lim *rate.Limiter) time.Duration {
	r := lim.Reserve()
	delay := r.Delay()
	if delay == 0 {
		return 0
	}
	r.Cancel()
	return max(delay, time.Second)
}
