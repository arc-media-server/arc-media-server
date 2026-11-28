# Dashboard download activity

The admin Dashboard shows live download preparation and media transfers below Now Playing.
Each entry identifies the title, profile, named device and selected quality. Conversions
show the worker's percentage when available. Transfers count bytes written in the current
HTTP response. A range request can cover part of a file, so the Dashboard labels the count
as belonging to the request. The live list can miss a transfer that starts and ends between polls. Offline playback and
local file verification stay on the device.

The server keeps only active worker and request state in memory. The endpoint uses the same
admin boundary as Now Playing. It exposes titles and display names without source paths or
session identifiers. Artwork, caption and HEAD requests remain outside the live list.
There are no new logs, settings, database writes or playback history entries.
