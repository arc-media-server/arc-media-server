import i18n from '@/i18n';
import { useTranslation } from 'react-i18next';
import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Check, Copy, Loader2, MonitorPlay, Pause, Play, Square } from 'lucide-react';
import { api, itemHref, type DownloadActivity, type LogLine, type Playback } from '@/lib/api';
import * as fmt from '@/lib/format';
import { cn } from '@/lib/utils';
import { Artwork } from '@/components/Artwork';
import { Avatar } from '@/components/Avatar';
import { EmptyState, ErrorState, Page, PageHeader } from '@/components/Page';
import { ActivityList } from '@/components/Activity';
import { DeviceLogs } from '@/components/DeviceLogs';
import { ResourceGraphs } from '@/components/Resources';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { inputClass } from '@/components/ui/field';

export function DashboardPage() {
  const { t } = useTranslation('reports');
  const settings = useQuery({ queryKey: ['settings'], queryFn: api.settings });
  const serverName = settings.data?.server_name?.trim();
  const playing = useQuery({ queryKey: ['playing'], queryFn: api.playing, refetchInterval: 3000 });
  const [stopping, setStopping] = useState<Playback | null>(null);

  if (playing.error) return <ErrorState error={playing.error} />;

  return (
    <Page className="pb-16">
      <PageHeader title={serverName ? t("reports:dashboard.serverDashboard", { name: serverName }) : t("reports:dashboard.dashboard")} subtitle={t("reports:dashboard.whatSBeingWatched")} />
      <div className="space-y-10 px-6 md:px-10">
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("reports:dashboard.nowPlaying")}{playing.data && playing.data.length > 0 && <span className="ml-2 text-muted">{playing.data.length}</span>}
          </h2>
          {!playing.data && <div className="h-36 animate-pulse rounded-2xl bg-surface" />}
          {playing.data?.length === 0 && (
            <EmptyState icon={<MonitorPlay />} title={t("reports:dashboard.nothingIsPlaying")}>{t("reports:dashboard.whenSomeoneWatchesSomething")}</EmptyState>
          )}
          <div className="grid gap-3 2xl:grid-cols-2">
            {playing.data?.map((p) => <PlaybackCard key={p.id} playback={p} onStop={() => setStopping(p)} />)}
          </div>
        </section>
        <ActiveDownloads />
        <ResourceGraphs />
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("reports:dashboard.activity")}</h2>
          <div className="rounded-2xl bg-surface p-5 ring-1 ring-border">
            <ActivityList recent={10} />
          </div>
        </section>
        <DashboardLogs />
      </div>
      <StopDialog playback={stopping} onClose={() => setStopping(null)} />
    </Page>
  );
}

function dashboardTitle(it: DownloadActivity['item']) {
  if (it.kind === 'episode' && it.series_title) {
    const code = it.season_number != null && it.episode_number != null ? `S${it.season_number} · E${it.episode_number} · ` : '';
    return { title: it.series_title, subtitle: `${code}${it.title}` };
  }
  return { title: it.title, subtitle: it.year ? String(it.year) : undefined };
}

function ActiveDownloads() {
  const { t } = useTranslation('reports');
  const activity = useQuery({ queryKey: ['download-activity'], queryFn: api.downloadActivity, refetchInterval: 3000 });
  const rows = activity.data ?? [];

  return (
    <section aria-labelledby="active-downloads">
      <h2 id="active-downloads" className="mb-3 text-lg font-semibold">
        {t('reports:dashboard.activeDownloads')}
        {rows.length > 0 && <span className="ml-2 text-muted">{rows.length}</span>}
      </h2>
      {activity.isPending && <div className="h-20 animate-pulse rounded-2xl bg-surface" />}
      {activity.isError && (
        <div className="mb-3 flex flex-wrap items-center gap-3 text-sm">
          <p className="text-muted">{t('reports:dashboard.downloadActivityError')}</p>
          <Button variant="secondary" size="sm" onClick={() => void activity.refetch()}>{t('reports:dashboard.retryDownloads')}</Button>
        </div>
      )}
      {activity.isSuccess && rows.length === 0 && <p className="text-sm text-muted">{t('reports:dashboard.noActiveDownloads')}</p>}
      <div className="grid gap-3 2xl:grid-cols-2">
        {rows.map((row) => <DownloadCard key={row.id} download={row} />)}
      </div>
    </section>
  );
}

