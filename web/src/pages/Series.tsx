import { useTranslation } from 'react-i18next';
import { MediaInfoDialog } from '@/components/SourceFormats';
import { EpisodeDetailsDialog } from '@/components/EpisodeDetails';
import { useEffect, useRef, useState } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, BookOpen, Info, Play, Shuffle, SlidersHorizontal } from 'lucide-react';
import { api, seasonHref, type SeasonEpisode, type SeasonsResponse } from '@/lib/api';
import { nextToPlay } from '@/lib/next-episode';
import * as fmt from '@/lib/format';
import { cn } from '@/lib/utils';
import { episodeQueue, shuffled } from '@/lib/shuffle';
import { Artwork } from '@/components/Artwork';
import { ProviderCredit } from '@/components/ProviderCredits';
import { MoreMenu, useAnalyzeItem, useItemDialogs } from '@/components/ItemActions';
import { useIsAdmin } from '@/lib/auth';
import { usePrefs, useSpoilerGuard } from '@/lib/home';
import { Badge, TitleHero, Synopsis, MetaLine, TitleHeading } from '@/components/Hero';
import { CastRow, CrewLine, detailParts } from '@/components/Credits';
import { useThemeMusic } from '@/components/ThemeMusic';
import { ExtrasRow, TrailerButton } from '@/components/Extras';
import { CollectionRows } from '@/components/Collections';
import { useLibraries } from '@/components/Sidebar';
import { ErrorState, ErrorNotice, Page } from '@/components/Page';
import { nowPlayingFor, usePlayer } from '@/components/Player';
import { PlaybackOptionsButton, PlaybackOptionsDialog } from '@/components/PlaybackOptions';
import { Button } from '@/components/ui/button';
import { WatchedButton } from '@/components/WatchedButton';
import { StarRating, WatchlistButton } from '@/components/Rating';
import { SimilarRow } from '@/components/Similar';
import { episodeCode, ProgressBar, progressOf } from '@/components/WatchState';
import { DropdownMenuItem } from '@/components/ui/dropdown-menu';
import { MetadataRefreshOverlay, MetadataRefreshStatus, MetadataUpdatedOverlay, useMetadataRefresh } from '@/components/MetadataRefresh';
import { PosterCard } from '@/components/PosterCard';
import { SeasonPosterActions } from '@/components/SeasonPosterActions';
import { RowShell } from '@/components/RowShell';
import { cardClass } from '@/components/MediaRow';

/** A show's seasons in its episode order (and its orders), kept fresh while a scan runs. */
export function useSeasons(id: string | undefined) {
  const qc = useQueryClient();
  const showMissing = usePrefs().data?.show_missing_episodes === true;
  const libraries = useLibraries().data;
  const scanning = libraries?.some((library) => library.scan.running) ?? false;
  const wasScanning = useRef(scanning);

  useEffect(() => {
    if (wasScanning.current && !scanning) {
      void qc.invalidateQueries({ queryKey: ['orderings', id] });
      void qc.invalidateQueries({ queryKey: ['seasons', id] });
    }
    wasScanning.current = scanning;
  }, [scanning, id, qc]);

  const orderings = useQuery({ queryKey: ['orderings', id], queryFn: () => api.orderings(id!), refetchInterval: scanning ? 3000 : false });
  const seasons = useQuery({
    queryKey: ['seasons', id, showMissing],
    queryFn: () => api.seasons(id!, { missing: showMissing }),
    refetchInterval: scanning ? 3000 : false,
  });
  return { orderings, seasons, libraries };
}

