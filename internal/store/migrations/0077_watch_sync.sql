CREATE TABLE watch_sync_links (
    id TEXT PRIMARY KEY,
    provider TEXT NOT NULL UNIQUE CHECK (provider IN ('plex', 'jellyfin')),
    connection TEXT NOT NULL,
    profiles TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    summary TEXT NOT NULL DEFAULT ''
);

CREATE TABLE watch_sync_baselines (
    link_id TEXT NOT NULL REFERENCES watch_sync_links(id) ON DELETE CASCADE,
    profile_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item_id TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    identity TEXT NOT NULL,
    played INTEGER NOT NULL CHECK (played IN (0, 1)),
    PRIMARY KEY (link_id, profile_id, item_id)
);

CREATE INDEX watch_sync_baselines_profile ON watch_sync_baselines(profile_id);
CREATE INDEX watch_sync_baselines_item ON watch_sync_baselines(item_id);
