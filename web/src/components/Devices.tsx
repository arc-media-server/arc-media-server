import i18n from '@/i18n';
import { useTranslation } from 'react-i18next';
import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Globe, Loader2, MonitorSmartphone, Tv } from 'lucide-react';
import { api, ApiError, type Device } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import * as fmt from '@/lib/format';
import { Button } from '@/components/ui/button';
import { ToolTokenForm } from '@/components/ToolTokenForm';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { ErrorNotice, Page, PageHeader } from '@/components/Page';

/** Link a Device: enter the code a TV shows to sign it in, as plex.tv/link does. */
export function LinkDevicePage() {
  const { t } = useTranslation('accessSettings');
  const [code, setCode] = useState('');
  const normalized = code.toUpperCase().replace(/[ -]/g, '');
  const shared = normalized.length === 8;
  const [verification, setVerification] = useState('');
  const [profile, setProfile] = useState('');
  const { data: auth } = useAuth();
  const canChoose = !!auth?.profile?.is_admin && !auth.friend;
  const profiles = (auth?.profiles ?? []).filter(candidate => !candidate.is_admin);
  const lookup = useMutation({ mutationFn: (value: string) => api.lookupSharedLink(value) });
  const link = useMutation({
    mutationFn: ({ code: value, verification: fingerprint, profile: target, requestId }: {
      code: string; verification: string; profile: string; requestId?: string;
    }) => {
      if (requestId) {
        const scope = auth?.friend ? 'friend' : target ? 'profile' : 'household';
        return api.approveSharedLink({ code: value, verification: fingerprint, request_id: requestId, scope, ...(target ? { profile_id: target } : {}) });
      }
      return target ? api.approveProfileLink(value, target) : api.approveLink(value);
    },
  });
  const pending = lookup.isPending || link.isPending;
  const choose = canChoose && (!shared || !!lookup.data);
  const needsVerification = shared && !!lookup.data;
  const error = lookup.error || link.error;
  const errorCode = error instanceof ApiError ? error.code : undefined;
  const feedback = errorCode === 'shared_link_verification' ? t('devices.verificationMismatch')
    : errorCode === 'shared_link_public_url' ? t('devices.publicURLRequired')
    : errorCode === 'shared_link_unavailable' ? t('devices.sharedUnavailable')
    : errorCode === 'shared_link_expired' ? t('devices.codeExpired')
    : error?.message;
  const needsProfileChoice = shared && choose && !profile;
  const target = profile === 'picker' ? '' : profile;
  const reset = () => {
    setCode('');
    setVerification('');
    setProfile('');
    lookup.reset();
    link.reset();
  };
  return (
    <Page className="pb-16">
      <PageHeader title={t("accessSettings:devices.linkADevice")} subtitle={t('accessSettings:devices.description')} />
      <div className="max-w-md px-6 md:px-10">
        {link.isSuccess ? (
          <div className="rounded-2xl bg-surface p-6 ring-1 ring-border">
            <p className="flex items-center gap-2 font-semibold">
              <CheckCircle2 className="size-5 text-accent" /> {shared ? t('devices.approved', { device: link.data.device }) : t('devices.signedIn', { device: link.data.device })}</p>
            <p className="mt-1 text-sm text-muted">{shared ? t('devices.finishOnTV') : t('devices.itCanBeSigned')}</p>
            <Button
              variant="secondary"
              className="mt-4"
              onClick={reset}
            >{t("accessSettings:devices.linkAnother")}</Button>
          </div>
        ) : (
          <form
            className="rounded-2xl bg-surface p-6 ring-1 ring-border"
            onSubmit={(e) => {
              e.preventDefault();
              if (pending || ![4, 8].includes(normalized.length)) return;
              if (shared && !lookup.data) {
                lookup.mutate(normalized);
                return;
              }
              if (needsProfileChoice || (needsVerification && verification.replace(/[- ]/g, '').length !== 12)) return;
              link.mutate({ code: normalized, verification, profile: canChoose ? target : '', requestId: lookup.data?.request_id });
            }}
          >
            <input
              autoFocus
              value={code}
              onChange={(e) => {
                setCode(e.target.value.toUpperCase().replace(/[^A-Z0-9 -]/g, '').slice(0, 12));
                setVerification('');
                setProfile('');
                lookup.reset();
                link.reset();
              }}
              placeholder={t("accessSettings:devices.abcd")}
              aria-label={t("accessSettings:devices.code")}
              autoComplete="off"
              spellCheck={false}
              disabled={pending}
              className="h-16 w-full rounded-xl bg-surface-2/80 text-center font-mono text-2xl tracking-widest ring-1 ring-border outline-none placeholder:text-subtle focus:ring-2 focus:ring-accent"
            />
            {needsVerification && (
              <label className="mt-4 block text-sm">
                <span className="block font-medium">{t('devices.verifyTV', { device: lookup.data?.device })}</span>
                <span className="mt-1 block text-muted">{t('devices.verifyInstructions')}</span>
                <input
                  aria-label={t('devices.verificationCode')}
                  className="mt-2 w-full rounded-lg bg-surface-2 px-3 py-2 font-mono ring-1 ring-border"
                  value={verification}
                  autoComplete="off"
                  spellCheck={false}
                  disabled={pending}
                  onChange={(e) => setVerification(e.target.value.toUpperCase().replace(/[^A-F0-9 -]/g, '').slice(0, 16))}
                />
              </label>
            )}
            {choose && (
              <label className="mt-4 block text-sm">
                <span className="block font-medium">{t('devices.deviceAccess')}</span>
                <select
                  className="mt-2 w-full rounded-lg bg-surface-2 px-3 py-2 ring-1 ring-border"
                  value={profile || (shared ? '' : 'picker')}
                  disabled={pending}
                  onChange={(e) => setProfile(e.target.value)}
                >
                  {shared && <option value="" disabled>{t('devices.chooseAccess')}</option>}
                  <option value="picker">{t('devices.householdPicker')}</option>
                  {profiles.map(candidate => <option key={candidate.id} value={candidate.id}>{candidate.name}</option>)}
                </select>
                <span className="mt-1 block text-muted">
                  {target ? t('devices.singleProfileAccess') : (!shared || profile === 'picker') && t('devices.householdAccess')}
                </span>
              </label>
            )}
            {needsVerification && auth?.friend && <p className="mt-4 text-sm text-muted">{t('devices.friendAccess', { name: auth.profile?.name })}</p>}
            {feedback && <p role="alert" className="mt-3 text-sm text-warning">{feedback}</p>}
            <Button type="submit" variant="primary" size="lg" className="mt-4 w-full"
              disabled={pending || needsProfileChoice || ![4, 8].includes(normalized.length) || (needsVerification && verification.replace(/[- ]/g, '').length !== 12)}>
              {pending && <Loader2 className="animate-spin" />} {shared && !lookup.data ? t('devices.findTV') : t('devices.link')}
            </Button>
          </form>
        )}
      </div>
    </Page>
  );
}

