// Package modelservice is a model the instance's Owner points Nexul at: an address that speaks the OpenAI format, their
// own such as Ollama or a paid one, with a model name and an optional key. It holds what every such setting shares: the
// checks on what was typed, the outbound guard, and a refusal the settings page can show (ADR 0551).
package modelservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// maxAnswer bounds what is read of an answer; a batch of embeddings is about a megabyte.
const maxAnswer = 32 << 20

// Settings name the service. URL ends at the version, such as http://localhost:11434/v1; Key may be a secret reference.
type Settings struct {
	URL   string
	Model string
	Key   string
}

// Patch changes the settings; an omitted field keeps its value, and the key is write-only.
type Patch struct {
	URL   *string `json:"url"`
	Model *string `json:"model"`
	Key   *string `json:"key"`
}

// Over returns cur with p's changes, checked. A saved key belongs to the address it was typed for, so another address
// drops it unless the patch brings one.
func (p Patch) Over(cur Settings) (Settings, error) {
	next := cur
	if p.URL != nil {
		next.URL = strings.TrimRight(strings.TrimSpace(*p.URL), "/")
	}
	if p.Model != nil {
		next.Model = strings.TrimSpace(*p.Model)
	}
	if next.URL != cur.URL {
		next.Key = ""
	}
	if p.Key != nil && strings.TrimSpace(*p.Key) != "" {
		next.Key = strings.TrimSpace(*p.Key)
		if err := secretref.Check("key", next.Key); err != nil {
			return Settings{}, err
		}
	}
	if err := checkURL(next.URL); err != nil {
		return Settings{}, err
	}
	if next.Model == "" || len(next.Model) > 200 {
		return Settings{}, fmt.Errorf("%w: model is the model's name as the service knows it, such as nomic-embed-text", apperrs.ErrInvalid)
	}
	return next, nil
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || len(raw) > 2000 {
		return fmt.Errorf("%w: address is the service's URL up to its version, such as http://localhost:11434/v1", apperrs.ErrInvalid)
	}
	return nil
}

// Failure is a call the service did not answer as asked. Its text is for the Owner: it never holds the key, nor the
// address a name resolved to.
type Failure struct {
	// Status is the answer's, 0 when none came.
	Status int
	// RetryAfter is the wait the service asked for, 0 when it named none.
	RetryAfter time.Duration
	why        string
}

func (f *Failure) Error() string { return f.why }

// TextRefused reports whether the service turned down what it was sent rather than the call.
func (f *Failure) TextRefused() bool {
	return f.Status == http.StatusBadRequest || f.Status == http.StatusRequestEntityTooLarge || f.Status == http.StatusUnprocessableEntity
}

// Client calls the service. The Owner alone sets the address, so it may be this host or its private network (ADR 0329);
// plain http is taken only there, since the text and the key would cross the internet readable.
type Client struct {
	plain, secure *http.Client
}

// NewClient bounds each call by timeout.
func NewClient(timeout time.Duration) *Client {
	c := &Client{plain: netguard.Client(timeout, privateOnly), secure: netguard.Client(timeout, netguard.SetByAdmin)}
	// Through a proxy the dial would see the proxy's address, and the rule on plain http would check that one.
	if t, ok := c.plain.Transport.(*http.Transport); ok {
		t.Proxy = nil
	}
	for _, h := range []*http.Client{c.plain, c.secure} {
		// A redirect would carry the text to an address nobody typed.
		h.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return c
}

const publicPlain = "a public address, which needs https"

func privateOnly(ap netip.AddrPort) string {
	if netguard.PublicAddr(ap) {
		return publicPlain
	}
	return netguard.SetByAdmin(ap)
}

// Post sends body to path under s's address with its key, already resolved, and decodes the JSON answer into out.
func (c *Client) Post(ctx context.Context, s Settings, path, contentType string, body io.Reader, out any) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+path, body)
	if err != nil {
		return &Failure{why: "the address is not a URL"}
	}
	req.Header.Set("Content-Type", contentType)
	if s.Key != "" {
		req.Header.Set("Authorization", "Bearer "+s.Key)
	}
	client := c.secure
	if req.URL.Scheme == "http" {
		client = c.plain
	}
	resp, err := client.Do(req)
	if err != nil {
		return unreached(err)
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return unreached(err)
	}
	if resp.StatusCode != http.StatusOK {
		return refused(resp, raw, s.Key)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &Failure{Status: resp.StatusCode, why: "the address answered with something other than the OpenAI format"}
	}
	return nil
}

// unreached says why no answer came without the resolved address, which only the server's own network should know.
func unreached(err error) *Failure {
	if rule := netguard.RuleOf(err); rule != "" {
		return &Failure{why: "the address is " + rule}
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return &Failure{why: "the address did not answer in time"}
	}
	return &Failure{why: "the address could not be reached"}
}

// refused says what the status means in Nexul's words. The answer's own message may quote what it was sent, so only its
// error code, a word, is kept.
func refused(resp *http.Response, raw []byte, key string) *Failure {
	f := &Failure{Status: resp.StatusCode, why: fmt.Sprintf("the service answered %d", resp.StatusCode)}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
		f.RetryAfter = time.Duration(min(seconds, 3600)) * time.Second
	}
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		f.why = "the address redirects elsewhere; enter where it leads"
		return f
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		f.why += ": it does not accept the key"
	case resp.StatusCode == http.StatusNotFound:
		f.why += ": it knows no such model, or the address is not its URL up to the version"
	case resp.StatusCode == http.StatusTooManyRequests:
		f.why += ": too many requests, or nothing left to spend"
	case f.TextRefused():
		f.why += ": it does not take this request"
	case resp.StatusCode >= 500:
		f.why += ": it failed on its side"
	}
	if code := errorCode(raw, key); code != "" {
		f.why += " (" + code + ")"
	}
	return f
}

// errorWord is an error code as services write one, too short and plain to quote a text.
var errorWord = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

func errorCode(raw []byte, key string) string {
	var body struct {
		Error struct {
			Code any `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	code, _ := body.Error.Code.(string)
	if len(code) > 40 || !errorWord.MatchString(code) || (key != "" && strings.Contains(code, key)) {
		return ""
	}
	return code
}
