// Package cloudflare implements dns.DNSProvider against Cloudflare's v4 API.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/turns"
)

const defaultBaseURL = "https://api.cloudflare.com/client/v4"

// Client is the Cloudflare DNSProvider implementation.
type Client struct {
	base  *url.URL
	token string
	// reresolve answers a rejected token with its fresh value when its secret manager has one.
	reresolve func(ctx context.Context, stale string) (string, bool)
	httpc     *http.Client
	resolve   dnsResolver
	tunnel    tunnelState
	// routing has one tunnel's routes changed one change after the other: they are one document, read and written back whole.
	routing *turns.Turns
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL points the client at a different API root (tests, GHE-style
// mirrors). The path must end in /client/v4.
func WithBaseURL(u *url.URL) Option {
	return func(c *Client) {
		if u != nil {
			base := *u
			if !strings.HasSuffix(base.Path, "/") {
				base.Path += "/"
			}
			c.base = &base
		}
	}
}

// WithReresolve gives a rejected token (401 or 403) one chance to be replaced by its fresh value, then retries the call.
func WithReresolve(fn func(ctx context.Context, stale string) (string, bool)) Option {
	return func(c *Client) { c.reresolve = fn }
}

// WithAccountID pins the account for tunnel operations; absent, resolves the first account the token can read.
func WithAccountID(accountID string) Option {
	return func(c *Client) {
		if accountID != "" {
			c.tunnel.accountID = accountID
		}
	}
}

// WithRouting shares the turns a tunnel's routes are changed in between clients, since each request makes its own.
func WithRouting(t *turns.Turns) Option {
	return func(c *Client) { c.routing = t }
}

// New builds a Cloudflare provider authenticated with an API token (OAuth
// access tokens and API tokens both work as Bearer credentials).
func New(token string, opts ...Option) *Client {
	c := &Client{
		base:    mustParse(defaultBaseURL),
		token:   token,
		httpc:   &http.Client{Timeout: 20 * time.Second},
		resolve: net.DefaultResolver,
		routing: &turns.Turns{},
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// dnsResolver is the slice of net.Resolver CheckPropagation needs.
type dnsResolver interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Verify implements dns.DNSProvider: it checks the token is valid and active.
func (c *Client) Verify(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "user/tokens/verify", nil, nil)
}

// ListZones implements dns.DNSProvider.
func (c *Client) ListZones(ctx context.Context) ([]dns.Zone, error) {
	const perPage = 50
	var out []dns.Zone
	for page := 1; ; page++ {
		var zones []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Status  string `json:"status"`
			Account struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"account"`
		}
		if err := c.do(ctx, http.MethodGet, fmt.Sprintf("zones?per_page=%d&page=%d", perPage, page), nil, &zones); err != nil {
			return nil, err
		}
		for _, z := range zones {
			out = append(out, dns.Zone{ID: z.ID, Name: z.Name, Status: z.Status, AccountID: z.Account.ID, AccountName: z.Account.Name})
		}
		if len(zones) != perPage {
			return out, nil
		}
	}
}

// ListRecords implements dns.DNSProvider.
func (c *Client) ListRecords(ctx context.Context, zoneID string) ([]dns.Record, error) {
	const perPage = 100
	var out []dns.Record
	for page := 1; ; page++ {
		var records []record
		path := fmt.Sprintf("zones/%s/dns_records?per_page=%d&page=%d", url.PathEscape(zoneID), perPage, page)
		if err := c.do(ctx, http.MethodGet, path, nil, &records); err != nil {
			return nil, err
		}
		for _, r := range records {
			out = append(out, r.in(zoneID))
		}
		if len(records) != perPage {
			return out, nil
		}
	}
}

// CreateRecord implements dns.DNSProvider.
func (c *Client) CreateRecord(ctx context.Context, zoneID string, in dns.RecordInput) (*dns.Record, error) {
	return c.writeRecord(ctx, http.MethodPost, fmt.Sprintf("zones/%s/dns_records", url.PathEscape(zoneID)), zoneID, in)
}

// UpdateRecord implements dns.DNSProvider.
func (c *Client) UpdateRecord(ctx context.Context, zoneID, recordID string, in dns.RecordInput) (*dns.Record, error) {
	return c.writeRecord(ctx, http.MethodPatch, recordPath(zoneID, recordID), zoneID, in)
}

func (c *Client) writeRecord(ctx context.Context, method, path, zoneID string, in dns.RecordInput) (*dns.Record, error) {
	body := recordBody{Type: string(in.Type), Name: in.Name, Content: in.Content, TTL: in.TTL, Proxied: in.Proxied}
	var r record
	if err := c.do(ctx, method, path, body, &r); err != nil {
		return nil, err
	}
	return new(r.in(zoneID)), nil
}

// DeleteRecord implements dns.DNSProvider; a record already gone is a no-op success (idempotent delete).
func (c *Client) DeleteRecord(ctx context.Context, zoneID, recordID string) error {
	return ignoreNotFound(c.do(ctx, http.MethodDelete, recordPath(zoneID, recordID), nil, nil))
}

func recordPath(zoneID, recordID string) string {
	return fmt.Sprintf("zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(recordID))
}

// CheckPropagation resolves the record name through public DNS, retryable until the expected content shows up.
func (c *Client) CheckPropagation(ctx context.Context, zoneID string, rec dns.Record) error {
	name := ensureTrailingDot(rec.Name)
	switch rec.Type {
	case dns.RecordA, dns.RecordAAAA:
		addrs, err := c.resolve.LookupHost(ctx, name)
		if err != nil {
			return apperrs.Retryable(fmt.Errorf("resolve %s: %w", rec.Name, err))
		}
		for _, a := range addrs {
			if strings.EqualFold(a, rec.Content) {
				return nil
			}
		}
		return apperrs.Retryable(fmt.Errorf("%s not propagated: resolved %v, want %s", rec.Name, addrs, rec.Content))
	case dns.RecordCNAME:
		target, err := c.resolve.LookupCNAME(ctx, name)
		if err != nil {
			return apperrs.Retryable(fmt.Errorf("resolve %s: %w", rec.Name, err))
		}
		if strings.EqualFold(strings.TrimSuffix(target, "."), strings.TrimSuffix(rec.Content, ".")) {
			return nil
		}
		return apperrs.Retryable(fmt.Errorf("%s not propagated: resolved %s, want %s", rec.Name, target, rec.Content))
	case dns.RecordTXT:
		values, err := c.resolve.LookupTXT(ctx, name)
		if err != nil {
			return apperrs.Retryable(fmt.Errorf("resolve %s: %w", rec.Name, err))
		}
		for _, v := range values {
			if v == rec.Content {
				return nil
			}
		}
		return apperrs.Retryable(fmt.Errorf("%s not propagated: %v", rec.Name, values))
	default:
		return fmt.Errorf("%w: unsupported record type %q", apperrs.ErrInvalid, rec.Type)
	}
}

// record is a DNS record as Cloudflare answers it: what was written, and its id.
type record struct {
	ID string `json:"id"`
	recordBody
}

func (r record) in(zoneID string) dns.Record {
	return dns.Record{
		ID: r.ID, ZoneID: zoneID, Type: dns.RecordType(r.Type), Name: r.Name, Content: r.Content, TTL: r.TTL, Proxied: r.Proxied,
	}
}

type recordBody struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied bool   `json:"proxied"`
}

// apiResponse is the Cloudflare v4 envelope: success plus either an errors
// array or a result payload.
type apiResponse struct {
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
}

// do performs an authenticated request, decodes the answer's result into result unless it is nil, and maps Cloudflare
// errors to the platform sentinels (unauthorized/not found/retryable).
// A 401 or 403 asks reresolve for a fresh token once and sends the request again with it.
func (c *Client) do(ctx context.Context, method, path string, body, result any) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		payload = b
	}
	status, respBody, err := c.sendFresh(ctx, method, path, payload)
	if err != nil {
		return err
	}
	var out apiResponse
	if err := json.Unmarshal(respBody, &out); err != nil {
		return fmt.Errorf("decode cloudflare response: %w", err)
	}
	if !out.Success {
		return fmt.Errorf("%w (%s %s)", mapAPIError(status, out.Errors), method, strings.SplitN(path, "?", 2)[0])
	}
	if status >= 300 {
		return apperrs.Retryable(fmt.Errorf("cloudflare %s %s: unexpected status %d", method, path, status))
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(out.Result, result); err != nil {
		return fmt.Errorf("decode the result of cloudflare %s %s: %w", method, strings.SplitN(path, "?", 2)[0], err)
	}
	return nil
}

// sendFresh is send, once more with the token read again from its secret manager when Cloudflare refuses the one held.
func (c *Client) sendFresh(ctx context.Context, method, path string, payload []byte) (status int, respBody []byte, err error) {
	status, respBody, err = c.send(ctx, method, path, payload, c.token)
	if err != nil || status != http.StatusUnauthorized && status != http.StatusForbidden {
		return status, respBody, err
	}
	fresh, ok := c.refreshToken(ctx)
	if !ok {
		return status, respBody, nil
	}
	return c.send(ctx, method, path, payload, fresh)
}

func (c *Client) refreshToken(ctx context.Context) (string, bool) {
	if c.reresolve == nil {
		return "", false
	}
	return c.reresolve(ctx, c.token)
}

// send makes one authenticated request and reads the whole response.
func (c *Client) send(ctx context.Context, method, path string, payload []byte, token string) (status int, respBody []byte, err error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	u := *c.base
	pathPart, queryPart, _ := strings.Cut(strings.TrimPrefix(path, "/"), "?")
	u.Path = strings.TrimSuffix(c.base.Path, "/") + "/" + pathPart
	u.RawQuery = queryPart
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpc.Do(req)
	if err != nil {
		return 0, nil, apperrs.Retryable(fmt.Errorf("cloudflare %s %s: %w", method, path, err))
	}
	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()
	respBody, err = io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, apperrs.Retryable(fmt.Errorf("read cloudflare response: %w", err))
	}
	return resp.StatusCode, respBody, nil
}

func mapAPIError(status int, errs []struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}) error {
	msg := "cloudflare api error"
	if len(errs) > 0 {
		msg = fmt.Sprintf("cloudflare: %s", errs[0].Message)
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		// Not ErrUnauthorized: that maps to HTTP 401, which the web client treats as an expired session and logs out.
		return fmt.Errorf("%w: Cloudflare rejected the connected token — %s", apperrs.ErrInvalid, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", apperrs.ErrNotFound, msg)
	case http.StatusBadRequest:
		return fmt.Errorf("%w: %s", apperrs.ErrInvalid, msg)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", apperrs.ErrConflict, msg)
	default:
		return apperrs.Retryable(fmt.Errorf("%s", msg))
	}
}

func ensureTrailingDot(name string) string {
	if strings.HasSuffix(name, ".") {
		return name
	}
	return name + "."
}

func mustParse(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}
