# Diagnose slow first Library pages

Arc records how long the first page of a Library spent loading catalogue rows and their total,
attaching card and profile data, counting A–Z letters when requested, scheduling artwork warming,
and writing the response. The request ID matches the one Kodi already reports. A slow handler
can be distinguished from a wait before the handler or elsewhere between the server and Kodi.

Timing for fast pages appears with detailed logging enabled. Completed pages taking at least
two seconds can be recorded at warning level through the existing rate limit. Records contain
numeric library and request IDs, item count, and elapsed times. The response and browse behaviour
stay the same.
