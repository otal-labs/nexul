package dns

import (
	"context"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Repo is the slice of SQLite the dns domain needs; credentials live in connectors, reached via TokenProvider.
type Repo interface {
	// UpsertServiceHostname writes the association and its outbox events in one transaction.
	UpsertServiceHostname(ctx context.Context, sh ServiceHostname, evts ...eventbus.OutboxEvent) error
	// GetServiceHostname returns one service's association, or ErrNotFound.
	GetServiceHostname(ctx context.Context, service string) (*ServiceHostname, error)
	// ListServiceHostnames returns every association, oldest first.
	ListServiceHostnames(ctx context.Context) ([]*ServiceHostname, error)
	// DeleteServiceHostname removes the association and enqueues its outbox events in one transaction.
	DeleteServiceHostname(ctx context.Context, service string, evts ...eventbus.OutboxEvent) error

	// RecordChanged enqueues a record_changed row for a provider mutation with no local row; best-effort by nature.
	RecordChanged(ctx context.Context, evt eventbus.OutboxEvent) error

	// SaveTunnel upserts a tunnel row and its events in one transaction; the token arrives already encrypted.
	SaveTunnel(ctx context.Context, t Tunnel, evts ...eventbus.OutboxEvent) error
	// GetTunnel returns one tunnel row, or ErrNotFound.
	GetTunnel(ctx context.Context, tunnelID string) (*Tunnel, error)
	// ListTunnels returns every tunnel row, oldest first.
	ListTunnels(ctx context.Context) ([]*Tunnel, error)
	// UpdateTunnelStatus stores the connector status the provider reported, leaving every other column alone.
	UpdateTunnelStatus(ctx context.Context, tunnelID, status string) error
	// DeleteTunnel removes a tunnel row and its outbox events in one transaction.
	DeleteTunnel(ctx context.Context, tunnelID string, evts ...eventbus.OutboxEvent) error

	// SaveAccessServiceToken upserts the instance's one Access service token; the secret arrives already encrypted.
	SaveAccessServiceToken(ctx context.Context, t ServiceToken) error
	// GetAccessServiceToken returns the stored service token, or ErrNotFound.
	GetAccessServiceToken(ctx context.Context) (*ServiceToken, error)
	// DeleteAccessServiceToken removes the stored service token, or returns ErrNotFound.
	DeleteAccessServiceToken(ctx context.Context) error

	// SaveGateway upserts a gateway row and its outbox events in one transaction.
	SaveGateway(ctx context.Context, g Gateway, evts ...eventbus.OutboxEvent) error
	// GetGateway returns one gateway row, or ErrNotFound.
	GetGateway(ctx context.Context, gatewayID string) (*Gateway, error)
	// GetGatewayByNetwork returns the gateway whose home network is dockerNetwork, or ErrNotFound.
	GetGatewayByNetwork(ctx context.Context, dockerNetwork string) (*Gateway, error)
	// ListGateways returns every gateway row, oldest first.
	ListGateways(ctx context.Context) ([]*Gateway, error)
	// ListGatewaysByMachine returns a machine's gateways, oldest first, for the wizard's reuse-or-provision step.
	ListGatewaysByMachine(ctx context.Context, machine string) ([]*Gateway, error)
	// DeleteGateway removes a gateway row and its outbox events in one transaction.
	DeleteGateway(ctx context.Context, gatewayID string, evts ...eventbus.OutboxEvent) error

	// SaveExposure upserts an exposure row and its outbox events in one transaction.
	SaveExposure(ctx context.Context, e Exposure, evts ...eventbus.OutboxEvent) error
	// GetExposure returns one exposure row, or ErrNotFound.
	GetExposure(ctx context.Context, exposureID string) (*Exposure, error)
	// ListExposures returns every exposure row, oldest first.
	ListExposures(ctx context.Context) ([]*Exposure, error)
	// ListExposuresByGateway returns a gateway's exposures, used to refuse a gateway delete while exposures exist.
	ListExposuresByGateway(ctx context.Context, gatewayID string) ([]*Exposure, error)
	// ListExposuresByService returns a container's exposures, keyed by service_id.
	ListExposuresByService(ctx context.Context, serviceID string) ([]*Exposure, error)
	// ListExposuresByServiceName returns exposures by the legacy name column, for the by-name alias route only: stacks on
	// different machines can share the name.
	ListExposuresByServiceName(ctx context.Context, serviceName string) ([]*Exposure, error)
	// ListExposuresByStack returns a stack's own exposures, oldest first: those of its containers, and those of no container
	// that carry its slug or name where no other stack's claim is as good.
	ListExposuresByStack(ctx context.Context, stackID string) ([]*Exposure, error)
	// ListExposuresByStacks is ListExposuresByStack for several stacks in one statement, by stack id.
	ListExposuresByStacks(ctx context.Context, stackIDs []string) (map[string][]*Exposure, error)
	// ListHostnamesInUse returns those of hostnames, given in lower case, that an exposure, a service or a tunnel has.
	ListHostnamesInUse(ctx context.Context, hostnames []string) ([]string, error)
	// DeleteExposure removes an exposure row and its outbox events in one transaction.
	DeleteExposure(ctx context.Context, exposureID string, evts ...eventbus.OutboxEvent) error

	// GetTrial returns one trial, or ErrNotFound.
	GetTrial(ctx context.Context, trialID string) (*Trial, error)
	// ListOpenTrials returns the trials still pending or being reverted, soonest deadline first.
	ListOpenTrials(ctx context.Context) ([]*Trial, error)
	// TrialsLive reports whether trials are switched on or one is still pending or being reverted.
	TrialsLive(ctx context.Context) (bool, error)
	// ListClosedGatewayIDs returns the gateways a trial may still remove or a failed revert left behind.
	ListClosedGatewayIDs(ctx context.Context) ([]string, error)
	// SaveGatewayOnTrial saves a new gateway and, when trials are on at that moment, its trial, in one transaction;
	// it returns the trial that applies, nil when none.
	SaveGatewayOnTrial(ctx context.Context, g Gateway, t Trial, evts ...eventbus.OutboxEvent) (*Trial, error)
	// SaveExposureOnTrial saves a new exposure in one transaction with its trial: the pending one already stored under
	// t's id, which it joins, or t itself when trials are on at that moment. It returns the trial that applies.
	SaveExposureOnTrial(ctx context.Context, e Exposure, t Trial, evts ...eventbus.OutboxEvent) (*Trial, error)
	// RemoveOnTrial deletes an exposure or gateway row for a revert and notes it on the trial in one transaction.
	RemoveOnTrial(ctx context.Context, trialID, kind, id string, evts ...eventbus.OutboxEvent) error
	// DueTrials returns the pending and reverting trials whose deadline is at or before now.
	DueTrials(ctx context.Context, now time.Time) ([]*Trial, error)
	// ListTrialsToShow returns the open trials and those whose revert failed, soonest deadline first.
	ListTrialsToShow(ctx context.Context) ([]*Trial, error)
	// NextTrialDeadline returns the soonest deadline of a pending trial, or of one reverting that is not due at now yet;
	// ok is false when there is none.
	NextTrialDeadline(ctx context.Context, now time.Time) (at time.Time, ok bool, err error)
	// BringTrialForward makes a reverting trial due at now, so the revert loop, which the write wakes, carries it on.
	BringTrialForward(ctx context.Context, id string, now time.Time) error
	// ClaimTrial moves a due pending trial to reverting, the one decision between a confirm and a revert; false when a
	// confirm or another revert got there first.
	ClaimTrial(ctx context.Context, trialID string, now time.Time) (bool, error)
	// SettleTrial moves a trial from one state to another with its events and, when audit is set, a system audit row,
	// in one transaction; ErrConflict when it is no longer in from.
	SettleTrial(ctx context.Context, trialID, from, to, by string, at time.Time, audit string, evts ...eventbus.OutboxEvent) error
	// GetTrialSettings returns the instance's trial switch; off with the default window when never set.
	GetTrialSettings(ctx context.Context) (TrialSettings, error)
	// SaveTrialSettings stores the switch; turning it off keeps every pending trial still in its window, confirmed by the
	// one who switched it, with an audit row naming them, in the same transaction.
	SaveTrialSettings(ctx context.Context, st TrialSettings, evts ...eventbus.OutboxEvent) error
}
