import { useTranslation } from 'react-i18next';
import { useEffect, useState, type ReactElement } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type Item, type Season } from '@/lib/api';
import { cn } from '@/lib/utils';
import { applySeasonArtwork, SeasonPicker, type ArtworkChange } from '@/components/ChooseArtwork';
import { LockToggle } from '@/components/EditDetails';
import { ErrorNotice } from '@/components/Page';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent, DialogTrigger } from '@/components/ui/dialog';
import { inputClass } from '@/components/ui/field';

type SeasonField = 'name' | 'overview';
type SeasonText = { name: string; overview: string; locked: SeasonField[] };

function seasonEdit(season: Season, text: SeasonText) {
  const edit: { name?: string; overview?: string; locked_fields: string[] } = { locked_fields: text.locked };
  if (text.name.trim() !== season.name) edit.name = text.name.trim();
  if (text.overview.trim() !== (season.overview ?? '')) edit.overview = text.overview.trim();
  return edit;
}

type EditSeasonProps = {
  item: Item;
  season: Season;
  orderingId?: number;
  orderingName?: string;
};

export function EditSeasonDialog({ trigger, ...props }: EditSeasonProps & { trigger: ReactElement }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>{trigger}</DialogTrigger>
      {open && <EditSeasonForm {...props} onDone={() => setOpen(false)} />}
    </Dialog>
  );
}

export function EditSeasonForm({ item, season, orderingId, orderingName, onDone }: EditSeasonProps & { onDone: () => void }) {
  const { t } = useTranslation('details');
  const qc = useQueryClient();
  // The display label can be a number even when the provider has a season name.
  const [original] = useState(() => ({ ...season, name: season.metadata_name ?? season.name }));
  const [text, setText] = useState<SeasonText>();
  const [art, setArt] = useState<ArtworkChange>();
  const [uploading, setUploading] = useState(false);
  const preview = art && 'file' in art ? art.preview : undefined;
  useEffect(() => () => { if (preview) URL.revokeObjectURL(preview); }, [preview]);

  const posters = useQuery({ queryKey: ['artwork', item.id, 'seasons', orderingId], queryFn: () => api.seasonArt(item.id, orderingId) });
  const poster = posters.data?.seasons.find((s) => s.season_number === original.season_number);
  const valid = !!(text?.name ?? original.name).trim();
  const save = useMutation({
    mutationFn: async () => {
      if (text) await api.editSeason(item.id, original.season_number, orderingId, seasonEdit(original, text));
      if (art) {
        setUploading(true);
        await applySeasonArtwork(item.id, original.season_number, art, orderingId);
      }
    },
    onSettled: async (_, error) => {
      setUploading(false);
      await Promise.all(['seasons', 'artwork', 'continue', 'next-up', 'items', 'featured'].map(key => qc.invalidateQueries({ queryKey: [key] })));
      if (!error) onDone();
    },
  });

  return (
    <DialogContent
      title={t('details:editSeasons.edit')}
      description={orderingName ? t('details:editSeasons.order', { season: season.name, order: orderingName }) : season.name}
      className="w-[min(820px,calc(100vw-32px))]"
      footer={
        <>
          {save.isPending && <span role="status" className="mr-auto text-sm text-muted">{uploading
            ? t('details:saving.season', { season: original.name }) : t('details:saving.seasonText', { season: original.name })}</span>}
          <DialogClose asChild><Button variant="ghost" disabled={save.isPending}>{t('details:editDetails.cancel')}</Button></DialogClose>
          <Button variant="primary" onClick={() => save.mutate()} disabled={save.isPending || (!text && !art) || !valid}>
            {t('details:editDetails.save')}
          </Button>
        </>
      }
    >
      <ErrorNotice error={save.error} busy={save.isPending} onRetry={valid && (text || art) ? () => save.mutate() : undefined} />
      <fieldset disabled={save.isPending}>
        <SeasonTextFields season={original} text={text} onChange={setText} />
        <div className="mt-6 border-t border-border pt-5">
          <h3 className="mb-3 text-[11px] font-semibold uppercase tracking-wider text-subtle">{t('details:editSeasons.poster')}</h3>
          <ErrorNotice error={posters.error} onRetry={() => void posters.refetch()} />
          {posters.isPending && <div className="h-32 animate-pulse rounded-2xl bg-surface-2" />}
          {posters.data && <SeasonPicker
            item={item}
            orderingId={orderingId}
            season={{ season_number: original.season_number, name: original.name, chosen: poster?.chosen ?? false, local: poster?.local ?? false }}
            change={art}
            onChange={setArt}
          />}
        </div>
      </fieldset>
    </DialogContent>
  );
}

/** A season's name and summary, each locked once edited. */
function SeasonTextFields({ season, text, onChange }: { season: Season; text?: SeasonText; onChange: (text: SeasonText | undefined) => void }) {
  const { t } = useTranslation('details');
  const current: SeasonText = text ?? { name: season.name, overview: season.overview ?? '', locked: season.locked_fields };
  const update = (next: SeasonText) => {
    const same =
      next.name === season.name &&
      next.overview === (season.overview ?? '') &&
      next.locked.length === season.locked_fields.length &&
      next.locked.every((f) => season.locked_fields.includes(f));
    onChange(same ? undefined : next);
  };
  const edit = (field: SeasonField, value: string) =>
    update({ ...current, [field]: value, locked: current.locked.includes(field) ? current.locked : [...current.locked, field] });
  const toggle = (field: SeasonField) =>
    update({ ...current, locked: current.locked.includes(field) ? current.locked.filter((f) => f !== field) : [...current.locked, field] });

  return (
    <div className="space-y-4">
      <p className="text-[13px] text-muted">{t('details:editSeasons.locked')}</p>
      <label className="block">
        <span className="mb-1.5 flex items-center justify-between">
          <span className="text-[11px] font-semibold uppercase tracking-wider text-subtle">{t('details:editSeasons.name')}</span>
          <LockToggle locked={current.locked.includes('name')} onToggle={() => toggle('name')} />
        </span>
        <input aria-label={t('details:editSeasons.name')} value={current.name} onChange={(e) => edit('name', e.target.value)} className={inputClass} aria-invalid={!current.name.trim()} />
      </label>
      <label className="block">
        <span className="mb-1.5 flex items-center justify-between">
          <span className="text-[11px] font-semibold uppercase tracking-wider text-subtle">{t('details:editSeasons.summary')}</span>
          <LockToggle locked={current.locked.includes('overview')} onToggle={() => toggle('overview')} />
        </span>
        <textarea
          aria-label={t('details:editSeasons.summary')}
          value={current.overview}
          onChange={(e) => edit('overview', e.target.value)}
          rows={5}
          placeholder={t('details:editSeasons.noSummaryYet')}
          className={cn(inputClass, 'h-auto resize-y py-2.5 leading-relaxed')}
        />
      </label>
    </div>
  );
}
