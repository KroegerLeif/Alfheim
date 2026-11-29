'use client';

import { House } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import type { KioskEntity, SectionStatus } from '../types';
import { SectionCard } from './SectionCard';

interface HomeCardProps {
  status: SectionStatus;
  entities: KioskEntity[];
}

/**
 * The pinned Home Assistant entities, read-only. Toggles wait for a control endpoint behind
 * allow_control (#989); until then the kiosk offers none.
 */
export function HomeCard({ status, entities }: HomeCardProps) {
  const { t } = useTranslation();
  return (
    <SectionCard titleKey="dashboard.kiosk.home" icon={House} status={status}>
      {entities.length === 0 && <p className="text-lg text-[var(--text-muted)]">{t('dashboard.kiosk.home_empty')}</p>}
      <ul className="grid grid-cols-2 gap-3">
        {entities.map((e) => (
          <li key={e.entity_id} className="rounded-2xl p-4 bg-[var(--surface-canvas)] min-w-0">
            <p className="text-sm text-[var(--text-muted)] truncate">{e.name || e.entity_id}</p>
            <p className="text-2xl font-semibold text-[var(--text-main)] truncate">
              {e.found ? `${e.state}${e.unit ? ` ${e.unit}` : ''}` : t('dashboard.kiosk.home_unknown')}
            </p>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
