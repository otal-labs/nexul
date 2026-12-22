package backups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// checksumKey is the object metadata a backup's sha256 travels under, so a fresh instance can check a download.
const checksumKey = "Sha256"

// s3Bucket is the backups under one prefix of an S3-compatible bucket.
type s3Bucket struct {
	client *minio.Client
	bucket string
	prefix string
	// stalled is how long a copy may stand still on its way.
	stalled time.Duration
}

// stalledAfter ends a transfer no byte of which has moved for that long: a dead peer would otherwise hold it for hours.
const stalledAfter = 5 * time.Minute

var errStalled = errors.New("the bucket stopped answering: nothing moved for five minutes")

// untilStalled runs transfer until it ends or nothing has passed through moving for that long.
func untilStalled(ctx context.Context, after time.Duration, transfer func(ctx context.Context, moving passing) error) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	timer := time.AfterFunc(after, func() {
		defer logging.Recover(slog.Default(), "stalled transfer")
		stop(errStalled)
	})
	defer timer.Stop()
	err := transfer(ctx, func() { timer.Reset(after) })
	if err != nil && errors.Is(context.Cause(ctx), errStalled) {
		return errStalled
	}
	return err
}

// passing hears of every piece of a copy that is read or written.
type passing func()

func (p passing) Read(b []byte) (int, error) { p(); return len(b), nil }

func (p passing) Write(b []byte) (int, error) { p(); return len(b), nil }

// dialS3 opens the bucket the settings name; nothing is sent until the first call.
func dialS3(st Settings) (Bucket, error) {
	u, err := url.Parse(st.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse endpoint: %w", err)
	}
	secure := u.Scheme == "https"
	tr, err := minio.DefaultTransport(secure)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", u.Host, err)
	}
	tr.DialContext = netguard.OutboundDialer(30*time.Second, netguard.SetByAdmin).DialContext
	client, err := minio.New(u.Host, &minio.Options{
		Creds:     credentials.NewStaticV4(st.AccessKeyID, st.SecretAccessKey, ""),
		Secure:    secure,
		Region:    st.Region,
		Transport: endsOnRefusal{tr},
	})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", u.Host, err)
	}
	return &s3Bucket{client: client, bucket: st.Bucket, prefix: st.Prefix, stalled: stalledAfter}, nil
}

// endsOnRefusal ends the call a refused dial belongs to: the client would retry it ten times, and the rule stays the same.
type endsOnRefusal struct{ http.RoundTripper }

type endKey struct{}

func (t endsOnRefusal) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.RoundTripper.RoundTrip(req)
	if rule := netguard.RuleOf(err); rule != "" {
		err = fmt.Errorf("%w: the storage's address is %s", netguard.ErrRefused, rule)
		if end, ok := req.Context().Value(endKey{}).(context.CancelCauseFunc); ok {
			end(err)
		}
	}
	return res, err
}

// call is ctx for one operation on the bucket; finish releases it and puts the refusal that ended it in err.
func call(ctx context.Context) (_ context.Context, finish func(err *error)) {
	ctx, end := context.WithCancelCause(ctx)
	return context.WithValue(ctx, endKey{}, end), func(err *error) {
		if cause := context.Cause(ctx); errors.Is(cause, netguard.ErrRefused) {
			*err = cause
		}
		end(nil)
	}
}

func (b *s3Bucket) key(name string) string {
	return path.Join(b.prefix, name)
}

func (b *s3Bucket) Put(ctx context.Context, name, file, sha256 string) (err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
	return untilStalled(ctx, b.stalled, func(ctx context.Context, moving passing) error {
		_, err := b.client.FPutObject(ctx, b.bucket, b.key(name), file, minio.PutObjectOptions{
			ContentType:  "application/vnd.sqlite3",
			UserMetadata: map[string]string{checksumKey: sha256},
			Progress:     moving,
		})
		return err
	})
}

// Get streams the object into file itself: the client's own file download keeps a part file beside a download that
// failed, and a copy as large as the database must not stay on the database's disk.
func (b *s3Bucket) Get(ctx context.Context, name, file string) (sha256 string, err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
	err = untilStalled(ctx, b.stalled, func(ctx context.Context, moving passing) error {
		sha256, err = b.download(ctx, name, file, moving)
		return err
	})
	return sha256, err
}

func (b *s3Bucket) download(ctx context.Context, name, file string, moving passing) (string, error) {
	obj, err := b.client.GetObject(ctx, b.bucket, b.key(name), minio.GetObjectOptions{})
	if err != nil {
		return "", err
	}
	defer func() { _ = obj.Close() }() //nolint:errcheck // best-effort: the read below already reported what failed
	info, err := obj.Stat()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", fmt.Errorf("create the download's directory: %w", err)
	}
	out, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create the download: %w", err)
	}
	if _, err := io.Copy(out, io.TeeReader(obj, moving)); err != nil {
		_ = out.Close()     //nolint:errcheck // best-effort: the copy's error is the one to report
		_ = os.Remove(file) //nolint:errcheck // best-effort: a partial download must not stay
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(file) //nolint:errcheck // best-effort: a partial download must not stay
		return "", fmt.Errorf("write the download: %w", err)
	}
	for k, v := range info.UserMetadata {
		if strings.EqualFold(k, checksumKey) {
			return v, nil
		}
	}
	return "", nil
}

// List leaves out what is not named like a backup, so a bucket shared with other files loses none of them to retention.
func (b *s3Bucket) List(ctx context.Context) (out []Object, err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
	dir := ""
	if b.prefix != "" {
		dir = b.prefix + "/"
	}
	// The channel is read to its end even after an error, or the client's lister never stops.
	for o := range b.client.ListObjects(ctx, b.bucket, minio.ListObjectsOptions{Prefix: dir}) {
		if o.Err != nil {
			err = o.Err
			continue
		}
		name := strings.TrimPrefix(o.Key, dir)
		if _, _, ok := ParseName(name); ok {
			out = append(out, Object{Name: name, Size: o.Size})
		}
	}
	return out, err
}

func (b *s3Bucket) Delete(ctx context.Context, name string) (err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
	return b.client.RemoveObject(ctx, b.bucket, b.key(name), minio.RemoveObjectOptions{})
}
