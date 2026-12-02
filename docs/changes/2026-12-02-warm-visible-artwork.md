# Prepare artwork for the first visible TV cards

An optional browse request header lets Arc Server prepare up to six card images while Kodi
receives and binds Continue Watching or the first Library page. This uses the same fitted
variants and shared resize slots as ordinary image requests. One batch can run at a time,
resizing one already cached original at a time. It creates no provider traffic.

The debug log records how many variants a batch warmed and how long it took. Warm-up failures
use the artwork key and width at debug level. No URLs or credentials are logged.
