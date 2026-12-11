package email_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/mail"
)

// countingBody counts how much of a request's body was read.
type countingBody struct {
	r io.Reader
	n int
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func (f *fixture) postRaw(t *testing.T, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/inbound-email", body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	email.NewHandler(f.svc).PublicRoutes().ServeHTTP(rec, req)
	return rec
}

func TestReceiveRoute_ReadsNoMailUntilTheSwitchAndHeadersPass(t *testing.T) {
	fresh := func(f *fixture) string { return strconv.FormatInt(f.now.Unix(), 10) }
	for name, tc := range map[string]struct {
		off     bool
		headers func(f *fixture) map[string]string
		status  int
	}{
		"inbound off": {off: true, headers: func(*fixture) map[string]string { return nil }, status: http.StatusNotFound},
		"unsigned":    {headers: func(f *fixture) map[string]string { return map[string]string{"X-Nexul-Timestamp": fresh(f)} }, status: http.StatusUnauthorized},
		"a stale timestamp": {headers: func(*fixture) map[string]string {
			return map[string]string{"X-Nexul-Timestamp": "1", "X-Nexul-Signature": "sha256=" + strings.Repeat("0", 64)}
		}, status: http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			f, d, addr := inbound(t)
			if tc.off {
				_, err := f.svc.Update(onDevice(t.Context()), email.Patch{InboundEnabled: new(false)})
				require.NoError(t, err)
			}
			body := &countingBody{r: strings.NewReader(mailFrom("alice@example.com", "m@example.com", "hello"))}
			headers := tc.headers(f)
			if headers != nil {
				headers["X-Nexul-Recipient"] = addr
			}

			rec := f.postRaw(t, body, headers)

			assert.Equal(t, tc.status, rec.Code)
			assert.Zero(t, body.n, "the mail is never read")
			assert.Empty(t, d.filed)
		})
	}
}

func TestReceiveRoute_AnswersTooLargeForAMailOverTheCap(t *testing.T) {
	f, d, addr := inbound(t)

	rec := f.postRaw(t, strings.NewReader(strings.Repeat("x", mail.MaxInbound+1)), map[string]string{
		"X-Nexul-Timestamp": strconv.FormatInt(f.now.Unix(), 10), "X-Nexul-Recipient": addr, "X-Nexul-Signature": "sha256=" + strings.Repeat("0", 64),
	})

	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.Empty(t, d.filed)
}

func TestReceiveRoute_ForgedPostsNeverCrowdOutSignedMail(t *testing.T) {
	f, d, addr := inbound(t)
	raw := mailFrom("alice@example.com", "real@example.com", "the printer is on fire")
	ts := strconv.FormatInt(f.now.Unix(), 10)
	for range 100 {
		forged := f.postRaw(t, strings.NewReader(raw), map[string]string{
			"X-Nexul-Timestamp": ts, "X-Nexul-Recipient": addr, "X-Nexul-Signature": "sha256=" + strings.Repeat("ab", 32),
		})
		require.Equal(t, http.StatusUnauthorized, forged.Code)
	}

	real := signed(addr, raw, f.now, secret)
	rec := f.postRaw(t, real.Body, map[string]string{"X-Nexul-Timestamp": real.Timestamp, "X-Nexul-Recipient": real.Recipient, "X-Nexul-Signature": real.Signature})

	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Len(t, d.filed, 1)
}
