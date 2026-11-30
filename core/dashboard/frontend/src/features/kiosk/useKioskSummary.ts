import { useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useActiveHousehold } from '@alfheim/shared';
import { fetchKioskSummary } from './kioskApi';
import type { KioskSummary } from './types';

/** Query key of the kiosk summary; actions invalidate it. */
export const KIOSK_SUMMARY_KEY = 'kiosk-summary';

/** How often the kiosk asks for news. */
export const KIOSK_REFRESH_MS = 15_000;

/**
 * The active household's kiosk summary, polled every 15 s with `If-None-Match`. Polling pauses
 * while the tab is hidden (`refetchIntervalInBackground: false`) and resumes when it is shown.
 */
export function useKioskSummary() {
  const { householdId, status } = useActiveHousehold();
  const last = useRef<{ householdId: string | null; etag: string | null; summary: KioskSummary | null }>({
    householdId: null,
    etag: null,
    summary: null,
  });
  return useQuery<KioskSummary>({
    queryKey: [KIOSK_SUMMARY_KEY, householdId],
    queryFn: async () => {
      const cached = last.current.householdId === householdId ? last.current : null;
      const result = await fetchKioskSummary(cached?.summary ? cached.etag : null);
      if (result === null && cached?.summary) return cached.summary;
      if (result === null) throw new Error('kiosk summary answered 304 without a cached copy');
      last.current = { householdId, etag: result.etag, summary: result.summary };
      return result.summary;
    },
    enabled: status === 'ready',
    refetchInterval: KIOSK_REFRESH_MS,
    refetchIntervalInBackground: false,
  });
}
