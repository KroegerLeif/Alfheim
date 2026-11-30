/** How the backend filled a section of the kiosk summary. */
export type SectionStatus = 'ok' | 'unavailable' | 'disabled' | 'not_installed';

/** One household member. `app_user_id` is the id chores stores in `assigned_to`. */
export interface KioskMember {
  user_id: string;
  app_user_id: string;
  name: string;
  avatar_url: string;
  role: string;
}

/** One of today's chores. */
export interface KioskChore {
  id: string;
  template_id: string;
  title: string;
  status: string;
  assigned_to: string | null;
  points: number;
}

/** Today's chore status. */
export interface KioskChoresToday {
  completed: number;
  pending: number;
  total: number;
  current_streak: number;
  items: KioskChore[] | null;
}

/** One pinned Home Assistant entity. */
export interface KioskEntity {
  entity_id: string;
  name: string;
  state: string;
  unit: string;
  found: boolean;
}

/** One media session. */
export interface KioskPlaying {
  source: string;
  session_id: string;
  title: string;
  artist: string;
  device: string;
  state: string;
  can_control: boolean;
}

/** Body of `GET /api/v1/kiosk/summary` (`core/dashboard/backend/api/openapi.yaml`). */
export interface KioskSummary {
  members: { status: SectionStatus; items: KioskMember[] | null };
  chores: { status: SectionStatus; today: KioskChoresToday | null };
  home: { status: SectionStatus; home: { allow_control: boolean; entities: KioskEntity[] | null } | null };
  media: { status: SectionStatus; items: KioskPlaying[] | null };
  health: { status: SectionStatus; health: { apps: Record<string, string> | null; checked_at: string } | null };
}
