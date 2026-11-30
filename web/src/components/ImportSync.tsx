import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, type ImportSyncLink } from '@/lib/api';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

const syncKey = ['import-sync'];

export function useImportSync() {
  return useQuery({
    queryKey: syncKey,
    queryFn: api.importSync,
    refetchInterval: (q) => q.state.data?.some((link) => link.running) ? 1500 : 15000,
  });
}

export function ImportSyncStatus({ link, source }: { link: ImportSyncLink; source: string }) {
  const { t, i18n } = useTranslation('accessSettings');
  const qc = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  const action = useMutation({
    mutationFn: (next: 'enable' | 'pause' | 'run' | 'preview' | 'disconnect') => next === 'disconnect'
      ? api.disconnectImportSync(link.id)
      : api.controlImportSync(link.id, next),
    onSuccess: async () => {
      setConfirm(false);
      await qc.invalidateQueries({ queryKey: syncKey });
    },
  });
  const summary = link.summary;
  const date = summary && new Date(summary.at * 1000).toLocaleString(i18n.resolvedLanguage, { dateStyle: 'medium', timeStyle: 'short' });
  const errors = {
    timeout: t('importSync.errors.timeout'),
    source: t('importSync.errors.source', { source }),
    profile: t('importSync.errors.profile'),
    storage: t('importSync.errors.storage'),
  };
  const label = link.running ? t('importSync.checking') : link.enabled ? t('importSync.enabled') : t('importSync.paused');
  return (
    <div className="w-full space-y-3 rounded-xl bg-surface-2/60 p-3">
      <div className="space-y-1">
        <p className="text-sm font-medium" role="status">{label}</p>
        {link.profiles.map((pair) => (
          <p key={pair.profile_id} className="break-words text-xs text-muted">
            {t('importSync.mapping', { source, account: pair.account, profile: pair.profile })}
          </p>
        ))}
      </div>
      {summary && (
        <div className="space-y-1 text-xs text-muted">
          <p>{summary.preview ? t('importSync.previewAt', { date }) : t('importSync.checkedAt', { date })}</p>
          {summary.error && <p role="alert" className="text-warning">{errors[summary.error]}</p>}
          {(!summary.error || summary.matched > 0) && (
            <>
              <p>{t('importSync.matched', { count: summary.matched })}</p>
              <p>{summary.preview
                ? t('importSync.previewChanges', { arc: summary.to_arc, remote: summary.to_remote, source })
                : t('importSync.changes', { arc: summary.to_arc, remote: summary.to_remote, source })}</p>
              {(summary.unmatched_arc > 0 || summary.unmatched_remote > 0) && (
                <p>{t('importSync.unmatched', { arc: summary.unmatched_arc, remote: summary.unmatched_remote, source })}</p>
              )}
              {summary.protected > 0 && <p>{t('importSync.protected', { count: summary.protected })}</p>}
              {summary.retry > 0 && <p>{t('importSync.retry', { count: summary.retry })}</p>}
            </>
          )}
        </div>
      )}
      {!link.enabled && summary?.preview && !summary.error && <p className="text-xs text-muted">{t('importSync.initialMerge')}</p>}
      {action.error && !confirm && <p role="alert" className="text-xs text-warning">{action.error.message}</p>}
      <div className="flex flex-wrap gap-2">
        {link.enabled ? (
          <>
            <Button variant="secondary" size="sm" disabled={action.isPending} onClick={() => action.mutate('pause')}>{t('importSync.pause')}</Button>
            <Button variant="secondary" size="sm" disabled={link.running || action.isPending} onClick={() => action.mutate('run')}>{t('importSync.run')}</Button>
          </>
        ) : (
          <>
            {summary && !(summary.preview && summary.error) && (
              <Button variant="primary" size="sm" disabled={link.running || action.isPending} onClick={() => action.mutate('enable')}>{t('importSync.enable')}</Button>
            )}
            <Button variant="secondary" size="sm" disabled={link.running || action.isPending} onClick={() => action.mutate('preview')}>{t('importSync.preview')}</Button>
          </>
        )}
        <Button variant="ghost" size="sm" disabled={action.isPending} onClick={() => { action.reset(); setConfirm(true); }}>{t('importSync.disconnect')}</Button>
      </div>
      <ConfirmDialog open={confirm} onOpenChange={setConfirm} title={t('importSync.disconnectTitle', { source })} confirmLabel={t('importSync.disconnect')}
        destructive busy={action.isPending} error={action.error?.message} onConfirm={() => action.mutate('disconnect')}>
        {t('importSync.disconnectDescription')}
      </ConfirmDialog>
    </div>
  );
}
