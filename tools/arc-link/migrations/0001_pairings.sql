CREATE TABLE pairings (
    code TEXT PRIMARY KEY NOT NULL,
    request_id TEXT NOT NULL UNIQUE,
    poll_hash TEXT NOT NULL,
    device TEXT NOT NULL,
    public_key TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    origin TEXT,
    offer_id TEXT
);

CREATE INDEX pairings_expiry ON pairings (expires_at);