function DownloadCard({ download }: { download: DownloadActivity }) {
  const { t } = useTranslation('reports');
  const { title, subtitle } = dashboardTitle(download.item);
  const item = download.item;
  const href = itemHref(item);
  const transferBytes = download.transfer_bytes ?? 0;
  const sentBytes = download.sent_bytes ?? 0;
  const percent = transferBytes > 0 ? Math.min(100, 100 * sentBytes / transferBytes) : download.progress_percent;
  const state = download.state === 'transferring' ? t('reports:dashboard.downloadTransferring')
    : download.state === 'converting' ? t('reports:dashboard.downloadConverting')
    : t('reports:dashboard.downloadPreparing');

  return (
    <div className="flex min-w-0 flex-col gap-2 rounded-2xl bg-surface p-4 ring-1 ring-border">
      <div>
        <Link to={href} className="block truncate font-semibold hover:underline">{title}</Link>
        {subtitle && <p className="truncate text-sm text-muted">{subtitle}</p>}
      </div>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted">
        <span className="flex items-center gap-1.5 text-foreground">
          <Avatar name={download.profile.name} color={download.profile.color} className="size-5 text-[10px]" />
          {download.profile.name}
        </span>
        {download.device && <span>{download.device}</span>}
        <span>{download.quality ?? t('reports:dashboard.downloadOriginal')}</span>
      </div>
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-xs text-muted">
        <span>{state}</span>
        {transferBytes > 0 ? <span className="tabular-nums">{t('reports:dashboard.downloadBytesSent', {
          sent: fmt.fileSize(sentBytes), total: fmt.fileSize(transferBytes)
        })}</span> : percent != null && <span className="tabular-nums">{fmt.number(percent / 100, { style: 'percent' })}</span>}
      </div>
      {percent != null && (
        <div role="progressbar" aria-label={state} aria-valuenow={Math.round(percent)}
          className="h-1 overflow-hidden rounded-full bg-surface-2">
          <div className="h-full rounded-full bg-accent transition-[width] duration-1000" style={{ width: `${percent}%` }} />
        </div>
      )}
    </div>
  );
}

function PlaybackCard({ playback: p, onStop }: { playback: Playback; onStop: () => void }) {
  const { t } = useTranslation('reports');
  const { title, subtitle } = dashboardTitle(p.item);
  const href = itemHref(p.item);
  const image = p.item.images?.backdrop ?? p.item.images?.series_backdrop ?? p.item.images?.primary;
  const pct = p.duration_ms > 0 ? Math.min(100, (p.position_ms / p.duration_ms) * 100) : 0;
  const StateIcon = p.state === 'paused' ? Pause : p.state === 'buffering' ? Loader2 : Play;

  return (
    <div className="flex overflow-hidden rounded-2xl bg-surface ring-1 ring-border">
      <Link to={href} className="relative hidden w-40 shrink-0 sm:block">
        <Artwork src={image} alt="" kind="backdrop" className="absolute inset-0 size-full" fallbackTitle={title} />
      </Link>
      <div className="flex min-w-0 flex-1 flex-col gap-3 p-4">
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <Link to={href} className="block truncate font-semibold hover:underline">
              {title}
            </Link>
            <p className="truncate text-sm text-muted">{p.extra ? t('reports:dashboard.extraTitle', { title: p.extra }) : subtitle}</p>
          </div>
          <Button variant="secondary" size="sm" onClick={onStop}>
            <Square className="fill-current" /> {t("reports:dashboard.stop")}</Button>
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] text-muted">
          <span className="flex items-center gap-1.5 text-foreground">
            <Avatar name={p.profile.name || '?'} color={p.profile.color} className="size-5 text-[10px]" />
            {p.profile.name || t("reports:dashboard.unknownProfile")}
          </span>
          <span>{p.device}</span>
          <span className="text-subtle">{p.address}</span>
          {p.local != null && p.https != null && (
            <span>{t('reports:dashboard.playbackConnection', {
              network: p.local ? t('reports:dashboard.localConnection') : t('reports:dashboard.remoteConnection'),
              protocol: p.https ? 'HTTPS' : 'HTTP',
            })}</span>
          )}
          <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] font-medium text-muted ring-1 ring-border">
            {p.method === 'direct' ? t("reports:dashboard.directPlay") : p.method === 'remux'
              ? p.throttled ? t('reports:dashboard.directStreamThrottled') : t('reports:dashboard.directStream')
              : p.throttled ? t('reports:dashboard.transcodingThrottled') : t('reports:dashboard.transcoding')}
          </span>
          {!!p.watch_together_participants && (
            <span className="rounded-full bg-surface-2 px-2 py-0.5 text-[11px] font-medium text-muted ring-1 ring-border">
              {t('reports:dashboard.watchTogether', { count: p.watch_together_participants })}
            </span>
          )}
          {p.stream?.encoder && (
            <span className={cn('rounded-full px-2 py-0.5 text-[11px] font-medium ring-1', p.stream.hardware ? 'bg-accent/15 text-accent ring-accent/30' : 'bg-surface-2 text-muted ring-border')}>
              {p.stream.hardware ? t('reports:dashboard.hardwareEncoder', { encoder: p.stream.encoder }) : t('reports:dashboard.cpuEncoder')}
            </span>
          )}
        </div>
        {p.stream && <StreamDetails playback={p} />}
        <div className="mt-auto flex items-center gap-3 text-[12px] tabular-nums text-muted">
          <StateIcon className={cn('size-3.5 shrink-0 fill-current', p.state === 'buffering' && 'animate-spin fill-none')} aria-label={p.state} />
          <span>{fmt.clock(p.position_ms)}</span>
          <div className="h-1 flex-1 overflow-hidden rounded-full bg-surface-2">
            <div className="h-full rounded-full bg-accent transition-[width] duration-1000" style={{ width: `${pct}%` }} />
          </div>
          <span>{p.duration_ms ? fmt.clock(p.duration_ms) : '–'}</span>
        </div>
      </div>
    </div>
  );
}

