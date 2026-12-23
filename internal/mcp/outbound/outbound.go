// Package outbound is Nexul as an MCP client: it dials the servers outside Nexul a workspace added (ADR 0530), and
// turns whatever goes wrong there into words that name no address and no key.
package outbound

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/toolservers"
)

const (
	dialTimeout = 10 * time.Second
	// goodbyeTimeout bounds the request that ends a session, which must not hold up an answer already here.
	goodbyeTimeout = 2 * time.Second
	// maxBody bounds everything one session may bring back, unpacked, however many requests it takes: a list of tools
	// comes in as many pages as its server likes.
	maxBody = 8 << 20
	// maxValues bounds the JSON values in it: each costs many times its bytes once decoded, so eight megabytes of empty
	// objects would take half a gigabyte.
	maxValues = 200_000
	// maxImages bounds the pictures of one answer.
	maxImages     = 4
	maxImageBytes = 4 << 20
)

// Dialer implements toolservers.Dialer over the SDK's streamable HTTP client.
type Dialer struct {
	// refuse is the instance's rule for outbound requests a person aims (ADR 0306).
	refuse func(netip.AddrPort) string
	log    *slog.Logger
}

// New dials by refuse, asked at the address of every connection.
func New(refuse func(netip.AddrPort) string, log *slog.Logger) *Dialer {
	return &Dialer{refuse: refuse, log: log}
}

// schemes is one session's connections, each by the rule of its request's scheme: a sign-in's requests go to addresses
// the server names, and take the same rules as the server's own (ADR 0329).
type schemes struct{ http, https *http.Transport }

func (d *Dialer) transport() *schemes {
	by := func(scheme string) *http.Transport {
		return &http.Transport{
			DialContext: netguard.OutboundDialer(dialTimeout, d.rule(scheme)).DialContext, Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: dialTimeout,
			// A connection per session, so the rule is asked again for the next one.
			MaxResponseHeaderBytes: 64 << 10,
		}
	}
	return &schemes{http: by("http"), https: by("https")}
}

// RoundTrip implements http.RoundTripper.
func (s *schemes) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "https" {
		return s.https.RoundTrip(req)
	}
	return s.http.RoundTrip(req)
}

// CloseIdleConnections lets the session's connections go.
func (s *schemes) CloseIdleConnections() {
	s.http.CloseIdleConnections()
	s.https.CloseIdleConnections()
}

// wire is one session's: its own connections and its own budget.
func (d *Dialer) wire(header, value string) *wire {
	return &wire{left: maxBody, values: maxValues, header: header, value: value, base: d.transport()}
}

// client is an HTTP client over w. A redirect is the server's choice of address, and could carry a credential along
// (ADR 0306), so none is followed.
func (w *wire) client() *http.Client {
	return &http.Client{Transport: w, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// rule is refuse, and for a plain http address also that it is not public: a key never crosses the internet in clear.
func (d *Dialer) rule(scheme string) func(netip.AddrPort) string {
	if scheme == "https" {
		return d.refuse
	}
	return func(ap netip.AddrPort) string {
		if netguard.PublicAddr(ap) {
			return "public, which takes https"
		}
		return d.refuse(ap)
	}
}

type session struct {
	*sdk.ClientSession
	wire *wire
}

// Dial implements toolservers.Dialer.
func (d *Dialer) Dial(ctx context.Context, t toolservers.Target) (toolservers.Session, error) {
	w := d.wire(t.Header, t.Value)
	cs, err := connect(ctx, w, t.URL, nil)
	if err != nil {
		w.base.CloseIdleConnections()
		return nil, w.failure(ctx, err)
	}
	return &session{ClientSession: cs, wire: w}, nil
}

func connect(ctx context.Context, w *wire, address string, signIn auth.OAuthHandler) (*sdk.ClientSession, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "nexul", Title: "Nexul", Version: version.Version}, &sdk.ClientOptions{Capabilities: &sdk.ClientCapabilities{}})
	return client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint: address, MaxRetries: -1, DisableStandaloneSSE: true, MaxEventSize: maxBody, HTTPClient: w.client(), OAuthHandler: signIn,
	}, nil)
}

// Close implements toolservers.Session.
func (s *session) Close() {
	_ = s.ClientSession.Close() //nolint:errcheck // the answer is here already; a server that will not say goodbye changes nothing
	s.wire.base.CloseIdleConnections()
}

// Tools implements toolservers.Session.
func (s *session) Tools(ctx context.Context) ([]toolservers.Offer, error) {
	var out []toolservers.Offer
	for t, err := range s.ClientSession.Tools(ctx, nil) {
		if err != nil {
			return nil, s.wire.failure(ctx, err)
		}
		// Past what a person could read, which also ends a list that never ends.
		if len(out) == 1000 {
			break
		}
		schema, err := json.Marshal(t.InputSchema)
		if err != nil {
			schema = nil
		}
		title := t.Title
		if title == "" && t.Annotations != nil {
			title = t.Annotations.Title
		}
		out = append(out, toolservers.Offer{Name: t.Name, Definition: toolservers.Definition{Title: title, Description: t.Description, InputSchema: schema}})
	}
	return out, nil
}

// Call implements toolservers.Session.
func (s *session) Call(ctx context.Context, tool string, args []byte) (toolservers.Answer, error) {
	res, err := s.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
	var refused *jsonrpc.Error
	if errors.As(err, &refused) && ctx.Err() == nil && s.wire.healthy() {
		return toolservers.Answer{Text: refused.Message, IsError: true}, nil
	}
	if err != nil {
		return toolservers.Answer{}, s.wire.failure(ctx, err)
	}
	return toAnswer(res), nil
}

