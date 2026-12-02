import i18n from '@/i18n';
import { useTranslation } from 'react-i18next';
import { useState, type ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Loader2, Lock, LockOpen } from 'lucide-react';
import { api, type ArtworkType, type Item, type ItemEdit, type LockableField, type SourceOrdering, type SeasonLabelMode, type Ordering, type SeasonsResponse, type OrderingsResponse } from '@/lib/api';
import { applyArtwork, applySeasonArtwork, ArtworkPanel, type ArtworkChange } from '@/components/ChooseArtwork';
import { SeasonsPanel, seasonEdit, type SeasonText } from '@/components/EditSeasons';
import { orderings } from '@/components/LibraryEditor';
import { useLibraries } from '@/components/Sidebar';
import { ChipInput } from '@/components/ChipInput';
import { MarkersPanel, type MarkerEdit } from '@/components/MarkersPanel';
import { EpisodeOrderingFields } from '@/components/EpisodeOrdering';
import { CompareOrdersDialog } from '@/components/CompareOrders';
import { useIsAdmin } from '@/lib/auth';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose, DialogContent } from '@/components/ui/dialog';
import { inputClass } from '@/components/ui/field';

type TextField = Exclude<LockableField, 'poster' | 'backdrop' | 'logo' | 'genres'>;

interface FieldSpec {
  field: TextField;
  label: string;
  type?: 'text' | 'number' | 'date' | 'textarea';
  placeholder?: string;
  half?: boolean;
}

function fieldsFor(kind: Item['kind']): FieldSpec[] {
  const dateLabel = kind === 'movie' ? i18n.t('details:fields.releaseDate') : kind === 'series' ? i18n.t('details:fields.firstAired') : i18n.t('details:fields.airDate');
  const all: (FieldSpec | false)[] = [
    { field: 'title', label: i18n.t('details:fields.title') },
    kind !== 'episode' && { field: 'sort_title', label: i18n.t('details:fields.sortTitle'), placeholder: i18n.t('details:fields.sameTitle') },
    kind !== 'episode' && { field: 'original_title', label: i18n.t('details:fields.originalTitle') },
    kind !== 'episode' && { field: 'year', label: i18n.t('details:fields.year'), type: 'number', half: true },
    { field: 'release_date', label: dateLabel, type: 'date', half: true },
    kind !== 'series' && { field: 'runtime_min', label: i18n.t('details:fields.runtime'), type: 'number', half: true },
    kind !== 'episode' && { field: 'content_rating', label: i18n.t('details:fields.ageRating'), half: true, placeholder: i18n.t('details:fields.ratingExample') },
    kind !== 'episode' && { field: 'studio', label: kind === 'series' ? i18n.t('details:fields.network') : i18n.t('details:fields.studio'), half: true },
    kind !== 'episode' && { field: 'tagline', label: i18n.t('details:fields.tagline') },
    { field: 'overview', label: i18n.t('details:fields.overview'), type: 'textarea' },
  ];
  return all.filter((f): f is FieldSpec => !!f);
}

function initialValue(item: Item, field: TextField): string {
  switch (field) {
    case 'year':
      return item.year ? String(item.year) : '';
    case 'runtime_min':
      return item.runtime_min ? String(item.runtime_min) : '';
    case 'sort_title':
      // Only show a sort title the user chose; otherwise it just follows the title.
      return item.locked_fields.includes('sort_title') ? item.sort_title : '';
    default:
      return item[field] ?? '';
  }
}

/** The Edit dialog: correct an item's details (edited fields are locked) and choose its artwork. */
export function EditDetailsDialog({ item, open, onOpenChange }: { item: Item; open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && <EditForm item={item} onDone={() => onOpenChange(false)} />}
    </Dialog>
  );
}

