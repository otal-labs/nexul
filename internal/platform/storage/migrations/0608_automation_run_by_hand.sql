-- run_inputs is the values an automation asks for when someone runs it by hand, a JSON Schema its code declares as it does
-- config_schema (ADR 0608); '' is code that takes no run by hand, which every automation is until its code says otherwise.
ALTER TABLE automations ADD COLUMN run_inputs TEXT NOT NULL DEFAULT '';
-- Who started a run by hand and the values they gave, secrets masked; '' for a run an event started, as every earlier one is.
ALTER TABLE automation_runs ADD COLUMN started_by TEXT NOT NULL DEFAULT '';
ALTER TABLE automation_runs ADD COLUMN inputs TEXT NOT NULL DEFAULT '';
