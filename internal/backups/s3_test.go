package backups

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

func TestUntilStalled_EndsOnlyWhatStandsStill(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		pieces int
		want   error
	}{
		{name: "a piece every four minutes for an hour", pieces: 15},
		{name: "nothing moves", want: errStalled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				err := untilStalled(t.Context(), stalledAfter, func(ctx context.Context, moving passing) error {
					for range tt.pieces {
						time.Sleep(4 * time.Minute)
						n, err := moving.Read(make([]byte, 7))
						assert.Equal(t, 7, n)
						assert.NoError(t, err)
						if ctx.Err() != nil {
							return ctx.Err()
						}
					}
					if tt.pieces > 0 {
						return nil
					}
					<-ctx.Done()
					return ctx.Err()
				})
				require.Equal(t, tt.want, err)
				assert.LessOrEqual(t, time.Since(start), time.Hour)
				if tt.want != nil {
					assert.Equal(t, stalledAfter, time.Since(start))
				}
			})
		})
	}
}

// slowPeer takes 64 KiB of a request's body a minute, then answers.
type slowPeer struct{}

func (slowPeer) RoundTrip(r *http.Request) (*http.Response, error) {
	for {
		_, err := io.CopyN(io.Discard, r.Body, 64<<10)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(time.Minute):
		}
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Etag": {`"e"`}}, Body: http.NoBody, Request: r}, nil
}

func TestS3Bucket_ASlowUpload_IsNotTakenForAStalledOne(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "copy.db")
	require.NoError(t, os.WriteFile(file, make([]byte, 1<<20), 0o600))
	synctest.Test(t, func(t *testing.T) {
		client, err := minio.New("s3.example.com", &minio.Options{
			Creds: credentials.NewStaticV4("AKIAEXAMPLE", "s3cret", ""), Secure: true, Region: "us-east-1", Transport: slowPeer{},
		})
		require.NoError(t, err)
		b := &s3Bucket{client: client, bucket: "acme", stalled: stalledAfter}
		start := time.Now()

		require.NoError(t, b.Put(t.Context(), "copy", file, "sum"))

		assert.Greater(t, time.Since(start), 2*stalledAfter)
	})
}

// The real client on a peer that takes a request and never answers it: its own transport would wait for hours.
func TestS3Bucket_APeerThatStopsAnswering_EndsTheTransfer(t *testing.T) {
	t.Parallel()
	gone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // the upload being cut off is what is tested
		if r.Method != http.MethodPut {
			w.Header().Set("Last-Modified", "Sun, 01 Mar 2026 02:00:00 GMT")
			w.Header().Set("Content-Length", "1000")
		}
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("the start of a copy")) //nolint:errcheck // as above
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		if r.Method != http.MethodHead {
			<-gone
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(gone) })
	opened, err := dialS3(Settings{Endpoint: srv.URL, Region: "us-east-1", Bucket: "acme", AccessKeyID: "AKIAEXAMPLE", SecretAccessKey: "s3cret"})
	require.NoError(t, err)
	b, ok := opened.(*s3Bucket)
	require.True(t, ok)
	require.Equal(t, stalledAfter, b.stalled)
	b.stalled = 200 * time.Millisecond
	file := filepath.Join(t.TempDir(), "copy.db")
	require.NoError(t, os.WriteFile(file, make([]byte, 1<<20), 0o600))

	require.ErrorIs(t, b.Put(t.Context(), "copy", file, "sum"), errStalled)

	into := filepath.Join(t.TempDir(), "download.db")
	_, err = b.Get(t.Context(), "copy", into)
	require.ErrorIs(t, err, errStalled)
	assert.NoFileExists(t, into)
}

// The bubble's clock moves only while a call sleeps between tries, so an unmoved clock is a call that never retried.
func TestDialS3_ARefusedAddress_IsTriedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b, err := dialS3(Settings{Endpoint: "https://169.254.0.1", Region: "x", Bucket: "acme-backups", AccessKeyID: "a", SecretAccessKey: "b"})
		require.NoError(t, err)
		start := time.Now()

		_, err = b.List(t.Context())

		require.ErrorIs(t, err, netguard.ErrRefused)
		assert.Zero(t, time.Since(start))
	})
}
