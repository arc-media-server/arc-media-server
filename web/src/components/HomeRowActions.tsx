import { useState, type ComponentProps, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { api, type Item } from '@/lib/api';
import { useIsAdmin } from '@/lib/auth';
import { useLibraries } from './Sidebar';
import { EditDetailsDialog } from './EditDetails';
import { EditSeasonForm } from './EditSeasons';
import { ErrorNotice } from './Page';
import type { PosterCard } from './PosterCard';
import { Dialog, DialogContent } from './ui/dialog';

type Actions = Pick<ComponentProps<typeof PosterCard>, 'hover'>;
type SeasonTarget = { number: number; name: string };

/** Shared per-title Home actions; bulk selection belongs in the library view. */
export function HomeRowActions({ children }: { children: (props: (item: Item, season?: SeasonTarget) => Actions) => ReactNode }) {
  const admin = useIsAdmin();
  const libraries = useLibraries();
  const [editing, setEditing] = useState<{ id: string; season?: number }>();
  const title = editing?.season === undefined ? editing?.id : undefined;
  const item = useQuery({ queryKey: ['item', title], queryFn: () => api.item(title!), enabled: !!title });
  const cardProps = (i: Item, season?: SeasonTarget): Actions => {
    if (!admin || libraries.data?.find(l => l.id === i.library_id)?.kind === 'videos') return { hover: {} };
    const onEdit = () => setEditing({ id: i.id, season: season?.number });
    return { hover: season ? { seasonEdit: { name: season.name, onEdit } } : { onEdit } };
  };
  const close = () => setEditing(undefined);
  return <>
    {children(cardProps)}
    {title && item.error && <ErrorNotice error={item.error} onRetry={() => void item.refetch()} />}
    {title && item.data && <EditDetailsDialog item={item.data} open onOpenChange={open => { if (!open) close(); }} />}
    {editing?.season !== undefined && <HomeSeasonEditor key={`${editing.id}-${editing.season}`} id={editing.id} number={editing.season} onClose={close} />}
  </>;
}

function HomeSeasonEditor({ id, number, onClose }: { id: string; number: number; onClose: () => void }) {
  const { t } = useTranslation('details');
  const view = useQuery({ queryKey: ['seasons', id, true], queryFn: () => api.seasons(id, { missing: true }) });
  const season = view.data?.seasons.find(s => s.season_number === number);
  return (
    <Dialog open onOpenChange={open => { if (!open) onClose(); }}>
      {view.data && season ? <EditSeasonForm
        key={view.data.ordering?.id}
        item={view.data.series}
        season={season}
        orderingId={view.data.ordering?.id}
        orderingName={view.data.ordering?.name}
        onDone={onClose}
      /> : <DialogContent title={t('details:editSeasons.edit')}>
        {view.isPending ? <div aria-busy="true" className="h-40 animate-pulse rounded-2xl bg-surface-2" /> : (
          <ErrorNotice error={view.error ?? t('details:editSeasons.unavailable')} onRetry={() => void view.refetch()} />
        )}
      </DialogContent>}
    </Dialog>
  );
}
