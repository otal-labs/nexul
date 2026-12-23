-- Counts and finds an integration's failed deliveries without reading their payloads, which lie before last_error in the row.
CREATE INDEX IF NOT EXISTS idx_integration_deliveries_failed ON integration_deliveries(install_id, status, last_error)
WHERE status = 'dead' AND substr(last_error, 1, 9) <> 'not sent:';
