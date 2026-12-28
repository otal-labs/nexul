// Package backups copies the instance database to an S3-compatible bucket every night, keeps the newest few, and
// restores one behind a typed confirmation (ADR 0229).
package backups

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const (
	// DefaultKeep is how many backups stay in the bucket until an Owner says otherwise.
	DefaultKeep = 7
	// MaxKeep is the most backups the setting keeps.
	MaxKeep = 365
	// RunHour is the UTC hour the nightly backup starts at.
	RunHour = 2
)

// Status is where one backup stands.
type Status string

// The states of a backup: running until it is uploaded or gives up.
const (
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
)

// Origin is what started a backup.
type Origin string

// OriginFound is a copy the bucket already held when the instance first saw it, such as after a restore.
const (
	OriginSchedule Origin = "schedule"
	OriginManual   Origin = "manual"
	OriginFound    Origin = "found"
)

// Settings is the instance's one backup setting; the secret key is as the Owner typed it, a secret reference included.
type Settings struct {
	// InstanceID is made with the first settings and is part of every backup's name, so retention tells this
	// instance's backups from another's in the same folder.
	InstanceID      string
	Enabled         bool
	Endpoint        string
	Region          string
	Bucket          string
	Prefix          string
	AccessKeyID     string
	SecretAccessKey string
	// SecretLost marks a stored secret key sealed under another auth secret, as after a restore onto a new machine.
	SecretLost bool
	// Keep is 0 while unset, which keeps DefaultKeep.
	Keep      int
	UpdatedBy string
	UpdatedAt time.Time
}

// Configured reports whether the settings name a bucket and the key to reach it.
func (s Settings) Configured() bool {
	return s.Endpoint != "" && s.Bucket != "" && s.AccessKeyID != "" && s.SecretAccessKey != ""
}

// Kept is how many backups stay under these settings.
func (s Settings) Kept() int {
	if s.Keep == 0 {
		return DefaultKeep
	}
	return s.Keep
}

// sameBucket reports whether o reaches the same objects as s, so a save that changes neither needs no new check.
func (s Settings) sameBucket(o Settings) bool {
	return s.samePlace(o) && s.Region == o.Region && s.AccessKeyID == o.AccessKeyID && s.SecretAccessKey == o.SecretAccessKey
}

// samePlace reports whether o names the same folder of the same bucket, whatever the keys to it.
func (s Settings) samePlace(o Settings) bool {
	return s.Endpoint == o.Endpoint && s.Bucket == o.Bucket && s.Prefix == o.Prefix
}

// View is the settings as the Owner and MCP clients read them; the secret key never leaves the server.
type View struct {
	Enabled     bool   `json:"enabled"`
	Endpoint    string `json:"endpoint"`
	Region      string `json:"region"`
	Bucket      string `json:"bucket"`
	Prefix      string `json:"prefix"`
	AccessKeyID string `json:"access_key_id"`
	SecretSet   bool   `json:"secret_access_key_set"`
	Keep        int    `json:"keep"`
	// NextRunAt is when the next nightly backup starts; absent while backups are off.
	NextRunAt *time.Time `json:"next_run_at,omitempty"`
	// Restore is the restore asked for, refused or applied since this server started.
	Restore *RestoreState `json:"restore,omitempty"`
	// Proposal is the change waiting for a person to approve or dismiss it; absent when none does.
	Proposal *ProposalView `json:"proposal,omitempty"`
}

// Patch changes the settings; an omitted field keeps its value and the secret key is write-only.
type Patch struct {
	Enabled         *bool   `json:"enabled"`
	Endpoint        *string `json:"endpoint"`
	Region          *string `json:"region"`
	Bucket          *string `json:"bucket"`
	Prefix          *string `json:"prefix"`
	AccessKeyID     *string `json:"access_key_id"`
	SecretAccessKey *string `json:"secret_access_key"`
	Keep            *int    `json:"keep"`
}

