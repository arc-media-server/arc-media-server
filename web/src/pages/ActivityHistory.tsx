import { useQuery } from '@tanstack/react-query';
import { AlertCircle, Check, RefreshCw, X } from 'lucide-react';
import { Trans, useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { ActivityList, metadataSeasonName } from '@/components/Activity';
import { orderings } from '@/components/LibraryEditor';
import { ErrorNotice, Page, PageHeader } from '@/components/Page';
import { api, type MetadataEvent } from '@/lib/api';

export function ActivityHistoryPage() {
  const { t } = useTranslation('common');
  const history = useQuery({
    queryKey: ['activity', 'history'],
    queryFn: () => api.activity(true),
    refetchInterval: 10000,
  });
  const entries = history.data?.metadata_history ?? [];
  return (
    <Page className="pb-16">
      <PageHeader title={t('activity.history')} />
      <div className="space-y-8 px-6 md:px-10">
        <section aria-labelledby="metadata-history">
          <h2 id="metadata-history" className="mb-3 text-lg font-semibold">{t('activity.metadataHistory')}</h2>
          <ErrorNotice error={history.error} onRetry={() => void history.refetch()} />
          {history.isPending && <div className="h-20 rounded-2xl bg-surface motion-safe:animate-pulse" />}
          {history.isSuccess && entries.length === 0 && <p className="text-sm text-muted">{t('activity.noMetadataHistory')}</p>}
          {entries.length > 0 && <ul className="divide-y divide-border overflow-hidden rounded-2xl bg-surface ring-1 ring-border">
            {entries.map(entry => <HistoryRow key={entry.id} entry={entry} />)}
          </ul>}
        </section>
        <section aria-labelledby="server-activity">
          <h2 id="server-activity" className="mb-3 text-lg font-semibold">{t('activity.label')}</h2>
          <div className="rounded-2xl bg-surface p-5 ring-1 ring-border"><ActivityList recent={20} /></div>
        </section>
      </div>
    </Page>
  );
}

function HistoryRow({ entry }: { entry: MetadataEvent }) {
  const { i18n } = useTranslation('common');
  const date = new Date(entry.at);
  const season = entry.season === undefined ? undefined : metadataSeasonName(entry.season);
  const order = orderings.find(option => option.value === entry.order)?.label;
  const style = { dateStyle: 'medium', timeStyle: 'short' } as const;
  const icon = entry.outcome === 'finished' ? <Check /> : entry.outcome === 'started' ? <RefreshCw /> : entry.outcome === 'stopped' ? <X /> : <AlertCircle />;
  const translation = {
    values: { title: entry.title, season },
    components: { titleLink: <Link to={`/series/${encodeURIComponent(entry.series_id)}`} className="font-medium text-accent underline-offset-4 hover:underline" /> },
  };
  const messages = {
    started: <Trans ns="common" i18nKey="activity.historyOutcome.started" {...translation} />,
    finished: season === undefined
      ? <Trans ns="common" i18nKey="activity.historyOutcome.finished" {...translation} />
      : <Trans ns="common" i18nKey="activity.historyOutcome.finishedSeason" {...translation} />,
    failed: <Trans ns="common" i18nKey="activity.historyOutcome.failed" {...translation} />,
    stopped: <Trans ns="common" i18nKey="activity.historyOutcome.stopped" {...translation} />,
    unmatched: <Trans ns="common" i18nKey="activity.historyOutcome.unmatched" {...translation} />,
  };
  return (
    <li className="flex items-start gap-3 px-4 py-3 text-sm">
      <span aria-hidden="true" className="mt-0.5 shrink-0 text-subtle [&>svg]:size-4">{icon}</span>
      <div className="grid min-w-0 flex-1 gap-1 md:grid-cols-[minmax(0,1fr)_auto] md:items-baseline md:gap-3">
        <div className="min-w-0">
          <p className="break-words">{messages[entry.outcome]}</p>
          {order && <p className="mt-0.5 text-xs text-subtle">{order}</p>}
        </div>
        <time className="text-xs tabular-nums text-subtle" dateTime={entry.at}>{date.toLocaleString(i18n.resolvedLanguage, style)}</time>
      </div>
    </li>
  );
}