// toAnswer keeps an answer's text and the pictures an agent can see; anything else is named, not passed on.
func toAnswer(res *sdk.CallToolResult) toolservers.Answer {
	out := toolservers.Answer{IsError: res.IsError}
	var texts []string
	images := 0
	for _, c := range res.Content {
		switch c := c.(type) {
		case *sdk.TextContent:
			texts = append(texts, c.Text)
		case *sdk.ImageContent:
			if len(out.Images) == maxImages || images+len(c.Data) > maxImageBytes || !readable(c.MIMEType) {
				texts = append(texts, "[left out: an image]")
				continue
			}
			images += len(c.Data)
			out.Images = append(out.Images, toolservers.Image{MIMEType: c.MIMEType, Data: c.Data})
		case *sdk.EmbeddedResource:
			if c.Resource == nil || c.Resource.Text == "" {
				texts = append(texts, "[left out: a file]")
				continue
			}
			texts = append(texts, c.Resource.Text)
		case *sdk.ResourceLink:
			texts = append(texts, "[link: "+fence.Line(c.Name, 200)+" "+fence.Line(c.URI, 2000)+"]")
		default:
			texts = append(texts, "[left out: content that is not text or an image]")
		}
	}
	if len(res.Content) == 0 && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			texts = append(texts, string(b))
		}
	}
	out.Text = strings.Join(texts, "\n")
	return out
}

func readable(mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// wire carries the key on each request, bounds what comes back, and remembers what went wrong last, which the SDK's
// own errors spell with addresses in them.
type wire struct {
	base          *schemes
	header, value string

	mu     sync.Mutex
	status int
	err    error
	// left is how much the session may still read.
	left int64
	// values is how many JSON values it may still bring.
	values int
	// note is given each answer to a GET before the SDK has it: in a sign-in those are the metadata of its servers.
	note func(body []byte)
}

// RoundTrip implements http.RoundTripper.
func (w *wire) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if w.value != "" {
		req.Header.Set(w.header, w.value)
	}
	if req.Method == http.MethodDelete {
		ctx, cancel := context.WithTimeout(req.Context(), goodbyeTimeout)
		defer cancel()
		req = req.WithContext(ctx)
	}
	res, err := w.base.RoundTrip(req)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err, w.status = err, 0
	if err != nil {
		return nil, err
	}
	w.status = res.StatusCode
	res.Body = &bounded{ReadCloser: res.Body, wire: w}
	if w.note == nil || req.Method != http.MethodGet || res.StatusCode != http.StatusOK {
		return res, nil
	}
	w.mu.Unlock() // the read below takes it
	body, err := io.ReadAll(res.Body)
	err = errors.Join(err, res.Body.Close())
	w.mu.Lock()
	if err != nil {
		return nil, err
	}
	w.note(body)
	res.Body = io.NopCloser(bytes.NewReader(body))
	return res, nil
}

// bounded reads one answer out of its session's budget.
type bounded struct {
	io.ReadCloser
	wire *wire
}

var errTooMuch = errors.New("the session brought back too much")

func (b *bounded) Read(p []byte) (int, error) {
	b.wire.mu.Lock()
	most := min(int64(len(p)), b.wire.left)
	b.wire.left -= most // taken before the read, so two answers read at once share one budget
	b.wire.mu.Unlock()
	if most <= 0 && len(p) > 0 {
		return 0, errTooMuch
	}
	n, err := b.ReadCloser.Read(p[:most])
	b.wire.mu.Lock()
	defer b.wire.mu.Unlock()
	b.wire.left += most - int64(n)
	if b.wire.values -= jsonValues(p[:n]); b.wire.values < 0 {
		b.wire.left = 0
		return 0, errTooMuch
	}
	return n, err
}

// jsonValues is how many values p can start or separate; those inside a string count too, which only errs early.
func jsonValues(p []byte) int {
	n := 0
	for _, sep := range []byte("{[,") {
		n += bytes.Count(p, []byte{sep})
	}
	return n
}

// healthy is whether the last request came back whole, so an error is the server's own answer.
func (w *wire) healthy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err == nil && w.left > 0 && w.status >= 200 && w.status < 300
}

// failure words err for a person and an agent; the address and the key in the SDK's own text stay out.
func (w *wire) failure(ctx context.Context, err error) *toolservers.Failure {
	w.mu.Lock()
	defer w.mu.Unlock()
	if rule := netguard.RuleOf(w.err); rule != "" {
		return &toolservers.Failure{Why: "is not reachable from here: its address is " + rule}
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		return &toolservers.Failure{Why: "did not answer in time"}
	case w.left <= 0:
		return &toolservers.Failure{Why: "answered with more than Nexul reads in one go", TooMuch: true}
	case w.err != nil:
		return &toolservers.Failure{Why: "could not be reached"}
	case w.status == http.StatusUnauthorized || w.status == http.StatusForbidden:
		return &toolservers.Failure{Why: fmt.Sprintf("refused the key or sign-in (HTTP %d)", w.status), Unauthorized: w.status == http.StatusUnauthorized}
	case w.status >= 300 && w.status < 400:
		return &toolservers.Failure{Why: "redirects to another address, which Nexul does not follow; use the address it redirects to"}
	case w.status >= 400:
		return &toolservers.Failure{Why: fmt.Sprintf("answered with HTTP %d", w.status)}
	}
	return &toolservers.Failure{Why: "did not answer as an MCP server"}
}
