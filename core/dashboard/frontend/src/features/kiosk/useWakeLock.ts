import { useEffect, useRef, useState } from 'react';

interface WakeLockSentinelLike {
  release(): Promise<void>;
}

interface WakeLockLike {
  request(type: 'screen'): Promise<WakeLockSentinelLike>;
}

function wakeLockApi(): WakeLockLike | null {
  if (typeof navigator === 'undefined') return null;
  return (navigator as Navigator & { wakeLock?: WakeLockLike }).wakeLock ?? null;
}

/**
 * Keeps the screen on with the Screen Wake Lock API (Safari 16.4+). The browser drops the lock
 * whenever the page is hidden, so it is requested again each time the page becomes visible.
 */
export function useWakeLock() {
  const supported = wakeLockApi() !== null;
  const [enabled, setEnabled] = useState(false);
  const [failed, setFailed] = useState(false);
  const sentinel = useRef<WakeLockSentinelLike | null>(null);

  useEffect(() => {
    const lock = wakeLockApi();
    if (!enabled || !lock) return undefined;
    let active = true;
    const acquire = () => {
      if (document.visibilityState !== 'visible') return;
      lock.request('screen').then(
        (held) => {
          if (!active) {
            void held.release();
            return;
          }
          sentinel.current = held;
          setFailed(false);
        },
        // Low battery or a denied permission: the toggle shows it instead of failing silently.
        () => setFailed(true),
      );
    };
    acquire();
    document.addEventListener('visibilitychange', acquire);
    return () => {
      active = false;
      document.removeEventListener('visibilitychange', acquire);
      const held = sentinel.current;
      sentinel.current = null;
      if (held) held.release().catch(() => setFailed(true));
    };
  }, [enabled]);

  return { supported, enabled, failed, toggle: () => setEnabled((on) => !on) };
}
