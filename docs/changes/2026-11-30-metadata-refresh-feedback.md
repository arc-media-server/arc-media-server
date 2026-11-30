# Show and season metadata refresh feedback

Arc shows when it is updating a show's metadata. The show's poster displays a
refresh indicator while the job runs. Season posters show the same indicator
while the server is fetching or saving the corresponding season in the displayed
order. The status text also appears on phones where the title-page poster is
hidden. The spinner respects the system's reduced-motion preference.

Activity uses the server's existing live updates and progress tracker. TMDB
still fetches seasons in batches, and no delays have been added. If the displayed
order differs from the one being processed, Arc indicates show progress without
identifying a different season by number.

The admin Activity menu opens Activity history. It shows timestamped show
starts and outcomes, season completions, and the existing recent server tasks.
The metadata timeline keeps the most recent 100 milestones in memory and resets
with the server. It links each record back to its show and groups episode
updates by season. Existing logs still record refresh outcomes and failures.

Validation uses an isolated browser fixture that holds a provider's season
request and checks the running indicators, the completed history, and admin
access. The activity tracker test covers concurrent shows and bounded retention.
