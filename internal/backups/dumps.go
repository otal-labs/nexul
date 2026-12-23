package backups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"strings"

	"github.com/minio/minio-go/v7"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// dumpsFolder holds the dumps of stacks' databases beside the instance's own backups (ADR 0505), out of their list and their
// retention, which read only the names above it. A folder in it carries the instance's id, as a backup's name does.
const dumpsFolder = "databases"

// HasBucket reports whether a bucket is saved. Which one it is stays with whoever may read the instance's settings.
func (s *Service) HasBucket(ctx context.Context) (bool, error) {
	st, err := s.cfg.Repo.Settings(ctx)
	return st.Configured(), err
}

// PutDump stores size bytes of r in the instance's bucket and returns the object's name. Bytes that do not add up to sum fail
// the upload at its last one, so no object is made of them.
func (s *Service) PutDump(ctx context.Context, file, sum string, size int64, r io.Reader) (string, error) {
	st, bucket, err := s.dumpBucket(ctx)
	if err != nil {
		return "", err
	}
	object := path.Join(dumpsFolder, st.InstanceID, file)
	return object, bucket.putStream(ctx, object, sum, size, &summedReader{r: r, sum: sha256.New(), want: sum, left: size})
}

// OpenDump reads a dump back, with how long it is.
func (s *Service) OpenDump(ctx context.Context, object string) (io.ReadCloser, int64, error) {
	_, bucket, err := s.dumpBucket(ctx)
	if err != nil {
		return nil, 0, err
	}
	return bucket.openStream(ctx, object)
}

// DeleteDump deletes a dump this instance made. After a restore of the instance its older dumps are another instance's too,
// which may still be running, so those stay.
func (s *Service) DeleteDump(ctx context.Context, object string) error {
	st, bucket, err := s.dumpBucket(ctx)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(object, path.Join(dumpsFolder, st.InstanceID)+"/") {
		return nil
	}
	return bucket.Delete(ctx, object)
}

// streamBucket is a bucket that takes and gives an object as it comes, with no file of it on the server.
type streamBucket interface {
	Bucket
	putStream(ctx context.Context, name, sha256 string, size int64, r io.Reader) error
	openStream(ctx context.Context, name string) (io.ReadCloser, int64, error)
}

func (s *Service) dumpBucket(ctx context.Context) (Settings, streamBucket, error) {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return st, nil, err
	}
	if !st.Configured() {
		return st, nil, fmt.Errorf("%w: the instance has no backup bucket", apperrs.ErrInvalid)
	}
	bucket, err := s.dial(ctx, st)
	if err != nil {
		return st, nil, err
	}
	streams, ok := bucket.(streamBucket)
	if !ok {
		return st, nil, errors.New("this bucket takes no streams")
	}
	return st, streams, nil
}

func (b *s3Bucket) putStream(ctx context.Context, name, sum string, size int64, r io.Reader) (err error) {
	ctx, finish := call(ctx)
	defer finish(&err)
	return untilStalled(ctx, b.stalled, func(ctx context.Context, moving passing) error {
		_, err := b.client.PutObject(ctx, b.bucket, b.key(name), r, size, minio.PutObjectOptions{
			ContentType: "application/gzip", UserMetadata: map[string]string{checksumKey: sum}, Progress: moving,
		})
		return err
	})
}

func (b *s3Bucket) openStream(ctx context.Context, name string) (_ io.ReadCloser, size int64, err error) {
	ctx, finish := call(ctx)
	obj, err := b.client.GetObject(ctx, b.bucket, b.key(name), minio.GetObjectOptions{})
	if err != nil {
		finish(&err)
		return nil, 0, err
	}
	info, err := obj.Stat()
	if err != nil {
		_ = obj.Close() //nolint:errcheck // the stat already said what is wrong
		finish(&err)
		return nil, 0, err
	}
	return openObject{obj, finish}, info.Size, nil
}

// openObject ends its call as it is closed.
type openObject struct {
	*minio.Object
	finish func(*error)
}

func (o openObject) Close() error {
	err := o.Object.Close()
	o.finish(&err)
	return err
}

// summedReader fails its last read unless everything read adds up to want.
type summedReader struct {
	r    io.Reader
	sum  hash.Hash
	want string
	left int64
}

func (s *summedReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	_, _ = s.sum.Write(p[:n])
	s.left -= int64(n)
	if s.left <= 0 && n > 0 && hex.EncodeToString(s.sum.Sum(nil)) != s.want {
		return 0, errors.New("the dump broke on its way: its checksum differs")
	}
	if errors.Is(err, io.EOF) && s.left > 0 {
		return n, errors.New("the dump broke off on its way")
	}
	return n, err
}
