package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ deploy.ScanRepo = (*StackScansRepo)(nil)

// StackScansRepo backs deploy.ScanRepo: the image_scan_settings, stack_scans and stack_findings tables.
type StackScansRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
}

func (r *StackScansRepo) ScansEnabled(ctx context.Context) (bool, error) {
	on, err := r.q.GetImageScansEnabled(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get the image scans setting: %w", err)
	}
	return on != 0, nil
}

func (r *StackScansRepo) SetScansEnabled(ctx context.Context, on bool, by string, at time.Time, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetImageScansEnabled(ctx, sqlcgen.SetImageScansEnabledParams{Enabled: boolToInt(on), UpdatedBy: by, UpdatedAt: at.Unix()}); err != nil {
			return fmt.Errorf("set the image scans setting: %w", err)
		}
		return insertOutboxRows(ctx, tx, []eventbus.OutboxEvent{evt})
	})
}

func (r *StackScansRepo) DueScans(ctx context.Context, now time.Time) ([]deploy.DueScan, error) {
	rows, err := r.q.ListDueStackScans(ctx, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("list due image scans: %w", err)
	}
	out := make([]deploy.DueScan, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.DueScan{StackID: row.ID, Machine: row.Machine})
	}
	return out, nil
}

func (r *StackScansRepo) NextScanDue(ctx context.Context, now time.Time) (time.Time, bool, error) {
	row, err := r.q.NextStackScanDue(ctx, now.Unix())
	if err != nil {
		return time.Time{}, false, fmt.Errorf("find the next image scan: %w", err)
	}
	at, ok, err := optionalInt(row)
	return time.Unix(at, 0).UTC(), ok, err
}

func (r *StackScansRepo) SetScanDue(ctx context.Context, stackID string, at time.Time, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).SetStackScanDue(ctx, sqlcgen.SetStackScanDueParams{StackID: stackID, DueAt: at.Unix()}); err != nil {
			return fmt.Errorf("plan the image scan of stack %s: %w", stackID, classifyWriteErr(err))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *StackScansRepo) Scan(ctx context.Context, stackID string) (deploy.ScanRecord, error) {
	row, err := r.q.GetStackScan(ctx, stackID)
	if err != nil {
		return deploy.ScanRecord{}, fmt.Errorf("get the image scan of stack %s: %w", stackID, notFoundIfNoRows(err))
	}
	rec := deploy.ScanRecord{
		DueAt: time.Unix(row.DueAt, 0).UTC(), ScannedAt: unixPtrFromNull(row.ScannedAt), EndedAt: unixPtrFromNull(row.EndedAt), Error: row.Error,
		ListBuiltAt: unixPtrFromNull(row.ListBuiltAt), ListNote: row.ListNote, LeftOut: int(row.LeftOut), Images: []imagescan.Image{},
	}
	if err := json.Unmarshal([]byte(row.Images), &rec.Images); err != nil {
		return deploy.ScanRecord{}, fmt.Errorf("read the scanned images of stack %s: %w", stackID, err)
	}
	return rec, nil
}

