-- 025_instance_leases_and_p2.sql
-- Single-writer HA leader election leases with monotonic fencing tokens.

CREATE TABLE IF NOT EXISTS instance_leases (
    lease_key      TEXT PRIMARY KEY,
    holder_id      TEXT NOT NULL,
    fencing_token  INTEGER NOT NULL DEFAULT 1,
    expires_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_instance_leases_expires_at ON instance_leases (expires_at);