/** Settings: every signed-in browser and app, to sign out ones that shouldn't be. */
export function DevicesList() {
  const { t } = useTranslation('accessSettings');
  const devices = useQuery({ queryKey: ['devices'], queryFn: api.devices });
  const { data } = devices;
  const [all, setAll] = useState(false);
  const feedback = devices.error && <div className="m-4 space-y-2">
    {data && <p className="text-xs text-muted">{t("accessSettings:devices.showingTheLastLoaded")}</p>}
    <ErrorNotice error={devices.error} onRetry={() => void devices.refetch()} busy={devices.isFetching} />
  </div>;
  if (!data) return feedback || <div role="status" className="m-4 h-12 animate-pulse rounded-xl bg-surface-2"><span className="sr-only">{t("accessSettings:devices.loadingDevices")}</span></div>;
  return (
    <>
      <ToolTokenForm />
      {feedback}
      {data.length === 0 && <p className="px-4 py-3 text-sm text-muted">{t("accessSettings:devices.noDevicesAreSigned")}</p>}
      {(all ? data : data.slice(0, 8)).map(d => <DeviceRow key={d.id} device={d} />)}
      {!all && data.length > 8 && (
        <button type="button" onClick={() => setAll(true)} className="w-full px-4 py-3 text-left text-sm text-accent">{t('accessSettings:devices.showCount', { count: data.length })}
        </button>
      )}
    </>
  );
}

