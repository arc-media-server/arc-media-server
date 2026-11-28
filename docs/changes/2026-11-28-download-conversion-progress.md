# Download conversion progress

Download descriptors report an optional `progress_percent` during a converted download.
The estimate uses output media time from FFmpeg and rises to 99% while Arc verifies and
publishes the copy. A ready converted record reports 100%. Original, queued and failed
records omit the field. The estimate stays in worker memory, and a restarted conversion
starts from the beginning. Clients keep using the existing authenticated polling endpoints.

Go tests exercise the timestamp parser and poll an authenticated API while an actual FFmpeg
conversion finishes verification. No per-frame logs or database writes were added.
