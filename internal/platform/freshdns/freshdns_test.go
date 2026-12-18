package freshdns

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

type fixed struct {
	addrs []string
	err   error
	calls int
}

func (f *fixed) LookupHost(context.Context, string) ([]string, error) {
	f.calls++
	return f.addrs, f.err
}

func TestResolver_LookupHost(t *testing.T) {
	tests := []struct {
		name         string
		public       *fixed
		system       *fixed
		want         []string
		wantErr      bool
		systemCalled bool
	}{
		{"public answers first", &fixed{addrs: []string{"1.2.3.4"}}, &fixed{addrs: []string{"9.9.9.9"}}, []string{"1.2.3.4"}, false, false},
		{"a private name falls back to the host", &fixed{err: errors.New("no such host")}, &fixed{addrs: []string{"10.0.0.5"}}, []string{"10.0.0.5"}, false, true},
		{"an empty public answer falls back", &fixed{}, &fixed{addrs: []string{"10.0.0.5"}}, []string{"10.0.0.5"}, false, true},
		{"neither knows it", &fixed{err: errors.New("no such host")}, &fixed{err: errors.New("no such host")}, nil, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Resolver{Public: tt.public, System: tt.system}
			got, err := r.LookupHost(t.Context(), "nexul.example.com")
			if tt.wantErr {
				require.Error(t, err)
				assert.Equal(t, tt.systemCalled, tt.system.calls > 0)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.systemCalled, tt.system.calls > 0)
		})
	}
}

func TestResolver_ClientDialsTheResolvedAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }))
	t.Cleanup(srv.Close)
	host, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)
	r := &Resolver{Public: &fixed{addrs: []string{host}}, System: &fixed{err: errors.New("unused")}}

	resp, err := r.Client(5 * time.Second).Get("http://nexul.example.com:" + port + "/")
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	assert.Equal(t, http.StatusTeapot, resp.StatusCode)
}

// TestResolver_ClientRefusesLinkLocal: setup's instance-URL check dials the URL the person setting up pastes, so a name
// or a literal on link-local, where the metadata service answers, is refused at the dial (ADR 0329).
func TestResolver_ClientRefusesLinkLocal(t *testing.T) {
	r := &Resolver{Public: &fixed{addrs: []string{"169.254.169.254"}}, System: &fixed{err: errors.New("unused")}}
	for _, u := range []string{"http://nexul.example.com/", "http://169.254.169.254/"} {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		require.NoError(t, err)
		resp, err := r.Client(3 * time.Second).Do(req)
		cancel()
		if err == nil {
			_ = resp.Body.Close() //nolint:errcheck // a close error says nothing about what the test checks
		}
		require.ErrorIs(t, err, netguard.ErrRefused, u)
	}
}
