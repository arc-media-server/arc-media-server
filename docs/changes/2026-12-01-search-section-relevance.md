# Put the strongest title matches first in web search

Web search compares the highest-ranked movie with the highest-ranked TV show.
When a show matches better, TV Shows appears above Movies. Movies leads when
the best scores tie. Both sections keep their existing title rankings, and
the other result sections keep their order and placement.

The search response includes an optional top title category from its existing
scores. The web UI falls back to Movies first if that field is absent. The
change uses the same access-filtered results and makes no additional queries
or log entries.

A browser fixture exercises an exact show match, an exact movie match, and a
tie against the real search endpoint.
