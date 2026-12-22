// Package outboundtest is an MCP server with a browser sign-in for tests, its own authorization server included.
package outboundtest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Server is an MCP server whose one tool, find, answers only the newest access token it gave.
type Server struct {
	URL string

	mu        sync.Mutex
	n         int
	access    string
	refresh   string
	challenge string
	revoked   []string
	// Lifetime is what it says of an access token, in seconds.
	Lifetime int
	// Refreshes counts the tokens traded for a refresh token.
	Refreshes int
}

// New serves one until the test ends.
func New(t *testing.T) *Server {
	t.Helper()
	s := &Server{Lifetime: 3600}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	s.URL = srv.URL + "/mcp"

	reply := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("answer: %v", err)
		}
	}
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{"resource": s.URL, "authorization_servers": []string{srv.URL}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token", "registration_endpoint": srv.URL + "/register",
			"revocation_endpoint": srv.URL + "/revoke", "response_types_supported": []string{"code"}, "code_challenge_methods_supported": []string{"S256"},
		})
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("register: %v", err)
		}
		in["client_id"], in["client_secret"] = "client-1", "client-secret-0123456789"
		reply(w, http.StatusCreated, in)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		status, answer := s.token(r)
		reply(w, status, answer)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.revoked = append(s.revoked, r.PostFormValue("token"))
		s.mu.Unlock()
		reply(w, http.StatusOK, map[string]any{})
	})
	tools := sdk.NewServer(&sdk.Implementation{Name: "fake", Version: "1"}, nil)
	tools.AddTool(&sdk.Tool{Name: "find", Description: "Finds issues.", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "three issues"}}}, nil
	})
	h := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return tools }, &sdk.StreamableHTTPOptions{Stateless: true})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		in := s.access != "" && r.Header.Get("Authorization") == "Bearer "+s.access
		s.mu.Unlock()
		if !in {
			w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+srv.URL+`/.well-known/oauth-protected-resource/mcp"`)
			http.Error(w, "sign in", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
	return s
}

// token gives the next pair of tokens, holding a code to its PKCE challenge and a refresh token to one use.
func (s *Server) token(r *http.Request) (int, map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, secret, inHeader := r.BasicAuth()
	if !inHeader {
		id, secret = r.PostFormValue("client_id"), r.PostFormValue("client_secret")
	}
	if id != "client-1" || secret != "client-secret-0123456789" || r.PostFormValue("resource") != s.URL {
		return http.StatusUnauthorized, map[string]any{"error": "invalid_client"}
	}
	switch r.PostFormValue("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		if r.PostFormValue("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != s.challenge {
			return http.StatusBadRequest, map[string]any{"error": "invalid_grant"}
		}
	case "refresh_token":
		if s.refresh == "" || r.PostFormValue("refresh_token") != s.refresh {
			return http.StatusBadRequest, map[string]any{"error": "invalid_grant"}
		}
		s.Refreshes++
	default:
		return http.StatusBadRequest, map[string]any{"error": "unsupported_grant_type"}
	}
	s.n++
	s.access, s.refresh = fmt.Sprintf("outside-access-token-%04d", s.n), fmt.Sprintf("outside-refresh-token-%04d", s.n)
	return http.StatusOK, map[string]any{"access_token": s.access, "refresh_token": s.refresh, "token_type": "Bearer", "expires_in": s.Lifetime}
}

// Approve is a person signing in on page, and returns the state their browser comes back with, beside the code "good".
func (s *Server) Approve(t *testing.T, page string) (state string) {
	t.Helper()
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.challenge = u.Query().Get("code_challenge")
	return u.Query().Get("state")
}

// End makes the server forget every token, as when the account's owner ends the app's access there.
func (s *Server) End() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access, s.refresh = "", ""
}

// Refuse makes it refuse the access token it gave, but still take its refresh token.
func (s *Server) Refuse() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = ""
}

// Revoked lists the tokens it was told to end.
func (s *Server) Revoked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.revoked)
}

// Refreshed is how many times a token was refreshed.
func (s *Server) Refreshed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Refreshes
}
