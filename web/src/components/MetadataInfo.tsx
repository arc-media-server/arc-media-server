import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Copy } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { providers } from '@/components/ProviderCredits';
import { episodeCode } from '@/components/WatchState';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent } from '@/components/ui/dialog';
import { api, type Item, type Library, type Provider } from '@/lib/api';
import { useIsAdmin } from '@/lib/auth';

export function MetadataInfoDialog({ item, library, onClose }: { item: Item; library?: Library; onClose: () => void }) {
  const { t } = useTranslation(['titles', 'common']);
  const admin = useIsAdmin();
  const episode = item.kind === 'episode';
  const seriesId = episode ? item.parent_id : undefined;
  const needsEpisodeOrder = admin && !!seriesId && item.metadata_state === 'matched';
  const ordering = useQuery({
    queryKey: ['orderings', seriesId],
    queryFn: () => api.orderings(seriesId!),
    enabled: needsEpisodeOrder,
  });
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'manual'>('idle');
  const manualJson = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    if (copyState === 'manual') {
      manualJson.current?.focus();
      manualJson.current?.select();
    }
  }, [copyState]);

  if (!admin) return null;

  const source = configuredSource(item, library, ordering.data?.source_ordering);
  const loadingSource = needsEpisodeOrder && ordering.isPending;
  const ids = { tmdb_id: item.tmdb_id || null, tvdb_id: item.tvdb_id || null, imdb_id: item.imdb_id || null };
  const json = JSON.stringify({
    title: item.title,
    ...(episode ? { series_title: item.series_title || null, season_number: item.season_number ?? null, episode_number: item.episode_number ?? null }
      : { year: item.year || null }),
    metadata_source: source,
    ...ids,
  }, null, 2);
  const identityFields: [string, string | number | null][] = episode ? [
    [t('titles:metadataInfo.series'), item.series_title || null],
    [t('titles:metadataInfo.episode'), episodeCode(item.season_number, item.episode_number) || null],
  ] : [[t('titles:metadataInfo.year'), item.year || null]];
  const fields: [string, string | number | null][] = [
    [t('titles:metadataInfo.title'), item.title],
    ...identityFields,
    [t('titles:metadataInfo.source'), loadingSource ? t('titles:metadataInfo.loadingSource') : source ? providers[source].name : t('titles:metadataInfo.sourceUnavailable')],
    [t('titles:metadataInfo.tmdbId'), ids.tmdb_id],
    [t('titles:metadataInfo.tvdbId'), ids.tvdb_id],
    [t('titles:metadataInfo.imdbId'), ids.imdb_id],
  ];

  async function copyJson() {
    try {
      await navigator.clipboard.writeText(json);
      setCopyState('copied');
    } catch {
      setCopyState('manual');
      manualJson.current?.focus();
      manualJson.current?.select();
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }}>
      <DialogContent title={t('titles:metadataInfo.heading')} footer={
        <>
          <DialogClose asChild><Button variant="secondary">{t('common:actions.close')}</Button></DialogClose>
          <Button disabled={loadingSource} onClick={() => void copyJson()}><Copy />{t('titles:metadataInfo.copyJson')}</Button>
        </>
      }>
        <dl className="divide-y divide-border text-sm">
          {fields.map(([label, value]) => (
            <div key={label} className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-x-3 py-2.5">
              <dt className="text-muted">{label}</dt>
              <dd className="break-words font-medium">{value ?? t('titles:metadataInfo.notSet')}</dd>
            </div>
          ))}
        </dl>
        <p role="status" className="mt-2 text-sm text-muted empty:hidden">
          {copyState === 'copied' ? t('titles:metadataInfo.copied') : copyState === 'manual' ? t('titles:metadataInfo.copyManually') : null}
        </p>
        {copyState === 'manual' && (
          <textarea ref={manualJson} value={json} readOnly rows={9} aria-label={t('titles:metadataInfo.json')}
            className="mt-2 w-full rounded-xl border border-border bg-surface-2 p-3 font-mono text-xs" />
        )}
      </DialogContent>
    </Dialog>
  );
}

function configuredSource(item: Item, library: Library | undefined, episodeOrder?: string): Provider | null {
  if (item.metadata_state !== 'matched') return null;
  if (item.kind === 'episode') {
    if (episodeOrder?.startsWith('tmdb_')) return 'tmdb';
    if (episodeOrder?.startsWith('tvdb_')) return 'tvdb';
    return null;
  }
  if (item.kind === 'movie') return 'tmdb';
  return library ? library.details_provider || 'tmdb' : null;
}
