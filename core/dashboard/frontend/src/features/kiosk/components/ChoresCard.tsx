'use client';

import { CheckCircle2, ClipboardList, Hand } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import { useChoreAction } from '../useKioskActions';
import type { KioskChoresToday, KioskMember, SectionStatus } from '../types';
import { KioskButton, SectionCard } from './SectionCard';

interface ChoresCardProps {
  status: SectionStatus;
  today: KioskChoresToday | null;
  members: KioskMember[];
}

/** Today's chores with one-tap complete and claim. */
export function ChoresCard({ status, today, members }: ChoresCardProps) {
  const { t } = useTranslation();
  const action = useChoreAction();
  const items = today?.items ?? [];
  const nameOf = (id: string | null) => members.find((m) => m.app_user_id === id)?.name;

  return (
    <SectionCard titleKey="dashboard.kiosk.chores" icon={ClipboardList} status={status} className="row-span-2">
      {today && (
        <p className="text-lg text-[var(--text-muted)]">
          {t('dashboard.kiosk.chores_progress', { done: today.completed, total: today.total })}
          {today.current_streak > 0 && ` · ${t('dashboard.kiosk.chores_streak', { count: today.current_streak })}`}
        </p>
      )}
      {items.length === 0 && <p className="text-lg text-[var(--text-muted)]">{t('dashboard.kiosk.chores_empty')}</p>}
      <ul className="flex flex-col gap-3 overflow-y-auto">
        {items.map((chore) => {
          const done = chore.status === 'completed';
          const title = chore.title || t('dashboard.kiosk.chore_untitled');
          const assignee = nameOf(chore.assigned_to);
          return (
            <li key={chore.id} className="flex items-center gap-4 min-h-14">
              <div className="flex-1 min-w-0">
                <p className={`text-xl truncate ${done ? 'line-through text-[var(--text-muted)]' : 'text-[var(--text-main)]'}`}>
                  {title}
                </p>
                <p className="text-sm text-[var(--text-muted)]">
                  {assignee ?? t('dashboard.kiosk.chore_unassigned')} · {t('dashboard.kiosk.chore_points', { count: chore.points })}
                </p>
              </div>
              {!done && !chore.assigned_to && (
                <KioskButton
                  label={t('dashboard.kiosk.chore_claim', { title })}
                  disabled={action.isPending}
                  onClick={() => action.mutate({ id: chore.id, action: 'claim' })}
                >
                  <Hand className="h-5 w-5" aria-hidden="true" />
                </KioskButton>
              )}
              {!done && (
                <KioskButton
                  label={t('dashboard.kiosk.chore_complete', { title })}
                  disabled={action.isPending}
                  onClick={() => action.mutate({ id: chore.id, action: 'complete' })}
                >
                  <CheckCircle2 className="h-5 w-5" aria-hidden="true" />
                </KioskButton>
              )}
            </li>
          );
        })}
      </ul>
      {action.isError && (
        <p role="alert" className="text-base text-[var(--status-error,#f87171)]">
          {t('dashboard.kiosk.action_failed')}
        </p>
      )}
    </SectionCard>
  );
}
