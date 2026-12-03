// Package api serves AMS's native REST API.
package api

import (
	"ams/internal/activity"
	"ams/internal/background"
	"ams/internal/downloads"
	"ams/internal/notify"
	"ams/internal/optimize"
	"ams/internal/remote"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ams/internal/artwork"
	"ams/internal/auth"
	"ams/internal/backup"
	"ams/internal/events"
	"ams/internal/logbuf"
	"ams/internal/metadata"
	"ams/internal/opensubtitles"
	"ams/internal/palette"
	"ams/internal/scanner"
	"ams/internal/settings"
	"ams/internal/store"
	"ams/internal/subtitles"
	"ams/internal/sysstats"
	"ams/internal/transcode"
	"ams/internal/trickplay"
	"ams/internal/watchtogether"
	"ams/internal/webui"
)

// Deps is what the API needs from the rest of AMS.
type Deps struct {
	// WorkContext and Workers own accepted asynchronous API work across listener restarts.
	WorkContext   context.Context
	Workers       *sync.WaitGroup
	Downloads     *downloads.Manager
	WatchTogether *watchtogether.Manager
	Events        *events.Hub
	WatchProblem  func(int64) string

	Store            *store.Store
	Scanner          *scanner.Scanner
	Artwork          *artwork.Cache
	Backups          *backup.Manager
	DatabaseSettings DatabaseSettings
	// Activity tracks background work for the Activity menu.
	Activity   *activity.Tracker
	Background *background.Manager
	// Notify sends events to webhooks.
	Notify *notify.Notifier
	// Markers finds intros and credits; told when markers are reset.
	Markers interface{ Wake() }
	// Optimize makes optimized versions.
	Optimize *optimize.Manager
	// Remote is remote access (HTTPS, the router, the outside address).
	Remote *remote.Service
	// Stats samples CPU, memory and network use for the Dashboard.
	Stats *sysstats.Collector
	// AfterRestore reloads runtime settings and brings libraries back in step.
	AfterRestore func(context.Context) error
	// LibrariesChanged runs after a library is added, changed or removed.
	LibrariesChanged func()
	// Settings returns the current settings; ApplySettings checks, saves and applies new ones.
	Settings      func() settings.Settings
	ApplySettings func(ctx context.Context, before, next settings.Settings) error
	// FFprobeStatus describes the ffprobe in use, for the Settings page.
	FFprobeStatus func() any
	// Where artwork the user uploads is kept.
	UploadsDir string
	// Converts files players can't play as they are; nil if unavailable.
	Transcoder *transcode.Manager
	// Finds subtitles online.
	OpenSubtitles *opensubtitles.Client
	// Makes the timeline thumbnails; nil if unavailable.
	Trickplay *trickplay.Manager
	// Reads subtitles; nil if unavailable.
	Subtitles *subtitles.Cache
	// Recent log lines, for the dashboard.
	Logs     *logbuf.Buffer
	Log      *slog.Logger
	Version  string
	Revision string
}

type Server struct {
	postgresOutage    atomic.Int64
	workContext       context.Context
	workers           *sync.WaitGroup
	bulkMu            sync.Mutex
	bulkQueue         *bulkRefreshQueue
	collectionLookups collectionLookupCache
	watchTogether     *watchtogether.Manager
	watchRecheck      time.Duration
	events            *events.Hub
	rows              *rowCache // Home's rows and Recommended, per profile (row_cache.go)
	eventHeartbeat    time.Duration
	requests          requestDiagnostics
	watchProblem      func(int64) string
	background        *background.Manager
	downloads         *downloads.Manager

	store            *store.Store
	scanner          *scanner.Scanner
	artwork          *artwork.Cache
	artworkWarmBusy  atomic.Bool
	palettes         *palette.Cache
	paletteLogMu     sync.Mutex
	paletteWarned    time.Time
	backups          *backup.Manager
	databaseSettings DatabaseSettings
	afterRestore     func(context.Context) error
	librariesChanged func()
	settings         func() settings.Settings
	applySettings    func(ctx context.Context, before, next settings.Settings) error
	ffprobeStatus    func() any
	uploadsDir       string
	previews         *previews
	playing          *nowPlaying
	cast             castTokens
	transcoder       *transcode.Manager
	subtitles        *subtitles.Cache
	trickplay        *trickplay.Manager
	subsOnline       *opensubtitles.Client
	logs             *logbuf.Buffer
	activity         *activity.Tracker
	notify           *notify.Notifier
	markers          interface{ Wake() }
	optimizer        *optimize.Manager
	remote           *remote.Service
	stats            *sysstats.Collector
	imports          importSessions
	importSync       importSyncState
	links            linkCodes
	friendHandoffs   friendHandoffs
	limiter          *auth.Limiter
	setupMu          sync.Mutex
	people           peopleIndex
	log              *slog.Logger
	version          string
	revision         string
}

