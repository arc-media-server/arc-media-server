ALTER TABLE items ADD COLUMN episode_refresh_issues INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN episode_refresh_attempted INTEGER NOT NULL DEFAULT 0;

-- Existing matched episodes can already have one of these explicit placeholders.
UPDATE items SET episode_refresh_issues = 1
WHERE kind = 'episode' AND metadata_state = 'matched'
    AND LOWER(TRIM(title)) IN ('', 'tba', 'tba.', 'tbd', 'tbd.', 't.b.a.', 't.b.d.', 'to be announced', 'to be determined');

CREATE INDEX items_episode_refresh_retry ON items(parent_id) WHERE kind = 'episode' AND metadata_state = 'matched' AND episode_refresh_issues <> episode_refresh_attempted;
