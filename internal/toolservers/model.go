// Package toolservers keeps the MCP servers outside Nexul a workspace's plays may use, and passes their runs' calls on
// with a credential that never leaves the server (ADR 0530).
package toolservers

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence"
)

const (
	// MaxServers is how many servers a workspace keeps.
	MaxServers = 50
	// maxTools, maxDescription and maxSchema bound what one server may put in front of a person and an agent; a tool past
	// them is left out and counted.
	maxTools       = 200
	maxDescription = 8000
	maxSchema      = 64 << 10
	maxToolsTotal  = 512 << 10
	maxKey         = 8 << 10
)

// Definition is what a server says of one tool, its text cleaned of what a reader cannot see.
type Definition struct {
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

func (d Definition) equal(o Definition) bool {
	return d.Title == o.Title && d.Description == o.Description && bytes.Equal(d.InputSchema, o.InputSchema)
}

// hash names a definition, so a save says which text its person read.
func (d Definition) hash() string {
	var parts strings.Builder
	for _, part := range []string{d.Title, d.Description, string(d.InputSchema)} {
		parts.WriteString(strconv.Itoa(len(part)) + ":" + part)
	}
	sum := sha256.Sum256([]byte(parts.String()))
	return hex.EncodeToString(sum[:16])
}

// Offer is one tool of a server's answer to tools/list.
type Offer struct {
	Name string
	Definition
}

// Tool is one tool of a server: Seen is the text a person last read, which is all an agent ever gets; Offered is the
// server's own while it differs, nil once a person read it.
type Tool struct {
	Name    string      `json:"name"`
	On      bool        `json:"on"`
	Seen    *Definition `json:"seen,omitempty"`
	Offered *Definition `json:"offered,omitempty"`
}

// Usable is whether a run may call it: switched on, and nothing about it changed since a person looked.
func (t Tool) Usable() bool { return t.On && t.Seen != nil && t.Offered == nil }

// newest is the text a person looking now is shown.
func (t Tool) newest() Definition {
	if t.Offered != nil {
		return *t.Offered
	}
	if t.Seen != nil {
		return *t.Seen
	}
	return Definition{}
}

// Server is an MCP server outside Nexul. Its address and key never leave the use-cases: the address may hold a path only
// its owner should know, so readers get Host.
type Server struct {
	ID          string
	WorkspaceID string
	// Name is lower-case letters and digits; it stands in front of each of its tools' names.
	Name string
	URL  string
	// Header carries Key on every request.
	Header string
	// Key is the credential or the secret reference naming it; empty for a server that asks for none or has a sign-in.
	Key string
	// SignIn is set for a server a person signs in to in the browser, in place of a key.
	SignIn     *SignIn
	SignedInBy string
	SignedInAt time.Time
	// SignedInName is that person's name, and SignedInGone whether their account is closed or they left the workspace: the
	// server is not used as them until they are back or someone else signs in. Both are read, never stored here.
	SignedInName string
	SignedInGone bool
	Enabled      bool
	// Lost is set when its address or credential was sealed under another auth secret, as after a restore without the old
	// one. Neither can be typed over the old, so it is only removed and added again.
	Lost  bool
	Tools []Tool
	// LeftOut counts the tools of its last answer that were too large or malformed to keep.
	LeftOut int
	// LastError is why the last check failed, "" after one that worked.
	LastError string
	CheckedAt time.Time
	AddedBy   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Problem is why a run cannot use the server at all, "" when it can.
func (s *Server) Problem() string {
	if !s.Enabled {
		return "is switched off"
	}
	if why := s.signInProblem(); why != "" {
		return why
	}
	if !slices.ContainsFunc(s.Tools, Tool.Usable) {
		return "has no tool switched on that a person has looked at"
	}
	return ""
}

// signInProblem is why the server cannot be signed in to, "" when it can or needs no sign-in.
func (s *Server) signInProblem() string {
	if s.Lost {
		return "has an address and a key this server can no longer read, since its auth secret changed; remove it and add it again"
	}
	if s.SignIn == nil {
		return ""
	}
	if s.SignIn.Grant == nil {
		return "needs a person to sign in"
	}
	if s.SignedInGone {
		return "acts as " + cmp.Or(s.SignedInName, "someone") + ", who can no longer use this workspace, so someone else has to sign in"
	}
	return ""
}

// AgentPrefix starts every outside tool's name; no tool of Nexul's own starts with it, which a test holds.
const AgentPrefix = "outside_"

// maxAgentName is the longest tool name every client takes behind its own prefix (practices/mcp.md, section 5).
const maxAgentName = 52

var notToolChar = regexp.MustCompile(`[^A-Za-z0-9_-]`)

// AgentName is what a run calls tool by. A server's name holds no underscore, so two servers' tools never share one, and
// a name that had to change ends in a hash of the original.
func (s *Server) AgentName(tool string) string {
	name := AgentPrefix + s.Name + "_" + notToolChar.ReplaceAllString(tool, "_")
	if len(name) <= maxAgentName && strings.HasSuffix(name, tool) {
		return name
	}
	sum := sha256.Sum256([]byte(tool))
	return name[:min(len(name), maxAgentName-9)] + "_" + hex.EncodeToString(sum[:4])
}

// merge folds the server's answer into what is kept: a tool nobody has read, or whose text changed, waits for a person,
// and one the server no longer has goes.
func (s *Server) merge(offers []Offer) {
	kept := make(map[string]Tool, len(s.Tools))
	for _, t := range s.Tools {
		kept[t.Name] = t
	}
	s.Tools, s.LeftOut = make([]Tool, 0, len(offers)), 0
	total := 0
	listed := map[string]bool{}
	for _, o := range offers {
		def, ok := clean(o)
		size := len(o.Name) + len(def.Description) + len(def.InputSchema)
		// Two names may shorten to one, and a client may refuse a whole list over it.
		if !ok || listed[s.AgentName(o.Name)] || len(s.Tools) == maxTools || total+size > maxToolsTotal {
			s.LeftOut++
			continue
		}
		listed[s.AgentName(o.Name)] = true
		total += size
		t := kept[o.Name]
		t.Name, t.Offered = o.Name, nil
		if t.Seen == nil || !t.Seen.equal(def) {
			t.Offered = &def
		}
		s.Tools = append(s.Tools, t)
	}
	slices.SortFunc(s.Tools, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
}

// clean is an offer's definition as a person sees it and an agent gets it, false for one too large or not a tool.
func clean(o Offer) (Definition, bool) {
	if o.Name == "" || len(o.Name) > 128 || o.Name != fence.Line(o.Name, 128) || len(o.Description) > maxDescription || len(o.InputSchema) > maxSchema {
		return Definition{}, false
	}
	dec := json.NewDecoder(bytes.NewReader(o.InputSchema))
	dec.UseNumber()
	var schema map[string]any
	if dec.Decode(&schema) != nil || schema["type"] != "object" {
		return Definition{}, false
	}
	// Marshalled from a map, so its keys are sorted and the same schema always reads the same.
	raw, err := json.Marshal(visible(schema))
	if err != nil {
		return Definition{}, false
	}
	return Definition{Title: fence.Line(o.Title, 200), Description: fence.Plain(o.Description, maxDescription), InputSchema: raw}, true
}

// visible is a schema with every text in it cleaned the way a description is.
func visible(v any) any {
	switch v := v.(type) {
	case string:
		return fence.Plain(v, maxSchema)
	case []any:
		for i := range v {
			v[i] = visible(v[i])
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[fence.Plain(k, maxSchema)] = visible(x)
		}
		return out
	}
	return v
}

// ToolChoice is one tool as its person saves it; Hash is the text they read, from the list.
type ToolChoice struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
	Hash string `json:"hash"`
}

// choose records what a person read and switched on; text that changed since they opened it is refused, not taken as read.
func (s *Server) choose(choices []ToolChoice) error {
	for _, c := range choices {
		i := slices.IndexFunc(s.Tools, func(t Tool) bool { return t.Name == c.Name })
		if i < 0 || s.Tools[i].newest().hash() != c.Hash {
			return fmt.Errorf("%w: %s changed %q since you opened its tools; look at it again", apperrs.ErrConflict, s.Name, fence.Line(c.Name, 128))
		}
		seen := s.Tools[i].newest()
		s.Tools[i] = Tool{Name: c.Name, On: c.On, Seen: &seen}
	}
	return nil
}

var serverName = regexp.MustCompile(`^[a-z][a-z0-9]{0,15}$`)

// CreateInput is a new server as its person types it.
type CreateInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Header is Authorization when empty, which sends the key as a bearer token.
	Header string `json:"header,omitempty"`
	// Key is write-only: the key itself or a secret reference such as op://vault/item/field.
	Key string `json:"key,omitempty"`
	// SignIn is a server a person signs in to in the browser, once it is saved; it takes no key or header.
	SignIn bool `json:"sign_in,omitempty"`
	// ClientID and ClientSecret name the app Nexul is there, for a server that registers none by itself.
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

func newServer(in CreateInput) (*Server, error) {
	s := &Server{Name: strings.TrimSpace(in.Name), URL: strings.TrimSpace(in.URL), Header: strings.TrimSpace(in.Header), Key: strings.TrimSpace(in.Key), Enabled: true}
	if !serverName.MatchString(s.Name) {
		return nil, fmt.Errorf("%w: a server's name is 1 to 16 lower-case letters and digits, starting with a letter, such as sentry", apperrs.ErrInvalid)
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" || len(s.URL) > 2000 {
		return nil, fmt.Errorf("%w: the address must be a full URL with no user, password or # in it, such as https://mcp.example.com/mcp", apperrs.ErrInvalid)
	}
	if s.Header == "" {
		s.Header = authorization
	}
	if err := checkHeader(s.Header); err != nil {
		return nil, err
	}
	if in.SignIn {
		return s, s.setSignIn(strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret))
	}
	return s, checkKey(s.Key)
}

// setSignIn makes it a server a person signs in to, with nobody signed in yet.
func (s *Server) setSignIn(clientID, clientSecret string) error {
	if s.Key != "" || s.Header != authorization || clientID == "" && clientSecret != "" {
		return fmt.Errorf("%w: a server with a browser sign-in takes no key or header, and a client secret only beside its client ID", apperrs.ErrInvalid)
	}
	// The flow's own addresses are held to the same, so a private network's plain http is refused here, with the reason.
	if u, err := url.Parse(s.URL); err != nil || u.Scheme != "https" && !loopback(u.Hostname()) {
		return fmt.Errorf("%w: a server with a browser sign-in needs an https address", apperrs.ErrInvalid)
	}
	s.SignIn = &SignIn{ClientID: clientID, ClientSecret: clientSecret}
	return errors.Join(checkKey(clientID), checkKey(clientSecret))
}

func loopback(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

const authorization = "Authorization"

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)

// checkHeader refuses a header the protocol or the connection sets itself.
func checkHeader(name string) error {
	canonical := http.CanonicalHeaderKey(name)
	reserved := []string{"Host", "Content-Length", "Content-Type", "Transfer-Encoding", "Connection", "Upgrade", "Te", "Trailer", "Accept", "Accept-Encoding", "Last-Event-Id"}
	if !headerName.MatchString(name) || strings.HasPrefix(canonical, "Mcp-") || slices.Contains(reserved, canonical) {
		return fmt.Errorf("%w: %q cannot carry a key; use Authorization or the header the server names, such as X-Api-Key", apperrs.ErrInvalid, fence.Line(name, 64))
	}
	return nil
}

// checkKey takes what a header can carry; the key never appears in the error.
func checkKey(key string) error {
	if len(key) > maxKey || strings.ContainsFunc(key, func(r rune) bool { return r < ' ' || r > '~' }) {
		return fmt.Errorf("%w: a key is at most %d plain characters on one line", apperrs.ErrInvalid, maxKey)
	}
	return nil
}

// headerValue is what Header carries: a key typed with its scheme goes as typed.
func (s *Server) headerValue(key string) string {
	if key == "" || http.CanonicalHeaderKey(s.Header) != authorization || strings.Contains(key, " ") {
		return key
	}
	return "Bearer " + key
}

// Host is the address without the path, which people reading the list see.
func (s *Server) Host() string {
	u, err := url.Parse(s.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

// Tick is one server a play lists; Name is what it was called, for one removed since.
type Tick struct {
	PlayID   string `json:"play_id"`
	ServerID string `json:"server_id"`
	Name     string `json:"name"`
}

// Outcome is how one call ended.
type Outcome string

const (
	OutcomeOK      Outcome = "ok"
	OutcomeError   Outcome = "tool_error"
	OutcomeRefused Outcome = "refused"
	OutcomeFailed  Outcome = "failed"
)

// Call is one call a run made: which tool and how it ended, never what was sent or answered.
type Call struct {
	Server     string    `json:"server"`
	Tool       string    `json:"tool"`
	Outcome    Outcome   `json:"outcome" enum:"ok,tool_error,refused,failed"`
	DurationMS int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
}
