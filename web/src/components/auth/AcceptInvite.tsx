import { useTranslation } from 'react-i18next';
import { useEffect, useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { Loader2 } from 'lucide-react';
import { api, ApiError } from '@/lib/api';
import { Button, buttonVariants } from '@/components/ui/button';
import { AuthScreen, Card, fieldClass, Label } from './Screen';

/** A friend's invite link, opened on the server that issued it. */
export function AcceptInvite({ token }: { token: string }) {
  const { t } = useTranslation(['auth', 'common']);
  const invite = useQuery({ queryKey: ['invite', token], queryFn: () => api.invite(token), retry: false, staleTime: 0 });
  const [password, setPassword] = useState('');
  const accept = useMutation({
    mutationFn: () => api.acceptInvite(token, password),
    // Drop the token from the URL and reload with the friend's session and a clean query cache.
    onSuccess: () => window.location.replace('/?welcome=friend'),
  });
  const error = accept.error ?? invite.error;
  const unavailable = error instanceof ApiError && error.status === 404;
  const canAccept = !!invite.data && password.length >= 8 && !accept.isPending;

  return (
    <AuthScreen>
      <Card>
        {unavailable ? (
          <>
            <h1 className="text-2xl font-bold">{t('auth:invite.unavailable')}</h1>
            <p className="mt-2 text-sm text-muted">{t('auth:invite.askForNew')}</p>
            <Link to="/" replace className={buttonVariants({ size: 'lg', className: 'mt-6 w-full' })}>{t('common:actions.signIn')}</Link>
          </>
        ) : invite.isError ? (
          <>
            <h1 className="text-2xl font-bold">{t('auth:invite.heading')}</h1>
            <p className="mt-2 text-sm text-muted">{t('auth:invite.lookupFailed')}</p>
            <Button variant="secondary" size="lg" className="mt-6 w-full" disabled={invite.isFetching} onClick={() => void invite.refetch()}>
              {t('auth:profiles.tryAgain')}
            </Button>
          </>
        ) : invite.data ? (
          <>
            <h1 className="break-words text-2xl font-bold">{t('auth:invite.namedWelcome', { name: invite.data.name })}</h1>
            <p className="mt-2 break-words text-sm text-muted">
              {t('auth:invite.server', { server: invite.data.server_name || t('common:productName') })}
            </p>
            <p className="mt-1 break-all text-xs text-subtle">{window.location.host}</p>
            <p id="friend-password-hint" className="mt-4 text-sm text-muted">{t('auth:invite.choosePassword')}</p>
            <form
              className="mt-4 space-y-4"
              onSubmit={(event) => {
                event.preventDefault();
                if (canAccept) accept.mutate();
              }}
            >
              <label className="block">
                <Label>{t('auth:password')}</Label>
                <input
                  aria-describedby="friend-password-hint"
                  type="password"
                  name="password"
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  className={fieldClass}
                  autoComplete="new-password"
                  minLength={8}
                  required
                />
              </label>
              {accept.error && <p role="alert" className="text-sm text-warning">{accept.error.message}</p>}
              <Button type="submit" variant="primary" size="lg" className="w-full" disabled={!canAccept}>
                {accept.isPending && <Loader2 className="animate-spin" />} {t('auth:invite.accept')}
              </Button>
            </form>
          </>
        ) : (
          <>
            <h1 className="text-2xl font-bold">{t('auth:invite.heading')}</h1>
            <p role="status" className="mt-2 flex items-center gap-2 text-sm text-muted">
              <Loader2 className="size-4 animate-spin" /> {t('auth:invite.checking')}
            </p>
          </>
        )}
      </Card>
    </AuthScreen>
  );
}

function inviteAppPlatform(userAgent: string, maxTouchPoints: number): 'android' | 'apple' | null {
  if (/Android/i.test(userAgent)) return 'android';
  if (/iPhone|iPad|iPod/i.test(userAgent) || (/Macintosh/i.test(userAgent) && maxTouchPoints > 1)) return 'apple';
  return null;
}

export function InviteAccepted({ name }: { name: string }) {
  const { t } = useTranslation('auth');
  const platform = inviteAppPlatform(navigator.userAgent, navigator.maxTouchPoints);
  return (
    <AuthScreen>
      <Card>
        <h1 className="text-2xl font-bold">{t('invite.accepted')}</h1>
        <p className="mt-2 break-words text-sm text-muted">{t('invite.signedIn', { name })}</p>
        <Link to="/" replace className={buttonVariants({ variant: 'primary', size: 'lg', className: 'mt-6 w-full' })}>
          {t('invite.watchHere')}
        </Link>
        {window.location.protocol === 'https:' && platform && <OpenInArc platform={platform} />}
      </Card>
    </AuthScreen>
  );
}

function OpenInArc({ platform }: { platform: 'android' | 'apple' }) {
  const { t } = useTranslation('auth');
  const fallback = new URLSearchParams(window.location.search).get('app') === 'unavailable';
  const prepare = useQuery({
    queryKey: ['friend-app-handoff'],
    queryFn: api.prepareFriendHandoff,
    enabled: !fallback,
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
  const [expired, setExpired] = useState(false);
  useEffect(() => {
    if (!prepare.data) return;
    const remaining = prepare.dataUpdatedAt + prepare.data.expires_in * 1000 - Date.now();
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, remaining - 5_000));
    setExpired(false);
    return () => window.clearTimeout(timer);
  }, [prepare.data, prepare.dataUpdatedAt]);

  if (fallback) return <p className="mt-3 text-sm text-muted">{t('invite.appLinkUnavailable')}</p>;
  if (prepare.isFetching) return <p role="status" className="mt-3 text-sm text-muted">{t('invite.preparingAppLink')}</p>;
  if (!prepare.data || expired) {
    return (
      <Button variant="secondary" size="lg" className="mt-3 w-full" onClick={() => void prepare.refetch()}>
        {t('invite.prepareAppLink')}
      </Button>
    );
  }
  const origin = window.location.origin;
  const browserFallback = encodeURIComponent(origin + '/?welcome=friend&app=unavailable');
  const parameters = `server=${encodeURIComponent(origin)}&code=${encodeURIComponent(prepare.data.code)}`;
  const appLink = platform === 'apple'
    ? `arcmediaserver://friend-handoff?${parameters}`
    : `intent://friend-handoff?${parameters}#Intent;scheme=arc;package=org.arcmediaserver.android;S.browser_fallback_url=${browserFallback};end`;
  // A direct tap retains the user's browser gesture, including on slow connections.
  return (
    <a href={appLink} referrerPolicy="no-referrer" className={buttonVariants({ size: 'lg', className: 'mt-3 w-full' })}>
      {t('invite.openInArc')}
    </a>
  );
}
