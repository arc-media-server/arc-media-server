# Prefer aired episode IDs

Arc now prefers the standard aired episode IDs from TMDB and TheTVDB when
saving provider references. The episode's existing catalog key still identifies
the record used for file numbering. Changing the metadata reference leaves the
file, watch history and display settings attached to the same item.

Arc keeps a distinct alternate-order ID when it resolves to a unique aired
episode with the same title and original air date. Different runtimes, when
both are known, rule out an alias. A source episode available only in an
alternate order keeps its own provider ID. Arc leaves the cross-provider ID empty when there is
no unique aired reference.

The first scan fetches the selected file order and the standard order for the
providers it needs. The full metadata pass still discovers other available
orders for the order picker. Existing episodes pick up the new references on
their next manual or scheduled metadata refresh.

Watch sync and one-time watch imports accept verified alternate IDs. Watch
sync still rejects inconsistent provider IDs and ambiguous catalog matches.
An existing sync baseline survives the promotion of an alternate ID to its
verified aired ID.

The Sanctuary regression fixture uses TMDB 59945, TVDB aired 7831897 and
TVDB DVD 389374. It checks refreshes, matching against both TVDB IDs, one-time
imports and file placement on isolated provider and database fixtures.
The existing sync preview and metadata refresh logging cover the outcomes.
