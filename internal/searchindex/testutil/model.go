// Package testutil is a stand-in for the address search by meaning asks: it speaks the OpenAI format, and texts about
// the same thing get vectors that point the same way.
package testutil

import (
	"encoding/json"
	"hash/fnv"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// topics are the words the stand-in knows to mean the same.
var topics = [][]string{
	{"fingerprint", "passkeys", "biometric"},
	{"invoice", "billing", "payment"},
	{"outage", "downtime", "crash"},
}

// Model answers POST /v1/embeddings until Set changes how.
type Model struct {
	// URL is its address up to the version.
	URL string

	mu    sync.Mutex
	set   Answer
	texts []string
	keys  []string
}

// Answer is how the stand-in behaves; the zero value answers each text at once with 16 numbers.
type Answer struct {
	// Status fails every call when it is not 0.
	Status int
	// Refuse fails with 400 a call holding a text that contains it.
	Refuse string
	// Zero answers a text that contains it with nothing but zeros.
	Zero string
	// Hold keeps every call waiting until it closes.
	Hold <-chan struct{}
	// Dims is how many numbers it answers with, 16 when 0.
	Dims int
	// Before runs ahead of each answer.
	Before func()
}

// NewModel starts the stand-in for the test's length.
func NewModel(t *testing.T) *Model {
	t.Helper()
	m := &Model{}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	m.URL = srv.URL + "/v1"
	return m
}

// Set changes how the next calls are answered.
func (m *Model) Set(a Answer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.set = a
}

// Sent returns every text it was sent, and forgets them.
func (m *Model) Sent() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	sent := m.texts
	m.texts = nil
	return sent
}

// Keys returns the bearer of every call so far.
func (m *Model) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.keys...)
}

func (m *Model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string   `json:"model"`
		Input []string `json:"input"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || r.URL.Path != "/v1/embeddings" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	m.mu.Lock()
	a := m.set
	m.texts = append(m.texts, req.Input...)
	m.keys = append(m.keys, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	m.mu.Unlock()
	if a.Hold != nil {
		select {
		case <-a.Hold:
		case <-r.Context().Done():
			return
		}
	}
	if a.Before != nil {
		a.Before()
	}
	if a.Refuse != "" && strings.Contains(strings.Join(req.Input, " "), a.Refuse) {
		a.Status = http.StatusBadRequest
	}
	if a.Status != 0 {
		w.WriteHeader(a.Status)
		_, _ = w.Write([]byte(`{"error":{"message":"refused for ` + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") + `"}}`)) //nolint:errcheck // the test reads what arrived
		return
	}
	type one struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	}
	data := make([]one, len(req.Input))
	for i, text := range req.Input {
		data[i] = one{Index: i, Embedding: vector(text, a.Dims)}
		if a.Zero != "" && strings.Contains(text, a.Zero) {
			clear(data[i].Embedding)
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data}) //nolint:errcheck // the test reads what arrived
}

func vector(text string, dims int) []float32 {
	if dims == 0 {
		dims = 16
	}
	v := make([]float32, dims)
	v[len(topics)] = 0.1
	for _, word := range strings.Fields(strings.ToLower(text)) {
		known := false
		for i, topic := range topics {
			for _, w := range topic {
				if strings.Contains(word, w) {
					v[i], known = v[i]+3, true
				}
			}
		}
		if known {
			continue
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(word))
		v[len(topics)+int(h.Sum32()%uint32(dims-len(topics)))] += 0.3
	}
	return v
}
