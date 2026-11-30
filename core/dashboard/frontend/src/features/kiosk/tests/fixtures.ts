import type { KioskSummary } from '../types';

/** A summary with every section filled. */
export const fullSummary: KioskSummary = {
  members: {
    status: 'ok',
    items: [
      { user_id: 'u1', app_user_id: 'a1', name: 'Ann', avatar_url: '', role: 'OWNER' },
      { user_id: 'u2', app_user_id: 'a2', name: 'Bob', avatar_url: '', role: 'MEMBER' },
    ],
  },
  chores: {
    status: 'ok',
    today: {
      completed: 1,
      pending: 2,
      total: 3,
      current_streak: 4,
      items: [
        { id: 'c1', template_id: 't1', title: 'Dishes', status: 'pending', assigned_to: 'a1', points: 10 },
        { id: 'c2', template_id: 't2', title: 'Trash', status: 'pending', assigned_to: null, points: 5 },
        { id: 'c3', template_id: 't3', title: '', status: 'completed', assigned_to: 'a2', points: 3 },
      ],
    },
  },
  home: {
    status: 'ok',
    home: {
      allow_control: true,
      entities: [
        { entity_id: 'sensor.temp', name: 'Living room', state: '21.5', unit: '°C', found: true },
        { entity_id: 'light.gone', name: '', state: 'unknown', unit: '', found: false },
      ],
    },
  },
  media: {
    status: 'ok',
    items: [
      { source: 'jellyfin', session_id: 's1', title: 'Film', artist: '', device: 'TV', state: 'playing', can_control: true },
      { source: 'navidrome', session_id: 's2', title: 'Song', artist: 'Band', device: '', state: 'paused', can_control: false },
    ],
  },
  health: { status: 'ok', health: { apps: { chores: 'online', pantry: 'offline', chat: 'odd' }, checked_at: '2026-11-29T10:00:00Z' } },
};

/** A summary where every section could not be filled, each for a different reason. */
export const degradedSummary: KioskSummary = {
  members: { status: 'unavailable', items: [] },
  chores: { status: 'not_installed', today: null },
  home: { status: 'disabled', home: null },
  media: { status: 'unavailable', items: null },
  health: { status: 'unavailable', health: null },
};
