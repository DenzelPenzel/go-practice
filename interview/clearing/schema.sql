CREATE TABLE IF NOT EXISTS inbox_events (
    event_id text NOT NULL,
    execution_id text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    payload jsonb NOT NULL,
    status text NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'APPLIED', 'DUPLICATE', 'CONFLICT')),
    error text,
    PRIMARY KEY (event_id),
    UNIQUE (event_id, execution_id, revision)
);

CREATE INDEX IF NOT EXISTS inbox_pending_revision_idx
    ON inbox_events (execution_id, revision, event_id)
    WHERE status = 'PENDING';

CREATE TABLE IF NOT EXISTS execution_state (
    execution_id text NOT NULL,
    revision bigint NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'UNINITIALIZED'
        CHECK (status IN ('UNINITIALIZED', 'ACTIVE', 'CANCELLED')),
    order_id text NOT NULL DEFAULT '',
    side text NOT NULL DEFAULT '',
    qty bigint NOT NULL DEFAULT 0,
    price_minor bigint,
    pending_revision bigint, -- Lowest pending revision for this execution. NULL if no events are pending.
    PRIMARY KEY (execution_id)
);

CREATE INDEX IF NOT EXISTS execution_ready_idx
    ON execution_state (execution_id)
    WHERE pending_revision IS NOT NULL
      AND (status = 'CANCELLED' OR pending_revision <= revision + 1);

CREATE TABLE IF NOT EXISTS ledger (
    execution_id text NOT NULL,
    revision bigint NOT NULL,
    event_id text NOT NULL,
    position_delta bigint NOT NULL,
    cash_delta_minor bigint NOT NULL,
    PRIMARY KEY (execution_id, revision),
    UNIQUE (event_id),
    CONSTRAINT ledger_inbox_identity_fkey
        FOREIGN KEY (event_id, execution_id, revision)
        REFERENCES inbox_events (event_id, execution_id, revision),
    FOREIGN KEY (execution_id) REFERENCES execution_state (execution_id)
);
