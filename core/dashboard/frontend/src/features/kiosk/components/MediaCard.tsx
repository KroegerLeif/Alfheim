'use client';

import { Music, Pause, Play } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import { useCanControlMedia } from '@/features/integrations/media';
import { useTogglePlayback } from '../useKioskActions';
import type { KioskPlaying, SectionStatus } from '../types';
import { KioskButton, SectionCard } from './SectionCard';

interface MediaCardProps {
  status: SectionStatus;
  items: KioskPlaying[];
}

/** What plays at home, with play and pause where the server and the caller's role allow it. */
export function MediaCard({ status, items }: MediaCardProps) {
  const { t } = useTranslation();
  const canControl = useCanControlMedia();
  const toggle = useTogglePlayback();
  return (
    <SectionCard titleKey="dashboard.kiosk.media" icon={Music} status={status}>
      {items.length === 0 && <p className="text-lg text-[var(--text-muted)]">{t('dashboard.kiosk.media_empty')}</p>}
      <ul className="flex flex-col gap-3">
        {items.map((item) => {
          const paused = item.state === 'paused';
          const label = t(paused ? 'dashboard.integrations.media.play' : 'dashboard.integrations.media.pause');
          return (
            <li key={`${item.source}-${item.session_id}`} className="flex items-center gap-4">
              <div className="flex-1 min-w-0">
                <p className="text-xl text-[var(--text-main)] truncate">{item.title}</p>
                <p className="text-sm text-[var(--text-muted)] truncate">
                  {[item.artist, item.device || item.source].filter(Boolean).join(' · ')}
                </p>
              </div>
              {canControl && item.can_control && (
                <KioskButton
                  label={label}
                  disabled={toggle.isPending}
                  onClick={() => toggle.mutate({ source: item.source, sessionId: item.session_id })}
                >
                  {paused ? <Play className="h-6 w-6" aria-hidden="true" /> : <Pause className="h-6 w-6" aria-hidden="true" />}
                </KioskButton>
              )}
            </li>
          );
        })}
      </ul>
    </SectionCard>
  );
}
