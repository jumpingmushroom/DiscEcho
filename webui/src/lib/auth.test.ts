import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { authState, checkAuth, signIn, signOut } from './auth';

describe('auth', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
    authState.set('checking');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('checkAuth maps responses', async () => {
    const cases: [{ required: boolean; authenticated: boolean }, string][] = [
      [{ required: false, authenticated: false }, 'open'],
      [{ required: true, authenticated: true }, 'signed-in'],
      [{ required: true, authenticated: false }, 'required'],
    ];
    for (const [body, want] of cases) {
      fetchSpy.mockResolvedValueOnce({ ok: true, status: 200, json: async () => body });
      expect(await checkAuth()).toBe(want);
      expect(get(authState)).toBe(want);
    }
  });

  it('checkAuth falls back to open on network error', async () => {
    fetchSpy.mockRejectedValueOnce(new TypeError('network'));
    expect(await checkAuth()).toBe('open');
    expect(get(authState)).toBe('open');
  });

  it('checkAuth falls back to open on non-200', async () => {
    fetchSpy.mockResolvedValueOnce({ ok: false, status: 502 });
    expect(await checkAuth()).toBe('open');
  });

  it('checkAuth keeps signed-in on network error', async () => {
    authState.set('signed-in');
    fetchSpy.mockRejectedValueOnce(new TypeError('network'));
    expect(await checkAuth()).toBe('signed-in');
    expect(get(authState)).toBe('signed-in');
  });

  it('checkAuth keeps signed-in on non-200', async () => {
    authState.set('signed-in');
    fetchSpy.mockResolvedValueOnce({ ok: false, status: 502 });
    expect(await checkAuth()).toBe('signed-in');
    expect(get(authState)).toBe('signed-in');
  });

  it('signIn true on 204 and sets signed-in', async () => {
    fetchSpy.mockResolvedValueOnce({ ok: true, status: 204 });
    expect(await signIn('tok')).toBe(true);
    expect(get(authState)).toBe('signed-in');
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe('/api/auth');
    expect((init as RequestInit).method).toBe('POST');
    expect((init as RequestInit).body).toBe(JSON.stringify({ token: 'tok' }));
    expect((init as RequestInit).headers).toEqual(expect.objectContaining({ 'X-DiscEcho': '1' }));
  });

  it('signIn false on 401 and leaves state', async () => {
    authState.set('required');
    fetchSpy.mockResolvedValueOnce({ ok: false, status: 401 });
    expect(await signIn('bad')).toBe(false);
    expect(get(authState)).toBe('required');
  });

  it('signIn throws on 500', async () => {
    fetchSpy.mockResolvedValueOnce({ ok: false, status: 500 });
    await expect(signIn('x')).rejects.toThrow(/500/);
  });

  it('signOut sets required and calls DELETE /api/auth', async () => {
    authState.set('signed-in');
    fetchSpy.mockResolvedValueOnce({ ok: true, status: 204 });
    await signOut();
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe('/api/auth');
    expect((init as RequestInit).method).toBe('DELETE');
    expect(get(authState)).toBe('required');
  });

  it('signOut rejects and keeps state when DELETE fails', async () => {
    authState.set('signed-in');
    fetchSpy.mockResolvedValueOnce({ ok: false, status: 502 });
    await expect(signOut()).rejects.toThrow(/502/);
    expect(get(authState)).toBe('signed-in');
  });
});