/** Plex-style stream details: video and audio from the file to the player, why, and how far converted. */
function StreamDetails({ playback: p }: { playback: Playback }) {
  const { t } = useTranslation('reports');
  const s = p.stream!;
  const flow = (source?: string, output?: string) =>
    !source ? null : output ? t('reports:dashboard.streamConverted', { source, output }) : t('reports:dashboard.streamAsItIs', { source });
  const notes = [s.tone_mapped && t('reports:dashboard.toneMapped'), s.subtitles_burned && t('reports:dashboard.subtitlesBurned')].filter(Boolean);
  const rows: [string, string | null][] = [
    [t('reports:dashboard.streamVideo'), flow(s.video, s.video_output)],
    [t('reports:dashboard.streamAudio'), flow(s.audio, s.audio_output)],
    [t('reports:dashboard.streamWhy'), s.reasons?.length ? [...s.reasons, ...notes].join(' · ') : notes.join(' · ') || null],
  ];
  const ahead = p.converted_ms ? p.converted_ms - p.position_ms : 0;
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-[12.5px]">
      {rows.filter(([, v]) => v).map(([label, value]) => (
        <div key={label} className="contents">
          <dt className="text-subtle">{label}</dt>
          <dd className="min-w-0 break-words text-muted">{value}</dd>
        </div>
      ))}
      {!!p.converted_ms && (
        <dd className="col-span-2 tabular-nums text-subtle">
          {ahead > 0
            ? t('reports:dashboard.convertedAhead', { time: fmt.clock(p.converted_ms), ahead: fmt.clock(ahead) })
            : t('reports:dashboard.convertedTo', { time: fmt.clock(p.converted_ms) })}
        </dd>
      )}
    </dl>
  );
}

function StopDialog({ playback, onClose }: { playback: Playback | null; onClose: () => void }) {
  const { t } = useTranslation('reports');
  const qc = useQueryClient();
  const [message, setMessage] = useState('');
  const stop = useMutation({
    mutationFn: (p: Playback) => api.stopPlaying(p.id, message),
    onSuccess: () => {
      onClose();
      setMessage('');
      return qc.invalidateQueries({ queryKey: ['playing'] });
    },
  });
  const name = playback?.profile.name || t('reports:dashboard.thisProfile');

  return (
    <ConfirmDialog
      open={playback !== null}
      onOpenChange={(o) => {
        if (!o) {
          onClose();
          stop.reset();
        }
      }}
      title={playback ? t('reports:dashboard.stopTitle', { title: dashboardTitle(playback.item).title }) : ''}
      confirmLabel={t("reports:dashboard.stop")}
      destructive
      busy={stop.isPending}
      error={stop.error?.message}
      onConfirm={() => playback && stop.mutate(playback)}
    >
      <p>{t('reports:dashboard.stopDescription', { name, device: playback?.device ?? '' })}</p>
      <input
        value={message}
        onChange={(e) => setMessage(e.target.value)}
        maxLength={300}
        placeholder={t("reports:dashboard.messageToShowThem")}
        className={inputClass}
      />
    </ConfirmDialog>
  );
}

