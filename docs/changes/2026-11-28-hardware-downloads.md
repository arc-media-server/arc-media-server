# Hardware encoding for downloads

Converted downloads use the H.264 device already selected in Playback & transcoding when hardware
acceleration is enabled. They still decode, resize and tone-map in software and keep the existing
MP4, AAC stereo and preset bitrate limits. When an encoder fails, Arc discards its partial output
and attempts software encoding once.

Live hardware playback takes priority. It can stop the download encoder and waits for that process
to exit before opening its own encoder. Download preparation starts again when the encoder is free.
Parallel download preparation and the playback conversion limit follow their existing policies.
Progress may restart after a handoff or a CPU retry. Original downloads continue to deliver source
bytes.

The server logs a hardware attempt picking CPU fallback with a download ID and encoder name.
Handoffs are debug events. No file path, FFmpeg arguments or raw diagnostics are recorded by this
change.

Fixtures cover device selection, tone-map and upload order, the video bitrate ceiling, playback
admission, partial output cleanup and a resumed download. Download and transcode regression tests
use generated media. Physical GPU performance and output still require validation.
