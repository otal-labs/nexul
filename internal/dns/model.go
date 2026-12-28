package dns

import (
	"fmt"
	"net/netip"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// RecordType is a DNS record class Nexul manages.
type RecordType string

const (
	RecordA     RecordType = "A"
	RecordAAAA  RecordType = "AAAA"
	RecordCNAME RecordType = "CNAME"
	RecordTXT   RecordType = "TXT"
)

// Zone is a DNS zone hosted at the provider.
type Zone struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status,omitempty"`
	// AccountID owns the zone; a tunnel's CNAME only resolves in a zone of the tunnel's own account.
	AccountID   string `json:"account_id,omitempty"`
	AccountName string `json:"account_name,omitempty"`
}

// Record is a DNS record as managed at the provider.
type Record struct {
	ID     string     `json:"id"`
	ZoneID string     `json:"zone_id"`
	Type   RecordType `json:"type"`
	// reused is set when this record was there already and an exposure or a tunnel adopted it, so nothing of Nexul's deletes it.
	reused bool
	// found is set when it was there already, whoever made it.
	found bool
	// before is what an adopted record was until Nexul changed it, nil while it is unchanged, and undo what a record was right before
	// this change, for a change that is not saved.
	before, undo *RecordInput
	Name         string    `json:"name"`
	Content      string    `json:"content"`
	TTL          int       `json:"ttl"`
	Proxied      bool      `json:"proxied"`
	CreatedAt    time.Time `json:"created_at,omitzero"`
}

func (r Record) input() *RecordInput {
	return &RecordInput{Type: r.Type, Name: r.Name, Content: r.Content, TTL: r.TTL, Proxied: r.Proxied}
}

// is reports whether r already brings hostname where in would.
func (r Record) is(hostname string, in RecordInput) bool {
	return strings.EqualFold(r.Name, hostname) && r.Type == in.Type && sameContent(r.Content, in.Content)
}

// sameContent takes an address or a hostname written another way for the same.
func sameContent(a, b string) bool {
	if x, err := netip.ParseAddr(a); err == nil {
		y, err := netip.ParseAddr(b)
		return err == nil && x == y
	}
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

// LeftRecord is a record Nexul made that stayed when its hostname left it, as it stood then. Somebody may have changed it since,
// which keeps its id.
type LeftRecord struct {
	ID string `json:"id"`
	RecordInput
}

// RecordInput is the validated input to a record create/update. Provider
// quirks (proxying, priorities) stay inside the provider package.
type RecordInput struct {
	Type    RecordType `json:"type"`
	Name    string     `json:"name"`
	Content string     `json:"content"`
	TTL     int        `json:"ttl"`
	// Proxied routes the record through Cloudflare; a CNAME to *.cfargotunnel.com resolves only when proxied.
	Proxied bool `json:"proxied"`
}

// pointsAtTunnel reports whether a record leads to a Cloudflare tunnel, which has to be proxied.
func pointsAtTunnel(t RecordType, content string) bool {
	return t == RecordCNAME && strings.HasSuffix(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(content), ".")), ".cfargotunnel.com")
}

// Validate rejects records that cannot be created. TTL 0 means the provider's
// default; negative TTLs are always invalid.
func (r RecordInput) Validate() error {
	switch r.Type {
	case RecordA, RecordAAAA, RecordCNAME, RecordTXT:
	default:
		return fmt.Errorf("%w: unsupported record type %q", apperrs.ErrInvalid, r.Type)
	}
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("%w: record name is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(r.Content) == "" {
		return fmt.Errorf("%w: record content is required", apperrs.ErrInvalid)
	}
	if r.TTL < 0 {
		return fmt.Errorf("%w: record TTL cannot be negative", apperrs.ErrInvalid)
	}
	return nil
}

// ServiceHostname is the local association between a deployed service and its provider-created hostname record.
type ServiceHostname struct {
	Service   string     `json:"service"`
	Hostname  string     `json:"hostname"`
	ZoneID    string     `json:"zone_id"`
	Zone      string     `json:"zone"`
	RecordID  string     `json:"record_id"`
	Type      RecordType `json:"type"`
	Content   string     `json:"content"`
	CreatedAt time.Time  `json:"created_at"`
	// RecordAdopted, RecordBefore and LeftRecord are what they are on a Tunnel.
	RecordAdopted bool         `json:"record_adopted,omitempty"`
	RecordBefore  *RecordInput `json:"record_before,omitempty"`
	LeftRecord    string       `json:"left_record,omitempty"`
	// LeftRecords are the records Nexul made that stayed when the hostname left them.
	LeftRecords []LeftRecord `json:"-"`
}

func (sh ServiceHostname) held() Record {
	return Record{ID: sh.RecordID, ZoneID: sh.ZoneID, Name: sh.Hostname, Type: sh.Type, Content: sh.Content, reused: sh.RecordAdopted, before: sh.RecordBefore}
}

// ServiceHostnameInput is the validated input to Service.SetServiceHostname.
type ServiceHostnameInput struct {
	Service  string     `json:"service"`
	Hostname string     `json:"hostname"`
	ZoneID   string     `json:"zone_id"`
	Zone     string     `json:"zone"`
	Type     RecordType `json:"type"`
	Target   string     `json:"target"`
}

// Validate rejects hostname associations that cannot be created.
func (in ServiceHostnameInput) Validate() error {
	if strings.TrimSpace(in.Service) == "" {
		return fmt.Errorf("%w: service is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.Hostname) == "" {
		return fmt.Errorf("%w: hostname is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.ZoneID) == "" {
		return fmt.Errorf("%w: zone is required", apperrs.ErrInvalid)
	}
	if strings.TrimSpace(in.Zone) == "" {
		return fmt.Errorf("%w: zone is required", apperrs.ErrInvalid)
	}
	switch in.Type {
	case RecordA, RecordAAAA, RecordCNAME, RecordTXT:
	default:
		return fmt.Errorf("%w: unsupported record type %q", apperrs.ErrInvalid, in.Type)
	}
	if strings.TrimSpace(in.Target) == "" {
		return fmt.Errorf("%w: target is required", apperrs.ErrInvalid)
	}
	return nil
}

// recordNameFor derives the record name for a hostname under a zone; not under it is an error, never guessed.
func recordNameFor(hostname, zone string) (string, error) {
	hostname = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(hostname), "."))
	zone = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(zone), "."))
	if zone == "" || hostname == "" {
		return "", fmt.Errorf("%w: hostname and zone are required", apperrs.ErrInvalid)
	}
	if hostname == zone {
		return "@", nil
	}
	if strings.HasSuffix(hostname, "."+zone) {
		return strings.TrimSuffix(hostname, "."+zone), nil
	}
	return "", fmt.Errorf(
		"%w: hostname %q is not under zone %q — the DNS record would not match the hostname",
		apperrs.ErrInvalid, hostname, zone)
}
