package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ connectors.AppConfigStore = (*ConnectorAppConfigRepo)(nil)

// ConnectorAppConfigRepo stores one instance-wide OAuth app registration per connector.
type ConnectorAppConfigRepo struct {
	db     *sql.DB
	w      *Serializer
	encKey []byte
	q      *sqlcgen.Queries
	// StubAPI is handed out as every config's StubAPI, for tests alone.
	StubAPI string
}

// GetAppConfig returns connectorID's config, decrypted, or a zero AppConfig if never set.
func (r *ConnectorAppConfigRepo) GetAppConfig(ctx context.Context, connectorID string) (connectors.AppConfig, error) {
	row, err := r.q.GetConnectorAppConfig(ctx, connectorID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return connectors.AppConfig{ConnectorID: connectorID}, nil
		}
		return connectors.AppConfig{}, fmt.Errorf("get connector app config %s: %w", connectorID, err)
	}
	c := connectors.AppConfig{ConnectorID: row.ConnectorID, ClientID: row.ClientID, StubAPI: r.StubAPI, AppSlug: row.AppSlug}
	if c.ClientSecret, _, err = openOrLost(ctx, r.encKey, row.ClientSecret, "the client secret of "+connectorID); err != nil {
		return connectors.AppConfig{}, err
	}
	if c.PrivateKey, _, err = openOrLost(ctx, r.encKey, row.PrivateKey, "the private key of "+connectorID); err != nil {
		return connectors.AppConfig{}, err
	}
	return c, nil
}

// SetPrivateKey encrypts and stores connectorID's private key, or clears it when privateKey is empty.
func (r *ConnectorAppConfigRepo) SetPrivateKey(ctx context.Context, connectorID, privateKey string, evts ...eventbus.OutboxEvent) error {
	enc, err := sealSetting(r.encKey, privateKey, "encrypt private key "+connectorID)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).SetConnectorAppPrivateKey(ctx, sqlcgen.SetConnectorAppPrivateKeyParams{PrivateKey: enc, ConnectorID: connectorID})
		if err := affectedOne(n, err, "save private key %s", connectorID); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SetAppConfig upserts connectorID's config, encrypting the secret before it reaches SQL, for setup or rotation.
func (r *ConnectorAppConfigRepo) SetAppConfig(ctx context.Context, c connectors.AppConfig, evts ...eventbus.OutboxEvent) error {
	encSecret, err := sealSetting(r.encKey, c.ClientSecret, "encrypt client secret "+c.ConnectorID)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).SetConnectorAppConfig(ctx, sqlcgen.SetConnectorAppConfigParams{
			ConnectorID: c.ConnectorID, ClientID: c.ClientID, ClientSecret: encSecret, AppSlug: c.AppSlug,
		})
		if err != nil {
			return fmt.Errorf("save connector app config %s: %w", c.ConnectorID, err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}
