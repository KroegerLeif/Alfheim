import { api } from '@/core/api/client';
import type { KioskSummary } from './types';

/** A fresh summary with its ETag, or `null` when the server answered 304 Not Modified. */
export interface KioskFetchResult {
  summary: KioskSummary;
  etag: string | null;
}

/**
 * Reads the kiosk summary. With the last ETag the server answers 304 while nothing changed, which
 * keeps a tablet polling every few seconds cheap.
 */
export async function fetchKioskSummary(etag: string | null): Promise<KioskFetchResult | null> {
  const headers: Record<string, string> = etag ? { 'If-None-Match': etag } : {};
  const response = await api.get('kiosk/summary', { headers, throwHttpErrors: false });
  if (response.status === 304) return null;
  if (!response.ok) throw new Error(`kiosk summary answered ${response.status}`);
  return { summary: (await response.json()) as KioskSummary, etag: response.headers.get('ETag') };
}

/** Marks one of today's chores as done (`POST /api/v1/chores/instances/{id}/complete`). */
export async function completeChore(id: string): Promise<void> {
  await api.post(`chores/instances/${encodeURIComponent(id)}/complete`);
}

/** Takes an unassigned chore (`POST /api/v1/chores/instances/{id}/claim`). */
export async function claimChore(id: string): Promise<void> {
  await api.post(`chores/instances/${encodeURIComponent(id)}/claim`);
}
