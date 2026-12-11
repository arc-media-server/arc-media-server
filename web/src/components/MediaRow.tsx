import type { ComponentProps, MouseEvent } from 'react';
import { continueHref, type Item } from '@/lib/api';
import { usePrefs } from '@/lib/home';
import { nowPlayingFor, usePlayer } from './Player';
import { episodeCaption, ResumeCard, resumeTimeLeft } from './EpisodeCard';
import { PosterCard, ThumbCard } from './PosterCard';
import { RowShell } from './RowShell';
export { RowShell } from './RowShell';

export type CardStyle = 'poster' | 'thumb' | 'arc';

/** The width of a card in a row. */
export function cardClass(style: CardStyle) {
  if (style === 'arc') return 'backdrop-row-card shrink-0 snap-start';
  return style === 'thumb' ? 'thumbnail-row-card shrink-0 snap-start' : 'poster-row-card shrink-0 snap-start';
}

/**
 * A titled, horizontally scrolling row of posters, landscape thumbnails or backdrop cards, with visible controls whenever
 * the content overflows. With `play`, thumbnails play what they show (Continue Watching, Up Next) instead of
 * opening it.
 */
export function MediaRow({
  title,
  items,
  href,
  style = 'poster',
  play,
  seasonPosters,
  showEpisodeTitle,
  continueWatching,
  onRemove,
  loading,
  error,
  onRetry,
  cardProps,
}: {
  title: string;
  items: Item[];
  href?: string;
  style?: CardStyle;
  play?: boolean;
  /** Episodes on a poster row show their season's poster (when it has one) instead of the show's. */
  seasonPosters?: boolean;
  /** Episode names get their own caption line above the episode code. */
  showEpisodeTitle?: boolean;
  /** Continue Watching puts Edit in its top-right menu. */
  continueWatching?: boolean;
  /** Cards offer "Remove from Continue Watching". */
  onRemove?: (item: Item) => void;
  loading?: boolean;
  error?: unknown;
  onRetry?: () => void;
  cardProps?: (item: Item) => Pick<ComponentProps<typeof PosterCard>, 'hover' | 'onSelect' | 'selected'>;
}) {
  const playFromContinue = usePrefs().data?.play_from_continue === true;
  const startPlayback = usePlayer();
  return (
    <RowShell title={title} href={href} empty={items.length === 0} loading={loading} error={error} onRetry={onRetry}>
      {items.map((item) => {
        const caption = showEpisodeTitle && item.kind === 'episode' ? episodeCaption(item) : undefined;
        const props = cardProps?.(item);
        const hover = continueWatching ? { menuAtTop: true } : props?.hover;
        const href = continueWatching ? continueHref(item) : undefined;
        const onActivate = continueWatching && playFromContinue && item.stream_url && !item.unavailable
          ? (event: MouseEvent<HTMLAnchorElement>) => {
              if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
              event.preventDefault();
              startPlayback(nowPlayingFor(item));
            }
          : undefined;
        const detail = continueWatching && style !== 'poster'
          ? [caption?.detail, resumeTimeLeft(item)].filter(Boolean).join(' · ')
          : caption?.detail;
        return style === 'poster' ? (
          <PosterCard
            key={item.id}
            {...props}
            hover={hover}
            item={item}
            className={cardClass(style)}
            onActivate={onActivate}
            overrides={{ ...caption, href, image: seasonPosters ? item.images?.season_primary : undefined }}
            onRemove={onRemove}
          />
        ) : play && !continueWatching ? (
          <ResumeCard {...props} hover={hover} key={item.id} item={item} className={cardClass(style)} arc={style === 'arc'} caption={caption} onRemove={onRemove} />
        ) : (
          <ThumbCard {...props} hover={hover} key={item.id} item={item} className={cardClass(style)} arc={style === 'arc'} overrides={{ ...caption, href, detail }} onActivate={onActivate} onRemove={onRemove} />
        );
      })}
    </RowShell>
  );
}