function EditForm({ item, onDone }: { item: Item; onDone: () => void }) {
  // Keep metadata edits relative to the opening values even if a partially saved
  // source refresh updates the page caches while this form remains open.
  const [initialItem] = useState(item);
  const { t } = useTranslation(['details', 'libraryEditor']);
  const orderLabels = {
    tmdb_aired: t('details:sourceOrder.tmdbAired'),
    tvdb_aired: t('details:sourceOrder.tvdbAired'),
    tvdb_dvd: t('details:sourceOrder.tvdbDvd'),
    tvdb_absolute: t('details:sourceOrder.tvdbAbsolute'),
  };
  const artworkLabels = { poster: t('details:artwork.poster'), backdrop: t('details:artwork.backdrop'), logo: t('details:artwork.logo') };
  const qc = useQueryClient();
  const admin = useIsAdmin();
  const [comparing,setComparing] = useState(false);
  const orders = useQuery({ queryKey:['orderings',item.id],queryFn:()=>api.orderings(item.id),enabled:item.kind==='series' });
  const [display,setDisplay] = useState<number|undefined>(undefined);
  // A file-order edit picks its named display order. Resolve again after refresh,
  // because the new provider/order may not have been stored before this Save.
  const [displaySource, setDisplaySource] = useState<SourceOrdering | '' | undefined>(undefined);
  const [specials,setSpecials] = useState<boolean|undefined>(undefined);
  const specs = fieldsFor(item.kind);
  const [values, setValues] = useState(() => Object.fromEntries(specs.map((s) => [s.field, initialValue(item, s.field)])) as Record<TextField, string>);
  const [locked, setLocked] = useState(() => new Set<LockableField>(item.locked_fields));
  const [genres, setGenres] = useState<string[]>(() => item.genres ?? []);
  const [source, setSource] = useState<SourceOrdering | ''>(() => item.source_ordering ?? '');
  const [seasonLabelMode, setSeasonLabelMode] = useState<SeasonLabelMode | ''>(item.season_label_mode ?? '');
  const library = useLibraries().data?.find((l) => l.id === item.library_id);
  const matchingDisplay = (available: Ordering[], sourceOrder: string) =>
    available.find(o => o.source === sourceOrder && !o.source_ref)?.id;
  const selectedDisplay = displaySource !== undefined
    ? matchingDisplay(orders.data?.orderings ?? [], displaySource || library?.source_ordering || '') ?? 0
    : display ?? orders.data?.display_ordering_id ?? 0;
  const chooseDisplay = (id: number) => { setDisplay(id); setDisplaySource(undefined); };
  const chooseSource = (value: SourceOrdering | '') => {
    if (value === source) return;
    setSource(value);
    setDisplay(undefined);
    setDisplaySource(value);
  };
  const genresChanged = genres.join('\n') !== (initialItem.genres ?? []).join('\n');
  const [labels, setLabels] = useState<string[]>(() => item.labels ?? []);
  const labelsChanged = labels.join('\n') !== (initialItem.labels ?? []).join('\n');
  const allLabels = useQuery({ queryKey: ['labels'], queryFn: api.labels, enabled: item.kind !== 'episode' });

  // Movies and shows have artwork to choose; episodes just their details.
  // Episodes and movies also have their skip markers.
  const tabs: ('details' | ArtworkType | 'seasons' | 'markers' | 'ordering')[] =
    item.kind === 'episode'
      ? ['details', 'poster', 'markers']
      : item.kind === 'series'
        ? ['details', 'ordering', 'poster', 'backdrop', 'logo', 'seasons']
        : ['details', 'poster', 'backdrop', 'logo', 'markers'];
  const [markerEdit, setMarkerEdit] = useState<{ edit: MarkerEdit | null; valid: boolean }>({ edit: null, valid: true });
  const [tab, setTab] = useState<(typeof tabs)[number]>('details');
  const [art, setArt] = useState<Partial<Record<ArtworkType, ArtworkChange>>>({});
  const [seasonArt, setSeasonArt] = useState<Record<number, ArtworkChange>>({});
  // Season names and summaries belong to the episode order being viewed, as on the show's page.
  const seasonView = useQuery({ queryKey: ['seasons', item.id, true], queryFn: () => api.seasons(item.id, { missing: true }),
    select: data => ({ ...data, seasons: data.seasons.map(season => ({ ...season, name: season.metadata_name ?? season.name })) }),
    enabled: admin && item.kind === 'series' });
  const [seasonText, setSeasonText] = useState<Record<number, SeasonText>>({});
  const seasonNamesValid = Object.values(seasonText).every((s) => s.name.trim());
  const [saving, setSaving] = useState<'details' | 'markers' | ArtworkType | 'unlocked' | { season: string } | { seasonText: string }>('details');
  const savingLabels = { details: t('details:saving.details'), markers: t('details:saving.markers'), poster: t('details:saving.poster'), backdrop: t('details:saving.backdrop'), logo: t('details:saving.logo'), unlocked: t('details:saving.unlocked') };
  const savingLabel =
    typeof saving !== 'object' ? savingLabels[saving]
    : 'seasonText' in saving ? t('details:saving.seasonText', { season: saving.seasonText })
    : t('details:saving.season', { season: saving.season });

  const save = useMutation({
    mutationFn: async () => {
      const saveOrdering = async (refreshedOrders?: OrderingsResponse) => {
        let savedOrders: OrderingsResponse | undefined;
        if (displaySource !== undefined) {
          const refreshed = refreshedOrders ?? await api.orderings(item.id);
          const desired = displaySource || refreshed.source_ordering;
          const matching = matchingDisplay(refreshed.orderings, desired);
          if (!matching) throw new Error(t('details:episodeOrdering.fileOrderUnavailable', { order: orderLabels[desired as SourceOrdering] ?? desired }));
          savedOrders = await api.setDisplayOrdering(item.id, matching);
        } else if (display !== undefined) savedOrders = await api.setDisplayOrdering(item.id, display);
        if (savedOrders) qc.setQueryData(['orderings', item.id], savedOrders);
        if(specials!==undefined) await api.setInlineSpecials(item.id,specials);
      };
      const locksChanged = locked.size !== initialItem.locked_fields.length || initialItem.locked_fields.some(f => !locked.has(f));
      const edit: ItemEdit = locksChanged ? { locked_fields: [...locked] } : {};
      for (const s of specs) {
        const v = values[s.field].trim();
        if (v === initialValue(initialItem, s.field).trim()) continue;
        if (s.field === 'year' || s.field === 'runtime_min') edit[s.field] = v ? Number(v) : 0;
        else edit[s.field] = v;
      }
      if (genresChanged) edit.genres = genres;
      if (labelsChanged) edit.labels = labels;
      if (item.kind === 'series' && seasonLabelMode !== (initialItem.season_label_mode ?? '')) edit.season_label_mode = seasonLabelMode;
      if (item.kind === 'series' && (source !== (item.source_ordering ?? '') || displaySource !== undefined)) edit.source_ordering = source;
      let updated = item;
      if (Object.keys(edit).length) {
        setSaving('details');
        updated = await api.editItem(item.id, edit);
        // A source refresh can succeed before a later display/artwork save fails.
        // Keep the item cache truthful so Cancel/retry and reverting the source
        // compare against what the server actually saved, not the opening value.
        if (edit.source_ordering !== undefined) {
          qc.setQueryData(['item', item.id], updated);
          qc.setQueriesData<SeasonsResponse>({ queryKey: ['seasons', item.id] }, old => old ? { ...old, series: updated } : old);
        }
      }
      if (markerEdit.edit) {
        setSaving('markers');
        await api.setItemMarkers(item.id, markerEdit.edit);
        qc.invalidateQueries({ queryKey: ['markers', item.id] });
      }
      for (const [type, change] of Object.entries(art) as [ArtworkType, ArtworkChange | undefined][]) {
        if (!change) continue;
        setSaving(type);
        updated = await applyArtwork(item.id, type, change);
      }
      for (const [n, text] of Object.entries(seasonText)) {
        const season = seasonView.data?.seasons.find((s) => s.season_number === Number(n));
        if (!season) continue;
        setSaving({ seasonText: season.name });
        await api.editSeason(item.id, season.season_number, seasonView.data?.ordering?.id, seasonEdit(season, text));
      }
      for (const [season, change] of Object.entries(seasonArt)) {
        setSaving({ season });
        await applySeasonArtwork(item.id, Number(season), change, seasonView.data?.ordering?.id);
      }
      // Fields just unlocked should go back to the online value straight away.
      if (initialItem.locked_fields.some((f) => !locked.has(f))) {
        setSaving('unlocked');
        try {
          updated = await api.refreshItem(item.id);
        } catch {
          // Keep the saved edit; the value updates on the next refresh.
        }
      }
      try {
        const refreshedOrders = edit.source_ordering !== undefined ? await api.orderings(item.id) : undefined;
        if (refreshedOrders) qc.setQueryData(['orderings', item.id], refreshedOrders);
        await saveOrdering(refreshedOrders);
      }
      catch (error) {
        if (edit.source_ordering !== undefined) {
          const detail = error instanceof Error ? error.message : String(error);
          throw new Error(t('details:episodeOrdering.partialSave', { error: detail }));
        }
        throw error;
      }
      return updated;
    },
    onSuccess: (updated) => {
      qc.setQueryData(['item', item.id], (old: Item | undefined) => (old ? { ...old, ...updated, season_label_mode: updated.season_label_mode } : updated));
      qc.invalidateQueries({ queryKey: ['labels'] });
      qc.invalidateQueries({ queryKey: ['facets'] });
      qc.invalidateQueries({ queryKey: ['item', item.id] });
      qc.invalidateQueries({ queryKey: ['seasons'] });
      qc.invalidateQueries({ queryKey: ['items'] });
      qc.invalidateQueries({ queryKey: ['featured'] });
      for (const key of ['artwork', 'continue', 'next-up', 'items', 'orderings', 'seasons']) qc.invalidateQueries({ queryKey: [key] });
      onDone();
    },
  });

  const setValue = (field: TextField, v: string) => {
    setValues((prev) => ({ ...prev, [field]: v }));
    setLocked((prev) => new Set(prev).add(field));
  };
  const toggle = (field: LockableField) =>
    setLocked((prev) => {
      const next = new Set(prev);
      if (next.has(field)) next.delete(field);
      else next.add(field);
      return next;
    });

  return (
    <DialogContent
      title={t("details:editDetails.edit")}
      className={tabs.length > 1 ? 'w-[min(820px,calc(100vw-32px))]' : undefined}
      description={
        tab === 'details' ? (item.kind === 'movie' ? t('details:editDetails.lockedMovie') : t('details:editDetails.lockedSeries')) : undefined
      }
      footer={
        <>
          {save.isPending && <span role="status" className="mr-auto text-sm text-muted">{savingLabel}</span>}
          {save.error && <div role="alert" className="mr-auto text-sm text-warning"><p>{save.error.message}</p><Button variant="ghost" onClick={()=>save.mutate()} disabled={save.isPending}>{t("details:editDetails.retry")}</Button></div>}
          <DialogClose asChild>
            <Button variant="ghost" disabled={save.isPending}>{t("details:editDetails.cancel")}</Button>
          </DialogClose>
          <Button variant="primary" onClick={() => save.mutate()} disabled={save.isPending || !values.title?.trim() || !markerEdit.valid || !seasonNamesValid}>
            {save.isPending && <Loader2 className="animate-spin" />} {t("details:editDetails.save")}</Button>
        </>
      }
    >
      <fieldset disabled={save.isPending} className="min-w-0">
      {tabs.length > 1 && (
        <div className="mb-5 flex gap-1 overflow-x-auto" role="tablist">
          {tabs.map((tabId) => (
            <button
              key={tabId}
              type="button"
              role="tab"
              aria-selected={tab === tabId}
              onClick={() => setTab(tabId)}
              className={cn('shrink-0 whitespace-nowrap rounded-full px-3.5 py-1 text-[13px] font-medium transition-colors', tab === tabId ? 'bg-foreground text-background' : 'text-muted hover:text-foreground')}
            >
              {tabId === 'ordering' ? t("details:editDetails.metadataOrdering") : tabId === 'details' ? t("details:editDetails.details") : tabId === 'seasons' ? t("details:editDetails.seasons") : tabId === 'markers' ? t("details:editDetails.skipMarkers") : item.kind === 'episode' ? t("details:editDetails.thumbnail") : artworkLabels[tabId]}
              {(tabId === 'seasons' ? Object.keys(seasonArt).length + Object.keys(seasonText).length > 0 : tabId === 'markers' ? !!markerEdit.edit : tabId !== 'details' && tabId !== 'ordering' && art[tabId]) && <span className="ml-1.5 inline-block size-1.5 rounded-full bg-accent align-middle" aria-label={t("details:editDetails.changed")} />}
            </button>
          ))}
        </div>
      )}
      {tab === 'ordering' && <div className="space-y-6">
        <p className="text-sm text-muted">{t('details:editDetails.providerExplanation', { provider: library?.details_provider === 'tvdb' ? 'TheTVDB' : 'TMDB' })}</p>        {item.kind === 'series' && (
          <label className="col-span-2 block">
            <span className="mb-1.5 block text-[11px] font-semibold uppercase tracking-wider text-subtle">{t("details:editDetails.fileEpisodeOrder")}</span>
            <select aria-label={t("details:editDetails.fileEpisodeOrder")} aria-describedby={`${item.id}-file-order-help`} value={source} onChange={(e) => chooseSource(e.target.value as SourceOrdering | '')} className={inputClass}>
              <option value="">{t('details:editDetails.defaultOrder', { order: orderLabels[library?.source_ordering || 'tmdb_aired'] })}</option>
              {orderings.map((o) => (
                <option key={o.value} value={o.value}>
                  {orderLabels[o.value]}
                </option>
              ))}
            </select>
            <span id={`${item.id}-file-order-help`} className="mt-1.5 block text-xs text-subtle">{t("details:editDetails.howFilesAreNumbered")}</span>
          </label>
        )}
        <label className="block">
          <span className="mb-1.5 block text-[11px] font-semibold uppercase tracking-wider text-subtle">{t('libraryEditor:seasonLabels.label')}</span>
          <select aria-label={t('libraryEditor:seasonLabels.label')} aria-describedby={`${item.id}-season-label-help`} value={seasonLabelMode} onChange={e => setSeasonLabelMode(e.target.value as SeasonLabelMode | '')} className={inputClass}>
            <option value="">{t('details:editDetails.inheritSeasonLabels')}</option>
            <option value="number">{t('libraryEditor:seasonLabels.number')}</option>
            <option value="name">{t('libraryEditor:seasonLabels.name')}</option>
          </select>
          <span id={`${item.id}-season-label-help`} className="mt-1.5 block text-xs text-subtle">{t('libraryEditor:seasonLabels.help')}</span>
        </label>
        {orders.error && <p role="alert" className="text-sm text-warning">{orders.error.message}<Button variant="ghost" onClick={()=>void orders.refetch()}>{t("details:editDetails.retry")}</Button></p>}
        {orders.data && <EpisodeOrderingFields
          orderings={orders.data.orderings}
          selected={selectedDisplay}
          pending={save.isPending}
          onSelect={chooseDisplay}
          specials={specials ?? orders.data.inline_specials}
          onSpecials={setSpecials}
          onCompare={selectedDisplay > 0 && orders.data.orderings.length > 1 ? () => setComparing(true) : undefined}
          unavailableLabel={displaySource !== undefined ? orderLabels[displaySource || library?.source_ordering || 'tmdb_aired'] : t('details:episodeOrdering.noOrdersAvailable')}
        />}

      </div>}
      {comparing && <CompareOrdersDialog seriesId={item.id} orderings={orders.data?.orderings ?? []} current={selectedDisplay} staged open onOpenChange={setComparing} onUse={chooseDisplay} />}
      {tab === 'seasons' && (
        <SeasonsPanel
          item={item}
          view={seasonView.data}
          error={seasonView.error}
          art={seasonArt}
          onArt={(n, c) =>
            setSeasonArt((prev) => {
              const next = { ...prev };
              if (c) next[n] = c;
              else delete next[n];
              return next;
            })
          }
          text={seasonText}
          onText={(n, v) =>
            setSeasonText((prev) => {
              const next = { ...prev };
              if (v) next[n] = v;
              else delete next[n];
              return next;
            })
          }
        />
      )}
      {tab === 'markers' && <MarkersPanel item={item} onChange={(edit, valid) => setMarkerEdit({ edit, valid })} />}
      {tab !== 'details' && tab !== 'seasons' && tab !== 'markers' && tab !== 'ordering' && (
        <ArtworkPanel item={item} type={tab} change={art[tab]} onChange={(c) => setArt((prev) => ({ ...prev, [tab]: c }))} />
      )}
      <form
        hidden={tab !== 'details'}
        className="grid grid-cols-2 gap-x-4 gap-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          save.mutate();
        }}
      >
        {specs.map((s) => (
          <Field key={s.field} label={s.label} locked={locked.has(s.field)} onToggle={() => toggle(s.field)} half={s.half}>
            {s.type === 'textarea' ? (
              <textarea
                value={values[s.field]}
                onChange={(e) => setValue(s.field, e.target.value)}
                rows={5}
                className={cn(inputClass, 'h-auto resize-y py-2.5 leading-relaxed')}
              />
            ) : (
              <input
                type={s.type ?? 'text'}
                value={values[s.field]}
                placeholder={s.field === 'sort_title' ? values.title || s.placeholder : s.placeholder}
                min={s.type === 'number' ? 0 : undefined}
                onChange={(e) => setValue(s.field, e.target.value)}
                className={inputClass}
              />
            )}
          </Field>
        ))}
        {item.kind !== 'episode' && (
          <div className="col-span-2">
            <span className="mb-1.5 flex items-center justify-between">
              <span className="text-[11px] font-semibold uppercase tracking-wider text-subtle">{t("details:editDetails.genres")}</span>
              <LockToggle locked={locked.has('genres')} onToggle={() => toggle('genres')} />
            </span>
            <ChipInput
              value={genres}
              placeholder={t("details:editDetails.eGDrama")}
              morePlaceholder={t('details:editDetails.addGenre')}
              onChange={(g) => {
                setGenres(g);
                setLocked((prev) => new Set(prev).add('genres'));
              }}
            />
          </div>
        )}
        {item.kind !== 'episode' && (
          <div className="col-span-2">
            <span className="mb-1.5 block text-[11px] font-semibold uppercase tracking-wider text-subtle">{t("details:editDetails.labels")}</span>
            <ChipInput value={labels} onChange={setLabels} placeholder={t("details:editDetails.yourOwnTagsE")} morePlaceholder={t('details:editDetails.addLabel')} suggestions={allLabels.data} />
            <p className="mt-1.5 text-xs text-subtle">{t("details:editDetails.onlyYouSeeThese")}</p>
          </div>
        )}
        <button type="submit" hidden />
      </form>
      </fieldset>
    </DialogContent>
  );
}


