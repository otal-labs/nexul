package integrations

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// AuditChainVersion is the encoding a new row is hashed with; a row keeps the version it records, so a column added
// later goes into a new version and never changes an old row's hash (ADR 0275).
const AuditChainVersion = 1

// AuditChainGenesis is the previous hash of the chain's first row.
var AuditChainGenesis = strings.Repeat("0", 64)

// ChainRow is one chained audit row's columns as stored; a nil pointer is SQL NULL, which hashes apart from "".
type ChainRow struct {
	Seq             int64   `json:"seq"`
	Version         int     `json:"version"`
	Hash            string  `json:"hash"`
	ID              string  `json:"id"`
	ActorType       string  `json:"actor_type"`
	ActorID         string  `json:"actor_id"`
	TokenID         *string `json:"token_id"`
	Action          string  `json:"action"`
	CreatedAt       int64   `json:"created_at"`
	ComputerID      string  `json:"computer_id"`
	ComputerOwnerID string  `json:"computer_owner_id"`
	JobID           string  `json:"job_id"`
	Via             *string `json:"via"`
	ViaComputerID   *string `json:"via_computer_id"`
	ViaTrailID      *string `json:"via_trail_id"`
}

// ChainHash is row's hash after the row whose hash is prev, as lowercase hex, in the encoding row.Version names.
func ChainHash(prev string, row ChainRow) (string, error) {
	if row.Version != 1 {
		return "", fmt.Errorf("%w: audit chain version %d is not known to this build", apperrs.ErrInvalid, row.Version)
	}
	p, err := hex.DecodeString(prev)
	if err != nil || len(p) != sha256.Size {
		return "", fmt.Errorf("%w: previous hash %q is not 32 bytes of hex", apperrs.ErrInvalid, prev)
	}
	h := sha256.New()
	h.Write([]byte("nexul-audit-chain/1\n"))
	writeInt(h, row.Seq)
	h.Write(p)
	for _, s := range []*string{&row.ID, &row.ActorType, &row.ActorID, row.TokenID, &row.Action} {
		writeText(h, s)
	}
	writeInt(h, row.CreatedAt)
	for _, s := range []*string{&row.ComputerID, &row.ComputerOwnerID, &row.JobID, row.Via, row.ViaComputerID, row.ViaTrailID} {
		writeText(h, s)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeInt(h hash.Hash, n int64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(n))
	h.Write(b[:])
}

// writeText writes 0 for NULL, or 1, the length as 4 bytes and the bytes, so no two field lists encode alike.
func writeText(h hash.Hash, s *string) {
	if s == nil {
		h.Write([]byte{0})
		return
	}
	var b [5]byte
	b[0] = 1
	binary.BigEndian.PutUint32(b[1:], uint32(len(*s)))
	h.Write(b[:])
	h.Write([]byte(*s))
}

// ChainLink is one point on the chain: a row, or the checkpoint the purge left.
type ChainLink struct {
	Seq       int64     `json:"seq"`
	Hash      string    `json:"hash"`
	CreatedAt time.Time `json:"created_at"`
	ID        string    `json:"id,omitempty"`
}

// ChainBreak is the first row that does not follow the one before it.
type ChainBreak struct {
	Seq int64  `json:"seq"`
	ID  string `json:"id,omitempty"`
	// Reason is missing (rows before it are gone), changed (it or the row before it was edited) or unknown_version.
	Reason string `json:"reason"`
}

// ChainReport is what one bounded walk of the chain found.
type ChainReport struct {
	Intact  bool        `json:"intact"`
	Checked int         `json:"checked"`
	Break   *ChainBreak `json:"break,omitempty"`
	// From is where the walk began: the purge's checkpoint, or nothing for the chain's first row.
	From *ChainLink `json:"from,omitempty"`
	// Head is the last row checked: copied out of Nexul, it is a checkpoint a later walk must still reach.
	Head *ChainLink `json:"head,omitempty"`
	// Next continues the walk as after; 0 once it reached the chain's end.
	Next int64 `json:"next,omitempty"`
	// Unchained counts audit rows written before the chain began; only the first page reports it.
	Unchained *int64 `json:"unchained,omitempty"`
}

// walkChain checks rows in order after the row at seq-1 with hash prev, stopping at the first break.
func walkChain(rep *ChainReport, prev string, seq int64, rows []ChainRow) {
	for _, row := range rows {
		if row.Seq != seq {
			rep.Break = &ChainBreak{Seq: row.Seq, ID: row.ID, Reason: "missing"}
			return
		}
		got, err := ChainHash(prev, row)
		if err != nil {
			rep.Break = &ChainBreak{Seq: row.Seq, ID: row.ID, Reason: "unknown_version"}
			return
		}
		if got != row.Hash {
			rep.Break = &ChainBreak{Seq: row.Seq, ID: row.ID, Reason: "changed"}
			return
		}
		rep.Checked++
		rep.Head = &ChainLink{Seq: row.Seq, Hash: row.Hash, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), ID: row.ID}
		prev, seq = row.Hash, seq+1
	}
}