export function SeriesPage() {
  const { t } = useTranslation('titles');
  const { id } = useParams();
  const [params] = useSearchParams();
  const qc = useQueryClient();
  const { orderings, seasons, libraries } = useSeasons(id);

  const refresh = useMutation({
    mutationFn: (seriesID: string) => api.refreshSeries(seriesID),
    onSettled: () => { void qc.invalidateQueries({ queryKey: ['activity'] }); },
    onSuccess: ({ refreshed_seasons: _refreshedSeasons, ...data }, seriesID) => {
      qc.setQueryData(['orderings', seriesID], data);
      return qc.invalidateQueries({ queryKey: ['seasons', seriesID] });
    },
  });

  const data = seasons.data;
  const series = data?.series;
  const metadata = useMetadataRefresh(id, data?.ordering?.source, refresh.isPending);
  const analysis = useAnalyzeItem(series);
  const { open: openDialog, dialogs } = useItemDialogs(series);
  const admin = useIsAdmin();
  const play = usePlayer();
  useThemeMusic(series?.theme_url);

  if (seasons.error) return <ErrorState error={seasons.error} />;
  if (!data || !series) return <div className="h-[60vh] animate-pulse bg-surface" />;

  const available = data.seasons.reduce((n, s) => n + s.episodes.filter((e) => e.available).length, 0);
  const episodes = data.seasons.flatMap((season) => season.episodes);
  const selectedEpisode = params.get('episode');
  const upNext = episodes.find((episode) => episode.id === selectedEpisode && episode.available) ?? nextToPlay(episodes);
  const details = detailParts(series);
  const refreshingSeasons = data.seasons.filter(season => metadata.seasons.has(season.season_number));
  const updatingSeason = refreshingSeasons.length === 1 ? refreshingSeasons[0].name : undefined;
  const refreshed = admin && refresh.isSuccess && refresh.variables === id && refresh.data.display_ordering_id === data.ordering?.id
    ? refresh.data.refreshed_seasons ?? [] : [];

  return (
    <Page className="pb-20">
      <TitleHero item={series} posterOverlay={metadata.active && <MetadataRefreshOverlay />}>
        <TitleHeading item={series} detail />
        {series.unavailable && <p className="mt-3 text-sm font-medium text-warning">{t('common:card.unavailable')}</p>}
        {metadata.active && <MetadataRefreshStatus title={series.title} season={updatingSeason} />}
        <div className="mt-4">
          <MetaLine
            parts={[
              series.year,
              t('titles:series.seasons', { count: data.seasons.filter((s) => s.season_number > 0).length }),
              t('titles:series.episodes', { count: available }),
              details.genres,
              details.rating,
              details.contentRating && <Badge>{details.contentRating}</Badge>,
            ]}
          />
        </div>
        {series.metadata_state === 'unmatched' && admin && (
          <p className="mt-4 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-warning">
            <AlertTriangle className="size-4" /> {t("titles:series.unmatched")}<button className="font-semibold underline-offset-4 hover:underline" onClick={() => openDialog('match')}>{t("titles:series.identifyIt")}</button>
          </p>
        )}
        <div className="mt-7 flex flex-wrap gap-3">
          {upNext && <PlayButton episode={upNext} seriesTitle={series.title} />}
          {upNext && <PlaybackOptionsButton item={nowPlayingFor({ ...upNext, series_title: series.title })} />}
          {available > 1 && (
            <Button
              variant="secondary"
              size="lg"
              className="size-12 rounded-2xl px-0"
              title={t("titles:series.shuffleTheEpisodes")}
              aria-label={t("titles:series.shuffle")}
              onClick={() => {
                const q = shuffled(episodeQueue(data.seasons.filter((s) => s.season_number !== 0).flatMap((s) => s.episodes), series.title));
                if (q.length) play(q[0], q);
              }}
            >
              <Shuffle />
            </Button>
          )}
          <TrailerButton extras={series.extras} title={series.title} />
          {available > 0 && <WatchedButton itemId={series.id} watched={series.unwatched_count === 0} />}
          <WatchlistButton item={series} />
          <MoreMenu item={series} admin={admin} playable={available > 0} onOpen={openDialog} onRefresh={() => refresh.mutate(series.id)} refreshing={refresh.isPending} onAnalyze={analysis.analyze} analyzing={analysis.analyzing} />
        </div>
        <div className="mt-6 grid items-start gap-6 2xl:grid-cols-[minmax(0,1fr)_minmax(200px,0.6fr)]">
          {series.overview && <Synopsis key={series.id} text={series.overview} />}
          <div className="min-w-0 [&>dl]:mt-0"><CrewLine item={series} /><div className="mt-4"><StarRating key={series.id} item={series} /></div></div>
        </div>
      </TitleHero>

      <div className="space-y-2 px-6 md:px-10">
        <ErrorNotice error={refresh.error} onRetry={() => refresh.mutate(series.id)} />
        {analysis.notice}
        <ErrorNotice error={orderings.error} onRetry={() => void orderings.refetch()} />
      </div>
      <SeasonsRow data={data} admin={admin} refreshing={metadata.seasons} refreshed={refreshed} refreshID={refresh.submittedAt} />
      <CastRow credits={series.credits} />
      <CollectionRows item={series} />
      <SimilarRow item={series} />
      <ExtrasRow extras={series.extras} title={series.title} />
      <ProviderCredit item={series} library={libraries?.find((l) => l.id === series.library_id)} />
      {dialogs}

    </Page>
  );
}

