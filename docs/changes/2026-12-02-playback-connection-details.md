# Show connection details in Now Playing

The admin dashboard shows Local or Remote and HTTP or HTTPS beside the viewer's
address. The labels follow Arc's home network classification and describe the latest
playback request. A configured trusted proxy can supply the viewer's address and HTTPS
scheme. For example, HTTPS can describe the connection to the reverse proxy even when
the proxy talks to Arc over HTTP.

The web UI places both labels on each card so they can be read at a glance. The additive
`local` and `https` fields are returned with active sessions by the existing admin endpoint.
The dashboard omits the labels if either field is absent.

Go coverage checks direct HTTP and TLS, local and remote viewers behind a trusted proxy,
and ignored forwarding headers from untrusted peers. The dashboard browser test checks
the two labels, their absence on older responses, and the existing playback details.

Connection details live in memory with the playback session. Arc adds no new logs
or playback history fields.