// auditChainPage bounds one verify call, so a long chain is walked over several calls and never held in memory.
const auditChainPage = 1000

// VerifyAuditChain walks up to a page of the audit chain from its start, or from after when a previous call returned
// it as next, and reports the first row that does not follow the one before it (audit:read).
func (s *Service) VerifyAuditChain(ctx context.Context, actorID string, after int64) (ChainReport, error) {
	if err := s.require(ctx, actorID, permissions.AuditRead); err != nil {
		return ChainReport{}, err
	}
	var rep ChainReport
	err := s.cfg.Audit.ReadAuditChain(ctx, func(snap ChainSnapshot) error {
		var err error
		rep, err = verifyPage(snap, after)
		return err
	})
	return rep, err
}

func verifyPage(snap ChainSnapshot, after int64) (ChainReport, error) {
	cp, err := snap.Checkpoint()
	if err != nil {
		return ChainReport{}, err
	}
	var rep ChainReport
	prev, seq := AuditChainGenesis, int64(1)
	if cp != nil {
		prev, seq, rep.From = cp.Hash, cp.Seq+1, cp
	}
	// A purge past after since the last call restarts the walk at its checkpoint.
	resume := after > 0 && (cp == nil || after > cp.Seq)
	from, size := int64(0), auditChainPage+1
	if resume {
		from, size, rep.From = after, size+1, nil
	}
	rows, err := snap.Page(from, size)
	if err != nil {
		return ChainReport{}, err
	}
	if resume {
		if len(rows) == 0 || rows[0].Seq != after {
			rep.Break = &ChainBreak{Seq: after, Reason: "missing"}
			return rep, nil
		}
		prev, seq, rows = rows[0].Hash, after+1, rows[1:]
	}
	more := len(rows) > auditChainPage
	walkChain(&rep, prev, seq, rows[:min(len(rows), auditChainPage)])
	rep.Intact = rep.Break == nil
	if more && rep.Intact {
		rep.Next = rep.Head.Seq
	}
	if after == 0 {
		n, err := snap.Unchained()
		if err != nil {
			return ChainReport{}, err
		}
		rep.Unchained = &n
	}
	return rep, nil
}

//go:embed audit_verify.py
var auditVerifier []byte

// proofHeader is the export's first line: what the first row follows, and what is outside the chain.
type proofHeader struct {
	Format     string     `json:"format"`
	Version    int        `json:"version"`
	ExportedAt time.Time  `json:"exported_at"`
	Genesis    string     `json:"genesis"`
	Checkpoint *ChainLink `json:"checkpoint"`
	Unchained  int64      `json:"unchained"`
}

// ExportAuditProof checks audit:read and returns what writes a zip of every chained audit row, read from one snapshot,
// with a script that checks them offline; checking first lets a refusal be an error, not a broken download. Rows hold
// no request bodies, so nothing secret leaves with them.
func (s *Service) ExportAuditProof(ctx context.Context, actorID string) (func(io.Writer) error, error) {
	if err := s.require(ctx, actorID, permissions.AuditRead); err != nil {
		return nil, err
	}
	return func(w io.Writer) error { return s.writeAuditProof(ctx, w) }, nil
}

func (s *Service) writeAuditProof(ctx context.Context, w io.Writer) error {
	z := zip.NewWriter(w)
	f, err := z.Create("audit-chain.jsonl")
	if err != nil {
		return fmt.Errorf("start audit proof: %w", err)
	}
	enc := json.NewEncoder(f)
	err = s.cfg.Audit.ReadAuditChain(ctx, func(snap ChainSnapshot) error {
		cp, err := snap.Checkpoint()
		if err != nil {
			return err
		}
		unchained, err := snap.Unchained()
		if err != nil {
			return err
		}
		err = enc.Encode(proofHeader{
			Format: "nexul-audit-chain", Version: AuditChainVersion, ExportedAt: s.cfg.Now().UTC(), Genesis: AuditChainGenesis,
			Checkpoint: cp, Unchained: unchained,
		})
		if err != nil {
			return err
		}
		for from := int64(0); ; {
			rows, err := snap.Page(from, auditChainPage)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if err := enc.Encode(row); err != nil {
					return err
				}
			}
			if len(rows) < auditChainPage {
				return nil
			}
			from = rows[len(rows)-1].Seq + 1
		}
	})
	if err != nil {
		return fmt.Errorf("write audit proof rows: %w", err)
	}
	v, err := z.Create("verify.py")
	if err != nil {
		return fmt.Errorf("write audit proof verifier: %w", err)
	}
	if _, err := v.Write(auditVerifier); err != nil {
		return fmt.Errorf("write audit proof verifier: %w", err)
	}
	return z.Close()
}
