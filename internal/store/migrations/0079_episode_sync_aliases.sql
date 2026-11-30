ALTER TABLE items ADD COLUMN episode_sync_aliases TEXT NOT NULL DEFAULT '';

CREATE INDEX items_episode_sync_aliases ON items(id) WHERE kind = 'episode' AND episode_sync_aliases <> '';
