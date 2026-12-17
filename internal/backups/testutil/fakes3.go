// Package testutil holds the fake S3-compatible storage the backups tests, and a local check of the feature, run
// against; it keeps objects in memory and checks no signature.
package testutil

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type object struct {
	body     []byte
	meta     map[string]string
	modified time.Time
}

// FakeS3 serves one bucket: list, put, head, get and delete, path-style.
type FakeS3 struct {
	bucket string

	mu        sync.Mutex
	objects   map[string]object
	refusePut bool
}

// NewFakeS3 serves an empty bucket of the given name.
func NewFakeS3(bucket string) *FakeS3 {
	return &FakeS3{bucket: bucket, objects: map[string]object{}}
}

// Keys lists what the bucket holds, sorted.
func (f *FakeS3) Keys() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.objects))
	for k := range f.objects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Body returns an object's bytes, nil when the bucket has no such key.
func (f *FakeS3) Body(key string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.objects[key].body
}

// Set stores body under key, keeping whatever metadata the key already had.
func (f *FakeS3) Set(key string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.objects[key]
	o.body, o.modified = body, time.Now().UTC()
	f.objects[key] = o
}

// RefuseUploads answers every upload with AccessDenied while on, as a key without write access gets.
func (f *FakeS3) RefuseUploads(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusePut = on
}

func (f *FakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if bucket != f.bucket {
		s3Error(w, http.StatusNotFound, "NoSuchBucket", "The specified bucket does not exist")
		return
	}
	if key == "" {
		f.serveBucket(w, r)
		return
	}
	switch r.Method {
	case http.MethodPut:
		f.put(w, r, key)
	case http.MethodGet, http.MethodHead:
		f.get(w, r, key)
	case http.MethodDelete:
		f.mu.Lock()
		delete(f.objects, key)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		s3Error(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "The fake serves single-part objects only")
	}
}

func (f *FakeS3) serveBucket(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, ok := q["location"]; ok {
		writeXML(w, struct {
			XMLName xml.Name `xml:"LocationConstraint"`
		}{})
		return
	}
	type contents struct {
		Key          string
		LastModified string
		ETag         string
		Size         int
		StorageClass string
	}
	out := struct {
		XMLName     xml.Name `xml:"ListBucketResult"`
		Name        string
		Prefix      string
		KeyCount    int
		MaxKeys     int
		IsTruncated bool
		Contents    []contents
	}{Name: f.bucket, Prefix: q.Get("prefix"), MaxKeys: 1000}
	for _, key := range f.Keys() {
		rest, ok := strings.CutPrefix(key, out.Prefix)
		if !ok || (q.Get("delimiter") != "" && strings.Contains(rest, q.Get("delimiter"))) {
			continue
		}
		f.mu.Lock()
		o := f.objects[key]
		f.mu.Unlock()
		out.Contents = append(out.Contents, contents{
			Key: key, LastModified: o.modified.Format("2006-01-02T15:04:05.000Z"), ETag: `"fake"`, Size: len(o.body), StorageClass: "STANDARD",
		})
	}
	out.KeyCount = len(out.Contents)
	writeXML(w, out)
}

func (f *FakeS3) put(w http.ResponseWriter, r *http.Request, key string) {
	f.mu.Lock()
	refuse := f.refusePut
	f.mu.Unlock()
	if refuse {
		s3Error(w, http.StatusForbidden, "AccessDenied", "Access Denied.")
		return
	}
	body, err := readBody(r)
	if err != nil {
		s3Error(w, http.StatusBadRequest, "IncompleteBody", err.Error())
		return
	}
	meta := map[string]string{}
	for name, values := range r.Header {
		if strings.HasPrefix(name, "X-Amz-Meta-") {
			meta[name] = values[0]
		}
	}
	f.mu.Lock()
	f.objects[key] = object{body: body, meta: meta, modified: time.Now().UTC()}
	f.mu.Unlock()
	w.Header().Set("ETag", `"fake"`)
	w.WriteHeader(http.StatusOK)
}

func (f *FakeS3) get(w http.ResponseWriter, r *http.Request, key string) {
	f.mu.Lock()
	o, ok := f.objects[key]
	f.mu.Unlock()
	if !ok {
		s3Error(w, http.StatusNotFound, "NoSuchKey", "The specified key does not exist.")
		return
	}
	for name, value := range o.meta {
		w.Header().Set(name, value)
	}
	w.Header().Set("ETag", `"fake"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", o.modified, bytes.NewReader(o.body))
}

// readBody returns an upload's bytes; a signed streaming upload arrives as aws-chunked frames, "<hex size>;chunk-signature=..".
func readBody(r *http.Request) ([]byte, error) {
	if !strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") {
		return io.ReadAll(r.Body)
	}
	in := bufio.NewReader(r.Body)
	var out bytes.Buffer
	for {
		head, err := in.ReadString('\n')
		if err != nil {
			return nil, fmt.Errorf("read chunk header: %w", err)
		}
		size, err := strconv.ParseInt(strings.TrimSpace(strings.SplitN(head, ";", 2)[0]), 16, 64)
		if err != nil {
			return nil, fmt.Errorf("parse chunk size: %w", err)
		}
		if size == 0 {
			return out.Bytes(), nil
		}
		if _, err := io.CopyN(&out, in, size); err != nil {
			return nil, fmt.Errorf("read chunk: %w", err)
		}
		if _, err := in.Discard(2); err != nil {
			return nil, fmt.Errorf("read chunk end: %w", err)
		}
	}
}

func s3Error(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_ = xml.NewEncoder(w).Encode(struct { //nolint:errcheck // best-effort: a client that hung up gets nothing either way
		XMLName xml.Name `xml:"Error"`
		Code    string
		Message string
	}{Code: code, Message: message})
}

func writeXML(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(v) //nolint:errcheck // best-effort: a client that hung up gets nothing either way
}
