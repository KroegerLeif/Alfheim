'use client';

import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { useTranslation } from '@alfheim/shared';
import type { SectionStatus } from '../types';

interface SectionCardProps {
  titleKey: string;
  icon: LucideIcon;
  status: SectionStatus;
  className?: string;
  children: ReactNode;
}

const STATUS_KEYS: Record<Exclude<SectionStatus, 'ok'>, string> = {
  unavailable: 'dashboard.kiosk.status_unavailable',
  disabled: 'dashboard.kiosk.status_disabled',
  not_installed: 'dashboard.kiosk.status_not_installed',
};

/** One tile of the kiosk grid; it explains a section the backend could not fill. */
export function SectionCard({ titleKey, icon: Icon, status, className = '', children }: SectionCardProps) {
  const { t } = useTranslation();
  return (
    <section
      aria-label={t(titleKey)}
      className={`flex flex-col gap-4 min-w-0 rounded-3xl p-6 bg-[var(--surface-card)] border border-[var(--border-subtle)] ${className}`}
    >
      <h2 className="flex items-center gap-3 text-xl font-semibold text-[var(--text-main)]">
        <Icon className="h-6 w-6 text-[var(--primary-main)]" aria-hidden="true" />
        {t(titleKey)}
      </h2>
      {status === 'ok' ? (
        children
      ) : (
        <p role="status" className="text-lg text-[var(--text-muted)]">
          {t(STATUS_KEYS[status])}
        </p>
      )}
    </section>
  );
}

interface KioskButtonProps {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  children: ReactNode;
}

/** A touch target of at least 44 pt, as Apple's guidelines ask for. */
export function KioskButton({ label, onClick, disabled = false, children }: KioskButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className="min-h-12 min-w-12 px-4 inline-flex items-center justify-center gap-2 rounded-2xl text-base font-semibold border border-[var(--border-subtle)] text-[var(--text-main)] active:bg-[var(--primary-main)]/20 disabled:opacity-50"
    >
      {children}
    </button>
  );
}
