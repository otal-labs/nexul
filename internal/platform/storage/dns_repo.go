package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/dns"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ dns.Repo = (*DNSRepo)(nil)

type DNSRepo struct {
	db *sql.DB
	w  *Serializer
	q  *sqlcgen.Queries
	// stream decides whether a trial revert's audit row is queued for the audit stream.
	stream *auditStream
}

func (r *DNSRepo) UpsertServiceHostname(ctx context.Context, sh dns.ServiceHostname, evts ...eventbus.OutboxEvent) error {
	before, err := encodeRecord(sh.RecordBefore)
	if err != nil {
		return fmt.Errorf("encode the record of service %s: %w", sh.Service, err)
	}
	left, err := encodeLeft(sh.LeftRecords)
	if err != nil {
		return fmt.Errorf("encode the records service %s left: %w", sh.Service, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpsertServiceHostname(ctx, sqlcgen.UpsertServiceHostnameParams{
			Service: sh.Service, Hostname: sh.Hostname, ZoneID: sh.ZoneID, Zone: sh.Zone,
			RecordID: sh.RecordID, RecordAdopted: int64(boolInt(sh.RecordAdopted)), RecordBefore: before, LeftRecords: left, Type: string(sh.Type), Content: sh.Content, CreatedAt: sh.CreatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("upsert service hostname %s: %w", sh.Service, classifyWriteErr(err))
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *DNSRepo) GetServiceHostname(ctx context.Context, service string) (*dns.ServiceHostname, error) {
	row, err := r.q.GetServiceHostname(ctx, service)
	if err != nil {
		return nil, fmt.Errorf("get service hostname %s: %w", service, notFoundIfNoRows(err))
	}
	return toServiceHostname(row)
}

func (r *DNSRepo) ListServiceHostnames(ctx context.Context) ([]*dns.ServiceHostname, error) {
	rows, err := r.q.ListServiceHostnames(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service hostnames: %w", err)
	}
	return toServiceHostnames(rows)
}

func (r *DNSRepo) DeleteServiceHostname(ctx context.Context, service string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteServiceHostname(ctx, service)
		if err := affectedOne(n, err, "delete service hostname %s", service); err != nil {
			return err
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *DNSRepo) RecordChanged(ctx context.Context, evt eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload)
	})
}

func (r *DNSRepo) SaveTunnel(ctx context.Context, t dns.Tunnel, evts ...eventbus.OutboxEvent) error {
	before, err := encodeRecord(t.RecordBefore)
	if err != nil {
		return fmt.Errorf("encode the record of tunnel %s: %w", t.ID, err)
	}
	left, err := encodeLeft(t.LeftRecords)
	if err != nil {
		return fmt.Errorf("encode the records tunnel %s left: %w", t.ID, err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SaveTunnel(ctx, sqlcgen.SaveTunnelParams{
			ID: t.ID, Name: t.Name, AccountID: t.AccountID, Status: t.Status, Hostname: t.Hostname,
			ZoneID: t.ZoneID, Zone: t.Zone, RecordID: t.RecordID, RecordAdopted: int64(boolInt(t.RecordAdopted)), RecordBefore: before,
			LeftRecords: left, Service: t.Service,
			AgentServiceID: t.AgentServiceID, Token: t.Token, CreatedAt: t.CreatedAt.Unix(), UpdatedAt: t.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save tunnel %s: %w", t.ID, classifyWriteErr(err))
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *DNSRepo) GetTunnel(ctx context.Context, tunnelID string) (*dns.Tunnel, error) {
	row, err := r.q.GetTunnel(ctx, tunnelID)
	if err != nil {
		return nil, fmt.Errorf("get tunnel %s: %w", tunnelID, notFoundIfNoRows(err))
	}
	return toTunnel(row)
}

func (r *DNSRepo) ListTunnels(ctx context.Context) ([]*dns.Tunnel, error) {
	rows, err := r.q.ListTunnels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}
	return toTunnels(rows)
}

func (r *DNSRepo) UpdateTunnelStatus(ctx context.Context, tunnelID, status string) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).UpdateTunnelStatus(ctx, sqlcgen.UpdateTunnelStatusParams{Status: status, ID: tunnelID})
		if err != nil {
			return fmt.Errorf("update tunnel status %s: %w", tunnelID, err)
		}
		return nil
	})
}

func (r *DNSRepo) DeleteTunnel(ctx context.Context, tunnelID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteTunnel(ctx, tunnelID)
		if err := affectedOne(n, err, "delete tunnel %s", tunnelID); err != nil {
			return err
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *DNSRepo) SaveGateway(ctx context.Context, g dns.Gateway, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.saveGateway(ctx, tx, g); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DNSRepo) saveGateway(ctx context.Context, tx *sql.Tx, g dns.Gateway) error {
	err := r.q.WithTx(tx).SaveGateway(ctx, sqlcgen.SaveGatewayParams{
		ID: g.ID, Kind: string(g.Kind), DockerNetwork: g.DockerNetwork, Machine: g.Machine, Networks: networksListJSON(g.Networks),
		ServiceID: g.ServiceID, ServiceName: g.ServiceName, TunnelID: g.TunnelID, ZoneID: g.ZoneID, Zone: g.Zone,
		ServerAddress: g.ServerAddress, CreatedAt: g.CreatedAt.Unix(), UpdatedAt: g.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save gateway %s: %w", g.ID, classifyWriteErr(err))
	}
	return nil
}

// SaveGatewayOnTrial saves a new gateway and, when trials are on at this moment, its trial, so neither exists alone.
func (r *DNSRepo) SaveGatewayOnTrial(ctx context.Context, g dns.Gateway, t dns.Trial, evts ...eventbus.OutboxEvent) (*dns.Trial, error) {
	var applies *dns.Trial
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.saveGateway(ctx, tx, g); err != nil {
			return err
		}
		var err error
		if applies, err = r.joinOrStartTrial(ctx, tx, t); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return applies, nil
}

func (r *DNSRepo) GetGateway(ctx context.Context, gatewayID string) (*dns.Gateway, error) {
	row, err := r.q.GetGateway(ctx, gatewayID)
	if err != nil {
		return nil, fmt.Errorf("get gateway %s: %w", gatewayID, notFoundIfNoRows(err))
	}
	return toGateway(row), nil
}

func (r *DNSRepo) GetGatewayByNetwork(ctx context.Context, dockerNetwork string) (*dns.Gateway, error) {
	row, err := r.q.GetGatewayByNetwork(ctx, dockerNetwork)
	if err != nil {
		return nil, fmt.Errorf("get gateway for network %s: %w", dockerNetwork, notFoundIfNoRows(err))
	}
	return toGateway(row), nil
}

func (r *DNSRepo) ListGateways(ctx context.Context) ([]*dns.Gateway, error) {
	rows, err := r.q.ListGateways(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways: %w", err)
	}
	return toGateways(rows), nil
}

func (r *DNSRepo) ListGatewaysByMachine(ctx context.Context, machine string) ([]*dns.Gateway, error) {
	rows, err := r.q.ListGatewaysByMachine(ctx, machine)
	if err != nil {
		return nil, fmt.Errorf("list gateways for machine %s: %w", machine, err)
	}
	return toGateways(rows), nil
}

func (r *DNSRepo) DeleteGateway(ctx context.Context, gatewayID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteGateway(ctx, gatewayID)
		if err := affectedOne(n, err, "delete gateway %s", gatewayID); err != nil {
			return err
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *DNSRepo) SaveExposure(ctx context.Context, e dns.Exposure, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.saveExposure(ctx, tx, e, ""); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SaveExposureOnTrial saves a new exposure and decides its trial in the same transaction: it joins the pending trial
// its gateway was provisioned under, or starts t when trials are on at this moment. It returns the trial that applies.
func (r *DNSRepo) SaveExposureOnTrial(ctx context.Context, e dns.Exposure, t dns.Trial, evts ...eventbus.OutboxEvent) (*dns.Trial, error) {
	var applies *dns.Trial
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.saveExposure(ctx, tx, e, t.ID); err != nil {
			return err
		}
		var err error
		if applies, err = r.joinOrStartTrial(ctx, tx, t); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return applies, nil
}

// joinOrStartTrial is the one place a trial begins. A trial already stored under t's id is the one this create's gateway
// went on: pending, the exposure joins it; kept meanwhile, the create is kept with it; being removed, the create fails.
func (r *DNSRepo) joinOrStartTrial(ctx context.Context, tx *sql.Tx, t dns.Trial) (*dns.Trial, error) {
	q := r.q.WithTx(tx)
	cur, err := q.GetTrial(ctx, t.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("get trial %s: %w", t.ID, err)
	}
	if err == nil && cur.State == dns.TrialConfirmed {
		return nil, nil
	}
	if err == nil && cur.State != dns.TrialPending {
		return nil, fmt.Errorf("%w: the gateway this was created on is being removed, its trial ran out", apperrs.ErrConflict)
	}
	if err == nil {
		_, err := q.JoinTrial(ctx, sqlcgen.JoinTrialParams{
			ExposureID: t.ExposureID, Label: t.Label, KeepRecord: int64(boolInt(t.KeepRecord)), PrevRoute: t.PrevRoute, ID: t.ID,
		})
		if err != nil {
			return nil, fmt.Errorf("join trial %s: %w", t.ID, err)
		}
		t.GatewayID, t.KeepStack, t.Deadline = cur.GatewayID, cur.KeepStack != 0, time.Unix(cur.Deadline, 0).UTC()
		return &t, insertTrialEvent(ctx, tx, t, "pending")
	}
	// The switch is read inside the write: one flipped off since the create began starts no trial.
	st, err := q.GetTrialSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && st.Enabled == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get trial settings: %w", err)
	}
	err = q.SaveTrial(ctx, sqlcgen.SaveTrialParams{
		ID: t.ID, GatewayID: t.GatewayID, ExposureID: t.ExposureID, Label: t.Label, ActorID: t.ActorID,
		KeepRecord: int64(boolInt(t.KeepRecord)), KeepStack: int64(boolInt(t.KeepStack)), PrevRoute: t.PrevRoute,
		Deadline: t.Deadline.Unix(), CreatedAt: t.CreatedAt.Unix(),
	})
	if err != nil {
		return nil, fmt.Errorf("save trial %s: %w", t.ID, classifyWriteErr(err))
	}
	return &t, insertTrialEvent(ctx, tx, t, "pending")
}

func insertTrialEvent(ctx context.Context, tx *sql.Tx, t dns.Trial, action string) error {
	evt := dns.TrialChangedEvent{TrialID: t.ID, GatewayID: t.GatewayID, ExposureID: t.ExposureID, Label: t.Label, Deadline: t.Deadline, Action: action}
	return insertOutboxRow(ctx, tx, ids.New(), dns.TopicTrialChanged, evt)
}

// saveExposure refuses, inside the write's own transaction, a new exposure on a gateway that a trial other than its own
// may still remove, and a second exposure on a hostname: reverting one would take the route and record the other uses.
func (r *DNSRepo) saveExposure(ctx context.Context, tx *sql.Tx, e dns.Exposure, ownTrialID string) error {
	q := r.q.WithTx(tx)
	exists, err := q.ExposureExists(ctx, e.ID)
	if err != nil {
		return fmt.Errorf("check exposure %s: %w", e.ID, err)
	}
	if exists == 0 {
		if err := refuseNewExposure(ctx, q, e, ownTrialID); err != nil {
			return err
		}
	}
	before, err := encodeRecord(e.RecordBefore)
	if err != nil {
		return fmt.Errorf("encode the record of exposure %s: %w", e.ID, err)
	}
	err = q.SaveExposure(ctx, sqlcgen.SaveExposureParams{
		ID: e.ID, GatewayID: e.GatewayID, Hostname: e.Hostname, Service: e.Service,
		ServiceID: sql.NullString{String: e.ServiceID, Valid: e.ServiceID != ""}, Port: int64(e.Port),
		ZoneID: e.ZoneID, Zone: e.Zone, RecordID: e.RecordID, RecordAdopted: int64(boolInt(e.RecordAdopted)), RecordBefore: before, CreatedAt: e.CreatedAt.Unix(), UpdatedAt: e.UpdatedAt.Unix(),
	})
	if err != nil {
		return fmt.Errorf("save exposure %s: %w", e.ID, classifyWriteErr(err))
	}
	return nil
}

func refuseNewExposure(ctx context.Context, q *sqlcgen.Queries, e dns.Exposure, ownTrialID string) error {
	n, err := q.GatewayOnTrial(ctx, sqlcgen.GatewayOnTrialParams{GatewayID: e.GatewayID, ID: ownTrialID})
	if err != nil {
		return fmt.Errorf("check gateway %s trial: %w", e.GatewayID, err)
	}
	if n > 0 {
		return fmt.Errorf("%w: gateway %s is on trial and may be removed; keep it first or pick another", apperrs.ErrConflict, e.GatewayID)
	}
	held, err := q.HostnameHeld(ctx, sqlcgen.HostnameHeldParams{Hostname: e.Hostname, ID: e.ID})
	if err != nil {
		return fmt.Errorf("check hostname %s: %w", e.Hostname, err)
	}
	if held > 0 {
		return fmt.Errorf("%w: %s already has an exposure; remove that exposure first", apperrs.ErrConflict, e.Hostname)
	}
	return nil
}

func (r *DNSRepo) GetExposure(ctx context.Context, exposureID string) (*dns.Exposure, error) {
	row, err := r.q.GetExposure(ctx, exposureID)
	if err != nil {
		return nil, fmt.Errorf("get exposure %s: %w", exposureID, notFoundIfNoRows(err))
	}
	return toExposure(row)
}

func (r *DNSRepo) ListExposures(ctx context.Context) ([]*dns.Exposure, error) {
	rows, err := r.q.ListExposures(ctx)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	return toExposures(rows)
}

func (r *DNSRepo) ListExposuresByGateway(ctx context.Context, gatewayID string) ([]*dns.Exposure, error) {
	rows, err := r.q.ListExposuresByGateway(ctx, gatewayID)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	return toExposures(rows)
}

func (r *DNSRepo) ListExposuresByService(ctx context.Context, serviceID string) ([]*dns.Exposure, error) {
	rows, err := r.q.ListExposuresByService(ctx, sql.NullString{String: serviceID, Valid: serviceID != ""})
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	return toExposures(rows)
}

func (r *DNSRepo) ListExposuresByServiceName(ctx context.Context, serviceName string) ([]*dns.Exposure, error) {
	rows, err := r.q.ListExposuresByServiceName(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("list exposures: %w", err)
	}
	return toExposures(rows)
}

func (r *DNSRepo) ListExposuresByStack(ctx context.Context, stackID string) ([]*dns.Exposure, error) {
	byStack, err := r.ListExposuresByStacks(ctx, []string{stackID})
	return byStack[stackID], err
}

func (r *DNSRepo) ListExposuresByStacks(ctx context.Context, stackIDs []string) (map[string][]*dns.Exposure, error) {
	rows, err := r.q.ListExposuresByStacks(ctx, stackIDs)
	if err != nil {
		return nil, fmt.Errorf("list exposures of %d stacks: %w", len(stackIDs), err)
	}
	out := make(map[string][]*dns.Exposure, len(stackIDs))
	for _, row := range rows {
		e, err := toExposure(row.DnsExposure)
		if err != nil {
			return nil, err
		}
		out[row.StackID] = append(out[row.StackID], e)
	}
	return out, nil
}

func (r *DNSRepo) ListHostnamesInUse(ctx context.Context, hostnames []string) ([]string, error) {
	wanted, err := json.Marshal(hostnames)
	if err != nil {
		return nil, fmt.Errorf("encode hostnames: %w", err)
	}
	used, err := r.q.ListHostnamesInUse(ctx, string(wanted))
	if err != nil {
		return nil, fmt.Errorf("list hostnames in use: %w", err)
	}
	return used, nil
}

func (r *DNSRepo) DeleteExposure(ctx context.Context, exposureID string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteExposure(ctx, exposureID)
		if err := affectedOne(n, err, "delete exposure %s", exposureID); err != nil {
			return err
		}
		for _, evt := range evts {
			if err := insertOutboxRow(ctx, tx, evt.ID, evt.Topic, evt.Payload); err != nil {
				return err
			}
		}
		return nil
	})
}

func toGateway(row sqlcgen.DnsGateway) *dns.Gateway {
	return &dns.Gateway{
		ID: row.ID, Kind: dns.GatewayKind(row.Kind), DockerNetwork: row.DockerNetwork, Machine: row.Machine,
		Networks:  networksListFromJSON(row.Networks),
		ServiceID: row.ServiceID, ServiceName: row.ServiceName, TunnelID: row.TunnelID,
		ZoneID: row.ZoneID, Zone: row.Zone, ServerAddress: row.ServerAddress,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}
}

func toGateways(rows []sqlcgen.DnsGateway) []*dns.Gateway {
	var out []*dns.Gateway
	for _, row := range rows {
		out = append(out, toGateway(row))
	}
	return out
}

// networksListJSON/networksListFromJSON persist Gateway.Networks the way stacks_repo.go persists other
// string-list columns: best-effort marshal, empty-safe unmarshal.
func networksListJSON(networks []string) string {
	if len(networks) == 0 {
		return "[]"
	}
	b, err := json.Marshal(networks)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func networksListFromJSON(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out) //nolint:errcheck // only this server writes the column; a bad value reads as no networks
	return out
}

func encodeRecord(in *dns.RecordInput) (string, error) {
	if in == nil {
		return "", nil
	}
	b, err := json.Marshal(in)
	return string(b), err
}

func decodeRecord(stored string) (*dns.RecordInput, error) {
	if stored == "" {
		return nil, nil
	}
	var in dns.RecordInput
	if err := json.Unmarshal([]byte(stored), &in); err != nil {
		return nil, err
	}
	return &in, nil
}

func encodeLeft(left []dns.LeftRecord) (string, error) {
	if len(left) == 0 {
		return "", nil
	}
	b, err := json.Marshal(left)
	return string(b), err
}

func decodeLeft(stored string) (left []dns.LeftRecord, err error) {
	if stored != "" {
		err = json.Unmarshal([]byte(stored), &left)
	}
	return left, err
}

// each converts rows, or fails with the first that can't be read.
func each[Row, T any](rows []Row, to func(Row) (*T, error)) ([]*T, error) {
	var out []*T
	for _, row := range rows {
		v, err := to(row)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func toExposure(row sqlcgen.DnsExposure) (*dns.Exposure, error) {
	before, err := decodeRecord(row.RecordBefore)
	if err != nil {
		return nil, fmt.Errorf("decode the record of exposure %s: %w", row.ID, err)
	}
	return &dns.Exposure{
		ID: row.ID, GatewayID: row.GatewayID, Hostname: row.Hostname, Service: row.Service,
		ServiceID: row.ServiceID.String, Port: int(row.Port),
		ZoneID: row.ZoneID, Zone: row.Zone, RecordID: row.RecordID, RecordAdopted: row.RecordAdopted != 0, RecordBefore: before,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func toExposures(rows []sqlcgen.DnsExposure) ([]*dns.Exposure, error) { return each(rows, toExposure) }

func toTunnel(row sqlcgen.DnsTunnel) (*dns.Tunnel, error) {
	before, err := decodeRecord(row.RecordBefore)
	if err != nil {
		return nil, fmt.Errorf("decode the record of tunnel %s: %w", row.ID, err)
	}
	left, err := decodeLeft(row.LeftRecords)
	if err != nil {
		return nil, fmt.Errorf("decode the records tunnel %s left: %w", row.ID, err)
	}
	return &dns.Tunnel{
		ID: row.ID, Name: row.Name, AccountID: row.AccountID, Status: row.Status, Hostname: row.Hostname,
		ZoneID: row.ZoneID, Zone: row.Zone, RecordID: row.RecordID, RecordAdopted: row.RecordAdopted != 0, RecordBefore: before,
		LeftRecords: left, Service: row.Service, AgentServiceID: row.AgentServiceID, Token: row.Token,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func toTunnels(rows []sqlcgen.DnsTunnel) ([]*dns.Tunnel, error) { return each(rows, toTunnel) }

func toServiceHostname(row sqlcgen.DnsServiceHostname) (*dns.ServiceHostname, error) {
	before, err := decodeRecord(row.RecordBefore)
	if err != nil {
		return nil, fmt.Errorf("decode the record of service %s: %w", row.Service, err)
	}
	left, err := decodeLeft(row.LeftRecords)
	if err != nil {
		return nil, fmt.Errorf("decode the records service %s left: %w", row.Service, err)
	}
	return &dns.ServiceHostname{
		Service: row.Service, Hostname: row.Hostname, ZoneID: row.ZoneID, Zone: row.Zone,
		RecordID: row.RecordID, RecordAdopted: row.RecordAdopted != 0, RecordBefore: before, LeftRecords: left,
		Type: dns.RecordType(row.Type), Content: row.Content, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}, nil
}

func toServiceHostnames(rows []sqlcgen.DnsServiceHostname) ([]*dns.ServiceHostname, error) {
	return each(rows, toServiceHostname)
}

func (r *DNSRepo) SaveAccessServiceToken(ctx context.Context, t dns.ServiceToken) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SaveAccessServiceToken(ctx, sqlcgen.SaveAccessServiceTokenParams{
			TokenID: t.ID, ClientID: t.ClientID, ClientSecret: t.ClientSecret,
			CreatedAt: t.CreatedAt.Unix(), UpdatedAt: t.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save access service token: %w", classifyWriteErr(err))
		}
		return nil
	})
}

func (r *DNSRepo) GetAccessServiceToken(ctx context.Context) (*dns.ServiceToken, error) {
	row, err := r.q.GetAccessServiceToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get access service token: %w", notFoundIfNoRows(err))
	}
	return &dns.ServiceToken{
		ID: row.TokenID, ClientID: row.ClientID, ClientSecret: row.ClientSecret,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func (r *DNSRepo) DeleteAccessServiceToken(ctx context.Context) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteAccessServiceToken(ctx)
		return affectedOne(n, err, "delete access service token")
	})
}

func (r *DNSRepo) GetTrial(ctx context.Context, trialID string) (*dns.Trial, error) {
	row, err := r.q.GetTrial(ctx, trialID)
	if err != nil {
		return nil, fmt.Errorf("get trial %s: %w", trialID, notFoundIfNoRows(err))
	}
	return toTrial(row), nil
}

func (r *DNSRepo) ListOpenTrials(ctx context.Context) ([]*dns.Trial, error) {
	rows, err := r.q.ListOpenTrials(ctx)
	if err != nil {
		return nil, fmt.Errorf("list open trials: %w", err)
	}
	return toTrials(rows), nil
}

func (r *DNSRepo) TrialsLive(ctx context.Context) (bool, error) {
	live, err := r.q.TrialsLive(ctx)
	if err != nil {
		return false, fmt.Errorf("read trials live: %w", err)
	}
	return live != 0, nil
}

func (r *DNSRepo) ListClosedGatewayIDs(ctx context.Context) ([]string, error) {
	gatewayIDs, err := r.q.ListClosedGatewayIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list gateways on trial: %w", err)
	}
	return gatewayIDs, nil
}

func (r *DNSRepo) DueTrials(ctx context.Context, now time.Time) ([]*dns.Trial, error) {
	rows, err := r.q.ListDueTrials(ctx, now.Unix())
	if err != nil {
		return nil, fmt.Errorf("list due trials: %w", err)
	}
	return toTrials(rows), nil
}

func (r *DNSRepo) ListTrialsToShow(ctx context.Context) ([]*dns.Trial, error) {
	rows, err := r.q.ListTrialsToShow(ctx)
	if err != nil {
		return nil, fmt.Errorf("list trials to show: %w", err)
	}
	return toTrials(rows), nil
}

func (r *DNSRepo) NextTrialDeadline(ctx context.Context, now time.Time) (time.Time, bool, error) {
	at, err := r.q.NextTrialDeadline(ctx, now.Unix())
	if err != nil {
		return time.Time{}, false, fmt.Errorf("next trial deadline: %w", err)
	}
	return time.Unix(at, 0).UTC(), at != 0, nil
}

func (r *DNSRepo) BringTrialForward(ctx context.Context, trialID string, now time.Time) error {
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		return r.q.WithTx(tx).BringTrialForward(ctx, sqlcgen.BringTrialForwardParams{Now: now.Unix(), ID: trialID})
	})
	if err != nil {
		return fmt.Errorf("bring trial %s forward: %w", trialID, err)
	}
	return nil
}

func (r *DNSRepo) ClaimTrial(ctx context.Context, trialID string, now time.Time) (bool, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var err error
		n, err = r.q.WithTx(tx).ClaimTrial(ctx, sqlcgen.ClaimTrialParams{ID: trialID, Deadline: now.Unix()})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("claim trial %s: %w", trialID, err)
	}
	return n == 1, nil
}

