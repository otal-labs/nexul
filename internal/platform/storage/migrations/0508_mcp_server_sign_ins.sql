-- A server a person signs in to in the browser instead of giving a key (ADR 0531). sign_in_secret is sealed: the app Nexul is
-- there and the tokens of the sign-in; empty for a server with a key. signed_in_by is who signed in.
ALTER TABLE mcp_servers ADD COLUMN sign_in_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_servers ADD COLUMN signed_in_by TEXT NOT NULL DEFAULT '';
ALTER TABLE mcp_servers ADD COLUMN signed_in_at INTEGER NOT NULL DEFAULT 0;
