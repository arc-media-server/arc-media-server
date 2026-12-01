import { useState, type ReactNode } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import { Check, RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useIsAdmin } from '@/lib/auth';
import { useActivity } from '@/components/Activity';

export function useMetadataRefresh(seriesID: string | undefined, order: string | undefined, requested = false) {
  const { data } = useActivity(requested, requested);
  const admin = useIsAdmin();
  const operations = (admin ? data?.running : undefined)?.flatMap(task => task.current ?? [])
    .map(operation => operation.metadata)
    .filter(metadata => metadata && metadata.series_id === seriesID) ?? [];
  const active = admin && (requested || operations.length > 0);
  const seasons = new Set(operations.flatMap(operation => operation?.order === order ? operation?.seasons ?? [] : []));
  return { active, seasons };
}

export function MetadataRefreshOverlay() {
  const { t } = useTranslation('common');
  return <PosterStatus><RefreshCw className="size-3.5 shrink-0 motion-safe:animate-spin" /><span className="truncate">{t('activity.updatingMetadata')}</span></PosterStatus>;
}

function PosterStatus({ children }: { children: ReactNode }) {
  return (
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 z-10 flex items-end bg-gradient-to-t from-black/75 via-transparent to-transparent p-2.5">
      <span className="flex min-w-0 items-center gap-1.5 rounded-full bg-black/75 px-2.5 py-1.5 text-xs font-medium text-white">
        {children}
      </span>
    </div>
  );
}

export function MetadataUpdatedOverlay({ delay }: { delay: number }) {
  const { t } = useTranslation('common');
  const reducedMotion = useReducedMotion();
  const [ended, setEnded] = useState(false);
  if (ended) return null;
  return (
    <motion.div aria-hidden="true" className="pointer-events-none absolute inset-0 z-10"
      initial={{ opacity: 0 }}
      animate={{ opacity: [0, 1, 1, 0] }}
      transition={{ delay: reducedMotion ? 0 : delay, duration: 1.2, times: [0, 0.1, 0.85, 1] }}
      onAnimationComplete={() => setEnded(true)}
    >
      <PosterStatus><Check className="size-3.5 shrink-0" /><span className="truncate">{t('activity.updatedMetadata')}</span></PosterStatus>
    </motion.div>
  );
}

export function MetadataRefreshStatus({ title, season }: { title: string; season?: string }) {
  const { t } = useTranslation('common');
  return (
    <p role="status" className="mt-4 flex items-center gap-2 text-sm font-medium text-foreground">
      <RefreshCw aria-hidden="true" className="size-4 shrink-0 motion-safe:animate-spin" />
      {season ? t('activity.updatingSeason', { title, season }) : t('activity.updatingTitle', { title })}
    </p>
  );
}
