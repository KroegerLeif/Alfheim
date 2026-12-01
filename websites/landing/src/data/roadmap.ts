/** Where a roadmap entry stands: the current release, the next one, or ongoing work. */
export type RoadmapStatus = 'released' | 'next' | 'ongoing';

/** One entry on the landing page roadmap. */
export interface RoadmapRelease {
  /** Translation key under `docs.roadmap.releases`. */
  id: 'v060' | 'v070' | 'followUps';
  /** Version shown before the title; ongoing work has none. */
  version?: string;
  status: RoadmapStatus;
  /** GitHub milestone that tracks the entry. */
  milestoneUrl: string;
}

/** The current release first, then what comes next. Themes follow the GitHub milestones. */
export const ROADMAP: readonly RoadmapRelease[] = [
  {
    id: 'v060',
    version: 'v0.6.0',
    status: 'released',
    milestoneUrl: 'https://github.com/KroegerLeif/Alfheim/milestone/3?closed=1',
  },
  {
    id: 'v070',
    version: 'v0.7.0',
    status: 'next',
    milestoneUrl: 'https://github.com/KroegerLeif/Alfheim/milestone/6',
  },
  {
    id: 'followUps',
    status: 'ongoing',
    milestoneUrl: 'https://github.com/KroegerLeif/Alfheim/milestone/5',
  },
];