func New(d Deps) http.Handler {
	s := &Server{workContext: d.WorkContext, workers: d.Workers, background: d.Background, watchProblem: d.WatchProblem, store: d.Store, scanner: d.Scanner, artwork: d.Artwork, backups: d.Backups, databaseSettings: d.DatabaseSettings,
		afterRestore: d.AfterRestore, librariesChanged: d.LibrariesChanged, settings: d.Settings,
		applySettings: d.ApplySettings, ffprobeStatus: d.FFprobeStatus, uploadsDir: d.UploadsDir, previews: &previews{},
		playing: newNowPlaying(), transcoder: d.Transcoder, subtitles: d.Subtitles, trickplay: d.Trickplay, subsOnline: d.OpenSubtitles, logs: d.Logs, activity: d.Activity, notify: d.Notify, markers: d.Markers, optimizer: d.Optimize, remote: d.Remote, stats: d.Stats, limiter: auth.NewLimiter(), log: d.Log, version: d.Version}
	if d.Background != nil {
		d.Background.SetPlayback(func() bool {
			for _, p := range s.playing.list() {
				if !p.paused {
					return true
				}
			}
			return false
		})
	}
	if s.artwork != nil {
		s.palettes = palette.New(s.artwork.PaletteDir())
	}
	s.downloads = d.Downloads
	if s.downloads != nil {
		s.downloads.Playback = func() bool {
			for _, p := range s.playing.list() {
				if !p.paused {
					return true
				}
			}
			return false
		}
	}
	s.watchTogether = d.WatchTogether
	if s.watchTogether == nil {
		s.watchTogether = watchtogether.New(s.log)
	}
	mux := http.NewServeMux()
	s.revision = d.Revision
	s.events = d.Events
	if s.events == nil {
		s.events = events.New()
	}
	s.rows = newRowCache(s.events)
	s.wireWatchNotify()
	s.importSync.wake = make(chan struct{}, 1)
	s.importSync.pending = make(map[string]bool)
	if d.WorkContext != nil {
		s.launchWork(s.importSyncLoop)
	}

	// Anyone: signing in.
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/discover", s.discover)
	mux.HandleFunc("GET /api/auth/status", s.authStatus)
	mux.HandleFunc("POST /api/auth/setup", s.setup)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/profile", s.chooseProfile)
	mux.HandleFunc("DELETE /api/auth/profile", s.leaveProfile)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("POST /api/auth/friend", s.friendLogin)
	mux.HandleFunc("POST /api/auth/link", s.startLink)
	mux.HandleFunc("GET /api/auth/link/{poll}", s.pollLink)
	mux.HandleFunc("GET /api/invites/{token}", s.getInvite)
	mux.HandleFunc("POST /api/invites/{token}", s.acceptInvite)
	mux.HandleFunc("POST /api/auth/friend-handoff/claim", s.claimFriendHandoff)

	// Every profile: watching.
	user, admin := s.signedIn, s.adminOnly
	mux.HandleFunc("POST /api/auth/friend-handoff", user(s.issueFriendHandoff))
	mux.HandleFunc("POST /api/downloads", user(s.createDownload))
	mux.HandleFunc("GET /api/downloads", user(s.listDownloads))
	mux.HandleFunc("GET /api/downloads/{id}", user(s.getDownload))
	mux.HandleFunc("GET /api/downloads/{id}/manifest", user(s.getDownloadManifest))
	mux.HandleFunc("GET /api/downloads/{id}/assets/{asset}", user(s.downloadAsset))
	mux.HandleFunc("HEAD /api/downloads/{id}/assets/{asset}", user(s.downloadAsset))
	mux.HandleFunc("DELETE /api/downloads/{id}", user(s.deleteDownload))
	mux.HandleFunc("POST /api/transcoder/detect", admin(s.detectHardware))
	mux.HandleFunc("GET /api/diagnostics", admin(s.getDiagnostics))
	mux.HandleFunc("PATCH /api/diagnostics", admin(s.setDiagnostics))
	mux.HandleFunc("GET /api/diagnostics/download", admin(s.downloadDiagnostics))
	mux.HandleFunc("GET /api/events", user(s.eventStream))
	mux.HandleFunc("POST /api/watch-together", user(s.createWatchTogether))
	mux.HandleFunc("POST /api/watch-together/join", user(s.joinWatchTogether))
	mux.HandleFunc("GET /api/watch-together/time", user(s.watchTogetherTime))
	mux.HandleFunc("GET /api/watch-together/current", user(s.currentWatchTogether))
	mux.HandleFunc("GET /api/watch-together/people", user(s.peopleWatchTogether))
	mux.HandleFunc("GET /api/watch-together/rooms", user(s.listWatchTogether))
	mux.HandleFunc("POST /api/watch-together/rooms", user(s.createInvitedWatchTogether))
	mux.HandleFunc("POST /api/watch-together/rooms/{id}/join", user(s.acceptWatchTogether))
	mux.HandleFunc("POST /api/watch-together/rooms/{id}/dismiss", user(s.dismissWatchTogether))
	mux.HandleFunc("POST /api/watch-together/{id}/people", user(s.inviteWatchTogether))
	mux.HandleFunc("GET /api/watch-together/{id}", user(s.getWatchTogether))
	mux.HandleFunc("POST /api/watch-together/{id}/leave", user(s.leaveWatchTogether))
	mux.HandleFunc("POST /api/watch-together/{id}/commands", user(s.commandWatchTogether))
	mux.HandleFunc("POST /api/watch-together/{id}/heartbeat", user(s.heartbeatWatchTogether))
	mux.HandleFunc("POST /api/watch-together/{id}/invite", user(s.renewWatchInvite))
	mux.HandleFunc("GET /api/watch-together/{id}/events", user(s.watchTogetherEvents))

	mux.HandleFunc("GET /api/identity", user(s.identity))
	mux.HandleFunc("GET /api/capabilities", user(s.capabilities))
	mux.HandleFunc("GET /api/libraries", user(s.listLibraries))
	mux.HandleFunc("GET /api/libraries/{id}/scan", user(s.scanStatus))
	mux.HandleFunc("POST /api/libraries/{id}/work", admin(s.startLibraryWork))
	mux.HandleFunc("POST /api/libraries/{id}/stop", admin(s.stopLibraryWork))
	mux.HandleFunc("GET /api/labels", admin(s.listLabels))
	mux.HandleFunc("GET /api/openapi.json", s.openAPI)
	mux.HandleFunc("GET /api/activity", admin(s.getActivity))
	mux.HandleFunc("POST /api/activity/{id}/stop", admin(s.stopActivity))
	mux.HandleFunc("GET /api/maintenance", admin(s.getMaintenance))
	mux.HandleFunc("GET /api/maintenance/window", admin(s.maintenanceWindow))
	mux.HandleFunc("POST /api/maintenance/{kind}/run", admin(s.runMaintenance))
	mux.HandleFunc("POST /api/imports", admin(s.startImport))
	mux.HandleFunc("GET /api/webhooks", admin(s.listWebhooks))
	mux.HandleFunc("POST /api/webhooks", admin(s.saveWebhook))
	mux.HandleFunc("PUT /api/webhooks/{id}", admin(s.saveWebhook))
	mux.HandleFunc("DELETE /api/webhooks/{id}", admin(s.deleteWebhook))
	mux.HandleFunc("POST /api/webhooks/{id}/test", admin(s.testWebhook))
	mux.HandleFunc("GET /api/news", user(s.news))
	mux.HandleFunc("GET /api/items/{id}/theme", user(s.theme))
	mux.HandleFunc("GET /api/items/{id}/preroll", user(s.preroll))
	mux.HandleFunc("POST /api/optimize", admin(s.optimizeItems))
	mux.HandleFunc("POST /api/cast", user(s.castLink))
	mux.HandleFunc("POST /api/auth/link/approve", user(s.approveLink))
	mux.HandleFunc("POST /api/auth/link/approve-profile", admin(s.approveProfileLink))
	mux.HandleFunc("POST /api/devices/tools", admin(s.createToolToken))
	mux.HandleFunc("GET /api/devices", admin(s.listDevices))
	mux.HandleFunc("DELETE /api/devices/{id}", admin(s.signOutDevice))
	mux.HandleFunc("GET /api/cast/{token}/{rest...}", s.castStream)
	mux.HandleFunc("OPTIONS /api/cast/{token}/{rest...}", s.castStream)
	mux.HandleFunc("GET /api/remote", admin(s.remoteStatus))
	mux.HandleFunc("POST /api/remote/check", admin(s.remoteCheck))
	mux.HandleFunc("GET /api/optimized", admin(s.listOptimized))
	mux.HandleFunc("DELETE /api/optimized/{file}/{quality}", admin(s.deleteOptimized))
	mux.HandleFunc("GET /api/items/{id}/markers", admin(s.itemMarkers))
	mux.HandleFunc("PUT /api/items/{id}/markers", admin(s.setItemMarkers))
	mux.HandleFunc("DELETE /api/items/{id}/markers", admin(s.resetItemMarkers))
	mux.HandleFunc("GET /api/preroll/{n}", user(s.prerollVideo))
	mux.HandleFunc("POST /api/news/seen", user(s.newsSeen))
	mux.HandleFunc("GET /api/imports/{id}", admin(s.getImport))
	mux.HandleFunc("POST /api/imports/{id}/server", admin(s.chooseImportServer))
	mux.HandleFunc("POST /api/imports/{id}/run", admin(s.runImport))
	mux.HandleFunc("POST /api/imports/{id}/sync", admin(s.createImportSync))
	mux.HandleFunc("GET /api/import-sync", admin(s.listImportSync))
	mux.HandleFunc("POST /api/import-sync/{id}", admin(s.controlImportSync))
	mux.HandleFunc("DELETE /api/import-sync/{id}", admin(s.deleteImportSync))
	mux.HandleFunc("POST /api/items/bulk", admin(s.editItems))
	mux.HandleFunc("POST /api/items/merge", admin(s.mergeItems))
	mux.HandleFunc("POST /api/items/{id}/split", admin(s.splitItem))
	mux.HandleFunc("GET /api/libraries/{id}/filters", user(s.filterDiscovery))
	mux.HandleFunc("GET /api/libraries/{id}/facets", user(s.libraryFacets))
	mux.HandleFunc("GET /api/items/lookup", user(s.lookupItems))
	mux.HandleFunc("POST /api/items/batch", user(s.batchItems))
	mux.HandleFunc("GET /api/items", user(s.cachedRows(s.listItems)))
	mux.HandleFunc("GET /api/items/{id}", user(s.getItem))
	mux.HandleFunc("GET /api/items/{id}/stream", user(s.stream))
	mux.HandleFunc("POST /api/items/{id}/playback-preview", user(s.playbackPreview))
	mux.HandleFunc("POST /api/items/{id}/playback", user(s.startPlayback))
	mux.HandleFunc("POST /api/items/{id}/playback-options", user(s.playbackOptions))
	mux.HandleFunc("GET /api/items/{id}/subtitles", user(s.listSubtitles))
	mux.HandleFunc("GET /api/items/{id}/subtitles/search", admin(s.searchSubtitles))
	mux.HandleFunc("POST /api/items/{id}/subtitles/download", admin(s.downloadSubtitles))
	mux.HandleFunc("GET /api/items/{id}/subtitles/{track}", user(s.subtitleCues))
	mux.HandleFunc("GET /api/items/{id}/subtitles/{track}/vtt", user(s.subtitleVTT))
	mux.HandleFunc("GET /api/items/{id}/subtitles/{track}/ass", user(s.subtitleASS))
	mux.HandleFunc("GET /api/items/{id}/trickplay", user(s.trickplayInfo))
	mux.HandleFunc("GET /api/items/{id}/trickplay/{file}/{sheet}", user(s.trickplaySheet))
	mux.HandleFunc("GET /api/items/{id}/trickplay/{file}/bif", user(s.trickplayBIF))
	mux.HandleFunc("GET /api/transcode/{sid}/{file}", user(s.transcodeFile))
	mux.HandleFunc("POST /api/transcode/{sid}/ping", user(s.pingTranscode))
	mux.HandleFunc("DELETE /api/transcode/{sid}", user(s.stopTranscode))
	mux.HandleFunc("GET /api/items/{id}/images/{type}", user(s.image))
	mux.HandleFunc("GET /api/people/{id}/image", user(s.personImage))
	mux.HandleFunc("GET /api/people/{id}", user(s.getPerson))
	mux.HandleFunc("GET /api/search", user(s.searchAll))
	mux.HandleFunc("GET /api/extras/{id}/stream", user(s.streamExtra))
	mux.HandleFunc("GET /api/libraries/{id}/collections", user(s.cachedRows(s.listCollections)))
	mux.HandleFunc("GET /api/libraries/{id}/folders", user(s.libraryFolders))
	mux.HandleFunc("GET /api/collections/{id}", user(s.cachedRows(s.getCollection)))
	mux.HandleFunc("GET /api/collections/{id}/images/{type}", user(s.collectionImage))
	mux.HandleFunc("GET /api/series/{id}/seasons", user(s.seasons))
	mux.HandleFunc("GET /api/series/{id}/seasons/{n}/image", user(s.seasonImage))
	mux.HandleFunc("GET /api/libraries/{id}/recent-shows", user(s.cachedRows(s.recentlyAddedShows)))
	mux.HandleFunc("GET /api/series/{id}/orderings", user(s.listOrderings))
	mux.HandleFunc("PUT /api/series/{id}/display-ordering", admin(s.setDisplayOrdering))
	mux.HandleFunc("PATCH /api/series/{id}/specials", admin(s.setSpecials))
	mux.HandleFunc("PUT /api/items/{id}/progress", user(s.reportProgress))
	mux.HandleFunc("PUT /api/items/{id}/resume", user(s.setResumePosition))
	mux.HandleFunc("GET /api/watch-history", user(s.watchHistory))
	mux.HandleFunc("POST /api/items/{id}/watch-history", user(s.addWatchViewing))
	mux.HandleFunc("DELETE /api/items/{id}/watch-history/{viewing}", user(s.removeWatchViewing))
	mux.HandleFunc("PUT /api/items/{id}/played", user(s.setPlayed))
	mux.HandleFunc("GET /api/items/{id}/next", user(s.nextEpisode))
	mux.HandleFunc("GET /api/items/{id}/similar", user(s.similar))
	mux.HandleFunc("GET /api/libraries/{id}/recommended/rows/{row}", user(s.recommendedPage))
	mux.HandleFunc("GET /api/libraries/{id}/recommended", user(s.cachedRows(s.recommended)))
	mux.HandleFunc("GET /api/libraries/{id}/recommended/layout", admin(s.getRecommendedLayout))
	mux.HandleFunc("PUT /api/libraries/{id}/recommended/layout", admin(s.setRecommendedLayout))
	mux.HandleFunc("PUT /api/items/{id}/rating", user(s.setUserRating))
	mux.HandleFunc("PUT /api/items/{id}/watchlist", user(s.setWatchlist))
	mux.HandleFunc("GET /api/watchlist", user(s.cachedRows(s.watchlist)))
	mux.HandleFunc("GET /api/home/continue", user(s.cachedRows(s.continueWatching)))
	mux.HandleFunc("GET /api/home/next-up", user(s.cachedRows(s.nextUp)))
	mux.HandleFunc("DELETE /api/home/continue/{id}", user(s.removeFromContinue))
	mux.HandleFunc("POST /api/play-queues", user(s.createPlayQueue))
	mux.HandleFunc("GET /api/play-queues/{id}", user(s.getPlayQueue))
	mux.HandleFunc("PATCH /api/play-queues/{id}", user(s.mutatePlayQueue))
	mux.HandleFunc("DELETE /api/play-queues/{id}", user(s.deletePlayQueue))
	mux.HandleFunc("GET /api/playlists", user(s.listPlaylists))
	mux.HandleFunc("POST /api/playlists", user(s.createPlaylist))
	mux.HandleFunc("GET /api/playlists/{id}", user(s.getPlaylist))
	mux.HandleFunc("PATCH /api/playlists/{id}", user(s.updatePlaylist))
	mux.HandleFunc("DELETE /api/playlists/{id}", user(s.deletePlaylist))
	mux.HandleFunc("POST /api/playlists/{id}/items", user(s.playlistAdd))
	mux.HandleFunc("DELETE /api/playlists/{id}/entries/{entry}", user(s.playlistRemove))
	mux.HandleFunc("PUT /api/playlists/{id}/order", user(s.playlistOrder))
	mux.HandleFunc("GET /api/me/year", user(s.myYear))
	mux.HandleFunc("GET /api/me/prefs", user(s.getPrefs))
	mux.HandleFunc("PATCH /api/me/prefs", user(s.updatePrefs))
	mux.HandleFunc("PUT /api/me/pin", user(s.setOwnPIN))

	// The admin profile: running the server.
	mux.HandleFunc("POST /api/auth/password", admin(s.changePassword))
	mux.HandleFunc("POST /api/profiles/{id}/invite", admin(s.reinviteFriend))
	mux.HandleFunc("GET /api/profiles", admin(s.listProfiles))
	mux.HandleFunc("POST /api/profiles", admin(s.createProfile))
	mux.HandleFunc("PATCH /api/profiles/{id}", admin(s.updateProfile))
	mux.HandleFunc("GET /api/profiles/{id}/prefs", admin(s.getProfilePrefs))
	mux.HandleFunc("PATCH /api/profiles/{id}/prefs", admin(s.updateProfilePrefs))
	mux.HandleFunc("GET /api/home/default", admin(s.getDefaultHome))
	mux.HandleFunc("PUT /api/home/default", admin(s.setDefaultHome))
	mux.HandleFunc("DELETE /api/profiles/{id}", admin(s.deleteProfile))
	mux.HandleFunc("GET /api/playing", admin(s.listPlaying))
	mux.HandleFunc("GET /api/download-activity", admin(s.listDownloadActivity))
	mux.HandleFunc("GET /api/dashboard/resources", admin(s.resources))
	mux.HandleFunc("POST /api/playing/{id}/stop", admin(s.stopPlaying))
	mux.HandleFunc("GET /api/logs", admin(s.serverLog))
	mux.HandleFunc("POST /api/client-logs", user(s.uploadClientLogs))
	mux.HandleFunc("GET /api/client-logs", admin(s.listClientLogDevices))
	mux.HandleFunc("GET /api/client-logs/{id}", admin(s.getClientLogs))
	mux.HandleFunc("GET /api/stats", admin(s.statsOverview))
	mux.HandleFunc("GET /api/stats/history", admin(s.statsHistory))
	mux.HandleFunc("GET /api/stats/storage", admin(s.statsStorage))
	mux.HandleFunc("GET /api/settings", admin(s.getSettings))
	mux.HandleFunc("PATCH /api/settings", admin(s.updateSettings))
	mux.HandleFunc("POST /api/libraries", admin(s.createLibrary))
	mux.HandleFunc("PATCH /api/libraries/{id}", admin(s.updateLibrary))
	mux.HandleFunc("DELETE /api/libraries/{id}", admin(s.deleteLibrary))
	mux.HandleFunc("POST /api/libraries/{id}/scan", admin(s.startScan))
	mux.HandleFunc("GET /api/libraries/{id}/unmatched", admin(s.unmatched))
	mux.HandleFunc("GET /api/libraries/{id}/health", admin(s.libraryHealth))
	mux.HandleFunc("GET /api/libraries/{id}/markers", admin(s.markerCoverage))
	mux.HandleFunc("POST /api/collections", admin(s.createCollection))
	mux.HandleFunc("PATCH /api/collections/{id}", admin(s.updateCollection))
	mux.HandleFunc("DELETE /api/collections/{id}", admin(s.deleteCollection))
	mux.HandleFunc("GET /api/collections/{id}/artwork", admin(s.listCollectionArtwork))
	mux.HandleFunc("PUT /api/collections/{id}/artwork", admin(s.chooseCollectionArtwork))
	mux.HandleFunc("POST /api/collections/{id}/artwork/{type}", admin(s.uploadCollectionArtwork))
	mux.HandleFunc("POST /api/collections/{id}/items", admin(s.collectionAddItems))
	mux.HandleFunc("DELETE /api/collections/{id}/items/{item}", admin(s.collectionRemoveItem))
	mux.HandleFunc("PUT /api/collections/{id}/order", admin(s.orderCollection))
	mux.HandleFunc("POST /api/libraries/{id}/compatibility", admin(s.compatibility))
	mux.HandleFunc("POST /api/libraries/{id}/empty-trash", admin(s.emptyTrash))
	mux.HandleFunc("DELETE /api/items/{id}", admin(s.removeItem))
	mux.HandleFunc("GET /api/health/libraries", admin(s.healthSummary))
	mux.HandleFunc("POST /api/library-previews", admin(s.startPreview))
	mux.HandleFunc("GET /api/library-previews/{id}", admin(s.getPreview))
	mux.HandleFunc("GET /api/folders", admin(s.listFolders))
	mux.HandleFunc("GET /api/settings/database", admin(s.databaseSettingsView))
	mux.HandleFunc("PUT /api/settings/database", admin(s.updateDatabaseSettings))
	mux.HandleFunc("GET /api/backups", admin(s.listBackups))
	mux.HandleFunc("POST /api/backups", admin(s.createBackup))
	mux.HandleFunc("POST /api/backups/{name}/restore", admin(s.restoreBackup))
	mux.HandleFunc("DELETE /api/backups/{name}", admin(s.deleteBackup))
	mux.HandleFunc("PATCH /api/items/{id}", admin(s.editItem))
	mux.HandleFunc("POST /api/items/{id}/refresh", admin(s.refreshItem))
	mux.HandleFunc("POST /api/items/{id}/unmatch", admin(s.unmatchItem))
	mux.HandleFunc("POST /api/items/{id}/analyze", admin(s.analyzeItem))
	mux.HandleFunc("GET /api/items/{id}/artwork", admin(s.listArtwork))
	mux.HandleFunc("GET /api/items/{id}/artwork/palette", user(s.artworkPalette))
	mux.HandleFunc("PUT /api/items/{id}/artwork", admin(s.chooseArtwork))
	mux.HandleFunc("POST /api/items/{id}/artwork/{type}", admin(s.uploadArtwork))
	mux.HandleFunc("GET /api/items/{id}/match", admin(s.matchInfo))
	mux.HandleFunc("GET /api/items/{id}/match/search", admin(s.searchMatches))
	mux.HandleFunc("PUT /api/items/{id}/match", admin(s.setMatch))
	mux.HandleFunc("POST /api/series/{id}/orderings", admin(s.createOrdering))
	mux.HandleFunc("DELETE /api/series/{id}/orderings/{oid}", admin(s.deleteOrdering))
	mux.HandleFunc("PUT /api/series/{id}/orderings/{oid}/entries/{eid}", admin(s.setEntry))
	mux.HandleFunc("DELETE /api/series/{id}/orderings/{oid}/entries/{eid}", admin(s.clearEntry))
	mux.HandleFunc("POST /api/series/{id}/refresh", admin(s.refreshSeries))
	mux.HandleFunc("GET /api/series/{id}/season-art", admin(s.seasonArtList))
	mux.HandleFunc("PATCH /api/series/{id}/seasons/{n}", admin(s.editSeason))
	mux.HandleFunc("GET /api/series/{id}/seasons/{n}/artwork", admin(s.seasonArtwork))
	mux.HandleFunc("PUT /api/series/{id}/seasons/{n}/artwork", admin(s.chooseSeasonArtwork))
	mux.HandleFunc("POST /api/series/{id}/seasons/{n}/artwork", admin(s.uploadSeasonArtwork))
	mux.HandleFunc("/api/", apiFallback(mux))
	mux.Handle("/", webui.Handler())
	return securityHeaders(s.correlateRequests(appCORS(versioned(compressJSON(s.logRequests(mux))))))
}

