'use client';

import { Activity } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import type { SectionStatus } from '../types';
import { SectionCard } from './SectionCard';

interface HealthCardProps {
  status: SectionStatus;
  apps: Record<string, string>;
}

const STATE_KEYS: Record<string, string> = {
  online: 'dashboard.health_online',
  degraded: 'dashboard.health_degraded',
  offline: 'dashboard.health_offline',
};

const DOT: Record<string, string> = { online: 'bg-emerald-500', degraded: 'bg-amber-500', offline: 'bg-red-500' };

/** Health of the installed apps, from the dashboard's cached probes. */
export function HealthCard({ status, apps }: HealthCardProps) {
  const { t } = useTranslation();
  const entries = Object.entries(apps).sort(([a], [b]) => a.localeCompare(b));
  return (
    <SectionCard titleKey="dashboard.kiosk.health" icon={Activity} status={status}>
      <ul className="grid grid-cols-2 gap-2">
        {entries.map(([id, state]) => (
          <li key={id} className="flex items-center gap-3 text-lg text-[var(--text-main)] capitalize">
            <span aria-hidden="true" className={`h-3 w-3 rounded-full ${DOT[state] ?? 'bg-[var(--text-muted)]'}`} />
            <span className="flex-1 truncate">{id}</span>
            <span className="sr-only">{t(STATE_KEYS[state] ?? 'dashboard.health_unknown')}</span>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
