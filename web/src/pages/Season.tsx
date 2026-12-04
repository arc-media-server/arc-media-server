import { Trans, useTranslation } from 'react-i18next';
import { Link, Navigate, useParams } from 'react-router';
import { motion } from 'motion/react';
import { Pencil, Shuffle } from 'lucide-react';
import { seasonHref } from '@/lib/api';
import { nextToPlay } from '@/lib/next-episode';
import { cn } from '@/lib/utils';
import { episodeQueue, shuffled } from '@/lib/shuffle';
import { useIsAdmin } from '@/lib/auth';
import { MetadataRefreshOverlay, MetadataRefreshStatus, useMetadataRefresh } from '@/components/MetadataRefresh';
import { Badge, TitleHero, Synopsis, MetaLine } from '@/components/Hero';
import { detailParts } from '@/components/Credits';
import { useThemeMusic } from '@/components/ThemeMusic';
import { ProviderCredit } from '@/components/ProviderCredits';
import { ErrorState, Page } from '@/components/Page';
import { nowPlayingFor, usePlayer } from '@/components/Player';
import { PlaybackOptionsButton } from '@/components/PlaybackOptions';
import { Button } from '@/components/ui/button';
import { WatchedButton } from '@/components/WatchedButton';
import { EditSeasonDialog } from '@/components/EditSeasons';
import { EpisodeRow, PlayButton, useSeasons } from '@/pages/Series';

/**
 * A season's own page (as Plex): its poster and overview over the show's background, Play,
 * Shuffle and Watched for the season, and its episodes. "unplaced" lists the episodes the show's
 * order doesn't place. A season the order no longer has returns to the show's page.
 */