// itemDTO adds links and files to a stored item.
type itemDTO struct {
	store.Item
	Unavailable bool `json:"unavailable,omitempty" description:"All catalogued files for this title are marked missing."`
	// For episodes, where the caller asks for it: the series' title, and the episode's place in the
	// profile's episode order.
	SeriesTitle   string `json:"series_title,omitempty"`
	SeasonNumber  *int   `json:"season_number,omitempty"`
	EpisodeNumber *int   `json:"episode_number,omitempty"`
	// The current profile's watch state: for movies and episodes, and for series the number of
	// episodes on disk not watched yet.
	UserData       *store.UserData `json:"user_data,omitempty"`
	UnwatchedCount *int            `json:"unwatched_count,omitempty"`
	// On a movie or show's own page: its genres, cast and crew.
	Genres  []string    `json:"genres,omitempty"`
	Labels  []string    `json:"labels,omitempty"`
	Credits []creditDTO `json:"credits,omitempty"`
	Extras  []extraDTO  `json:"extras,omitempty"`
	// On a movie or show's own page: the collections it's in.
	Collections []collectionRef   `json:"collections,omitempty"`
	Images      map[string]string `json:"images,omitempty"`
	Stream      string            `json:"stream_url,omitempty"`
	// The title's theme tune, when there's one beside it.
	Theme         string            `json:"theme_url,omitempty"`
	Files         []store.MediaFile `json:"files,omitempty"`
	OtherEditions []movieEditionRef `json:"other_editions,omitempty"`
}

