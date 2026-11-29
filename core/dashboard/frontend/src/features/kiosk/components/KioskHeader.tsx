'use client';

import { useEffect, useState } from 'react';
import { Sun, SunDim } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import { useWakeLock } from '../useWakeLock';
import { KioskButton } from './SectionCard';

/** Clock and the keep-screen-on toggle (hidden where the Wake Lock API is missing). */
export function KioskHeader() {
  const { t, language } = useTranslation();
  const wake = useWakeLock();
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(id);
  }, []);

  return (
    <header className="flex items-center justify-between gap-6">
      <div>
        <p className="text-6xl font-semibold tabular-nums text-[var(--text-main)]">
          {now.toLocaleTimeString(language, { hour: '2-digit', minute: '2-digit' })}
        </p>
        <p className="text-xl text-[var(--text-muted)]">
          {now.toLocaleDateString(language, { weekday: 'long', day: 'numeric', month: 'long' })}
        </p>
      </div>
      {wake.supported && (
        <div className="flex items-center gap-3">
          {wake.failed && <span className="text-base text-[var(--text-muted)]">{t('dashboard.kiosk.wake_failed')}</span>}
          <KioskButton label={t(wake.enabled ? 'dashboard.kiosk.wake_off' : 'dashboard.kiosk.wake_on')} onClick={wake.toggle}>
            {wake.enabled ? <Sun className="h-6 w-6" aria-hidden="true" /> : <SunDim className="h-6 w-6" aria-hidden="true" />}
            <span>{t(wake.enabled ? 'dashboard.kiosk.wake_active' : 'dashboard.kiosk.wake_inactive')}</span>
          </KioskButton>
        </div>
      )}
    </header>
  );
}