export function SeasonPage() {
  const { t } = useTranslation('titles');
  const { id, season: param } = useParams();
  const { seasons, libraries } = useSeasons(id);
  const admin = useIsAdmin();
  const play = usePlayer();
  const data = seasons.data;
  const series = data?.series;
  const metadata = useMetadataRefresh(id, data?.ordering?.source);
  useThemeMusic(series?.theme_url);

  if (seasons.error) return <ErrorState error={seasons.error} />;
  if (!data || !series) return <div className="h-[60vh] animate-pulse bg-surface" />;

  const unplaced = param === 'unplaced';
  const current = unplaced ? undefined : data.seasons.find((s) => String(s.season_number) === param);
  if (unplaced ? data.unplaced.length === 0 : !current) return <Navigate to={`/series/${series.id}`} replace />;

  const refreshing = current !== undefined && metadata.seasons.has(current.season_number);
  const episodes = unplaced ? data.unplaced : current!.episodes;
  const name = unplaced ? t('titles:series.notInOrder') : current!.name;
  const available = episodes.filter((e) => e.available);
  const upNext = unplaced ? undefined : nextToPlay(episodes);
  const watched = available.length > 0 && available.every((e) => e.user_data?.played);
  const year = episodes.map((e) => e.release_date?.slice(0, 4)).filter(Boolean).sort()[0];
  const contentRating = detailParts(series).contentRating;
  const tabs = [
    ...data.seasons.map((s) => ({ key: String(s.season_number), name: s.name, href: seasonHref(series.id, s.season_number), warning: false })),
    ...(data.unplaced.length ? [{ key: 'unplaced', name: t('titles:series.notInOrder'), href: seasonHref(series.id, 'unplaced'), warning: true }] : []),
  ];

  return (
    <Page className="pb-20">
      <TitleHero item={series} poster={{ src: current?.poster, alt: name }} posterOverlay={refreshing && <MetadataRefreshOverlay />}>
        <Link to={`/series/${series.id}`} className="text-base font-semibold text-muted transition-colors hover:text-foreground">
          {series.title}
        </Link>
        <h1 className="mt-1 break-words text-3xl font-bold leading-[1.05] sm:text-4xl xl:text-5xl">{name}</h1>
        {metadata.active && <MetadataRefreshStatus title={series.title} season={refreshing ? name : undefined} />}
        <div className="mt-4">
          <MetaLine parts={[year, t('titles:series.episodes', { count: available.length }), contentRating && <Badge>{contentRating}</Badge>]} />
        </div>
        {!unplaced && (
          <div className="mt-7 flex flex-wrap gap-3">
            {upNext && <PlayButton episode={upNext} seriesTitle={series.title} />}
            {upNext && <PlaybackOptionsButton item={nowPlayingFor({ ...upNext, series_title: series.title })} />}
            {available.length > 1 && (
              <Button
                variant="secondary"
                size="lg"
                className="size-12 rounded-2xl px-0"
                title={t('titles:series.shuffleSeason')}
                aria-label={t('titles:series.shuffleSeason')}
                onClick={() => {
                  const q = shuffled(episodeQueue(available, series.title));
                  if (q.length) play(q[0], q);
                }}
              >
                <Shuffle />
              </Button>
            )}
            {available.length > 0 && <WatchedButton itemId={series.id} season={current!.season_number} watched={watched} />}
            {admin && current && <EditSeasonDialog
              key={`${series.id}-${data.ordering?.id}-${current.season_number}`}
              item={series}
              season={current}
              orderingId={data.ordering?.id}
              orderingName={data.ordering?.name}
              trigger={
                <Button
                  variant="secondary"
                  size="lg"
                  className="size-12 rounded-2xl px-0"
                  title={t('details:editSeasons.edit')}
                  aria-label={t('details:editSeasons.edit')}
                >
                  <Pencil />
                </Button>
              }
            />}
          </div>
        )}
        {current?.overview && (
          <div className="mt-6">
            <Synopsis key={`${series.id}-${current.season_number}`} text={current.overview} />
          </div>
        )}
        {unplaced && (
          <p className="mt-6 max-w-2xl text-sm text-muted">
            <Trans ns="titles" i18nKey="series.unplacedExplanation" values={{ order: data.ordering?.name }}
              components={{ order: <span className="text-foreground" /> }} />
          </p>
        )}
      </TitleHero>

      {tabs.length > 1 && (
        <nav aria-label={t('titles:series.seasonsRow')} className="sticky top-0 z-30 mt-8 border-b border-border bg-background/80 backdrop-blur-2xl">
          <div className="scrollbar-none flex gap-1 overflow-x-auto px-6 py-3 md:px-10">
            {tabs.map((tab) => {
              const chosen = tab.key === param;
              return (
                <Link
                  key={tab.key}
                  to={tab.href}
                  replace
                  aria-current={chosen ? 'page' : undefined}
                  className={cn(
                    'relative shrink-0 rounded-full px-4 py-1.5 text-[13.5px] font-medium transition-colors',
                    chosen ? 'text-background' : 'text-muted hover:text-foreground',
                    tab.warning && !chosen && 'text-warning',
                  )}
                >
                  {chosen && (
                    <motion.span
                      layoutId="season-pill"
                      className={cn('absolute inset-0 rounded-full', tab.warning ? 'bg-warning' : 'bg-foreground')}
                      transition={{ type: 'spring', bounce: 0.15, duration: 0.45 }}
                    />
                  )}
                  <span className="relative">{tab.name}</span>
                </Link>
              );
            })}
          </div>
        </nav>
      )}

      <div className={cn('px-6 md:px-10', tabs.length > 1 ? 'pt-4' : 'mt-8')}>
        <motion.div
          key={`${param}-${data.ordering?.id}`}
          initial={{ opacity: 0, y: 6 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: [0.22, 1, 0.36, 1] }}
          className="divide-y divide-border"
        >
          {episodes.map((ep) => (
            <EpisodeRow key={`${ep.id}-${ep.episode_number}`} episode={ep} seriesTitle={series.title} unplaced={unplaced} admin={admin} />
          ))}
        </motion.div>
      </div>
      <ProviderCredit item={series} library={libraries?.find((l) => l.id === series.library_id)} />
    </Page>
  );
}
