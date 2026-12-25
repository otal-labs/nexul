-- rewrites rows: marks the exposures whose DNS record was there before them, which Nexul now leaves when they go. Two things prove it
-- of an old row: its trial noted it, or it was saved within a minute of the imported gateway it is on, whose hostnames were live
-- already. Any other old row counts as made by Nexul, which has deleted those records so far: marked by a guess, each of the many
-- it did make would stay behind.
ALTER TABLE dns_exposures ADD COLUMN record_adopted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE dns_tunnels ADD COLUMN record_adopted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE dns_service_hostnames ADD COLUMN record_adopted INTEGER NOT NULL DEFAULT 0;
-- What an adopted record was until Nexul changed it, as JSON, put back when the hostname leaves it; '' while it is unchanged.
ALTER TABLE dns_exposures ADD COLUMN record_before TEXT NOT NULL DEFAULT '';
ALTER TABLE dns_tunnels ADD COLUMN record_before TEXT NOT NULL DEFAULT '';
ALTER TABLE dns_service_hostnames ADD COLUMN record_before TEXT NOT NULL DEFAULT '';
-- The records Nexul made that stayed when the hostname left them, as the instance's own address does, as JSON and as they stood
-- then: a hostname that comes back to one finds Nexul's own record, unless somebody changed it since.
ALTER TABLE dns_tunnels ADD COLUMN left_records TEXT NOT NULL DEFAULT '';
ALTER TABLE dns_service_hostnames ADD COLUMN left_records TEXT NOT NULL DEFAULT '';

-- An imported gateway names its container, one of a stack Nexul does not manage; any other names its stack.
UPDATE dns_exposures SET record_adopted = 1
WHERE record_id <> '' AND (
    id IN (SELECT exposure_id FROM dns_trials WHERE keep_record = 1)
    OR EXISTS (
        SELECT 1 FROM dns_gateways AS g JOIN services AS c ON c.id = g.service_id JOIN stacks AS s ON s.id = c.stack_id
        WHERE g.id = dns_exposures.gateway_id AND s.managed = 0 AND dns_exposures.created_at BETWEEN g.created_at AND g.created_at + 60));
