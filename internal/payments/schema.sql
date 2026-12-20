CREATE TABLE IF NOT EXISTS accounts (
    user_id text PRIMARY KEY,
    balance bigint NOT NULL DEFAULT 0 CHECK (balance >= 0)
);
CREATE TABLE IF NOT EXISTS inbox (
    event_id text PRIMARY KEY,
    order_id text NOT NULL UNIQUE,
    user_id text NOT NULL,
    amount bigint NOT NULL CHECK (amount > 0),
    received_at timestamptz NOT NULL DEFAULT now(),
    processed_at timestamptz
);
CREATE TABLE IF NOT EXISTS inbox_deliveries (
    event_id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES inbox(order_id)
);
INSERT INTO inbox_deliveries (event_id, order_id)
    SELECT event_id, order_id FROM inbox ON CONFLICT DO NOTHING;
CREATE INDEX IF NOT EXISTS inbox_pending_idx ON inbox (received_at, event_id) WHERE processed_at IS NULL;
CREATE TABLE IF NOT EXISTS outbox (
    event_id text PRIMARY KEY,
    order_id text NOT NULL UNIQUE REFERENCES inbox(order_id),
    payload bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at timestamptz
);
CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox (created_at, event_id) WHERE sent_at IS NULL;
