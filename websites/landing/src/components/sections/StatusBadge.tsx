import React from 'react';

/** Colour of a status badge: released work, the next release, or ongoing work. */
export type StatusTone = 'success' | 'primary' | 'warning';

const TONE_CLASSES: Record<StatusTone, string> = {
  success: 'bg-success/10 text-success border-success/30',
  primary: 'bg-primary/10 text-primary border-primary/30',
  warning: 'bg-warning/10 text-warning border-warning/30',
};

/** Small monospace pill that states where a feature or release stands. */
export const StatusBadge: React.FC<{ label: string; tone: StatusTone }> = ({ label, tone }) => (
  <span
    className={`text-xs font-mono px-2.5 py-1 rounded-md border whitespace-nowrap ${TONE_CLASSES[tone]}`}
  >
    {label}
  </span>
);