type movieEditionRef struct {
	ID      string `json:"id"`
	Edition string `json:"edition,omitempty"`
}

// imagePaths returns an item's provider (or uploaded) image path and the local artwork file to use
// instead, for "primary", "backdrop" or "logo". Artwork the user chose (the field is locked) wins over local
// files, which win over the provider's automatic choice.
func imagePaths(it *store.Item, typ string) (path, local string) {
	field := "poster"
	path, local = it.PosterPath, it.LocalPoster
	switch typ {
	case "backdrop":
		field = "backdrop"
		path, local = it.BackdropPath, it.LocalBackdrop
	case "logo":
		field = "logo"
		path, local = it.LogoPath, it.LocalLogo
	}
	if path != "" && slices.Contains(it.LockedFields, field) {
		local = ""
	}
	return path, local
}

func toDTO(it store.Item) itemDTO {
	d := itemDTO{Item: it, Images: map[string]string{}}
	base := "/api/items/" + it.ID
	// The version changes with the image, so each link can be cached by browsers forever.
	for _, typ := range []string{"primary", "backdrop", "logo"} {
		path, local := imagePaths(&it, typ)
		switch {
		case local != "":
			d.Images[typ] = base + "/images/" + typ + "?local=" + localArtworkRevision(local)
		case path != "":
			d.Images[typ] = base + "/images/" + typ + "?v=" + artwork.Key(artwork.Source(it.Kind, typ, path))
			if full := artwork.FullSource(it.Kind, path); typ == "backdrop" && full != "" {
				d.Images["backdrop_full"] = base + "/images/backdrop?size=full&v=" + artwork.Key(full)
			}
		}
	}
	if it.Kind == "movie" || it.Kind == "episode" {
		d.Stream = base + "/stream"
	}
	if it.LocalTheme != "" {
		d.Theme = base + "/theme?v=" + artwork.Key(it.LocalTheme)
	}
	return d
}

