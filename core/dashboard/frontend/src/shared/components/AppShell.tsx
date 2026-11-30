'use client';

import type { ReactNode } from 'react';
import { usePathname } from 'next/navigation';
import { Sidebar } from './Sidebar';
import { Header } from './Header';
import { BottomNavBar } from './BottomNavBar';

/** Routes that render full screen, without sidebar, header or bottom navigation. */
const BARE_ROUTES = ['/kiosk'];

/** The dashboard chrome around a page; the kiosk renders without it. */
export function AppShell({ children }: { children: ReactNode }) {
  const pathname = usePathname() ?? '';
  if (BARE_ROUTES.some((route) => pathname === route || pathname.startsWith(`${route}/`))) {
    return <div className="h-screen w-full overflow-y-auto">{children}</div>;
  }
  return (
    <div className="flex h-screen w-full overflow-hidden">
      <Sidebar />
      <div className="flex flex-col flex-1 min-w-0 h-full overflow-hidden relative">
        <Header />
        <main className="flex-1 overflow-y-auto p-4 sm:p-6 md:p-8 pb-24 md:pb-8 stitch-grid">{children}</main>
        <BottomNavBar />
      </div>
    </div>
  );
}
