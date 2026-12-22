-- Serves ListIntegrationInstalls: each integration's newest delivery, without reading its others.
CREATE INDEX IF NOT EXISTS idx_integration_deliveries_newest ON integration_deliveries(install_id, created_at, id);
