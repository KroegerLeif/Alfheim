import React from 'react';
import { renderHook, waitFor } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { StaticHouseholdProvider } from '@alfheim/shared';
import { server } from '../../../tests/mocks/server';
import { createTestQueryClient } from '../../../tests/test-utils';
import { fetchKioskSummary } from '../kioskApi';
import { useKioskSummary } from '../useKioskSummary';
import { fullSummary } from './fixtures';

function wrapper({ children }: { children: React.ReactNode }) {
  return (
    <QueryClientProvider client={createTestQueryClient()}>
      <StaticHouseholdProvider householdId="hh-a" value={{ role: 'MEMBER' }}>
        {children}
      </StaticHouseholdProvider>
    </QueryClientProvider>
  );
}

describe('kiosk summary polling', () => {
  it('sends the last ETag and keeps the cached summary on 304', async () => {
    const seen: Array<string | null> = [];
    server.use(
      http.get('*api/v1/kiosk/summary', ({ request }) => {
        const tag = request.headers.get('If-None-Match');
        seen.push(tag);
        if (tag === '"v1"') return new HttpResponse(null, { status: 304 });
        return HttpResponse.json(fullSummary, { headers: { ETag: '"v1"' } });
      }),
    );
    const { result } = renderHook(() => useKioskSummary(), { wrapper });
    await waitFor(() => expect(result.current.data).toEqual(fullSummary));
    await result.current.refetch();
    expect(seen).toEqual([null, '"v1"']);
    expect(result.current.data).toEqual(fullSummary);
  });

  it('treats a 304 without a cached copy and any error status as failures', async () => {
    server.use(http.get('*api/v1/kiosk/summary', () => new HttpResponse(null, { status: 304 })));
    await expect(fetchKioskSummary('"x"')).resolves.toBeNull();
    const { result } = renderHook(() => useKioskSummary(), { wrapper });
    await waitFor(() => expect(result.current.isError).toBe(true));

    server.use(http.get('*api/v1/kiosk/summary', () => HttpResponse.json({}, { status: 503 })));
    await expect(fetchKioskSummary(null)).rejects.toThrow('503');
  });
});
