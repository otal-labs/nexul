package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

var _ sso.SAMLRepo = (*SSORepo)(nil)

// GetSAML returns the zero SAMLSettings when the instance has none.
func (r *SSORepo) GetSAML(ctx context.Context) (sso.SAMLSettings, error) {
	row, err := r.q.GetSAMLSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return sso.SAMLSettings{}, nil
	}
	if err != nil {
		return sso.SAMLSettings{}, fmt.Errorf("get saml settings: %w", err)
	}
	key, _, err := openOrLost(ctx, r.encKey, row.SpKey, "the SAML service provider key")
	if err != nil {
		return sso.SAMLSettings{}, err
	}
	var certs []string
	if err := json.Unmarshal([]byte(row.IdpCertificates), &certs); err != nil {
		return sso.SAMLSettings{}, fmt.Errorf("read saml idp certificates: %w", err)
	}
	return sso.SAMLSettings{
		MetadataURL: row.MetadataUrl, MetadataXML: row.MetadataXml,
		IdP:            sso.IdPMetadata{EntityID: row.IdpEntityID, SSOURL: row.IdpSsoUrl, Certificates: certs},
		EmailAttribute: row.EmailAttribute, NameAttribute: row.NameAttribute, DisplayName: row.DisplayName, JoinRoleID: row.JoinRoleID,
		Only: row.SamlOnly != 0, SPKey: key, SPCertificate: row.SpCertificate, SPPreviousCertificate: row.SpPreviousCertificate,
		RefreshedAt: timeOrZero(row.RefreshedAt), RefreshError: row.RefreshError,
		UpdatedBy: row.UpdatedBy, UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

// RefreshSAML stores a metadata read while metadataURL and the entity id are still the saved ones; otherwise the
// provider was saved anew meanwhile and the read is dropped.
func (r *SSORepo) RefreshSAML(ctx context.Context, metadataURL string, idp sso.IdPMetadata, at time.Time, refreshErr string, evts ...eventbus.OutboxEvent) error {
	certs, err := json.Marshal(append([]string{}, idp.Certificates...))
	if err != nil {
		return fmt.Errorf("encode saml idp certificates: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).RefreshSAMLMetadata(ctx, sqlcgen.RefreshSAMLMetadataParams{
			IdpSsoUrl: idp.SSOURL, IdpCertificates: string(certs), RefreshedAt: at.Unix(), RefreshError: refreshErr,
			MetadataUrl: metadataURL, IdpEntityID: idp.EntityID,
		})
		if err != nil {
			return fmt.Errorf("refresh saml metadata: %w", err)
		}
		if n == 0 {
			return nil
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SetSAML replaces the SAML settings, with its events in the same transaction.
func (r *SSORepo) SetSAML(ctx context.Context, s sso.SAMLSettings, evts ...eventbus.OutboxEvent) error {
	params, err := r.samlParams(s)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := needOwnerPasskey(ctx, q, func() error { return setSAML(ctx, q, params) }); err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

func setSAML(ctx context.Context, q *sqlcgen.Queries, params sqlcgen.SetSAMLSettingsParams) error {
	if params.SpKey == "" {
		cur, err := q.GetSAMLSettings(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("get saml settings: %w", err)
		}
		params.SpKey = cur.SpKey
	}
	if err := q.SetSAMLSettings(ctx, params); err != nil {
		return fmt.Errorf("set saml settings: %w", err)
	}
	return nil
}

// TurnOnSAMLOnly saves the settings and ends every session not started through single sign-on outside keepUsers', with
// a session.revoked event per session, in one transaction.
func (r *SSORepo) TurnOnSAMLOnly(ctx context.Context, s sso.SAMLSettings, keepUsers []string, evts ...eventbus.OutboxEvent) error {
	params, err := r.samlParams(s)
	if err != nil {
		return err
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := needOwnerPasskey(ctx, q, func() error { return setSAML(ctx, q, params) }); err != nil {
			return err
		}
		revoked, err := endSessionsOutsideSSO(ctx, q, keepUsers)
		if err != nil {
			return err
		}
		return insertOutboxRows(ctx, tx, append(evts, revoked...))
	})
}

// DeleteSAML removes the SAML settings, with its events in the same transaction.
func (r *SSORepo) DeleteSAML(ctx context.Context, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		if err := r.q.WithTx(tx).DeleteSAMLSettings(ctx); err != nil {
			return fmt.Errorf("delete saml settings: %w", err)
		}
		return insertOutboxRows(ctx, tx, evts)
	})
}

// SaveSAMLRequest keeps a sign-in request's id and drops the requests sent before dropBefore, in one write.
func (r *SSORepo) SaveSAMLRequest(ctx context.Context, id string, at, dropBefore time.Time) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.DeleteExpiredSAMLRequests(ctx, dropBefore.Unix()); err != nil {
			return fmt.Errorf("drop expired saml requests: %w", err)
		}
		if err := q.InsertSAMLRequest(ctx, sqlcgen.InsertSAMLRequestParams{ID: id, CreatedAt: at.Unix()}); err != nil {
			return fmt.Errorf("save saml request: %w", classifyWriteErr(err))
		}
		return nil
	})
}

// TakeSAMLRequest deletes the request and reports whether it was waiting and sent at since or later.
func (r *SSORepo) TakeSAMLRequest(ctx context.Context, id string, since time.Time) (bool, error) {
	var taken int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).TakeSAMLRequest(ctx, sqlcgen.TakeSAMLRequestParams{ID: id, CreatedAt: since.Unix()})
		taken = n
		return err
	})
	if err != nil {
		return false, fmt.Errorf("take saml request: %w", err)
	}
	return taken == 1, nil
}

func (r *SSORepo) samlParams(s sso.SAMLSettings) (sqlcgen.SetSAMLSettingsParams, error) {
	sealed, err := r.sealUnlessLost(s.SPKey)
	if err != nil {
		return sqlcgen.SetSAMLSettingsParams{}, fmt.Errorf("encrypt saml service provider key: %w", err)
	}
	certs, err := json.Marshal(append([]string{}, s.IdP.Certificates...))
	if err != nil {
		return sqlcgen.SetSAMLSettingsParams{}, fmt.Errorf("encode saml idp certificates: %w", err)
	}
	return sqlcgen.SetSAMLSettingsParams{
		MetadataUrl: s.MetadataURL, MetadataXml: s.MetadataXML, IdpEntityID: s.IdP.EntityID, IdpSsoUrl: s.IdP.SSOURL,
		IdpCertificates: string(certs), EmailAttribute: s.EmailAttribute, NameAttribute: s.NameAttribute,
		DisplayName: s.DisplayName, JoinRoleID: s.JoinRoleID, SamlOnly: boolToInt(s.Only), SpKey: sealed,
		SpCertificate: s.SPCertificate, SpPreviousCertificate: s.SPPreviousCertificate, RefreshedAt: secondsOrZero(s.RefreshedAt),
		RefreshError: s.RefreshError, UpdatedBy: s.UpdatedBy, UpdatedAt: s.UpdatedAt.Unix(),
	}, nil
}
