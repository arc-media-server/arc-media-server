import { useMutation } from '@tanstack/react-query';
import { Check, Circle, MoreVertical, Pencil, Play, Shuffle } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { api, type Item, type Ordering, type Season } from '@/lib/api';
import { episodeQueue, shuffled } from '@/lib/shuffle';
import { cn } from '@/lib/utils';
import { cardIconAction } from '@/components/CardActions';
import { EditSeasonDialog } from '@/components/EditSeasons';
import { ErrorNotice } from '@/components/Page';
import { usePlayer } from '@/components/Player';
import { useWatchStateChanged } from '@/components/WatchedButton';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu';

export function SeasonPosterActions({ item, season, ordering, admin }: {
  item: Item;
  season: Season;
  ordering: Ordering | null;
  admin: boolean;
}) {
  const { t } = useTranslation(['common', 'details', 'titles']);
  const play = usePlayer();
  const changed = useWatchStateChanged();
  const mark = useMutation({ mutationFn: (played: boolean) => api.setPlayed(item.id, played, season.season_number), onSuccess: changed });
  const available = season.episodes.filter(e => e.available);
  const playable = available.filter(e => e.stream_url).length;
  const start = (shuffle: boolean) => {
    const episodes = episodeQueue(available, item.title);
    const queue = shuffle ? shuffled(episodes) : episodes;
    if (queue.length) play(queue[0], queue);
  };
  const editLabel = t('details:editSeasons.editTitle', { season: season.name });
  return (
    <>
      {admin && <EditSeasonDialog item={item} season={season} orderingId={ordering?.id} orderingName={ordering?.name} trigger={
        <button type="button" aria-label={editLabel} title={editLabel} className={cn(cardIconAction, 'left-1.5')}><Pencil className="size-4" /></button>
      } />}
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <button type="button" aria-label={t('common:card.more', { title: season.name })} className={cn(cardIconAction, 'right-1.5 data-[state=open]:bg-white/20 data-[state=open]:opacity-100')}>
            <MoreVertical className="size-4" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-52 max-w-56">
          <DropdownMenuItem disabled={playable === 0} onSelect={() => start(false)}><Play className="size-4 text-muted" /> {t('titles:series.playSeason')}</DropdownMenuItem>
          <DropdownMenuItem disabled={playable < 2} onSelect={() => start(true)}><Shuffle className="size-4 text-muted" /> {t('titles:series.shuffleSeason')}</DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem disabled={mark.isPending || available.every(e => e.user_data?.played)} onSelect={() => mark.mutate(true)}>
            <Check className="size-4 text-muted" /> {t('titles:watchedButton.markAsWatched')}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={mark.isPending || available.every(e => !e.user_data?.played && !e.user_data?.position_ms)} onSelect={() => mark.mutate(false)}>
            <Circle className="size-4 text-muted" /> {t('titles:watchedButton.markUnwatched')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {mark.error && <div className="pointer-events-auto absolute inset-x-1.5 bottom-11 rounded-lg bg-background p-1">
        <ErrorNotice error={mark.error} onRetry={() => { if (mark.variables !== undefined) mark.mutate(mark.variables); }} />
      </div>}
    </>
  );
}