function Field({ label, locked, onToggle, half, children }: { label: string; locked: boolean; onToggle: () => void; half?: boolean; children: ReactNode }) {
  return (
    <label className={cn('block', half ? 'col-span-2 sm:col-span-1' : 'col-span-2')}>
      <span className="mb-1.5 flex items-center justify-between">
        <span className="text-[11px] font-semibold uppercase tracking-wider text-subtle">{label}</span>
        <LockToggle locked={locked} onToggle={onToggle} />
      </span>
      {children}
    </label>
  );
}

export function LockToggle({ locked, onToggle }: { locked: boolean; onToggle: () => void }) {
  const { t } = useTranslation('details');
  return (
    <button
      type="button"
      onClick={(e) => {
        e.preventDefault();
        onToggle();
      }}
      title={locked ? t("details:editDetails.lockedRefreshesKeepThis") : t("details:editDetails.unlockedUpdatedFromThe")}
      aria-pressed={locked}
      className={cn(
        'flex items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium transition-colors',
        locked ? 'bg-accent/15 text-accent' : 'text-subtle hover:bg-surface-3 hover:text-muted',
      )}
    >
      {locked ? <Lock className="size-3" /> : <LockOpen className="size-3" />}
      {locked ? t("details:editDetails.locked") : t("details:editDetails.auto")}
    </button>
  );
}