// resources: GET /api/dashboard/resources?range=day (admin) is how busy the server has been: CPU,
// memory and data sent, every 2 seconds for the last 5 minutes, or each minute for the last day.
func (s *Server) resources(w http.ResponseWriter, r *http.Request) {
	if s.stats == nil {
		writeError(w, http.StatusNotFound, "not available")
		return
	}
	writeJSON(w, http.StatusOK, s.stats.Recent(r.URL.Query().Get("range") == "day"))
}

// health: GET /api/health. Server name and version.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"name": "Arc Media Server", "version": s.version, "api_version": APIVersion, "status": "ok"})
}

// listLibraries: GET /api/libraries. Libraries with their size and scan status.
func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	requestStage(r, "loading libraries", 0)
	libs, err := s.store.ListLibraries(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	requestStage(r, "counting library titles", 0)
	acc := access(r)
	visible := make([]store.Library, 0, len(libs))
	for _, lib := range libs {
		if acc.LibraryAllowed(lib.ID) {
			visible = append(visible, lib)
		}
	}
	libs = visible
	counts, err := s.store.LibraryCountsFor(r.Context(), libs)
	if err != nil {
		s.fail(w, err)
		return
	}
	type libDTO struct {
		store.Library
		// How many movies or shows it lists.
		Count int            `json:"count"`
		Scan  scanner.Status `json:"scan"`
	}
	out := make([]libDTO, 0, len(libs))
	for _, l := range libs {
		requestStage(r, "reading scanner status", l.ID)
		if !adminFileDetails(r) {
			l.Paths = []string{}
		}
		out = append(out, libDTO{Library: l, Count: counts[l.ID], Scan: profileScanStatus(r, s.scanner.Status(l.ID))})
	}
	requestStage(r, "writing library response", 0)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) libraryFromPath(w http.ResponseWriter, r *http.Request) (*store.Library, bool) {
	requestStage(r, "loading library and checking access", 0)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return nil, false
	}
	lib, err := s.store.GetLibrary(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	if lib == nil || !access(r).LibraryAllowed(lib.ID) {
		writeError(w, http.StatusNotFound, "library not found")
		return nil, false
	}
	return lib, true
}

