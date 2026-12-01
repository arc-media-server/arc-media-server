ALTER TABLE sessions ADD COLUMN bound_profile_id TEXT REFERENCES users(id) ON DELETE CASCADE
    CHECK (bound_profile_id IS NULL OR user_id IS NULL OR user_id = bound_profile_id);

CREATE INDEX sessions_bound_profile ON sessions (bound_profile_id) WHERE bound_profile_id IS NOT NULL;