const levels = [
  { value: 'debug', get label() { return i18n.t('reports:logLevels.allLevels'); } },
  { value: 'info', get label() { return i18n.t('reports:logLevels.info'); } },
  { value: 'warn', get label() { return i18n.t('reports:logLevels.warnings'); } },
  { value: 'error', get label() { return i18n.t('reports:logLevels.errors'); } },
] as const;

const levelStyle: Record<string, string> = {
  DEBUG: 'text-subtle',
  INFO: 'text-muted',
  WARN: 'text-warning',
  ERROR: 'text-red-400',
};

// How many lines the page keeps.
const maxLines = 1000;

function DashboardLogs() {
  const { t } = useTranslation('reports');
  const [view, setView] = useState<'server' | 'devices'>('server');
  return (
    <div>
      <div className="mb-4 flex gap-2" role="group" aria-label={t('deviceLogs.views')}>
        <Button variant={view === 'server' ? 'primary' : 'secondary'} size="sm" aria-pressed={view === 'server'} onClick={() => setView('server')}>{t('deviceLogs.server')}</Button>
        <Button variant={view === 'devices' ? 'primary' : 'secondary'} size="sm" aria-pressed={view === 'devices'} onClick={() => setView('devices')}>{t('deviceLogs.devices')}</Button>
      </div>
      {view === 'server' ? <ServerLog /> : <DeviceLogs />}
    </div>
  );
}

function ServerLog() {
  const { t } = useTranslation('reports');
  const [level, setLevel] = useState<(typeof levels)[number]['value']>('info');
  const [lines, setLines] = useState<LogLine[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  // Fetch the log, then only what's new every few seconds.
  useEffect(() => {
    let cancelled = false;
    let after = 0;
    setLines([]);
    const load = async () => {
      try {
        const got = await api.logs(level, after);
        if (cancelled) return;
        setError(null);
        if (got.length) {
          after = got[got.length - 1].seq;
          setLines((prev) => [...prev, ...got].slice(-maxLines));
        }
      } catch (e) {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e));
      }
    };
    load();
    const timer = window.setInterval(load, 4000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [level]);

  const newestFirst = useMemo(() => [...lines].reverse(), [lines]);

  const copy = async () => {
    const text = lines.map((l) => `${l.time} ${l.level} ${l.message}${l.attrs ? ` ${l.attrs}` : ''}`).join('\n');
    await navigator.clipboard.writeText(text);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 2000);
  };

  return (
    <section>
      <div className="mb-3 flex flex-wrap items-center gap-3">
        <h2 className="mr-auto text-lg font-semibold">{t("reports:dashboard.serverLog")}</h2>
        <div className="flex gap-1">
          {levels.map((l) => (
            <button
              key={l.value}
              type="button"
              onClick={() => setLevel(l.value)}
              className={cn(
                'rounded-full px-3.5 py-1 text-[13px] font-medium transition-colors',
                level === l.value ? 'bg-foreground text-background' : 'text-muted hover:text-foreground',
              )}
            >
              {l.label}
            </button>
          ))}
        </div>
        <Button variant="secondary" size="sm" onClick={copy} disabled={lines.length === 0}>
          {copied ? <Check /> : <Copy />} {copied ? t("reports:dashboard.copied") : t("reports:dashboard.copy")}
        </Button>
      </div>
      {error && <p className="mb-2 text-sm text-warning">{t('reports:dashboard.logError', { error })}</p>}
      <div className="max-h-[480px] overflow-auto rounded-2xl bg-surface p-2 font-mono text-[12px] leading-relaxed ring-1 ring-border">
        {newestFirst.length === 0 && <p className="p-3 font-sans text-sm text-muted">{t("reports:dashboard.nothingLoggedAtThis")}</p>}
        {newestFirst.map((l) => (
          <div key={l.seq} className="flex gap-3 rounded-lg px-2 py-0.5 hover:bg-surface-2">
            <span className="shrink-0 text-subtle tabular-nums" title={fmt.dateTime(l.time)}>
              {fmt.localTime(new Date(l.time))}
            </span>
            <span className={cn('w-11 shrink-0 font-semibold', levelStyle[l.level])}>{l.level}</span>
            <span className="min-w-0 break-words">
              {l.message}
              {l.attrs && <span className="ml-2 text-subtle">{l.attrs}</span>}
            </span>
          </div>
        ))}
      </div>
      <p className="mt-2 text-[12px] text-subtle">{t('reports:dashboard.logLimit', { lines: fmt.number(maxLines) })}</p>
    </section>
  );
}