// scanStatus: GET /api/libraries/{id}/scan. Scan progress.
func (s *Server) scanStatus(w http.ResponseWriter, r *http.Request) {
	if lib, ok := s.libraryFromPath(w, r); ok {
		requestStage(r, "reading scanner status", lib.ID)
		writeJSON(w, http.StatusOK, profileScanStatus(r, s.scanner.Status(lib.ID)))
	}
}

// startScan: POST /api/libraries/{id}/scan. Starts a scan.
func (s *Server) startScan(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.libraryFromPath(w, r)
	if !ok {
		return
	}
	if !s.scanner.Start(lib.ID) {
		writeError(w, http.StatusConflict, "a scan is already running for this library")
		return
	}
	writeJSON(w, http.StatusAccepted, s.scanner.Status(lib.ID))
}

// listItems: GET /api/items. Browse, filter and search. Sorts: title, added, year, release,
// rating, imdb, critics (Rotten Tomatoes), runtime, watched, shuffle (a new order each day). Set
// `reverse=1` to reverse a non-shuffle sort; paging uses a stable ID tie-breaker. Limit is 1–500
// (default 100), offset 0–10000000; invalid or oversized bounds return 400. With title sort,
// `jump=A` through `Z` starts at that letter boundary in the same filtered list (or the next
// available title in the current direction). Use `include_unavailable=1` to include previously
// catalogued titles whose files are all marked missing. The response includes the full filtered `total` and
// actual `offset`; continue with `offset + items.length`, omitting `jump`. `letters=1` adds
// `letters`, the filtered titles counted by the first character of their sort title in A–Z order
// (`a`–`z`, `#` for anything else), so a client can tell where each letter starts. `unmatched=1`
// keeps titles Arc couldn't identify and shows with episodes it couldn't place. Resolutions:
// 4k, 1080, 720, sd. `language` is an original language (2-letter code). `added_within` is days,
// runtimes are minutes, `about` is comma-separated words to find in the title, tagline,
// description or TMDB keywords. `seasonal=christmas` uses film titles and exact Christmas keywords.
// Repeat `label` to match ANY supplied label (case-insensitive);
// profile exclude_labels still takes precedence.
func (s *Server) listItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := store.ItemQuery{
		Kind:    q.Get("kind"),
		Search:  strings.TrimSpace(q.Get("q")),
		Sort:    q.Get("sort"),
		Reverse: q.Get("reverse") == "1",
		Jump:    strings.ToLower(q.Get("jump")),
	}
	query.LibraryID, _ = strconv.ParseInt(q.Get("library_id"), 10, 64)
	var pagingErr error
	query.Limit, query.Offset, pagingErr = pageBounds(q.Get("limit"), q.Get("offset"), 100, 500)
	if pagingErr != nil {
		writeError(w, http.StatusBadRequest, pagingErr.Error())
		return
	}
	query.Access = access(r)
	query.Genre = q.Get("genre")
	query.Language = q.Get("language")
	query.Label = q.Get("label")
	if labels := q["label"]; len(labels) > 1 {
		query.Labels = cleanLabels(labels[1:])
	}
	query.Decade, _ = strconv.Atoi(q.Get("decade"))
	query.Resolution = q.Get("resolution")
	query.UserID = currentUserID(r)
	query.Unwatched = q.Get("unwatched") == "1" || q.Get("unwatched") == "true"
	query.IncludeUnavailable = q.Get("include_unavailable") == "1"
	query.Unmatched = q.Get("unmatched") == "1" || q.Get("unmatched") == "true"
	query.AddedWithinDays, _ = strconv.Atoi(q.Get("added_within"))
	query.MinRuntime, _ = strconv.Atoi(q.Get("min_runtime"))
	query.MaxRuntime, _ = strconv.Atoi(q.Get("max_runtime"))
	query.MinRating, _ = strconv.ParseFloat(q.Get("min_rating"), 64)
	switch q.Get("seasonal") {
	case "":
	case "christmas":
		query.Christmas = true
	default:
		writeError(w, http.StatusBadRequest, "unknown seasonal filter")
		return
	}
	if v := q.Get("about"); v != "" {
		query.About = strings.Split(v, ",")
	}
	f := rowFilter{VideoCodec: q.Get("video_codec"), AudioCodec: q.Get("audio_codec"), DynamicRange: q.Get("dynamic_range"), WatchState: q.Get("watch_state"), PersonRole: q.Get("person_role"), Unwatched: query.Unwatched}
	var filterErr error
	if raw := q.Get("audio_channels"); raw != "" {
		f.AudioChannels, filterErr = strconv.Atoi(raw)
		if filterErr != nil || f.AudioChannels < 1 {
			writeError(w, 400, "audio_channels must be 1–32")
			return
		}
	}
	if raw := q.Get("person_id"); raw != "" {
		f.PersonID, filterErr = strconv.ParseInt(raw, 10, 64)
		if filterErr != nil || f.PersonID < 1 {
			writeError(w, 400, "person_id must be positive")
			return
		}
	}
	if err := f.validateExtended(); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	f.applyExtended(&query)
	if query.Sort != "" && !store.ItemSorts[query.Sort] {
		writeError(w, http.StatusBadRequest, "unknown sort")
		return
	}

	if query.Jump != "" && (len(query.Jump) != 1 || query.Jump[0] < 'a' || query.Jump[0] > 'z' || (query.Sort != "" && query.Sort != "title")) {
		writeError(w, http.StatusBadRequest, "jump requires a letter A–Z and title sort")
		return
	}
	var timing libraryPageTiming
	if query.LibraryID > 0 && query.Offset == 0 && query.Jump == "" {
		timing.started = time.Now()
		timing.previous = timing.started
	}
	items, total, offset, err := s.store.ListItemsPage(r.Context(), query)
	if err != nil {
		s.fail(w, err)
		return
	}
	timing.mark("catalog_ms")
	out := toDTOs(items)
	if query.IncludeUnavailable {
		if err := s.markUnavailable(r, out); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err := s.fillUserData(r, ptrs(out)); err != nil {
		s.fail(w, err)
		return
	}
	timing.mark("card_data_ms")
	resp := itemPage{Total: total, Items: out, Offset: offset}
	if q.Get("letters") == "1" {
		if resp.Letters, err = s.store.TitleLetters(r.Context(), query); err != nil {
			s.fail(w, err)
			return
		}
		timing.mark("letters_ms")
		if resp.Letters == nil {
			resp.Letters = []store.LetterCount{}
		}
	}
	if query.Offset == 0 && query.Jump == "" {
		s.warmVisibleArtwork(r, out, nil)
		timing.mark("artwork_hint_ms")
	}
	writeJSON(w, http.StatusOK, resp)
	timing.mark("response_ms")
	timing.log(s, r, query.LibraryID, len(out))
}

