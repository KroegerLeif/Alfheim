import type { Metadata, Viewport } from 'next';

/**
 * Home-screen install of the kiosk (#965): Safari opens it full screen at /kiosk, from a manifest
 * whose start URL is the kiosk instead of the dashboard.
 */
export const metadata: Metadata = {
  title: 'Alfheim OS | Home',
  manifest: '/kiosk.webmanifest',
  appleWebApp: { capable: true, title: 'Alfheim', statusBarStyle: 'black-translucent' },
  other: { 'apple-mobile-web-app-capable': 'yes' },
};

export const viewport: Viewport = {
  themeColor: '#0b0f14',
  viewportFit: 'cover',
};

export default function KioskLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return children;
}
