-- Season posters chosen by hand belong to a season of one episode order: the aired orders, DVD,
-- absolute, episode groups and custom orders each number their seasons their own way.
-- season_art keeps only what providers and the show's folder give, by aired season.
CREATE TABLE ordering_season_art (
    ordering_id   INTEGER NOT NULL REFERENCES orderings (id) ON DELETE CASCADE,
    season_number INTEGER NOT NULL,
    chosen_path   TEXT    NOT NULL,
    PRIMARY KEY (ordering_id, season_number)
);
-- Posters already chosen were for the aired seasons: they move to the show's aired orders (or,
-- for a show without one, to each of its orders).
INSERT INTO ordering_season_art (ordering_id, season_number, chosen_path)
SELECT o.id, a.season_number, a.chosen_path FROM season_art a JOIN orderings o ON o.series_id = a.series_id
WHERE a.chosen_path <> '' AND (o.source IN ('tmdb_aired', 'tvdb_aired') OR NOT EXISTS (
    SELECT 1 FROM orderings x WHERE x.series_id = a.series_id AND x.source IN ('tmdb_aired', 'tvdb_aired')));
DELETE FROM season_art WHERE poster_path = '' AND local_poster = '';
ALTER TABLE season_art DROP COLUMN chosen_path;