func (r *StackScansRepo) SaveScan(ctx context.Context, stackID string, rec deploy.ScanRecord, dropBefore time.Time, change func([]*deploy.Finding) ([]*deploy.Finding, []eventbus.OutboxEvent)) error {
	if rec.Images == nil {
		rec.Images = []imagescan.Image{}
	}
	images, err := json.Marshal(rec.Images)
	if err != nil {
		return fmt.Errorf("encode the scanned images of stack %s: %w", stackID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		rows, err := q.ListAllStackFindings(ctx, stackID)
		if err != nil {
			return fmt.Errorf("list findings of stack %s: %w", stackID, err)
		}
		found, evts := change(toFindings(rows))
		if err := q.SaveStackScan(ctx, sqlcgen.SaveStackScanParams{
			StackID: stackID, DueAt: rec.DueAt.Unix(), ScannedAt: nullUnixPtr(rec.ScannedAt), EndedAt: nullUnixPtr(rec.EndedAt), Error: rec.Error,
			ListBuiltAt: nullUnixPtr(rec.ListBuiltAt), ListNote: rec.ListNote, Images: string(images), LeftOut: int64(rec.LeftOut),
		}); err != nil {
			return fmt.Errorf("save the image scan of stack %s: %w", stackID, classifyWriteErr(err))
		}
		for _, f := range found {
			if err := q.SaveStackFinding(ctx, findingParams(stackID, f)); err != nil {
				return fmt.Errorf("save finding %s of stack %s: %w", f.ID, stackID, classifyWriteErr(err))
			}
		}
		if err := q.DropOldStackFindings(ctx, sqlcgen.DropOldStackFindingsParams{StackID: stackID, LastSeenAt: dropBefore.Unix()}); err != nil {
			return fmt.Errorf("drop old findings of stack %s: %w", stackID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// findingParams leaves the acceptance out: a person may give or take it back while a scan is stored.
func findingParams(stackID string, f *deploy.Finding) sqlcgen.SaveStackFindingParams {
	place := slices.Index(imagescan.Severities, f.Severity)
	if f.Fixed == "" {
		place += len(imagescan.Severities)
	}
	return sqlcgen.SaveStackFindingParams{
		ID: f.RowID, StackID: stackID, Image: f.Image, Vulnerability: f.ID, Package: f.Package, Kind: f.Kind, Installed: f.Installed, Fixed: f.Fixed,
		Severity: string(f.Severity), Place: int64(place), Url: f.URL, FirstSeenAt: f.FirstSeenAt.Unix(), LastSeenAt: f.LastSeenAt.Unix(),
		Gone: boolToInt(f.Gone), ToldAt: nullUnixPtr(f.ToldAt),
	}
}

func (r *StackScansRepo) Findings(ctx context.Context, stackID string, accepted bool, w paging.Window) ([]*deploy.Finding, error) {
	rows, err := r.q.PageStackFindings(ctx, sqlcgen.PageStackFindingsParams{StackID: stackID, Accepted: boolToInt(accepted), Limit: int64(w.Limit), Offset: int64(w.Offset)})
	if err != nil {
		return nil, fmt.Errorf("list findings of stack %s: %w", stackID, err)
	}
	return toFindings(rows), nil
}

func (r *StackScansRepo) CountFindings(ctx context.Context, stackID string) ([]deploy.FindingCount, error) {
	rows, err := r.q.CountStackFindings(ctx, stackID)
	if err != nil {
		return nil, fmt.Errorf("count findings of stack %s: %w", stackID, err)
	}
	out := make([]deploy.FindingCount, 0, len(rows))
	for _, row := range rows {
		out = append(out, deploy.FindingCount{Severity: imagescan.Severity(row.Severity), Accepted: row.Accepted, Fixable: row.Fixable, N: int(row.Findings)})
	}
	return out, nil
}

func (r *StackScansRepo) StacksWith(ctx context.Context, stackIDs []string, vulnerability string) ([]string, error) {
	out, err := r.q.ListStacksWithVulnerability(ctx, sqlcgen.ListStacksWithVulnerabilityParams{StackIds: idsJSON(stackIDs), Vulnerability: vulnerability})
	if err != nil {
		return nil, fmt.Errorf("find the stacks with %s: %w", vulnerability, err)
	}
	return out, nil
}

func (r *StackScansRepo) AcceptFinding(ctx context.Context, stackID, findingID string, a *deploy.Acceptance, evts ...eventbus.OutboxEvent) error {
	p := sqlcgen.AcceptStackFindingParams{ID: findingID, StackID: stackID}
	if a != nil {
		p.AcceptedAt, p.AcceptedBy, p.AcceptedReason = nullUnixPtr(&a.At), a.UserID, a.Reason
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).AcceptStackFinding(ctx, p)
		if err != nil {
			return fmt.Errorf("accept finding %s: %w", findingID, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("finding %s: %w", findingID, notFoundIfNoRows(sql.ErrNoRows))
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func toFindings(rows []sqlcgen.StackFinding) []*deploy.Finding {
	out := make([]*deploy.Finding, 0, len(rows))
	for _, row := range rows {
		f := &deploy.Finding{
			RowID: row.ID, FirstSeenAt: time.Unix(row.FirstSeenAt, 0).UTC(), LastSeenAt: time.Unix(row.LastSeenAt, 0).UTC(),
			Gone: row.Gone != 0, ToldAt: unixPtrFromNull(row.ToldAt),
			Finding: imagescan.Finding{
				Image: row.Image, ID: row.Vulnerability, Package: row.Package, Kind: row.Kind, Installed: row.Installed, Fixed: row.Fixed,
				Severity: imagescan.Severity(row.Severity), URL: row.Url,
			},
		}
		if row.AcceptedAt.Valid {
			f.Accepted = &deploy.Acceptance{Reason: row.AcceptedReason, UserID: row.AcceptedBy, At: time.Unix(row.AcceptedAt.Int64, 0).UTC()}
		}
		out = append(out, f)
	}
	return out
}
