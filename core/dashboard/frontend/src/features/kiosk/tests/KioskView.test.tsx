import React from 'react';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { StaticHouseholdProvider } from '@alfheim/shared';
import { server } from '../../../tests/mocks/server';
import { renderWithProviders } from '../../../tests/test-utils';
import { KioskView } from '../components/KioskView';
import type { KioskSummary } from '../types';
import { degradedSummary, fullSummary } from './fixtures';

function serveSummary(body: KioskSummary) {
  server.use(http.get('*api/v1/kiosk/summary', () => HttpResponse.json(body, { headers: { ETag: '"v1"' } })));
}

function renderKiosk(role = 'MEMBER') {
  return renderWithProviders(
    <StaticHouseholdProvider householdId="hh-a" value={{ role }}>
      <KioskView />
    </StaticHouseholdProvider>,
  );
}

const section = (name: string) => screen.getByRole('region', { name });

describe('KioskView', () => {
  it('renders every section when all sources are ok', async () => {
    serveSummary(fullSummary);
    renderKiosk();
    expect(await screen.findByText('Dishes')).toBeInTheDocument();
    expect(screen.getByText('1 of 3 done · 4-day streak')).toBeInTheDocument();
    expect(within(section('Chores today')).getByText('Ann · 10 points')).toBeInTheDocument();
    expect(within(section('Chores today')).getByText('Unassigned · 5 points')).toBeInTheDocument();
    expect(within(section('Home')).getByText('21.5 °C')).toBeInTheDocument();
    expect(within(section('Home')).getByText('Unknown')).toBeInTheDocument();
    expect(within(section('Now playing')).getByText('Film')).toBeInTheDocument();
    expect(within(section('Household')).getByText('Bob')).toBeInTheDocument();
    expect(within(section('Apps')).getByText('pantry')).toBeInTheDocument();
  });

  it('explains unavailable, disabled and not installed sections', async () => {
    serveSummary(degradedSummary);
    renderKiosk();
    expect(await within(await screen.findByRole('region', { name: 'Chores today' })).findByText('Not installed on this server.')).toBeInTheDocument();
    expect(within(section('Home')).getByText('Switched off for this household.')).toBeInTheDocument();
    for (const name of ['Now playing', 'Household', 'Apps']) {
      expect(within(section(name)).getByText('Not reachable right now.')).toBeInTheDocument();
    }
  });

  it('shows empty states for ok sections without data', async () => {
    serveSummary({
      ...fullSummary,
      chores: { status: 'ok', today: { completed: 0, pending: 0, total: 0, current_streak: 0, items: null } },
      home: { status: 'ok', home: { allow_control: false, entities: null } },
      media: { status: 'ok', items: [] },
      members: { status: 'ok', items: null },
    });
    renderKiosk();
    expect(await screen.findByText('Nothing to do today.')).toBeInTheDocument();
    expect(screen.getByText('No entities pinned yet.')).toBeInTheDocument();
    expect(screen.getByText('Nothing is playing.')).toBeInTheDocument();
    expect(screen.getByText('No members found.')).toBeInTheDocument();
  });

  it('shows a load error when the summary fails', async () => {
    server.use(http.get('*api/v1/kiosk/summary', () => HttpResponse.json({}, { status: 500 })));
    renderKiosk();
    expect(await screen.findByRole('alert')).toHaveTextContent('could not be loaded');
  });

  it('completes and claims chores, then refreshes', async () => {
    serveSummary(fullSummary);
    const calls: string[] = [];
    server.use(
      http.post('*api/v1/chores/instances/:id/:action', ({ params }) => {
        calls.push(`${params.action}:${params.id}`);
        return HttpResponse.json({});
      }),
    );
    renderKiosk();
    await userEvent.click(await screen.findByRole('button', { name: 'Mark Dishes as done' }));
    await userEvent.click(screen.getByRole('button', { name: 'Take Trash' }));
    await waitFor(() => expect(calls).toEqual(['complete:c1', 'claim:c2']));
    expect(screen.queryByRole('button', { name: 'Mark Chore as done' })).not.toBeInTheDocument();
  });

  it('reports a failed chore action', async () => {
    serveSummary(fullSummary);
    server.use(http.post('*api/v1/chores/instances/:id/complete', () => HttpResponse.json({}, { status: 403 })));
    renderKiosk();
    await userEvent.click(await screen.findByRole('button', { name: 'Mark Dishes as done' }));
    expect(await screen.findByText('That did not work. Please try again.')).toBeInTheDocument();
  });

  it('toggles playback only where the session and the role allow it', async () => {
    serveSummary(fullSummary);
    let sent = '';
    server.use(
      http.post('*api/v1/integrations/media/:source/sessions/:id/:command', ({ params }) => {
        sent = `${params.source}/${params.id}/${params.command}`;
        return new HttpResponse(null, { status: 204 });
      }),
    );
    renderKiosk();
    await userEvent.click(await screen.findByRole('button', { name: 'Pause' }));
    await waitFor(() => expect(sent).toBe('jellyfin/s1/play_pause'));
    expect(screen.queryByRole('button', { name: 'Play' })).not.toBeInTheDocument();
  });

  it('offers no playback control to guests', async () => {
    serveSummary(fullSummary);
    renderKiosk('GUEST');
    expect(await screen.findByText('Film')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Pause' })).not.toBeInTheDocument();
  });
});
