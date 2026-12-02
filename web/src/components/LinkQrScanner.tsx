import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';

export interface LinkQr {
  code: string;
  verification: string;
}

function parseLinkQr(value: string): LinkQr | null {
  const match = /^ARC-LINK:1:([2-9A-HJ-NP-Z]{8}|[0-9]{8}):([A-F0-9]{12})$/.exec(value);
  return match ? { code: match[1], verification: match[2] } : null;
}

/** Read the TV's proof locally and close the camera as soon as it finds a linking QR. */
export function LinkQrScanner({ onScan, onClose }: { onScan: (result: LinkQr) => void; onClose: () => void }) {
  const { t } = useTranslation('accessSettings');
  const video = useRef<HTMLVideoElement>(null);
  const callback = useRef(onScan);
  useEffect(() => { callback.current = onScan; }, [onScan]);
  const [status, setStatus] = useState<'opening' | 'ready' | 'unavailable'>('opening');

  useEffect(() => {
    let cancelled = false;
    let stream: MediaStream | undefined;
    let frame = 0;
    const stop = () => {
      cancelled = true;
      cancelAnimationFrame(frame);
      stream?.getTracks().forEach(track => track.stop());
    };
    const start = async () => {
      const player = video.current;
      if (!player || !navigator.mediaDevices?.getUserMedia) {
        setStatus('unavailable');
        return;
      }
      try {
        const { default: readQR } = await import('jsqr');
        if (cancelled) return;
        const camera = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false });
        if (cancelled) {
          camera.getTracks().forEach(track => track.stop());
          return;
        }
        stream = camera;
        player.srcObject = stream;
        await player.play();
        if (cancelled) return;
        setStatus('ready');

        const canvas = document.createElement('canvas');
        const context = canvas.getContext('2d', { willReadFrequently: true });
        if (!context) throw new Error('Camera frames unavailable');
        let lastScan = -Infinity;
        const scan = (now: number) => {
          if (cancelled) return;
          if (now - lastScan >= 125 && player.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA && player.videoWidth > 0) {
            lastScan = now;
            const scale = Math.min(1, 640 / Math.max(player.videoWidth, player.videoHeight));
            const width = Math.max(1, Math.round(player.videoWidth * scale));
            const height = Math.max(1, Math.round(player.videoHeight * scale));
            if (canvas.width !== width) canvas.width = width;
            if (canvas.height !== height) canvas.height = height;
            context.drawImage(player, 0, 0, width, height);
            const image = context.getImageData(0, 0, width, height);
            const qr = readQR(image.data, width, height, { inversionAttempts: 'dontInvert' });
            const link = qr && parseLinkQr(qr.data);
            if (link) {
              stop();
              callback.current(link);
              return;
            }
          }
          frame = requestAnimationFrame(scan);
        };
        frame = requestAnimationFrame(scan);
      } catch {
        if (!cancelled) {
          stop();
          setStatus('unavailable');
        }
      }
    };
    void start();
    return stop;
  }, []);

  return (
    <div className="mb-4 space-y-3">
      <p role="status" className="text-sm text-muted">{status === 'opening' ? t('devices.cameraOpening')
        : status === 'ready' ? t('devices.cameraAim') : t('devices.cameraUnavailable')}</p>
      <video ref={video} className={status === 'unavailable' ? 'hidden' : 'max-h-64 w-full rounded-lg bg-black object-cover'}
        aria-label={t('devices.cameraPreview')} playsInline muted />
      <Button type="button" variant="secondary" className="w-full" onClick={onClose}>{t('devices.closeScanner')}</Button>
    </div>
  );
}