func (s *Server) markUnavailable(r *http.Request, items []itemDTO) error {
	ids := make([]string, 0, len(items))
	for i := range items {
		ids = append(ids, items[i].ID)
	}
	missing, err := s.store.UnavailableItems(r.Context(), ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].Unavailable = missing[items[i].ID]
		if items[i].Unavailable {
			items[i].Stream = ""
		}
	}
	return nil
}

// itemPage is a page of GET /api/items (typed, so the v1 contract lists its fields). Letters is
// there only with letters=1.
type itemPage struct {
	Total   int                 `json:"total"`
	Items   []itemDTO           `json:"items"`
	Offset  int                 `json:"offset"`
	Letters []store.LetterCount `json:"letters,omitempty"`
}

func (s *Server) itemFromPath(w http.ResponseWriter, r *http.Request) (*store.Item, bool) {
	requestStage(r, "loading title and checking access", 0)
	it, err := s.store.GetItem(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	if it == nil {
		writeError(w, http.StatusNotFound, "item not found")
		return nil, false
	}
	// Titles above a profile's age limit don't exist as far as that profile is concerned.
	if ok, err := s.store.CanSee(r.Context(), it, access(r)); err != nil {
		s.fail(w, err)
		return nil, false
	} else if !ok {
		writeError(w, http.StatusNotFound, "item not found")
		return nil, false
	}
	return it, true
}

// maxAge is the current profile's age limit (0 = none).
// access is what the current profile may see: its age limit and libraries. The admin sees all.
func access(r *http.Request) store.Access {
	u := currentUser(r)
	if u == nil || u.IsAdmin {
		return store.Access{}
	}
	return store.Access{MaxAge: u.MaxAge, Libraries: u.LibraryIDs, ExcludeLabels: u.ExcludeLabels}
}

// getItem: GET /api/items/{id}. Item details with files and streams.
func (s *Server) getItem(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	d, err := s.itemDetails(r, it)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// itemDetails is shared by single and bounded batch reads; it performs no matching/probing.
func (s *Server) itemDetails(r *http.Request, it *store.Item) (itemDTO, error) {
	d := toDTO(*it)
	files, err := s.store.ItemFiles(r.Context(), it.ID)
	if err != nil {
		return d, err
	}
	d.Files = profileMediaFiles(r, files)
	if it.Kind != "series" && len(files) > 0 {
		d.Unavailable = !slices.ContainsFunc(files, func(file store.MediaFile) bool { return !file.Missing })
	}
	if err = s.addDetails(r, &d); err != nil {
		return d, err
	}
	if err = s.fillUserData(r, []*itemDTO{&d}); err != nil {
		return d, err
	}
	return d, nil
}

var videoMIME = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/x-m4v", ".mkv": "video/x-matroska", ".webm": "video/webm",
	".avi": "video/x-msvideo", ".mov": "video/quicktime", ".ts": "video/mp2t", ".m2ts": "video/mp2t",
	".wmv": "video/x-ms-wmv", ".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".flv": "video/x-flv",
}

// stream serves the original file with HTTP range support (direct play). ?file=<id> selects a
// specific part or version; otherwise the first available file is used.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	files, err := s.store.ItemFiles(r.Context(), it.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	wantID, _ := strconv.ParseInt(r.URL.Query().Get("file"), 10, 64)
	var chosen *store.MediaFile
	for i := range files {
		f := &files[i]
		if f.Missing || (wantID != 0 && f.ID != wantID) {
			continue
		}
		chosen = f
		break
	}
	if chosen == nil {
		writeError(w, http.StatusNotFound, "no playable file for this item")
		return
	}
	stop, done, refused := s.playing.openStream(r, it.ID, "")
	if refused != "" {
		writeError(w, http.StatusForbidden, refused)
		return
	}
	defer done()
	path := chosen.Path
	// An optimized copy of the file (made in Arc's data folder).
	if q, _ := strconv.Atoi(r.URL.Query().Get("optimized")); q > 0 {
		path = ""
		revision := r.URL.Query().Get("optimized_rev")
		if list, err := s.store.FileOptimized(r.Context(), chosen.ID); err == nil {
			for _, o := range list {
				if o.Quality == q && (revision == "" || revision == o.JobID) && optimize.Usable(&o, chosen) {
					path = o.Path
					break
				}
			}
		}
		if path == "" {
			writeError(w, http.StatusNotFound, "that optimized version isn't there")
			return
		}
	}
	s.serveFile(w, r, path, stop)
}

// serveFile sends a media file as it is, with range requests for seeking. Closing stop cuts the
// response off part-way.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, path string, stop chan struct{}) {
	fh, err := os.Open(path)
	if err != nil {
		s.log.Warn("cannot open media file", "path", path, "err", err)
		writeError(w, http.StatusNotFound, "media file unavailable")
		return
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	if mime := videoMIME[strings.ToLower(filepath.Ext(path))]; mime != "" {
		w.Header().Set("Content-Type", mime)
	}
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), stoppableFile{fh, stop})
}

// image serves an item's artwork from the local cache, downloading it on first use. If it can't
// be downloaded (e.g. the provider is unreachable) the browser is sent to the provider instead.
// A backdrop with ?size=full is the full-resolution picture, for full-width banners.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	it, ok := s.itemFromPath(w, r)
	if !ok {
		return
	}
	typ := r.PathValue("type")
	if typ != "primary" && typ != "backdrop" && typ != "logo" {
		writeError(w, http.StatusBadRequest, "unknown image type")
		return
	}
	imagePath, local := imagePaths(it, typ)
	// Uploaded artwork lives in the data folder.
	if name, ok := strings.CutPrefix(imagePath, metadata.UploadPrefix); ok {
		local = filepath.Join(s.uploadsDir, filepath.Base(name))
	}
	// Artwork next to the media is read straight from disk; the browser checks back each time, so
	// a replaced poster.jpg shows up.
	if local != "" {
		if f, err := os.Open(local); err == nil {
			defer f.Close()
			if info, err := f.Stat(); err == nil {
				w.Header().Set("Cache-Control", "no-cache")
				http.ServeContent(w, r, filepath.Base(local), info.ModTime(), f)
				return
			}
		}
	}
	if imagePath == "" {
		writeError(w, http.StatusNotFound, "no image")
		return
	}
	s.serveArtwork(w, r, s.imageSourceFor(r, it.Kind, typ, imagePath))
}

