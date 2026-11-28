ALTER TABLE downloads ADD COLUMN quality TEXT NOT NULL DEFAULT '' CHECK (quality IN ('', '1080p', '720p', '480p'));
ALTER TABLE downloads ADD COLUMN output_size INTEGER NOT NULL DEFAULT 0 CHECK (output_size >= 0);
