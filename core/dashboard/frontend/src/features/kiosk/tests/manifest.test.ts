import { describe, expect, it } from 'vitest';
import { GET } from '../../../app/kiosk.webmanifest/route';

describe('kiosk web manifest', () => {
  it('starts the home screen app at the kiosk', async () => {
    const response = GET();
    expect(response.headers.get('Content-Type')).toBe('application/manifest+json');
    const manifest = await response.json();
    expect(manifest).toMatchObject({ start_url: '/kiosk', display: 'standalone' });
    expect(manifest.icons).toHaveLength(2);
  });
});
