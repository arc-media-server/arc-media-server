package store

// Pad the title and replace common punctuation so the title signals match
// words and phrases. A passing mention in a synopsis never makes the row.
const festiveTitle = `(' ' || LOWER(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(
	items.title, '-', ' '), ':', ' '), '.', ' '), ',', ' '), '!', ' '), '?', ' ')) || ' ')`

const christmasFilmSQL = `items.kind = 'movie' AND (` +
	festiveTitle + ` LIKE '% christmas %' OR ` +
	festiveTitle + ` LIKE '% xmas %' OR ` +
	festiveTitle + ` LIKE '% x mas %' OR ` +
	festiveTitle + ` LIKE '% santa claus %' OR ` +
	festiveTitle + ` LIKE '% santa clause %' OR ` +
	festiveTitle + ` LIKE '% grinch %' OR
	EXISTS (SELECT 1 FROM item_keywords k WHERE k.item_id = items.id
		AND k.keyword IN ('christmas', 'christmas eve', 'christmas carol', 'christmas spirit',
			'christmas horror', 'christmas movie', 'santa claus', 'saving christmas', 'xmas')))`