/**
 * The show's seasons as posters (as Plex), each opening its own page with its overview and
 * episodes. Episodes the show's order doesn't place get a card of their own, so nothing goes missing.
 */
function SeasonsRow({ data, admin, refreshing, refreshed, refreshID }: {
  data: SeasonsResponse;
  admin: boolean;
  refreshing: Set<number>;
  refreshed: number[];
  refreshID: number;
}) {
  const { t } = useTranslation('titles');
  const series = data.series;
  const cardItem = series.unavailable ? { ...series, unavailable: false } : series;
  const completed = new Set(refreshed);
  const completedInDisplayOrder = data.seasons.filter(season => completed.has(season.season_number));
  // Keep a visible stagger for short shows and bound the duration for long ones.
  const delay = Math.min(0.2, 1.2 / Math.max(1, completedInDisplayOrder.length - 1));
  const completions = new Map(completedInDisplayOrder.map((season, index) => [season.season_number, index * delay]));
  return (
    <RowShell title={t('titles:series.seasonsRow')} empty={data.seasons.length === 0 && data.unplaced.length === 0} className="mt-8">
      {data.seasons.map((season) => {
        const available = season.episodes.filter((e) => e.available);
        const unwatched = available.filter((e) => !e.user_data?.played).length;
        const completion = completions.get(season.season_number);
        return (
          <PosterCard
            key={`${data.ordering?.id}-${season.season_number}`}
            item={cardItem}
            className={cardClass('poster')}
            posterActions={<SeasonPosterActions item={series} season={season} ordering={data.ordering} admin={admin} />}
            overrides={{
              image: season.poster,
              posterOverlay: completion !== undefined
                ? <MetadataUpdatedOverlay key={refreshID} delay={completion} />
                : refreshing.has(season.season_number) && <MetadataRefreshOverlay />,
              title: season.name,
              subtitle: available.length === season.episodes.length
                ? t('titles:series.availableEpisodes', { count: available.length })
                : t('titles:series.episodesOf', { available: available.length, count: season.episodes.length }),
              href: seasonHref(series.id, season.season_number),
              badge: { watched: available.length > 0 && unwatched === 0, unwatched },
              progress: 0,
            }}
          />
        );
      })}
      {data.unplaced.length > 0 && (
        <PosterCard
          item={cardItem}
          className={cardClass('poster')}
          overrides={{
            title: t('titles:series.notInOrder'),
            subtitle: t('titles:series.availableEpisodes', { count: data.unplaced.length }),
            href: seasonHref(series.id, 'unplaced'),
            noBadge: true,
            progress: 0,
          }}
        />
      )}
    </RowShell>
  );
}

export function playEpisode(play: ReturnType<typeof usePlayer>, ep: SeasonEpisode, seriesTitle: string, fromStart = false) {
  play(nowPlayingFor({ ...ep, series_title: seriesTitle }, fromStart));
}

export function PlayButton({ episode, seriesTitle }: { episode: SeasonEpisode; seriesTitle: string }) {
  const { t } = useTranslation('titles');
  const play = usePlayer();
  const resume = episode.user_data?.position_ms;
  return (
    <Button variant="primary" size="lg" onClick={() => playEpisode(play, episode, seriesTitle)}>
      <Play className="fill-current" /> {resume ? t('titles:series.resumeEpisode', { code: episodeCode(episode.season_number, episode.episode_number) }) : t('titles:series.startEpisode', { code: episodeCode(episode.season_number, episode.episode_number) })}
    </Button>
  );
}

type EpisodeDialog = 'details' | 'media' | 'playback' | null;

/**
 * An episode: clicking it plays. Only Watched and "⋯" sit on the row, always visible (no
 * hide-on-hover); the rest is in the episode's "⋯", the title page's menu: Play next, Add to
 * queue, Add to Playlist, Playback options, Episode details, Media Info, then the owner's tools.
 */
