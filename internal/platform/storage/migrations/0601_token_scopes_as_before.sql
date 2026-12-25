-- rewrites rows: scopes of every integration and every automation a person made, one entry added to each (ADR 0599)
-- A permission now opens the routes that check it, and what an old scope opened is no set of them: chat:write wrote a note
-- on a ticket, but tickets:write in its place would write the ticket too. So a token made before keeps what it opened, by
-- this mark. A shipped default's scopes come from the code at every start, so it needs none.
UPDATE integration_installs SET scopes = json_insert(scopes, '$[#]', 'as_before:0599')
WHERE json_array_length(iif(json_valid(scopes), scopes, '[]')) > 0
    AND NOT EXISTS (SELECT 1 FROM json_each(iif(json_valid(integration_installs.scopes), integration_installs.scopes, '[]')) WHERE value = 'as_before:0599');

-- automations.scopes is JSON text in a BLOB, possibly empty; json_each would read a raw BLOB as JSONB.
UPDATE automations SET scopes = CAST(json_insert(CAST(scopes AS TEXT), '$[#]', 'as_before:0599') AS BLOB)
WHERE kind <> 'default'
    AND json_array_length(iif(json_valid(CAST(scopes AS TEXT)), CAST(scopes AS TEXT), '[]')) > 0
    AND NOT EXISTS (SELECT 1 FROM json_each(iif(json_valid(CAST(automations.scopes AS TEXT)), CAST(automations.scopes AS TEXT), '[]')) WHERE value = 'as_before:0599');