// imageSourceFor is imageSource, plus ?h=: a backdrop whose copy must be wider than the card size
// to be at least h tall is made from the full-resolution original too. The width needed comes
// from the card image's shape (the original has the same shape), read from its cached header.
func (s *Server) imageSourceFor(r *http.Request, kind, typ, imagePath string) string {
	src := imageSource(r, kind, typ, imagePath)
	q := r.URL.Query()
	h := artwork.Dimension(q.Get("h"))
	if typ != "backdrop" || h == 0 {
		return src
	}
	full := artwork.FullSource(kind, imagePath)
	if full == "" || src == full {
		return src
	}
	if s.artwork.FitWidth(r.Context(), src, artwork.Dimension(q.Get("w")), h) > artwork.CardBackdropWidth {
		return full
	}
	return src
}

// imageSource is the provider URL to serve for an image request: the full-resolution backdrop for
// "?size=full" (banners) or for a width (?w=) wider than the card size, otherwise the size cards
// use.
func imageSource(r *http.Request, kind, typ, imagePath string) string {
	if typ == "backdrop" && (r.URL.Query().Get("size") == "full" || artwork.SnapWidth(r.URL.Query().Get("w")) > artwork.CardBackdropWidth) {
		if full := artwork.FullSource(kind, imagePath); full != "" {
			return full
		}
	}
	return artwork.Source(kind, typ, imagePath)
}

// serveArtwork serves an image from the cache (downloading it if needed), cacheable forever when
// the link carries its version; if it can't be had, the browser is sent to the provider. With
// ?w= it's resized to that width (rounded up to one of artwork.Widths, never enlarged), and with
// ?h= wide enough to be at least that tall too; the resized copy is kept for the next request.
func (s *Server) serveArtwork(w http.ResponseWriter, r *http.Request, src string) {
	q := r.URL.Query()
	f, width, err := s.artwork.OpenSized(r.Context(), src, artwork.Dimension(q.Get("w")), artwork.Dimension(q.Get("h")))
	if err != nil {
		s.log.Debug("artwork unavailable locally", "url", src, "err", err)
		http.Redirect(w, r, src, http.StatusFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	key := artwork.Key(src)
	if r.URL.Query().Get("v") == key {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	name := artwork.ContentName(src)
	if width > 0 {
		// The width actually served: a copy has its own ETag, the original keeps the plain key.
		key += "-w" + strconv.Itoa(width)
		// A resized copy is a JPEG, or a PNG when it has transparency: let its bytes say which.
		name = "image"
	}
	w.Header().Set("ETag", `"`+key+`"`)
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if s.databaseUnavailable(w, err) {
		return
	}
	markFailureLogged(w)
	if !errors.Is(err, context.Canceled) {
		s.log.Error("request failed", "err", err, "request_id", w.Header().Get(requestIDHeader))
	}
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(errorMetadata(w, status, v))
}

func writeError(w http.ResponseWriter, status int, msg string, code ...string) {
	body := map[string]string{"error": msg}
	if len(code) > 0 {
		body["code"] = code[0]
	}
	writeJSON(w, status, body)
}

// responseRecorder reaches summary state through wrappers without changing the response.
func responseRecorder(w http.ResponseWriter) *statusRecorder {
	for {
		if rec, ok := w.(*statusRecorder); ok {
			return rec
		}
		if wrapped, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok {
			w = wrapped.Unwrap()
		} else {
			return nil
		}
	}
}

// markFailureLogged prevents the request summary from duplicating a boundary's error log.
func markFailureLogged(w http.ResponseWriter) {
	if rec := responseRecorder(w); rec != nil {
		rec.failureLogged = true
	}
}

// markExpectedResponse is explicit: unknown 5xx and real database failures remain warnings.
func markExpectedResponse(w http.ResponseWriter) {
	if rec := responseRecorder(w); rec != nil {
		rec.expected = true
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status        int
	failureLogged bool
	expected      bool
	home          bool // the device is at home, for the Dashboard's network graph
	rowCache      string
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	sysstats.AddSent(r.home, n)
	return n, err
}

// Unwrap lets http.ResponseController reach the connection (to flush, or set deadlines).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// APIVersion is the version of the stable API at /api/v1. Apps use /api/v1/...; the same endpoints
// without the version are the web app's, and may change with it.
const APIVersion = 1

// versioned serves /api/v1/... with the current endpoints.
func versioned(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/"); ok {
			// Decode the two namespace segments individually, preserving escaped
			// separators/dots in the tail for ServeMux's segment-aware matching.
			parts := strings.SplitN(r.URL.EscapedPath(), "/", 4)
			if len(parts) == 4 {
				api, firstErr := url.PathUnescape(parts[1])
				version, secondErr := url.PathUnescape(parts[2])
				if firstErr == nil && secondErr == nil && api == "api" && version == "v1" {
					r2 := r.Clone(r.Context())
					r2.URL.Path = "/api/" + rest
					r2.URL.RawPath = "/api/" + parts[3]
					next.ServeHTTP(w, r2)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = s.requestID(w, r)
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" && !catalogMutationRoute(r) {
			release, ok := s.store.BeginCatalogWork()
			if !ok {
				w.Header().Set("Retry-After", "3")
				writeError(w, http.StatusServiceUnavailable, "catalog maintenance in progress; retry shortly")
				return
			}
			defer release()
		}
		if strings.HasPrefix(r.URL.Path, "/api/watch-together") {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("X-Arc-Server-Time-Ms", strconv.FormatInt(time.Now().UnixMilli(), 10))
		}
		route := "unmatched route"
		if mux, ok := next.(*http.ServeMux); ok {
			_, pattern := mux.Handler(r)
			if pattern != "" {
				route = pattern
			}
		}
		r, finish := s.watchRequest(r, route)
		defer finish()
		if s.rows != nil && changesRows(r) {
			// Until this change is saved and hinted, kept rows may be out of date: the app may ask
			// again as soon as it has the answer, before the hint below is published.
			s.rows.begin()
			defer s.rows.end()
		}
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, home: auth.IsLocal(r)}
		next.ServeHTTP(rec, r)
		if rec.status >= 200 && rec.status < 300 {
			s.publishMutation(r, route)
		}
		took := time.Since(start)
		level, message := slog.LevelDebug, "http"
		if rec.status >= 500 {
			if !rec.failureLogged && !rec.expected && r.Context().Err() == nil {
				level, message = slog.LevelWarn, "request failed"
			}
		} else if (took >= 2*time.Second && r.Method != http.MethodGet && r.Method != http.MethodHead) || (trackRequest(route) && took >= requestWarningAfter) {
			level, message = slog.LevelWarn, "slow request"
		}
		if s.log.Enabled(r.Context(), level) {
			attrs := []any{"method", r.Method, "route", route, "status", rec.status, "took", took.Round(time.Millisecond), "request_id", w.Header().Get(requestIDHeader)}
			if level == slog.LevelDebug && rec.rowCache != "" {
				attrs = append(attrs, "row_cache", rec.rowCache)
			}
			if t, ok := r.Context().Value(requestTraceKey{}).(*requestTrace); ok {
				p := t.snapshot()
				attrs = append(attrs, "stage", p.Stage)
			}
			s.log.Log(r.Context(), level, message, attrs...)
		}
	})
}
