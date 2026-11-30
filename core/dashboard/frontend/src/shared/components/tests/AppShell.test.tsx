import React from 'react';
import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '../../../tests/test-utils';

const pathname = vi.hoisted(() => ({ value: '/' }));
vi.mock('next/navigation', () => ({ usePathname: () => pathname.value }));
vi.mock('../Sidebar', () => ({ Sidebar: () => <nav>sidebar</nav> }));
vi.mock('../Header', () => ({ Header: () => <header>header</header> }));
vi.mock('../BottomNavBar', () => ({ BottomNavBar: () => <footer>bottom</footer> }));

const { AppShell } = await import('../AppShell');

describe('AppShell', () => {
  it('wraps regular pages in the dashboard chrome', () => {
    pathname.value = '/settings';
    renderWithProviders(<AppShell>page</AppShell>);
    expect(screen.getByText('sidebar')).toBeInTheDocument();
    expect(screen.getByRole('main')).toHaveTextContent('page');
  });

  it('renders the kiosk full screen', () => {
    pathname.value = '/kiosk';
    renderWithProviders(<AppShell>kiosk</AppShell>);
    expect(screen.queryByText('sidebar')).not.toBeInTheDocument();
    expect(screen.getByText('kiosk')).toBeInTheDocument();
  });
});
