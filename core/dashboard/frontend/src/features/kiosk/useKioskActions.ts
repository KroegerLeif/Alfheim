import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useActiveHousehold } from '@alfheim/shared';
import { sendMediaCommand } from '@/features/integrations/media/mediaApi';
import { claimChore, completeChore } from './kioskApi';
import { KIOSK_SUMMARY_KEY } from './useKioskSummary';

/** Refreshes the summary right after a change, instead of waiting for the next poll. */
function useRefresh() {
  const queryClient = useQueryClient();
  const { householdId } = useActiveHousehold();
  return () => queryClient.invalidateQueries({ queryKey: [KIOSK_SUMMARY_KEY, householdId] });
}

/** Completes or claims a chore from the kiosk. */
export function useChoreAction() {
  const refresh = useRefresh();
  return useMutation<void, Error, { id: string; action: 'complete' | 'claim' }>({
    mutationFn: ({ id, action }) => (action === 'complete' ? completeChore(id) : claimChore(id)),
    onSuccess: refresh,
  });
}

/** Toggles playback of a media session. */
export function useTogglePlayback() {
  const refresh = useRefresh();
  return useMutation<void, Error, { source: string; sessionId: string }>({
    mutationFn: ({ source, sessionId }) => sendMediaCommand(source, sessionId, 'play_pause'),
    onSuccess: refresh,
  });
}
