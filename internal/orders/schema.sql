CREATE TABLE IF NOT EXISTS orders (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    amount bigint NOT NULL CHECK (amount > 0),
    description text NOT NULL,
    status text NOT NULL CHECK (status IN ('NEW', 'FINISHED', 'CANCELLED')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS orders_user_idx ON orders (user_id, created_at, id);
CREATE TABLE IF NOT EXISTS outbox (
    event_id text PRIMARY KEY,
    order_id text NOT NULL UNIQUE REFERENCES orders(id),
    payload bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at timestamptz
);
CREATE INDEX IF NOT EXISTS outbox_pending_idx ON outbox (created_at, event_id) WHERE sent_at IS NULL;
