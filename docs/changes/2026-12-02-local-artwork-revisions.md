# Refresh Kodi's cache for replaced local artwork

Version URLs for artwork files beside the media by their path, modification time and size.
Replacing a poster or backdrop at the same path gives Kodi a different texture cache key
when Arc next fetches metadata. This applies to item artwork, series artwork on episode
cards and locally supplied season posters.

The server stats local artwork when constructing its URLs and does not read the image to
compute a hash. Files replaced with identical size and modification time keep the same
version. Existing image serving, provider image caching and logging are unchanged.
