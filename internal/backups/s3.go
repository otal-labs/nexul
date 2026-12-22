package backups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// checksumKey is the object metadata a backup's sha256 travels under, so a fresh instance can check a download.
const checksumKey = "Sha256"

// s3Bucket is the backups under one prefix of an S3-compatible bucket.
type s3Bucket struct {
	client *minio.Client
	bucket string
	prefix string
}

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
	return &s3Bucket{client: client, bucket: st.Bucket, prefix: st.Prefix}, nil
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
	_, err = b.client.FPutObject(ctx, b.bucket, b.key(name), file, minio.PutObjectOptions{
		ContentType:  "application/vnd.sqlite3",
		UserMetadata: map[string]string{checksumKey: sha256},
	})
	return err
}

// Get streams the object into file itself: the client's own file download keeps a part file beside a download that
// failed, and a copy as large as the database must not stay on the database's disk.
func (b *s3Bucket) Get(ctx context.Context, name, file string) (_ string, err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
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
	if _, err := io.Copy(out, obj); err != nil {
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