export function EpisodeRow({
  episode: ep,
  seriesTitle,
  unplaced,
  admin,
}: {
  episode: SeasonEpisode;
  seriesTitle: string;
  unplaced: boolean;
  admin: boolean;
}) {
  const { t } = useTranslation('titles');
  const play = usePlayer();
  const playable = ep.available && ep.stream_url;
  const onPlay = () => playable && playEpisode(play, ep, seriesTitle);
  const watched = !!ep.user_data?.played;
  const hideSpoilers = useSpoilerGuard()(ep);
  const item = { ...ep, series_title: seriesTitle };
  const { open: openDialog, dialogs } = useItemDialogs(item);
  const [dialog, setDialog] = useState<EpisodeDialog>(null);
  const close = (o: boolean) => { if (!o) setDialog(null); };

  return (
    <div
      className={cn('group flex flex-col gap-3 py-4 xl:flex-row xl:gap-5', !playable && 'opacity-45')}
    >
      <div className="relative grid min-w-0 flex-1 grid-cols-[96px_minmax(0,1fr)] gap-3 sm:flex sm:gap-5">
      <div className="relative w-24 shrink-0 overflow-hidden rounded-xl ring-1 ring-border sm:w-56">
        <Artwork src={ep.images?.primary} alt={ep.title} kind="still" icon="tv" className={cn(hideSpoilers && 'scale-110 blur-xl')} />
        {playable && (
          <div className="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors duration-300 group-hover:bg-black/35">
            <div className="flex size-11 scale-90 items-center justify-center rounded-full bg-white/90 text-black opacity-0 shadow-xl transition-all duration-300 group-hover:scale-100 group-hover:opacity-100">
              <Play className="ml-0.5 size-5 fill-current" />
            </div>
          </div>
        )}
        <ProgressBar value={progressOf(ep)} />
      </div>
      <div className="min-w-0 flex-1 pt-0.5">
        <div className="flex items-baseline gap-3">
          {!unplaced && <span className={cn('shrink-0 text-sm tabular-nums text-subtle', ep.inline_special ? 'w-auto' : 'w-7')}>{ep.inline_special ? episodeCode(0, ep.episode_number) : ep.episode_number}</span>}
          <div className="min-w-0">
            <h3 className="truncate text-[15px] font-semibold">{ep.title}</h3>
            <div className="mt-0.5 flex flex-wrap gap-x-2 text-xs text-subtle">
              {[fmt.date(ep.release_date), fmt.runtime(ep.runtime_min), !ep.available && t('titles:series.notInLibrary'), ep.metadata_state === 'unmatched' && t('titles:series.notFoundOnline'), ep.locked && t('titles:series.placedManually')]
                .filter(Boolean)
                .map((p, i) => (
                  <span key={i}>{p}</span>
                ))}
            </div>
            {ep.overview && !hideSpoilers && <p className="mt-2 line-clamp-2 max-w-3xl text-sm leading-relaxed text-muted">{ep.overview}</p>}
            {ep.overview && hideSpoilers && <p className="mt-2 text-sm italic text-subtle">{t("titles:series.hiddenDescription")}</p>}
          </div>
        </div>
      </div>
      {playable && <button type="button" aria-label={t('titles:series.playEpisode', { title: ep.title })} onClick={onPlay}
        className="absolute inset-0 cursor-pointer rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-accent" />}
      </div>
      <div className="flex max-w-full flex-none items-center justify-end gap-1 self-end xl:self-start" onClick={e => e.stopPropagation()} onKeyDown={e => e.stopPropagation()}>
        {ep.available && <WatchedButton itemId={ep.id} watched={watched} size="sm" variant="ghost" className="mt-0.5 shrink-0" />}
        <MoreMenu item={item} admin={admin} playable={!!ep.available} onOpen={openDialog} compact
          label={t('titles:series.moreEpisode', { title: ep.title })}
          extra={<>
            {playable && <DropdownMenuItem onSelect={() => setDialog('playback')}><SlidersHorizontal className="size-4 text-muted" /> {t('titles:itemActions.playbackOptions')}</DropdownMenuItem>}
            <DropdownMenuItem onSelect={() => setDialog('details')}><BookOpen className="size-4 text-muted" /> {t('titles:itemActions.episodeDetails')}</DropdownMenuItem>
            {ep.available && <DropdownMenuItem onSelect={() => setDialog('media')}><Info className="size-4 text-muted" /> {t('titles:mediaInfo.menuItem')}</DropdownMenuItem>}
          </>} />
        {dialogs}
        {playable && <PlaybackOptionsDialog item={nowPlayingFor(item)} open={dialog === 'playback'} onOpenChange={close} />}
        <EpisodeDetailsDialog episode={ep} open={dialog === 'details'} onOpenChange={close} />
        {ep.available && <MediaInfoDialog id={ep.id} title={ep.title} open={dialog === 'media'} onOpenChange={close} />}
      </div>
    </div>
  );
}
