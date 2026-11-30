'use client';

import { useTranslation } from '@alfheim/shared';
import { useKioskSummary } from '../useKioskSummary';
import { ChoresCard } from './ChoresCard';
import { HealthCard } from './HealthCard';
import { HomeCard } from './HomeCard';
import { KioskHeader } from './KioskHeader';
import { MediaCard } from './MediaCard';
import { MembersCard } from './MembersCard';

/**
 * Full-screen home control center for a wall-mounted tablet: landscape-first grid, large type and
 * touch targets, no hover-only controls. Every section renders its own unavailable state, so one
 * failing source never blanks the screen.
 */
export function KioskView() {
  const { t } = useTranslation();
  const { data, isPending, isError } = useKioskSummary();

  return (
    <div className="min-h-screen p-6 md:p-8 flex flex-col gap-6 bg-[var(--surface-canvas)] select-none">
      <KioskHeader />
      {isPending && <p className="text-xl text-[var(--text-muted)]">{t('dashboard.kiosk.loading')}</p>}
      {isError && !data && (
        <p role="alert" className="text-xl text-[var(--text-muted)]">
          {t('dashboard.kiosk.load_error')}
        </p>
      )}
      {data && (
        <main className="grid flex-1 gap-6 grid-cols-1 md:grid-cols-2 xl:grid-cols-3 auto-rows-min">
          <ChoresCard
            status={data.chores.status}
            today={data.chores.today}
            members={data.members.items ?? []}
          />
          <HomeCard status={data.home.status} entities={data.home.home?.entities ?? []} />
          <MediaCard status={data.media.status} items={data.media.items ?? []} />
          <MembersCard status={data.members.status} members={data.members.items ?? []} />
          <HealthCard status={data.health.status} apps={data.health.health?.apps ?? {}} />
        </main>
      )}
    </div>
  );
}
