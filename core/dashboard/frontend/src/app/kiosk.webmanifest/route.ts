/**
 * Web manifest of the kiosk: the shared icons from the brand bundle, but standalone display and
 * /kiosk as start URL, so a tablet's home screen icon opens the control center.
 */
export function GET(): Response {
  const manifest = {
    name: 'Alfheim Home',
    short_name: 'Alfheim',
    start_url: '/kiosk',
    scope: '/',
    display: 'standalone',
    orientation: 'landscape',
    background_color: '#0b0f14',
    theme_color: '#0b0f14',
    icons: [
      { src: '/android-chrome-192x192.png', sizes: '192x192', type: 'image/png' },
      { src: '/android-chrome-512x512.png', sizes: '512x512', type: 'image/png' },
    ],
  };
  return Response.json(manifest, { headers: { 'Content-Type': 'application/manifest+json' } });
}
