-- What each base stack's scorecard failed at its last look (ADR 0356), so a rule that starts failing is told from one
-- that always did. A stack without a row has never been looked at and starts none.
CREATE TABLE IF NOT EXISTS stack_scorecards (
    stack_id   TEXT    PRIMARY KEY REFERENCES stacks(id) ON DELETE CASCADE,
    failing    TEXT    NOT NULL DEFAULT '[]',
    checked_at INTEGER NOT NULL
) WITHOUT ROWID;

-- A project's campaigns, one per scorecard rule: while enabled, each stack failing the rule gets a ticket. No project has
-- one until someone switches it on.
CREATE TABLE IF NOT EXISTS scorecard_campaigns (
    project_id TEXT    NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rule       TEXT    NOT NULL,
    play_id    TEXT    NOT NULL DEFAULT '',
    enabled    INTEGER NOT NULL DEFAULT 0,
    updated_by TEXT    NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (project_id, rule)
) WITHOUT ROWID;

-- The newest ticket a campaign filed for a stack's rule, so a stack has one open at a time.
CREATE TABLE IF NOT EXISTS scorecard_campaign_tickets (
    stack_id  TEXT NOT NULL REFERENCES stacks(id) ON DELETE CASCADE,
    rule      TEXT NOT NULL,
    ticket_id TEXT NOT NULL,
    PRIMARY KEY (stack_id, rule)
) WITHOUT ROWID;
