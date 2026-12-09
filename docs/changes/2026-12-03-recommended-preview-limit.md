# Smaller Recommended previews

Clients can request a smaller initial batch from query-backed Recommended rows using
`limit` on the existing library Recommended endpoint. Each row keeps its usual ID and
continuation link. Requests without a limit keep the 20-item default. Curated rows keep
their own selection and ordering.

The existing Recommended debug timings also cover smaller previews. The change adds
no logging and does not alter the continuation response.