// RemoveOnTrial deletes the exposure or gateway row a revert is removing and notes it on the trial in one transaction,
// so the audit row a later pass writes still names it.
func (r *DNSRepo) RemoveOnTrial(ctx context.Context, trialID, kind, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		del := q.DeleteExposure
		if kind == dns.TrialGateway {
			del = q.DeleteGateway
		}
		n, err := del(ctx, id)
		if err != nil {
			return fmt.Errorf("delete %s %s: %w", kind, id, classifyWriteErr(err))
		}
		if n == 0 {
			return fmt.Errorf("delete %s %s: %w", kind, id, apperrs.ErrNotFound)
		}
		if err := q.AddTrialRemoved(ctx, sqlcgen.AddTrialRemovedParams{What: kind + " " + id, ID: trialID}); err != nil {
			return fmt.Errorf("note %s %s on trial %s: %w", kind, id, trialID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func (r *DNSRepo) SettleTrial(ctx context.Context, trialID, from, to, by string, at time.Time, audit string, evts ...eventbus.OutboxEvent) error {
	stream := r.stream.queues(ctx)
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.SettleTrial(ctx, sqlcgen.SettleTrialParams{ToState: to, SettledBy: by, SettledAt: at.Unix(), ID: trialID, FromState: from})
		if err != nil {
			return fmt.Errorf("settle trial %s: %w", trialID, err)
		}
		if n == 0 {
			return fmt.Errorf("settle trial %s: %w", trialID, apperrs.ErrConflict)
		}
		// The trial's end and its audit row commit together; a revert has no request behind it for the middleware to see.
		if audit != "" {
			row := sqlcgen.AppendAuditParams{ID: ids.New(), ActorType: "system", Action: audit, CreatedAt: at.Unix()}
			if by != "" {
				row.ActorType, row.ActorID = "user", by
			}
			if err := appendAudit(ctx, q, row, stream); err != nil {
				return fmt.Errorf("audit trial %s: %w", trialID, err)
			}
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func toTrial(row sqlcgen.DnsTrial) *dns.Trial {
	return &dns.Trial{
		ID: row.ID, GatewayID: row.GatewayID, ExposureID: row.ExposureID, Label: row.Label, ActorID: row.ActorID,
		KeepRecord: row.KeepRecord != 0, KeepStack: row.KeepStack != 0, PrevRoute: row.PrevRoute, Removed: row.Removed, State: row.State, Deadline: time.Unix(row.Deadline, 0).UTC(), SettledBy: row.SettledBy,
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}

func toTrials(rows []sqlcgen.DnsTrial) []*dns.Trial {
	out := make([]*dns.Trial, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTrial(row))
	}
	return out
}

func (r *DNSRepo) GetTrialSettings(ctx context.Context) (dns.TrialSettings, error) {
	row, err := r.q.GetTrialSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return dns.TrialSettings{WindowSeconds: int(dns.TrialWindow.Seconds())}, nil
	}
	if err != nil {
		return dns.TrialSettings{}, fmt.Errorf("get trial settings: %w", err)
	}
	return dns.TrialSettings{
		Enabled: row.Enabled != 0, WindowSeconds: int(row.WindowSeconds), UpdatedBy: row.UpdatedBy,
		UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func (r *DNSRepo) SaveTrialSettings(ctx context.Context, st dns.TrialSettings, evts ...eventbus.OutboxEvent) error {
	stream := r.stream.queues(ctx)
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		err := q.SaveTrialSettings(ctx, sqlcgen.SaveTrialSettingsParams{
			Enabled: int64(boolInt(st.Enabled)), WindowSeconds: int64(st.WindowSeconds), UpdatedBy: st.UpdatedBy, UpdatedAt: st.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("save trial settings: %w", err)
		}
		if err := insertOutboxRows(ctx, tx, evts); err != nil {
			return err
		}
		if st.Enabled {
			return nil
		}
		kept, err := q.KeepPendingTrials(ctx, sqlcgen.KeepPendingTrialsParams{SettledBy: st.UpdatedBy, SettledAt: st.UpdatedAt.Unix(), Deadline: st.UpdatedAt.Unix()})
		if err != nil {
			return fmt.Errorf("keep pending trials: %w", err)
		}
		for _, t := range kept {
			row := sqlcgen.AppendAuditParams{ID: ids.New(), ActorType: "user", ActorID: st.UpdatedBy, Action: "dns trial kept by switching trials off " + t.ID, CreatedAt: st.UpdatedAt.Unix()}
			if err := appendAudit(ctx, q, row, stream); err != nil {
				return fmt.Errorf("audit trial %s kept: %w", t.ID, err)
			}
			evt := dns.TrialChangedEvent{TrialID: t.ID, GatewayID: t.GatewayID, ExposureID: t.ExposureID, Label: t.Label, Deadline: time.Unix(t.Deadline, 0).UTC(), Action: "confirmed"}
			if err := insertOutboxRow(ctx, tx, ids.New(), dns.TopicTrialChanged, evt); err != nil {
				return err
			}
		}
		return nil
	})
}
