'use client';

import { Users } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import type { KioskMember, SectionStatus } from '../types';
import { SectionCard } from './SectionCard';

interface MembersCardProps {
  status: SectionStatus;
  members: KioskMember[];
}

/** Who lives here. */
export function MembersCard({ status, members }: MembersCardProps) {
  const { t } = useTranslation();
  return (
    <SectionCard titleKey="dashboard.kiosk.members" icon={Users} status={status}>
      {members.length === 0 && <p className="text-lg text-[var(--text-muted)]">{t('dashboard.kiosk.members_empty')}</p>}
      <ul className="flex flex-wrap gap-3">
        {members.map((m) => (
          <li key={m.user_id} className="flex items-center gap-3 rounded-2xl px-4 py-2 bg-[var(--surface-canvas)]">
            <span
              aria-hidden="true"
              className="h-10 w-10 rounded-full flex items-center justify-center text-lg font-semibold bg-[var(--primary-main)]/20 text-[var(--text-main)]"
            >
              {m.name.slice(0, 1).toUpperCase()}
            </span>
            <span className="text-lg text-[var(--text-main)]">{m.name}</span>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
