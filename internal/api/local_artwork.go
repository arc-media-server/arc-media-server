package api

import (
	"os"
	"strconv"

	"ams/internal/artwork"
)

// localArtworkRevision versions sidecar artwork without opening or reading its contents.
// A missing file gets a different key from one present at the same path.
func localArtworkRevision(path string) string {
	if info, err := os.Stat(path); err == nil {
		return artwork.Key(path + "\x00" + strconv.FormatInt(info.ModTime().UnixNano(), 10) +
			":" + strconv.FormatInt(info.Size(), 10))
	}
	return artwork.Key(path)
}
