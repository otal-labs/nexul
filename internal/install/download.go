package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/release"
)

// releaseAsset downloads name from the tag's release into dest, refusing it unless it matches the release's
// checksums.txt and that file's signature.
func (h *Host) releaseAsset(ctx context.Context, tag, name, dest string) error {
	sums, err := h.releaseSums(ctx, tag)
	if err != nil {
		return err
	}
	base := h.ReleaseURL + "/" + tag + "/"
	want, ok := sums[name]
	if !ok {
		return fmt.Errorf("%s%s lists no checksum for %s", base, release.ChecksumsFile, name)
	}
	return h.downloadVerified(ctx, base+name, dest, want)
}

// releaseSums reads a release's checksums once their signature checks out. A release from before signing has none, which
// is said once; only a person who names one gets here with it, since the newest release is never older than this binary.
func (h *Host) releaseSums(ctx context.Context, tag string) (map[string]string, error) {
	base := h.ReleaseURL + "/" + tag + "/"
	checksums, err := h.fetchSmall(ctx, base+release.ChecksumsFile)
	if err != nil {
		return nil, err
	}
	if !release.Signed(tag) {
		if !h.unsignedSaid {
			h.printf("\n  %s is from before releases were signed: it is checked against its checksums only.\n  ", tag)
		}
		h.unsignedSaid = true
		return release.ParseChecksums(string(checksums)), nil
	}
	signature, err := h.fetchSmall(ctx, base+release.SignatureFile)
	if err != nil {
		return nil, fmt.Errorf("%w %s: its signature could not be read: %w", release.ErrUntrusted, tag, err)
	}
	return release.VerifyChecksums(h.ReleaseKeys, tag, checksums, signature)
}

// fetchSmall reads a text file of at most 1 MB.
func (h *Host) fetchSmall(ctx context.Context, url string) ([]byte, error) {
	body, err := h.get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }() //nolint:errcheck // read-only response body
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	return data, nil
}

// assetName is a release binary's file name for this host, e.g. nexul-runner-linux-amd64 or nexul-windows-amd64.exe.
func (h *Host) assetName(binary string) string {
	name := fmt.Sprintf("%s-%s-%s", binary, h.GOOS, h.GOARCH)
	if h.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// fetchChecksum reads a sha256sum-format file and returns the digest listed for name.
func (h *Host) fetchChecksum(ctx context.Context, url, name string) (string, error) {
	data, err := h.fetchSmall(ctx, url)
	if err != nil {
		return "", err
	}
	sum, ok := release.ParseChecksums(string(data))[name]
	if !ok {
		return "", fmt.Errorf("%s lists no checksum for %s", url, name)
	}
	return sum, nil
}

// downloadVerified writes url to dest (0755) only once its sha256 matches want; the old file stays until then.
func (h *Host) downloadVerified(ctx context.Context, url, dest, want string) error {
	tmp := dest + ".download"
	if err := h.download(ctx, url, tmp, 0o755); err != nil {
		return err
	}
	got, err := fileSHA256(tmp)
	if err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if got != want {
		return errors.Join(fmt.Errorf("checksum mismatch for %s: got %s, want %s", url, got, want), os.Remove(tmp))
	}
	return replaceFile(tmp, dest)
}

// replaceFile moves src over dest. Windows refuses to overwrite a running executable but lets it be renamed, so
// there dest is first moved aside to dest.old, which the next replace clears.
func replaceFile(src, dest string) error {
	err := os.Rename(src, dest)
	if err == nil || runtime.GOOS != "windows" {
		return wrapInstall(dest, err)
	}
	old := dest + ".old"
	_ = os.Remove(old) //nolint:errcheck // a leftover from the previous replace, or nothing
	if err := os.Rename(dest, old); err != nil {
		return wrapInstall(dest, err)
	}
	return wrapInstall(dest, os.Rename(src, dest))
}

func wrapInstall(dest string, err error) error {
	if err != nil {
		return fmt.Errorf("install %s: %w", dest, err)
	}
	return nil
}

func (h *Host) download(ctx context.Context, url, dest string, mode os.FileMode) error {
	body, err := h.get(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }() //nolint:errcheck // read-only response body
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(dest), err)
	}
	f, err := osfile.Create(dest, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", dest, err)
	}
	_, copyErr := io.Copy(f, body)
	if err := errors.Join(copyErr, f.Sync(), f.Close()); err != nil {
		return errors.Join(fmt.Errorf("download %s: %w", url, err), os.Remove(dest))
	}
	return nil
}

// downloadAttempts covers a release host's brief outage: GitHub answers 5xx for a minute now and then.
const downloadAttempts = 3

// get retries a failed connection or a 5xx/429 answer, waiting a little longer each time; any other status is final.
func (h *Host) get(ctx context.Context, url string) (io.ReadCloser, error) {
	for attempt := 1; ; attempt++ {
		body, retry, err := h.getOnce(ctx, url)
		if err == nil || !retry || attempt == downloadAttempts {
			return body, err
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(err, ctx.Err())
		case <-time.After(time.Duration(attempt) * h.PollInterval):
		}
	}
}

func (h *Host) getOnce(ctx context.Context, url string) (io.ReadCloser, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, fmt.Errorf("build request for %s: %w", url, err)
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return nil, ctx.Err() == nil, fmt.Errorf("download %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close() //nolint:errcheck // the error below is what matters
		retry := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests
		return nil, retry, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return resp.Body, false, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a file opened only to read has nothing to flush on close
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
