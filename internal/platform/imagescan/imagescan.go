// Package imagescan is what a scan of a stack's images answers, shared by the runner that scans and the deploy domain that
// keeps it (ADR 0545). Every text in it can come from an image a stranger made.
package imagescan

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	// MaxFindings is the most findings one scan keeps; Report.LeftOut counts the rest.
	MaxFindings = 1000
	// MaxContainers is the most containers one scan looks at.
	MaxContainers = 100
	// maxEncoded keeps a report under the 64 KB a runner's frame may take, once base64 has made it a third longer.
	maxEncoded = 40 << 10
	maxDecoded = 4 << 20

	maxID      = 64
	maxPackage = 200
	maxVersion = 120
	maxImage   = 255
	maxText    = 500
)

// Severity is how bad a vulnerability is, as its distribution or the public databases rate it.
type Severity string

const (
	Critical   Severity = "critical"
	High       Severity = "high"
	Medium     Severity = "medium"
	Low        Severity = "low"
	Negligible Severity = "negligible"
	Unknown    Severity = "unknown"
)

// Severities is every severity, the worst first.
var Severities = []Severity{Critical, High, Medium, Low, Negligible, Unknown}

// Finding is one known vulnerability of one package in one image, however many copies of the package the image holds.
type Finding struct {
	// Image is the image's name without its tag, so a finding stays the same one across deploys.
	Image     string   `json:"image" jsonschema:"The image, without its tag."`
	ID        string   `json:"id" jsonschema:"The vulnerability's id, such as CVE-2026-0001."`
	Package   string   `json:"package" jsonschema:"The package it is in."`
	Kind      string   `json:"kind,omitempty" jsonschema:"The package's kind, such as deb, apk, npm or go-module."`
	Installed string   `json:"installed" jsonschema:"The version the image has."`
	Fixed     string   `json:"fixed,omitempty" jsonschema:"The version that fixes it; absent while there is none."`
	Severity  Severity `json:"severity" jsonschema:"How bad it is."`
	URL       string   `json:"url,omitempty" jsonschema:"Where it is described."`
}

// Key names a finding within its stack.
type Key struct {
	Image   string `json:"image"`
	ID      string `json:"id"`
	Package string `json:"package"`
}

// Key is what makes f the same finding in the next scan: neither version is part of it.
func (f Finding) Key() Key { return Key{Image: f.Image, ID: f.ID, Package: f.Package} }

// Image is one image a scan looked at, or meant to. Image and Ref are empty for a container that could not be read, whose image
// the runner does not know.
type Image struct {
	Image string `json:"image" jsonschema:"The image, without its tag."`
	// Ref is what the container was started from, with its tag.
	Ref        string   `json:"ref" jsonschema:"The image with its tag, as the container was started from it."`
	Containers []string `json:"containers" jsonschema:"The containers that run it."`
	OS         string   `json:"os,omitempty" jsonschema:"The Linux distribution in it, when there is one."`
	Error      string   `json:"error,omitempty" jsonschema:"Why it could not be scanned."`
	// NotReached is one the scan had no time left for; the next scan starts with it.
	NotReached bool `json:"not_reached,omitempty" jsonschema:"True when the scan had no time left for it; the next one starts with it."`
}

// Report is a whole scan: the images, and what was found in those that could be read.
type Report struct {
	// ListBuiltAt is how old the list of known vulnerabilities was, and ListNote why it is not a newer one.
	ListBuiltAt time.Time `json:"list_built_at"`
	ListNote    string    `json:"list_note,omitempty"`
	Images      []Image   `json:"images"`
	Findings    []Finding `json:"findings"`
	// LeftOut counts the findings past what a report holds; the ones kept are the first by Sort.
	LeftOut int `json:"left_out,omitempty"`
}

