import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useWakeLock } from '../useWakeLock';

function installWakeLock(request: () => Promise<{ release: () => Promise<void> }>) {
  Object.defineProperty(navigator, 'wakeLock', { value: { request }, configurable: true });
}

afterEach(() => {
  Reflect.deleteProperty(navigator, 'wakeLock');
});

describe('useWakeLock', () => {
  it('is unsupported without the Wake Lock API', () => {
    const { result } = renderHook(() => useWakeLock());
    expect(result.current.supported).toBe(false);
  });

  it('acquires on enable, re-acquires when visible again and releases on disable', async () => {
    const release = vi.fn(() => Promise.resolve());
    const request = vi.fn(() => Promise.resolve({ release }));
    installWakeLock(request);
    const { result } = renderHook(() => useWakeLock());
    expect(result.current.supported).toBe(true);

    act(() => result.current.toggle());
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));

    act(() => result.current.toggle());
    await waitFor(() => expect(release).toHaveBeenCalled());
    expect(result.current.enabled).toBe(false);
  });

  it('reports a refused lock', async () => {
    installWakeLock(() => Promise.reject(new Error('NotAllowedError')));
    const { result } = renderHook(() => useWakeLock());
    act(() => result.current.toggle());
    await waitFor(() => expect(result.current.failed).toBe(true));
  });
});
