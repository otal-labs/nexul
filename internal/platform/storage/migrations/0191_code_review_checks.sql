-- A pull request's newest check run of each name on its newest commit, mirrored from git.check_run (ADR 0218).
CREATE TABLE IF NOT EXISTS code_review_checks (
    review_id   TEXT    NOT NULL REFERENCES code_reviews(id) ON DELETE CASCADE,
    name        TEXT    NOT NULL,
    run_id      INTEGER NOT NULL,
    head_sha    TEXT    NOT NULL,
    status      TEXT    NOT NULL,
    conclusion  TEXT    NOT NULL DEFAULT '',
    url         TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (review_id, name)
);