// Sort puts what can be fixed first, then the worst.
func Sort(fs []Finding) {
	slices.SortFunc(fs, func(a, b Finding) int {
		return cmp.Or(
			cmp.Compare(boolRank(a.Fixed != ""), boolRank(b.Fixed != "")),
			cmp.Compare(slices.Index(Severities, a.Severity), slices.Index(Severities, b.Severity)),
			cmp.Compare(a.Image, b.Image), cmp.Compare(a.Package, b.Package), cmp.Compare(a.ID, b.ID),
		)
	})
}

func boolRank(first bool) int {
	if first {
		return 0
	}
	return 1
}

// Encode packs r for the runner's connection, leaving out the findings that sort last when it is too big for it.
func Encode(r Report) ([]byte, error) {
	r = clean(r)
	for {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		if err := errors.Join(json.NewEncoder(gz).Encode(r), gz.Close()); err != nil {
			return nil, fmt.Errorf("pack the scan: %w", err)
		}
		if buf.Len() <= maxEncoded {
			return buf.Bytes(), nil
		}
		if len(r.Findings) == 0 {
			return nil, errors.New("pack the scan: too many images")
		}
		keep := len(r.Findings) * 3 / 4
		r.LeftOut += len(r.Findings) - keep
		r.Findings = r.Findings[:keep]
	}
}

// Decode reads what Encode packed, and holds it to the same bounds: a runner's word is not taken for them.
func Decode(raw []byte) (Report, error) {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return Report{}, fmt.Errorf("read the scan: %w", err)
	}
	var r Report
	if err := json.NewDecoder(io.LimitReader(gz, maxDecoded)).Decode(&r); err != nil {
		return Report{}, fmt.Errorf("read the scan: %w", err)
	}
	return clean(r), nil
}

// clean cuts every text to its bound and to one line, and keeps each finding once.
func clean(r Report) Report {
	out := Report{ListBuiltAt: r.ListBuiltAt.UTC(), ListNote: Text(r.ListNote), LeftOut: max(r.LeftOut, 0)}
	for _, im := range r.Images[:min(len(r.Images), MaxContainers)] {
		c := Image{Image: line(im.Image, maxImage), Ref: line(im.Ref, maxImage), OS: line(im.OS, maxVersion), Error: Text(im.Error), NotReached: im.NotReached}
		for _, name := range im.Containers[:min(len(im.Containers), MaxContainers)] {
			c.Containers = append(c.Containers, line(name, maxImage))
		}
		out.Images = append(out.Images, c)
	}
	seen := make(map[Key]bool, len(r.Findings))
	for _, f := range r.Findings {
		f = Finding{
			Image: line(f.Image, maxImage), ID: line(f.ID, maxID), Package: line(f.Package, maxPackage), Kind: line(f.Kind, maxID),
			Installed: line(f.Installed, maxVersion), Fixed: line(f.Fixed, maxVersion), Severity: f.Severity, URL: line(f.URL, maxText),
		}
		if f.ID == "" || f.Package == "" || seen[f.Key()] {
			continue
		}
		seen[f.Key()] = true
		if !slices.Contains(Severities, f.Severity) {
			f.Severity = Unknown
		}
		if !strings.HasPrefix(f.URL, "https://") {
			f.URL = ""
		}
		out.Findings = append(out.Findings, f)
	}
	Sort(out.Findings)
	if over := len(out.Findings) - MaxFindings; over > 0 {
		out.Findings, out.LeftOut = out.Findings[:MaxFindings], out.LeftOut+over
	}
	return out
}

// Text is s on one line and no longer than a message is shown at.
func Text(s string) string { return line(s, maxText) }

func line(s string, limit int) string {
	s = strings.Join(strings.FieldsFunc(strings.ToValidUTF8(s, ""), func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	}), " ")
	if r := []rune(s); len(r) > limit {
		return string(r[:limit-1]) + "…"
	}
	return s
}

// Name is an image's reference without its tag and digest: registry.example.com:5000/acme/api:1.2 is acme's api whatever
// its version.
func Name(ref string) string {
	ref, _, _ = strings.Cut(ref, "@")
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i]
	}
	return ref
}