// Backup is one copy of the instance database, as the list shows it.
type Backup struct {
	ID string `json:"id"`
	// Name is the object's name in the bucket, under the settings' prefix.
	Name      string `json:"name"`
	Status    Status `json:"status"`
	Origin    Origin `json:"origin"`
	StartedBy string `json:"started_by,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256,omitempty"`
	// SchemaVersion is the newest migration the copy holds; a server that does not know it cannot restore the copy.
	SchemaVersion string     `json:"schema_version,omitempty"`
	AppVersion    string     `json:"app_version,omitempty"`
	Error         string     `json:"error,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	// VerifiedAt is when this instance opened the copy and it passed SQLite's integrity check; absent for a found one.
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
}

// Copy is a database file on this machine that was opened and passed its checks.
type Copy struct {
	Path          string
	Size          int64
	SHA256        string
	SchemaVersion string
}

// Object is one backup as the bucket lists it.
type Object struct {
	Name string
	Size int64
}

// The states of a restore.
const (
	// RestorePreparing is while the copy is fetched and checked; nothing live has changed.
	RestorePreparing = "preparing"
	RestoreApplied   = "applied"
	RestoreFailed    = "failed"
)

// RestoreRequest is what a staged restore records: the copy's name and checksum, and who asked for it.
type RestoreRequest struct {
	Name        string    `json:"name"`
	SHA256      string    `json:"sha256"`
	RequestedBy string    `json:"requested_by"`
	RequestedAt time.Time `json:"requested_at"`
}

// RestoreOutcome is how the swap at start went: applied, or refused with the live database left as it was.
type RestoreOutcome struct {
	RestoreRequest
	// KeptAs is the file under the backups directory that holds the database from before the restore.
	KeptAs string
	// Error is why the staged copy was refused; empty when it was swapped in.
	Error string
}

// RestoreState is a restore as the page follows it.
type RestoreState struct {
	Name        string    `json:"name"`
	State       string    `json:"state"`
	Error       string    `json:"error,omitempty"`
	RequestedBy string    `json:"requested_by,omitempty"`
	At          time.Time `json:"at"`
	KeptAs      string    `json:"kept_as,omitempty"`
}

const nameStamp = "20060102T150405"

var (
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	objectName = regexp.MustCompile(`^nexul-([0-9a-f]{8})-(.+)-(\d{8}T\d{6})\.db$`)
)

// NameFor names the backup the instance with this id took at version, started at the given time.
func NameFor(instanceID, version string, at time.Time) string {
	return fmt.Sprintf("nexul-%s-%s-%s.db", instanceID, version, at.UTC().Format(nameStamp))
}

// ParseName reads the version and start time out of a backup's name; ok is false for any other object.
func ParseName(name string) (version string, at time.Time, ok bool) {
	m := objectName.FindStringSubmatch(name)
	if m == nil {
		return "", time.Time{}, false
	}
	at, err := time.Parse(nameStamp, m[3])
	if err != nil {
		return "", time.Time{}, false
	}
	return m[2], at.UTC(), true
}

// NewInstanceID is eight random hex digits: enough to tell apart the few instances that could share a folder.
func NewInstanceID() string { return crypto.RandomHex(4) }

// NextRun is the first nightly start after now.
func NextRun(now time.Time) time.Time {
	return LastRun(now).Add(24 * time.Hour)
}

// LastRun is the newest nightly start at or before now.
func LastRun(now time.Time) time.Time {
	now = now.UTC()
	at := time.Date(now.Year(), now.Month(), now.Day(), RunHour, 0, 0, 0, time.UTC)
	if at.After(now) {
		return at.Add(-24 * time.Hour)
	}
	return at
}

// checkEndpoint takes https endpoints, and http only on a loopback address, since the copy holds everything.
func checkEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return fmt.Errorf("%w: endpoint is the storage's https address with no path, such as https://s3.example.com", apperrs.ErrInvalid)
	}
	if u.Scheme == "https" {
		return nil
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		if u.Scheme == "http" {
			return nil
		}
	}
	return fmt.Errorf("%w: endpoint must use https; http is taken only for storage on this machine", apperrs.ErrInvalid)
}

func checkBucket(name string) error {
	if !bucketName.MatchString(name) {
		return fmt.Errorf("%w: bucket is the bucket's name, 3 to 63 lowercase letters, digits, dots and hyphens", apperrs.ErrInvalid)
	}
	return nil
}

// cleanPrefix is the folder inside the bucket without its outer slashes; it refuses one that climbs out.
func cleanPrefix(raw string) (string, error) {
	p := strings.TrimFunc(raw, func(r rune) bool { return r == '/' || unicode.IsSpace(r) })
	if utf8.RuneCountInString(p) > 200 || strings.Contains(p, "..") || strings.ContainsAny(p, "\\\x00") {
		return "", fmt.Errorf("%w: prefix is a folder inside the bucket, such as nexul/production, up to 200 characters", apperrs.ErrInvalid)
	}
	// A backup is put under the folder's cleaned name but looked for under this one, so the two must be the same.
	if path.Clean("/"+p) != "/"+p {
		return "", fmt.Errorf("%w: prefix has an empty folder or a dot in it; write it like nexul/production", apperrs.ErrInvalid)
	}
	return p, nil
}

func checkKeep(keep int) error {
	if keep < 1 || keep > MaxKeep {
		return fmt.Errorf("%w: keep is how many backups stay, from 1 to %d", apperrs.ErrInvalid, MaxKeep)
	}
	return nil
}