// Each row owns its request/error so one device's retry cannot clear another's failure.
function DeviceRow({ device: d }: { device: Device }) {
  const { t } = useTranslation('accessSettings');
  const qc = useQueryClient();
  const [confirm, setConfirm] = useState(false);
  const signOut = useMutation({
    mutationFn: () => api.signOutDevice(d.id),
    onSuccess: () => {
      // Remove only after the server confirms revocation, even if the following refresh fails.
      setConfirm(false);
      qc.setQueryData<Device[]>(['devices'], list => list?.filter(device => device.id !== d.id));
      return qc.invalidateQueries({ queryKey: ['devices'] });
    },
  });
  const name = d.device || browserName(d.user_agent);
  return (
    <div role="group" aria-label={t('accessSettings:devices.deviceName', { name })} className="flex flex-wrap items-center gap-3 px-4 py-2.5">
      <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-surface-2 text-muted [&_svg]:size-4">
        {d.device ? <Tv /> : d.via === 'local' ? <Globe /> : <MonitorSmartphone />}
      </span>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">
          {name}{d.is_tool && <span className="ml-2 rounded bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted">{t('tools.badge')}</span>}{d.this_device && <span className="font-normal text-muted"> {t("accessSettings:devices.thisBrowser")}</span>}
        </p>
        {d.is_tool && <p className="text-xs text-subtle">{t('tools.created', { date: fmt.dateTime(new Date(d.created_at * 1000).toISOString()) })}</p>}
        <p className="truncate text-xs text-subtle">
          {[d.profile || (d.via === 'friend' ? t('accessSettings:devices.friendName') : t('accessSettings:devices.choosingProfile')), viaLabel[d.via], t('accessSettings:devices.used', { when: fmt.ago(d.last_seen_at) })].filter(Boolean).join(' · ')}
        </p>
      </div>
      {!d.this_device && <Button variant="ghost" size="sm" disabled={signOut.isPending} onClick={() => { if (d.is_tool) { signOut.reset(); setConfirm(true); } else signOut.mutate(); }}>
        {signOut.isPending && <Loader2 className="animate-spin" />}{d.is_tool ? t("tools.revoke") : signOut.error ? t("accessSettings:devices.retry") : t("accessSettings:devices.signOut")}
      </Button>}
      {signOut.error && !confirm && <div className="w-full"><ErrorNotice error={signOut.error} /></div>}
      <ConfirmDialog open={confirm} onOpenChange={setConfirm} title={t('tools.confirmTitle')} confirmLabel={t('tools.revoke')} destructive busy={signOut.isPending} error={signOut.error?.message} onConfirm={() => signOut.mutate()}>
        {t('tools.confirmDescription', { name })}
      </ConfirmDialog>
    </div>
  );
}

const viaLabel: Record<Device['via'], string> = { get password() { return i18n.t('accessSettings:devices.viaPassword'); }, get local() { return i18n.t('accessSettings:devices.viaLocal'); }, get friend() { return i18n.t('accessSettings:devices.viaFriend'); } };

/** "Chrome on Windows" from a user agent. */
function browserName(ua: string) {
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : /CrKey/.test(ua) ? 'Chromecast' : '';
  const os = /Windows/.test(ua) ? 'Windows' : /iPhone|iPad/.test(ua) ? 'iOS' : /Mac OS/.test(ua) ? 'Mac' : /Android/.test(ua) ? 'Android' : /Linux/.test(ua) ? 'Linux' : '';
  return browser && os ? i18n.t('accessSettings:devices.browserOnOs', { browser, os }) : browser || os || i18n.t('accessSettings:devices.browserFallback');
}
